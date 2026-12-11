package store

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// metricRefCall matches a metric('…') reference: its argument is a stored
// metric's name, never a table the statement reads.
var metricRefCall = regexp.MustCompile(`metric\('[^']*'\)`)

// staticPoolExempt names the metric-readable tables a pooled statement may
// read WITHOUT the ready predicate, by declaration: `weapons` is reference
// data (no match_id — its rows belong to the weapon list, not a match), and
// the zone tables are map-keyed (a row belongs to a map's zone set). Every
// other readable table is match-keyed — each row belongs to exactly one
// match — so a statement that folds one of them counts matches, and only
// ready matches count (the owner ruling). The set is declared rather than
// derived because "these rows are not a match's" is a fact about the schema
// the code states once, here.
var staticPoolExempt = map[string]bool{
	"weapons":                 true,
	"zone_sets":               true,
	"zone_set_zones":          true,
	"zone_set_overrides":      true,
	"zone_set_override_zones": true,
	"map_zone_selection":      true,
}

// matchKeyedPoolTables are the tables a statement reads its facts from when
// it POOLS over matches: every row of one of these belongs to exactly one
// match, so a career, map or library statement that folds one of them counts
// matches — and only ready matches count (the owner ruling). The list is
// DERIVED from metricReadable (the one table classification) minus
// staticPoolExempt, so a table that becomes readable is swept the day it
// lands instead of whenever someone remembers to extend a hand list — the
// hand list this replaces was missing eleven readable tables and carried
// two entries that are not tables at all. A statement that reaches these
// tables only through metric('…') is not listed here: its fold is filtered
// by refScopeSQL, which is the other half of the same rule.
var matchKeyedPoolTables = deriveMatchKeyedPoolTables()

func deriveMatchKeyedPoolTables() []string {
	out := make([]string, 0, len(metricReadable))
	for name, ok := range metricReadable {
		if ok && !staticPoolExempt[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// TestMatchKeyedPoolTablesAreRealReadableTables pins the sweep's own table
// list: every entry is on the metric-readable allowlist (the list is derived
// from it — the pin catches a derivation that stops consulting it) and every
// entry is a REAL table in the schema, which is what caught the hand list's
// two phantoms (`analyzed` and `clutches`: neither has a CREATE TABLE).
func TestMatchKeyedPoolTablesAreRealReadableTables(t *testing.T) {
	s := openMem(t)
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	real := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("sqlite_master scan: %v", err)
		}
		real[strings.ToLower(name)] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("sqlite_master: %v", err)
	}
	rows.Close()
	if len(matchKeyedPoolTables) == 0 {
		t.Fatal("the derived pool list is empty")
	}
	for _, tb := range matchKeyedPoolTables {
		if !metricReadable[tb] {
			t.Errorf("%q is not on the metric-readable allowlist", tb)
		}
		if !real[tb] {
			t.Errorf("%q is not a table in the schema (phantom entry)", tb)
		}
	}
	// The exempt set is part of the same classification: a declared exemption
	// for a table that does not exist is the same drift in reverse.
	for tb := range staticPoolExempt {
		if !metricReadable[tb] {
			t.Errorf("staticPoolExempt %q is not on the metric-readable allowlist", tb)
		}
		if !real[tb] {
			t.Errorf("staticPoolExempt %q is not a table in the schema (phantom entry)", tb)
		}
	}
}

// matchesRef matches one read of the matches table (FROM or JOIN, plain or
// AS-aliased), capturing the read's alias. RE2 has no lookahead, so the
// optional alias can swallow a clause keyword (FROM matches WHERE …); the
// keyword list below normalizes that back to "no alias". The alias is what
// the attribute-join test equates with a folded reference's key.
//
// The name is matched with every spelling the save gate resolves — a schema
// qualifier (`main.matches`) and quoting (`"matches"`, `[matches]`) both name
// the same table (metric_gate_test.go pins that resolution) — because a read
// the gate accepts is a read this sweep must route: missing one sent the
// statement down the no-matches branch, which either accepted a real pool
// read of matches with no predicate check or rejected one that carried it.
var matchesRef = regexp.MustCompile(`(?i)(?:\b(?:from|join)\s+|,\s+)(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:matches\b|["\[]matches["\]])(?:\s+(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*))?`)

// clauseKeywords are the words that can follow a table name without being
// its alias: matchesRef's optional alias group swallows them, and the alias
// is only used as written when it is a real identifier.
var clauseKeywords = map[string]bool{
	"where": true, "on": true, "join": true, "inner": true, "left": true,
	"right": true, "cross": true, "outer": true, "full": true, "group": true,
	"order": true, "limit": true, "union": true, "having": true, "window": true,
}

// matchesReadAlias returns the read's alias as written, "" when it has none
// (or when the captured word is a clause keyword rather than an alias).
func matchesReadAlias(sql string, groupLo, groupHi int) string {
	if groupLo < 0 {
		return ""
	}
	alias := sql[groupLo:groupHi]
	if clauseKeywords[strings.ToLower(alias)] {
		return ""
	}
	return alias
}

// leftJoinMatches matches a LEFT JOIN of matches — plain or OUTER-spelled
// (LEFT OUTER JOIN is the same nullable join, and a predicate on it filters
// nothing): a nullable join cannot filter the pool, so a ready predicate
// written on it would not restrict the rows a statement counts. It reads the
// same qualifier/quoting spellings matchesRef does (see there), so widening
// one without the other would hand a quoted LEFT JOIN a read the left-join
// rejection never sees.
var leftJoinMatches = regexp.MustCompile(`(?i)\bleft\s+(outer\s+)?join\s+(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:matches\b|["\[]matches["\]])`)

// joinKeyword finds the next JOIN after a matches read: the region between
// them is that join's ON clause plus whatever clause precedes the next join.
var joinKeyword = regexp.MustCompile(`(?i)\bjoin\b`)

// foldedRefAlias matches a metric('…') reference and captures the alias the
// statement gives it (metric('x') AS a, metric('x') a).
var foldedRefAlias = regexp.MustCompile(`(?i)metric\('[^']*'\)\s*(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*)`)

// foldedRefAliases lists the aliases a statement's metric('…') references
// are given, read from the RUN form: the reference call is what identifies
// them, so it must be collected before the sweep strips those calls away.
func foldedRefAliases(runExpr string) []string {
	var out []string
	for _, m := range foldedRefAlias.FindAllStringSubmatch(runExpr, -1) {
		out = append(out, m[1])
	}
	return out
}

// attributeJoinOnRef reports whether one matches read is an ATTRIBUTE lookup
// onto a folded reference's rows rather than a pool: its join condition
// equates the matches row's key with <ref>.match_id (mt.id = m.match_id,
// either order), so the matches row is fetched FROM the reference's row —
// and refScopeSQL already ready-filters those rows, which is why this read
// needs no predicate of its own. Anything else that reads matches POOLS raw
// rows and must carry the predicate where it filters.
//
// Residual, accepted (the twin of readyFilterIsCoLocated's, same cause): the
// region searched is TEXT — this read's own join/from region, ending at the
// next JOIN keyword or the statement's end — so it crosses CTE, subquery and
// compound-SELECT boundaries. An equality sitting LATER in the statement (in
// a later arm or a nested query, not in this read's join condition) can
// therefore falsely exempt a genuine pool read. Catching that needs SQL
// parsing, not a text search; TestReadyFilterIsCoLocated characterizes the
// shape. classifyPooledSeed's allKeyedToRefs requirement limits how far this
// can go wrong for a folded seed: another match-keyed table still has to be
// keyed to the fold or the seed is checked anyway.
func attributeJoinOnRef(region, matchesAlias string, refAliases []string) bool {
	if matchesAlias == "" {
		matchesAlias = "matches"
	}
	for _, r := range refAliases {
		pat := `(?i)\b` + regexp.QuoteMeta(matchesAlias) + `\.id\s*=\s*` + regexp.QuoteMeta(r) + `\.match_id\b` +
			`|\b` + regexp.QuoteMeta(r) + `\.match_id\s*=\s*` + regexp.QuoteMeta(matchesAlias) + `\.id\b`
		if regexp.MustCompile(pat).MatchString(region) {
			return true
		}
	}
	return false
}

// keyedToRefRows' replacement is allKeyedToRefs: the same requirement made
// UNIVERSAL (see its doc). What follows is the machinery both that check and
// the one-match check (:match_id) share.

// aliasMatchID names every alias that touches a match_id column
// (<alias>.match_id) — the candidates a keying verdict can attach to.
var aliasMatchID = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\.match_id\b`)

// matchKeyedEquality is an equality between two match_id columns
// (a.match_id = b.match_id, either order) — the edge a keying verdict
// propagates along: when b's rows are known to belong to a set of matches,
// a's rows belong to those same matches. Keying therefore reaches a table
// through a chain (round_player_sides pa ON pa.match_id = events.match_id,
// with events.match_id = :match_id), which is what keeps a statement that
// keys its reads in a chain from being read as an unkeyed pool.
var matchKeyedEquality = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\.match_id\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\.match_id\b`)

