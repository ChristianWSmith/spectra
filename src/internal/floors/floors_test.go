package floors

import (
	"bytes"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// quadMesh is a horizontal, up-facing square of two triangles at height z.
func quadMesh(x0, y0, x1, y1, z float64) source2.Mesh {
	return rampMesh(x0, y0, z, x1, y1, z)
}

// rampMesh is a planar up-facing quad whose height goes from z0 at x0 to z1
// at x1 (the whole XY rectangle [x0,x1]×[y0,y1] with y0 < y1).
func rampMesh(x0, y0, z0, x1, y1, z1 float64) source2.Mesh {
	vs := []source2.Vec3{
		{float32(x0), float32(y0), float32(z0)},
		{float32(x1), float32(y0), float32(z1)},
		{float32(x1), float32(y1), float32(z1)},
		{float32(x0), float32(y1), float32(z0)},
	}
	m := source2.Mesh{Vertices: vs, Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}}}
	m.Min = source2.Vec3{float32(x0), float32(y0), float32(min(z0, z1))}
	m.Max = source2.Vec3{float32(x1), float32(y1), float32(max(z0, z1))}
	return m
}

// ceilingMesh is a down-facing square at height z: it blocks the probe but is
// never walkable.
func ceilingMesh(x0, y0, x1, y1, z float64) source2.Mesh {
	vs := []source2.Vec3{
		{float32(x0), float32(y0), float32(z)},
		{float32(x0), float32(y1), float32(z)},
		{float32(x1), float32(y1), float32(z)},
		{float32(x1), float32(y0), float32(z)},
	}
	m := source2.Mesh{Vertices: vs, Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}}}
	m.Min = source2.Vec3{float32(x0), float32(y0), float32(z)}
	m.Max = source2.Vec3{float32(x1), float32(y1), float32(z)}
	return m
}

// heightsAt returns the standable heights (hundredths) of the column whose
// centre is (x, y) in world units, or nil.
func heightsAt(f *File, x, y float64) []int32 {
	for _, c := range f.Columns {
		if float64(c.GX)*CellSize+float64(f.OffX) == x && float64(c.GY)*CellSize+float64(f.OffY) == y {
			return c.Heights
		}
	}
	return nil
}

// floorsAt returns the floor ids of the column at (x, y).
func floorsAt(f *File, x, y float64) []uint32 {
	for _, c := range f.Columns {
		if float64(c.GX)*CellSize+float64(f.OffX) == x && float64(c.GY)*CellSize+float64(f.OffY) == y {
			return c.Floors
		}
	}
	return nil
}

func mustBuild(t *testing.T, in Input) *File {
	t.Helper()
	f, _, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return f
}

// A lower deck and an upper deck joined by a ramp are one floor. A second
// deck runs beneath the upper deck: the column under it holds two heights
// (the upper deck's, on the ramp's floor, and the basement's, on its own
// floor), each keeping its own id.
func TestRampJoinsDeckAndUpperDeck(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		quadMesh(0, 0, 256, 256, 0),       // lower deck
		rampMesh(256, 0, 0, 384, 256, 64), // ramp: 0 at x=256 up to 64 at x=384
		quadMesh(384, 0, 640, 256, 64),    // upper deck
		quadMesh(384, 0, 640, 256, 0),     // basement under the upper deck
	}}
	f := mustBuild(t, in)
	if f.Floors != 2 {
		t.Fatalf("floors = %d, want 2 (deck+ramp+upper, and the basement)", f.Floors)
	}
	// The lower deck and the upper deck are one floor.
	low := floorsAt(f, 8, 8)
	if len(low) != 1 || low[0] != 0 {
		t.Fatalf("lower deck floor ids = %v, want [0]", low)
	}
	if got := floorsAt(f, 264, 8); len(got) != 1 || got[0] != 0 {
		t.Fatalf("ramp floor ids = %v, want [0]", got)
	}
	// Column (392, 8) sits under the upper deck: basement (0) then upper (64).
	hs := heightsAt(f, 392, 8)
	if len(hs) != 2 || hs[0] != 0 || hs[1] != 6400 {
		t.Fatalf("column (392,8) heights = %v, want [0 6400]", hs)
	}
	ids := floorsAt(f, 392, 8)
	if len(ids) != 2 || ids[1] != 0 || ids[0] == 0 {
		t.Fatalf("column (392,8) floor ids = %v, want basement on its own floor and upper on floor 0", ids)
	}
}

// A deck reachable only by jumping (a gap wider than the step) is its own floor.
func TestUnjoinedDeckIsItsOwnFloor(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		quadMesh(0, 0, 256, 256, 0),
		quadMesh(384, 0, 640, 256, 64),
	}}
	f := mustBuild(t, in)
	if f.Floors != 2 {
		t.Fatalf("floors = %d, want 2 (a gap with a 64u drop is a jump)", f.Floors)
	}
	if got := floorsAt(f, 8, 8); len(got) != 1 || got[0] != 0 {
		t.Fatalf("lower deck floor ids = %v, want [0]", got)
	}
	if got := floorsAt(f, 392, 8); len(got) != 1 || got[0] != 1 {
		t.Fatalf("upper deck floor ids = %v, want [1]", got)
	}
}

