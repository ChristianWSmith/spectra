package extract

import (
	"math"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

func TestWrapDegrees(t *testing.T) {
	cases := []struct{ in, want float64 }{
		{0, 0},
		{90, 90},
		{179, 179},
		{180, -180},
		{270, -90}, // pitch -90 as the engine reports it
		{300, -60},
		{359, -1},
		{-1, -1},
		{-180, -180},
		{-270, 90},
		{720, 0},
	}
	for _, c := range cases {
		if got := wrapDegrees(c.in); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("wrapDegrees(%v) = %v; want %v", c.in, got, c.want)
		}
	}
}

func TestNoteHeldGrenadeKeepsPreviousSample(t *testing.T) {
	a := &agg{}
	const key = uint64(7)
	a.noteHeldGrenade(key, heldGrenade{tick: 100, eq: common.EqSmoke, pos: r3.Vector{X: 0}})
	if a.heldGrenades[key].hasPrev {
		t.Fatal("the first sample has no previous sample")
	}
	a.noteHeldGrenade(key, heldGrenade{tick: 101, eq: common.EqSmoke, pos: r3.Vector{X: 2}})
	got := a.heldGrenades[key]
	if !got.hasPrev || got.prevTick != 100 || got.prevPos.X != 0 || got.tick != 101 {
		t.Fatalf("held sample = %+v; want the previous sample at tick 100 kept", got)
	}
}

func TestThrowSnapshotStoresObserved(t *testing.T) {
	a := &agg{}
	const key = uint64(7)
	pos := r3.Vector{X: 1, Y: 2, Z: 3}
	strength := 0.5
	a.heldGrenades = map[uint64]heldGrenade{key: {
		tick: 100, eq: common.EqMolotov, pos: pos, yaw: 90, pitch: -10,
		air: true, crouch: true, strength: &strength,
	}}

	f := a.throwSnapshot(key, common.EqMolotov)
	if f == nil {
		t.Fatal("an observed snapshot gave no facts")
	}
	if f["snapType"] != int(common.EqMolotov) || f["throwType"] != int(common.EqMolotov) {
		t.Errorf("types = snap %v throw %v; want both %d", f["snapType"], f["throwType"], common.EqMolotov)
	}
	if f["throwStrengthRaw"] != 0.5 || f["crouch"] != true || f["jump"] != true {
		t.Errorf("facts = %v", f)
	}
	for _, derived := range []string{"strength", "speed", "dir"} {
		if _, has := f[derived]; has {
			t.Errorf("%s is an analysis value, not an import fact: %v", derived, f)
		}
	}
	if got := f["pos"].([]float64); got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Errorf("pos = %v", got)
	}
	if got := f["ang"].([]float64); got[0] != -10 || got[1] != 90 {
		t.Errorf("ang = %v; want [pitch yaw] = [-10 90]", got)
	}
	if f["snapTick"] != 100 {
		t.Errorf("snapTick = %v; want 100", f["snapTick"])
	}
	if _, has := f["prevTick"]; has {
		t.Errorf("prevTick present without a previous sample: %v", f)
	}

	// Age and type are not import's call: the snapshot is stored as observed, and
	// ThrowFacts pairs it with the throw.
	if f := a.throwSnapshot(key, common.EqIncendiary); f == nil || f["throwType"] != int(common.EqIncendiary) {
		t.Error("a different-type throw still stores the observed snapshot with its own type")
	}
	if a.throwSnapshot(99, common.EqMolotov) != nil {
		t.Error("an unknown thrower must give no facts")
	}
}

// TestThrowSnapshotCrouchFlag pins the posture the utility still's eye height reads: the throw
// row's detail_json carries crouch as true when the holder was ducked at the snapshot and as
// false (present, not omitted) when standing.
func TestThrowSnapshotCrouchFlag(t *testing.T) {
	cases := []struct {
		name   string
		crouch bool
	}{
		{"ducked", true},
		{"standing", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &agg{}
			const key = uint64(3)
			a.heldGrenades = map[uint64]heldGrenade{key: {
				tick: 200, eq: common.EqSmoke, pos: r3.Vector{Z: 5}, crouch: c.crouch,
			}}
			f := a.throwSnapshot(key, common.EqSmoke)
			got, has := f["crouch"]
			if !has {
				t.Fatalf("crouch absent from the throw facts: %v", f)
			}
			if got != c.crouch {
				t.Errorf("crouch = %v; want %v", got, c.crouch)
			}
		})
	}
}

func TestThrowFactsCarriesPreviousSample(t *testing.T) {
	a := &agg{}
	const key = uint64(1)
	a.noteHeldGrenade(key, heldGrenade{tick: 50, eq: common.EqHE, pos: r3.Vector{X: 0, Y: 0}})
	a.noteHeldGrenade(key, heldGrenade{tick: 51, eq: common.EqHE, pos: r3.Vector{X: 0, Y: 250}})
	f := a.throwSnapshot(key, common.EqHE)
	if f["prevTick"] != 50 || f["snapTick"] != 51 {
		t.Errorf("ticks = prev %v snap %v; want 50 and 51", f["prevTick"], f["snapTick"])
	}
	if got := f["prevPos"].([]float64); got[0] != 0 || got[1] != 0 {
		t.Errorf("prevPos = %v", got)
	}
	if _, has := f["throwStrengthRaw"]; has {
		t.Errorf("a strength-less sample must not carry one: %v", f)
	}
}

// TestThrowSnapshotEyeZ pins the eye height the throw row carries: the demo's pawn eye height as
// eyeZ when the demo records one, and no key at all when it records none (never a guessed value).
func TestThrowSnapshotEyeZ(t *testing.T) {
	cases := []struct {
		name string
		eyeZ float64
		want bool
	}{
		{"recorded", 46.5, true},
		{"unrecorded", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &agg{}
			const key = uint64(5)
			a.heldGrenades = map[uint64]heldGrenade{key: {
				tick: 300, eq: common.EqFlash, pos: r3.Vector{Z: 5}, eyeZ: c.eyeZ,
			}}
			f := a.throwSnapshot(key, common.EqFlash)
			got, has := f["eyeZ"]
			if has != c.want {
				t.Fatalf("eyeZ present = %v; want %v (facts %v)", has, c.want, f)
			}
			if c.want && got != c.eyeZ {
				t.Errorf("eyeZ = %v; want %v", got, c.eyeZ)
			}
		})
	}
}
