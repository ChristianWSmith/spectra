package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// The pose tests below read what the replay stream stores (doorTimeline
// tracks — the raw pose runs, no rule applied); the state tests read the
// door state rule over the facts the import stores (doorrule.Derive, which
// analysis applies on read — the import itself applies no rule).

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

// doorGoneFixture is one door seen from tick 1000 to 1010 at origin, with
// round boundaries at 0 and 5000. present decides, per deletion check, which
// entity indices the stream still holds.
func doorGoneFixture(t *testing.T) (*doorTimeline, [3]float64) {
	t.Helper()
	var d doorTimeline
	origin := [3]float64{10, 0, 0}
	for tick := 1000; tick <= 1010; tick++ {
		d.beginFrame(tick)
		d.observe(tick, 5, "prop_door_rotating", origin, 0, 0)
	}
	return &d, origin
}

// TestDoorTimelineDestroyedUntilParseEnd pins a mid-round deletion with no
// door standing at the origin again: the door is destroyed from the frame it
// went missing to the parse's last tick.
func TestDoorTimelineDestroyedUntilParseEnd(t *testing.T) {
	d, _ := doorGoneFixture(t)
	d.beginFrame(1200)
	d.dropAbsent(func(int) bool { return false })
	d.beginFrame(1500)
	got := doorrule.Derive(d.facts([]int{0}, []int{5000}))[0].Gone
	want := []encounter.DoorSpan{{Start: 1200, End: 1501}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("gone = %+v, want %+v", got, want)
	}
}

// TestDoorTimelineRespawnEndsDestroyed pins that a door standing at its origin
// again ends the destroyed span on that tick (the span is [1200, 1300)).
func TestDoorTimelineRespawnEndsDestroyed(t *testing.T) {
	d, origin := doorGoneFixture(t)
	d.beginFrame(1200)
	d.dropAbsent(func(int) bool { return false })
	d.beginFrame(1300)
	d.observe(1300, 7, "prop_door_rotating", origin, 0, 0)
	d.beginFrame(1400)
	d.observe(1400, 7, "prop_door_rotating", origin, 0, 0)
	got := doorrule.Derive(d.facts([]int{0}, []int{5000}))[0].Gone
	if len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1200, End: 1300}) {
		t.Fatalf("gone = %+v, want [1200,1300)", got)
	}
}

// TestDoorTimelineRoundBoundaryChurnDropped pins what is NOT a destruction:
// the deletions at a round restart (every door is recreated there), and the
// teardown of several doors at a round end. A lone deletion just after a round
// end is one door going and stays; its span ends at the next round start.
func TestDoorTimelineRoundBoundaryChurnDropped(t *testing.T) {
	d, _ := doorGoneFixture(t)
	d.beginFrame(5010)
	d.dropAbsent(func(int) bool { return false })
	d.beginFrame(5050)
	if got := doorrule.Derive(d.facts([]int{5000}, nil))[0].Gone; len(got) != 0 {
		t.Fatalf("restart churn kept as destruction: %+v", got)
	}

	// Two doors go together at a round end: teardown, not destruction.
	var e doorTimeline
	a := [3]float64{10, 0, 0}
	b := [3]float64{500, 0, 0}
	for tick := 1000; tick <= 1010; tick++ {
		e.beginFrame(tick)
		e.observe(tick, 5, "prop_door_rotating", a, 0, 0)
		e.observe(tick, 6, "prop_door_rotating", b, 0, 0)
	}
	e.beginFrame(1012)
	e.dropAbsent(func(int) bool { return false })
	e.beginFrame(3000)
	for i, tr := range doorrule.Derive(e.facts(nil, []int{1005})) {
		if len(tr.Gone) != 0 {
			t.Fatalf("door %d: teardown kept as destruction: %+v", i, tr.Gone)
		}
	}

	// A lone deletion after a round end stays, cut at the next round start.
	var f doorTimeline
	f.beginFrame(1000)
	f.observe(1000, 5, "prop_door_rotating", a, 0, 0)
	f.beginFrame(1200)
	f.dropAbsent(func(int) bool { return false })
	f.beginFrame(9000)
	got := doorrule.Derive(f.facts([]int{1400}, []int{1100}))[0].Gone
	if len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1200, End: 1400}) {
		t.Fatalf("gone = %+v, want the span cut at the next round start [1200,1400)", got)
	}
}

