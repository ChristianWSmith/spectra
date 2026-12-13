package models

import "testing"

// TestUtilityPricesFromExtracted pins the utility price lookup: prices come
// only from the extracted table — a grenade the table does not price is
// absent (never a hardcoded fallback or a $0 grenade), non-positive prices
// are absent, and non-utility items never leak in.
func TestUtilityPricesFromExtracted(t *testing.T) {
	got := UtilityPrices(map[string]int{
		"HE Grenade":         300,
		"Flashbang":          200,
		"Molotov":            0,
		"Incendiary Grenade": -1,
		"AK-47":              2700,
	})
	if len(got) != 2 || got["HE Grenade"] != 300 || got["Flashbang"] != 200 {
		t.Errorf("UtilityPrices = %v, want only the two priced grenades", got)
	}
	if len(UtilityPrices(nil)) != 0 {
		t.Errorf("no extracted prices must yield no utility prices")
	}
}

// TestIsKit pins THE defuse-kit vocabulary (models.DefuseKitName): the
// one canonical spelling, exact-match, and nothing else classified as a
// kit (a near-miss spelling must never turn a grenade or an armour vest
// into kit evidence).
func TestIsKit(t *testing.T) {
	if DefuseKitName != "Defuse Kit" {
		t.Fatalf("DefuseKitName = %q, want %q", DefuseKitName, "Defuse Kit")
	}
	if !IsKit("Defuse Kit") {
		t.Error(`IsKit("Defuse Kit") = false, want true`)
	}
	for _, n := range []string{"defuse kit", "Defuse", "Kit", "Defuser", "C4", "Kevlar Vest", ""} {
		if IsKit(n) {
			t.Errorf("IsKit(%q) = true, want false", n)
		}
	}
}

// TestWeaponSplitsPinned pins the primary/secondary membership sets —
// quoted from frontend/src/lib/replay/loadout.js's PRIMARY_WEAPONS /
// SECONDARY_WEAPONS (the Go/JS twins). A rename or a new weapon must be
// added to BOTH sides: extract's stowed main-weapon ammo (scanWeapons) and
// the card's mainWeaponOf must classify the same inventory identically.
func TestWeaponSplitsPinned(t *testing.T) {
	primary := []string{
		"Galil AR", "FAMAS", "AK-47", "M4A4", "M4A1", "SG 553",
		"AUG", "SSG 08", "AWP", "SCAR-20", "G3SG1",
		"MP7", "MP9", "PP-Bizon", "MAC-10", "UMP-45", "P90", "MP5-SD",
		"Sawed-Off", "Nova", "MAG-7", "XM1014", "M249", "Negev",
	}
	secondary := []string{
		"P2000", "Glock-18", "P250", "Desert Eagle", "Five-SeveN",
		"Dual Berettas", "Tec-9", "CZ75 Auto", "USP-S", "R8 Revolver",
		"Zeus x27",
	}
	for _, name := range primary {
		if !IsPrimaryWeapon(name) {
			t.Errorf("IsPrimaryWeapon(%q) = false, want true", name)
		}
		if IsSecondaryWeapon(name) {
			t.Errorf("IsSecondaryWeapon(%q) = true, want false (splits are disjoint)", name)
		}
	}
	for _, name := range secondary {
		if !IsSecondaryWeapon(name) {
			t.Errorf("IsSecondaryWeapon(%q) = false, want true", name)
		}
		if IsPrimaryWeapon(name) {
			t.Errorf("IsPrimaryWeapon(%q) = true, want false (splits are disjoint)", name)
		}
	}
	// Held items and non-guns are neither: the main weapon is NEVER a
	// knife, a grenade, the bomb, or the unnamed sentinel.
	neither := []string{
		"Knife", "C4", "HE Grenade", "Flashbang", "Smoke Grenade",
		"Molotov", "Incendiary Grenade", "Decoy Grenade", "Defuse Kit",
		"Kevlar Vest", "Kevlar + Helmet", "Unknown", "",
	}
	for _, name := range neither {
		if IsPrimaryWeapon(name) || IsSecondaryWeapon(name) {
			t.Errorf("%q classified as a firearm, want neither", name)
		}
	}
	// Set sizes: 24 long guns, 11 sidearms — a silent set edit must not
	// slip in (the explicit members above are the real guard).
	if len(primaryWeapons) != len(primary) || len(secondaryWeapons) != len(secondary) {
		t.Errorf("set sizes = %d primary / %d secondary, want %d / %d",
			len(primaryWeapons), len(secondaryWeapons), len(primary), len(secondary))
	}
}
