package metrics

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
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
	stampMatchAnalyzed(t, st, m1)
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "stamp_marked_mid_run", Title: "stamp_marked_mid_run", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_classifications WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"round_classifications"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	scope := store.RawScope{MatchID: m1}
	touched := []string{"round_classifications"}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v; want behind before the read", fresh, err)
	}

	inner := g.run
	runs := 0
	g.run = func(ctx context.Context, s *store.Store, id int64, v int, expr string, sc store.RawScope) error {
		runs++
		// A write to the match's analysis rows lands between the gate's
		// freshness check and the store: it marks this unit behind.
		if err := s.WriteDerivation(sc.MatchID, "Classify", "seed", []models.RoundClassification{
			{Round: 1, Label: "test", Confidence: 1},
		}, store.Stamped(store.ReplaceRoundClassificationsTx)); err != nil {
			return err
		}
		return inner(ctx, s, id, v, expr, sc)
	}

	rows, err := st.GetMetricValuesForMatch(m1, []int64{m.ID})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the read ran %d computes, want 1", runs)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v after a mark landed during its compute; want behind",
			fresh, err)
	}
	if len(rows) != 0 {
		t.Fatalf("the read served %d row(s) for a unit marked behind during its own compute, want 0", len(rows))
	}
}

// A first-ever compute has NO run record, so the write's mark has nothing to
// zero: the store must still skip when the write lands between the
// statement's read and the store, or the pre-write result is stamped fresh
// and serves until the next write or version bump.
func TestReadGateStoreSkipsAMarkOnAUnitWithNoRunRecord(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m1 := lazyMatch(t, st)
	stampMatchAnalyzed(t, st, m1)
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "stamp_marked_mid_first_run", Title: "stamp_marked_mid_first_run", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_classifications WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"round_classifications"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	scope := store.RawScope{MatchID: m1}
	touched := []string{"round_classifications"}
	// No run record at all: the unit has never been stored, so the mark
	// below updates nothing (this is the case the run-record guard cannot
	// see).
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v; want behind before the first read", fresh, err)
	}

	inner := g.run
	runs := 0
	g.run = func(ctx context.Context, s *store.Store, id int64, v int, expr string, sc store.RawScope) error {
		runs++
		// A write to the match's analysis rows lands between the gate's
		// stamp and the store: it marks this unit behind, but there is no
		// run record for it to zero.
		if err := s.WriteDerivation(sc.MatchID, "Classify", "seed", []models.RoundClassification{
			{Round: 1, Label: "test", Confidence: 1},
		}, store.Stamped(store.ReplaceRoundClassificationsTx)); err != nil {
			return err
		}
		return inner(ctx, s, id, v, expr, sc)
	}

	rows, err := st.GetMetricValuesForMatch(m1, []int64{m.ID})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the read ran %d computes, want 1", runs)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v after a mark landed on its first compute; want behind",
			fresh, err)
	}
	if len(rows) != 0 {
		t.Fatalf("the read served %d row(s) for a first compute marked behind mid-run, want 0", len(rows))
	}
}

