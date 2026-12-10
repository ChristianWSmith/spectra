package mappack

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestEquipmentPricesRealInstall runs the REAL extraction path
// (ExtractWeaponData decodes equipment prices from the install's
// scripts/weapons.vdata_c and returns them in its WeaponData) and checks the loadout-facing price set:
// every item the default loadouts are built from must carry its game price
// (m_nPrice), so the derived thresholds can exist at all. Skipped without a
// CS2 install.
func TestEquipmentPricesRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	res, err := ExtractWeaponData(cs2)
	if err != nil {
		t.Fatalf("extract weapon data: %v", err)
	}
	prices := res.Prices
	// The default loadouts' items (models.DefaultBuyLoadouts) plus the
	// armor/kit and a couple of grenades: names are canonical (the
	// icon-manifest keys), values the game's own list prices.
	want := map[string]int{
		"Kevlar + Helmet":    1000, // item_assaultsuit
		"Kevlar Vest":        650,  // item_kevlar
		"Defuse Kit":         400,  // item_defuser
		"MAC-10":             1050,
		"MP9":                1250,
		"AK-47":              2700,
		"M4A1":               2900, // weapon_m4a1_silencer
		"HE Grenade":         300,
		"Flashbang":          200,
		"Smoke Grenade":      300,
		"Molotov":            400,
		"Incendiary Grenade": 500,
		"Decoy Grenade":      50,
	}
	for name, w := range want {
		got, ok := prices[name]
		if !ok {
			t.Errorf("%s: no extracted price", name)
			continue
		}
		if got != w {
			t.Errorf("%s price = %d, want %d", name, got, w)
		}
	}
	// The grenade prices are the SAME game numbers models.utilityPrices
	// carries (the one canonical buy-price table for the death-drop
	// tiebreak): a fork here would let the two disagree.
	for _, name := range []string{"HE Grenade", "Flashbang", "Smoke Grenade", "Molotov", "Incendiary Grenade", "Decoy Grenade"} {
		if got, w := prices[name], models.UtilityPrice(name); got != w {
			t.Errorf("%s: extracted %d vs models.UtilityPrice %d (one canonical price)", name, got, w)
		}
	}
	// Every loadout-able item must price — a gap would leave the
	// thresholds underivable for that item.
	for id := range models.EquipmentKeys {
		if _, ok := prices[id]; !ok {
			t.Errorf("%s: no price in equipment prices", id)
		}
	}
}

// TestExtractEquipmentPricesDecodeFailure pins the parse half of the same
// contract without a CS2 install: a tree that prices nothing cannot value
// any loadout, so the decode error surfaces instead of being skipped.
func TestExtractEquipmentPricesDecodeFailure(t *testing.T) {
	_, err := equipmentPricesFromTree(map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "m_nPrice") {
		t.Fatalf("err = %v, want the no-prices decode failure", err)
	}
}
