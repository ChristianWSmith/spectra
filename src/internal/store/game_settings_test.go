package store

import (
	"maps"
	"testing"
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

	// An empty set is never a wipe: the price change keeps the stored amounts.
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600},
		Fingerprints: extractionFingerprints(t, st)}); err != nil {
		t.Fatalf("price-only apply: %v", err)
	}
	if got, _ := st.GameSettings(); !maps.Equal(got, settings) {
		t.Errorf("settings after a price-only apply = %v, want the stored %v", got, settings)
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