// The same window against a unit whose run record is ALREADY zeroed: the
// second mark's UPDATE changes nothing the run record can show (0 to 0), so
// the store must skip on the mark axis alone.
func TestReadGateStoreSkipsASecondMarkOnAnAlreadyMarkedUnit(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m1 := lazyMatch(t, st)
	stampMatchAnalyzed(t, st, m1)
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "stamp_marked_twice_mid_run", Title: "stamp_marked_twice_mid_run", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM round_classifications WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"round_classifications"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	scope := store.RawScope{MatchID: m1}
	touched := []string{"round_classifications"}
	// Store the unit, then let a write mark it: the run record now exists
	// at metric_version 0 — the mark state a further mark cannot move.
	if err := st.ReplaceRawMetricValues(m.ID, m.Version, scope, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if err := st.WriteDerivation(m1, "Classify", currentStampHash(t, st, m1, "Classify"), []models.RoundClassification{
		{Round: 1, Label: "seed", Confidence: 1},
	}, store.Stamped(store.ReplaceRoundClassificationsTx)); err != nil {
		t.Fatalf("ReplaceRoundClassifications: %v", err)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v; want behind after the first mark", fresh, err)
	}

	inner := g.run
	runs := 0
	g.run = func(ctx context.Context, s *store.Store, id int64, v int, expr string, sc store.RawScope) error {
		runs++
		// A second write lands mid-compute: its mark sets the already
		// zeroed record to zero again — no run-record change to see.
		if err := s.WriteDerivation(sc.MatchID, "Classify", "seed", []models.RoundClassification{
			{Round: 2, Label: "test", Confidence: 1},
		}, store.Stamped(store.ReplaceRoundClassificationsTx)); err != nil {
			return err
		}
		return inner(ctx, s, id, v, expr, sc)
	}

	rows, err := st.GetMetricValuesForMatch(m1, []int64{m.ID})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the read ran %d computes, want 1", runs)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || fresh {
		t.Fatalf("unit fresh = %v, %v after a second mark landed mid-compute; want behind",
			fresh, err)
	}
	if len(rows) != 0 {
		t.Fatalf("the read served %d row(s) for a unit marked behind twice mid-compute, want 0", len(rows))
	}
}

// The over-abort guard: with no write in the window the store happens and the
// value is served fresh — a mechanism that skipped every store would pass the
// pins above and fail here.
func TestReadGateStoresAComputeWithNoWrite(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m1 := lazyMatch(t, st)
	stampMatchAnalyzed(t, st, m1)
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "stamp_stored_without_a_write", Title: "stamp_stored_without_a_write", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id",
		Format:  "int",
		Touched: []string{"rounds"},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	scope := store.RawScope{MatchID: m1}
	touched := []string{"rounds"}

	inner := g.run
	runs := 0
	g.run = func(ctx context.Context, s *store.Store, id int64, v int, expr string, sc store.RawScope) error {
		runs++
		return inner(ctx, s, id, v, expr, sc)
	}

	rows, err := st.GetMetricValuesForMatch(m1, []int64{m.ID})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the read ran %d computes, want 1", runs)
	}
	if len(rows) == 0 {
		t.Fatalf("the read served no row(s) for a fact-only compute with no write, want the stored value")
	}
	// The compute's store op may still be pending (Manual mode): drive
	// it before probing the PERSISTED freshness — UnitFresh deliberately
	// skips the metric's own pending op (fenceMetricRead's upstream-
	// closure exclusion), so the probe answers against the rows the
	// store leaves behind, which the fence below makes exist.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence the compute's store: %v", err)
	}
	if fresh, err := st.UnitFresh(m.ID, m.Version, touched, scope); err != nil || !fresh {
		t.Fatalf("unit fresh = %v, %v after an untouched compute; want fresh", fresh, err)
	}
}

// currentStampHash reads the input hash the match's derivation stamp
// currently carries. A fixture ROW write stamps with it rather than with the
// "seed" sentinel: the sentinel OVERWRITES the analyzed stamp, which leaves
// the match's analysis looking pending — and AnalysisPending then refuses the
// read the test exists to make happen. A production derivation write always
// carries the fingerprint it was computed under, so reading the real one keeps
// the fixture faithful; the metric mark the write makes is unaffected, which
// is the mark this test is actually about.
func currentStampHash(t *testing.T, st *store.Store, matchID int64, deriv string) string {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT input_hash FROM match_derivation_stamps WHERE match_id = ? AND derivation = ?`,
		[]any{matchID, deriv}, 1, 5000)
	if err != nil {
		t.Fatalf("read %s stamp: %v", deriv, err)
	}
	if len(res.Rows) == 0 {
		t.Fatalf("no %s stamp for match %d", deriv, matchID)
	}
	h, ok := res.Rows[0][0].(string)
	if !ok {
		t.Fatalf("%s stamp hash is %T, want string", deriv, res.Rows[0][0])
	}
	return h
}