// A ceiling lower than the crouch height above a deck leaves no standable
// height on it.
func TestLowCeilingIsNotStandable(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		quadMesh(0, 0, 256, 256, 0),
		ceilingMesh(0, 0, 256, 256, 50),
	}}
	f := mustBuild(t, in)
	if len(f.Columns) != 0 || f.Floors != 0 {
		t.Fatalf("columns = %d, floors = %d; a deck under a 50u ceiling must not be standable", len(f.Columns), f.Floors)
	}
}

// A ceiling at the crouch height or above does not block the deck.
func TestCrouchHeightCeilingIsStandable(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		quadMesh(0, 0, 256, 256, 0),
		ceilingMesh(0, 0, 256, 256, 200),
	}}
	f := mustBuild(t, in)
	if f.Floors != 1 {
		t.Fatalf("floors = %d, want 1 under a 200u ceiling", f.Floors)
	}
}

// The same input builds the same bytes, every time.
func TestBuildIsDeterministic(t *testing.T) {
	in := Input{Meshes: []source2.Mesh{
		quadMesh(-128, 0, 512, 256, 0),
		rampMesh(-128, 0, 0, 0, 256, 64),
		quadMesh(0, 0, 256, 256, 64),
		quadMesh(640, 0, 900, 256, 128),
	}}
	var first []byte
	for i := 0; i < 3; i++ {
		f := mustBuild(t, in)
		b, err := Encode(f)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		if i == 0 {
			first = b
			continue
		}
		if !bytes.Equal(first, b) {
			t.Fatalf("build %d differs from build 0", i)
		}
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	f := mustBuild(t, Input{Meshes: []source2.Mesh{
		quadMesh(-128, 0, 512, 256, 0),
		rampMesh(-128, 0, 0, 0, 256, 64),
		quadMesh(0, 0, 256, 256, 64),
	}})
	b, err := Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(b)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if g.Cell != f.Cell || g.OffX != f.OffX || g.OffY != f.OffY || g.Floors != f.Floors {
		t.Fatalf("header mismatch: got %+v want %+v", g, f)
	}
	if len(g.Columns) != len(f.Columns) {
		t.Fatalf("columns = %d, want %d", len(g.Columns), len(f.Columns))
	}
	for i := range f.Columns {
		a, b := f.Columns[i], g.Columns[i]
		if a.GX != b.GX || a.GY != b.GY || !equalI32(a.Heights, b.Heights) || !equalU32(a.Floors, b.Floors) {
			t.Fatalf("column %d mismatch: %+v vs %+v", i, b, a)
		}
	}
	// Re-encoding the decoded value gives the same bytes.
	c, err := Encode(g)
	if err != nil || !bytes.Equal(b, c) {
		t.Fatalf("re-encode differs (err %v)", err)
	}
}

func TestWriteFileAtomicRoundTrip(t *testing.T) {
	f := mustBuild(t, Input{Meshes: []source2.Mesh{quadMesh(0, 0, 256, 256, 0)}})
	path := filepath.Join(t.TempDir(), "synthetic.floors")
	if err := WriteFile(path, f); err != nil {
		t.Fatal(err)
	}
	g, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if g.Floors != 1 || len(g.Columns) != len(f.Columns) {
		t.Fatalf("read back floors=%d columns=%d", g.Floors, len(g.Columns))
	}
}

func equalI32(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalU32(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSkippedWalkableFacesAreCounted: a walkable hull face the rasterizer
// cannot rasterize — here a corrupt-scale span, far past the 1<<24 cell
// guard — lands in Stats.Skipped, so the build reports it instead of
// dropping it silently.
func TestSkippedWalkableFacesAreCounted(t *testing.T) {
	const big = float32(100000) // ±100 000 units: (200 000/16)² cells, far past 1<<24
	h := source2.Hull{
		Planes:   [][4]float32{{0, 0, 1, 0}},
		Vertices: []source2.Vec3{{-big, -big, 0}, {big, -big, 0}, {big, big, 0}, {-big, big, 0}},
		Min:      source2.Vec3{-big, -big, 0},
		Max:      source2.Vec3{big, big, 0},
	}
	_, st, err := Build(Input{Hulls: []source2.Hull{h}})
	if err != nil {
		t.Fatal(err)
	}
	if st.Skipped != 1 {
		t.Fatalf("Skipped = %d, want 1 (the corrupt-scale walkable face)", st.Skipped)
	}
	if st.Surfaces != 0 {
		t.Fatalf("Surfaces = %d, want 0 (nothing was rasterized)", st.Surfaces)
	}
}

// TestCornerFitIsHalfTheCell pins the registry's standability corner offset
// (thresholds.FloorCornerFit) to the lattice geometry it has to fit inside:
// placementOffsets stands at ±FloorCornerFit, which must stay within half a
// cell, or a corner placement would belong to a neighbouring column.
func TestCornerFitIsHalfTheCell(t *testing.T) {
	if thresholds.FloorCornerFit != CellSize/2 {
		t.Fatalf("FloorCornerFit = %v, want CellSize/2 = %v", thresholds.FloorCornerFit, CellSize/2)
	}
	for _, off := range placementOffsets[1:] {
		if math.Abs(off[0]) > CellSize/2 || math.Abs(off[1]) > CellSize/2 {
			t.Errorf("placement offset %v reaches past half a cell (%v)", off, CellSize/2)
		}
	}
}
