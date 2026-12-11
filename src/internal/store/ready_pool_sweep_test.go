package store

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"testing"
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
// AS-aliased).
var matchesRef = regexp.MustCompile(`(?i)\b(?:from|join)\s+matches\b`)

// leftJoinMatches matches a LEFT JOIN of matches: a nullable join cannot
// filter the pool, so a ready predicate written on it would not restrict
// the rows a statement counts.
var leftJoinMatches = regexp.MustCompile(`(?i)\bleft\s+join\s+matches\b`)

// joinKeyword finds the next JOIN after a matches read: the region between
// them is that join's ON clause plus whatever clause precedes the next join.
var joinKeyword = regexp.MustCompile(`(?i)\bjoin\b`)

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
	if leftJoinMatches.MatchString(sql) {
		return errors.New("reads matches with a LEFT JOIN: a nullable join cannot filter the pool")
	}
	refs := matchesRef.FindAllStringSubmatchIndex(sql, -1)
	if len(refs) == 0 {
		return errors.New("never reads matches: the ready predicate cannot be filtering the pool")
	}
	for _, ref := range refs {
		// The region is this read's own join/from region: from the end of
		// the matches item to the next JOIN (or the end of the statement).
		end := len(sql)
		if loc := joinKeyword.FindStringIndex(sql[ref[1]:]); loc != nil {
			end = ref[1] + loc[0]
		}
		if strings.Contains(sql[ref[1]:end], "status = 'ready'") {
			return nil
		}
	}
	return errors.New("reads matches, but no read of it carries the ready predicate in its own join/from region")
}

// TestPooledCareerSeedsCarryTheReadyPredicate is the mechanical sweep that
// keeps the migration honest: every builtin statement that pools over
// match-keyed raw tables (no metric('…') fold, not bound to one match) has to
// carry the ready predicate where it filters (readyFilterIsCoLocated) — the
// one spelling, readyMatchCond. A seed that joins none of those tables,
// folds metric('…') (refScopeSQL filters that fold) or reads exactly one
// match (:match_id) is out of scope by construction, and says so here rather
// than by being missed.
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
		if strings.Contains(m.Expr, "metric('") {
			// The fold reads per-match rows through metric('…'), and
			// refScopeSQL's pooled arms are ready-only — the other half of
			// this rule, pinned where that predicate lives.
			folded++
			continue
		}
		if strings.Contains(m.RunExpr, ":match_id") {
			// One match's rows: a match-scoped read, not a pool. The check
			// reads the RUN form, since a macro's body may carry the bind
			// the seed text never spells.
			oneMatch++
			continue
		}
		// A metric('…') call names a stored metric, not the table its name
		// happens to spell; the fold itself is filtered by refScopeSQL.
		poolSQL := metricRefCall.ReplaceAllString(m.RunExpr, "")
		if !touchesAnyOfTables(poolSQL, matchKeyedPoolTables) {
			noPool++
			continue
		}
		checked++
		if err := readyFilterIsCoLocated(poolSQL); err != nil {
			t.Errorf("%s pools over match-keyed tables (%s): %v:\n%s",
				m.Name, matchedTables(poolSQL, matchKeyedPoolTables), err, m.RunExpr)
		}
	}
	if checked == 0 {
		t.Fatal("the sweep matched no pooled statement; the table list or the filters are wrong")
	}
	t.Logf("pooled statements checked: %d (folding metric('…'): %d, one-match: %d, no match-keyed table: %d)",
		checked, folded, oneMatch, noPool)
}

// touchesAnyOfTables reports whether sql reads any of the named tables.
func touchesAnyOfTables(sql string, tables []string) bool {
	return matchedTables(sql, tables) != ""
}

// matchedTables names the first of the tables sql reads, for the failure text.
func matchedTables(sql string, tables []string) string {
	var hit []string
	for _, tb := range tables {
		if strings.Contains(sql, tb) {
			hit = append(hit, tb)
		}
	}
	return strings.Join(hit, ", ")
}
