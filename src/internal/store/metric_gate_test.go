package store

import (
	"reflect"
	"strings"
	"testing"
)

// TestMetricReadableClassifiesEverySchemaTable is the allowlist pin: every
// table the schema creates is classified readable or denied in
// metricReadable, and every classified name is a schema table. A new table
// fails here until someone classifies it — it can never become readable by
// accident.
func TestMetricReadableClassifiesEverySchemaTable(t *testing.T) {
	s := openMem(t)
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	inSchema := map[string]bool{}
	for _, n := range names {
		inSchema[n] = true
		if _, ok := metricReadable[strings.ToLower(n)]; !ok && !strings.HasPrefix(strings.ToLower(n), "sqlite_") {
			t.Errorf("schema tables not classified in metricReadable (readable or denied) — classify them: %s", n)
		}
	}
	for n := range metricReadable {
		if !inSchema[n] {
			t.Errorf("metricReadable classifies %q, which is not a schema table", n)
		}
	}
}

// TestMetricReadableSettledList pins the classification itself
func TestMetricReadableSettledList(t *testing.T) {
	readable := []string{"events", "kill_tags", "rounds", "player_stats", "player_round_stats",
		"round_economy", "utility_events", "chat", "match_trade_opps",
		"round_classifications", "round_side_classes", "round_player_sides", "matches", "players",
		"PLAYER_STATS", "generic_events", "teams", "round_player_money", "sound_events", "death_positions",
		// The career rollup (owner ruling, 2026-12-14): the streak metric
		// reads player_career.
		"player_career",
		// The zone-event linkages and the map zone sets themselves (the owner's
		// ruling: a user aggregates over their own zones, in metrics they author).
		"event_zones", "zone_sets", "zone_set_zones", "zone_set_overrides",
		"zone_set_override_zones", "map_zone_selection"}
	denied := []string{"sqlite_master", "sqlite_schema", "sqlite_sequence", "metric_values",
		"metric_mark_seq",
		"jobs", "query_history", "saved_queries",
		"report_templates", "plugins", "analysis_config", "layout_placements",
		"metrics", "metric_deps", "warnings", "match_trade_forced_opps", "no_such_table"}
	for _, n := range readable {
		if !metricReadableTable(n) {
			t.Errorf("%q must be readable", n)
		}
	}
	for _, n := range denied {
		if metricReadableTable(n) {
			t.Errorf("%q must be denied", n)
		}
	}
}

// TestZoneReadableTablesMatchZoneSetLists pins the parity between the gate's readable
// zone tables (metric_gate's promise: "every write to these tables marks the metrics
// that read them behind") and BOTH bump lists zoneSetChanged walks (zoneSetTouchedTables
// for an effective change, zoneSetDefinitionTables for a definition-only one). The three
// lists live in different files and only the gate's side was pinned literally: adding a
// readable zone table without adding it to zoneSetTouchedTables is exactly how a stored
// value ends up served as fresh after its table moved (the silent-stale shape), and the
// definition list is the same defect one list over — a gate-readable zone table missing
// from it silently skips the definition-only bump. A bump list entry the gate does not
// make readable marks metrics that cannot read it.
func TestZoneReadableTablesMatchZoneSetLists(t *testing.T) {
	// The zone family by name: the linkages plus the zone-set definitions —
	// anything readable named event_zones, zone_* or map_zone_*.
	inFamily := func(name string) bool {
		return name == "event_zones" || strings.HasPrefix(name, "zone_") || strings.HasPrefix(name, "map_zone_")
	}
	readable := map[string]bool{}
	for name, ok := range metricReadable {
		if ok && inFamily(name) {
			readable[name] = true
		}
	}
	touched := map[string]bool{}
	for _, name := range zoneSetTouchedTables {
		touched[name] = true
	}
	definition := map[string]bool{}
	for _, name := range zoneSetDefinitionTables {
		definition[name] = true
	}
	for name := range readable {
		if !touched[name] {
			t.Errorf("gate-readable zone table %q is missing from zoneSetTouchedTables — a write to it would not mark its readers behind", name)
		}
		// The linkages (event_zones) are the one readable family table a
		// DEFINITION-only write never moves: a definition write leaves every
		// reader's effective set — and therefore its linkages — unchanged.
		if name != "event_zones" && !definition[name] {
			t.Errorf("gate-readable zone table %q is missing from zoneSetDefinitionTables — a definition-only write to it would skip the bump", name)
		}
	}
	for name := range touched {
		if !readable[name] {
			t.Errorf("zoneSetTouchedTables holds %q, which the gate does not make readable — zoneSetChanged would bump metrics that cannot read it", name)
		}
	}
	for name := range definition {
		if !readable[name] {
			t.Errorf("zoneSetDefinitionTables holds %q, which the gate does not make readable — zoneSetChanged would bump metrics that cannot read it", name)
		}
		if !touched[name] {
			t.Errorf("zoneSetDefinitionTables holds %q, which zoneSetTouchedTables lacks — a definition-only write and an effective one would disagree", name)
		}
	}
}

