package encounter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The door occluder's contract, on synthetic geometry: a leaf hinged at the
// origin, closed along +X (X 0..64, Y ±2, Z 0..80), so a query can be chosen
// that the pose itself decides.

// leafMesh is the closed-pose door leaf: a thin slab from the hinge outward.
func leafMesh() source2.Mesh {
	v := []source2.Vec3{
		{0, -2, 0}, {64, -2, 0}, {64, 2, 0}, {0, 2, 0},
		{0, -2, 80}, {64, -2, 80}, {64, 2, 80}, {0, 2, 80},
	}
	var tris []source2.Triangle
	quad := func(a, b, c, d int32) {
		tris = append(tris, source2.Triangle{a, b, c}, source2.Triangle{a, c, d})
	}
	quad(0, 1, 2, 3) // bottom
	quad(4, 7, 6, 5) // top
	quad(0, 4, 5, 1) // y = -2
	quad(3, 2, 6, 7) // y = +2
	quad(0, 3, 7, 4) // x = 0 (the hinge edge)
	quad(1, 5, 6, 2) // x = 64 (the latch edge)
	m := source2.Mesh{Vertices: v, Triangles: tris}
	m.Min, m.Max = source2.Vec3{0, -2, 0}, source2.Vec3{64, 2, 80}
	return m
}

// writeDoorFile writes doors to a temp artifact and returns its path.
func writeDoorFile(t *testing.T, doors ...source2.DoorGeom) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.doors")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := source2.WriteDoors(f, doors); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// closedDoor is the test door: closed yaw 0, hinge at origin — the leaf
// mesh translated into map space the way placement does.
func closedDoor(class string, origin [3]float64) source2.DoorGeom {
	m := leafMesh()
	for i, v := range m.Vertices {
		m.Vertices[i] = source2.Vec3{
			float32(float64(v[0]) + origin[0]),
			float32(float64(v[1]) + origin[1]),
			float32(float64(v[2]) + origin[2]),
		}
	}
	m.Min = source2.Vec3{float32(origin[0]), float32(origin[1] - 2), float32(origin[2])}
	m.Max = source2.Vec3{float32(origin[0] + 64), float32(origin[1] + 2), float32(origin[2] + 80)}
	return source2.DoorGeom{
		Class: class, Model: "models/test/door.vmdl",
		Origin: origin, Angles: [3]float64{0, 0, 0},
		Meshes: []source2.Mesh{m},
	}
}

// acrossCrosses the closed leaf: from -Y to +Y through the leaf's middle.
var acrossCrosses = [3]float64{32, -100, 40}
var acrossBeyond = [3]float64{32, 100, 40}

// diagonalCrosses misses the closed leaf and the fully open one, but crosses
// the leaf swung to 45° — the ray only a mid-swing pose can decide.
var diagonalNear = [3]float64{5, 85, 40}
var diagonalFar = [3]float64{85, 5, 40}

// TestDoorOccluderPoseAtTick is the pose-gating contract:
//   - no timeline at a tick (PVS-absent, never seen) ⇒ closed, blocks;
//   - a run at yaw 90 ⇒ the leaf swung away, the ray passes;
//   - a run at a mid-swing yaw ⇒ the leaf is where the demo said, and the
//     ray the closed pose lets through is blocked;
//   - a run that ended ⇒ back to the closed default.
func TestDoorOccluderPoseAtTick(t *testing.T) {
	path := writeDoorFile(t, closedDoor("prop_door_rotating", [3]float64{0, 0, 0}))
	geom, err := LoadDoorGeometry(path)
	if err != nil {
		t.Fatalf("LoadDoorGeometry: %v", err)
	}
	// One door, one timeline: yaw is absolute, the door's closed yaw is 0,
	// so delta = yaw.
	tracks := []DoorTrack{{
		Class: "prop_door_rotating", Origin: [3]float64{0, 0, 0},
		Runs: []DoorRun{
			{Start: 100, End: 100, State: 0, Yaw: 0},
			{Start: 101, End: 118, State: 1, Yaw: 45}, // mid-swing sample
			{Start: 119, End: 200, State: 2, Yaw: 90}, // open
			{Start: 300, End: 300, State: 3, Yaw: 45}, // closing again
		},
	}}
	occ := geom.Occluder(tracks)
	if occ == nil {
		t.Fatal("no occluder for a map with doors")
	}

	cases := []struct {
		name      string
		tick      int
		a, b      [3]float64
		wantBlock bool
	}{
		{"closed door blocks the crossing ray", 100, acrossCrosses, acrossBeyond, true},
		{"open door lets the crossing ray through", 150, acrossCrosses, acrossBeyond, false},
		{"PVS-absent tick falls back to closed", 250, acrossCrosses, acrossBeyond, true},
		{"tick before the first observation falls back to closed", 50, acrossCrosses, acrossBeyond, true},
		{"closed leaf clears the diagonal ray", 100, diagonalNear, diagonalFar, false},
		{"open leaf clears the diagonal ray", 150, diagonalNear, diagonalFar, false},
		{"mid-swing leaf crosses the diagonal ray", 110, diagonalNear, diagonalFar, true},
		{"closing leaf crosses the diagonal ray again", 300, diagonalNear, diagonalFar, true},
		{"mid-swing leaf still blocks the crossing ray", 110, acrossCrosses, acrossBeyond, true},
	}
	for _, c := range cases {
		if got := occ(c.tick, c.a, c.b); got != c.wantBlock {
			t.Errorf("%s (tick %d): blocked = %v, want %v", c.name, c.tick, got, c.wantBlock)
		}
	}
}