// keyedAliasClosure names the aliases whose rows belong to a known set of
// matches: every alias `direct` accepts, grown along match_id equalities
// until nothing more is reachable.
func keyedAliasClosure(sql string, direct func(alias string) bool) map[string]bool {
	keyed := map[string]bool{}
	for _, m := range aliasMatchID.FindAllStringSubmatch(sql, -1) {
		alias := strings.ToLower(m[1])
		if direct(alias) {
			keyed[alias] = true
		}
	}
	edges := matchKeyedEquality.FindAllStringSubmatch(sql, -1)
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			a, b := strings.ToLower(e[1]), strings.ToLower(e[2])
			if keyed[a] && !keyed[b] {
				keyed[b], changed = true, true
			}
			if keyed[b] && !keyed[a] {
				keyed[a], changed = true, true
			}
		}
	}
	return keyed
}

// tableReadRe matches one FROM/JOIN/comma read of table, with the
// spellings the save gate resolves: an optional schema qualifier and
// optional quoting (`"table"`, `[table]`). A read the gate accepts is a
// read these checks must scope.
func tableReadRe(table string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:\b(?:from|join)\s+|,\s+)(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:["\[])?` +
		regexp.QuoteMeta(table) + `(?:["\]])?`)
}

// tableAliasAfter matches the alias a read may carry (AS-spelled or bare).
var tableAliasAfter = regexp.MustCompile(`(?i)^\s+(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*)`)

// tableReadAliases returns the alias of EVERY FROM/JOIN/comma read of table
// in sql — the table's own name when the read carries no alias (that is how
// an unaliased read's columns are referenced), and a keyword swallowed by the
// optional-alias group is not an alias (notAlias, the gate's own list). The
// list is per OCCURRENCE, so a table read twice under two aliases has both
// checked: the rule this feeds is that every read is keyed, not that one is.
func tableReadAliases(sql, table string) []string {
	re := tableReadRe(table)
	var out []string
	for _, loc := range re.FindAllStringIndex(sql, -1) {
		alias := strings.ToLower(table)
		if m := tableAliasAfter.FindStringSubmatch(sql[loc[1]:]); m != nil && !notAlias[strings.ToLower(m[1])] {
			alias = strings.ToLower(m[1])
		}
		out = append(out, alias)
	}
	return out
}

