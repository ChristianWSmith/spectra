package analytics

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// heroCfg is the shared rule set of the Hero pins: the real default-derived
// team thresholds (T force 10250 / full 18500, CT force 9500 / full 17750)
// with their per-player full loadout values (T 3700, CT 3550) — the Hero
// thresholds, never ×5, never scaled by connected players.
func heroCfg() Config {
	return Config{Buy: models.BuyRules{
		Ready: true,
		Thresholds: models.BuyThresholds{
			ForceT: 10250, FullT: 18500,
			ForceCT: 9500, FullCT: 17750,
			PlayerFullT: 3700, PlayerFullCT: 3550,
		},
	}}
}

// TestBuyClassHero is THE Hero detection pin (owner brief 2026-12-06):
// a Hero buy needs BOTH the per-player condition (exactly one player at or
// above the side's per-player full threshold) and the team condition (the
// side's team total under the force threshold), inside the chain
// pistol → full → force → hero → eco. Every branch boundary is pinned.
func TestBuyClassHero(t *testing.T) {
	cfg := heroCfg()
	cases := []struct {
		name    string
		equip   int
		players []int
		side    string
		pistol  bool
		want    string
		whyHas  string
	}{
		// The four qualifying-count outcomes, all below force.
		{"zero qualifying stays eco", 6000,
			[]int{3699, 600, 600, 600, 600}, "t", false, "eco", "< T force threshold 10250"},
		{"exactly one qualifying is hero", 6000,
			[]int{3700, 600, 600, 600, 600}, "t", false, "hero", "exactly 1 of 5 players ≥ T per-player full-buy threshold 3700"},
		{"two qualifying stay eco", 9000,
			[]int{3700, 3700, 400, 400, 800}, "t", false, "eco", "< T force threshold 10250"},
		{"four qualifying under force stay eco", 9000,
			[]int{2200, 2200, 2200, 2200, 200}, "t", false, "eco", "< T force threshold 10250"},

		// Boundary: the qualifying comparison is ≥, exactly at the
		// per-player full threshold counts.
		{"player exactly at the per-player threshold qualifies", 4700,
			[]int{3700, 500, 500, 0, 0}, "t", false, "hero", "≥ T per-player full-buy threshold 3700"},
		{"one below the threshold does not", 4699,
			[]int{3699, 500, 500, 0, 0}, "t", false, "eco", "< T force threshold 10250"},

		// Force detection takes precedence over Hero (owner's ruling): at
		// or above the team force threshold it is a force buy even with
		// exactly one rich player.
		{"team exactly at the force threshold is force, not hero", 10250,
			[]int{8000, 562, 562, 562, 562}, "t", false, "force", "≥ T force-buy threshold 10250"},
		{"team above force with one qualifying is force", 12000,
			[]int{9000, 750, 750, 750, 750}, "t", false, "force", "≥ T force-buy threshold 10250"},

		// Full precedes force, and force precedes hero — one below force
		// + one qualifying is still Hero (the team condition holds).
		{"one below force with one qualifying is hero", 10249,
			[]int{3700, 2000, 2000, 1500, 1049}, "t", false, "hero", "exactly 1 of 5 players"},
		{"team at the full threshold is full", 18500,
			[]int{14000, 1125, 1125, 1125, 1125}, "t", false, "full", "≥ T full-buy threshold 18500"},

		// Pistol short-circuits first: Hero can never override it.
		{"pistol beats hero", 6000,
			[]int{9000, 0, 0, 0, 0}, "t", true, "pistol", "pistol"},
		{"pistol beats hero on ct", 6000,
			[]int{9000, 0, 0, 0, 0}, "ct", true, "pistol", "pistol"},

		// Side-specific thresholds: 3600 reaches the CT per-player full
		// loadout (3550) but not the T one (3700) — same value, different
		// sides, different verdicts; the team totals sit under each side's
		// force threshold.
		{"ct threshold qualifies where t does not", 6000,
			[]int{3600, 600, 600, 600, 600}, "ct", false, "hero", "≥ CT per-player full-buy threshold 3550"},
		{"t threshold does not qualify where ct does", 6000,
			[]int{3600, 600, 600, 600, 600}, "t", false, "eco", "< T force threshold 10250"},

		// No stored per-player samples → no Hero claim (evidence-first).
		{"no per-player samples counts zero", 6000,
			nil, "t", false, "eco", "< T force threshold 10250"},

		// The threshold is the ONE-player loadout value, never scaled by
		// how many players are connected: a short-handed side compares
		// against the same 3700 (not 3700×n, not 3700÷n).
		{"threshold is unscaled for a short-handed side", 5000,
			[]int{3700, 500}, "t", false, "hero", "≥ T per-player full-buy threshold 3700"},
		{"threshold is unscaled for a lone sample", 4000,
			[]int{3700}, "t", false, "hero", "exactly 1 of 1 players"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			label, why := buyClass(tc.equip, tc.players, cfg, tc.side, tc.pistol)
			if label != tc.want {
				t.Errorf("buyClass(%d, players=%v, %s, pistol=%v) = %q, want %q (why: %s)",
					tc.equip, tc.players, tc.side, tc.pistol, label, tc.want, why)
			}
			if !strings.Contains(why, tc.whyHas) {
				t.Errorf("why %q does not cite %q", why, tc.whyHas)
			}
			if why == "" {
				t.Error("explanation string is REQUIRED (transparent rules)")
			}
		})
	}
}

