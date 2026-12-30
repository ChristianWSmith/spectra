package integration_test

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// seededPrices is the price set the buy thresholds derive from in these
// tests: the m_nPrice values read from scripts/weapons.vdata_c on
// 2026-12-06 (the same numbers store's default loadouts value to
// $2250/$2100 force and $3900/$3750 full per player — the spawn pistol
// rides at its $200 list price, see models.DefaultBuyLoadouts). Tests pin
// behavior, not the extraction, so only the eight default-loadout items are
// listed; models.DeriveBuyThresholds answers "prices unavailable" the same
// way for a partial set missing a loadout item, which none of these are.
var seededPrices = map[string]int{
	"Glock-18":        200,
	"USP-S":           200,
	"Kevlar + Helmet": 1000,
	"Kevlar Vest":     650,
	"MAC-10":          1050,
	"MP9":             1250,
	"AK-47":           2700,
	"M4A1":            2900,
	// The utility grenades' list prices (the same m_nPrice reads): the death
	// utility valuation and the death-drop tiebreak read them as extracted.
	"HE Grenade":         300,
	"Flashbang":          200,
	"Smoke Grenade":      300,
	"Molotov":            400,
	"Incendiary Grenade": 500,
	"Decoy Grenade":      50,
}

// defaultBuy is the analysis pass's buy rules in these tests: the four
// DEFAULT loadouts valued at seededPrices — team thresholds T
// 11250/19500, CT 10500/18750 — the same derivation production runs
// (store.GetAnalysisInput), Ready because the prices are present.
func defaultBuy() models.BuyRules {
	buy := models.DeriveBuyThresholds(models.DefaultBuyLoadouts(), seededPrices)
	buy.FreePistolPrices = models.FreeSpawnPistolPrices(seededPrices)
	buy.GameSettings = storetest.CompetitiveGameSettings
	return buy
}
