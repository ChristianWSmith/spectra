package store

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// W2b — the metric_deps persistence surface (design §2): the atomic save
// (metric row + edges + dependent rewrites in ONE transaction) and both
// FK layers.

// mustSaveMetricDeps runs SaveMetricWithDeps, failing the test on error.
func mustSaveMetricDeps(t *testing.T, s *Store, m models.MetricRow, deps []string) models.MetricRow {
	t.Helper()
	saved, err := s.SaveMetricWithDeps(m, deps, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%q): %v", m.Name, err)
	}
	return saved
}

func TestSaveMetricWithDepsRollsBackAtomically(t *testing.T) {
	s, _ := openFileStore(t)
	t.Cleanup(func() { _ = s.CloseRO() })

	mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "atomic_up", Title: "up", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user",
	}, nil)
	dep := mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "atomic_dep", Title: "dep", Expr: "from events: metric('atomic_up')",
		Origin: "user",
	}, []string{"atomic_up"})
	other := mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "atomic_other", Title: "other", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user",
	}, nil)

	// (1) The dependent's rewrite targets a metric that does not exist:
	// the tx has already rewritten atomic_dep's row and edges by the time
	// it fails.
	_, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: dep.ID, Name: dep.Name, Title: "rewritten", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Origin: "user",
	}, nil, []DependentRewrite{
		{ID: other.ID, Expr: "SELECT '' AS subject_key, '' AS dim, SUM(dmg) AS value FROM events WHERE match_id = :match_id", Deps: nil},
		{ID: 999999, Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Deps: nil},
	}, false)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want store.ErrNotFound (the failing rewrite)", err)
	}
	still, err := s.GetMetric(dep.ID)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if still.Expr != "from events: metric('atomic_up')" || still.Title != "dep" {
		t.Errorf("after rollback dep = %+v, want the ORIGINAL row (no partial write)", still)
	}

	// (2) The metric's OWN write rolls back too: a create whose rewrite
	// fails leaves no row and no edges behind.
	_, err = s.SaveMetricWithDeps(models.MetricRow{
		Name: "atomic_new", Title: "new", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Origin: "user",
	}, []string{"atomic_up"}, []DependentRewrite{
		{ID: 999999, Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Deps: nil},
	}, false)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("create+bad rewrite err = %v, want store.ErrNotFound", err)
	}
	if _, err := s.GetMetricByName("atomic_new"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rolled-back create left a row: %v", err)
	}
	rows, err := s.ListMetricEdges()
	if err != nil {
		t.Fatalf("ListMetricEdges: %v", err)
	}
	if _, ok := rows["atomic_new"]; ok {
		t.Errorf("rolled-back create left edges: %v", rows["atomic_new"])
	}
	if !reflect.DeepEqual(rows["atomic_dep"], []string{"atomic_up"}) {
		t.Errorf("atomic_dep edges = %v, want the original [atomic_up]", rows["atomic_dep"])
	}
}