// TestClassifyHeroSides pins the pass-level wiring: the per-player
// freeze-end values reach each side's classification (the Hero input),
// the round label keeps its lower-equip rule, and the hero why string
// lands in the side rows.
func TestClassifyHeroSides(t *testing.T) {
	cfg := heroCfg()
	rounds := []RoundInfo{
		// Round 1 is pistol by position (idx 0) — a qualifying player
		// cannot make it hero.
		{Number: 1, Winner: "ct", EquipCT: 9000, EquipT: 9000},
		// Round 2: CT exactly one player ≥ 3550 (hero), T none (eco);
		// the teams tie at 8000, so the round label is CT's (ties → CT).
		{Number: 2, Winner: "ct", EquipCT: 8000, EquipT: 8000},
		// Round 3: both sides below force with two qualifying each → eco.
		{Number: 3, Winner: "t", EquipCT: 8000, EquipT: 8000},
	}
	freeze := map[int]map[string][]int{
		1: {"ct": {8000, 200, 200, 400, 400}, "t": {8000, 200, 200, 400, 400}},
		2: {"ct": {3600, 1100, 1100, 1100, 1100}, "t": {3000, 1250, 1250, 1250, 1250}},
		3: {"ct": {3600, 3600, 200, 200, 400}, "t": {3700, 3700, 150, 150, 300}},
	}
	classes, sides := Classify(nil, rounds, freeze, cfg)
	if len(classes) != 3 || len(sides) != 6 {
		t.Fatalf("rows = %d classes / %d side classes, want 3/6", len(classes), len(sides))
	}
	byKey := map[string]RoundSideClass{}
	for _, s := range sides {
		byKey[fmt.Sprintf("%d:%s", s.Round, s.Side)] = s
	}
	want := []struct {
		round  int
		side   string
		class  string
		whyHas string
	}{
		{1, "ct", "pistol", "pistol"},
		{1, "t", "pistol", "pistol"},
		{2, "ct", "hero", "≥ CT per-player full-buy threshold 3550"},
		{2, "t", "eco", "< T force threshold 10250"},
		{3, "ct", "eco", "< CT force threshold 9500"},
		{3, "t", "eco", "< T force threshold 10250"},
	}
	for _, w := range want {
		got, ok := byKey[fmt.Sprintf("%d:%s", w.round, w.side)]
		if !ok {
			t.Fatalf("missing side row for round %d side %s", w.round, w.side)
		}
		if got.Class != w.class {
			t.Errorf("round %d %s class = %q, want %q (why: %s)", w.round, w.side, got.Class, w.class, got.Why)
		}
		if !strings.Contains(got.Why, w.whyHas) {
			t.Errorf("round %d %s why %q does not cite %q", w.round, w.side, got.Why, w.whyHas)
		}
	}
	// The round label keeps the lower-equip rule (ties → CT): round 2
	// takes CT's hero.
	if classes[1].Label != "hero" {
		t.Errorf("round 2 label = %q, want hero (the CT side's class)", classes[1].Label)
	}
	if classes[0].Label != "pistol" {
		t.Errorf("round 1 label = %q, want pistol", classes[0].Label)
	}
	// A match with NO stored per-player samples classifies exactly as
	// before Hero existed: zero qualifying players everywhere, no hero.
	_, noFreeze := Classify(nil, rounds, nil, cfg)
	for _, s := range noFreeze {
		if s.Class == "hero" {
			t.Errorf("no freeze-equip rows but round %d side %s classifies hero", s.Round, s.Side)
		}
	}
}
