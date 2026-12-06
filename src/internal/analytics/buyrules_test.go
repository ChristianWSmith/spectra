package analytics

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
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

// TestBuyClassIsSideSpecific is THE side-selection pin: a team's buy is
// judged against ITS OWN side's thresholds, the two sides' thresholds may
// differ, and each why-string cites only its own side's numbers. The same
// equip value therefore lands in different classes on T and on CT. The
// pistol short-circuit stays threshold-free.
func TestBuyClassIsSideSpecific(t *testing.T) {
	cfg := Config{Buy: models.BuyRules{
		Ready: true,
		Thresholds: models.BuyThresholds{
			ForceT: 10250, FullT: 18500, // T defaults: Kevlar+Helmet+MAC-10 / +AK-47 × 5
			ForceCT: 9500, FullCT: 17750, // CT defaults: Kevlar Vest+MP9 / +M4A1 × 5
			PlayerFullT: 3700, PlayerFullCT: 3550, // per-player full loadouts (team ÷ 5) — the Hero thresholds
		},
	}}
	cases := []struct {
		equip  int
		side   string
		label  string
		whyHas string
	}{
		{10000, "t", "eco", "< T force threshold 10250"},        // just under T force
		{10000, "ct", "force", "≥ CT force-buy threshold 9500"}, // same equip, CT's own (lower) pair
		{9400, "ct", "eco", "< CT force threshold 9500"},        // just under CT force…
		{9400, "t", "eco", "< T force threshold 10250"},         // …and under T's
		{9600, "ct", "force", "≥ CT force-buy threshold 9500"},  // just over CT force, still T eco
		{18500, "t", "full", "≥ T full-buy threshold 18500"},    // T full line
		{18499, "t", "force", "≥ T force-buy threshold 10250"},  // one below T full
		{17750, "ct", "full", "≥ CT full-buy threshold 17750"},  // CT full line
		{17749, "ct", "force", "≥ CT force-buy threshold 9500"}, // one below CT full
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
	if classes, sides := Classify(nil, rounds, nil, cfg); len(classes) != 0 || len(sides) != 0 {
		t.Errorf("Classify with unavailable prices = %d/%d rows, want none", len(classes), len(sides))
	}
	cfg.Buy.Ready = true
	if classes, sides := Classify(nil, rounds, nil, cfg); len(classes) != 2 || len(sides) != 4 {
		t.Errorf("Classify with prices = %d/%d rows, want 2/4", len(classes), len(sides))
	}
}
