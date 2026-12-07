package extract

import (
	"reflect"
	"testing"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

// TestFreezeEndRecordsPerPlayerEquipment pins THE Hero input at its
// source: the freeze-end handler samples each playing participant's OWN
// equipment value at the same instant it reads the side totals, so a
// side's rows sum to the team total (demoinfocs' FreezeTimeEndEquipmentValue
// is the sum of its members' EquipmentValueFreezeTimeEnd). The rows reach
// the build output (models.RoundFreezeEquip → round_player_freeze_equip).
func TestFreezeEndRecordsPerPlayerEquipment(t *testing.T) {
	a := newAgg()
	a.roundStart(100, false, false, 115, "BOMB TARGET")
	a.freezeEnd(110, 8000, 4700, 0, 0, []moneySample{
		{key: 1, name: "ct1", side: "ct", money: 3000, equip: 3600},
		{key: 2, name: "ct2", side: "ct", money: 4000, equip: 4400},
		{key: 3, name: "t1", side: "t", money: 1000, equip: 4700},
	})
	m := a.build()
	if len(m.RoundFreezeEquip) != 3 {
		t.Fatalf("RoundFreezeEquip = %+v, want 3 rows", m.RoundFreezeEquip)
	}
	sum := map[string]int{}
	got := map[string][]int{}
	for _, r := range m.RoundFreezeEquip {
		if r.Round != 1 {
			t.Errorf("round = %d, want 1", r.Round)
		}
		if r.SteamID == "" {
			t.Error("row has no steam id")
		}
		sum[r.Side] += r.Equip
		got[r.Side] = append(got[r.Side], r.Equip)
	}
	// The per-player values are the side totals' own split.
	if sum["ct"] != 8000 || sum["t"] != 4700 {
		t.Errorf("side sums = ct %d / t %d, want the team totals 8000 / 4700", sum["ct"], sum["t"])
	}
	if got["ct"][0] != 3600 || got["ct"][1] != 4400 || got["t"][0] != 4700 {
		t.Errorf("per-player values = %v, want the sampled values", got)
	}
}

// TestFreezeEndSkipsDiscardedRounds: a discarded (knife/warmup) round
// hangs no rows on itself — no round row, no freeze-equip rows — and the
// counted round's rows carry the DENSE numbering build.renumber assigns
// (a discarded round before them shifts the ingest numbers, which the
// rows are remapped from).
func TestFreezeEndSkipsDiscardedRounds(t *testing.T) {
	a := newAgg()
	a.roundStart(50, true, false, 115, "") // discarded warmup round (ingest #1)
	a.freezeEnd(60, 8000, 4700, 0, 0, []moneySample{
		{key: 1, name: "w1", side: "ct", money: 800, equip: 800},
	})
	a.roundStart(100, false, false, 115, "BOMB TARGET") // counted round (ingest #2 → stored #1)
	a.freezeEnd(110, 7200, 3900, 0, 0, []moneySample{
		{key: 1, name: "ct1", side: "ct", money: 3000, equip: 3600},
		{key: 3, name: "t1", side: "t", money: 1000, equip: 3900},
	})
	m := a.build()
	if len(m.RoundFreezeEquip) != 2 {
		t.Fatalf("discarded round leaked rows: %+v", m.RoundFreezeEquip)
	}
	for _, r := range m.RoundFreezeEquip {
		if r.Round != 1 {
			t.Errorf("round = %d, want the dense 1 (renumbered with every other row)", r.Round)
		}
	}
}

// TestFreezeEndStoresPerPlayerLoadout pins the gear rows at their source:
// the freeze-end handler's loadout sample reaches the build output
// (models.FreezeGearItem → round_player_freeze_gear) keyed exactly like
// the equip-value rows of the same instant (same round, same steam id),
// a participant with no loadout sample stores NO row (an absent row is the
// dash, never a fabricated item), and a discarded round leaks nothing.
func TestFreezeEndStoresPerPlayerLoadout(t *testing.T) {
	a := newAgg()
	a.roundStart(50, true, false, 115, "") // discarded warmup round (ingest #1)
	a.freezeEnd(60, 8000, 4700, 0, 0, []moneySample{
		{key: 1, name: "w1", side: "ct", money: 800, equip: 800,
			gear: []gearItem{{name: "Glock-18", qty: 1}}},
	})
	a.roundStart(100, false, false, 115, "BOMB TARGET") // counted (ingest #2 → stored #1)
	a.freezeEnd(110, 8000, 4700, 0, 0, []moneySample{
		{key: 1, name: "ct1", side: "ct", equip: 3600,
			gear: []gearItem{{name: "AK-47", qty: 1}, {name: "Flashbang", qty: 2}}},
		{key: 2, name: "ct2", side: "ct", equip: 4400}, // no loadout sample
		{key: 3, name: "t1", side: "t", equip: 4700,
			gear: []gearItem{{name: "Defuse Kit", qty: 1}, {name: "Kevlar + Helmet", qty: 1}}},
	})
	m := a.build()

	type rk struct {
		steam string
		round int
		item  string
	}
	got := map[rk]int{}
	for _, g := range m.RoundFreezeGear {
		if g.SteamID == "" {
			t.Errorf("gear row %+v has no steam id", g)
		}
		if g.Qty < 1 {
			t.Errorf("gear row %+v has no quantity", g)
		}
		if g.Round != 1 {
			t.Errorf("gear round = %d, want the dense 1 (renumbered with every other row)", g.Round)
		}
		got[rk{g.SteamID, g.Round, g.Item}] = g.Qty
	}
	want := map[rk]int{
		{"1", 1, "AK-47"}:           1,
		{"1", 1, "Flashbang"}:       2,
		{"3", 1, "Defuse Kit"}:      1,
		{"3", 1, "Kevlar + Helmet"}: 1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RoundFreezeGear = %v, want %v", got, want)
	}
	// Every gear row's player round has an equip-value row of the same key
	// (the two row sets are sampled and gated together).
	valued := map[string]bool{}
	for _, fe := range m.RoundFreezeEquip {
		valued[fe.SteamID] = true
	}
	for _, g := range m.RoundFreezeGear {
		if !valued[g.SteamID] {
			t.Errorf("gear row for %s has no freeze-equip row of the same key", g.SteamID)
		}
	}
}

// TestFreezeGearOfQuantizesLoadout pins the pure capture: canonical
// demoinfocs names, duplicates counted (name → qty), the unnamed
// EqUnknown entry and nil entries dropped, the three pawn flags folded in
// as their own canonical names (kit/armor/helmet are NOT Weapons()
// entries), the helmet row subsuming the vest row, and the rows sorted by
// name so the stored order is deterministic.
func TestFreezeGearOfQuantizesLoadout(t *testing.T) {
	wep := func(ty common.EquipmentType) *common.Equipment { return &common.Equipment{Type: ty} }

	got := freezeGearOf(
		[]*common.Equipment{wep(common.EqAK47), wep(common.EqFlash), wep(common.EqFlash), wep(common.EqUnknown), nil},
		true, false, 100)
	want := []gearItem{{name: "AK-47", qty: 1}, {name: "Defuse Kit", qty: 1},
		{name: "Flashbang", qty: 2}, {name: "Kevlar Vest", qty: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("freezeGearOf = %v, want %v", got, want)
	}

	// Helmet: one row under the helmet spelling, never beside the vest.
	got = freezeGearOf(nil, false, true, 100)
	if want := []gearItem{{name: "Kevlar + Helmet", qty: 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("freezeGearOf(helmet) = %v, want %v", got, want)
	}
	// Vest only when there is armor and no helmet; no armor at all is no row.
	got = freezeGearOf(nil, false, true, 0)
	if len(got) != 0 {
		t.Errorf("freezeGearOf(no armor) = %v, want no rows", got)
	}
	if want := []gearItem{{name: "Kevlar Vest", qty: 1}}; !reflect.DeepEqual(freezeGearOf(nil, false, false, 50), want) {
		t.Errorf("freezeGearOf(vest) = %v, want %v", got, want)
	}
	// An empty inventory with no flags is no rows (never a fabricated item).
	if got = freezeGearOf(nil, false, false, 0); len(got) != 0 {
		t.Errorf("freezeGearOf(empty) = %v, want no rows", got)
	}
}
