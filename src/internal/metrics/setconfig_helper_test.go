package metrics

import (
	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// setConfigFP saves the rules with the live fingerprints they imply.
func setConfigFP(st *store.Store, c models.AnalysisConfig, l models.BuyLoadouts) (models.AnalysisConfig, models.BuyLoadouts, error) {
	fps, err := analytics.LiveFingerprints(store.AnalysisInput{Config: c, Loadouts: l, Buy: models.DeriveBuyThresholds(l, nil)})
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	return st.SetConfig(c, l, fps)
}
