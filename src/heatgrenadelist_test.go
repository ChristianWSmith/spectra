package main

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// grenadeListFixture seeds two analysed matches on de_test with a throw and a detonation of every
// utility kind: the molotov under its incendiary spelling too, one detonation with no position (not
// plotted), and a flash whose throw and detonation are paired by a stored Utility row. The
// derivations are stamped current, so the grenade reads are gated open.
func grenadeListFixture(t *testing.T) (*store.Store, []int64) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/grenadelist.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := seedCareerMatch(t, st, "gr-1", []models.Event{
		{Tick: 10, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "HE Grenade", PosX: pf(10), PosY: pf(10), PosZ: pf(1)},
		{Tick: 14, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "HE Grenade", PosX: pf(12), PosY: pf(12), PosZ: pf(2)},
		{Tick: 20, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "200", Weapon: "Molotov", PosX: pf(30), PosY: pf(30), PosZ: pf(3)},
		{Tick: 24, Round: 1, Kind: models.EventGrenade, Attacker: "200", Weapon: "Incendiary Grenade", PosX: pf(32), PosY: pf(32), PosZ: pf(4)},
		{Tick: 30, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade", PosX: pf(40), PosY: pf(40), PosZ: pf(5)},
		{Tick: 34, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Smoke Grenade"},
		{Tick: 40, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "200", Weapon: "Decoy Grenade", PosX: pf(50), PosY: pf(50), PosZ: pf(6)},
		{Tick: 44, Round: 1, Kind: models.EventGrenade, Attacker: "200", Weapon: "Decoy Grenade", PosX: pf(52), PosY: pf(52), PosZ: pf(7)},
		{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang", PosX: pf(60), PosY: pf(60), PosZ: pf(20),
			DetailJSON: `{"thrower":"100","pos":[60,60,20],"ang":[0,90],"entity":7}`},
		{Tick: 150, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Flashbang", PosX: pf(70), PosY: pf(70), PosZ: pf(5),
			DetailJSON: `{"entity":7}`},
	})
	b := seedCareerMatch(t, st, "gr-2", []models.Event{
		{Tick: 12, Round: 2, Kind: models.EventGrenadeThrow, Attacker: "200", Weapon: "Molotov", PosX: pf(90), PosY: pf(90), PosZ: pf(9)},
		{Tick: 16, Round: 2, Kind: models.EventGrenade, Attacker: "200", Weapon: "Molotov", PosX: pf(92), PosY: pf(92), PosZ: pf(8)},
	})
	if err := st.WriteDerivation(a, "Utility", "seed", []models.UtilityEvent{{
		MatchID: a, Seq: 0, Tick: 150, ThrowTick: 100, Round: 1, Thrower: "100", ThrowerName: "alpha",
		Kind: "flash", ThrowX: pf(60), ThrowY: pf(60), DetX: pf(70), DetY: pf(70), FlashMs: 600, Affected: `["200"]`,
	}}, store.Stamped(store.ReplaceUtilityTx)); err != nil {
		t.Fatalf("seed utility: %v", err)
	}
	if err := st.WriteDerivation(a, "GrenadeLinks", "seed", []models.GrenadeLink{{ThrowSeq: 8, DetSeq: 9}}, store.Stamped(store.ReplaceGrenadeLinksTx)); err != nil {
		t.Fatalf("seed grenade links: %v", err)
	}
	storetest.StampAnalyzedMatches(t, st, []int64{a, b})
	return st, []int64{b, a}
}

// TestHeatGrenadeListPinned pins the grenade built-in lists on the grenade fixture, in the open filter
// over every point: the rows, their order, the paired throw and detonation fields (the stored
// links and the utility blast), and the unplotted detonation that is left out. Each kind's expected
// rows are the lines heatRowLine writes.
func TestHeatGrenadeListPinned(t *testing.T) {
	st, ids := grenadeListFixture(t)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	cases := []struct{ kind, want string }{
		{"he_thrown", `
he_thrown m1 e1 r1 t10 100/ct/a - HE Grenade hfalse dmg0 pos=10,10,1 vpos=none apos=none z=""/""/""
`},
		{"he_det", `
he_det m1 e2 r1 t14 100/ct/a - HE Grenade hfalse dmg0 pos=12,12,2 vpos=none apos=none z=""/""/""
`},
		{"flash_thrown", `
flash_thrown m1 e9 r1 t100 100/ct/a - Flashbang hfalse dmg0 pos=60,60,20 vpos=none apos=none z=""/""/"" fl600 aff="[\"200\"]" tp=none dp=70,70,5 tt0 tz="" dz="" throwJ="" detJ="{\"thrower\":\"100\",\"pos\":[60,60,20],\"ang\":[0,90],\"entity\":7}"
`},
		{"flash_det", `
flash_det m1 e10 r1 t150 100/ct/a - Flashbang hfalse dmg0 pos=70,70,5 vpos=none apos=none z=""/""/"" fl600 aff="[\"200\"]" tp=60,60,20 dp=none tt100 tz="" dz="" throwJ="{\"thrower\":\"100\",\"pos\":[60,60,20],\"ang\":[0,90],\"entity\":7}" detJ="{\"entity\":7}"
`},
		{"smoke_thrown", `
smoke_thrown m1 e5 r1 t30 100/ct/a - Smoke Grenade hfalse dmg0 pos=40,40,5 vpos=none apos=none z=""/""/""
`},
		{"smoke_det", `
`},
		{"molotov_thrown", `
molotov_thrown m1 e3 r1 t20 200/t/b - Molotov hfalse dmg0 pos=30,30,3 vpos=none apos=none z=""/""/""
molotov_thrown m2 e11 r2 t12 200//b - Molotov hfalse dmg0 pos=90,90,9 vpos=none apos=none z=""/""/""
`},
		{"molotov_det", `
molotov_det m1 e4 r1 t24 200/t/b - Incendiary Grenade hfalse dmg0 pos=32,32,4 vpos=none apos=none z=""/""/""
molotov_det m2 e12 r2 t16 200//b - Molotov hfalse dmg0 pos=92,92,8 vpos=none apos=none z=""/""/""
`},
		{"decoy_thrown", `
decoy_thrown m1 e7 r1 t40 200/t/b - Decoy Grenade hfalse dmg0 pos=50,50,6 vpos=none apos=none z=""/""/""
`},
		{"decoy_det", `
decoy_det m1 e8 r1 t44 200/t/b - Decoy Grenade hfalse dmg0 pos=52,52,7 vpos=none apos=none z=""/""/""
`},
	}
	for _, c := range cases {
		got, err := heatEventList(st, heatTestScope, ids, c.kind, open, huge, 100000, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		if g := strings.Join(heatListLines(got), "\n"); g != strings.Trim(c.want, "\n") {
			t.Errorf("%s:\n got:\n%s\nwant:\n%s", c.kind, g, c.want)
		}
		if got.Total != len(heatListLines(got)) {
			t.Errorf("%s: total %d for %d rows", c.kind, got.Total, len(heatListLines(got)))
		}
	}
}
