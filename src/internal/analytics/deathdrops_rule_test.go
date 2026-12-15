package analytics

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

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

// round (when still carried) → most expensive → none, and a kit when the
// victim had one (hasKit). Pure table test — the golden diag
// (TestDiagDropInventoryAtKill) exercises the same code against real
// inventories.
func TestInferDeathDrops(t *testing.T) {
	gun := func(name string, mag, res int) models.InventoryItem {
		return models.InventoryItem{Name: name, Mag: mag, Reserve: res}
	}
	nade := func(name string) models.InventoryItem { return models.InventoryItem{Name: name} }

	cases := []struct {
		name     string
		inv      []models.InventoryItem
		lastHeld string
		hasKit   bool
		want     []DropDecision
	}{
		{
			name: "primary wins over secondary",
			inv:  []models.InventoryItem{gun("Glock-18", 20, 120), gun("AK-47", 30, 90), nade("Smoke Grenade")},
			want: []DropDecision{
				{Name: "AK-47", Cat: "gun", Mag: 30, Reserve: 90},
				{Name: "Smoke Grenade", Cat: "util"},
			},
		},
		{
			name: "first primary in inventory order wins",
			inv:  []models.InventoryItem{gun("AWP", 5, 30), gun("AK-47", 17, 90)},
			want: []DropDecision{{Name: "AWP", Cat: "gun", Mag: 5, Reserve: 30}},
		},
		{
			name: "secondary only when no primary",
			inv:  []models.InventoryItem{gun("Desert Eagle", 7, 35), gun("USP-S", 12, 24)},
			want: []DropDecision{{Name: "Desert Eagle", Cat: "gun", Mag: 7, Reserve: 35}},
		},
		{
			name: "knife-only death drops no gun",
			inv:  []models.InventoryItem{{Name: "Knife"}},
		},
		{
			name: "no util in inventory → no util drop",
			inv:  []models.InventoryItem{gun("AK-47", 30, 90)},
			want: []DropDecision{{Name: "AK-47", Cat: "gun", Mag: 30, Reserve: 90}},
		},
		{
			name: "last-held util beats price",
			inv:  []models.InventoryItem{nade("HE Grenade"), nade("Flashbang"), nade("Incendiary Grenade")},
			// Flashbang ($200) is the cheapest — held-last still wins.
			lastHeld: "Flashbang",
			want:     []DropDecision{{Name: "Flashbang", Cat: "util"}},
		},
		{
			name:     "last-held util no longer carried → most expensive",
			inv:      []models.InventoryItem{nade("Flashbang"), nade("Smoke Grenade")},
			lastHeld: "HE Grenade", // thrown earlier this round
			want:     []DropDecision{{Name: "Smoke Grenade", Cat: "util"}},
		},
		{
			name: "never held a util → most expensive",
			inv:  []models.InventoryItem{nade("Flashbang"), nade("Molotov"), nade("HE Grenade")},
			want: []DropDecision{{Name: "Molotov", Cat: "util"}},
		},
		{
			name: "price tie keeps the first inventory entry",
			inv:  []models.InventoryItem{nade("HE Grenade"), nade("Smoke Grenade")},
			want: []DropDecision{{Name: "HE Grenade", Cat: "util"}},
		},
		{
			name: "gun + util together",
			inv:  []models.InventoryItem{gun("M4A4", 30, 90), gun("Five-SeveN", 20, 100), nade("Decoy Grenade")},
			want: []DropDecision{
				{Name: "M4A4", Cat: "gun", Mag: 30, Reserve: 90},
				{Name: "Decoy Grenade", Cat: "util"},
			},
		},
		{
			name: "empty inventory → nothing",
			inv:  nil,
		},
		{
			// The kit is the ONE decision that ignores the inventory:
			// hasKit alone produces it, appended after gun/util.
			name:   "kit only — no inventory needed",
			inv:    nil,
			hasKit: true,
			want:   []DropDecision{{Name: "Defuse Kit", Cat: "kit"}},
		},
		{
			name:   "kit rides after gun + util",
			inv:    []models.InventoryItem{gun("M4A4", 30, 90), nade("Smoke Grenade")},
			hasKit: true,
			want: []DropDecision{
				{Name: "M4A4", Cat: "gun", Mag: 30, Reserve: 90},
				{Name: "Smoke Grenade", Cat: "util"},
				{Name: "Defuse Kit", Cat: "kit"},
			},
		},
		{
			// hasKit false (T, or a CT who never bought one) → no kit
			// row, whatever the inventory says.
			name: "kit false → no kit decision",
			inv:  []models.InventoryItem{gun("AK-47", 30, 90)},
			want: []DropDecision{{Name: "AK-47", Cat: "gun", Mag: 30, Reserve: 90}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := InferDeathDrops(c.inv, c.lastHeld, c.hasKit, dropTestPrices)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("InferDeathDrops(%v, %q, %v) = %+v, want %+v", c.inv, c.lastHeld, c.hasKit, got, c.want)
			}
		})
	}
}

// TestInferDeathDropsNeverClassifiesNonItems pins that the util rule can
// never fire on a non-grenade name even if a caller passes one (the cat
// split is models.IsUtilityWeapon's — a "util" decision is always a
// canonical grenade), and that hasKit can only ever yield the kit row.
func TestInferDeathDropsNeverClassifiesNonItems(t *testing.T) {
	decisions := InferDeathDrops([]models.InventoryItem{{Name: "C4"}, {Name: "Knife"}}, "", true, nil)
	for _, d := range decisions {
		if d.Cat != "gun" && d.Cat != "util" && d.Cat != "kit" {
			t.Fatalf("unexpected cat %q", d.Cat)
		}
		if d.Cat == "util" && !models.IsUtilityWeapon(d.Name) {
			t.Errorf("util decision %q is not a canonical utility weapon", d.Name)
		}
		if d.Cat == "kit" {
			if !models.IsKit(d.Name) {
				t.Errorf("kit decision %q is not the canonical kit name", d.Name)
			}
			// A kit carries no ammo — 0/0 on the decision, and the row's
			// detail_json must stay player/cat/source only (agg.kill
			// stamps mag/reserve for cat "gun" only).
			if d.Mag != 0 || d.Reserve != 0 {
				t.Errorf("kit decision carries ammo %d/%d, want 0/0", d.Mag, d.Reserve)
			}
		}
	}
}

// TestKillEmitsKitDrop pins the kit half of the death-drop contract end
// to end through agg.kill: hasKit=true yields ONE extra weapon_drop row
// named "Defuse Kit" with cat "kit", the VICTIM's key and the VICTIM's
// position at the kill (the same evidence every other death drop uses),
// and a detail_json of exactly player/cat/source — never mag/reserve (a
// kit carries no ammo). hasKit=false yields no kit row at all, and the
// gun/util decisions are byte-identical either way (the kit decision is
// appended last — drops.go inferDeathDrops).
func TestInferDeathDropsUnpricedUtilNotGuessed(t *testing.T) {
	inv := []models.InventoryItem{{Name: "Flashbang"}, {Name: "HE Grenade"}}
	for _, d := range InferDeathDrops(inv, "", false, map[string]int{"Flashbang": 200}) {
		if d.Cat == "util" {
			t.Errorf("util drop %q inferred with an unpriced candidate", d.Name)
		}
	}
	got := InferDeathDrops(inv, "Flashbang", false, nil)
	if len(got) != 1 || got[0].Name != "Flashbang" || got[0].Cat != "util" {
		t.Errorf("last-held util without prices = %+v, want the Flashbang drop", got)
	}
}
