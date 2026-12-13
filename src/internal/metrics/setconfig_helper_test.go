package metrics

import (
	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// setConfigFP saves the rules with the live fingerprints they imply, one
// map per tick rate the library needs (the analytics service's
// SetAnalysisConfig does the same).
func setConfigFP(st *store.Store, c models.AnalysisConfig, l models.BuyLoadouts) (models.AnalysisConfig, models.BuyLoadouts, error) {
	fps, err := analytics.LiveFingerprintsByRate(st, store.AnalysisInput{Config: c, Loadouts: l, Buy: models.DeriveBuyThresholds(l, nil)})
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	return st.SetConfig(c, l, fps)
}
