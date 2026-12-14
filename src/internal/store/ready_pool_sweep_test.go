// The ready-pool sweep: the mechanical gate that keeps builtin metric SQL
// honest against the owner's ruling that only ready matches count in pooled
// values.
//
// THE RULE (stated in full here; the next audit pass checks against exactly
// this text):
//
//	every match-keyed read is restricted to ready matches — by keying to a
//	ready-filtered read (fold ref or predicate-carrying matches read), or by
//	its own predicate; coverage edges count only where they restrict rows
//	(conjunctive, key-shaped, same-block).
//
// Read piece by piece: a match-keyed read is a read of any table whose rows
// each belong to exactly one match (matchKeyedPoolTables, minus the
// declared exemptions in staticPoolExempt). "Restricted to ready matches"
// means that read cannot yield a non-ready match's rows: either it is KEYED
// — grown through coverage (refKeyedCoverage / matchIDCoverage /
// readyCoverage) to a read whose rows are already known ready — or it
// carries the ready predicate itself where it filters (a matches read's own
// join/from region or its query block's WHERE; readyFilterOnPoolReads).
// "Coverage edges count only where they restrict rows": an equality grows
// coverage only from a CONJUNCTIVE WHERE/ON/HAVING position (restrictsRows —
// no OR can satisfy the clause without it), and only when it is KEY-SHAPED
// (keyShaped — it decides which match a row belongs to) in the SAME query
// block (resolved at the equality's block, never a sibling arm's alias).
// A SELECT-list, ORDER-BY or OR-branch equality shares values; it restricts
// nothing and grows nothing.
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

