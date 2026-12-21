package extract

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestRemovedGuns pins the voluntary-drop diff: only guns that vanish count,
// a grenade or knife never does, and a same-name multiset loses one per
// removal.
func TestRemovedGuns(t *testing.T) {
	prev := []models.InventoryItem{
		{Name: "AK-47", Mag: 30}, {Name: "USP-S", Mag: 12}, {Name: "HE Grenade"}, {Name: "Knife"},
	}
	cur := []models.InventoryItem{{Name: "USP-S", Mag: 12}}
	got := removedGuns(prev, cur)
	if len(got) != 1 || got[0].Name != "AK-47" || got[0].Mag != 30 {
		t.Fatalf("removedGuns = %+v, want the AK-47 with its last ammo", got)
	}
	twin := []models.InventoryItem{{Name: "P250"}, {Name: "P250"}}
	if got := removedGuns(twin, []models.InventoryItem{{Name: "P250"}}); len(got) != 1 {
		t.Fatalf("two P250 minus one = %d removals, want 1", len(got))
	}
}

// TestDiagVoluntaryDrops (SPECTRA_DIAG=1) parses golden/de_inferno.dem.zst
// and checks the inventory-diff drops: the round-2 MAC-10 drop by
// s1mbalance is recorded, and no inventory drop sits inside the
// round-reset window.
func TestDiagVoluntaryDrops(t *testing.T) {
	if os.Getenv("SPECTRA_DIAG") == "" {
		t.Skip("set SPECTRA_DIAG=1")
	}
	f, err := os.Open("../../../golden/de_inferno.dem.zst")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dec, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	m, err := Parse(context.Background(), dec, ParseOptions{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	start := map[int]int{}
	for _, r := range m.Rounds {
		start[r.Number] = r.StartTick
	}
	n, mac := 0, 0
	for _, ev := range m.Events {
		if ev.Kind != models.EventWeaponDrop {
			continue
		}
		var d map[string]any
		_ = json.Unmarshal([]byte(ev.DetailJSON), &d)
		if d["source"] != "inventory" {
			continue
		}
		n++
		if ev.Tick-start[ev.Round] < dropResetTicks {
			t.Errorf("inventory drop inside the reset window: round %d tick %d", ev.Round, ev.Tick)
		}
		if ev.Round == 2 && ev.Weapon == "MAC-10" && d["player"] == "s1mbalance" {
			mac++
			t.Logf("round 2 MAC-10 drop: tick %d rule=%v", ev.Tick, d["pos_rule"])
		}
	}
	t.Logf("inventory drops: %d", n)
	if mac != 1 {
		t.Fatalf("round 2 s1mbalance MAC-10 drops = %d, want 1", mac)
	}
}
