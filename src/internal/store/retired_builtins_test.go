package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestRetiredBuiltinsPrunedAtOpen: a builtin row schema.sql no longer seeds is removed when the
// schema is applied again (every Open), with its values, runs, edges and edit override. A user
// metric that names it keeps its edge and its own row, and a seeded builtin is left alone.
func TestRetiredBuiltinsPrunedAtOpen(t *testing.T) {
	s, path := openFileStore(t)
	const retired = "career_clutch_avg_size"
	if seededMetricNames[retired] {
		t.Fatalf("%s is still seeded; pick another retired name", retired)
	}
	if _, err := s.db.Exec(`INSERT INTO metrics (name, title, expr, run_expr, origin) VALUES (?, 'old', 'SELECT 1', 'SELECT 1', 'builtin')`, retired); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM metrics WHERE name = ?`, retired).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO metric_values (metric_id, subject_key, dim, value) VALUES (?, 'a', '', 1)`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO builtin_overrides (id, source, shipped, created_at, updated_at) VALUES (?, 'SELECT 2', 'SELECT 1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, MetricOverridePrefix+retired); err != nil {
		t.Fatal(err)
	}
	mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "user_uses_retired", Title: "u", Expr: "from events: metric('" + retired + "')", Origin: "user",
	}, []string{retired})

	if err := s.applySchema(); err != nil {
		t.Fatalf("applySchema: %v", err)
	}

	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM metrics WHERE name = ?`, retired).Scan(&n); err != nil || n != 0 {
		t.Errorf("retired builtin rows = %d (err %v), want 0", n, err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, id).Scan(&n); err != nil || n != 0 {
		t.Errorf("retired builtin values = %d (err %v), want 0", n, err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM builtin_overrides WHERE id = ?`, MetricOverridePrefix+retired).Scan(&n); err != nil || n != 0 {
		t.Errorf("retired builtin override rows = %d (err %v), want 0", n, err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM metric_deps WHERE dep_name = ?`, retired).Scan(&n); err != nil || n != 1 {
		t.Errorf("edge to the retired name = %d (err %v), want 1 (fails visibly when it runs)", n, err)
	}
	if _, err := s.GetMetricByName("user_uses_retired"); err != nil {
		t.Errorf("user metric lost: %v", err)
	}
	if _, err := s.GetMetricByName("match_kpr"); err != nil {
		t.Errorf("seeded builtin lost: %v", err)
	}
	_ = path
}

// TestSeededMetricNamesMatchTheBuiltinRows: the names read from schema.sql are every builtin row a
// fresh store seeds, so the prune never removes a seeded metric.
func TestSeededMetricNamesMatchTheBuiltinRows(t *testing.T) {
	s := mustOpenMemory(t)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM metrics WHERE origin = 'builtin'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(seededMetricNames) {
		t.Errorf("builtin rows = %d, names read from schema.sql = %d", n, len(seededMetricNames))
	}
}

// TestRetiredBuiltinComponentsPrunedAtOpen: a builtin component row schema.sql no longer seeds is
// removed when the schema is applied again, with its edit override and its own references. A
// placement that names it is kept and reports MissingComponent (the dangling-reference contract);
// a user component mounting it keeps its reference row. User and plugin components and seeded
// builtins are left alone.
func TestRetiredBuiltinComponentsPrunedAtOpen(t *testing.T) {
	s, _ := openFileStore(t)
	const retired = "map-utility"
	if seededComponentNames[retired] {
		t.Fatalf("%s is still seeded; pick another retired name", retired)
	}
	stmts := []string{
		`INSERT INTO components (name, source, origin, created_at, updated_at) VALUES ('map-utility', '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO components (name, source, origin, created_at, updated_at) VALUES ('mine', '<p>m</p>', 'user', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO components (name, source, origin, plugin_id, created_at, updated_at) VALUES ('plug', '<p>p</p>', 'plugin', 'acme', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO builtin_overrides (id, source, shipped, created_at, updated_at) VALUES ('map-utility', '<p>x</p>', '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO component_refs (referrer, kind, target) VALUES ('map-utility', 'component', 'match-aim')`,
		`INSERT INTO component_refs (referrer, kind, target) VALUES ('mine', 'component', 'map-utility')`,
		`INSERT INTO layout_placements (surface, position, component, props, hidden) VALUES ('map', 0, 'map-utility', '{}', 0)`,
		`INSERT INTO layout_placements (surface, position, component, props, hidden) VALUES ('map', 1, 'mine', '{}', 0)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	if err := s.applySchema(); err != nil {
		t.Fatalf("applySchema: %v", err)
	}
	if err := s.applySchema(); err != nil {
		t.Fatalf("second applySchema: %v", err)
	}

	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	if n := count(`SELECT COUNT(*) FROM components WHERE name = ?`, retired); n != 0 {
		t.Errorf("retired builtin component rows = %d, want 0", n)
	}
	if n := count(`SELECT COUNT(*) FROM builtin_overrides WHERE id = ?`, retired); n != 0 {
		t.Errorf("retired builtin override rows = %d, want 0", n)
	}
	if n := count(`SELECT COUNT(*) FROM component_refs WHERE referrer = ?`, retired); n != 0 {
		t.Errorf("retired builtin's own reference rows = %d, want 0", n)
	}
	if n := count(`SELECT COUNT(*) FROM component_refs WHERE referrer = 'mine' AND target = ?`, retired); n != 1 {
		t.Errorf("user component's reference to the retired name = %d, want 1 (dangling, reported at run)", n)
	}
	if n := count(`SELECT COUNT(*) FROM layout_placements WHERE component = ?`, retired); n != 1 {
		t.Errorf("placement of the retired name = %d, want 1 (kept)", n)
	}
	placements, err := s.ListPlacements("map", nil)
	if err != nil {
		t.Fatalf("ListPlacements: %v", err)
	}
	if len(placements) != 2 {
		t.Fatalf("placements = %d, want 2", len(placements))
	}
	if !placements[0].MissingComponent {
		t.Errorf("placement of the retired builtin: MissingComponent = false, want true")
	}
	if placements[1].MissingComponent {
		t.Errorf("placement of the user component: MissingComponent = true, want false")
	}
	if n := count(`SELECT COUNT(*) FROM components WHERE name = 'mine' AND origin = 'user'`); n != 1 {
		t.Errorf("user component lost")
	}
	if n := count(`SELECT COUNT(*) FROM components WHERE name = 'plug' AND origin = 'plugin' AND plugin_id = 'acme'`); n != 1 {
		t.Errorf("plugin component lost")
	}
	if n := count(`SELECT COUNT(*) FROM components WHERE name = 'map-view' AND origin = 'builtin'`); n != 1 {
		t.Errorf("seeded builtin component lost")
	}
}

// TestSeededComponentNamesMatchTheBuiltinRows: the names read from schema.sql are every builtin
// component row a fresh store seeds, so the prune never removes a seeded component.
func TestSeededComponentNamesMatchTheBuiltinRows(t *testing.T) {
	s := mustOpenMemory(t)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM components WHERE origin = 'builtin'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(seededComponentNames) {
		t.Errorf("builtin component rows = %d, names read from schema.sql = %d", n, len(seededComponentNames))
	}
}

// TestRetiredMapTabPanelsPrunedAtOpen: a map tab panel the Overview tab absorbed (the Rounds
// tab, 2026-12-09) is no longer seeded, so an open database drops its stored row on the next
// open, like any retired builtin component. The Economy tab has its own seeded row — it is not
// retired, and this set must never name it.
func TestRetiredMapTabPanelsPrunedAtOpen(t *testing.T) {
	s, _ := openFileStore(t)
	retired := []string{"map-rounds"}
	for _, name := range retired {
		if seededComponentNames[name] {
			t.Fatalf("%s is still seeded; the Overview tab replaced it", name)
		}
		if _, err := s.db.Exec(`INSERT INTO components (name, source, origin, created_at, updated_at) VALUES (?, '', 'builtin', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, name); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	if err := s.applySchema(); err != nil {
		t.Fatalf("applySchema: %v", err)
	}
	for _, name := range retired {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM components WHERE name = ?`, name).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", name, err)
		}
		if n != 0 {
			t.Errorf("retired builtin component %s rows = %d, want 0", name, n)
		}
	}
}
