package store

import (
	"fmt"
	"sort"
	"strings"
)

// The metric gate's statement half: what a metric statement may be, which
// tables it reads, and which binds it carries. It sits beside the
// console's lexer so both share one tokenizer; the gate itself (statement
// + table + bind + metric() resolution) is internal/metrics.GateSQL, and
// every metric path reaches it through there. Nothing here executes SQL.
//
// The checks, in order:
//
//  1. ValidateReadOnlySQL — the console's layer 1, reused as-is: one
//     statement, no write verb anywhere (CREATE — and so CREATE VIEW — is
//     a write verb), no non-read PRAGMA.
//  2. The leading keyword is SELECT or WITH. The metric path needs no
//     more: EXPLAIN, PRAGMA and VALUES are refused here although the
//     console admits them.
//  3. Table resolution, fail-closed: every FROM item (comma-joined items
//     included), every JOIN target, every `IN <table>` operand — inside
//     subqueries and CTE bodies too — must resolve to a physical table on
//     the metric-readable allowlist, a CTE name, a metric('…') reference,
//     a pure table-valued function (json_each/json_tree) or a subquery.
//     Anything else refuses the statement, so the touched set is never
//     silently short.
//  4. Binds are collected (see MetricStatement.Binds); the metrics gate
//     decides which are accepted.

