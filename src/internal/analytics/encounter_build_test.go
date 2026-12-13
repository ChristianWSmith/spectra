package analytics

import (
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The EncounterBuild fingerprint moves with the build's version and its one
// registry tunable (SMOKE_RADIUS), and with nothing else: no tick rate, no
// rule input. Every rate's published map therefore carries the same value.
func TestEncounterBuildFingerprintFollowsItsInputs(t *testing.T) {
	base, err := EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil || base == "" {
		t.Fatalf("EncounterBuildFingerprint = %q, %v", base, err)
	}

	saved := Derivations
	t.Cleanup(func() { Derivations = saved })
	Derivations = slices.Clone(saved)
	for i := range Derivations {
		if Derivations[i].Name == store.EncounterBuildDerivation {
			Derivations[i].Version++
		}
	}
	bumped, err := EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil || bumped == base {
		t.Errorf("EncounterBuild fingerprint after a Version bump = %q (%v), want a change from %q", bumped, err, base)
	}
	Derivations = saved

	savedThr := thresholds.All
	t.Cleanup(func() { thresholds.All = savedThr })
	thresholds.All = slices.Clone(savedThr)
	for i := range thresholds.All {
		if thresholds.All[i].Name == "SMOKE_RADIUS" {
			thresholds.All[i].Value++
		}
	}
	moved, err := EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil || moved == base {
		t.Errorf("EncounterBuild fingerprint after a SMOKE_RADIUS change = %q (%v), want a change from %q", moved, err, base)
	}
	thresholds.All = savedThr

	// Rate-independent: the same value under the default and a non-default rate.
	in := models.AnalysisConfig{VisGridN: 2, VisRequired: 1, VisMinTicks: 2, VisGapTicks: 4}
	atDefault, err := Fingerprints(ConfigFrom(in, models.BuyRules{}, 0), "")
	if err != nil {
		t.Fatalf("Fingerprints(default): %v", err)
	}
	at128, err := Fingerprints(ConfigFrom(in, models.BuyRules{}, 128), "")
	if err != nil {
		t.Fatalf("Fingerprints(128): %v", err)
	}
	if atDefault[store.EncounterBuildDerivation] != base || at128[store.EncounterBuildDerivation] != base {
		t.Errorf("EncounterBuild per rate = %q / %q, want %q under every rate",
			atDefault[store.EncounterBuildDerivation], at128[store.EncounterBuildDerivation], base)
	}
}
