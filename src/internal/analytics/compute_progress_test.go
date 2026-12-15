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
	err := ComputeContextProgress(context.Background(), st, id, stampCfg(), func(f float64) {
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
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after the pass, want current")
	}
}

// A nil callback is safe: the pass completes and stamps like any other pass.
func TestComputeContextProgressNilCallbackIsSafe(t *testing.T) {
	st, id := seedStampedMatch(t)
	if err := ComputeContextProgress(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextProgress(nil): %v", err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after the pass, want current")
	}
}

// The progress units are the registry's: one per stamped derivation ComputeContextProgress
// writes, then the career rebuild. A pass reports exactly that many stamps
// (plus the rebuild announcement and the final 1), so a derivation added to or
// dropped from the registry without its stamp moving here fails.
func TestComputeProgressUnitsMatchRegistry(t *testing.T) {
	st, id := seedStampedMatch(t)
	var fractions []float64
	if err := ComputeContextProgress(context.Background(), st, id, stampCfg(), func(f float64) {
		fractions = append(fractions, f)
	}); err != nil {
		t.Fatalf("ComputeContextProgress: %v", err)
	}
	n := len(computeStampedNames())
	total := float64(n + 1)
	if len(fractions) != n+2 {
		t.Fatalf("progress callbacks = %d, want %d (one per stamped derivation, the rebuild announcement, and 1)", len(fractions), n+2)
	}
	for i := range n {
		if want := float64(i+1) / total; fractions[i] != want {
			t.Fatalf("fraction[%d] = %v, want %v", i, fractions[i], want)
		}
	}
	if fractions[n] != float64(n)/total || fractions[n+1] != 1 {
		t.Fatalf("tail fractions = %v, %v; want %v then 1", fractions[n], fractions[n+1], float64(n)/total)
	}
}