// allReadsKeyed is the universal half: every read of every table in others
// (a comma-joined list, matchKeyedOthers' spelling) must have its alias in
// keyed. A table the whole-word scan found but whose read these checks cannot
// scope at all is NOT keyed — a verdict cannot be proved about a read that
// was never located, and accepting it would reinstate the existential hole.
func allReadsKeyed(sql, others string, keyed map[string]bool) bool {
	for _, tb := range strings.Split(others, ", ") {
		if tb == "" {
			continue
		}
		aliases := tableReadAliases(sql, tb)
		if len(aliases) == 0 {
			return false
		}
		for _, alias := range aliases {
			if !keyed[alias] {
				return false
			}
		}
	}
	return true
}

// allKeyedToRefs is keyedToRefRows' universal replacement: a statement's
// match-keyed rows must ALL be keyed to its folded references
// (<alias>.match_id = <ref>.match_id, either order, directly or through
// other match_id equalities) — the shape a fold joining raw tables onto its
// own rows takes. It applies whether or not the statement reads matches:
// with no matches read it is the ONLY thing that can ready-filter those rows
// (the original no-matches rule), and when every matches read is an
// attribute join it is what covers the OTHER match-keyed reads the attribute
// exemption says nothing about (classifyPooledSeed).
//
// UNIVERSAL, not existential: every table others names, at every one of its
// reads, needs that key. One keyed table and one unkeyed table is a statement
// that pools the unkeyed table's rows — a failed match keeps its extracted
// rows, so they would fold into a ready match's value — and keyedToRefRows'
// "ANY keying equality exists" test accepted exactly that, contradicting its
// own doc.
func allKeyedToRefs(sql, others string, refAliases []string) bool {
	refs := make(map[string]bool, len(refAliases))
	for _, r := range refAliases {
		refs[strings.ToLower(r)] = true
	}
	keyed := keyedAliasClosure(sql, func(alias string) bool { return refs[alias] })
	return allReadsKeyed(sql, others, keyed)
}

// boundToMatchID reports whether one alias's rows are keyed to the :match_id
// bind, as written: `<alias>.match_id = :match_id` either way round, or the
// single-element `IN (:match_id)` spelling.
func boundToMatchID(sql, alias string) bool {
	a := regexp.QuoteMeta(alias)
	pats := []string{
		`(?i)\b` + a + `\.match_id\s*=\s*:match_id\b`,
		`(?i):match_id\s*=\s*` + a + `\.match_id\b`,
		`(?i)\b` + a + `\.match_id\s+in\s*\(\s*:match_id\s*\)`,
	}
	for _, p := range pats {
		if regexp.MustCompile(p).MatchString(sql) {
			return true
		}
	}
	// A projected keying: `X.match_id AS y` read back as `y = :match_id` —
	// y IS X.match_id, so the same statement keys X through its own alias.
	if m := regexp.MustCompile(`(?i)\b` + a + `\.match_id\s+(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*)`).FindStringSubmatch(sql); m != nil {
		y := regexp.QuoteMeta(m[1])
		for _, p := range []string{`(?i)\b` + y + `\s*=\s*:match_id\b`, `(?i):match_id\s*=\s*` + y + `\b`} {
			if regexp.MustCompile(p).MatchString(sql) {
				return true
			}
		}
	}
	return false
}

// unqualifiedMatchIDKey matches a keying to the :match_id bind that names no
// column qualifier (`WHERE match_id = :match_id`, `match_id IN (:match_id)`).
// SQLite rejects that spelling as ambiguous when more than one table in the
// block exposes match_id, so the read it follows is the read it keys; the
// attribution below pins it to that read rather than to the whole statement.
var unqualifiedMatchIDKey = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.])match_id\s*=\s*:match_id\b|(?:^|[^A-Za-z0-9_.])match_id\s+in\s*\(\s*:match_id\s*\)`)

// bareMatchIDEquality is a correlation on a bare match_id column
// (`… WHERE match_id = player_stats.match_id`): the bare side belongs to the
// read the equality follows, so it keys that read to the far side.
var bareMatchIDEquality = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.])match_id\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\.match_id\b`)

// genericAliasEquality is any equality between two qualified columns
// (a.x = b.y): the shape a join or a correlation restricts one read by
// another. It is the coverage edge of the one-match branch (see
// matchIDCoverage); the folded branches deliberately keep the narrower
// match_id-only rule their pins state.
var genericAliasEquality = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\.[A-Za-z_][A-Za-z0-9_]*\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\.[A-Za-z_][A-Za-z0-9_]*\b`)

// anyTableRead matches one FROM/JOIN/comma read of a table or CTE, capturing
// the name — the backward scan's unit for attributing a bare column to the
// read it belongs to.
var anyTableRead = regexp.MustCompile(`(?i)(?:\b(?:from|join)\s+|,\s+)(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:["\[])?([A-Za-z_][A-Za-z0-9_]*)(?:["\]])?`)

// projectedColumn matches a projection of a qualified column
// (`e.match_id AS mid`, `k.mid AS mid`), capturing the source; cteOwner
// finds the CTE definition (`name AS (`) such a projection sits in — the
// alias whose columns that projection defines.
var projectedColumn = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\.[A-Za-z_][A-Za-z0-9_]*\s+(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
var cteOwner = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\s+as\s*\(`)

// enclosingCTEAlias names the innermost `… AS (` definition a position sits
// in — the alias whose columns that projection defines.
func enclosingCTEAlias(sql string, pos int) string {
	alias := ""
	for _, loc := range cteOwner.FindAllStringSubmatchIndex(sql[:pos], -1) {
		alias = strings.ToLower(sql[loc[2]:loc[3]])
	}
	return alias
}

