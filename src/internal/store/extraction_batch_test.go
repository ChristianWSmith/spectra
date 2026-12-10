package store

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestApplyExtractionBumpsRuleOnDiffOnly: a changed weapon-stat set bumps rule_version once (the
// counter-strafe metrics read the weapons table); an identical set does not; a changed price set
// and a changed weapon set in one apply bump exactly once.
func TestApplyExtractionBumpsRuleOnDiffOnly(t *testing.T) {
	st := openMem(t)
	rule := func() int {
		c, err := st.GetConfig()
		if err != nil {
			t.Fatal(err)
		}
		return c.RuleVersion
	}
	base := rule()
	ak := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}}

	if err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak}); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if got := rule(); got != base+1 {
		t.Fatalf("rule_version after the first weapon set = %d, want %d", got, base+1)
	}
	if err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak}); err != nil {
		t.Fatalf("identical apply: %v", err)
	}
	if got := rule(); got != base+1 {
		t.Errorf("identical weapon set bumped rule_version to %d, want no bump", got)
	}
	changed := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 220, MoveInaccuracy: 0.175}}
	prices := map[string]int{"AK-47": 2700}
	if err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: changed, PricesSet: true, Prices: prices}); err != nil {
		t.Fatalf("changed apply: %v", err)
	}
	if got := rule(); got != base+2 {
		t.Errorf("rule_version after a changed weapon set and a new price set = %d, want exactly one more bump (%d)", got, base+2)
	}
	if p, err := st.EquipmentPrices(); err != nil || p["AK-47"] != 2700 {
		t.Errorf("prices after apply = %v (%v), want AK-47 2700", p, err)
	}
}

// TestCounterStrafeMetricTouchesWeapons: the counter-strafing metrics read the weapons table, so
// a weapon-stat bump reaches them (the bump is only as good as the touched set it pushes behind).
func TestCounterStrafeMetricTouchesWeapons(t *testing.T) {
	st := openMem(t)
	var touched string
	if err := st.db.QueryRow(`SELECT touched FROM metrics WHERE name = 'career_counter_strafe_rate'`).Scan(&touched); err != nil {
		t.Fatalf("read touched: %v", err)
	}
	if !strings.Contains(touched, "weapons") {
		t.Errorf("career_counter_strafe_rate touched = %q, want the weapons table listed", touched)
	}
}

// TestApplyExtractionIsOneTransaction: a failing pack write rolls back the whole payload: no
// weapon rows, no price rows, no rule bump, and the pending record survives until a later apply.
func TestApplyExtractionIsOneTransaction(t *testing.T) {
	st := openMem(t)
	base, _ := st.GetConfig()
	if err := st.MarkExtractionPending("apply failed earlier"); err != nil {
		t.Fatal(err)
	}
	bad := ExtractionWrite{
		Packs:      []MapPackWrite{{Pack: models.MapPack{Map: "not_an_official_map"}}},
		WeaponsSet: true,
		Weapons:    []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}},
		PricesSet:  true,
		Prices:     map[string]int{"AK-47": 2700},
	}
	if err := st.ApplyExtraction(bad); err == nil {
		t.Fatal("apply with an invalid pack succeeded, want an error")
	}
	if facts, _ := st.WeaponFacts(); len(facts) != 0 {
		t.Errorf("weapon rows after a failed apply = %+v, want none", facts)
	}
	if p, _ := st.EquipmentPrices(); len(p) != 0 {
		t.Errorf("price rows after a failed apply = %v, want none", p)
	}
	if c, _ := st.GetConfig(); c.RuleVersion != base.RuleVersion {
		t.Errorf("rule_version after a failed apply = %d, want %d", c.RuleVersion, base.RuleVersion)
	}
	if _, pending, _ := st.ExtractionPending(); !pending {
		t.Error("pending record cleared by a failed apply, want it kept")
	}
	if err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}}}); err != nil {
		t.Fatalf("good apply: %v", err)
	}
	if _, pending, _ := st.ExtractionPending(); pending {
		t.Error("pending record kept after a complete apply, want it cleared")
	}
}