// TestMetricGateRefusals pins one refusal per rule.
func TestMetricGateRefusals(t *testing.T) {
	cases := []struct {
		name, q, want string
	}{
		{"multi-statement", "SELECT 1 FROM players; SELECT 2 FROM players", "single statement"},
		{"write verb", "DELETE FROM players", "delete statements are not allowed"},
		{"write verb in CTE", "WITH x AS (SELECT 1) INSERT INTO players SELECT * FROM x", "insert statements are not allowed"},
		{"create view", "CREATE VIEW v AS SELECT * FROM players", "create statements are not allowed"},
		{"create table", "CREATE TABLE x (a)", "create statements are not allowed"},
		{"pragma lead", "PRAGMA table_info(players)", "one SELECT or WITH statement"},
		{"explain lead", "EXPLAIN SELECT * FROM players", "one SELECT or WITH statement"},
		{"values lead", "VALUES (1)", "one SELECT or WITH statement"},
		{"denied table", "SELECT COUNT(*) FROM jobs", `metrics can't read "jobs"`},
		{"metric store direct", "SELECT value FROM metric_values", `metrics can't read "metric_values"`},
		{"sqlite master", "SELECT name FROM sqlite_master", `metrics can't read "sqlite_master"`},
		{"sqlite schema mixed case", "SELECT name FROM SQLite_Schema", `metrics can't read "sqlite_schema"`},
		{"unknown table", "SELECT * FROM nope", `metrics can't read "nope"`},
		{"pragma function", "SELECT * FROM pragma_table_info('players')", "pragma_table_info() can't be read"},
		{"other schema", "SELECT * FROM temp.players", "only the library's own tables"},
		{"metric() bad arg", "SELECT * FROM metric(kills)", "metric() takes one quoted metric name"},
		{"cte shadows table", "WITH players AS (SELECT 1) SELECT * FROM players", `the WITH name "players" is already a table name`},
		{"cte shadows denied table", `WITH "jobs" AS (SELECT 1 FROM players) SELECT * FROM jobs`, `the WITH name "jobs" is already a table name`},
		{"unbalanced", "SELECT (1 FROM players", "unbalanced parentheses"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, gerr := AnalyzeMetricSQL(c.q, nil)
			if gerr == nil {
				t.Fatalf("%q passed the gate, want refusal %q", c.q, c.want)
			}
			if !strings.Contains(gerr.Message, c.want) {
				t.Fatalf("%q refused with %q, want %q", c.q, gerr.Message, c.want)
			}
		})
	}
}