// TestDoorOccluderClosedYawDelta: a door whose lump closed yaw is not 0 is
// still placed by the DELTA between the demo's absolute yaw and its own
// closed yaw — a demo that transmits -180 where the lump says +180 is a
// closed door, not a door spun a full turn.
func TestDoorOccluderClosedYawDelta(t *testing.T) {
	door := closedDoor("prop_door_rotating", [3]float64{0, 0, 0})
	door.Angles = [3]float64{0, 180, 0}
	// The artifact stores a door's mesh ALREADY at its lump pose (placement
	// applies the lump angles), so the leaf lies along -X here.
	for i, v := range door.Meshes[0].Vertices {
		door.Meshes[0].Vertices[i] = source2.Vec3{-v[0], -v[1], v[2]}
	}
	door.Meshes[0].Min = source2.Vec3{-64, -2, 0}
	door.Meshes[0].Max = source2.Vec3{0, 2, 80}
	path := writeDoorFile(t, door)
	geom, err := LoadDoorGeometry(path)
	if err != nil {
		t.Fatalf("LoadDoorGeometry: %v", err)
	}
	// The leaf was written at lump yaw 180, so it lies along -X; the ray
	// through it runs at x = -32.
	from := [3]float64{-32, -100, 40}
	to := [3]float64{-32, 100, 40}
	track := DoorTrack{
		Class: "prop_door_rotating", Origin: [3]float64{0, 0, 0},
		Runs: []DoorRun{{Start: 1, End: 10, State: 0, Yaw: -180}},
	}
	occ := geom.Occluder([]DoorTrack{track})
	// A demo yaw of -180 is the SAME closed pose as the lump's +180
	// (wrapYaw(-360) = 0): the closed leaf must still block.
	if !occ(5, from, to) {
		t.Error("a door closed at -180 where the lump says 180 did not block: yaw delta not normalized")
	}
	// And a real swing from that closed pose (yaw 90 ⇒ delta -90) moves the
	// leaf out of the ray the way a 0-closed door's +90 would.
	track.Runs[0].Yaw = 90
	occ = geom.Occluder([]DoorTrack{track})
	if occ(5, from, to) {
		t.Error("the swung leaf still blocked: delta from a 180-closed pose is wrong")
	}
}

