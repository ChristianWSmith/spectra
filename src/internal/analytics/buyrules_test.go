package analytics

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
)

// testBuy is the shared threshold pair for tests that do not exercise the
// side split: BOTH sides get the same full/force thresholds, priced
// (Ready — the prices are available, so Classify stores rows). Tests that
// DO pin side-specific selection build models.BuyRules directly (below).
func testBuy(full, force int) models.BuyRules {
	return models.BuyRules{
		Ready: true,
		Thresholds: models.BuyThresholds{
			FullT: full, FullCT: full, ForceT: force, ForceCT: force,
			// The per-player full threshold (Hero) is the loadout's own
			// one-player value — here team full ÷ 5, the same source
			// DeriveBuyValues derives both from.
			PlayerFullT: full / 5, PlayerFullCT: full / 5,
		},
	}
}

// defaultSeededPrices is the price set the default loadouts value to in
// these tests (the m_nPrice values read from scripts/weapons.vdata_c on
// 2026-12-06): the spawn pistol rides at its $200 list price, see
// models.DefaultBuyLoadouts.
var defaultSeededPrices = map[string]int{
	"Glock-18":        200,
	"USP-S":           200,
	"Kevlar + Helmet": 1000,
	"Kevlar Vest":     650,
	"MAC-10":          1050,
	"MP9":             1250,
	"AK-47":           2700,
	"M4A1":            2900,
}

// defaultBuyRules derives the four DEFAULT loadouts' thresholds from
// models.DefaultBuyLoadouts at those prices — the production derivation —
// so these pins can never drift from the shipped defaults.
func defaultBuyRules() models.BuyRules {
	return models.DeriveBuyThresholds(models.DefaultBuyLoadouts(), defaultSeededPrices)
}

// TestBuyClassIsSideSpecific is THE side-selection pin: a team's buy is
// judged against ITS OWN side's thresholds, the two sides' thresholds may
// differ, and each why-string cites only its own side's numbers. The same
// equip value therefore lands in different classes on T and on CT. The
// pistol short-circuit stays threshold-free.
func TestBuyClassIsSideSpecific(t *testing.T) {
	cfg := Config{Buy: defaultBuyRules()} // T force 11250 / full 19500, CT force 10500 / full 18750
	cases := []struct {
		equip  int
		side   string
		label  string
		whyHas string
	}{
		{10600, "t", "eco", "< T force threshold 11250"},         // just under T force
		{10600, "ct", "force", "≥ CT force-buy threshold 10500"}, // same equip, CT's own (lower) pair
		{10499, "ct", "eco", "< CT force threshold 10500"},       // just under CT force…
		{10499, "t", "eco", "< T force threshold 11250"},         // …and under T's
		{10500, "ct", "force", "≥ CT force-buy threshold 10500"}, // just over CT force, still T eco
		{19500, "t", "full", "≥ T full-buy threshold 19500"},     // T full line
		{19499, "t", "force", "≥ T force-buy threshold 11250"},   // one below T full
		{18750, "ct", "full", "≥ CT full-buy threshold 18750"},   // CT full line
		{18749, "ct", "force", "≥ CT force-buy threshold 10500"}, // one below CT full
	}
	for _, tc := range cases {
		label, why := buyClass(tc.equip, nil, cfg, tc.side, false)
		if label != tc.label {
			t.Errorf("buyClass(%d, %s) = %q, want %q (why: %s)", tc.equip, tc.side, label, tc.label, why)
		}
		if !strings.Contains(why, tc.whyHas) {
			t.Errorf("buyClass(%d, %s) why %q does not cite %q", tc.equip, tc.side, why, tc.whyHas)
		}
	}
	// Pistol takes precedence over every threshold, on both sides.
	if label, why := buyClass(0, nil, cfg, "t", true); label != "pistol" || !strings.Contains(why, "pistol") {
		t.Errorf("pistol buyClass(t) = (%q, %q), want (\"pistol\", pistol why)", label, why)
	}
	if label, _ := buyClass(30000, nil, cfg, "ct", true); label != "pistol" {
		t.Errorf("pistol buyClass(ct) = %q, want pistol", label)
	}
	// Unpriced rules (Buy.Ready = false): Classify stores NOTHING rather
	// than a guessed threshold — no classes, no side classes — while the
	// same rounds DO classify once the prices are available.
	rounds := []RoundInfo{
		{Number: 1, EquipCT: 30000, EquipT: 30000}, // pistol by position
		{Number: 2, EquipCT: 30000, EquipT: 30000},
	}
	cfg.Buy.Ready = false
	if classes, sides := Classify(nil, rounds, nil, cfg, rules.FlipIndexes(len(rounds), 1, 24), 24); len(classes) != 0 || len(sides) != 0 {
		t.Errorf("Classify with unavailable prices = %d/%d rows, want none", len(classes), len(sides))
	}
	cfg.Buy.Ready = true
	if classes, sides := Classify(nil, rounds, nil, cfg, rules.FlipIndexes(len(rounds), 1, 24), 24); len(classes) != 2 || len(sides) != 4 {
		t.Errorf("Classify with prices = %d/%d rows, want 2/4", len(classes), len(sides))
	}
}
