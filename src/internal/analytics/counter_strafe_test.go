package analytics

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestCounterStrafeThresholdsPerWeapon pins the threshold to the fraction of each
// weapon's own max run speed. A weapon missing from weapons.json gets no
// threshold rather than an estimate.
func TestCounterStrafeThresholdsPerWeapon(t *testing.T) {
	path := filepath.Join(t.TempDir(), data.WeaponDataFile)
	js := `{"weapon_ak47":{"max_run_speed":215,"move_inaccuracy":0.1},"weapon_awp":{"max_run_speed":200,"move_inaccuracy":0.2}}`
	if err := os.WriteFile(path, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := CounterStrafeThresholds(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float32{"AK-47": float32(0.34 * 215), "AWP": float32(0.34 * 200)}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if math.Abs(float64(got[k]-v)) > 1e-4 {
			t.Errorf("%s threshold = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["Glock-18"]; ok {
		t.Error("Glock-18 has no weapon_glock entry in the file; it must get no threshold")
	}
}

// TestCounterStrafeThresholdsMissingFile pins the unavailable case: a missing
// weapons.json returns the typed error that names the file.
func TestCounterStrafeThresholdsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), data.WeaponDataFile)
	_, err := CounterStrafeThresholds(path)
	var miss *data.MissingWeaponDataError
	if !errors.As(err, &miss) {
		t.Fatalf("err = %v, want *data.MissingWeaponDataError", err)
	}
	if miss.Path != path {
		t.Errorf("Path = %q, want %q", miss.Path, path)
	}
}

// TestCounterStrafeFractionMatchesStore pins the Go fraction to the SQL constant the
// counter-strafing metric substitutes, so the threshold has one value.
func TestCounterStrafeFractionMatchesStore(t *testing.T) {
	v, ok := store.MetricConstantValue("COUNTER_STRAFE_FRACTION")
	if !ok || v != CounterStrafeFraction {
		t.Fatalf("store COUNTER_STRAFE_FRACTION = %v (ok %v), analytics CounterStrafeFraction = %v", v, ok, CounterStrafeFraction)
	}
}
