package analytics

import (
	"context"
	"testing"
)

// A supplied progress callback sees fractions in [0,1] that never decrease, and the
// completed pass ends at exactly 1.
func TestComputeContextProgressMonotoneAndEndsAtOne(t *testing.T) {
	st, id := seedStampedMatch(t)

	var fractions []float64
	err := ComputeContextProgress(context.Background(), st, id, stampCfg(7), func(f float64) {
		fractions = append(fractions, f)
	})
	if err != nil {
		t.Fatalf("ComputeContextProgress: %v", err)
	}
	if len(fractions) == 0 {
		t.Fatal("progress callback was never called")
	}
	prev := 0.0
	for i, f := range fractions {
		if f < 0 || f > 1 {
			t.Fatalf("fraction[%d] = %v, outside [0,1]", i, f)
		}
		if f < prev {
			t.Fatalf("fraction[%d] = %v decreased from %v (all: %v)", i, f, prev, fractions)
		}
		prev = f
	}
	if last := fractions[len(fractions)-1]; last != 1 {
		t.Fatalf("last fraction = %v, want 1 (all: %v)", last, fractions)
	}
	if v, err := st.GetMatchRuleVersion(id); err != nil || v != 7 {
		t.Fatalf("stamp = %d, %v; want 7", v, err)
	}
}

// A nil callback is safe: the pass completes and stamps exactly as ComputeContext does.
func TestComputeContextProgressNilCallbackIsSafe(t *testing.T) {
	st, id := seedStampedMatch(t)
	if err := ComputeContextProgress(context.Background(), st, id, stampCfg(7), nil); err != nil {
		t.Fatalf("ComputeContextProgress(nil): %v", err)
	}
	if v, err := st.GetMatchRuleVersion(id); err != nil || v != 7 {
		t.Fatalf("stamp = %d, %v; want 7", v, err)
	}
}
