package models

import "testing"

// TestDefaultLoadoutsCarryTheSpawnPistol pins the spawn pistols in the
// four default loadouts (owner brief 2026-12-07): every player is ISSUED
// a Glock-18 on T and a USP-S on CT, so both tiers of the owning side
// list it — omitting it silently throws the derived thresholds off by the
// granted pistols. The price semantics (the pistol rides at its LIST
// price, like the equipment value it is compared against) are documented
// on DefaultBuyLoadouts and pinned by the threshold pins in the analytics
// and report packages.
func TestDefaultLoadoutsCarryTheSpawnPistol(t *testing.T) {
	d := DefaultBuyLoadouts()
	for _, tc := range []struct {
		name  string
		items []LoadoutItem
		want  string
	}{
		{"T force", d.Force.T, "Glock-18"},
		{"T full", d.Full.T, "Glock-18"},
		{"CT force", d.Force.CT, "USP-S"},
		{"CT full", d.Full.CT, "USP-S"},
	} {
		if len(tc.items) != 3 {
			t.Errorf("%s = %d items, want 3 (sidearm + armor + primary)", tc.name, len(tc.items))
			continue
		}
		if tc.items[0].ID != tc.want || tc.items[0].Qty != 1 {
			t.Errorf("%s starts with %+v, want the spawned %s ×1", tc.name, tc.items[0], tc.want)
		}
	}
}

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