// lastReadAliasBefore names the alias of the last read of table before pos
// (the table's own name when that read carries no alias) — the read a bare
// `match_id` at pos belongs to.
func lastReadAliasBefore(sql string, pos int) string {
	alias := ""
	for _, loc := range anyTableRead.FindAllStringSubmatchIndex(sql[:pos], -1) {
		alias = strings.ToLower(sql[loc[2]:loc[3]])
		if m := tableAliasAfter.FindStringSubmatch(sql[loc[1]:pos]); m != nil && !notAlias[strings.ToLower(m[1])] {
			alias = strings.ToLower(m[1])
		}
	}
	return alias
}

// matchIDCoverage is the one-match branch's coverage map: every alias whose
// rows are the bound match's rows. It is seeded by a keying to :match_id —
// the qualified spellings (boundToMatchID, including a projected
// `X.match_id AS y` read back as `y = :match_id`) and the unqualified
// spelling, attributed to the read it follows — and grown along equalities
// to an already-covered alias (a join fetches its rows from the covered
// side; a correlation on a bare match_id keys the read it belongs to).
//
// Residual, accepted (the same text-search cause as attributeJoinOnRef's and
// readyFilterIsCoLocated's): an equality to a covered alias does not have to
// be match-scoped — `A.steam_id = B.steam_id` with B covered would cover A
// even though A's other matches' rows share that player. The check's job
// here is the shape the rule forbids outright: a match-keyed read connected
// to nothing the bind reaches, which is a pool.
func matchIDCoverage(sql, others string) map[string]bool {
	cov := map[string]bool{}
	seed := func(alias string) {
		if alias != "" {
			cov[alias] = true
		}
	}
	for _, m := range aliasMatchID.FindAllStringSubmatch(sql, -1) {
		if boundToMatchID(sql, strings.ToLower(m[1])) {
			seed(strings.ToLower(m[1]))
		}
	}
	for _, tb := range strings.Split(others, ", ") {
		if tb == "" {
			continue
		}
		for _, alias := range tableReadAliases(sql, tb) {
			if boundToMatchID(sql, alias) {
				seed(alias)
			}
		}
	}
	for _, loc := range unqualifiedMatchIDKey.FindAllStringIndex(sql, -1) {
		seed(lastReadAliasBefore(sql, loc[0]))
	}
	var edges [][2]string
	for _, m := range genericAliasEquality.FindAllStringSubmatch(sql, -1) {
		edges = append(edges, [2]string{strings.ToLower(m[1]), strings.ToLower(m[2])})
	}
	for _, m := range bareMatchIDEquality.FindAllStringSubmatchIndex(sql, -1) {
		far := strings.ToLower(sql[m[2]:m[3]])
		edges = append(edges, [2]string{lastReadAliasBefore(sql, m[0]), far})
	}
	// A CTE's own columns are whatever its body projected
	// (`ev AS (SELECT … e.match_id AS match_id …)`: ev.match_id IS
	// e.match_id), so the CTE's alias reaches the body's read.
	for _, m := range projectedColumn.FindAllStringSubmatchIndex(sql, -1) {
		if owner := enclosingCTEAlias(sql, m[0]); owner != "" {
			edges = append(edges, [2]string{owner, strings.ToLower(sql[m[2]:m[3]])})
		}
	}
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			a, b := e[0], e[1]
			if a == "" || b == "" {
				continue
			}
			if cov[a] && !cov[b] {
				cov[b], changed = true, true
			}
			if cov[b] && !cov[a] {
				cov[a], changed = true, true
			}
		}
	}
	return cov
}

// allKeyedToMatchID is allKeyedToRefs' one-match twin: the seed binds
// :match_id, so the set of matches is that one match — but only if every
// match-keyed read is covered by it. bindsMatchID proved the bind is PRESENT,
// not that the reads are keyed to it, so a seed binding :match_id in its
// projection while comma-joining an unkeyed match-keyed table pooled every
// match and was swept past before any pool check ran.
func allKeyedToMatchID(sql, others string) bool {
	return allReadsKeyed(sql, others, matchIDCoverage(sql, others))
}

// errAttributeOnlyReads is readyFilterOnPoolReads' verdict when every read of
// matches in the statement is an attribute join onto folded reference rows:
// none of them pools, so there is no pool read to carry the predicate.
var errAttributeOnlyReads = errors.New("every read of matches is an attribute join onto folded reference rows")

// readyFilterIsCoLocated is the sweep's predicate check: the ready predicate
// has to sit where it actually filters — attached to a real read of matches,
// in that read's own FROM/JOIN region — not merely appear somewhere in the
// statement. It rejects three shapes: a statement that pools over match-keyed
// tables without reading matches at all (the predicate cannot be filtering
// the pool), a LEFT JOIN of matches (a nullable join keeps the row regardless
// of the predicate, so a predicate written on it filters nothing), and a
// predicate attached to no matches read at all.
//
// Deliberately NOT per-ref: a statement may read matches more than once —
// the pool filter in one CTE, a tick-rate lookup join in another — and only
// the filtering read carries the predicate. Requiring it on every read
// rejects statements that filter correctly. Residual, accepted: a predicate
// inside a subquery unrelated to the pool reads (textually after a matches
// read) would still pass — catching that needs SQL parsing, not a check.
func readyFilterIsCoLocated(sql string) error {
	return readyFilterOnPoolReads(sql, nil)
}

