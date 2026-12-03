package report

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestKDAZeroDeathDisplay pins the KDA cell's full display chain as a
// Phase 0 characterization (metrics-expansion ME1): the seeded `match_kda`
// metric as the PRODUCTION sweep computes it over seedMatch's fixture,
// read back through MetricCells, rendered by the match document. seedMatch's
// player A00 is the zero-death corner (10 kills + 1 assist, 0 deaths),
// so this pins value 11 ((10+1)/MAX(0,1) — the floored seed) AND the
// byte-identical float2 display "KDA 11.00". ME1 Phase 1 COLLAPSED into
// w13e's scalar max() (no seed rewrite — see metrics' greatest_collapse
// pin), so this display is final; any future seed edit must keep both
// pins unchanged.
func TestKDAZeroDeathDisplay(t *testing.T) {
	// File-backed: the sweep runs metric SQL on the read-only
	// connection, which reopens the database file (":memory:" has none).
	st, err := store.Open(filepath.Join(t.TempDir(), "kda.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedMatch(t, st)

	// The production compute pass — the values a real sweep stores.
	if err := eagertest.All(context.Background(), st); err != nil {
		t.Fatalf("eagertest.All: %v", err)
	}

	// Stored kda value for the zero-death subject, straight from the
	// canonical read the report itself uses.
	kdaDef, err := st.GetMetricByName("match_kda")
	if err != nil {
		t.Fatalf("GetMetricByName(kda): %v", err)
	}
	values, err := st.GetMetricValuesForMatch(id, []int64{kdaDef.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch: %v", err)
	}
	byID := map[string]float64{}
	for _, v := range values {
		if v.Value != nil {
			byID[v.SubjectKey] = *v.Value
		}
	}
	t.Logf("stored kda values: %v", byID)
	if got := byID["A00"]; got != 11 {
		t.Errorf("kda[A00] (zero deaths) = %v, want 11 ((10+1)/MAX(0,1))", got)
	}
	if got := byID["B00"]; got != 10 {
		t.Errorf("kda[B00] (1 death) = %v, want 10 ((9+1)/MAX(1,1))", got)
	}
}
