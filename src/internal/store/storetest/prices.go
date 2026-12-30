package storetest

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// CompetitiveGameSettings are the competitive game settings the install's
// gamemode_competitive.cfg carries (the loss bonus base and step), the set the
// extraction delivers beside the prices. Tests that extract prices extract these too.
var CompetitiveGameSettings = map[string]int{
	models.GameSettingLossBonus:     1400,
	models.GameSettingLossBonusStep: 500,
	models.GameSettingHEBlastReach:  350,
}

// SetEquipmentPrices writes an extracted price set the way the
// weapon-data extraction does: through ApplyExtraction, the production
// price writer (the extraction carries the prices and their sides in
// one payload and publishes the prospective fingerprints beside them).
// store.SetEquipmentPrices had no production caller — the extraction
// writes the table inline — so tests reach the same path through here.
//
// The fingerprints are derived from the NEW prices before the write,
// exactly as the extraction computes them, because a price-changing
// write must publish them in the same transaction (ApplyExtraction
// refuses a price change that carries none): that publish is what moves
// the stored classifications behind for a re-read.
func SetEquipmentPrices(t testing.TB, st *store.Store, prices map[string]int) error {
	t.Helper()
	if len(prices) == 0 {
		return nil // the extraction's own rule: an empty set is never a wipe
	}
	in, err := st.GetAnalysisInput()
	if err != nil {
		return err
	}
	weapons, err := st.WeaponFacts()
	if err != nil {
		return err
	}
	buy := models.DeriveBuyThresholds(in.Loadouts, prices)
	buy.WeaponSpeeds = store.WeaponSpeedsOf(weapons)
	buy.FreePistolPrices = models.FreeSpawnPistolPrices(prices)
	buy.GameSettings = CompetitiveGameSettings
	fps, err := analytics.LiveFingerprintsByRate(st, store.AnalysisInput{
		Config:   in.Config,
		Loadouts: in.Loadouts,
		Buy:      buy,
	})
	if err != nil {
		return err
	}
	_, err = st.ApplyExtraction(store.ExtractionWrite{
		Prices:       prices,
		PricesSet:    true,
		GameSettings: CompetitiveGameSettings,
		Fingerprints: fps,
	})
	return err
}
