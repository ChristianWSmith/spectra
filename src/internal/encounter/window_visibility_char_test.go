package encounter

import "testing"

// Characterization tests (smoke-flag wave): pin the CURRENT window behavior —
// visibility is purely geometric, evaluated per frame tick — so the smoke flag
// change is measured against it, not assumed. The window SPANS are not
// altered by this wave: smoke only stamps a per-sample flag (smoke.go).

// TestCharGeometryBlocksSeed: a shot whose sightline is blocked by the
// geometric occluder at the seed tick never seeds (Stats.NoLineOfSight),
// and no window is built. This is the line the smoke flag does NOT move —
// geometric + door occlusion remains the window builder's only visibility rule.
func TestCharGeometryBlocksSeed(t *testing.T) {
	frames := []Frame{
		{Tick: 100, Players: map[uint64]Pos{1: {X: 0, Y: 0, Side: "ct", Eye: 64}, 2: {X: 500, Y: 0, Side: "t", Eye: 64}}},
		{Tick: 101, Players: map[uint64]Pos{1: {X: 0, Y: 0, Side: "ct", Eye: 64}, 2: {X: 500, Y: 0, Side: "t", Eye: 64}}},
	}
	blocked := func(tick int, a, b [3]float64) bool { return true }
	encs, st := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}},
		map[int]Range{1: {Start: 0, End: 200}}, blocked, 0, DefaultSampler())
	if st.Seeds != 0 || st.NoLineOfSight != 1 || len(encs) != 0 {
		t.Fatalf("seeds = %d, no-LOS = %d, encounters = %d; want 0, 1, 0", st.Seeds, st.NoLineOfSight, len(encs))
	}
	wins, _ := BuildWindows(frames, encs)
	if len(wins) != 0 {
		t.Errorf("windows = %d, want 0 (a blocked seed builds none)", len(wins))
	}
}

// TestCharWindowStopsAtFirstBlockedFrame: walking backward/forward from the
// seed, the window ENDS at the last frame whose sightline was clear — the
// first blocked frame is not included. The occluder is asked with each
// FRAME's tick (the doors.go contract: the leaf sits at the pose the demo
// transmitted at that tick), so a tick-varying occluder truncates exactly at
// its boundary.
func TestCharWindowStopsAtFirstBlockedFrame(t *testing.T) {
	// Ticks 100..110. Occluder blocks only at tick 103 (door closing there).
	var asked []int
	occ := func(tick int, a, b [3]float64) bool {
		asked = append(asked, tick)
		return tick == 103
	}
	var frames []Frame
	for tk := 100; tk <= 110; tk++ {
		frames = append(frames, Frame{Tick: tk, Players: map[uint64]Pos{
			1: {X: 0, Y: 0, Side: "ct", Eye: 64}, 2: {X: 500, Y: 0, Side: "t", Eye: 64},
		}})
	}
	encs, st := Build(frames, []Shot{{Round: 1, Tick: 107, Shooter: 1}},
		map[int]Range{1: {Start: 0, End: 200}}, occ, 0, DefaultSampler())
	if st.Seeds != 1 || len(encs) != 1 {
		t.Fatalf("seeds = %d, encounters = %d, want 1, 1", st.Seeds, len(encs))
	}
	e := encs[0]
	// Backward walk: 107 → 104 clear, blocked at 103 stops it.
	if e.Start != 104 {
		t.Errorf("start = %d, want 104 (blocked frame 103 stops the walk)", e.Start)
	}
	if e.End != 110 {
		t.Errorf("end = %d, want 110", e.End)
	}
	// Every occluder query carried its frame's tick — the door pose gate's
	// contract at the build path.
	for _, tk := range asked {
		if tk < 100 || tk > 110 {
			t.Errorf("occluder asked at tick %d, outside the frame span", tk)
		}
	}
}
