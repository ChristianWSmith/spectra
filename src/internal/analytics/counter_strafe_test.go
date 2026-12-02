package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestCounterStrafeFractionMatchesStore pins the Go fraction to the SQL constant the
// counter-strafing metric substitutes, so the threshold has one value.
func TestCounterStrafeFractionMatchesStore(t *testing.T) {
	v, ok := store.MetricConstantValue("COUNTER_STRAFE_FRACTION")
	if !ok || v != CounterStrafeFraction {
		t.Fatalf("store COUNTER_STRAFE_FRACTION = %v (ok %v), analytics CounterStrafeFraction = %v", v, ok, CounterStrafeFraction)
	}
}