// TestMetricGateResolution pins table resolution across the shapes a naive
// scan would skip: comma joins, CTEs, subqueries (FROM, WHERE, select-list,
// JOIN), quoted names and `IN <table>`. A denied table in any of them
// refuses; the readable forms derive the full touched set.
func TestMetricGateResolution(t *testing.T) {
	refused := []struct{ name, q, table string }{
		{"comma join second", "SELECT * FROM players, jobs", "jobs"},
		{"comma join third", "SELECT * FROM players p, events e, metrics m WHERE p.match_id = e.match_id", "metrics"},
		{"comma after join", "SELECT * FROM players p JOIN events e ON p.match_id = e.match_id, jobs j", "jobs"},
		{"comma join generic", "SELECT * FROM rounds r, report_templates t", "report_templates"},
		{"cte body", "WITH x AS (SELECT * FROM jobs) SELECT * FROM x", "jobs"},
		{"second cte", "WITH a AS (SELECT 1 FROM players), b AS (SELECT * FROM saved_queries) SELECT * FROM a, b", "saved_queries"},
		{"recursive cte", "WITH RECURSIVE r(n) AS (SELECT 1 FROM plugins UNION ALL SELECT n+1 FROM r) SELECT * FROM r", "plugins"},
		{"subquery in from", "SELECT * FROM (SELECT * FROM jobs) s", "jobs"},
		{"subquery in where", "SELECT * FROM players WHERE EXISTS (SELECT 1 FROM metric_deps)", "metric_deps"},
		{"subquery in select list", "SELECT (SELECT COUNT(*) FROM query_history) FROM players", "query_history"},
		{"subquery join", "SELECT * FROM players p LEFT JOIN (SELECT * FROM report_templates) f ON 1", "report_templates"},
		{"double-quoted", `SELECT * FROM "jobs"`, "jobs"},
		{"double-quoted join", `SELECT * FROM players JOIN "Metric_Values" ON 1`, "metric_values"},
		{"in table", "SELECT * FROM players WHERE steam_id IN jobs", "jobs"},
		{"union arm", "SELECT steam_id FROM players UNION SELECT name FROM metrics", "metrics"},
		{"main-qualified", "SELECT * FROM main.jobs", "jobs"},
	}
	for _, c := range refused {
		t.Run("refused/"+c.name, func(t *testing.T) {
			_, gerr := AnalyzeMetricSQL(c.q, nil)
			if gerr == nil || !strings.Contains(gerr.Message, `"`+c.table+`"`) {
				t.Fatalf("%q: got %v, want a refusal naming %q", c.q, gerr, c.table)
			}
		})
	}
	unresolvable := []struct{ name, q string }{
		{"bracket-quoted", "SELECT * FROM [players]"},
		{"backtick-quoted", "SELECT * FROM `players`"},
		{"string-literal table", "SELECT * FROM 'players'"},
		{"parenthesized join list", "SELECT * FROM (players JOIN events ON 1)"},
		{"missing table", "SELECT * FROM"},
		{"comma then nothing", "SELECT * FROM players,"},
	}
	for _, c := range unresolvable {
		t.Run("unresolvable/"+c.name, func(t *testing.T) {
			if _, gerr := AnalyzeMetricSQL(c.q, nil); gerr == nil {
				t.Fatalf("%q passed the gate; an unresolvable read must refuse", c.q)
			}
		})
	}
	resolved := []struct {
		name, q string
		want    []string
	}{
		{"plain", "SELECT COUNT(*) FROM players;", []string{"players"}},
		{"no table", "SELECT 1", []string{}},
		{"comma join", "SELECT * FROM players p, events e, rounds", []string{"events", "players", "rounds"}},
		{"joins", "SELECT * FROM player_stats ps LEFT OUTER JOIN players AS p ON p.steam_id = ps.steam_id INNER JOIN rounds r USING (match_id)", []string{"player_stats", "players", "rounds"}},
		{"cte", "WITH k AS (SELECT steam_id FROM events), d AS (SELECT * FROM k) SELECT * FROM d JOIN players ON 1", []string{"events", "players"}},
		{"subqueries", "SELECT (SELECT COUNT(*) FROM rounds), x.a FROM (SELECT 1 AS a FROM chat) x WHERE EXISTS (SELECT 1 FROM death_positions) AND 1 IN (SELECT 1 FROM matches)", []string{"chat", "death_positions", "matches", "rounds"}},
		{"quoted", `SELECT * FROM "Players" "p" JOIN main."events" ON 1`, []string{"events", "players"}},
		{"in table", "SELECT * FROM players WHERE match_id IN matches", []string{"matches", "players"}},
		{"json_each", "SELECT j.value FROM rounds r, json_each('[1,2]') j", []string{"rounds"}},
		{"distinct from", "SELECT * FROM players WHERE name IS NOT DISTINCT FROM steam_id", []string{"players"}},
		{"string mentions", "SELECT 'FROM jobs' AS x FROM players -- FROM jobs", []string{"players"}},
		{"window", "SELECT ROW_NUMBER() OVER (PARTITION BY match_id ORDER BY kills) FROM player_stats", []string{"player_stats"}},
		{"kill_tags alias", "SELECT * FROM kill_tags e JOIN round_player_sides s ON 1", []string{"kill_tags", "round_player_sides"}},
	}
	for _, c := range resolved {
		t.Run("resolved/"+c.name, func(t *testing.T) {
			st, gerr := AnalyzeMetricSQL(c.q, nil)
			if gerr != nil {
				t.Fatalf("%q refused: %s", c.q, gerr.Message)
			}
			if !reflect.DeepEqual(st.Touched, c.want) {
				t.Fatalf("%q touched = %v, want %v", c.q, st.Touched, c.want)
			}
		})
	}
}