// TestDoorOccluderMatchingByClassAndOrigin: a timeline binds to an extracted
// door by classname AND origin within tolerance — never by position alone
// (two doors of one map) and never by the demo's entity index, which the demo
// recycles. A track that matches nothing leaves its door on the closed
// default.
func TestDoorOccluderMatchingByClassAndOrigin(t *testing.T) {
	doorA := closedDoor("prop_door_rotating", [3]float64{0, 0, 0})
	doorB := closedDoor("prop_door_rotating", [3]float64{400, 0, 0})
	path := writeDoorFile(t, doorA, doorB)
	geom, err := LoadDoorGeometry(path)
	if err != nil {
		t.Fatalf("LoadDoorGeometry: %v", err)
	}
	// Only door A is open in the timeline; door B has no entry.
	trackA := DoorTrack{
		Class: "prop_door_rotating", Origin: [3]float64{0, 0, 0},
		Runs: []DoorRun{{Start: 1, End: 100, State: 2, Yaw: 90}},
	}
	occ := geom.Occluder([]DoorTrack{trackA})
	// A ray through door A (built at the origin, swung to 90) passes...
	if occ(50, acrossCrosses, acrossBeyond) {
		t.Error("the open door A still blocked")
	}
	// ...while the same ray, moved onto door B (still closed), blocks:
	// the timeline did not leak across the origin.
	if !occ(50, shift(acrossCrosses, 400), shift(acrossBeyond, 400)) {
		t.Error("door B did not block: the timeline leaked to an unmatched door")
	}
	// A track at the right origin but the wrong class matches nothing.
	ghost := DoorTrack{
		Class: "func_breakable", Origin: [3]float64{0, 0, 0},
		Runs: []DoorRun{{Start: 1, End: 100, State: 2, Yaw: 90}},
	}
	occ = geom.Occluder([]DoorTrack{ghost})
	if !occ(50, acrossCrosses, acrossBeyond) {
		t.Error("a track of another classname moved the door")
	}
	// A track one origin unit away is a different door (tolerance is 1.0).
	far := DoorTrack{
		Class: "prop_door_rotating", Origin: [3]float64{0, 2, 0},
		Runs: []DoorRun{{Start: 1, End: 100, State: 2, Yaw: 90}},
	}
	occ = geom.Occluder([]DoorTrack{far})
	if !occ(50, acrossCrosses, acrossBeyond) {
		t.Error("a track 2 units from the door moved it (tolerance exceeded)")
	}
	// Within tolerance it binds.
	near := DoorTrack{
		Class: "prop_door_rotating", Origin: [3]float64{0, 0.5, 0},
		Runs: []DoorRun{{Start: 1, End: 100, State: 2, Yaw: 90}},
	}
	occ = geom.Occluder([]DoorTrack{near})
	if occ(50, acrossCrosses, acrossBeyond) {
		t.Error("a track 0.5 units from the door did not bind")
	}
}

// TestDoorOccluderWithoutArtifact: a map with no door file yields no door
// half (nil, not an error), and composition with nil keeps the static world.
func TestDoorOccluderWithoutArtifact(t *testing.T) {
	geom, err := LoadDoorGeometry(filepath.Join(t.TempDir(), "absent.doors"))
	if err != nil {
		t.Fatalf("absent artifact: %v", err)
	}
	if geom != nil {
		t.Error("an absent artifact produced geometry")
	}
	if g := (*DoorGeometry)(nil).Occluder(nil); g != nil {
		t.Error("a nil DoorGeometry produced an occluder")
	}
	blocked := func(tick int, a, b [3]float64) bool { return true }
	if got := WithDoors(blocked, nil)(1, [3]float64{}, [3]float64{}); !got {
		t.Error("WithDoors dropped the static occluder")
	}
}

// shift moves a point along X (to aim the same ray at another door).
func shift(p [3]float64, dx float64) [3]float64 {
	return [3]float64{p[0] + dx, p[1], p[2]}
}

// TestDoorOccluderSkipsDestroyedDoor pins the destroyed-door half of the
// occluder: a closed door blocks the crossing ray, a destroyed span over that
// tick lets it through, and the door blocks again from the respawn tick. A
// track of another door never reaches this one.
func TestDoorOccluderSkipsDestroyedDoor(t *testing.T) {
	path := writeDoorFile(t, closedDoor("prop_door_rotating", [3]float64{0, 0, 0}))
	geom, err := LoadDoorGeometry(path)
	if err != nil {
		t.Fatalf("LoadDoorGeometry: %v", err)
	}
	tracks := []DoorTrack{
		{Class: "prop_door_rotating", Origin: [3]float64{0, 0, 0}, Gone: []DoorSpan{{Start: 100, End: 200}}},
		{Class: "prop_door_rotating", Origin: [3]float64{500, 0, 0}, Gone: []DoorSpan{{Start: 300, End: 400}}},
	}
	occ := geom.Occluder(tracks)
	cases := []struct {
		tick      int
		wantBlock bool
	}{
		{99, true},   // standing, closed
		{100, false}, // destroyed from its first tick
		{199, false}, // ...still destroyed
		{200, true},  // a door stands at the origin again
		{350, true},  // the other door's span never reaches this one
	}
	for _, c := range cases {
		if got := occ(c.tick, acrossCrosses, acrossBeyond); got != c.wantBlock {
			t.Errorf("tick %d: blocked = %v, want %v", c.tick, got, c.wantBlock)
		}
	}
}
