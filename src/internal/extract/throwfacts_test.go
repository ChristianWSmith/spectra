package extract

import (
	"math"
	"testing"

	"github.com/golang/geo/r3"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

func TestThrowStrength(t *testing.T) {
	cases := []struct {
		v    float64
		want string
		ok   bool
	}{
		{1, "left", true},
		{0, "right", true},
		{0.5, "middle", true},
		{0.46, "middle", true},
		{0.999, "middle", true},
		{0.001, "middle", true},
		{math.NaN(), "", false},
	}
	for _, c := range cases {
		got, ok := throwStrength(c.v)
		if got != c.want || ok != c.ok {
			t.Errorf("throwStrength(%v) = %q,%v; want %q,%v", c.v, got, ok, c.want, c.ok)
		}
	}
}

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

// yaw 0 faces +X, so left is +Y: a +Y velocity at yaw 0 is "l".
func TestThrowDirection(t *testing.T) {
	cases := []struct {
		name   string
		yaw    float64
		vx, vy float64
		want   string
		ok     bool
	}{
		{"still has no direction", 0, 0, 0, "", false},
		{"forward at yaw 0", 0, 100, 0, "f", true},
		{"left is +Y at yaw 0", 0, 0, 100, "l", true},
		{"back", 0, -100, 0, "b", true},
		{"right", 0, 0, -100, "r", true},
		{"forward-left", 0, 100, 100, "fl", true},
		{"back-right", 0, -100, -100, "br", true},
		{"back-left", 0, -100, 100, "bl", true},
		{"forward-right", 0, 100, -100, "fr", true},
		{"yaw 90 faces +Y so forward is +Y", 90, 0, 100, "f", true},
		{"yaw 90 left is -X", 90, -100, 0, "l", true},
		{"yaw wraps: -180 faces -X", -180, -100, 0, "f", true},
		{"yaw 180 equals -180", 180, -100, 0, "f", true},
		{"yaw 359 is yaw -1", 359, 100, 0, "f", true},
		{"+X at yaw -170 is behind", -170, 100, 0, "b", true},
		{"a 10 degree turn off forward is still f", 350, 100, -17.36, "f", true},
		{"45 degrees right of yaw -10 is fr", 350, 57.36, -81.92, "fr", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := throwDirection(c.yaw, c.vx, c.vy)
			if got != c.want || ok != c.ok {
				t.Errorf("throwDirection(%v, %v, %v) = %q,%v; want %q,%v", c.yaw, c.vx, c.vy, got, ok, c.want, c.ok)
			}
		})
	}
}

func TestDisplacementVelocity(t *testing.T) {
	p0 := r3.Vector{X: 100, Y: 200, Z: 0}
	p1 := r3.Vector{X: 103.5, Y: 200, Z: 5}
	vx, vy, ok := displacementVelocity(p0, p1, 10, 11, 64)
	if !ok || math.Abs(vx-224) > 1e-9 || vy != 0 {
		t.Errorf("one-tick displacement = %v,%v,%v; want 224,0,true", vx, vy, ok)
	}
	// Two ticks apart halves the rate for the same displacement.
	vx, _, ok = displacementVelocity(p0, p1, 10, 12, 64)
	if !ok || math.Abs(vx-112) > 1e-9 {
		t.Errorf("two-tick displacement vx = %v,%v; want 112", vx, ok)
	}
	// A standing player's origin does not move: exactly 0.
	if vx, vy, ok := displacementVelocity(p0, p0, 10, 11, 64); !ok || vx != 0 || vy != 0 {
		t.Errorf("standing = %v,%v,%v; want exact 0,0,true", vx, vy, ok)
	}
	for _, c := range []struct {
		name   string
		t0, t1 int
		rate   float64
	}{
		{"same tick", 10, 10, 64},
		{"backwards", 11, 10, 64},
		{"too wide", 10, 10 + throwVelMaxGap + 1, 64},
		{"no tick rate", 10, 11, 0},
	} {
		if _, _, ok := displacementVelocity(p0, p1, c.t0, c.t1, c.rate); ok {
			t.Errorf("%s: want not ok", c.name)
		}
	}
}

func TestNoteHeldGrenadeDifferencesOrigin(t *testing.T) {
	a := &agg{}
	const key = uint64(7)
	a.noteHeldGrenade(key, heldGrenade{tick: 100, eq: common.EqSmoke, pos: r3.Vector{X: 0}}, 64)
	a.noteHeldGrenade(key, heldGrenade{tick: 101, eq: common.EqSmoke, pos: r3.Vector{X: 2}}, 64)
	got := a.heldGrenades[key]
	if !got.hasVel || math.Abs(got.vx-128) > 1e-9 {
		t.Fatalf("differenced vx = %v (hasVel %v); want 128", got.vx, got.hasVel)
	}
	// A snapshot after a gap wider than throwVelMaxGap has no velocity.
	a.noteHeldGrenade(key, heldGrenade{tick: 101 + throwVelMaxGap + 5, eq: common.EqSmoke}, 64)
	if a.heldGrenades[key].hasVel {
		t.Error("a stale pair must not produce a velocity")
	}
}

func TestThrowFactsGate(t *testing.T) {
	a := &agg{}
	const key = uint64(7)
	pos := r3.Vector{X: 1, Y: 2, Z: 3}
	a.heldGrenades = map[uint64]heldGrenade{key: {
		tick: 100, eq: common.EqMolotov, pos: pos, yaw: 90, pitch: -10,
		air: true, crouch: true, strength: "middle", vx: 0, vy: 0, hasVel: true,
	}}

	f := a.throwFacts(key, 101, common.EqMolotov)
	if f == nil {
		t.Fatal("recent same-type snapshot gave no facts")
	}
	if f["strength"] != "middle" || f["crouch"] != true || f["jump"] != true {
		t.Errorf("facts = %v", f)
	}
	if f["speed"] != 0.0 {
		t.Errorf("speed = %v; want 0", f["speed"])
	}
	if _, has := f["dir"]; has {
		t.Errorf("dir present for a still throw: %v", f)
	}
	if got := f["pos"].([]float64); got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Errorf("pos = %v", got)
	}
	if got := f["ang"].([]float64); got[0] != -10 || got[1] != 90 {
		t.Errorf("ang = %v; want [pitch yaw] = [-10 90]", got)
	}

	if a.throwFacts(key, 100+throwFactMaxAge+1, common.EqMolotov) != nil {
		t.Error("a stale snapshot must give no facts")
	}
	if a.throwFacts(key, 101, common.EqIncendiary) != nil {
		t.Error("a different grenade type must give no facts")
	}
	if a.throwFacts(99, 101, common.EqMolotov) != nil {
		t.Error("an unknown thrower must give no facts")
	}
}

func TestThrowFactsMovingThrow(t *testing.T) {
	a := &agg{}
	a.heldGrenades = map[uint64]heldGrenade{1: {
		tick: 50, eq: common.EqHE, yaw: 0, vx: 0, vy: 250, hasVel: true, strength: "left",
	}}
	f := a.throwFacts(1, 50, common.EqHE)
	if f["dir"] != "l" || f["speed"] != 250.0 || f["strength"] != "left" {
		t.Errorf("moving throw facts = %v", f)
	}
}
