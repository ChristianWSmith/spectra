package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// TestDoorTimelineRunsAreFrameContiguous pins how the timeline records a
// door: one run per continuous stretch of frames with the same state and
// pose, a new run on a pose change, and NO run bridging a frame the door was
// absent from — the gap is what lets the occluder fall back to the closed
// default instead of trusting a stale pose.
func TestDoorTimelineRunsAreFrameContiguous(t *testing.T) {
	var d doorTimeline
	origin := [3]float64{10, 0, 0}
	d.beginFrame(100)
	d.observe(100, 5, "prop_door_rotating", origin, 0, 0)
	d.beginFrame(101) // same state and pose: the run extends
	d.observe(101, 5, "prop_door_rotating", origin, 0, 0)
	d.beginFrame(102) // the swing starts: a pose change opens a new run
	d.observe(102, 5, "prop_door_rotating", origin, 1, 3.125)
	d.beginFrame(103) // the demo transmits every tick of a swing: one run each
	d.observe(103, 5, "prop_door_rotating", origin, 1, 6.25)
	d.beginFrame(104)
	d.observe(104, 5, "prop_door_rotating", origin, 2, 90)
	d.beginFrame(105) // the door leaves the PVS: nothing observed
	d.beginFrame(106) // ...and comes back under a NEW entity index
	d.observe(106, 9, "prop_door_rotating", origin, 2, 90)

	tracks := d.tracks()
	if len(tracks) != 1 {
		t.Fatalf("tracks = %d, want 1 physical door", len(tracks))
	}
	want := []encounter.DoorRun{
		{Start: 100, End: 101, State: 0, Yaw: 0},
		{Start: 102, End: 102, State: 1, Yaw: 3.125},
		{Start: 103, End: 103, State: 1, Yaw: 6.25},
		{Start: 104, End: 104, State: 2, Yaw: 90},
		{Start: 106, End: 106, State: 2, Yaw: 90},
	}
	got := tracks[0].Runs
	if len(got) != len(want) {
		t.Fatalf("runs = %d (%+v), want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("run %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// Frame 105 has no run: the occluder's pose lookup there is unknown and
	// falls back to the closed lump pose (encounter.DoorGeometry.Occluder).
	for _, r := range got {
		if r.Start <= 105 && r.End >= 105 {
			t.Errorf("run %+v covers the frame the door was absent from", r)
		}
	}
	if tracks[0].Class != "prop_door_rotating" || tracks[0].Origin != origin {
		t.Errorf("track key = %q/%v, want prop_door_rotating/%v", tracks[0].Class, tracks[0].Origin, origin)
	}
}

// TestDoorTimelineKeysSurviveRecycledIndices: the demo re-sees one physical
// door under new entity indices, and one index can carry a different door —
// the timeline must stay keyed by classname + origin so neither case splits
// or merges doors wrongly.
func TestDoorTimelineKeysSurviveRecycledIndices(t *testing.T) {
	var d doorTimeline
	doorA := [3]float64{10, 0, 0}
	doorB := [3]float64{500, 0, 0}

	d.beginFrame(1)
	d.observe(1, 5, "prop_door_rotating", doorA, 0, 0)
	d.beginFrame(2)
	d.observe(2, 5, "prop_door_rotating", doorA, 0, 0) // index 5, door A
	d.beginFrame(3)
	// Index 5 now carries door B (recycled), while door A reappears as 9.
	d.observe(3, 5, "prop_door_rotating", doorB, 0, 0)
	d.observe(3, 9, "prop_door_rotating", doorA, 0, 0)
	d.beginFrame(4)
	d.observe(4, 9, "prop_door_rotating", doorA, 0, 0)

	tracks := d.tracks()
	if len(tracks) != 2 {
		t.Fatalf("tracks = %d, want 2 physical doors", len(tracks))
	}
	// First-sight order: door A first, door B second — each with its own
	// runs, the index change folded into them.
	if tracks[0].Origin != doorA || tracks[1].Origin != doorB {
		t.Fatalf("track origins = %v, %v; want %v, %v", tracks[0].Origin, tracks[1].Origin, doorA, doorB)
	}
	if got, want := tracks[0].Runs, []encounter.DoorRun{
		{Start: 1, End: 2, State: 0, Yaw: 0},
		{Start: 3, End: 4, State: 0, Yaw: 0},
	}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("door A runs = %+v, want %+v", got, want)
	}
	if got, want := tracks[1].Runs, []encounter.DoorRun{{Start: 3, End: 3, State: 0, Yaw: 0}}; len(got) != 1 || got[0] != want[0] {
		t.Errorf("door B runs = %+v, want %+v", got, want)
	}
	// Door A's run 1 ends at frame 2 and the next begins at frame 3: the
	// index change never fabricates an observation for a frame in between.
	if tracks[0].Runs[0].End != 2 || tracks[0].Runs[1].Start != 3 {
		t.Errorf("door A's index change left a hole: %+v", tracks[0].Runs)
	}
}

// TestDoorTimelineOriginSeparatesSameClassDoors: two doors of one class that
// sit further apart than the matching tolerance stay two tracks, and origins
// within it fold into one.
func TestDoorTimelineOriginSeparatesSameClassDoors(t *testing.T) {
	var d doorTimeline
	d.beginFrame(1)
	d.observe(1, 5, "prop_door_rotating", [3]float64{0, 0, 0}, 0, 0)
	d.observe(1, 6, "prop_door_rotating", [3]float64{0, 0.5, 0}, 0, 0) // the same door
	d.observe(1, 7, "prop_door_rotating", [3]float64{400, 0, 0}, 0, 0)
	tracks := d.tracks()
	if len(tracks) != 2 {
		t.Fatalf("tracks = %d, want 2 (a 0.5-unit offset folds, a 400-unit one does not)", len(tracks))
	}
	if len(tracks[0].Runs) != 2 {
		t.Errorf("the folded door has %d runs, want 2 observations", len(tracks[0].Runs))
	}
}

// TestDoorServerClassNormalization: the demo's server class names must land
// on the entity-lump classname form the artifact stores, so the two sides of
// a match agree.
func TestDoorServerClassNormalization(t *testing.T) {
	cases := map[string]string{
		"CPropDoorRotating": "prop_door_rotating",
		"CFuncDoorRotating": "func_door_rotating",
		"CFuncDoor":         "func_door",
		// Idempotent on an already-lump name (the artifact's own side).
		"prop_door_rotating": "prop_door_rotating",
		"func_door":          "func_door",
	}
	for in, want := range cases {
		if got := doorServerClass(in); got != want {
			t.Errorf("doorServerClass(%q) = %q, want %q", in, got, want)
		}
	}
}
