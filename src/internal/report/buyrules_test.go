package report

import "github.com/ChristianWSmith/spectra/internal/models"

// seededPrices is the price set the buy thresholds derive from in these
// tests: the m_nPrice values read from scripts/weapons.vdata_c on
// 2026-12-06 — the same numbers production derives the default thresholds
// from (T 10250/18500, CT 9500/17750 per team of five).
var seededPrices = map[string]int{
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
	return models.DeriveBuyThresholds(models.DefaultBuyLoadouts(), seededPrices)
}
