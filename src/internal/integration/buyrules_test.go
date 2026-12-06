package integration_test

import "github.com/ChristianWSmith/spectra/internal/models"

// seededPrices is the price set the buy thresholds derive from in these
// tests: the m_nPrice values read from scripts/weapons.vdata_c on
// 2026-12-06 (the same numbers store's default loadouts value to
// $2050/$1900 force and $3700/$3550 full per player). Tests pin
// behavior, not the extraction, so only the six default-loadout items are
// listed; models.DeriveBuyThresholds answers "prices unavailable" the same
// way for a partial set missing a loadout item, which none of these are.
var seededPrices = map[string]int{
	"Kevlar + Helmet": 1000,
	"Kevlar Vest":     650,
	"MAC-10":          1050,
	"MP9":             1250,
	"AK-47":           2700,
	"M4A1":            2900,
}

// defaultBuy is the analysis pass's buy rules in these tests: the four
// DEFAULT loadouts valued at seededPrices — team thresholds T
// 10250/18500, CT 9500/17750 — the same derivation production runs
// (store.GetAnalysisInput), Ready because the prices are present.
func defaultBuy() models.BuyRules {
	return models.DeriveBuyThresholds(models.DefaultBuyLoadouts(), seededPrices)
}
