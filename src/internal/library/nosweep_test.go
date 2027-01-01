package library

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestNoSweepOnImport (LAZY-METRICS-PLAN.md phase 6): an import stores the
// match and marks it ready, and computes no metric value. A metric's
// metric_values rows stay absent after the import until a read asks for
// them; the first read then computes and stores them. Replaces the
// sweep-era AfterAnalyze contract (TestAfterAnalyzeErrorDoesNotFailJob).
func TestNoSweepOnImport(t *testing.T) {
	// File-backed: the read gate's compute runs on the read-only session.
	st, err := store.Open(filepath.Join(t.TempDir(), "nosweep.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedExtractedMap(t, st, testMap)
	im := New(Options{
		Store:             st,
		Parse:             fakeParse,
		ParserVersion:     "test",
		SidecarDir:        t.TempDir(),
		CopyDir:           t.TempDir(),
		Budget:            hermeticBudget(1),
		EncounterGeometry: noWallsGeometry,
		EncounterMapHash:  noWallsMapHash,
	})
	t.Cleanup(im.Shutdown)
	pointMatchesDirAt(t, im)
	m, err := createCountMetric(st)
	if err != nil {
		t.Fatalf("create metric: %v", err)
	}

	ids := im.Enqueue([]string{writeDemo(t, "no-sweep.dem", "1")})
	if len(ids) != 1 {
		t.Fatalf("Enqueue returned %d ids, want 1", len(ids))
	}
	job := waitStatus(t, st, ids[0], models.JobDone)
	if job.Error != "" {
		t.Fatalf("job error = %q, want none", job.Error)
	}
	match, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if match.Status != models.StatusReady {
		t.Fatalf("match status = %q, want %q", match.Status, models.StatusReady)
	}

	res, err := st.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{m.ID}, 1, 0)
	if err != nil {
		t.Fatalf("count metric_values: %v", err)
	}
	if n := res.Rows[0][0].(int64); n != 0 {
		t.Fatalf("stored metric_values after import = %d, want 0 (nothing computes on import)", n)
	}

	metrics.InstallReadGate(st)
	got, err := st.GetMetricValuesForMatch(job.MatchID, []int64{m.ID})
	if err != nil {
		t.Fatalf("read after import: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("the first read computed no rows for the imported match")
	}
}

// createCountMetric saves a match-grain count metric through the one save
// gate, the way a user metric is saved.
func createCountMetric(st *store.Store) (models.MetricRow, error) {
	expr := "SELECT steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE match_id = :match_id GROUP BY steam_id"
	g, perr, err := metrics.CheckRawSave(st, expr)
	if err != nil {
		return models.MetricRow{}, err
	}
	if perr != nil {
		return models.MetricRow{}, perr
	}
	return st.SaveMetricWithDeps(models.MetricRow{
		Name: "nosweep_players", Title: "nosweep_players", Expr: expr,
		Origin: "user", Touched: g.Touched, Format: "int", Scope: "match",
	}, nil, false)

}

// hermeticBudget is a budget whose free-memory gate is off, so a test's
// token waits never depend on the machine's real free memory.
func hermeticBudget(n int) *budget.Budget {
	b := budgettest.New(n)
	b.SetHeadroom(0)
	return b
}
