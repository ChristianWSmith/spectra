package extract

import (
	"encoding/json"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestDropCat pins the drop-row classification (detail_json cat): the
// canonical util set decides "util", the firearm sets decide "gun", the
// defuse kit decides "kit" (models.IsKit), and everything else (knife,
// C4, armour, unknown) classifies "other" — still STORED (every
// item_pickup is the import's fact) but out of the drop layer and the
// drops feed, which filter a pickup row by its cat.
func TestDropCat(t *testing.T) {
	for _, n := range []string{"HE Grenade", "Flashbang", "Smoke Grenade", "Molotov", "Incendiary Grenade", "Decoy Grenade"} {
		if got := dropCat(n); got != "util" {
			t.Errorf("dropCat(%q) = %q, want util", n, got)
		}
	}
	for _, n := range []string{"AK-47", "AWP", "M4A1", "Glock-18", "Desert Eagle", "Zeus x27", "R8 Revolver"} {
		if got := dropCat(n); got != "gun" {
			t.Errorf("dropCat(%q) = %q, want gun", n, got)
		}
	}
	// The kit is drop evidence — the one name that MOVED out of the
	// excluded set when kit possession became inferable (models.IsKit).
	if got := dropCat("Defuse Kit"); got != "kit" {
		t.Errorf(`dropCat("Defuse Kit") = %q, want kit`, got)
	}
	// A near-miss spelling is not the kit (exact canonical match): it
	// classifies with everything that is not drop evidence.
	if got := dropCat("defuser"); got != "other" {
		t.Errorf(`dropCat("defuser") = %q, want "other" (canonical spelling only)`, got)
	}
	for _, n := range []string{"Knife", "C4", "Kevlar Vest", "Kevlar + Helmet", "Unknown", ""} {
		if got := dropCat(n); got != "other" {
			t.Errorf("dropCat(%q) = %q, want \"other\" (stored, never drop evidence)", n, got)
		}
	}
}

// TestInferDeathDrops pins the death-drop rule (the user's stated rules):
// first primary → first secondary → no gun, ONE util: last-held-this-
// TestItemPickupKitGate pins the item_pickup handler's classification
// for kits (handlers.go — the classifier is dropCat): a kit row is
// STORED with cat "kit", a knife/C4/armour acquisition is STORED with
// cat "other" (the handler no longer drops it — the frontend's
// landmarks/rowfilter/drops filter decides layer and feed membership
// from the stored cat), and the stored row carries the picker's key,
// name and position exactly like a gun/util pickup. The buy-vs-ground
// distinction is deliberately NOT made here (nothing at extract time can
// tell them apart) — that is the frontend's buytime rule
// (lib/replay/kits.js).
func TestItemPickupKitGate(t *testing.T) {
	// What the classifier stamps: gun/util/kit belong to the drop layer,
	// everything else classifies "other" (stored, filtered out there).
	for _, other := range []string{"Knife", "C4", "Kevlar Vest", "Kevlar + Helmet"} {
		if dropCat(other) != "other" {
			t.Errorf("dropCat(%q) = %q, want \"other\"", other, dropCat(other))
		}
	}
	if dropCat("Defuse Kit") != "kit" {
		t.Fatal(`dropCat("Defuse Kit") is not "kit" — the kit must stay drop evidence`)
	}

	// The stored row shape the gate produces for a kit acquisition.
	a := newAgg()
	px, py, pz := 44.0, -80.0, 1.0
	a.weaponPickedUp(9000, 76561198000000002, "KitPicker", "Defuse Kit", "kit", &px, &py, &pz)
	if len(a.events) != 1 {
		t.Fatalf("events = %d, want 1", len(a.events))
	}
	ev := a.events[0]
	if ev.Kind != models.EventWeaponPickup {
		t.Fatalf("kind = %s, want weapon_pickup", ev.Kind)
	}
	if ev.Weapon != "Defuse Kit" {
		t.Errorf("weapon = %q, want %q", ev.Weapon, "Defuse Kit")
	}
	if ev.Attacker != "76561198000000002" {
		t.Errorf("attacker = %q, want the picker's key", ev.Attacker)
	}
	if ev.PosX == nil || *ev.PosX != 44 {
		t.Errorf("pos = %v, want the picker's position", ev.PosX)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(ev.DetailJSON), &detail); err != nil {
		t.Fatalf("DetailJSON: %v", err)
	}
	if detail["cat"] != "kit" || detail["player"] != "KitPicker" {
		t.Errorf("detail = %v, want player/\"KitPicker\" + cat \"kit\"", detail)
	}
}

// dropTestPrices is the extracted utility price fixture the drop tests read (the
// CS2 buy prices the golden library extracts).
var dropTestPrices = map[string]int{
	"HE Grenade":         300,
	"Flashbang":          200,
	"Smoke Grenade":      300,
	"Molotov":            400,
	"Incendiary Grenade": 500,
	"Decoy Grenade":      50,
}

// TestInferDeathDropsUnpricedUtilNotGuessed: with no extracted price for a
// candidate the price tiebreak is undecidable, so no util drop is inferred
// (never a $0 or inventory-order guess); a last-held util needs no price.