// MetricReadableTables lists the tables a metric statement may read, sorted:
// the readable side of metricReadable, for the Builder's completions.
func MetricReadableTables() []string {
	out := make([]string, 0, len(metricReadable))
	for name, ok := range metricReadable {
		if ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// metricReadable is THE metric-readable allowlist, ONE explicit classification of every schema table: readable
// (true) or denied (false). The readable tables are the fact tables and
// the engine-read tables: `players` (the humans-only lookup), `matches`
// and `metric_values` (the ref join,
// reached only through metric('…') — see AnalyzeMetricSQL's refAliases).
// generic_events is readable by decision (03 §2). The map zone sets are
// readable by the owner's ruling (a user aggregates over their own zones —
// see their entry). Everything else is denied,
// including sqlite_* and the other app tables.
//
// TestMetricReadableClassifiesEverySchemaTable fails when a schema table
// is missing here, so a new table can never become readable by accident.
var metricReadable = map[string]bool{
	// Source tables.
	"events":                    true,
	"kill_tags":                 true,
	"encounters":                true,
	"encounter_windows":         true,
	"encounter_window_samples":  true,
	"rounds":                    true,
	"player_stats":              true,
	"player_round_stats":        true,
	"round_economy":             true,
	"utility_events":            true,
	"grenade_links":             true,
	"chat":                      true,
	"match_trade_opps":          true,
	"round_classifications":     true,
	"round_side_classes":        true,
	"round_player_sides":        true,
	"round_player_freeze_equip": true,
	// round_player_freeze_gear is the freeze-end loadout snapshot (the
	// kit/armor/helmet-inclusive gear list beside the values above): a
	// fact table like its sibling — readable, so a metric may break the
	// same instant's gear down; a roster read still filters bots.
	"round_player_freeze_gear": true,
	// Engine-read tables.
	"matches": true,
	"players": true,
	// The raw payload escape hatch (owner, 2026-11-20; 03 §2).
	"generic_events": true,

	// Denied. metric_values is classified denied for AUTHOR reads: a stored
	// value is reached only through metric('…'), which the compiler joins
	// under its own alias (AnalyzeMetricSQL's refAliases). generic_events
	// is the raw-payload table; the rest are fact tables
	// outside the source list, app state, the engine's own tables and
	// voice (sidecar-only).
	"metric_values":      false,
	"metric_runs":        false,
	"metric_mark_seq":    false,
	"teams":              true,
	"round_player_money": true,
	"death_inventory":    true,
	"death_positions":    true,
	"weapons":            true,
	"sound_events":       true,
	"components":         false,
	"layout_placements":  false,
	"builtin_overrides":  false,
	"warnings":           false,
	"jobs":               false,
	"query_history":      false,
	"saved_queries":      false,
	"saved_filters":      false,
	"report_templates":   false,
	"plugins":            false,
	"analysis_config":    false,
	// The buy-threshold rule definitions and their extracted price input
	// (models.BuyLoadouts / equipment_prices): denied like
	// analysis_config — a metric must not read the rules its own
	// freshness is gated on.
	"buy_loadouts":     false,
	"equipment_prices": false,
	"metrics":          false,
	"metric_deps":      false,
	"component_refs":   false,
	"player_career":    false,
	// Forced trade opportunities — provenance of the forced subset of
	// match_trade_opps.opps (which already includes it). No metric needs
	// the split: denied like app state; flip deliberately if a breakdown
	// metric ever ships.
	"match_trade_forced_opps": false,
	// Avatar fetch bookkeeping (requested_at, status per steam_id): app
	// state, not a match fact.
	"player_avatars": false,
	// The zone-event linkages: which zone each stored event/grenade row sits in,
	// resolved against the map's ACTIVE zone set at analyze time (owner ruling:
	// a user aggregates over their own zones, so the linkage is a fact a metric
	// may read — unlike the engine's own tables below).
	"event_zones": true,
	// Learned floors behind the replay's elevation marks: app state.
	"floor_spots": false,
	"floor_scans": false,
	// The zone-set WRITE hook's per-match record of which effective zone set its
	// linkages were computed against (store zoneSetChanged): provenance of the
	// linkage, not a fact a metric reads — denied like floor_scans.
	"zone_scans": false,
	// Map zone sets (zone_sets, zone_set_zones, zone_set_overrides, zone_set_override_zones,
	// map_zone_selection): the map's own zone definitions, not match facts — readable
	// (owner ruling, 2026-12-10): a zone set is USER data a metric must be able to
	// aggregate over ("hamstringing our users" to hide it), the same standing the
	// extracted zone data has in the zone views. A metric still cannot read the rule
	// values its own freshness is gated on (analysis_config, buy_loadouts below), and
	// every write to these tables marks the metrics that read them behind
	// (zoneSetTouchedTables).
	"zone_sets":               true,
	"zone_set_zones":          true,
	"zone_set_overrides":      true,
	"zone_set_override_zones": true,
	"map_zone_selection":      true,
	// Extracted map packs (map_packs): the manifest the replay and the zone
	// views read, app state from the CS2 install, not match facts.
	"map_packs":          false,
	"extraction_pending": false,
}

// metricReadableTable reports whether a metric may read the named physical
// table. Names are case-insensitive (SQLite identifiers are); sqlite_* and
// any unclassified name are denied.
func metricReadableTable(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "sqlite_") {
		return false
	}
	return metricReadable[name]
}

// knownTableName reports whether name is a classified schema table or a
// sqlite_* table — the names a CTE may not shadow.
func knownTableName(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "sqlite_") {
		return true
	}
	_, ok := metricReadable[name]
	return ok
}

// pureTableFunctions are the table-valued functions a statement may read
// FROM: they expand their arguments (a payload column, a literal) and
// read no table, so they add nothing to the touched set. Every other
// table-valued function (pragma_*, …) is refused.
var pureTableFunctions = map[string]bool{"json_each": true, "json_tree": true}

// GateError is a metric-gate refusal: a user-facing message plus the byte
// offset it points at (0 = the statement as a whole).
type GateError struct {
	Message string
	Pos     int
}

func (e *GateError) Error() string { return e.Message }

// MetricSQLRef is one metric('name') construct in a statement: the
// referenced name, the byte offset of its quoted literal (Pos) and the
// half-open byte span of the whole construct (Start up to End, the
// `metric` keyword through the closing parenthesis), which the run uses
// to rewrite it.
type MetricSQLRef struct {
	Name  string
	Pos   int
	Start int
	End   int
}

// MetricStatement is what the gate's statement half derives from an
// accepted statement.
type MetricStatement struct {
	// Touched is every physical table the statement reads, lower-case,
	// sorted and distinct (empty when it reads none — still determined).
	Touched []string
	// Refs is every metric('name') construct, in textual order.
	Refs []MetricSQLRef
	// Binds is every bind marker, in textual order, spelled as written:
	// ":name", "@name", "$name" or "?" (positional).
	Binds []string
}