// staticPoolExempt names the metric-readable tables a pooled statement may
// read WITHOUT the ready predicate, by declaration: `weapons` is reference
// data (no match_id — its rows belong to the weapon list, not a match), the
// zone tables are map-keyed (a row belongs to a map's zone set), and
// `player_career` is the cross-match career rollup (one row per player; the
// rollup builder folds the ready pool into it). Every other readable table
// is match-keyed — each row belongs to exactly one match — so a statement
// that folds one of them counts matches, and only ready matches count (the
// owner ruling). The set is declared rather than derived because "these rows
// are not a match's" is a fact about the schema the code states once, here.
var staticPoolExempt = map[string]bool{
	"weapons":                 true,
	"zone_sets":               true,
	"zone_set_zones":          true,
	"zone_set_overrides":      true,
	"zone_set_override_zones": true,
	"map_zone_selection":      true,
	// player_career is the cross-match career rollup: one row per PLAYER
	// (no match_id), so a statement reading it counts players, not matches.
	// Its ready filtering happens where the rollup is built — the stored win
	// streak folds ready matches only (rebuildCareer), which is what keeps a
	// reader of that column on the owner's "only ready matches count" ruling.
	"player_career": true,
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

// ---------------------------------------------------------------------------
// Token-scoped location.
//
// Every check below locates reads, aliases, keyings and edges from the
// lexer's TOKENS (lexSQL — the save gate's own tokenizer, which drops
// comments and string literals so they can never become tokens), never from
// raw text. This replaced a regex-over-text layer whose defects shared one
// root: text has no structure. A comment between FROM and the table hid the
// read (`FROM /* c */ kill_tags`); a `, table` inside a function call, a
// string or a comment conjured a read that does not exist
// (`COALESCE(x, players.name)`); and coverage maps keyed by alias NAME were
// grown anywhere in the statement, so two UNION arms aliasing different
// tables `ps` shared one entry and arm 2 pooled every match's rows.
//
// Structure comes from two derivations over the tokens:
//
//   - query BLOCKS: a paren group, split at UNION/INTERSECT/EXCEPT. Each
//     block knows its enclosing block, so an alias occurrence resolves
//     lexically — innermost block first — to the block whose read DEFINES
//     it. Two sibling arms defining the same alias are two different
//     definitions; a subquery referencing an outer alias reaches it by
//     walking out. A node is one (alias, defining block) pair, which is what
//     makes coverage per-definition instead of per-name.
//   - READS: one FROM/JOIN/comma/IN source item each, mirroring the save
//     gate's own grammar (fromList/item in metric_gate.go), with the item's
//     alias, byte span, defining block and join kind. A read the gate
//     accepts is a read these checks see; a table named only inside a
//     comment or a string is not a read at all.
// ---------------------------------------------------------------------------

// aliasNode is one alias DEFINITION: the alias as spelled in one query
// block. Coverage attaches to definitions, never to bare names — that is
// what the block scoping buys.
type aliasNode struct {
	alias string
	block int
}

// scopeBlock is one query block: the tokens inside one paren group, split
// at set operations. parent is the block that contains the group's opening
// parenthesis (-1 at the top) — the lexical chain an alias occurrence walks
// to find its definition.
type scopeBlock struct {
	parent int
	group  int
	arm    int
	start  int // byte offset of the block's first token
	end    int // byte offset just past the block's last token
}

// scopeRead is one FROM/JOIN/comma/IN source item: the table it names
// (lower-case, unquoted; "" only for an alias-only item left behind where a
// metric('…') call was stripped), the alias columns reference it by (the
// table's own name when none is written), the block that defines it, the
// item's byte span, and the join that introduced it.
type scopeRead struct {
	table    string
	alias    string
	block    int
	start    int
	end      int
	leftJoin bool // introduced by a LEFT [OUTER] JOIN
}

// sqlScope is one statement's token-scoped view: the lexer's tokens, each
// token's block, the blocks themselves and every source item.
type sqlScope struct {
	sql        string
	toks       []sqlTok
	blockOf    []int
	blocks     []scopeBlock
	cteGroup   []string // per paren group: the CTE name whose body it is ("" otherwise)
	parenGroup map[int]int
	reads      []scopeRead
	defs       map[string][]int // alias -> defining blocks
	match      []int            // index of the matching ')' for every '(' (-1 if none)
	openOf     []int            // index of the matching '(' for every ')' (-1 if none)
	lexed      bool
}

// lowerTok lower-cases an identifier token, unquoting a "double-quoted"
// spelling (doubled quotes unescaped) — the same resolution the gate's
// tableResolver.name applies, so `"matches"` and `matches` name one table.
func lowerTok(t sqlTok) string {
	s := t.text
	if strings.HasPrefix(s, `"`) && len(s) >= 2 {
		s = strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	}
	return strings.ToLower(s)
}

func tokWord(t sqlTok) string { return strings.ToLower(t.text) }

// analyzeSQL derives the scope of one statement. When the lexer refuses the
// text nothing is located, and every check that consults the scope fails
// loud (a verdict cannot be proved about a statement that cannot be read).
func analyzeSQL(sql string) *sqlScope {
	sc := &sqlScope{sql: sql, defs: map[string][]int{}, parenGroup: map[int]int{}}
	toks, err := lexSQL(sql)
	if err != nil {
		return sc
	}
	sc.toks = toks
	sc.lexed = true
	sc.blockOf = make([]int, len(toks))

	// Paren matching (the gate's own first step): later steps skip balanced
	// groups through it.
	sc.match = make([]int, len(toks))
	sc.openOf = make([]int, len(toks))
	for i := range sc.match {
		sc.match[i] = -1
		sc.openOf[i] = -1
	}
	var pstack []int
	for i, t := range toks {
		switch t.text {
		case "(":
			pstack = append(pstack, i)
		case ")":
			if len(pstack) > 0 {
				open := pstack[len(pstack)-1]
				sc.match[open] = i
				sc.openOf[i] = open
				pstack = pstack[:len(pstack)-1]
			}
		}
	}

	// Blocks: one per (paren group, set-operation arm). groupParent[g] is
	// the block that contains group g's opening parenthesis — the parent of
	// every block inside g.
	blockKey := map[[2]int]int{}
	groupParent := []int{-1}
	groupArm := []int{0}
	sc.cteGroup = []string{""}
	curGroup, curBlock := 0, 0
	blockID := func(g, arm int) int {
		k := [2]int{g, arm}
		if id, ok := blockKey[k]; ok {
			return id
		}
		id := len(sc.blocks)
		blockKey[k] = id
		parent := -1
		if g > 0 {
			parent = groupParent[g]
		}
		sc.blocks = append(sc.blocks, scopeBlock{parent: parent, group: g, arm: arm, start: -1})
		return id
	}
	curBlock = blockID(0, 0)
	var groupStack []int
	for i, t := range toks {
		switch {
		case t.text == "(":
			sc.blockOf[i] = curBlock
			// A CTE body is `name AS (` — the gate's collectCTEs spelling:
			// an optional column list (`name (cols) AS (`), NOT and
			// MATERIALIZED between AS and the paren. The group's owner
			// alias names whose body it is.
			owner := ""
			k := i - 1
			for k >= 0 && toks[k].kind == 'i' &&
				(tokWord(toks[k]) == "materialized" || tokWord(toks[k]) == "not") {
				k--
			}
			if k >= 1 && toks[k].kind == 'i' && tokWord(toks[k]) == "as" {
				j := k - 1
				if toks[j].text == ")" {
					// `name (cols) AS (`: walk back to the column list's
					// opening paren, then take the name before it.
					depth := 0
					for ; j >= 0; j-- {
						if toks[j].text == ")" {
							depth++
						} else if toks[j].text == "(" {
							depth--
							if depth == 0 {
								break
							}
						}
					}
					if j >= 1 && toks[j-1].kind == 'i' {
						owner = lowerTok(toks[j-1])
					}
				} else if toks[j].kind == 'i' {
					owner = lowerTok(toks[j])
				}
			}
			groupParent = append(groupParent, curBlock)
			groupArm = append(groupArm, 0)
			sc.cteGroup = append(sc.cteGroup, owner)
			groupStack = append(groupStack, curGroup)
			curGroup = len(groupParent) - 1
			sc.parenGroup[toks[i].pos] = curGroup
			curBlock = blockID(curGroup, 0)
		case t.text == ")":
			sc.blockOf[i] = curBlock
			if len(groupStack) > 0 {
				curGroup = groupStack[len(groupStack)-1]
				groupStack = groupStack[:len(groupStack)-1]
				curBlock = blockID(curGroup, groupArm[curGroup])
			}
		case t.kind == 'i' && (tokWord(t) == "union" || tokWord(t) == "intersect" || tokWord(t) == "except"):
			sc.blockOf[i] = curBlock
			groupArm[curGroup]++
			curBlock = blockID(curGroup, groupArm[curGroup])
		default:
			sc.blockOf[i] = curBlock
		}
	}
	for i, b := range sc.blockOf {
		pos := toks[i].pos
		if sc.blocks[b].start < 0 {
			sc.blocks[b].start = pos
		}
		sc.blocks[b].end = pos + len(toks[i].text)
	}

	// Source items, mirroring the gate's grammar: a FROM list (its first
	// item, then comma items until a clause keyword or the enclosing ')'),
	// every JOIN target, and `IN <table>` operands. A stripped metric('…')
	// call leaves `AS m` (or a bare `m`) where the item was — that item
	// still DEFINES the ref alias, which is what coverage needs.
	aliasAt := func(j int) (string, int) {
		if j >= len(toks) {
			return "", j
		}
		if toks[j].kind == 'i' && tokWord(toks[j]) == "as" {
			if j+1 < len(toks) && toks[j+1].kind == 'i' {
				return lowerTok(toks[j+1]), j + 2
			}
			return "", j
		}
		// notAlias — the gate's own list — decides what may follow an item
		// without being its alias (USING, INDEXED, WHERE, … included).
		if toks[j].kind == 'i' && !notAlias[tokWord(toks[j])] {
			return lowerTok(toks[j]), j + 1
		}
		return "", j
	}
	itemAt := func(i, joinIdx int) int {
		if i >= len(toks) {
			return i
		}
		start := toks[i].pos
		block := sc.blockOf[i]
		lj := false
		if joinIdx >= 0 {
			switch {
			case joinIdx >= 1 && tokWord(toks[joinIdx-1]) == "left":
				lj = true
			case joinIdx >= 2 && tokWord(toks[joinIdx-1]) == "outer" && tokWord(toks[joinIdx-2]) == "left":
				lj = true
			}
		}
		record := func(table, alias string, end int) {
			sc.reads = append(sc.reads, scopeRead{
				table: table, alias: alias, block: block,
				start: start, end: end, leftJoin: lj,
			})
		}
		if toks[i].kind == 'i' && tokWord(toks[i]) == "as" && i+1 < len(toks) && toks[i+1].kind == 'i' {
			// The stripped ref's `AS m`.
			record("", lowerTok(toks[i+1]), toks[i+1].pos+len(toks[i+1].text))
			return i + 2
		}
		if toks[i].text == "(" {
			// A subquery: its own FROM resolves where it stands; only its
			// alias (if any) is a definition here.
			if sc.match[i] < 0 {
				return i + 1
			}
			j := sc.match[i] + 1
			if a, next := aliasAt(j); a != "" {
				record("", a, toks[next-1].pos+len(toks[next-1].text))
				return next
			}
			return j
		}
		if toks[i].kind != 'i' {
			return i + 1
		}
		name := lowerTok(toks[i])
		j := i + 1
		if j+1 < len(toks) && toks[j].text == "." && toks[j+1].kind == 'i' {
			name = lowerTok(toks[j+1])
			j += 2
		}
		if j < len(toks) && toks[j].text == "(" {
			// A table-valued function (metric('…') is already stripped).
			if sc.match[j] < 0 {
				return j + 1
			}
			j = sc.match[j] + 1
		}
		alias := name
		if a, next := aliasAt(j); a != "" {
			alias, j = a, next
		}
		record(name, alias, toks[j-1].pos+len(toks[j-1].text))
		return j
	}
	for i := 0; i < len(toks); i++ {
		if toks[i].kind != 'i' {
			continue
		}
		switch tokWord(toks[i]) {
		case "from":
			// `a IS [NOT] DISTINCT FROM b` compares values; it reads nothing.
			if i > 0 && toks[i-1].kind == 'i' && tokWord(toks[i-1]) == "distinct" {
				continue
			}
			j := itemAt(i+1, -1)
		fromWalk:
			for j < len(toks) {
				t := toks[j]
				switch {
				case t.text == "(":
					if sc.match[j] < 0 {
						j++
						continue
					}
					j = sc.match[j] + 1
				case t.text == ")":
					break fromWalk // the enclosing subquery ends the clause
				case t.text == ",":
					j = itemAt(j+1, -1)
				case t.kind == 'i' && fromEnd[tokWord(t)]:
					break fromWalk
				default:
					j++
				}
			}
		case "join":
			itemAt(i+1, i)
		case "in":
			// `x IN tbl` reads the table; `x IN (…)` is a list or a
			// subquery (its own FROM is resolved where it stands).
			if i+1 < len(toks) && toks[i+1].kind == 'i' {
				itemAt(i+1, -1)
			}
		}
	}
	for _, r := range sc.reads {
		if r.alias == "" {
			continue
		}
		dup := false
		for _, b := range sc.defs[r.alias] {
			if b == r.block {
				dup = true
				break
			}
		}
		if !dup {
			sc.defs[r.alias] = append(sc.defs[r.alias], r.block)
		}
	}
	return sc
}

// resolve names the DEFINITION an alias occurrence at block refers to: the
// nearest block in the lexical chain (the block itself, then its parents)
// whose read defines that alias. A sibling block's same-named alias is a
// different definition and is never reached — that is what keeps two UNION
// arms' `ps` apart.
func (sc *sqlScope) resolve(alias string, block int) (aliasNode, bool) {
	alias = strings.ToLower(alias)
	if alias == "" || !sc.lexed {
		return aliasNode{}, false
	}
	for b := block; b >= 0; b = sc.blocks[b].parent {
		for _, db := range sc.defs[alias] {
			if db == b {
				return aliasNode{alias: alias, block: b}, true
			}
		}
	}
	return aliasNode{}, false
}

// defTable names the table a definition's read names ("" for a subquery or
// a stripped-ref item) — how a keying knows its alias reads `matches`.
func (sc *sqlScope) defTable(n aliasNode) string {
	for _, r := range sc.reads {
		if r.block == n.block && r.alias == n.alias {
			return r.table
		}
	}
	return ""
}

// lastReadBefore names the last source item of the same block before pos —
// the read a bare column (`match_id = :match_id`) belongs to. Attribution
// stays inside the block: a read of another block cannot own this column.
func (sc *sqlScope) lastReadBefore(block int, pos int) (scopeRead, bool) {
	var best scopeRead
	found := false
	for _, r := range sc.reads {
		if r.block == block && r.start < pos && (!found || r.start > best.start) {
			best, found = r, true
		}
	}
	return best, found
}

// hasMatchesRead reports whether the statement reads the matches table
// anywhere (any spelling the gate resolves: quoted, schema-qualified).
func (sc *sqlScope) hasMatchesRead() bool {
	for _, r := range sc.reads {
		if r.table == "matches" {
			return true
		}
	}
	return false
}

// readsByGroup indexes every source item by the paren groups whose bodies
// contain it: a read belongs to its own block's group and to every enclosing
// group on its block's parent chain. A CTE body's reads — directly or in a
// nested subquery — are what the CTE's rows derive from.
func (sc *sqlScope) readsByGroup() map[int][]scopeRead {
	out := map[int][]scopeRead{}
	for _, r := range sc.reads {
		for b := r.block; b >= 0; b = sc.blocks[b].parent {
			g := sc.blocks[b].group
			out[g] = append(out[g], r)
		}
	}
	return out
}

// schemaKeys is the baseline schema's own key knowledge, parsed from
// schemaSQL once: which columns are single-column primary keys (a key that
// identifies ONE row) and which columns are foreign keys to them. The sweep
// uses it to decide whether `a.x = b.y` propagates match coverage — see
// keyShaped.
type fkTarget struct{ table, col string }

var schemaSinglePK, schemaFK = parseSchemaKeys()

func parseSchemaKeys() (map[string]map[string]bool, map[string]map[string]fkTarget) {
	pk := map[string]map[string]bool{}
	fk := map[string]map[string]fkTarget{}
	tableRe := regexp.MustCompile(`(?is)CREATE TABLE (?:IF NOT EXISTS )?(\w+) \((.*?)\n\);`)
	inlinePK := regexp.MustCompile(`(?i)^\s*(\w+)\s+\w+[^,\n]*\bPRIMARY KEY\b`)
	tablePK := regexp.MustCompile(`(?i)^\s*PRIMARY KEY \(([^)]*)\)`)
	fkRe := regexp.MustCompile(`(?i)^\s*(\w+)\s+\w+[^,\n]*\bREFERENCES\s+(\w+)\s*\(\s*(\w+)\s*\)`)
	for _, m := range tableRe.FindAllStringSubmatch(schemaSQL, -1) {
		table, body := strings.ToLower(m[1]), m[2]
		pk[table] = map[string]bool{}
		fk[table] = map[string]fkTarget{}
		for _, line := range strings.Split(body, "\n") {
			if c := inlinePK.FindStringSubmatch(line); c != nil && !strings.Contains(strings.ToUpper(line), "PRIMARY KEY (") {
				pk[table][strings.ToLower(c[1])] = true
			}
			if c := tablePK.FindStringSubmatch(line); c != nil {
				cols := strings.Split(c[1], ",")
				if len(cols) == 1 {
					pk[table][strings.TrimSpace(strings.ToLower(cols[0]))] = true
				}
			}
			if c := fkRe.FindStringSubmatch(line); c != nil {
				fk[table][strings.ToLower(c[1])] = fkTarget{table: strings.ToLower(c[2]), col: strings.ToLower(c[3])}
			}
		}
	}
	return pk, fk
}

// matchKeyedPoolSet is matchKeyedPoolTables as a set: the tables whose rows
// each belong to exactly one match — the match-scoped fact a key-shaped edge
// needs of the table whose row decides the match.
var matchKeyedPoolSet = func() map[string]bool {
	out := make(map[string]bool, len(matchKeyedPoolTables))
	for _, tb := range matchKeyedPoolTables {
		out[tb] = true
	}
	return out
}()

// regionOf is this read's own join/from region: from just past the item to
// the next JOIN of the same query block, or the block's end. Scoping the
// end to the block (rather than the whole statement text) is what stops an
// equality or predicate in a LATER union arm from reaching back into this
// one, and what lets the block's WHERE — which filters every read in the
// block — be found even when another join follows the read.
func (sc *sqlScope) regionOf(r scopeRead) string {
	end := sc.blocks[r.block].end
	for i, t := range sc.toks {
		if t.pos < r.end || sc.blockOf[i] != r.block {
			continue
		}
		if t.kind == 'i' && tokWord(t) == "join" && (i == 0 || sc.toks[i-1].text != ".") {
			end = t.pos
			break
		}
	}
	if end < r.end {
		end = r.end
	}
	return sc.sql[r.end:end]
}

// blockWhere is this read's query block's WHERE clause (its keyword through
// the block's end, nested text included — a predicate inside a subquery
// spanning the block is the accepted residual characterised by
// TestReadyFilterIsCoLocated).
func (sc *sqlScope) blockWhere(block int) string {
	for i, t := range sc.toks {
		if sc.blockOf[i] == block && t.kind == 'i' && tokWord(t) == "where" {
			return sc.sql[t.pos:sc.blocks[block].end]
		}
	}
	return ""
}

// restrictsRows reports whether the token span [start, end) sits in a
// CONJUNCTIVE clause position: inside the span's query block's WHERE, ON or
// HAVING clause such that no OR — at the span's own level, or at any level
// between it and the clause — can satisfy the clause without the span. Only
// such a position restricts which rows survive: an equality in a SELECT
// list, an ORDER BY or one arm of an OR shares a value with the rows that
// pass anyway, so it must not grow coverage (an equality that restricts
// nothing must not claim a read is keyed — a one-match seed whose SELECT
// list spelled `kt.match_id = ps.match_id AS same` got kt "covered" and the
// coverage closure then accepted an unkeyed cross-joined pool).
//
// Walked with the lexer's tokens, block-scoped (blockOf): nested paren
// groups are different blocks, so both walks JUMP over a nested group
// (forward over `(`…`)`, backward from its `)` to its opener) instead of
// stopping at its boundary. The forward walk fails on an OR before the
// clause/level ends; the backward walk must reach `where`/`on`/`having` —
// a clause-ending keyword (SELECT list, GROUP BY, ORDER BY, a set-op
// boundary) means the span is in no restricting clause. When a level
// starts without a clause keyword the span sits inside a parenthesized
// group — the GROUP has to be a conjunct itself, checked recursively at
// its own level, which is what rejects `(a = b) OR c` while accepting
// `WHERE (a = b)`.
// Residual, accepted: a CASE WHEN arm and a NOT-inverted equality are
// treated as conjunctive (they do restrict rows, just invertedly), and
// conjunctivity is judged syntactically — `WHERE 1 OR x` is not analysed.
// TestCoverageEdgesNeedAConjunctivePosition characterises the width.
func (sc *sqlScope) restrictsRows(start, end, block int) bool {
	if !sc.lexed || start < 0 || end > len(sc.toks) {
		return false
	}
	// Forward at this level: an OR before the clause (or the level) ends
	// fails the span; anything else falls through to the backward walk,
	// which has to find the clause keyword.
	for j := end; j < len(sc.toks) && sc.blockOf[j] == block; j++ {
		t := sc.toks[j]
		if t.text == "(" {
			if sc.match[j] < 0 {
				return false
			}
			j = sc.match[j] // jump the nested group; its `)` has another block
			continue
		}
		if t.kind == 'i' {
			switch tokWord(t) {
			case "or":
				return false
			case "select", "values", "group", "having", "window", "order", "limit",
				"union", "intersect", "except", "join", "left", "right", "inner",
				"cross", "full", "natural", "where", "on", "returning":
				return sc.restrictsRowsBackward(start, block)
			}
		}
		if t.text == ")" || t.text == "," {
			return sc.restrictsRowsBackward(start, block)
		}
	}
	return sc.restrictsRowsBackward(start, block)
}

// restrictsRowsBackward is restrictsRows' second half: from the span back
// to the clause keyword at its own level, jumping nested groups. It reports
// whether the span is inside a restricting clause — and, when the level
// starts without one, whether the enclosing group is itself a conjunct.
func (sc *sqlScope) restrictsRowsBackward(start, block int) bool {
	j := start - 1
	for j >= 0 {
		if sc.blockOf[j] != block {
			// A nested group's `)` belongs to the inner block: jump to
			// its opener, which stands at this level.
			if sc.toks[j].text == ")" && sc.openOf[j] >= 0 {
				j = sc.openOf[j] - 1
				continue
			}
			break // this block's own opener, or a set-op boundary
		}
		t := sc.toks[j]
		if t.kind == 'i' {
			switch tokWord(t) {
			case "or":
				return false
			case "where", "on", "having":
				return true
			case "select", "values", "from", "group", "window", "order", "limit",
				"union", "intersect", "except", "returning":
				return false
			}
		}
		j--
	}
	// The level started without a clause keyword: the span is (or sits in)
	// a parenthesized group — the GROUP has to be a conjunct itself.
	if j >= 0 && sc.toks[j].text == "(" && sc.match[j] >= 0 {
		return sc.restrictsRows(j, sc.match[j]+1, sc.blockOf[j])
	}
	return false
}

// qualifiedPairs calls fn for every CONJUNCTIVE `a.c1 = b.c2` token pattern,
// with the occurrence's block: comments and string literals cannot form one
// (they are not tokens), and neither can a function call's argument list.
// Only a position that restricts rows grows coverage — restrictsRows decides
// that — so a SELECT-list or OR-branch equality never becomes an edge (the
// same-block and key-shaped narrowing is the callers' half: keyShaped).
func (sc *sqlScope) qualifiedPairs(fn func(block int, a, c1, b, c2 string)) {
	toks := sc.toks
	for i := 0; i+6 < len(toks); i++ {
		if toks[i].kind != 'i' || toks[i+1].text != "." || toks[i+2].kind != 'i' ||
			toks[i+3].text != "=" || toks[i+4].kind != 'i' ||
			toks[i+5].text != "." || toks[i+6].kind != 'i' {
			continue
		}
		if i > 0 && toks[i-1].text == "." {
			continue // the left side is a column, not an alias
		}
		if !sc.restrictsRows(i, i+7, sc.blockOf[i]) {
			continue // shares a value; restricts no row
		}
		fn(sc.blockOf[i], lowerTok(toks[i]), lowerTok(toks[i+2]), lowerTok(toks[i+4]), lowerTok(toks[i+6]))
	}
}

// closeCoverage grows cov along edges until nothing more is reachable.
func closeCoverage(cov map[aliasNode]bool, edges [][2]aliasNode) {
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if cov[e[0]] && !cov[e[1]] {
				cov[e[1]], changed = true, true
			}
			if cov[e[1]] && !cov[e[0]] {
				cov[e[0]], changed = true, true
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Coverage: which alias DEFINITIONS' rows belong to a known set of matches.
// ---------------------------------------------------------------------------

// refKeyedCoverage is the folded branches' coverage map: the definitions of
// the statement's metric('…') reference aliases (their rows are ready-
// filtered by refScopeSQL), grown along `match_id = match_id` equalities —
// both endpoints resolved AT THE EQUALITY'S BLOCK, so a keying in one union
// arm cannot reach an alias defined in its sibling.
func refKeyedCoverage(sc *sqlScope, refs map[string]bool) map[aliasNode]bool {
	cov := map[aliasNode]bool{}
	if !sc.lexed {
		return cov
	}
	ctes := map[string]bool{}
	for _, g := range sc.cteGroup {
		if g != "" {
			ctes[g] = true
		}
	}
	// Seed: a read that IS a metric('…') reference's alias. The call text
	// is stripped before the scope is taken, so the ref item reads as an
	// alias-only item (`AS m`) or a name that is no schema table and no
	// CTE; a REAL table read sharing the alias in another block is a
	// different definition and is not seeded.
	for _, r := range sc.reads {
		if r.alias == "" || !refs[r.alias] {
			continue
		}
		if r.table != "" && (knownTableName(r.table) || ctes[r.table]) {
			continue
		}
		cov[aliasNode{alias: r.alias, block: r.block}] = true
	}
	var edges [][2]aliasNode
	sc.qualifiedPairs(func(block int, a, c1, b, c2 string) {
		if c1 != "match_id" || c2 != "match_id" {
			return
		}
		na, oka := sc.resolve(a, block)
		nb, okb := sc.resolve(b, block)
		if oka && okb {
			edges = append(edges, [2]aliasNode{na, nb})
		}
	})
	closeCoverage(cov, edges)
	return cov
}

// readyPredicateOn reports whether one matches read is restricted to ready
// matches BY ITS OWN PREDICATE — the same two places readyFilterOnPoolReads
// accepts: the ready spelling in the read's own join/from region, or in the
// WHERE of the query block that owns the read (a block's WHERE filters
// every read in it).
func (sc *sqlScope) readyPredicateOn(r scopeRead) bool {
	return strings.Contains(sc.regionOf(r), "status = 'ready'") ||
		strings.Contains(sc.blockWhere(r.block), "status = 'ready'")
}

// readyCoverage is the rule's coverage map for a statement whose match-keyed
// reads must ALL be restricted to ready matches (the non-folded predicate
// path and the folded path whose predicate was found): seeded by both kinds
// of ready-filtered read — the folded references (refScopeSQL filters their
// rows; refs may be nil) and every matches read carrying the ready predicate
// itself — then grown by closeKeyedCoverage: key-shaped same-block
// equalities (qualifiedPairs already takes only conjunctive positions), the
// conjunctive CTE derivation rule, and the membership seeds
// (`match_id IN (subquery)`). allReadsKeyed over this map is the universal
// half of the rule: every match-keyed read must land in it.
func readyCoverage(sc *sqlScope, refs map[string]bool) map[aliasNode]bool {
	cov := refKeyedCoverage(sc, refs)
	if !sc.lexed {
		return cov
	}
	for _, r := range sc.reads {
		if r.table == "matches" && r.alias != "" && sc.readyPredicateOn(r) {
			cov[aliasNode{alias: r.alias, block: r.block}] = true
		}
	}
	var edges [][2]aliasNode
	sc.qualifiedPairs(func(block int, a, c1, b, c2 string) {
		na, oka := sc.resolve(a, block)
		nb, okb := sc.resolve(b, block)
		if oka && okb && sc.keyShaped(na, c1, nb, c2) {
			edges = append(edges, [2]aliasNode{na, nb})
		}
	})
	closeKeyedCoverage(sc, cov, edges, true)
	return cov
}

// keyShaped reports whether the equality `na.c1 = nb.c2` propagates match
// coverage: a match_id pair either way; or an `id` side reading `matches`,
// whose id IS a match identity (the attribute-join shape, `<matches>.id =
// <covered>.match_id`). Any other column pair does not decide which MATCH a
// row belongs to — `kt.kind = ps.kind` shares a value, not a match — so it
// propagates nothing. This is the width of the accepted residual on
// matchIDCoverage: same-block, key-shaped pairs only, pinned by
// TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge.
func (sc *sqlScope) keyShaped(na aliasNode, c1 string, nb aliasNode, c2 string) bool {
	ta, tb := sc.defTable(na), sc.defTable(nb)
	switch {
	case c1 == "match_id" && c2 == "id" && tb == "matches":
		return true
	case c2 == "match_id" && c1 == "id" && ta == "matches":
		return true
	case c1 == "id" && c2 == "id" && ta == "matches" && tb == "matches":
		return true
	}
	// Both columns carry match identity — `match_id` itself, or a name the
	// node's own derivation projects FROM a match_id column
	// (`e.match_id AS mid`, followed through the CTE bodies to its
	// source): equal match identities mean one match.
	if sc.isMatchCol(na, c1, map[string]bool{}) && sc.isMatchCol(nb, c2, map[string]bool{}) {
		return true
	}
	if !matchKeyedPoolSet[ta] || !matchKeyedPoolSet[tb] {
		return false
	}
	// The FK shapes, from the schema's own PK/FK knowledge — not a
	// column-name guess: a.<fk> = b.<pk> where a's table declares that
	// column REFERENCES b's table(b's single-column PK) (a's row
	// references ONE specific b row, so it belongs to that row's match),
	// or a.<fk1> = b.<fk2> where both reference the SAME single-column PK
	// (equal foreign keys identify the same row). A key that is not the
	// referenced table's single-column PK identifies no row
	// (`a.steam_id = players.steam_id` shares a player across matches,
	// never a match), so it is not an edge.
	if t, ok := schemaFK[ta][c1]; ok && t.table == tb && t.col == c2 && schemaSinglePK[tb][c2] {
		return true
	}
	if t, ok := schemaFK[tb][c2]; ok && t.table == ta && t.col == c1 && schemaSinglePK[ta][c1] {
		return true
	}
	if t1, ok1 := schemaFK[ta][c1]; ok1 {
		if t2, ok2 := schemaFK[tb][c2]; ok2 && t1 == t2 && schemaSinglePK[t1.table][t1.col] {
			return true
		}
	}
	return false
}

// isMatchCol reports whether a node's column carries match identity:
// `match_id` itself, or a name the node's own derivation projects FROM a
// match_id column (`e.match_id AS mid`), followed through the chain of CTE
// bodies to its source. The projection has to sit inside the node's table's
// body — a same-named projection in another block decides nothing here.
func (sc *sqlScope) isMatchCol(n aliasNode, col string, seen map[string]bool) bool {
	col = strings.ToLower(col)
	if col == "match_id" {
		return true
	}
	if col == "id" && sc.defTable(n) == "matches" {
		// A matches row's own id IS its match identity — the same rule
		// seedKeyed applies to `<alias>.id = :match_id` (keyShaped's
		// literal `id = match_id` cases cover the unprojected spelling;
		// this is their projected-column twin, `mt.id = pm.mid` where pm
		// projects match_id AS mid).
		return true
	}
	key := n.alias + "\x00" + col
	if seen[key] {
		return false
	}
	seen[key] = true
	tb := sc.defTable(n)
	if tb == "" {
		return false
	}
	g := -1
	for gi, name := range sc.cteGroup {
		if name == tb {
			g = gi
			break
		}
	}
	if g < 0 {
		return false
	}
	for i := 0; i+2 < len(sc.toks); i++ {
		// A bare projection: `match_id AS y`. The source column is
		// literally match_id, so it carries match identity whatever read
		// in scope supplies it (a bare column can only resolve to a
		// column that exists) — no qualifier to follow. The qualified
		// spelling below handles `x.match_id AS y`.
		if sc.toks[i].kind == 'i' && tokWord(sc.toks[i]) == "match_id" &&
			(i == 0 || sc.toks[i-1].text != ".") &&
			tokWord(sc.toks[i+1]) == "as" &&
			sc.toks[i+2].kind == 'i' && lowerTok(sc.toks[i+2]) == col &&
			sc.blockInGroup(sc.blockOf[i], g) {
			return true
		}
		if i+4 >= len(sc.toks) ||
			sc.toks[i].kind != 'i' || sc.toks[i+1].text != "." || sc.toks[i+2].kind != 'i' ||
			tokWord(sc.toks[i+3]) != "as" || sc.toks[i+4].kind != 'i' ||
			lowerTok(sc.toks[i+4]) != col {
			continue
		}
		if !sc.blockInGroup(sc.blockOf[i], g) {
			continue
		}
		src, ok := sc.resolve(lowerTok(sc.toks[i]), sc.blockOf[i])
		if ok && sc.isMatchCol(src, lowerTok(sc.toks[i+2]), seen) {
			return true
		}
	}
	return false
}

// blockInGroup reports whether block is, or is nested inside, group g.
func (sc *sqlScope) blockInGroup(block, g int) bool {
	for b := block; b >= 0; b = sc.blocks[b].parent {
		if sc.blocks[b].group == g {
			return true
		}
	}
	return false
}

// matchIDCoverage is the one-match branch's coverage map: every alias
// DEFINITION whose rows are the bound match's rows. It is seeded by the
// keying spellings to :match_id — `<alias>.match_id = :match_id` (either
// order, IN included), a projected `<alias>.match_id AS y` read back as
// `y = :match_id`, the unqualified `match_id = :match_id` attributed to the
// read it follows, and — because `matches` keys on `id`, not `match_id` —
// `<alias>.id = :match_id` on a read of `matches` (and the bare
// `id = :match_id` when it follows a matches read) — and grown along
// key-shaped equalities to an already-covered definition, resolved at the
// equality's block.
//
// Residual, accepted, NARROWED (it was: any column pair, any position in
// the statement): an edge now has to be same-block and key-shaped (see
// keyShaped), so `kt.kind = ps.kind` no longer covers kt — kt's other
// matches' rows share that player's kind. What remains is that even a
// key-shaped same-block join decides the match only as well as the schema
// claims: `a.round_id = b.id` is deliberately NOT an edge (no FK knowledge
// here), so a round-scoped chain must spell its match_id explicitly.
// TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge characterises the width.
func matchIDCoverage(sc *sqlScope) map[aliasNode]bool {
	cov := map[aliasNode]bool{}
	if !sc.lexed {
		return cov
	}
	toks := sc.toks
	isBind := func(i int) bool {
		return i+1 < len(toks) && toks[i].kind == 'p' && toks[i].text == ":" &&
			toks[i+1].kind == 'i' && tokWord(toks[i+1]) == "match_id"
	}
	seedKeyed := func(alias, col string, block int) {
		n, ok := sc.resolve(alias, block)
		if !ok {
			return
		}
		switch col {
		case "match_id":
			cov[n] = true
		case "id":
			// A table's own `id` is a match identity only for `matches`;
			// `players.id = :match_id` keys nothing.
			if sc.defTable(n) == "matches" {
				cov[n] = true
			}
		}
	}
	seedRead := func(r scopeRead, needMatches bool) {
		if r.alias == "" || (needMatches && r.table != "matches") {
			return
		}
		cov[aliasNode{alias: r.alias, block: r.block}] = true
	}
	// A projected keying: `X.match_id AS y` read back as `y = :match_id`.
	type projection struct {
		src, y string
		block  int
	}
	var projections []projection
	var edges [][2]aliasNode
	for i := 0; i < len(toks); i++ {
		// Every seed and edge below has to sit in a CONJUNCTIVE clause
		// position (restrictsRows): an equality in a SELECT list or an OR
		// branch shares a value with rows that pass anyway, so it restricts
		// nothing and must not claim a read is keyed.
		// <alias>.<col> = :match_id  (and the IN spelling)
		if toks[i].kind == 'i' && i+3 < len(toks) && toks[i+1].text == "." &&
			toks[i+2].kind == 'i' && toks[i+3].text == "=" && isBind(i+4) &&
			sc.restrictsRows(i, i+6, sc.blockOf[i]) {
			seedKeyed(lowerTok(toks[i]), lowerTok(toks[i+2]), sc.blockOf[i])
		}
		if isBind(i) && i+4 < len(toks) && toks[i+2].text == "=" &&
			toks[i+3].kind == 'i' && toks[i+4].text == "." && i+5 < len(toks) && toks[i+5].kind == 'i' &&
			sc.restrictsRows(i, i+6, sc.blockOf[i]) {
			seedKeyed(lowerTok(toks[i+3]), lowerTok(toks[i+5]), sc.blockOf[i])
		}
		if toks[i].kind == 'i' && i+7 < len(toks) && toks[i+1].text == "." &&
			toks[i+2].kind == 'i' && tokWord(toks[i+3]) == "in" && toks[i+4].text == "(" &&
			isBind(i+5) && toks[i+7].text == ")" &&
			sc.restrictsRows(i, i+8, sc.blockOf[i]) {
			seedKeyed(lowerTok(toks[i]), lowerTok(toks[i+2]), sc.blockOf[i])
		}
		// A projection of match_id: `<src>.match_id [AS] y`, keyed below
		// when the same block compares y to the bind.
		if toks[i].kind == 'i' && i+2 < len(toks) && toks[i+1].text == "." &&
			toks[i+2].kind == 'i' && tokWord(toks[i+2]) == "match_id" {
			tgt := -1
			if i+4 < len(toks) && tokWord(toks[i+3]) == "as" && toks[i+4].kind == 'i' {
				tgt = i + 4
			} else if i+3 < len(toks) && toks[i+3].kind == 'i' && !notAlias[tokWord(toks[i+3])] {
				tgt = i + 3
			}
			if tgt >= 0 && tokWord(toks[tgt]) == "match_id" {
				projections = append(projections, projection{src: lowerTok(toks[i]), y: lowerTok(toks[tgt]), block: sc.blockOf[i]})
			}
		}
		// The unqualified spellings, attributed to the read they follow.
		if toks[i].kind == 'i' && (i == 0 || toks[i-1].text != ".") &&
			(tokWord(toks[i]) == "match_id" || tokWord(toks[i]) == "id") &&
			i+2 < len(toks) && toks[i+1].text == "=" && isBind(i+2) &&
			sc.restrictsRows(i, i+4, sc.blockOf[i]) {
			if r, ok := sc.lastReadBefore(sc.blockOf[i], toks[i].pos); ok {
				seedRead(r, tokWord(toks[i]) == "id")
			}
		}
		// `y = :match_id` for a projection of the same block.
		if toks[i].kind == 'i' && (i == 0 || toks[i-1].text != ".") &&
			i+2 < len(toks) && toks[i+1].text == "=" && isBind(i+2) &&
			sc.restrictsRows(i, i+4, sc.blockOf[i]) {
			y := lowerTok(toks[i])
			for _, p := range projections {
				if p.block == sc.blockOf[i] && p.y == y {
					if n, ok := sc.resolve(p.src, p.block); ok {
						cov[n] = true
					}
				}
			}
		}
		// A correlation on a bare match_id: the bare side belongs to the
		// read it follows, so it keys that read to the far side.
		if toks[i].kind == 'i' && tokWord(toks[i]) == "match_id" &&
			(i == 0 || toks[i-1].text != ".") && i+4 < len(toks) &&
			toks[i+1].text == "=" && toks[i+2].kind == 'i' && toks[i+3].text == "." &&
			toks[i+4].kind == 'i' && tokWord(toks[i+4]) == "match_id" &&
			sc.restrictsRows(i, i+5, sc.blockOf[i]) {
			if r, ok := sc.lastReadBefore(sc.blockOf[i], toks[i].pos); ok {
				if nb, okb := sc.resolve(lowerTok(toks[i+2]), sc.blockOf[i]); okb && r.alias != "" {
					edges = append(edges, [2]aliasNode{{alias: r.alias, block: r.block}, nb})
				}
			}
		}
		if toks[i].kind == 'i' && i+4 < len(toks) && toks[i+1].text == "." &&
			toks[i+2].kind == 'i' && tokWord(toks[i+2]) == "match_id" &&
			toks[i+3].text == "=" && toks[i+4].kind == 'i' && tokWord(toks[i+4]) == "match_id" &&
			(i+5 >= len(toks) || toks[i+5].text != ".") &&
			sc.restrictsRows(i, i+5, sc.blockOf[i]) {
			if na, oka := sc.resolve(lowerTok(toks[i]), sc.blockOf[i]); oka {
				if r, ok := sc.lastReadBefore(sc.blockOf[i], toks[i+4].pos); ok && r.alias != "" {
					edges = append(edges, [2]aliasNode{na, {alias: r.alias, block: r.block}})
				}
			}
		}
		// A CTE's own match_id is what its body derives: the conjunctive
		// derivation rule below covers a CTE's reads from its body's
		// reads, so no projection edge is needed (and a projection edge
		// alone would be unsound — one body arm's keying must not cover a
		// CTE whose other arm pools).
	}
	sc.qualifiedPairs(func(block int, a, c1, b, c2 string) {
		na, oka := sc.resolve(a, block)
		nb, okb := sc.resolve(b, block)
		if oka && okb && sc.keyShaped(na, c1, nb, c2) {
			edges = append(edges, [2]aliasNode{na, nb})
		}
	})
	// Closure: the undirected key-shaped edges plus the CONJUNCTIVE CTE
	// derivation rule — closeKeyedCoverage owns both (and the pooled
	// paths' membership seeds); the one-match bucket passes membership off
	// so its pinned width (TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge)
	// does not move.
	closeKeyedCoverage(sc, cov, edges, false)
	return cov
}

// closeKeyedCoverage grows cov to a fixpoint over three derivations:
//
//   - the undirected key-shaped edges the caller collected (both endpoints
//     already resolved at the equality's block);
//   - the CONJUNCTIVE CTE derivation rule — a CTE's reads are covered when
//     its body has at least one match-carrying read and every
//     match-carrying body read is covered (the rows a CTE yields derive
//     from those reads, so all of them bound is what bounds the output;
//     one bounded arm beside an unbounded one must NOT cover it — the
//     union-arm leak in direct form). "Match-carrying" is structural: a
//     pool table read, a CTE whose body carries (recursively), a subquery
//     whose body carries, or a stripped metric('…') ref (stored
//     match-scoped values). Reference data (weapons) and payload
//     functions (json_each) carry nothing;
//   - when membership is set, the membership seeds `<alias>.match_id IN
//     (subquery)` and the bare `match_id IN (subquery)` (attributed to the
//     read it follows): the read's rows are restricted to the matches the
//     subquery yields, so it is covered when every match-carrying read
//     inside the subquery is covered — the shape the profile
//     window/baseline seeds take (`FROM events e … WHERE e.match_id IN
//     (SELECT match_id FROM union_set)`), which no equality edge can
//     express. The position has to be conjunctive (restrictsRows), `NOT IN
//     never matches the pattern, and a subquery with no match-carrying
//     read covers nothing;
//   - the REVERSE CTE derivation: a CTE's rows can only leave through its
//     reads, so when EVERY read of the CTE is covered, the body's
//     match-carrying reads are restricted in effect and get covered — the
//     shape `WITH op AS (SELECT … FROM kill_tags)` takes when the
//     restriction sits where op is READ (a correlation `op.mid =
//     ps.match_id` onto a ready-keyed ps, or a join to a covered CTE)
//     rather than inside op's body. One uncovered read of the CTE blocks
//     the rule, and the fixpoint only ever grows from seeds, so two
//     unrestricted CTEs cannot cover each other.
//
// Membership runs on the POOLED paths only (readyCoverage passes true; the
// one-match bucket passes false): that bucket's width is pinned by
// TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge, whose crossBlockEdge
// fixture would flip if its `IN (SELECT … keyed to :match_id)` grew a
// seed. The asymmetry is between the two buckets' rules — pooled statements
// must prove READY restriction, one-match statements prove keying to the
// bind — not an oversight.
func closeKeyedCoverage(sc *sqlScope, cov map[aliasNode]bool, edges [][2]aliasNode, membership bool) {
	if !sc.lexed {
		return
	}
	toks := sc.toks
	readsByGrp := sc.readsByGroup()
	bodyGroups := map[string]int{}
	for g, name := range sc.cteGroup {
		if name != "" {
			bodyGroups[name] = g
		}
	}
	var groupCarries func(g int, seen map[int]bool) bool
	readCarries := func(r scopeRead, seen map[int]bool) bool {
		switch {
		case matchKeyedPoolSet[r.table]:
			return true
		case r.table != "":
			g, ok := bodyGroups[r.table]
			return ok && groupCarries(g, seen)
		default:
			// An item with no table: a subquery (its rows come from
			// inside) or a stripped metric('…') ref (match-scoped stored
			// values).
			if g, ok := sc.parenGroup[r.start]; ok {
				return groupCarries(g, seen)
			}
			return true
		}
	}
	groupCarries = func(g int, seen map[int]bool) bool {
		if seen[g] {
			return false
		}
		seen[g] = true
		defer delete(seen, g)
		for _, r := range readsByGrp[g] {
			if readCarries(r, seen) {
				return true
			}
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if cov[e[0]] && !cov[e[1]] {
				cov[e[1]], changed = true, true
			}
			if cov[e[1]] && !cov[e[0]] {
				cov[e[0]], changed = true, true
			}
		}
		for name, g := range bodyGroups {
			body := readsByGrp[g]
			if len(body) == 0 {
				continue
			}
			n, all := 0, true
			for _, r := range body {
				if !readCarries(r, map[int]bool{}) {
					continue
				}
				n++
				if !cov[aliasNode{alias: r.alias, block: r.block}] {
					all = false
					break
				}
			}
			if n == 0 || !all {
				continue
			}
			for _, r := range sc.reads {
				if r.table == name && r.alias != "" {
					node := aliasNode{alias: r.alias, block: r.block}
					if !cov[node] {
						cov[node], changed = true, true
					}
				}
			}
		}
		if membership {
			for i := 0; i < len(toks); i++ {
				if toks[i].kind != 'i' || tokWord(toks[i]) != "match_id" {
					continue
				}
				open, start, aliasTok := -1, i, -1
				if i > 0 && toks[i-1].text == "." && i >= 2 && toks[i-2].kind == 'i' {
					// <alias>.match_id IN (…)
					if i+2 < len(toks) && tokWord(toks[i+1]) == "in" && toks[i+2].text == "(" {
						open, start, aliasTok = i+2, i-2, i-2
					}
				} else if i+2 < len(toks) && tokWord(toks[i+1]) == "in" && toks[i+2].text == "(" {
					// bare match_id IN (…), attributed to the read it follows
					open = i + 2
				}
				if open < 0 || !sc.restrictsRows(start, open, sc.blockOf[start]) {
					continue
				}
				g, ok := sc.parenGroup[toks[open].pos]
				if !ok {
					continue
				}
				n, all := 0, true
				for _, r := range readsByGrp[g] {
					if !readCarries(r, map[int]bool{}) {
						continue
					}
					n++
					if !cov[aliasNode{alias: r.alias, block: r.block}] {
						all = false
						break
					}
				}
				if n == 0 || !all {
					continue
				}
				var node aliasNode
				if aliasTok >= 0 {
					n2, ok := sc.resolve(lowerTok(toks[aliasTok]), sc.blockOf[aliasTok])
					if !ok {
						continue
					}
					node = n2
				} else {
					r, ok := sc.lastReadBefore(sc.blockOf[start], toks[start].pos)
					if !ok || r.alias == "" {
						continue
					}
					node = aliasNode{alias: r.alias, block: r.block}
				}
				if !cov[node] {
					cov[node], changed = true, true
				}
			}
		}
		// Reverse CTE derivation: a CTE's rows can only leave through its
		// reads, so when EVERY read of the CTE is covered, the body's
		// match-carrying rows are restricted IN EFFECT — they can reach a
		// value only through those restricted sites — and the body reads
		// are covered. This is the shape `WITH op AS (SELECT … FROM
		// kill_tags)` takes when the restriction is applied where op is
		// READ (a correlation `op.mid = ps.match_id` onto a ready-keyed
		// ps, or a join to a covered CTE), not inside op's body: the body
		// pools raw rows, but no non-ready row can flow out. Soundness is
		// per-site: one UNcovered read of the CTE blocks the rule, and the
		// fixpoint only ever grows from seeds, so two unrestricted CTEs
		// cannot cover each other.
		for name, g := range bodyGroups {
			allReads := true
			for _, r := range sc.reads {
				if r.table != name {
					continue
				}
				if !cov[aliasNode{alias: r.alias, block: r.block}] {
					allReads = false
					break
				}
			}
			if !allReads {
				continue
			}
			for _, r := range readsByGrp[g] {
				if !readCarries(r, map[int]bool{}) {
					continue
				}
				node := aliasNode{alias: r.alias, block: r.block}
				if r.alias != "" && !cov[node] {
					cov[node], changed = true, true
				}
			}
		}
	}
}

// allReadsKeyed is the universal half: every read of every table in others
// (a comma-joined list, matchKeyedOthers' spelling) must have its
// DEFINITION covered — the block where the read stands, not a same-named
// alias somewhere else in the statement. A table the whole-word scan found
// but whose read the token parse located nowhere is NOT keyed: a verdict
// cannot be proved about a read that was never located, and accepting it
// would reinstate the existential hole.
func allReadsKeyed(sc *sqlScope, others string, cov map[aliasNode]bool) bool {
	if !sc.lexed {
		return false
	}
	for _, tb := range strings.Split(others, ", ") {
		if tb == "" {
			continue
		}
		located := 0
		for _, r := range sc.reads {
			if r.table != tb {
				continue
			}
			located++
			if r.alias == "" || !cov[aliasNode{alias: r.alias, block: r.block}] {
				return false
			}
		}
		if located == 0 {
			return false
		}
	}
	return true
}

// allKeyedToRefs is the folded branches' universal keying rule: a
// statement's match-keyed rows must ALL be keyed to its folded references
// (<alias>.match_id = <ref>.match_id, either order, directly or through
// other match_id equalities) — the shape a fold joining raw tables onto its
// own rows takes. It applies whether or not the statement reads matches:
// with no matches read it is the ONLY thing that can ready-filter those
// rows (the original no-matches rule), and when every matches read is an
// attribute join it is what covers the OTHER match-keyed reads the
// attribute exemption says nothing about (classifyPooledSeed).
//
// UNIVERSAL, not existential: every table others names, at every one of its
// reads, needs that key. One keyed table and one unkeyed table is a
// statement that pools the unkeyed table's rows — a failed match keeps its
// extracted rows, so they would fold into a ready match's value.
func allKeyedToRefs(sc *sqlScope, others string, refAliases []string) bool {
	refs := make(map[string]bool, len(refAliases))
	for _, r := range refAliases {
		refs[strings.ToLower(r)] = true
	}
	return allReadsKeyed(sc, others, refKeyedCoverage(sc, refs))
}

// allKeyedToMatchID is allKeyedToRefs' one-match twin: the seed binds
// :match_id, so the set of matches is that one match — but only if every
// match-keyed read (matches included: it keys on `id`, which
// matchIDCoverage knows) is covered by it. bindsMatchID proved the bind is
// PRESENT, not that the reads are keyed to it, so a seed binding :match_id
// in its projection while comma-joining an unkeyed match-keyed table pooled
// every match and was swept past before any pool check ran.
func allKeyedToMatchID(sc *sqlScope, others string) bool {
	return allReadsKeyed(sc, others, matchIDCoverage(sc))
}

// attributeJoinOnRef reports whether one matches read is an ATTRIBUTE lookup
// onto a folded reference's rows rather than a pool: its join condition
// equates the matches row's key with <ref>.match_id (mt.id = m.match_id,
// either order), so the matches row is fetched FROM the reference's row —
// and refScopeSQL already ready-filters those rows, which is why this read
// needs no predicate of its own. Anything else that reads matches POOLS raw
// rows and must carry the predicate where it filters.
//
// The region searched is this read's own join/from region as token-scoped
// by regionOf — to the next JOIN of the same query block, or the block's
// end — so an equality in a LATER union arm no longer reaches back (the
// fixture that characterised the old text-wide bleed now pins its
// rejection). Residual, accepted: the region still includes the block's
// WHERE and any nested text after the item, so an equality that sits there
// without actually restricting THIS read can exempt it; classifying that
// needs SQL parsing, not a span.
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

// errAttributeOnlyReads is readyFilterOnPoolReads' verdict when every read of
// matches in the statement is an attribute join onto folded reference rows:
// none of them pools, so there is no pool read to carry the predicate.
var errAttributeOnlyReads = errors.New("every read of matches is an attribute join onto folded reference rows")

// readyFilterIsCoLocated is the sweep's predicate check: the ready predicate
// has to sit where it actually filters — attached to a real read of matches,
// in that read's own join/from region or in the WHERE of the query block
// that owns the read (a block's WHERE filters every read in it, join
// included) — not merely appear somewhere in the statement. It rejects three
// shapes: a statement that pools over match-keyed tables without reading
// matches at all (the predicate cannot be filtering the pool), a LEFT JOIN
// of matches that is not an attribute lookup (a nullable join keeps the row
// regardless of the predicate, so a predicate written on it filters
// nothing), and a predicate attached to no matches read at all.
//
// Deliberately NOT per-ref: a statement may read matches more than once —
// the pool filter in one CTE, a tick-rate lookup join in another — and only
// the filtering read carries the predicate. Requiring it on every read
// rejects statements that filter correctly. Residual, accepted: a predicate
// inside a subquery unrelated to the pool reads (spanning the block) would
// still pass — the fixture characterises it.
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
//
// The LEFT JOIN rejection is PER READ and exempts attribute lookups: a
// statement may carry an unrelated LEFT JOIN attribute lookup beside a pool
// read that filters correctly on an inner join, and rejecting the whole
// statement for it was over-breadth, not soundness (the LEFT JOIN that
// would otherwise carry the predicate still rejects — a nullable join
// cannot filter the pool).
func readyFilterOnPoolReads(sql string, refAliases []string) error {
	sc := analyzeSQL(sql)
	if !sc.lexed {
		return errors.New("the statement cannot be tokenized, so no read of matches can be located")
	}
	poolReads, found := 0, false
	for _, r := range sc.reads {
		if r.table != "matches" {
			continue
		}
		found = true
		region := sc.regionOf(r)
		attr := attributeJoinOnRef(region, r.alias, refAliases)
		if r.leftJoin && !attr {
			return errors.New("reads matches with a LEFT JOIN: a nullable join cannot filter the pool")
		}
		if attr {
			continue
		}
		poolReads++
		if strings.Contains(region, "status = 'ready'") ||
			strings.Contains(sc.blockWhere(r.block), "status = 'ready'") {
			return nil
		}
	}
	if !found {
		return errors.New("never reads matches: the ready predicate cannot be filtering the pool")
	}
	if poolReads == 0 {
		return errAttributeOnlyReads
	}
	return errors.New("reads matches, but no read of it carries the ready predicate in its own join/from region or its query block's WHERE")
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

// matchKeyedOthers names the match-keyed tables the statement READS (from
// the token-scoped reads — a table named only in a comment or a string is
// not read) OTHER than matches itself when includeMatches is false: the
// reads the attribute-join exemption cannot cover, because that exemption
// says only that the matches read fetches its row from the fold. The
// one-match branch passes true — `matches` keys on `id`, which
// matchIDCoverage's keying spellings know, so a matches read keyed to
// nothing pools every match and must be checked like any other. "" means
// the statement reads no match-keyed table of the included kinds.
func matchKeyedOthers(sc *sqlScope, includeMatches bool) string {
	if !sc.lexed {
		return ""
	}
	seen := map[string]bool{}
	for _, r := range sc.reads {
		if r.table == "" {
			continue
		}
		if r.table == "matches" && !includeMatches {
			continue
		}
		for _, tb := range matchKeyedPoolTables {
			if tb == r.table {
				seen[tb] = true
				break
			}
		}
	}
	var out []string
	for _, tb := range matchKeyedPoolTables {
		if seen[tb] {
			out = append(out, tb)
		}
	}
	return strings.Join(out, ", ")
}

// classifyPooledSeed is the sweep's decision for one builtin statement,
// extracted so a synthetic seed fixture can pin it. It returns the bucket the
// statement fell into ("folded", "one-match", "no-pool", "checked"), the SQL
// the pool check ran on, and that check's error for a checked statement.
//
// Every acceptance path applies the SAME rule (the file doc): the predicate
// half (readyFilterOnPoolReads) AND the universal keying half
// (allReadsKeyed over readyCoverage / refKeyedCoverage / matchIDCoverage).
// A path that ran only one half accepted shapes the other half exists for —
// a predicate on one matches read used to wave through a cross-joined raw
// table whose rows the predicate never touches.
func classifyPooledSeed(m models.MetricRow) (bucket, poolSQL string, err error) {
	runSQL, runAliases, runRefs, rerr := splitMetricRefs(m.RunExpr)
	if rerr != nil {
		// Fail loud, not silent: the gate's own parse refused a
		// metric('…') construct, so no strip or fold verdict can be
		// proved. (A shipped seed cannot land here — the save gate
		// accepted its run form at save.)
		return "checked", m.RunExpr, fmt.Errorf("the run form's metric('…') references cannot be parsed: %w", rerr)
	}
	poolSQL = runSQL
	sc := analyzeSQL(poolSQL)
	if !sc.lexed {
		// Fail loud, not silent: no read can be located, so no keying or
		// predicate verdict can be proved. (A shipped seed cannot land
		// here — the save gate lexed its run form at save.)
		return "checked", poolSQL, errors.New("the run form cannot be tokenized, so no read can be located")
	}
	if bindsMatchID(m.RunExpr) {
		// One match's rows: a match-scoped read, not a pool — but only
		// when every match-keyed read is actually keyed to that bind.
		// bindsMatchID proves the bind is present (the lexer's tokens), not
		// that the reads are keyed to it, so the same per-table keying the
		// folded branches require runs here, against :match_id — matches
		// included (it keys on `id`, which matchIDCoverage knows: see
		// allKeyedToMatchID). Before this, `matches` was stripped here and
		// a matches read keyed to nothing swept past, multiplying this
		// match's rows by every match in the library.
		if others := matchKeyedOthers(sc, true); others != "" && !allKeyedToMatchID(sc, others) {
			return "checked", poolSQL, fmt.Errorf(
				"binds :match_id but reads match-keyed tables (%s) that are not all keyed to it: the statement pools matches", others)
		}
		return "one-match", poolSQL, nil
	}
	if matchKeyedOthers(sc, true) == "" {
		return "no-pool", poolSQL, nil
	}
	// Either FORM counts as folding: a seed folded through a macro that
	// EMITS metric('…') ({{SUM_STORED:…}}, {{RATIO_STORED:…}},
	// {{EXISTS_STORED:…}} in seed_macros.go) has the reference only in its
	// run form — testing the seed text alone would send a correct
	// attribute-join seed down the checked path with no ref aliases and
	// reject it. Detection is the gate's token parse (statementRefs), not
	// a `metric('` substring: the substring missed the gate-legal spaced
	// spelling `metric ( 'name' )` (such a seed misrouted to the
	// non-folded path) and matched inside string literals.
	exprRefs, eerr := statementRefs(m.Expr)
	if eerr != nil {
		return "checked", poolSQL, fmt.Errorf("the seed form's metric('…') references cannot be parsed: %w", eerr)
	}
	if len(runRefs) == 0 && len(exprRefs) == 0 {
		// Non-folded: the ready predicate has to sit where it filters AND
		// every match-keyed read has to be restricted to ready matches.
		// This path used to return the predicate's verdict alone — the
		// keying half never ran — so a predicate on one matches read
		// accepted a cross-joined raw table beside it: every failed
		// match's rows flowed into the value while the sweep passed it
		// green.
		if perr := readyFilterIsCoLocated(poolSQL); perr != nil {
			return "checked", poolSQL, perr
		}
		if others := matchKeyedOthers(sc, true); others != "" && !allReadsKeyed(sc, others, readyCoverage(sc, nil)) {
			return "checked", poolSQL, fmt.Errorf(
				"pools match-keyed tables (%s) that are not all keyed to a ready-filtered read of matches: the statement counts non-ready matches", others)
		}
		return "checked", poolSQL, nil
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
	refSet := make(map[string]bool, len(runAliases))
	for _, a := range runAliases {
		refSet[a] = true
	}
	others := matchKeyedOthers(sc, false)
	if !sc.hasMatchesRead() {
		if others == "" || allKeyedToRefs(sc, others, runAliases) {
			return "folded", poolSQL, nil
		}
		return "checked", poolSQL, errors.New("reads match-keyed tables but never reads matches: the ready predicate cannot be filtering the pool")
	}
	err = readyFilterOnPoolReads(poolSQL, runAliases)
	if errors.Is(err, errAttributeOnlyReads) {
		if others != "" && !allKeyedToRefs(sc, others, runAliases) {
			return "checked", poolSQL, fmt.Errorf(
				"folds metric('…') but reads match-keyed tables (%s) that are keyed neither to the fold nor to a ready-filtered read of matches", others)
		}
		return "folded", poolSQL, nil
	}
	if err != nil {
		return "checked", poolSQL, err
	}
	// The predicate was FOUND on a matches read — and that alone says
	// nothing about the statement's OTHER match-keyed reads. This branch
	// used to return the predicate's verdict here while the other two
	// folded branches ran the universal keying check (allKeyedToRefs), so
	// a folded seed with an unkeyed comma-joined raw table beside its
	// predicate-carrying matches read was accepted: the predicate
	// restricts the matches read, the raw table cross-joins every failed
	// match's rows in. Ready coverage seeds BOTH ready-filtered reads —
	// the fold's refs and the predicate-carrying matches read — so a
	// table keyed to either side passes.
	if others != "" && !allReadsKeyed(sc, others, readyCoverage(sc, refSet)) {
		return "checked", poolSQL, fmt.Errorf(
			"folds metric('…') but reads match-keyed tables (%s) that are keyed neither to the fold nor to a ready-filtered read of matches", others)
	}
	return "checked", poolSQL, nil
}

// tableWordRe is each pool table as a WHOLE word. A bare substring test
// counted a CTE named players_agg as reading players (a phantom pool that
// would drag a statement into the check) and a view name containing the
// table (map_matches) as reading matches; the whole-word test matches only
// the table itself. It feeds the sweep's FAILURE TEXT only — bucketing and
// every verdict derive from the token-scoped reads.
var tableWordRe = func() map[string]*regexp.Regexp {
	out := make(map[string]*regexp.Regexp, len(matchKeyedPoolTables))
	for _, tb := range matchKeyedPoolTables {
		out[tb] = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(tb) + `\b`)
	}
	return out
}()

// matchedTables names the pool tables the statement's text mentions, for
// the failure text.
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

// statementRefs returns the metric('name') constructs of a statement, in
// textual order, through the GATE'S OWN parse (tableResolver.metricRef —
// token-based, so `metric ( 'name' )` with spaces is one reference, exactly
// as the save gate counts it) with no table or bind checks: a statement the
// gate would refuse for its TABLES still reports its refs. Two production
// entry points were considered and rejected: AnalyzeMetricSQL (the gate's
// exported Refs) also validates read-only/table/bind rules, so routing the
// sweep through it would make every synthetic fixture satisfy the whole
// gate and turn unrelated refusals into sweep failures; consoleMetricRefs
// is the console expansion's own parallel implementation, not the gate's
// parse. This wraps metricRef itself, so the sweep's grammar stays the
// gate's, and it lives in the sweep's file because only the sweep calls it.
// The error is the gate's own refusal for a metric( call whose argument is
// not one quoted name. Callers that need the aliases those references are
// given read the tokens after each ref's End — the same place the stripped
// statement's source item records them.
func statementRefs(q string) ([]MetricSQLRef, error) {
	toks, err := lexSQL(q)
	if err != nil {
		return nil, err
	}
	if len(toks) > 0 && toks[len(toks)-1].text == ";" {
		toks = toks[:len(toks)-1]
	}
	r := &tableResolver{toks: toks}
	for i := range toks {
		if r.word(i) == "metric" && r.text(i+1) == "(" {
			if gerr := r.metricRef(i); gerr != nil {
				return nil, gerr
			}
		}
	}
	return r.refs, nil
}

// splitMetricRefs derives everything the sweep needs about one statement's
// metric('…') references from the GATE'S OWN parse (statementRefs): the
// statement with every reference construct stripped (by the spans the gate
// records), the aliases those references are given, and the refs themselves
// for fold detection. The three regexes this replaces disagreed with the
// save gate on its own legal spellings: `metric ( 'name' )` with spaces
// passed CheckRawSave but was not stripped and not detected as a fold (the
// seed misrouted to the non-folded path — under-checked with a
// predicate-carrying matches read, over-rejected without one), and a quoted
// alias (`AS "m"`) was missed by the alias regex (over-rejection). The
// alias is read from the tokens right after each construct, the same place
// the stripped statement's source item records it (`AS "m"`, a bare `m`,
// and never a clause keyword such as JOIN).
func splitMetricRefs(q string) (stripped string, aliases []string, refs []MetricSQLRef, err error) {
	refs, err = statementRefs(q)
	if err != nil {
		return "", nil, nil, err
	}
	if len(refs) == 0 {
		return q, nil, nil, nil
	}
	toks, err := lexSQL(q)
	if err != nil {
		return "", nil, nil, err
	}
	cursor := 0
	for _, r := range refs {
		j := cursor
		for j < len(toks) && toks[j].pos < r.End {
			j++
		}
		cursor = j
		if j >= len(toks) || toks[j].kind != 'i' {
			continue
		}
		alias := ""
		if tokWord(toks[j]) == "as" && j+1 < len(toks) && toks[j+1].kind == 'i' {
			alias = lowerTok(toks[j+1])
		} else if !notAlias[tokWord(toks[j])] {
			alias = lowerTok(toks[j])
		}
		if alias != "" {
			aliases = append(aliases, alias)
		}
	}
	stripped = q
	for i := len(refs) - 1; i >= 0; i-- {
		stripped = stripped[:refs[i].Start] + stripped[refs[i].End:]
	}
	return stripped, aliases, refs, nil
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
// statement reads must be keyed to the fold (allKeyedToRefs) or carry a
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
		// The block's WHERE filters every read in the block, join included:
		// a predicate written after a following JOIN still restricts this
		// read. The old region cut at the next JOIN keyword, so this
		// correct statement was rejected (over-invalidation).
		{"predicate in the block's WHERE after a following join",
			`SELECT COUNT(*) FROM matches m JOIN players p ON m.id = p.match_id WHERE m.status = 'ready'`,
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
		// An attribute equality in a LATER union arm used to reach back
		// into this arm (the region was text-wide), exempting a pool read
		// that carries no predicate — accepted as an accepted residual.
		// Regions are now block-scoped, so the first arm's pool read is
		// rejected: the fixture pins the fix, not a limitation.
		{"an attribute equality in a later arm does not exempt an earlier pool read",
			`SELECT COUNT(*) FROM matches mt, player_stats ps WHERE ps.steam_id = :steam_id` +
				` UNION ALL SELECT COUNT(*) FROM metric('x') AS m, matches mt WHERE mt.id = m.match_id`,
			true, []string{"m"}},
		// A LEFT JOIN that is an ATTRIBUTE lookup onto the fold's rows
		// pools nothing (its rows come from the already-ready-filtered
		// fold), so the blanket LEFT JOIN rejection — which fired before
		// any per-read logic — was over-breadth: this statement's pool read
		// carries the predicate on an inner join.
		{"a LEFT JOIN attribute lookup does not reject a ready-filtered pool read",
			`SELECT COUNT(*) FROM metric('x') AS m JOIN players p ON p.match_id = m.match_id` +
				` JOIN matches mt ON mt.id = p.match_id AND mt.status = 'ready'` +
				` LEFT JOIN matches mt2 ON mt2.id = m.match_id`,
			false, []string{"m"}},
		// USING may follow a table name without being its alias (the gate's
		// notAlias list): the read's alias is `matches`, so its attribute
		// join is recognised. The old clause keyword list lacked `using`,
		// aliased the read `using`, and rejected this correct statement.
		{"a USING read is aliased by its table, not by USING",
			`SELECT COUNT(*) FROM metric('x') AS m JOIN matches USING (id) WHERE matches.id = m.match_id`,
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
// value. `matches` itself is a match-keyed read too: it keys on `id`, which
// matchIDCoverage's spellings know, so a matches read keyed to nothing
// (second fixture's twin) multiplies this match's rows by every match in the
// library and must be checked like any other.
func TestOneMatchSeedRequiresEveryMatchKeyedReadKeyedToTheBind(t *testing.T) {
	const matchIDBindWithUnkeyedTable = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats AS ps, kill_tags AS kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = 'trade'`
	const matchIDBindWithKeyedTable = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats AS ps, kill_tags AS kt` +
		` WHERE ps.match_id = :match_id AND kt.match_id = :match_id AND kt.kind = 'trade'`
	const matchIDBindWithSecondUnkeyedMatches = `SELECT :match_id AS subject_key, '' AS dim, COUNT(*) AS value` +
		` FROM matches mt, matches mt2 WHERE mt.id = :match_id`
	const matchIDBindWithKeyedMatches = `SELECT :match_id AS subject_key, '' AS dim, COUNT(*) AS value` +
		` FROM matches mt WHERE mt.id = :match_id`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"an unkeyed match-keyed table beside the bind", matchIDBindWithUnkeyedTable, "checked", true},
		{"every match-keyed read keyed to the bind", matchIDBindWithKeyedTable, "one-match", false},
		// A matches read keyed only through ANOTHER matches read: mt2 has
		// no keying at all, so it pools every match. `matches` used to be
		// stripped from this branch entirely (it keys on `id`, not
		// `match_id`), which swept this seed past as one-match.
		{"a second matches read keyed to nothing", matchIDBindWithSecondUnkeyedMatches, "checked", true},
		// The over-invalidation guard: a matches read keyed directly to the
		// bind must STAY one-match — the id spelling is exactly what the
		// coverage had to learn, and rejecting it would move shipped seeds.
		{"a matches read keyed to the bind", matchIDBindWithKeyedMatches, "one-match", false},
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

// TestUnionArmAliasCollapseDoesNotPoolAcrossArms pins U2 of the token
// scoping: coverage attaches to an alias DEFINITION (alias + block), never
// to a bare name. Arm 2 reads kill_tags AS `ps`; the old alias-keyed map
// had one `ps` entry grown anywhere in the statement, so arm 1's keying
// covered arm 2's read and arm 2 pooled every match's kill_tags — including
// failed matches — while the sweep stayed green.
func TestUnionArmAliasCollapseDoesNotPoolAcrossArms(t *testing.T) {
	const armPool = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m, player_stats ps WHERE ps.match_id = m.match_id` +
		` UNION ALL SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value` +
		` FROM kill_tags ps WHERE ps.kind = 'trade'`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "union_arm_alias_collapse", Origin: "builtin", Expr: armPool, RunExpr: armPool,
	})
	if bucket != "checked" {
		t.Errorf("arm 2's unkeyed kill_tags read bucketed %q; want checked (a sibling arm's keying covers nothing here):\n%s", bucket, armPool)
	}
	if err == nil {
		t.Errorf("a union arm pooling unkeyed kill_tags passed the sweep:\n%s", armPool)
	}
}

// TestCommentHiddenReadStillHasToBeKeyed pins U3: reads are located from
// tokens, and the lexer drops comments, so `/* hidden */` cannot hide a
// read from the locator. The old regex demanded `from|join|,` immediately
// followed by the name — the comment broke that, the read was never
// located, and only the located occurrences were required to be keyed: the
// hidden third read pooled every match's rows while the sweep stayed green.
func TestCommentHiddenReadStillHasToBeKeyed(t *testing.T) {
	const commentHiddenRead = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt, /* hidden */ kill_tags kt2` +
		` WHERE ps.match_id = :match_id AND kt.match_id = :match_id`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "comment_hidden_read", Origin: "builtin", Expr: commentHiddenRead, RunExpr: commentHiddenRead,
	})
	if bucket != "checked" {
		t.Errorf("the comment-hidden kill_tags read bucketed %q; want checked:\n%s", bucket, commentHiddenRead)
	}
	if err == nil {
		t.Errorf("a seed whose third read is hidden behind a comment passed the sweep:\n%s", commentHiddenRead)
	}
}

// TestPhantomReadInsideAFunctionCallIsNotARead pins O4: a `, table` inside
// a function call, a string or a comment is not a source item. The old
// regex matched it, conjured a phantom `players` read that nothing keyed,
// and rejected this correct seed (over-invalidation). Reads come from the
// token-scoped FROM/JOIN/comma/IN grammar, where COALESCE's argument list
// is not a comma-joined table list.
func TestPhantomReadInsideAFunctionCallIsNotARead(t *testing.T) {
	const phantom = `SELECT :match_id AS subject_key, '' AS dim, COALESCE(SUM(ps.damage), players.name) AS value` +
		` FROM player_stats ps WHERE ps.match_id = :match_id`

	bucket, _, err := classifyPooledSeed(models.MetricRow{
		Name: "phantom_function_read", Origin: "builtin", Expr: phantom, RunExpr: phantom,
	})
	if bucket != "one-match" {
		t.Errorf("a comma inside COALESCE conjured a phantom read: bucket %q; want one-match:\n%s", bucket, phantom)
	}
	if err != nil {
		t.Errorf("the sweep rejected a one-match seed because of a function argument list: %v:\n%s", err, phantom)
	}
}

// TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge characterises the width
// of matchIDCoverage's accepted residual after the narrowing: an edge has
// to be same-block and KEY-SHAPED (a match_id pair, or an `id` side reading
// `matches`). The old edge was any `a.x = b.y` anywhere in the statement, so
// `kt.kind = ps.kind` covered kt — sharing a value is not sharing a match,
// and kt's other matches' rows would pool in. The second fixture is the
// over-invalidation guard: a real match_id chain must still cover.
func TestOneMatchCoverageNeedsAKeyShapedSameBlockEdge(t *testing.T) {
	const valueSharingEdge = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = ps.kind`
	const matchIDChain = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.match_id = ps.match_id`
	// A cross-block edge does not propagate either: the keying lives in a
	// nested subquery whose `ps` is a DIFFERENT definition from the outer
	// one (lexical resolution), so the outer kt stays uncovered.
	const crossBlockEdge = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.match_id IN (` +
		`SELECT o.match_id FROM player_stats o WHERE o.match_id = :match_id)`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"a value-sharing equality covers nothing", valueSharingEdge, "checked", true},
		{"a match_id chain covers", matchIDChain, "one-match", false},
		{"an edge in a nested block does not reach the outer alias", crossBlockEdge, "checked", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "coverage_width", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket {
				t.Errorf("bucket %q, want %q:\n%s", bucket, tc.wantBucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep accepted a seed the coverage must not cover:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a seed whose reads are covered: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestEveryMatchKeyedReadIsRestrictedToReadyMatches pins the rule's
// universal half on the paths where a ready predicate WAS found. The
// locator pin (TestReadyFilterIsCoLocated's comma-joined fixture) proves a
// present predicate is FOUND; these classify-level fixtures prove that is
// not enough: the predicate restricts the matches read it sits on, and
// every OTHER match-keyed read still has to be keyed to a ready-filtered
// read or carry its own restriction — otherwise a cross-joined raw table
// folds every failed match's rows into the value while the sweep passes it
// green. The over-rejection guards keep a keyed statement accepted on both
// the non-folded and the folded path.
func TestEveryMatchKeyedReadIsRestrictedToReadyMatches(t *testing.T) {
	const nonFoldedPredicateOnlyCrossJoin = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt, matches mt` +
		` WHERE mt.status = 'ready' AND ps.steam_id = :steam_id`
	const nonFoldedKeyedToTheReadyRead = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt, matches mt` +
		` WHERE mt.status = 'ready' AND mt.id = ps.match_id AND kt.match_id = ps.match_id` +
		` AND ps.steam_id = :steam_id`
	// The folded path whose predicate was found on a POOL read (not an
	// attribute join): readyFilterOnPoolReads returns nil, and that verdict
	// alone used to accept the statement — kill_tags cross-joins every
	// failed match's rows beside the ready-filtered matches read.
	const foldedPredicateOnlyCrossJoin = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats ps ON ps.match_id = m.match_id` +
		` JOIN matches mt ON mt.id = ps.match_id AND mt.status = 'ready'` +
		`, kill_tags kt WHERE kt.kind = 'trade'`
	const foldedKeyedBesideTheReadyRead = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN player_stats ps ON ps.match_id = m.match_id` +
		` JOIN matches mt ON mt.id = ps.match_id AND mt.status = 'ready'` +
		` JOIN kill_tags kt ON kt.match_id = ps.match_id`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"a predicate on one matches read does not cover a cross-joined table",
			nonFoldedPredicateOnlyCrossJoin, "checked", true},
		{"every match-keyed read keyed to the ready read", nonFoldedKeyedToTheReadyRead, "checked", false},
		{"a folded seed's found predicate does not cover its cross-joined table",
			foldedPredicateOnlyCrossJoin, "checked", true},
		{"a folded seed keyed beside its ready-filtered read", foldedKeyedBesideTheReadyRead, "checked", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "ready_restriction", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket {
				t.Errorf("bucket %q, want %q:\n%s", bucket, tc.wantBucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep accepted a seed whose match-keyed reads are not all restricted to ready matches:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a seed whose every match-keyed read is restricted: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestCoverageCteUnionArmNeedsEveryArmKeyed pins the union-arm leak in direct
// form (closeKeyedCoverage's CTE derivation rule): a CTE body with ONE
// bounded arm beside an unbounded arm must NOT be covered — the rows a CTE
// yields derive from every match-carrying body read, so one unbounded arm
// pools every failed match's rows into the output. The CTE's read in the
// fixture is reached by nothing BUT that derivation (no key-shaped edge
// touches it), so an existential reading of the rule accepts the leak; the
// single-arm keyed twin is the over-rejection control and must stay
// accepted.
func TestCoverageCteUnionArmNeedsEveryArmKeyed(t *testing.T) {
	const keyedArmBesideUnboundedArm = `WITH u AS (` +
		`SELECT ps.match_id AS match_id, ps.damage AS damage FROM player_stats ps` +
		` WHERE ps.steam_id = :steam_id AND ps.match_id IN (SELECT id FROM matches WHERE status = 'ready')` +
		` UNION ALL` +
		` SELECT kt.match_id AS match_id, kt.damage AS damage FROM kill_tags kt WHERE kt.kind = 'trade')` +
		` SELECT :steam_id AS subject_key, '' AS dim, SUM(u.damage) AS value` +
		` FROM matches mt, u WHERE mt.status = 'ready'`
	const singleKeyedArm = `WITH u AS (` +
		`SELECT ps.match_id AS match_id, ps.damage AS damage FROM player_stats ps` +
		` WHERE ps.steam_id = :steam_id AND ps.match_id IN (SELECT id FROM matches WHERE status = 'ready'))` +
		` SELECT :steam_id AS subject_key, '' AS dim, SUM(u.damage) AS value` +
		` FROM matches mt, u WHERE mt.status = 'ready'`

	cases := []struct {
		name    string
		sql     string
		wantErr bool
	}{
		{"one bounded arm beside an unbounded arm", keyedArmBesideUnboundedArm, true},
		{"the single-arm keyed twin", singleKeyedArm, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "cte_union_arm", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != "checked" {
				t.Errorf("bucket %q, want checked:\n%s", bucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep covered a CTE whose body has an unbounded arm:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a CTE whose every body arm is keyed: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestCoverageMembershipSeedNeedsInAndMatchCarryingSubquery pins the membership
// half of closeKeyedCoverage's documented leak-preventions: `match_id NOT
// IN (…)` never matches the seed pattern (an inverted predicate restricts
// the read to every match OUTSIDE the subquery, not to the subquery's
// matches), and a subquery with no match-carrying read yields no seed at
// all. The `IN` twin over a covered subquery is the over-rejection control:
// it must stay accepted. Both refusals run behind a ready-filtered matches
// read, so the predicate check passes and the verdict comes from the
// membership rule itself.
func TestCoverageMembershipSeedNeedsInAndMatchCarryingSubquery(t *testing.T) {
	const skeleton = `SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value` +
		` FROM events e, matches mt WHERE mt.status = 'ready' AND `
	const notInMembership = skeleton + `e.match_id NOT IN (SELECT id FROM matches WHERE status = 'ready')`
	const inWithoutMatchCarryingRead = skeleton + `e.match_id IN (SELECT name FROM weapons)`
	const inWithCoveredSubquery = skeleton + `e.match_id IN (SELECT id FROM matches WHERE status = 'ready')`

	cases := []struct {
		name    string
		sql     string
		wantErr bool
	}{
		{"NOT IN does not count as membership", notInMembership, true},
		{"a subquery with no match-carrying read covers nothing", inWithoutMatchCarryingRead, true},
		{"IN over a covered subquery covers the read", inWithCoveredSubquery, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "membership_seed", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != "checked" {
				t.Errorf("bucket %q, want checked:\n%s", bucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep grew a membership seed the pattern must not match:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected an IN membership seed over a covered subquery: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestCteCoverageGrowsOnlyFromSeeds pins the fixpoint's seed rule
// (closeKeyedCoverage's reverse CTE derivation): two unrestricted CTEs
// correlated to each other cannot cover each other — every derivation grows
// from a seed (a ready-filtered read, a fold, a membership subquery), and a
// key-shaped correlation between two uncovered reads restricts nothing. The
// seeded twin, where one CTE correlates onto the ready-filtered matches
// read and the other follows from it, is the over-rejection control: it
// must stay accepted.
func TestCteCoverageGrowsOnlyFromSeeds(t *testing.T) {
	const ctes = `WITH a AS (SELECT kt.match_id AS mid, kt.kind AS kind FROM kill_tags kt WHERE kt.kind = 'trade'),` +
		` b AS (SELECT ps.match_id AS match_id, ps.damage AS damage FROM player_stats ps WHERE ps.steam_id = :steam_id)` +
		` SELECT :steam_id AS subject_key, '' AS dim, SUM(b.damage) AS value` +
		` FROM matches mt, a, b WHERE mt.status = 'ready' AND `
	const twoUnseededCtes = ctes + `a.mid = b.match_id`
	const oneSeededCte = ctes + `a.mid = mt.id AND b.match_id = a.mid`

	cases := []struct {
		name    string
		sql     string
		wantErr bool
	}{
		{"two unseeded CTEs correlated only to each other", twoUnseededCtes, true},
		{"one CTE seeded from the ready-filtered read", oneSeededCte, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "cte_seed_bootstrap", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != "checked" {
				t.Errorf("bucket %q, want checked:\n%s", bucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the fixpoint covered two CTEs that grew from no seed:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a CTE chain seeded from a ready-filtered read: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestCoverageEdgesNeedAConjunctivePosition pins the clause-context rule:
// an equality grows coverage only from a conjunctive WHERE/ON/HAVING
// position — a SELECT-list equality and an OR-branch equality share values
// with rows that pass anyway, so they restrict nothing and must not claim a
// read is keyed. The same gate covers the `:match_id` keying spellings (an
// OR'd bind keys nothing either). The conjunctive fixture is the
// over-rejection guard: the identical equality after AND must still cover.
func TestCoverageEdgesNeedAConjunctivePosition(t *testing.T) {
	const selectListEquality = `SELECT :match_id AS subject_key, kt.match_id = ps.match_id AS same, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = 'trade'`
	const orBranchEquality = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = 'trade' OR kt.match_id = ps.match_id`
	const orBranchBind = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id OR kt.match_id = :match_id`
	const conjunctiveEquality = `SELECT :match_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM player_stats ps, kill_tags kt` +
		` WHERE ps.match_id = :match_id AND kt.kind = 'trade' AND kt.match_id = ps.match_id`

	cases := []struct {
		name       string
		sql        string
		wantBucket string
		wantErr    bool
	}{
		{"a SELECT-list equality covers nothing", selectListEquality, "checked", true},
		{"an OR-branch equality covers nothing", orBranchEquality, "checked", true},
		{"an OR'd bind keying covers nothing", orBranchBind, "checked", true},
		{"a conjunctive equality covers", conjunctiveEquality, "one-match", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "clause_context", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket {
				t.Errorf("bucket %q, want %q:\n%s", bucket, tc.wantBucket, tc.sql)
			}
			if tc.wantErr && err == nil {
				t.Errorf("the sweep accepted a seed keyed only from a non-restricting position:\n%s", tc.sql)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("the sweep rejected a seed whose keying is conjunctive: %v:\n%s", err, tc.sql)
			}
		})
	}
}

// TestFoldDetectionMatchesTheSaveGateSpellings pins the sweep's metric( )
// grammar to the save gate's: detection, stripping and alias capture come
// from the gate's token parse (statementRefs), so the gate-legal spaced
// spelling `metric ( 'name' )` folds exactly like `metric('name')` — the
// substring/regex grammar missed it (such a seed misrouted to the
// non-folded path: under-checked with a predicate-carrying matches read,
// over-rejected without one) and missed a quoted alias `AS "m"`
// (over-rejection). The compact spelling is the control: it must keep
// classifying as it always did.
func TestFoldDetectionMatchesTheSaveGateSpellings(t *testing.T) {
	const compactFold = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS m` +
		` JOIN matches mt ON mt.id = m.match_id` +
		` JOIN player_stats ps ON ps.match_id = m.match_id`
	const spacedFold = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric ( 'match_total_damage' ) AS m` +
		` JOIN matches mt ON mt.id = m.match_id` +
		` JOIN player_stats ps ON ps.match_id = m.match_id`
	const quotedAliasFold = `SELECT :steam_id AS subject_key, '' AS dim, SUM(ps.damage) AS value` +
		` FROM metric('match_total_damage') AS "m"` +
		` JOIN matches mt ON mt.id = m.match_id` +
		` JOIN player_stats ps ON ps.match_id = m.match_id`

	refs, err := statementRefs(`SELECT 1 FROM metric ( 'match_kills' ) AS m`)
	if err != nil {
		t.Fatalf("statementRefs on the gate-legal spaced spelling: %v", err)
	}
	if len(refs) != 1 || refs[0].Name != "match_kills" {
		t.Fatalf("statementRefs counted %d refs (%+v); want the spaced construct parsed as one ref", len(refs), refs)
	}

	cases := []struct {
		name       string
		sql        string
		wantBucket string
	}{
		{"the compact spelling folds", compactFold, "folded"},
		{"the spaced spelling folds identically", spacedFold, "folded"},
		{"a quoted alias folds", quotedAliasFold, "folded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bucket, _, err := classifyPooledSeed(models.MetricRow{
				Name: "fold_spelling", Origin: "builtin", Expr: tc.sql, RunExpr: tc.sql,
			})
			if bucket != tc.wantBucket || err != nil {
				t.Errorf("bucket %q, err %v; want %q with no error:\n%s", bucket, err, tc.wantBucket, tc.sql)
			}
		})
	}
}
