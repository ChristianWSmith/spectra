package extract

import (
	"encoding/json"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestDropCat pins the drop-row classification (detail_json cat): the
// canonical util set decides "util", the firearm sets decide "gun", the
// defuse kit decides "kit" (models.IsKit), and everything else (knife,
// C4, armour, unknown) is NOT drop evidence and never stores a
// weapon_pickup row.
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
	// A near-miss spelling is not the kit (exact canonical match).
	if got := dropCat("defuser"); got != "" {
		t.Errorf(`dropCat("defuser") = %q, want "" (canonical spelling only)`, got)
	}
	for _, n := range []string{"Knife", "C4", "Kevlar Vest", "Kevlar + Helmet", "Unknown", ""} {
		if got := dropCat(n); got != "" {
			t.Errorf("dropCat(%q) = %q, want \"\" (not drop evidence)", n, got)
		}
	}
}

// TestInferDeathDrops pins the death-drop rule (the user's stated rules):
// first primary → first secondary → no gun, ONE util: last-held-this-
func TestKillEmitsKitDrop(t *testing.T) {
	px, py, pz := 120.0, -340.0, 5.0
	kill := func(hasKit bool) []models.Event {
		a := newAgg()
		a.kill(killInfo{
			tick:       4200,
			real:       true,
			victimKey:  76561198000000001,
			victimName: "KitHolder",
			victimSide: "ct",
			posX:       &px,
			posY:       &py,
			posZ:       &pz,
			inv:        []analytics.InventoryItem{{Name: "M4A4", Mag: 30, Reserve: 90}},
			hasKit:     hasKit,
		})
		var drops []models.Event
		for _, ev := range a.events {
			if ev.Kind == models.EventWeaponDrop {
				drops = append(drops, ev)
			}
		}
		return drops
	}

	without := kill(false)
	if len(without) != 1 {
		t.Fatalf("hasKit=false drops = %d, want 1 (gun only)", len(without))
	}
	if without[0].Weapon == "Defuse Kit" {
		t.Error("hasKit=false produced a kit drop row")
	}

	with := kill(true)
	if len(with) != 2 {
		t.Fatalf("hasKit=true drops = %d, want 2 (gun + kit)", len(with))
	}
	kit := with[1]
	if kit.Weapon != "Defuse Kit" {
		t.Errorf("kit row weapon = %q, want %q", kit.Weapon, "Defuse Kit")
	}
	if kit.Attacker != "76561198000000001" {
		t.Errorf("kit row attacker = %q, want the victim's key", kit.Attacker)
	}
	if kit.PosX == nil || *kit.PosX != 120 || kit.PosY == nil || *kit.PosY != -340 || kit.PosZ == nil || *kit.PosZ != 5 {
		t.Errorf("kit row pos = %v/%v/%v, want the victim position 120/-340/5", kit.PosX, kit.PosY, kit.PosZ)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(kit.DetailJSON), &detail); err != nil {
		t.Fatalf("kit DetailJSON: %v", err)
	}
	if detail["cat"] != "kit" || detail["player"] != "KitHolder" || detail["source"] != "victim" {
		t.Errorf("kit detail = %v, want player/cat:\"kit\"/source:\"victim\"", detail)
	}
	if _, ok := detail["mag"]; ok {
		t.Errorf("kit detail carries mag: %v (a kit has no ammo)", detail["mag"])
	}
	if _, ok := detail["reserve"]; ok {
		t.Errorf("kit detail carries reserve: %v", detail["reserve"])
	}
	// The gun row is untouched by the kit decision (same name, ammo).
	var gun *models.Event
	for i := range with {
		if with[i].Weapon == "M4A4" {
			gun = &with[i]
		}
	}
	if gun == nil {
		t.Fatal("gun drop row missing")
	}
	var gdetail map[string]any
	if err := json.Unmarshal([]byte(gun.DetailJSON), &gdetail); err != nil {
		t.Fatalf("gun DetailJSON: %v", err)
	}
	if gdetail["cat"] != "gun" || gdetail["mag"] != float64(30) || gdetail["reserve"] != float64(90) {
		t.Errorf("gun detail = %v, want cat gun + mag/reserve 30/90", gdetail)
	}
}

// TestItemPickupKitGate pins the item_pickup handler's classification
// gate for kits (handlers.go — the gate itself is dropCat): a kit row is
// STORED (cat "kit"), knife/C4/armour stay filtered, and the stored row
// carries the picker's key, name and position exactly like a gun/util
// pickup. The buy-vs-ground distinction is deliberately NOT made here
// (nothing at extract time can tell them apart) — that is the frontend's
// buytime rule (lib/replay/kits.js).
func TestItemPickupKitGate(t *testing.T) {
	// What the handler lets through: dropCat == "" returns early.
	for _, filtered := range []string{"Knife", "C4", "Kevlar Vest", "Kevlar + Helmet"} {
		if dropCat(filtered) != "" {
			t.Errorf("dropCat(%q) = %q, want \"\" (gate must filter it)", filtered, dropCat(filtered))
		}
	}
	if dropCat("Defuse Kit") == "" {
		t.Fatal(`dropCat("Defuse Kit") = "" — the kit gate must let kit rows through`)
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