// AnalyzeMetricSQL runs the gate's statement and table checks over one
// statement (see the file doc) and derives its touched tables, its
// metric() references and its binds. refAliases names the aliases under
// which the statement reads stored values ON BEHALF OF metric() references
// the caller has already resolved (the expression compiler's own ref
// joins); a read of the stored values under any other alias — or with
// refAliases nil — is refused like every denied table.
func AnalyzeMetricSQL(q string, refAliases map[string]bool) (MetricStatement, *GateError) {
	if err := ValidateReadOnlySQL(q); err != nil {
		// A statement that is not a read at all (sugar text, a bare
		// keyword the read-only layer does not know) gets the metric's
		// own clear message; the write verbs keep their specific copy.
		if strings.HasPrefix(err.Error(), "expected SELECT/WITH") {
			return MetricStatement{}, &GateError{Message: "a metric is one SELECT or WITH statement"}
		}
		return MetricStatement{}, &GateError{Message: err.Error()}
	}
	toks, err := lexSQL(q) // cannot fail: ValidateReadOnlySQL lexed it
	if err != nil {
		return MetricStatement{}, &GateError{Message: err.Error()}
	}
	if toks[len(toks)-1].text == ";" {
		toks = toks[:len(toks)-1]
	}
	if len(toks) == 0 {
		return MetricStatement{}, &GateError{Message: "a metric is one SELECT or WITH statement"}
	}
	// The read-only layer admits EXPLAIN, PRAGMA and VALUES; a metric is
	// one SELECT or WITH and nothing else (the file doc's rule 2).
	if lead := strings.ToLower(toks[0].text); toks[0].kind != 'i' || (lead != "select" && lead != "with") {
		return MetricStatement{}, &GateError{Message: "a metric is one SELECT or WITH statement", Pos: toks[0].pos}
	}
	r := &tableResolver{toks: toks, refAliases: refAliases, touched: map[string]bool{}, ctes: map[string]bool{}}
	if gerr := r.run(); gerr != nil {
		return MetricStatement{}, gerr
	}
	out := MetricStatement{Touched: make([]string, 0, len(r.touched)), Refs: r.refs, Binds: r.binds()}
	for t := range r.touched {
		out.Touched = append(out.Touched, t)
	}
	sort.Strings(out.Touched)
	return out, nil
}

// StatementBinds returns the reserved bind markers a statement uses, in
// textual order, from its tokens alone: no table, metric() or read-only
// checks run, so a statement the gate would refuse still reports its
// binds. It is nil for text the lexer cannot read.
func StatementBinds(q string) []string {
	toks, err := lexSQL(q)
	if err != nil {
		return nil
	}
	r := &tableResolver{toks: toks}
	return r.binds()
}