// readyFilterOnPoolReads is readyFilterIsCoLocated with the folded-seed
// exemption: refAliases (nil for a statement with no metric('…') references)
// names the fold's aliases, and a matches read joined ON <matches>.id =
// <ref>.match_id is skipped as an attribute lookup (attributeJoinOnRef) —
// its rows come from the already-ready-filtered fold. When every matches
// read is such an attribute read it returns errAttributeOnlyReads, the
// caller's signal that the statement pools nothing itself.
func readyFilterOnPoolReads(sql string, refAliases []string) error {
	if leftJoinMatches.MatchString(sql) {
		return errors.New("reads matches with a LEFT JOIN: a nullable join cannot filter the pool")
	}
	refs := matchesRef.FindAllStringSubmatchIndex(sql, -1)
	if len(refs) == 0 {
		return errors.New("never reads matches: the ready predicate cannot be filtering the pool")
	}
	poolReads := 0
	for _, ref := range refs {
		// The region is this read's own join/from region: from the end of
		// the matches item to the next JOIN (or the end of the statement).
		end := len(sql)
		if loc := joinKeyword.FindStringIndex(sql[ref[1]:]); loc != nil {
			end = ref[1] + loc[0]
		}
		region := sql[ref[1]:end]
		alias := matchesReadAlias(sql, ref[2], ref[3])
		if refAliases != nil && attributeJoinOnRef(region, alias, refAliases) {
			continue
		}
		poolReads++
		if strings.Contains(region, "status = 'ready'") {
			return nil
		}
	}
	if poolReads == 0 {
		return errAttributeOnlyReads
	}
	return errors.New("reads matches, but no read of it carries the ready predicate in its own join/from region")
}

// TestPooledCareerSeedsCarryTheReadyPredicate is the mechanical sweep that
// keeps the migration honest: every builtin statement that pools over
// match-keyed raw tables — folded or not, not bound to one match — has to
// carry the ready predicate where it filters (readyFilterIsCoLocated) — the
// one spelling, readyMatchCond. A seed that joins none of those tables,
// folds metric('…') WITHOUT pooling raw rows itself (refScopeSQL filters
// that fold; classifyPooledSeed's attribute-join rule decides), or reads
// exactly one match (:match_id) is out of scope by construction, and says so
// here rather than by being missed.
func TestPooledCareerSeedsCarryTheReadyPredicate(t *testing.T) {
	s := openMem(t)
	metrics, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	checked, folded, oneMatch, noPool := 0, 0, 0, 0
	for _, m := range metrics {
		if m.Origin != "builtin" {
			// Deliberate: the ready-pool ruling binds the SHIPPED
			// statements. Pooled USER SQL is not ready-filtered either
			// (like the bot filter: an accepted footgun — AGENTS, user
			// metrics), so the sweep stays builtin-only and says so.
			continue
		}
		bucket, poolSQL, err := classifyPooledSeed(m)
		switch bucket {
		case "folded":
			folded++
		case "one-match":
			oneMatch++
		case "no-pool":
			noPool++
		case "checked":
			checked++
			if err != nil {
				t.Errorf("%s pools over match-keyed tables (%s): %v:\n%s",
					m.Name, matchedTables(poolSQL, matchKeyedPoolTables), err, m.RunExpr)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the sweep matched no pooled statement; the table list or the filters are wrong")
	}
	t.Logf("pooled statements checked: %d (folding metric('…'): %d, one-match: %d, no match-keyed table: %d)",
		checked, folded, oneMatch, noPool)
}

// bindsMatchID reports whether the statement really BINDS :match_id — from
// the lexer's tokens (StatementBinds, the gate's own spelling), not from a
// substring search: a ':match_id' inside a string literal is not a bind, and
// a seed carrying one still pools matches and must be checked. The check
// reads the RUN form, since a macro's body may carry the bind the seed text
// never spells.
func bindsMatchID(runExpr string) bool {
	for _, b := range StatementBinds(runExpr) {
		if b == ":match_id" {
			return true
		}
	}
	return false
}

// matchKeyedOthers names the match-keyed tables sql reads OTHER than matches
// itself: the reads the attribute-join exemption cannot cover, because that
// exemption says only that the matches read fetches its row from the fold.
// "" means matches is the statement's only match-keyed read.
func matchKeyedOthers(sql string) string {
	var out []string
	for _, tb := range strings.Split(matchedTables(sql, matchKeyedPoolTables), ", ") {
		if tb != "" && tb != "matches" {
			out = append(out, tb)
		}
	}
	return strings.Join(out, ", ")
}

// classifyPooledSeed is the sweep's decision for one builtin statement,
// extracted so a synthetic seed fixture can pin it. It returns the bucket the
// statement fell into ("folded", "one-match", "no-pool", "checked"), the SQL
// the pool check ran on, and that check's error for a checked statement.
func classifyPooledSeed(m models.MetricRow) (bucket, poolSQL string, err error) {
	poolSQL = metricRefCall.ReplaceAllString(m.RunExpr, "")
	if bindsMatchID(m.RunExpr) {
		// One match's rows: a match-scoped read, not a pool — but only
		// when every match-keyed read is actually keyed to that bind.
		// bindsMatchID proves the bind is present (the lexer's tokens), not
		// that the reads are keyed to it, so the same per-table keying the
		// folded branches require runs here, against :match_id.
		if others := matchKeyedOthers(poolSQL); others != "" && !allKeyedToMatchID(poolSQL, others) {
			return "checked", poolSQL, fmt.Errorf(
				"binds :match_id but reads match-keyed tables (%s) that are not all keyed to it: the statement pools matches", others)
		}
		return "one-match", poolSQL, nil
	}
	if !touchesAnyOfTables(poolSQL, matchKeyedPoolTables) {
		return "no-pool", poolSQL, nil
	}
	// Either FORM counts as folding: a seed folded through a macro that
	// EMITS metric('…') ({{SUM_STORED:…}}, {{RATIO_STORED:…}},
	// {{EXISTS_STORED:…}} in seed_macros.go) has the reference only in its
	// run form — testing the seed text alone would send a correct
	// attribute-join seed down the checked path with no ref aliases and
	// reject it.
	if !strings.Contains(m.Expr, "metric('") && !strings.Contains(m.RunExpr, "metric('") {
		return "checked", poolSQL, readyFilterIsCoLocated(poolSQL)
	}
	// A FOLDED seed that pools raw match-keyed tables itself: refScopeSQL
	// ready-filters the fold (metric('…')'s rows), but a table the
	// statement reads in its own FROM/JOIN pools rows the fold never
	// touches — skipping the check here would serve non-ready matches
	// fresh. The exemption is the attribute-join rule: a matches read
	// joined ON <matches>.id = <ref>.match_id fetches the match FROM the
	// fold's row (career_record_*_match's shape), and those rows are
	// already ready-filtered, so it pools nothing. The exemption covers
	// only the MATCHES reads: any OTHER match-keyed table the statement
	// reads must be keyed to the fold the same way the no-matches rule
	// requires (allKeyedToRefs), because the attribute join says nothing
	// about how those rows are restricted. A statement with no read of
	// matches is exempt only under that same keying; anything else has a
	// pool nothing can ready-filter.
	if !matchesRef.MatchString(poolSQL) {
		if others := matchKeyedOthers(poolSQL); others == "" || allKeyedToRefs(poolSQL, others, foldedRefAliases(m.RunExpr)) {
			return "folded", poolSQL, nil
		}
		return "checked", poolSQL, errors.New("reads match-keyed tables but never reads matches: the ready predicate cannot be filtering the pool")
	}
	err = readyFilterOnPoolReads(poolSQL, foldedRefAliases(m.RunExpr))
	if errors.Is(err, errAttributeOnlyReads) {
		if others := matchKeyedOthers(poolSQL); others != "" && !allKeyedToRefs(poolSQL, others, foldedRefAliases(m.RunExpr)) {
			return "checked", poolSQL, fmt.Errorf(
				"folds metric('…') but reads match-keyed tables (%s) that are keyed neither to the fold nor to a ready-filtered read of matches", others)
		}
		return "folded", poolSQL, nil
	}
	return "checked", poolSQL, err
}

// touchesAnyOfTables reports whether sql reads any of the named tables.
func touchesAnyOfTables(sql string, tables []string) bool {
	return matchedTables(sql, tables) != ""
}

// tableWordRe is each pool table as a WHOLE word. A bare substring test
// counted a CTE named players_agg as reading players (a phantom pool that
// would drag a statement into the check) and a view name containing the
// table (map_matches) as reading matches; the whole-word test matches only
// the table itself.
var tableWordRe = func() map[string]*regexp.Regexp {
	out := make(map[string]*regexp.Regexp, len(matchKeyedPoolTables))
	for _, tb := range matchKeyedPoolTables {
		out[tb] = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(tb) + `\b`)
	}
	return out
}()

// matchedTables names the first of the tables sql reads, for the failure text.
func matchedTables(sql string, tables []string) string {
	var hit []string
	for _, tb := range tables {
		re, ok := tableWordRe[tb]
		if !ok {
			re = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(tb) + `\b`)
		}
		if re.MatchString(sql) {
			hit = append(hit, tb)
		}
	}
	return strings.Join(hit, ", ")
}

