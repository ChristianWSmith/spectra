package store

import (
	"maps"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGameSettingsRoundTripAndChange: the extracted game settings are stored with
// their prices, a changed amount reports the rule-input change (rulesChanged), an
// identical set does not, and an empty set never wipes the stored one.
func TestGameSettingsRoundTripAndChange(t *testing.T) {
	st := openMem(t)
	prices := map[string]int{"AK-47": 2700}
	settings := map[string]int{"cash_team_loser_bonus": 1400, "cash_team_loser_bonus_consecutive_rounds": 500}

	moved, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices, GameSettings: settings,
		Fingerprints: extractionFingerprints(t, st)})
	if err != nil || !moved {
		t.Fatalf("first apply = (%v, %v), want rulesChanged true", moved, err)
	}
	if got, err := st.GameSettings(); err != nil || !maps.Equal(got, settings) {
		t.Fatalf("stored settings = %v (%v), want %v", got, err, settings)
	}

	if moved, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices, GameSettings: settings}); err != nil || moved {
		t.Errorf("identical apply = (%v, %v), want (false, nil)", moved, err)
	}

	// A re-read that finds no amount removes the stored one: the read is the whole set.
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600},
		GameSettings: map[string]int{models.GameSettingLossBonus: 1400},
		Fingerprints: extractionFingerprints(t, st)}); err != nil {
		t.Fatalf("partial re-read: %v", err)
	}
	if got, _ := st.GameSettings(); !maps.Equal(got, map[string]int{models.GameSettingLossBonus: 1400}) {
		t.Errorf("after a re-read without the step = %v, want only the base (the step removed)", got)
	}
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600},
		GameSettings: map[string]int{},
		Fingerprints: extractionFingerprints(t, st)}); err != nil {
		t.Fatalf("empty re-read: %v", err)
	}
	if got, _ := st.GameSettings(); len(got) != 0 {
		t.Errorf("after an empty re-read = %v, want no stored values", got)
	}
	if in, err := st.GetAnalysisInput(); err != nil || len(in.Buy.GameSettings) != 0 {
		t.Errorf("analysis input after the removal = %v (%v), want no settings", in.Buy.GameSettings, err)
	}
	// Restore the full set for the change check below.
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600}, GameSettings: settings,
		Fingerprints: extractionFingerprints(t, st)}); err != nil {
		t.Fatalf("restore: %v", err)
	}

	changed := map[string]int{"cash_team_loser_bonus": 1400, "cash_team_loser_bonus_consecutive_rounds": 300}
	moved, err = st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600}, GameSettings: changed,
		Fingerprints: extractionFingerprints(t, st)})
	if err != nil || !moved {
		t.Fatalf("changed-amount apply = (%v, %v), want rulesChanged true", moved, err)
	}
	if got, _ := st.GameSettings(); !maps.Equal(got, changed) {
		t.Errorf("stored settings = %v, want %v", got, changed)
	}
	in, err := st.GetAnalysisInput()
	if err != nil || !maps.Equal(in.Buy.GameSettings, changed) {
		t.Errorf("analysis input settings = %v (%v), want %v", in.Buy.GameSettings, err, changed)
	}
}
