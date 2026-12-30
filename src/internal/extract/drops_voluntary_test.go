package extract

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestSideSwitchRoundStartClearsGunBaseline pins the round-reset rule: the
// game clears every player's guns only at a side switch, so roundStart clears
// the drop baseline on counted round index 12 (round 13) and nowhere else. A
// removal against a kept baseline is a drop (index 11 gives one removal);
// against the cleared baseline it is not (index 12 gives none).
func TestSideSwitchRoundStartClearsGunBaseline(t *testing.T) {
	pawn := &common.Player{}
	held := []models.InventoryItem{{Name: "AK-47", Mag: 30}, {Name: "USP-S", Mag: 12}}
	after := []models.InventoryItem{{Name: "USP-S", Mag: 12}}

	a := newAgg()
	golden := 24 // the demo's mp_maxrounds: the half switch is at 12
	a.meta.mpMaxRounds = &golden
	for i := 0; i < 11; i++ {
		a.roundStart(1000*(i+1), false, false, 0, "")
	}
	// Counted index 11 (round 12): an ordinary round, the baseline survives.
	a.gunPrev = map[*common.Player][]models.InventoryItem{pawn: held}
	a.roundStart(20000, false, false, 0, "")
	if a.gunPrev == nil {
		t.Fatal("round index 11 cleared the gun baseline, want it kept")
	}
	if got := removedGuns(a.gunPrev[pawn], after); len(got) != 1 {
		t.Fatalf("index 11 removal = %d drops, want 1", len(got))
	}

	// Counted index 12 (round 13): the side switch clears the baseline.
	a.gunPrev = map[*common.Player][]models.InventoryItem{pawn: held}
	a.roundStart(30000, false, false, 0, "")
	if len(a.gunPrev) != 0 {
		t.Fatalf("index 12 left %d baseline entries, want none", len(a.gunPrev))
	}
	if got := removedGuns(a.gunPrev[pawn], after); len(got) != 0 {
		t.Fatalf("index 12 removal = %d drops, want 0", len(got))
	}
}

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
// s1mbalance is recorded, and no inventory drop sits on the side-switch
// round's RoundStart tick (round 13, the game's loadout reset).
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
		if ev.Round == 13 && ev.Tick == start[13] {
			t.Errorf("inventory drop on the side-switch round start: round %d tick %d", ev.Round, ev.Tick)
		}
		if ev.Round == 2 && ev.Weapon == "MAC-10" && d["player"] == "s1mbalance" {
			mac++
			t.Logf("round 2 MAC-10 drop: tick %d rule=%v", ev.Tick, d["pos_rule"])
		}
	}
	t.Logf("round 13 start tick %d", start[13])
	t.Logf("inventory drops: %d", n)
	if mac != 1 {
		t.Fatalf("round 2 s1mbalance MAC-10 drops = %d, want 1", mac)
	}
}