// TestFoldedSeedWithRawPoolCarriesTheReadyPredicate pins the folded half of
// the sweep: a seed that folds metric('…') AND pools raw match-keyed tables
// itself must still carry the ready predicate where its own pool filters —
// refScopeSQL filters the fold, not the statement's own reads. The fixture
// is such a seed (a career statement joining player_stats onto its fold and
// matches as the pool); with the predicate the sweep passes, and removing it
// from the join must turn the sweep red. The fold's own attribute-join shape
// (career_record_*_match: matches fetched FROM the ref's row) is exempt —
// see attributeJoinOnRef — and is covered by the sweep staying green over
// the shipped seeds.
func TestFoldedSeedWithRawPoolCarriesTheReadyPredicate(t *testing.T) {
	const withPredicate = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id AND ps.steam_id = m.subject_key` +
		` JOIN matches AS mt ON mt.id = ps.match_id AND mt.status = 'ready'`
	const withoutPredicate = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id AND ps.steam_id = m.subject_key` +
		` JOIN matches AS mt ON mt.id = ps.match_id`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "folded_pool_with_predicate", Origin: "builtin", Expr: withPredicate, RunExpr: withPredicate,
	})
	if bucket != "checked" || err != nil {
		t.Errorf("folded seed WITH its ready predicate: bucket %q, err %v; want the sweep to check it and pass", bucket, err)
	}
	bucket, _, err = classifyPooledSeed(models.MetricRow{
		Name: "folded_pool_without_predicate", Origin: "builtin", Expr: withoutPredicate, RunExpr: withoutPredicate,
	})
	if bucket != "checked" {
		t.Errorf("folded seed WITHOUT its ready predicate: bucket %q; want it in scope (it pools raw rows itself)", bucket)
	}
	if err == nil {
		t.Errorf("a folded seed with no ready predicate on its own pool passed the sweep:\n%s", withoutPredicate)
	}
}

