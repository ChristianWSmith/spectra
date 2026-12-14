package mappack

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// itemsGameFixture is the shape of items_game.txt the side read depends on: the items and prefabs
// sections repeat (each is a separate block), an item names its prefab, a prefab carries the
// used_by_classes block, and an item may carry its own block.
const itemsGameFixture = `"items_game"
{
	"items"
	{
		"1"
		{
			"name"		"weapon_ak47"
			"prefab"		"weapon_ak47_prefab"
		}
	}
	"prefabs"
	{
		"rifle"
		{
			"prefab"		"weapon_base"
		}
		"weapon_ak47_prefab"
		{
			"prefab"		"rifle"
			"item_class"		"weapon_ak47"
			"used_by_classes"
			{
				"terrorists"		"1"
			}
		}
	}
	// a second items section: the file repeats the block, every entry still counts
	"items"
	{
		"2"
		{
			"name"		"weapon_mp9"
			"prefab"		"weapon_mp9_prefab"
		}
		"3"
		{
			"name"		"weapon_flashbang"
			"prefab"		"weapon_flashbang_prefab"
		}
		"4"
		{
			"name"		"item_defuser"
			"prefab"		"equipment"
			"used_by_classes"
			{
				"counter-terrorists"		"1"
			}
		}
	}
	"prefabs"
	{
		"weapon_mp9_prefab"
		{
			"prefab"		"rifle"
			"used_by_classes"
			{
				"counter-terrorists"		"1"
			}
		}
		"weapon_flashbang_prefab"
		{
			"prefab"		"grenade"
			"used_by_classes"
			{
				"terrorists"		"1"
				"counter-terrorists"		"1"
			}
		}
		"equipment"
		{
			"prefab"		"weapon_base"
		}
		"grenade"
		{
			"prefab"		"weapon_base"
		}
	}
}
`

// TestEquipmentSidesFromTextResolvesEveryChain pins the side read on a fixture: the item's own
// block, a block on its prefab chain (through a prefab with no block of its own), a both-sides
// item, and the repeated items/prefabs sections all resolve.
func TestEquipmentSidesFromTextResolvesEveryChain(t *testing.T) {
	keys := map[string]string{
		"AK-47":      "weapon_ak47",
		"MP9":        "weapon_mp9",
		"Flashbang":  "weapon_flashbang",
		"Defuse Kit": "item_defuser",
	}
	got, err := equipmentSidesFromText([]byte(itemsGameFixture), keys)
	if err != nil {
		t.Fatalf("equipmentSidesFromText: %v", err)
	}
	want := map[string]string{"AK-47": "t", "MP9": "ct", "Flashbang": "", "Defuse Kit": "ct"}
	for name, side := range want {
		if got[name] != side {
			t.Errorf("%s: side = %q, want %q", name, got[name], side)
		}
	}
}

// TestEquipmentSidesFromTextRefusesAMissingItem: an equipment entry the file does not hold is an
// error, never a guessed side (the layout changed).
func TestEquipmentSidesFromTextRefusesAMissingItem(t *testing.T) {
	keys := map[string]string{"AWP": "weapon_awp"}
	if _, err := equipmentSidesFromText([]byte(itemsGameFixture), keys); err == nil || !strings.Contains(err.Error(), "weapon_awp") {
		t.Fatalf("err = %v, want a missing-item error naming weapon_awp", err)
	}
}

// TestEquipmentSidesRealInstall reads the real items_game.txt and checks the sides the buy rules
// rely on: the one-side guns, the defuse kit and a both-sides grenade; every loadout item resolves.
// Skipped without a CS2 install.
func TestEquipmentSidesRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	sides, err := equipmentSidesFromItems(cs2)
	if err != nil {
		t.Fatalf("equipment sides: %v", err)
	}
	for canonical := range models.EquipmentKeys {
		if _, ok := sides[canonical]; !ok {
			t.Errorf("%s: no side read", canonical)
		}
	}
	want := map[string]string{
		"Glock-18":    "t",
		"AK-47":       "t",
		"MP9":         "ct",
		"USP-S":       "ct",
		"Defuse Kit":  "ct",
		"Flashbang":   "",
		"Kevlar Vest": "",
	}
	for name, side := range want {
		if sides[name] != side {
			t.Errorf("%s: side = %q, want %q", name, sides[name], side)
		}
	}
}
