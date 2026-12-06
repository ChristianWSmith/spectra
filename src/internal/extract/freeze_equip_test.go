package extract

import "testing"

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