// TestFoldedAttributeJoinStillRequiresOtherReadsKeyedToTheFold pins the
// generalized folded-seed rule: the attribute-join exemption covers the
// MATCHES reads only, because its rationale proves only that THOSE rows come
// from the already-ready-filtered fold. Any OTHER match-keyed table the
// statement reads must be keyed to the fold (keyedToRefRows) or carry a
// ready-filtered matches read — otherwise a comma-joined raw table counts
// every match's rows, ready or not, and serves non-ready matches fresh. The
// shipped attribute-only shape (career_record_*_match: matches fetched from
// the fold's row, no other match-keyed read) stays exempt — asserted here
// rather than assumed.
func TestFoldedAttributeJoinStillRequiresOtherReadsKeyedToTheFold(t *testing.T) {
	const attributePlusUnkeyedPool = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN matches mt ON mt.id = m.match_id` +
		`, player_stats ps WHERE ps.steam_id = :steam_id`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "attribute_join_unkeyed_pool", Origin: "builtin",
		Expr: attributePlusUnkeyedPool, RunExpr: attributePlusUnkeyedPool,
	})
	if bucket != "checked" {
		t.Errorf("attribute join over an unkeyed comma-joined pool: bucket %q, want checked (the exemption covers the matches reads only)", bucket)
	}
	if err == nil {
		t.Errorf("a folded seed pooling unkeyed player_stats passed the sweep:\n%s", attributePlusUnkeyedPool)
	}

	// The shipped shape must stay exempt after that tightening: an attribute
	// matches read and NO other match-keyed table.
	s := openMem(t)
	seed, err := s.GetMetricByName("career_record_most_kills_match")
	if err != nil {
		t.Fatalf("GetMetricByName(career_record_most_kills_match): %v", err)
	}
	bucket, _, err = classifyPooledSeed(seed)
	if bucket != "folded" || err != nil {
		t.Errorf("career_record_most_kills_match: bucket %q, err %v; want folded (attribute matches read, no other match-keyed read)", bucket, err)
	}

	// The keying requirement is UNIVERSAL, in BOTH folded acceptance sites.
	// keyedToRefRows asked whether ANY keying equality exists, so a seed with
	// one fold-keyed table and others unkeyed passed the no-matches branch AND
	// pass-5's attribute branch — the kill_tags rows of every non-ready match
	// would pool into a ready match's value (a failed match keeps its
	// extracted rows). The third fixture is the over-rejection guard: both
	// other tables keyed must still fold.
	const oneKeyedOneUnkeyed = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id` +
		`, kill_tags AS kt WHERE kt.kind = 'trade'`
	const attributeJoinAndOneKeyedOneUnkeyed = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id` +
		` JOIN matches mt ON mt.id = m.match_id` +
		`, kill_tags AS kt WHERE kt.kind = 'trade'`
	const attributeJoinAndAllKeyed = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id` +
		` JOIN kill_tags AS kt ON kt.match_id = m.match_id` +
		` JOIN matches mt ON mt.id = m.match_id`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"no matches read, one table keyed and one not", oneKeyedOneUnkeyed, "checked", true},
		{"attribute matches read, one table keyed and one not", attributeJoinAndOneKeyedOneUnkeyed, "checked", true},
		{"attribute matches read, every other table keyed", attributeJoinAndAllKeyed, "folded", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "keyed_universal", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket {
				t.Errorf("bucket %q, want %q:\n%s", bucket, tc.wantBucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep accepted a seed with an unkeyed match-keyed read:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a seed whose every match-keyed read is keyed: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestMacroFoldedSeedWithAttributeJoinIsFolded pins the fold detection's
// other half: a seed whose SEED form carries no metric(' call — a STORED
// macro ({{MAP_DIM_SUM:…}}, whose body is one of the macros that EMIT
// metric('…') AS <alias>) expands to it only in the run form — still folds,
// so its attribute matches join gets the exemption. Testing the seed form
// alone sent such a seed down the checked path with no ref aliases and
// rejected a correct statement.
func TestMacroFoldedSeedWithAttributeJoinIsFolded(t *testing.T) {
	const seedForm = `SELECT r.subject_key AS subject_key, r.dim AS dim, SUM(r.value) AS value` +
		` FROM {{MAP_DIM_SUM:match_kills}}` +
		` JOIN matches mt ON mt.id = r.match_id` +
		` GROUP BY r.subject_key, r.dim`
	const runForm = `SELECT r.subject_key AS subject_key, r.dim AS dim, SUM(r.value) AS value` +
		` FROM metric('match_kills') AS r` +
		` JOIN matches mt ON mt.id = r.match_id` +
		` GROUP BY r.subject_key, r.dim`

	if strings.Contains(seedForm, "metric('") {
		t.Fatal("the fixture's seed form must not spell metric(' — it stands for the macro-expanded reference")
	}
	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "macro_folded_attribute_join", Origin: "builtin", Expr: seedForm, RunExpr: runForm,
	})
	if bucket != "folded" || err != nil {
		t.Errorf("macro-folded seed with an attribute matches join: bucket %q, err %v; want folded", bucket, err)
	}
}

// TestStringLiteralMatchIDStillChecks pins the bucket rule's spelling: the
// one-match bucket comes from the lexer's bind tokens (StatementBinds), not
// from a substring search, so a ':match_id' inside a STRING LITERAL is not a
// bind. Such a statement pools matches like any other and must be checked —
// a substring test bucketed it "one-match" and skipped the sweep entirely.
func TestStringLiteralMatchIDStillChecks(t *testing.T) {
	const literalOnly = `SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value` +
		` FROM players WHERE steam_id = :steam_id AND note = ':match_id'`
	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "literal_match_id_pool", Origin: "builtin", Expr: literalOnly, RunExpr: literalOnly,
	})
	if bucket != "checked" {
		t.Errorf("a ':match_id' string literal bucketed the seed %q; want checked (it is not a bind, the statement pools)", bucket)
	}
	if err == nil {
		t.Errorf("the literal-only seed was accepted without a ready-filtered read of matches:\n%s", literalOnly)
	}
}

