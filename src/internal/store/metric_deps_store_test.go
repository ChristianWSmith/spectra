package store

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// W2b — the metric_deps persistence surface (design §2): the atomic save
// (metric row + edges in ONE transaction) and both FK layers.

// mustSaveMetricDeps runs SaveMetricWithDeps, failing the test on error.
func mustSaveMetricDeps(t *testing.T, s *Store, m models.MetricRow, deps []string) models.MetricRow {
	t.Helper()
	saved, err := s.SaveMetricWithDeps(m, deps, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%q): %v", m.Name, err)
	}
	return saved
}

func TestSaveMetricWithDepsRollsBackAtomically(t *testing.T) {
	s, _ := openFileStore(t)

	mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "atomic_up", Title: "up", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user",
	}, nil)
	dep := mustSaveMetricDeps(t, s, models.MetricRow{
		Name: "atomic_dep", Title: "dep", Expr: "from events: metric('atomic_up')",
		Origin: "user",
	}, []string{"atomic_up"})

	// A create under a taken name fails in the insert, before any edge is
	// written: the existing row and its edges stay as they were, and the
	// refused create leaves no row and no edges behind.
	_, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "atomic_dep", Title: "rewritten", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Origin: "user",
	}, []string{"atomic_up"}, false)
	if err == nil {
		t.Fatal("create under a taken name: err = nil, want error")
	}
	still, err := s.GetMetric(dep.ID)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if still.Expr != "from events: metric('atomic_up')" || still.Title != "dep" {
		t.Errorf("after rollback dep = %+v, want the ORIGINAL row (no partial write)", still)
	}
	rows, err := s.ListMetricEdges()
	if err != nil {
		t.Fatalf("ListMetricEdges: %v", err)
	}
	if !reflect.DeepEqual(rows["atomic_dep"], []string{"atomic_up"}) {
		t.Errorf("atomic_dep edges = %v, want the original [atomic_up]", rows["atomic_dep"])
	}
}
