package models

import "testing"

// TestEquipmentCatalogGroupsTheMiscellaneousPair pins the catalog's
// category vocabulary at the picker's level: the defuse kit and the Zeus
// x27 share ONE category (the editor's "Miscellaneous" heading — the
// Zeus rides with the pistols only for the state stream's
// classification, see primaryWeapons/secondaryWeapons in weapons.go),
// and the side-restricted guns still sit in the category the picker
// filters. Every id appears exactly once, so no item can be offered
// under two headings.
func TestEquipmentCatalogGroupsTheMiscellaneousPair(t *testing.T) {
	seen := map[string]string{}
	for _, c := range catalogCategories() {
		if prev, dup := seen[c.ID]; dup {
			t.Fatalf("%q appears in both %q and %q", c.ID, prev, c.Category)
		}
		seen[c.ID] = c.Category
	}
	if seen["Zeus x27"] != CategoryKit {
		t.Errorf("Zeus x27 category = %q, want %q (Miscellaneous)", seen["Zeus x27"], CategoryKit)
	}
	if seen[DefuseKitName] != CategoryKit {
		t.Errorf("%s category = %q, want %q", DefuseKitName, seen[DefuseKitName], CategoryKit)
	}
	if seen["Glock-18"] != CategorySecondary {
		t.Errorf("Glock-18 category = %q, want %q", seen["Glock-18"], CategorySecondary)
	}
	if seen["AK-47"] != CategoryPrimary {
		t.Errorf("AK-47 category = %q, want %q", seen["AK-47"], CategoryPrimary)
	}
	if seen["Molotov"] != CategoryUtility {
		t.Errorf("Molotov category = %q, want %q", seen["Molotov"], CategoryUtility)
	}
	if seen["Kevlar + Helmet"] != CategoryArmor {
		t.Errorf("Kevlar + Helmet category = %q, want %q", seen["Kevlar + Helmet"], CategoryArmor)
	}
	// The whole id space is covered — the picker can offer every loadout
	// item, and only under the heading above.
	if len(seen) != len(EquipmentKeys) {
		t.Errorf("catalog covers %d ids, EquipmentKeys holds %d", len(seen), len(EquipmentKeys))
	}
}