// TestMetricGateRefs pins the metric('…') construct's extraction (name,
// quoting, position) — resolution against the catalog is the metrics
// package's half of the gate — and that a ref adds no touched table.
func TestMetricGateRefs(t *testing.T) {
	q := "SELECT a.value / b.value FROM metric('match_kills') a JOIN metric('it''s') b ON 1"
	st, gerr := AnalyzeMetricSQL(q, nil)
	if gerr != nil {
		t.Fatal(gerr.Message)
	}
	kills, its := strings.Index(q, "metric('match_kills')"), strings.Index(q, "metric('it''s')")
	want := []MetricSQLRef{
		{Name: "match_kills", Pos: strings.Index(q, "'match_kills'"), Start: kills, End: kills + len("metric('match_kills')")},
		{Name: "it's", Pos: strings.Index(q, "'it''s'"), Start: its, End: its + len("metric('it''s')")},
	}
	if !reflect.DeepEqual(st.Refs, want) {
		t.Fatalf("refs = %+v, want %+v", st.Refs, want)
	}
	if len(st.Touched) != 0 {
		t.Fatalf("metric() refs add no touched table, got %v", st.Touched)
	}
}

// TestMetricGateCompilerRefAliases pins the one sanctioned stored-value
// read: the expression compiler's own join for a metric() it has already
// resolved, under the alias it names. Any other alias, and the same text
// without the alias set, refuses.
// DATA-BOUNDARY-EXCEPTION-2 — the save gate's expression compiler reads metric_values itself, under the alias it generated for an already-resolved metric('…') reference; any other alias (or no alias set) refuses like every denied table; declared in PRODUCT.md Constitution·Power surfaces.
func TestMetricGateCompilerRefAliases(t *testing.T) {
	q := "SELECT * FROM player_stats INNER JOIN metric_values md0 ON md0.metric_id = ?"
	st, gerr := AnalyzeMetricSQL(q, map[string]bool{"md0": true})
	if gerr != nil {
		t.Fatalf("compiler ref join refused: %s", gerr.Message)
	}
	if !reflect.DeepEqual(st.Touched, []string{"player_stats"}) {
		t.Fatalf("touched = %v", st.Touched)
	}
	if _, gerr := AnalyzeMetricSQL(q, nil); gerr == nil {
		t.Fatal("a stored-value read without the compiler's alias passed")
	}
	if _, gerr := AnalyzeMetricSQL(q, map[string]bool{"md1": true}); gerr == nil {
		t.Fatal("a stored-value read under another alias passed")
	}
}

// TestMetricGateBinds pins bind collection: every marker is reported as
// written, and a marker inside a string literal, a quoted identifier or a
// comment is text, not a bind.
func TestMetricGateBinds(t *testing.T) {
	st, gerr := AnalyzeMetricSQL("SELECT * FROM players WHERE steam_id = :steam_id AND match_id = :match_id AND 1 = :round OR x = ? OR y = @n OR z = $m", nil)
	if gerr != nil {
		t.Fatal(gerr.Message)
	}
	want := []string{":steam_id", ":match_id", ":round", "?", "@n", "$m"}
	if !reflect.DeepEqual(st.Binds, want) {
		t.Fatalf("binds = %v, want %v", st.Binds, want)
	}
	st, gerr = AnalyzeMetricSQL("SELECT '?:x' AS a, \"?\" FROM players -- :round", nil)
	if gerr != nil {
		t.Fatal(gerr.Message)
	}
	if len(st.Binds) != 0 {
		t.Fatalf("text marked as binds: %v", st.Binds)
	}
}
