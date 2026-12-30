package report

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// seededPrices is the price set the buy thresholds derive from in these
// tests: the m_nPrice values read from scripts/weapons.vdata_c on
// 2026-12-06 — the same numbers production derives the default thresholds
// from (T 11250/19500, CT 10500/18750 per team of five; the spawn pistol
// rides at its $200 list price — models.DefaultBuyLoadouts).
var seededPrices = map[string]int{
	"Glock-18":        200,
	"USP-S":           200,
	"Kevlar + Helmet": 1000,
	"Kevlar Vest":     650,
	"MAC-10":          1050,
	"MP9":             1250,
	"AK-47":           2700,
	"M4A1":            2900,
}

// defaultBuy is the report fixture's analysis buy rules: the four default
// loadouts valued at seededPrices (the production derivation), Ready
// because the prices are present.
func defaultBuy() models.BuyRules {
	buy := models.DeriveBuyThresholds(models.DefaultBuyLoadouts(), seededPrices)
	buy.FreePistolPrices = models.FreeSpawnPistolPrices(seededPrices)
	buy.GameSettings = storetest.CompetitiveGameSettings
	return buy
}