// StatementRefs returns the metric('name') constructs of a statement, in
// textual order, through the GATE'S OWN parse (metricRef — token-based, so
// `metric ( 'name' )` with spaces is one reference, exactly as the gate
// counts it) with no table or bind checks: a statement whose tables the
// gate would still refuse still reports its refs. The error is the gate's
// own refusal for a metric( call whose argument is not one quoted name.
// Callers that need the aliases those references are given read the tokens
// after each ref's End — the same place the stripped statement's source
// item records them.
func StatementRefs(q string) ([]MetricSQLRef, error) {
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

// tableResolver walks one statement's tokens.
type tableResolver struct {
	toks       []sqlTok
	match      []int // index of the matching ')' for every '('
	refAliases map[string]bool
	touched    map[string]bool
	ctes       map[string]bool
	refs       []MetricSQLRef
}

// binds collects the bind markers of the statement, in textual order. A
// marker is `?` (positional), or a sigil (`:`, `@`, `$`) immediately
// followed by a name — the same rule HasParameters applies.
func (r *tableResolver) binds() []string {
	var out []string
	for i, t := range r.toks {
		if t.kind != 'p' {
			continue
		}
		switch t.text {
		case "?":
			out = append(out, "?")
		case ":", "@", "$":
			if i+1 < len(r.toks) && (r.toks[i+1].kind == 'i' || r.toks[i+1].kind == 'n') {
				out = append(out, t.text+r.toks[i+1].text)
			}
		}
	}
	return out
}

// fromEnd are the keywords that close a FROM clause at its own depth.
var fromEnd = map[string]bool{
	"where": true, "group": true, "having": true, "window": true, "order": true,
	"limit": true, "union": true, "intersect": true, "except": true,
	"select": true, "values": true, "returning": true,
}

// notAlias are keywords that may follow a FROM/JOIN item and are never
// its bare alias.
var notAlias = map[string]bool{
	"where": true, "group": true, "having": true, "window": true, "order": true,
	"limit": true, "union": true, "intersect": true, "except": true, "join": true,
	"left": true, "right": true, "full": true, "inner": true, "cross": true,
	"natural": true, "outer": true, "on": true, "using": true, "indexed": true,
	"not": true, "select": true, "values": true,
}

func (r *tableResolver) word(i int) string {
	if i < 0 || i >= len(r.toks) || r.toks[i].kind != 'i' {
		return ""
	}
	return strings.ToLower(r.toks[i].text)
}

func (r *tableResolver) text(i int) string {
	if i < 0 || i >= len(r.toks) {
		return ""
	}
	return r.toks[i].text
}

func (r *tableResolver) pos(i int) int {
	if i >= len(r.toks) {
		if len(r.toks) == 0 {
			return 0
		}
		return r.toks[len(r.toks)-1].pos
	}
	return r.toks[i].pos
}

// name returns the identifier at i, unquoting a "double-quoted" name
// (doubled quotes unescaped) and lower-casing it; ok is false when the
// token is not an identifier.
func (r *tableResolver) name(i int) (string, bool) {
	if i >= len(r.toks) || r.toks[i].kind != 'i' {
		return "", false
	}
	t := r.toks[i].text
	if strings.HasPrefix(t, `"`) {
		t = strings.ReplaceAll(t[1:len(t)-1], `""`, `"`)
	}
	return strings.ToLower(t), true
}

func (r *tableResolver) run() *GateError {
	// Parenthesis matching first: every later step skips balanced groups.
	r.match = make([]int, len(r.toks))
	var stack []int
	for i, t := range r.toks {
		switch t.text {
		case "(":
			stack = append(stack, i)
		case ")":
			if len(stack) == 0 {
				return &GateError{Message: "unbalanced parentheses", Pos: t.pos}
			}
			r.match[stack[len(stack)-1]] = i
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) > 0 {
		return &GateError{Message: "unbalanced parentheses", Pos: r.toks[stack[0]].pos}
	}
	// CTE names before any FROM is resolved (a body may read an earlier
	// CTE, a recursive one itself).
	for i := range r.toks {
		if r.word(i) == "with" {
			if gerr := r.collectCTEs(i + 1); gerr != nil {
				return gerr
			}
		}
	}
	for i := range r.toks {
		switch r.word(i) {
		case "metric":
			if r.text(i+1) == "(" {
				if gerr := r.metricRef(i); gerr != nil {
					return gerr
				}
			}
		case "from":
			// `a IS [NOT] DISTINCT FROM b` compares values; it reads nothing.
			if r.word(i-1) == "distinct" {
				continue
			}
			if gerr := r.fromList(i + 1); gerr != nil {
				return gerr
			}
		case "join":
			if _, gerr := r.item(i+1, "JOIN"); gerr != nil {
				return gerr
			}
		case "in":
			// `x IN tbl` reads the table; `x IN (…)` is a list or a
			// subquery (its own FROM is resolved where it stands).
			if i+1 < len(r.toks) && r.toks[i+1].kind == 'i' {
				if _, gerr := r.item(i+1, "IN"); gerr != nil {
					return gerr
				}
			}
		}
	}
	return nil
}

// collectCTEs records the names of one WITH clause starting at i.
func (r *tableResolver) collectCTEs(i int) *GateError {
	if r.word(i) == "recursive" {
		i++
	}
	for {
		name, ok := r.name(i)
		if !ok {
			return &GateError{Message: "expected a name after WITH", Pos: r.pos(i)}
		}
		if knownTableName(name) {
			return &GateError{Message: fmt.Sprintf("the WITH name %q is already a table name; pick another", name), Pos: r.pos(i)}
		}
		r.ctes[name] = true
		i++
		if r.text(i) == "(" {
			i = r.match[i] + 1
		}
		if r.word(i) != "as" {
			return &GateError{Message: fmt.Sprintf("expected AS after the WITH name %q", name), Pos: r.pos(i)}
		}
		i++
		if r.word(i) == "not" {
			i++
		}
		if r.word(i) == "materialized" {
			i++
		}
		if r.text(i) != "(" {
			return &GateError{Message: fmt.Sprintf("expected a parenthesized query for the WITH name %q", name), Pos: r.pos(i)}
		}
		i = r.match[i] + 1
		if r.text(i) != "," {
			return nil
		}
		i++
	}
}

// metricRef records one metric('name') construct at i (the `metric`
// token); any other argument shape is refused.
func (r *tableResolver) metricRef(i int) *GateError {
	if i+3 >= len(r.toks) || r.toks[i+2].kind != 's' || r.text(i+3) != ")" {
		return &GateError{Message: "metric() takes one quoted metric name, like metric('match_kills')", Pos: r.pos(i)}
	}
	lit := r.toks[i+2].text
	r.refs = append(r.refs, MetricSQLRef{
		Name:  strings.ReplaceAll(lit[1:len(lit)-1], "''", "'"),
		Pos:   r.toks[i+2].pos,
		Start: r.toks[i].pos,
		End:   r.toks[i+3].pos + len(")"),
	})
	return nil
}

// fromList resolves a FROM clause starting at i: its first item, then
// every comma-separated item at the same depth until the clause ends.
// JOIN targets inside it are resolved by run's own JOIN case.
func (r *tableResolver) fromList(i int) *GateError {
	j, gerr := r.item(i, "FROM")
	if gerr != nil {
		return gerr
	}
	for j < len(r.toks) {
		t := r.toks[j]
		switch {
		case t.text == "(":
			j = r.match[j] + 1
		case t.text == ")":
			return nil // the enclosing subquery ends the clause
		case t.text == ",":
			if j, gerr = r.item(j+1, "a comma join"); gerr != nil {
				return gerr
			}
		case fromEnd[r.word(j)]:
			return nil
		default:
			j++
		}
	}
	return nil
}

// item resolves ONE source item at i (after FROM, JOIN, a comma or IN)
// and returns the index just past it (name, optional alias). where is the
// position's name for the refusal copy.
func (r *tableResolver) item(i int, where string) (int, *GateError) {
	if i >= len(r.toks) {
		return i, &GateError{Message: fmt.Sprintf("expected a table after %s", where), Pos: r.pos(i)}
	}
	if r.text(i) == "(" {
		// A subquery: its own FROM is resolved where it stands. A
		// parenthesized join list is refused (fail-closed).
		switch r.word(i + 1) {
		case "select", "with", "values":
			return r.match[i] + 1, nil
		}
		return i, &GateError{Message: "parenthesized join lists aren't supported; join the tables directly", Pos: r.pos(i)}
	}
	name, ok := r.name(i)
	if !ok {
		return i, &GateError{Message: fmt.Sprintf("can't tell which table %s reads (%s); name tables plainly or in double quotes", where, r.text(i)), Pos: r.pos(i)}
	}
	start := i
	i++
	if r.text(i) == "." {
		if name != "main" {
			return i, &GateError{Message: fmt.Sprintf("only the library's own tables can be read (got %q)", name), Pos: r.pos(start)}
		}
		if name, ok = r.name(i + 1); !ok {
			return i, &GateError{Message: fmt.Sprintf("can't tell which table %s reads", where), Pos: r.pos(i + 1)}
		}
		i += 2
	}
	if r.text(i) == "(" {
		// A table-valued function (or the metric() construct, recorded by run).
		end := r.match[i] + 1
		switch {
		case name == "metric":
		case pureTableFunctions[name]:
		default:
			return i, &GateError{Message: fmt.Sprintf("%s() can't be read in a metric", name), Pos: r.pos(start)}
		}
		return r.skipAlias(end), nil
	}
	alias := ""
	next := r.skipAlias(i)
	if next > i {
		alias, _ = r.name(next - 1)
	}
	switch {
	case r.ctes[name]:
	case name == "metric_values" && r.refAliases[alias]:
		// The compiler's own join for a metric() it has already resolved.
	case !metricReadableTable(name):
		return i, &GateError{Message: fmt.Sprintf("metrics can't read %q; only match data is readable", name), Pos: r.pos(start)}
	default:
		r.touched[name] = true
	}
	return next, nil
}

// skipAlias returns the index past an optional `[AS] alias` at i.
func (r *tableResolver) skipAlias(i int) int {
	if r.word(i) == "as" {
		return i + 2
	}
	if w := r.word(i); w != "" && !notAlias[w] {
		return i + 1 // a bare or "quoted" alias
	}
	return i
}

// componentStoredTables are the stored metric tables a component's query(sql)
// may not name. metric_values holds the derived rows a metric wrote, and a
// direct SELECT reads them with no freshness check; only metric('…') reads
// them through the freshness path. metric_runs (run records stamped with
// versions), metric_mark_seq (the mark axis a store re-reads) and metric_deps
// (the dependency edges) are the same kind of stored state, so they are
// refused with the same message.
var componentStoredTables = map[string]bool{
	"metric_values":   true,
	"metric_runs":     true,
	"metric_mark_seq": true,
	"metric_deps":     true,
}

// componentSqliteDbpage is refused as a raw-page read: it exposes the same
// stored rows as the tables above, outside any table name.
const componentSqliteDbpage = "sqlite_dbpage"

// componentValuesRefusal is the refusal's replacement clause, shared by
// tests and the message so the wording cannot drift.
const componentValuesRefusal = "use metric(...) so stale rows are excluded"

// ValidateComponentReadSQL is the component read gate (ReadUnbounded): the
// console's statement policy (ValidateReadOnlySQL), then a refusal of any
// identifier or string literal naming a stored-value table. The check is
// token-level, so every spelling is caught (bare, quoted, schema-qualified,
// bracketed, a CTE body, a subquery, a string literal used as a name).
// It is deliberately over-strict on a string literal: a component has no
// reason to spell the table name as data.
func ValidateComponentReadSQL(q string) error {
	return validateStoredValueRead(q, "components")
}

// ValidateConsoleReadSQL is the SQL console's read gate (Session.Run): the
// same table check as ValidateComponentReadSQL, so the stored-value rule
// lives in one place. The console reads metric values only through
// metric('name'), which the metric path resolves on demand.
func ValidateConsoleReadSQL(q string) error {
	return validateStoredValueRead(q, "the console")
}

// validateStoredValueRead is the shared body of both read gates: the
// console statement policy, then a refusal naming who asked (subject) for
// any stored-value table or raw page. Errors carry subject so each surface
// words its own refusal; the replacement clause is shared.
func validateStoredValueRead(q, subject string) error {
	if err := ValidateReadOnlySQL(q); err != nil {
		return err
	}
	toks, err := lexSQL(q) // cannot fail: ValidateReadOnlySQL lexed it
	if err != nil {
		return err
	}
	for _, t := range toks {
		if t.kind != 'i' && t.kind != 's' {
			continue
		}
		name := strings.ToLower(strings.Trim(t.text, `"'`))
		switch {
		case componentStoredTables[name]:
			return fmt.Errorf("%s cannot read stored metric values directly; %s", subject, componentValuesRefusal)
		case name == componentSqliteDbpage:
			return fmt.Errorf("%s cannot read raw database pages; %s", subject, componentValuesRefusal)
		}
	}
	return nil
}