// doorDamageFixture: one door (index 5) created at tick 1000 with model m0,
// observed each tick to 1010; model() gets the handle each tick.
func doorDamageFixture(t *testing.T, m0 uint64) (*doorTimeline, [3]float64) {
	t.Helper()
	var d doorTimeline
	origin := [3]float64{10, 0, 0}
	for tick := 1000; tick <= 1010; tick++ {
		d.beginFrame(tick)
		d.observe(tick, 5, "prop_door_rotating", origin, 0, 0)
		d.model(5, m0, tick)
	}
	return &d, origin
}

// TestDoorTimelineDamageSpanEndsAtDeletion pins the damaged span: it opens on
// the first handle that differs from the creation handle, stays open through
// later changes, and ends where the entity is deleted.
func TestDoorTimelineDamageSpanEndsAtDeletion(t *testing.T) {
	d, _ := doorDamageFixture(t, 100)
	d.beginFrame(1020)
	d.observe(1020, 5, "prop_door_rotating", [3]float64{10, 0, 0}, 0, 0)
	d.model(5, 200, 1020)
	d.beginFrame(1030)
	d.observe(1030, 5, "prop_door_rotating", [3]float64{10, 0, 0}, 0, 0)
	d.model(5, 300, 1030)
	d.beginFrame(1050)
	d.dropAbsent(func(int) bool { return false })
	d.beginFrame(9000)
	got := doorrule.Derive(d.facts([]int{}, []int{}))[0].Damaged
	if len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1020, End: 1050}) {
		t.Fatalf("damaged = %+v, want [1020,1050)", got)
	}
}

// TestDoorTimelineDamageReturnsToBaseline: a handle back at the creation handle
// ends the span on that tick.
func TestDoorTimelineDamageReturnsToBaseline(t *testing.T) {
	d, origin := doorDamageFixture(t, 100)
	d.beginFrame(1020)
	d.observe(1020, 5, "prop_door_rotating", origin, 0, 0)
	d.model(5, 200, 1020)
	d.beginFrame(1030)
	d.observe(1030, 5, "prop_door_rotating", origin, 0, 0)
	d.model(5, 100, 1030)
	got := doorrule.Derive(d.facts(nil, nil))[0].Damaged
	if len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1020, End: 1030}) {
		t.Fatalf("damaged = %+v, want [1020,1030)", got)
	}
}

// TestDoorTimelineDamageBaselinePerGeneration pins the baseline: a respawned
// entity's first handle is its creation handle, so a door first seen already
// carrying another handle reads intact, and the old generation's damage ends at
// the respawn's first sight.
func TestDoorTimelineDamageBaselinePerGeneration(t *testing.T) {
	d, origin := doorDamageFixture(t, 100)
	d.beginFrame(1020)
	d.observe(1020, 5, "prop_door_rotating", origin, 0, 0)
	d.model(5, 200, 1020)
	d.beginFrame(1030)
	d.dropAbsent(func(int) bool { return false })
	d.beginFrame(1040)
	d.observe(1040, 9, "prop_door_rotating", origin, 0, 0)
	d.model(9, 200, 1040) // new generation, first seen with handle 200: its baseline
	d.beginFrame(1050)
	d.observe(1050, 9, "prop_door_rotating", origin, 0, 0)
	d.model(9, 200, 1050)
	got := doorrule.Derive(d.facts(nil, nil))[0].Damaged
	if len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1020, End: 1030}) {
		t.Fatalf("damaged = %+v, want only the first generation's [1020,1030)", got)
	}
}

// TestDoorTimelineDamageClampsAtRoundStart: damage still open at a round start
// ends there (the doors are recreated); a round end alone does not end it.
func TestDoorTimelineDamageClampsAtRoundStart(t *testing.T) {
	d, origin := doorDamageFixture(t, 100)
	d.beginFrame(1020)
	d.observe(1020, 5, "prop_door_rotating", origin, 0, 0)
	d.model(5, 200, 1020)
	d.beginFrame(3000)
	d.observe(3000, 5, "prop_door_rotating", origin, 0, 0)
	d.model(5, 200, 3000)
	if got := doorrule.Derive(d.facts(nil, []int{1500}))[0].Damaged; len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1020, End: 3001}) {
		t.Fatalf("round end must not end damage; got %+v", got)
	}
	if got := doorrule.Derive(d.facts([]int{1400}, nil))[0].Damaged; len(got) != 1 || got[0] != (encounter.DoorSpan{Start: 1020, End: 1400}) {
		t.Fatalf("round start must end damage at 1400; got %+v", got)
	}
}
