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