// TestReadyFilterIsCoLocated is the direct table-driven pin for the sweep's
// predicate check — it was previously exercised only incidentally by the
// sweep over the shipped seeds, so a hole in the text matching (a LEFT OUTER
// JOIN slipping past the rejection, a comma-joined matches read never
// matching at all) had no fixture to fail. The refs field runs the same
// table through readyFilterOnPoolReads with a fold's aliases, which is where
// attributeJoinOnRef's exemption (and its accepted residual) applies.
func TestReadyFilterIsCoLocated(t *testing.T) {
	cases := []struct {
		name    string
		sql     string
		wantErr bool
		refs    []string // nil = no fold (readyFilterIsCoLocated)
	}{
		{"predicate on the join's ON clause",
			`SELECT COUNT(*) FROM players p JOIN matches m ON m.id = p.match_id AND m.status = 'ready'`,
			false, nil},
		// The save gate resolves a quoted and a schema-qualified name to
		// the same table (metric_gate_test.go), so both are real reads of
		// matches this check must route: missing them sent the statement
		// down the no-matches branch (over-invalidation when its matches
		// read carries the predicate, under-invalidation when it does not).
		{"quoted matches read carrying the predicate",
			`SELECT COUNT(*) FROM players p JOIN "matches" m ON m.id = p.match_id AND m.status = 'ready'`,
			false, nil},
		{"schema-qualified matches read carrying the predicate",
			`SELECT COUNT(*) FROM players p JOIN main.matches m ON m.id = p.match_id AND m.status = 'ready'`,
			false, nil},
		{"predicate in the statement's WHERE",
			`SELECT COUNT(*) FROM matches m WHERE m.status = 'ready'`,
			false, nil},
		{"LEFT OUTER JOIN cannot filter the pool",
			`SELECT COUNT(*) FROM players p LEFT OUTER JOIN matches m ON m.id = p.match_id AND m.status = 'ready'`,
			true, nil},
		{"comma-joined matches",
			`SELECT COUNT(*) FROM players p, matches m WHERE m.status = 'ready'`,
			false, nil},
		{"no ready predicate at all",
			`SELECT COUNT(*) FROM players p JOIN matches m ON m.id = p.match_id`,
			true, nil},
		// The accepted residual (documented on readyFilterIsCoLocated): a
		// predicate inside a NESTED query's WHERE, textually spanning the
		// pool join, passes even though it does not filter the outer pool.
		// Kept as a characterization of the accepted limitation, not as a
		// shape to emulate.
		{"predicate in a nested query spanning the pool join (accepted residual)",
			`SELECT COUNT(*) FROM players p JOIN matches m ON m.id = p.match_id` +
				` WHERE p.steam_id = :steam_id AND m.id IN (SELECT id FROM matches WHERE status = 'ready')`,
			false, nil},
		// The attribute-exemption TWIN of that residual (documented on
		// attributeJoinOnRef): the first arm pools matches with player_stats
		// and carries no ready predicate, but its region textually runs on
		// into the second arm, where `mt.id = m.match_id` sits — so the pool
		// read is exempted and the statement is accepted. Accepted as the
		// same residual (a text search cannot see statement structure); a
		// characterization of the limitation, not a shape to emulate.
		{"attribute equality in a later arm exempts an earlier pool read (accepted residual)",
			`SELECT COUNT(*) FROM matches mt, player_stats ps WHERE ps.steam_id = :steam_id` +
				` UNION ALL SELECT COUNT(*) FROM metric('x') AS m, matches mt WHERE mt.id = m.match_id`,
			false, []string{"m"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := readyFilterOnPoolReads(tc.sql, tc.refs)
			if errors.Is(err, errAttributeOnlyReads) {
				// Exempt: every matches read is an attribute join, so the
				// statement pools nothing itself — accepted, not rejected.
				err = nil
			}
			if tc.wantErr && err == nil {
				t.Errorf("accepted a statement the check must reject:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("rejected a correct statement: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestQuotedMatchesReadStillNeedsTheReadyPredicate pins the misroute the
// bare `matches` spelling caused: matchesRef missed a quoted read, so the
// statement was routed to the no-matches branch and accepted on its fold
// keying alone — a real pool read of matches that never had its predicate
// checked (under-invalidation). The fixture reads matches as a pool (its
// join condition keys to the raw table, not to the fold) with no ready
// predicate, which must be rejected whatever the matches read is called.
func TestQuotedMatchesReadStillNeedsTheReadyPredicate(t *testing.T) {
	const quotedPoolRead = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats AS ps ON ps.match_id = m.match_id` +
		` JOIN "matches" mt ON mt.id = ps.match_id`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "quoted_matches_pool_read", Origin: "builtin",
		Expr: quotedPoolRead, RunExpr: quotedPoolRead,
	})
	if bucket != "checked" {
		t.Errorf("quoted matches pool read with no predicate: bucket %q, want checked (the read must route to the predicate check)", bucket)
	}
	if err == nil {
		t.Errorf("a folded seed pooling matches through a quoted read passed the sweep:\n%s", quotedPoolRead)
	}
}

// TestOneMatchSeedRequiresEveryMatchKeyedReadKeyedToTheBind pins the one-match
// bucket's half of the same rule: bindsMatchID proves the :match_id bind is
// PRESENT (from the lexer's tokens), not that every match-keyed read is keyed
// to it. A seed binding :match_id while comma-joining an unkeyed match-keyed
// table pools every match and used to be swept past before any pool check
// ran — the kill_tags rows of other matches would fold into this match's
// value.
func TestOneMatchSeedRequiresEveryMatchKeyedReadKeyedToTheBind(t *testing.T) {
	const matchIDBindWithUnkeyedTable = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats AS ps, kill_tags AS kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = 'trade'`
	const matchIDBindWithKeyedTable = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats AS ps, kill_tags AS kt` +
		` WHERE ps.match_id = :match_id AND kt.match_id = :match_id AND kt.kind = 'trade'`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"an unkeyed match-keyed table beside the bind", matchIDBindWithUnkeyedTable, "checked", true},
		{"every match-keyed read keyed to the bind", matchIDBindWithKeyedTable, "one-match", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "match_id_bind_keying", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket {
				t.Errorf("bucket %q, want %q:\n%s", bucket, tc.wantBucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep bucketed a pooling seed one-match and never checked it:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a one-match seed whose reads are keyed to the bind: %v:\n%s", err, tc.sql)
			}
		})
	}
}
