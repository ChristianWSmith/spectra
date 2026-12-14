package analytics

import (
	"fmt"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

func TestThrowStrengthBuckets(t *testing.T) {
	cases := []struct {
		v    float64
		want string
	}{
		{1, "left"},
		{1.5, "left"},
		{0, "right"},
		{-0.2, "right"},
		{0.5, "middle"},
		{0.46, "middle"},
		{0.999, "middle"},
		{0.001, "middle"},
	}
	for _, c := range cases {
		if got := throwStrength(c.v); got != c.want {
			t.Errorf("throwStrength(%v) = %q; want %q", c.v, got, c.want)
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
	p0 := []float64{100, 200, 0}
	p1 := []float64{103.5, 200, 5}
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
		{"too wide", 10, 10 + thresholds.ThrowVelMaxGapTicks + 1, 64},
		{"no tick rate", 10, 11, 0},
	} {
		if _, _, ok := displacementVelocity(p0, p1, c.t0, c.t1, c.rate); ok {
			t.Errorf("%s: want not ok", c.name)
		}
	}
}

func TestThrowFactsInterpretsRawValues(t *testing.T) {
	rows := []store.ThrowRaw{
		// A moving throw: 1 tick apart, 250 u/s to +Y at yaw 0 is "l".
		{Seq: 1, Tick: 51, DetailJSON: `{"thrower":"a","throwStrengthRaw":1,"crouch":false,"jump":false,` +
			`"pos":[0,250,0],"ang":[0,0],"snapTick":51,"snapType":3,"throwType":3,"prevTick":50,"prevPos":[0,0,0]}`},
		// A still throw: a sample with no origin movement, no direction, speed 0.
		{Seq: 2, Tick: 10, DetailJSON: `{"throwStrengthRaw":0.5,"pos":[1,2,3],"ang":[0,90],"snapTick":10,"snapType":3,"throwType":3,"prevTick":9,"prevPos":[1,2,3]}`},
		// A throw with no strength and no previous sample: every derived value absent.
		{Seq: 3, Tick: 10, DetailJSON: `{"pos":[1,2,3],"ang":[0,90],"snapTick":10,"snapType":3,"throwType":3}`},
		// A stale pair (gap over thresholds.ThrowVelMaxGapTicks): no speed, no direction.
		{Seq: 4, Tick: 30, DetailJSON: `{"throwStrengthRaw":0,"pos":[9,9,9],"ang":[0,0],"snapTick":30,"snapType":3,"throwType":3,"prevTick":10,"prevPos":[0,0,0]}`},
		{Seq: 5, Tick: 30, DetailJSON: ``},
	}
	got, err := ThrowFacts(rows, Config{TickRate: 64})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(rows) {
		t.Fatalf("got %d rows; want one per throw (%d)", len(got), len(rows))
	}
	if g := got[0]; g.Strength != "left" || g.Dir != "l" || g.Speed == nil || math.Abs(*g.Speed-250*64) > 1e-6 {
		t.Errorf("moving throw = %+v", g)
	}
	if g := got[1]; g.Strength != "middle" || g.Dir != "" || g.Speed == nil || *g.Speed != 0 {
		t.Errorf("still throw = %+v; want middle, no dir, speed 0", g)
	}
	if g := got[2]; g.Strength != "" || g.Dir != "" || g.Speed != nil {
		t.Errorf("sample-less throw = %+v; want all absent", g)
	}
	if g := got[3]; g.Strength != "right" || g.Speed != nil || g.Dir != "" {
		t.Errorf("stale throw = %+v; want right, no speed, no dir", g)
	}
	if g := got[4]; g.Strength != "" || g.Speed != nil {
		t.Errorf("empty payload = %+v; want no facts", g)
	}
	if _, err := ThrowFacts([]store.ThrowRaw{{Seq: 9, DetailJSON: `{"pos":`}}, Config{TickRate: 64}); err == nil {
		t.Error("a malformed payload must be an error")
	}
}

// The pairing: the thrower's last snapshot describes the throw only within
// thresholds.ThrowSnapMaxTicks before it and only when it is of the thrown grenade's type.
func TestThrowFactsPairsSnapshot(t *testing.T) {
	const snap = `"throwStrengthRaw":1,"pos":[0,0,0],"ang":[0,0],"snapTick":100,"snapType":%d,"throwType":%d`
	row := func(seq int64, tick int, snapType, throwType int) store.ThrowRaw {
		return store.ThrowRaw{Seq: seq, Tick: tick, DetailJSON: "{" + fmt.Sprintf(snap, snapType, throwType) + "}"}
	}
	rows := []store.ThrowRaw{
		row(1, 100, 3, 3), // same tick, same type: paired
		row(2, 100+thresholds.ThrowSnapMaxTicks, 3, 3),   // widest window: paired
		row(3, 100+thresholds.ThrowSnapMaxTicks+1, 3, 3), // one tick too late: not paired
		row(4, 99, 3, 3),  // snapshot after the throw: not paired
		row(5, 100, 3, 4), // another grenade type: not paired
	}
	got, err := ThrowFacts(rows, Config{TickRate: 64})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"left", "left", "", "", ""} {
		if got[i].Strength != want {
			t.Errorf("throw %d strength = %q; want %q", rows[i].Seq, got[i].Strength, want)
		}
	}
}
