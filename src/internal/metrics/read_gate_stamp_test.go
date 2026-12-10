package metrics

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// A metric statement runs on the read-only connection, so a write commits
// freely between the gate's freshness check and the store at the end of the
// run. Storing over that write's mark would leave a value that reads fresh
// while missing it: the gate stamps the unit just before the run, RunRaw
// re-reads the stamp right before it stores, and a moved stamp skips the
// store — the unit reads behind after the gate returns and its next read
// recomputes it against the write.
func TestReadGateStoreSkipsAMarkThatLandedDuringTheCompute(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m1 := lazyMatch(t, st)
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "stamp_marked_mid_run", Title: "stamp_marked_mid_run", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_classifications WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"round_classifications"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	scope := store.RawScope{MatchID: m1}
	touched := []string{"round_classifications"}
	// The unit is behind on the analysis rule axis: its run record carries
	// the previous rule version while staying at a non-zero metric_version,
	// so a mark on that record is a visible change (a mark on a unit with no
	// run record updates nothing).
	if err := st.ReplaceRawMetricValues(m.ID, m.Version, live-1, scope, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, live, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v; want behind before the read", fresh, err)
	}

	inner := g.run
	runs := 0
	g.run = func(ctx context.Context, s *store.Store, id int64, v, r int, expr string, sc store.RawScope) error {
		runs++
		// A write to the match's analysis rows lands between the gate's
		// freshness check and the store: it marks this unit behind.
		if err := s.ReplaceRoundClassifications(sc.MatchID, []models.RoundClassification{
			{Round: 1, Label: "test", Confidence: 1, RuleVersion: r},
		}); err != nil {
			return err
		}
		return inner(ctx, s, id, v, r, expr, sc)
	}

	rows, err := st.GetMetricValuesForMatch(m1, []int64{m.ID})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the read ran %d computes, want 1", runs)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, live, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v after a mark landed during its compute; want behind",
			fresh, err)
	}
	if len(rows) != 0 {
		t.Fatalf("the read served %d row(s) for a unit marked behind during its own compute, want 0", len(rows))
	}
}
