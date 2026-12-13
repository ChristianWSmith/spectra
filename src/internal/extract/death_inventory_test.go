package extract

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

func TestDeathInventoryRows(t *testing.T) {
	inv := []analytics.InventoryItem{
		{Name: "AK-47", Mag: 12, Reserve: 60},
		{Name: "Glock-18", Mag: 17, Reserve: 40},
		{Name: "Smoke Grenade"},
		{Name: "Knife"},
	}
	got := deathInventoryRows(1000, 3, "76561190000000001", inv, false)
	want := []models.DeathInventoryItem{
		{Tick: 1000, Round: 3, SteamID: "76561190000000001", Slot: 0, Kind: "primary", Item: "AK-47", Mag: 12, Reserve: 60},
		{Tick: 1000, Round: 3, SteamID: "76561190000000001", Slot: 1, Kind: "secondary", Item: "Glock-18", Mag: 17, Reserve: 40},
		{Tick: 1000, Round: 3, SteamID: "76561190000000001", Slot: 2, Kind: "util", Item: "Smoke Grenade"},
		{Tick: 1000, Round: 3, SteamID: "76561190000000001", Slot: 3, Kind: "knife_or_other", Item: "Knife"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}

	withKit := deathInventoryRows(1000, 3, "76561190000000001", inv, true)
	if len(withKit) != 5 {
		t.Fatalf("with kit: %d rows, want 5", len(withKit))
	}
	kit := withKit[4]
	if kit.Kind != "kit" || kit.Item != models.DefuseKitName || kit.Slot != len(inv) {
		t.Errorf("kit row = %+v, want kind kit, item %q, slot %d", kit, models.DefuseKitName, len(inv))
	}

	if rows := deathInventoryRows(1000, 3, "x", nil, false); len(rows) != 0 {
		t.Errorf("empty inventory, no kit: got %d rows, want 0", len(rows))
	}
}
