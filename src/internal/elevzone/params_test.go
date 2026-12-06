package elevzone

// The meshlab parameter surface (Params): every default resolves to the
// frozen gameplay constant (mechanical pin), a JSON round-trip through
// the dev tool's preset files preserves it, an explicit DefaultParams run
// is byte-identical to the nil-Params production run, and the spawn gate
// (the owner rule: reachability rooted at CT+T spawns) changes which
// seeds are BFS roots — and nothing else.

import (
	"encoding/json"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestDefaultParamsMatchFrozenConstants pins every Params field to the
// documented constant it knobs. If a default drifts from its constant,
// production Analyze (nil Params) would silently diverge from the rule
// text the constants carry.
func TestDefaultParamsMatchFrozenConstants(t *testing.T) {
	p := DefaultParams()
	for _, c := range []struct {
		name string
		got  float64
		want float64
	}{
		{"player_width", p.PlayerWidth, PlayerWidth},
		{"crouch_height", p.CrouchHeight, CrouchHeight},
		{"step_height", p.StepHeight, StepHeight},
		{"walk_step", p.WalkStep, WalkStep},
		{"walkable_normal_z", p.WalkableNormalZ, WalkableNormalZ},
		{"jump_dist", p.JumpDist, JumpDist},
		{"jump_rise", p.JumpRise, JumpRise},
		{"normal_jump_rise", p.NormalJumpRise, NormalJumpRise},
		{"stationary_jump_horiz", p.StationaryJumpHoriz, StationaryJumpHoriz},
		{"jump_sample_step", p.JumpSampleStep, JumpSampleStep},
		{"seed_snap", p.SeedSnap, SeedSnap},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want the frozen constant %v", c.name, c.got, c.want)
		}
	}
	if p.EnvelopeOff || p.SpawnGate || p.LadderMode != 0 || p.FallMaxDepth != 0 {
		t.Errorf("non-default options in DefaultParams: %+v", p)
	}
}

// TestParamsPresetJSONRoundTrip: the dev tool persists Params as a preset
// file and posts it back — marshal(DefaultParams()) → unmarshal → normalize
// must be the same params (a preset load never changes the run).
func TestParamsPresetJSONRoundTrip(t *testing.T) {
	raw, err := json.Marshal(DefaultParams())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Params
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got := back.normalized()
	want := DefaultParams()
	if got != want {
		t.Errorf("round trip changed params:\n got %+v\nwant %+v", got, want)
	}
	// A non-default preset survives too.
	tuned := DefaultParams()
	tuned.StepHeight = 24
	tuned.SpawnGate = true
	raw, _ = json.Marshal(tuned)
	var back2 Params
	_ = json.Unmarshal(raw, &back2)
	if got := back2.normalized(); got != tuned {
		t.Errorf("tuned round trip: got %+v, want %+v", got, tuned)
	}
}

// twoFloors returns two DISJOINT floors (gap 256 > JumpDist 250, so no
// jump/fall edge can ever bridge them) with one seed on each — the
// spawn-gate fixture: reachability of the far floor is exactly "did its
// own seed root the BFS".
func twoFloorsShifted() Input {
	far := floorQuad(256, 0)
	for i := range far.Vertices {
		far.Vertices[i][0] += 512
		far.Vertices[i][1] += 512
	}
	far.Min[0] += 512
	far.Max[0] += 512
	far.Min[1] += 512
	far.Max[1] += 512
	return Input{
		Meshes: []source2.Mesh{floorQuad(256, 0), far},
		Seeds: []Seed{
			{Label: "spawn-ct", X: 8, Y: 8},
			{Label: "site-a", X: 520, Y: 520},
		},
	}
}

// TestSpawnGateRootsOnlyAtSpawns: with the gate off (production), the
// site seed roots the far floor; with it on, the far floor is occupied
// but unreachable — occupancy ≠ reachability, and the site's seed outcome
// reports Gated instead of snapping.
func TestSpawnGateRootsOnlyAtSpawns(t *testing.T) {
	in := twoFloorsShifted()
	ungated, err := Analyze(in)
	if err != nil {
		t.Fatalf("Analyze (ungated): %v", err)
	}
	occU, reachU := ungated.ReachStats()
	if occU != reachU {
		t.Fatalf("ungated: %d occupied but only %d reachable — disjoint floors must both be rooted", occU, reachU)
	}

	gated := twoFloorsShifted()
	on := true
	gated.Params = &Params{SpawnGate: on}
	a, err := Analyze(gated)
	if err != nil {
		t.Fatalf("Analyze (gated): %v", err)
	}
	occ, reach := a.ReachStats()
	if occ != occU {
		t.Fatalf("gate changed occupancy: %d vs %d (the gate roots BFS, it never deletes surfaces)", occ, occU)
	}
	if reach >= occ {
		t.Fatalf("gated: far floor stayed reachable (occ=%d, reach=%d)", occ, reach)
	}
	// The spawn seed is still a root; the site seed reports gated.
	for _, s := range a.Seeds {
		switch s.Label {
		case "spawn-ct":
			if !s.Snapped || s.Gated {
				t.Errorf("spawn-ct: snapped=%v gated=%v, want rooted", s.Snapped, s.Gated)
			}
		case "site-a":
			if !s.Gated || s.Snapped {
				t.Errorf("site-a: gated=%v snapped=%v, want gated without a BFS start", s.Gated, s.Snapped)
			}
		}
	}
}

// TestExplicitDefaultParamsMatchesNilProductionRun: the byte-identical
// pin for the params refactor — nil Params and an explicit preset of the
// defaults produce identical stage-1..4 output (layers report + boxes,
// marshalled).
func TestExplicitDefaultParamsMatchesNilProductionRun(t *testing.T) {
	in := twoFloorsShifted()
	in.Seeds = append(in.Seeds, Seed{Label: "site-b", X: 520, Y: 520})
	a1, err := Analyze(in)
	if err != nil {
		t.Fatalf("Analyze(nil params): %v", err)
	}
	def := DefaultParams()
	in2 := in
	in2.Params = &def
	a2, err := Analyze(in2)
	if err != nil {
		t.Fatalf("Analyze(default params): %v", err)
	}
	c1, b1 := a1.Ambiguity(DefaultGap, nil)
	c2, b2 := a2.Ambiguity(DefaultGap, nil)
	j1, err := json.Marshal(a1.Layers("pin", DefaultGap, c1, b1))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	j2, err := json.Marshal(a2.Layers("pin", DefaultGap, c2, b2))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(j1) != string(j2) {
		t.Fatalf("explicit default params changed production output (%d vs %d bytes)", len(j1), len(j2))
	}
}
