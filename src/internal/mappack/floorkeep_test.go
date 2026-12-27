package mappack

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// boundQuad is a flat walkable quad over [x0,x1] x [y0,y1] at height z.
func boundQuad(x0, y0, x1, y1, z float64) source2.Mesh {
	vs := []source2.Vec3{
		{float32(x0), float32(y0), float32(z)},
		{float32(x1), float32(y0), float32(z)},
		{float32(x1), float32(y1), float32(z)},
		{float32(x0), float32(y1), float32(z)},
	}
	m := source2.Mesh{Vertices: vs, Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}}}
	m.Min = source2.Vec3{float32(x0), float32(y0), float32(z)}
	m.Max = source2.Vec3{float32(x1), float32(y1), float32(z)}
	return m
}

// The bound is the overview square: a box meets it when it touches or
// overlaps it, and a box beyond it is rejected.
func TestFrameBoundKeepsBoxesThatMeetTheSquare(t *testing.T) {
	b := frameBound{x0: 0, y0: 0, x1: 1024, y1: 1024}
	for name, c := range map[string][4]float64{
		"inside":         {100, 100, 200, 200},
		"straddles west": {-50, 100, 10, 200},
		"touches east":   {1024, 100, 1100, 200},
		"covers the lot": {-500, -500, 2000, 2000},
		"touches corner": {1024, 1024, 1100, 1100},
	} {
		if !b.Keeps(c[0], c[1], c[2], c[3]) {
			t.Errorf("%s: box %v not kept", name, c)
		}
	}
	for name, c := range map[string][4]float64{
		"just east":  {1024.5, 100, 1100, 200},
		"far south":  {100, -900, 200, -1},
		"north-west": {-900, 1025, -800, 1100},
	} {
		if b.Keeps(c[0], c[1], c[2], c[3]) {
			t.Errorf("%s: box %v kept", name, c)
		}
	}
}

// Without an install the map has no bound: the build is unbounded, not an error.
func TestFloorBoundWithoutInstallIsNil(t *testing.T) {
	if got := loadFloorBound(t.TempDir(), "de_nuke"); got != nil {
		t.Fatal("no install: bound, want nil (build everything)")
	}
}

// A floor that straddles the square's border: every column whose centre lies
// inside the square has the same heights as in the unbounded build, and the
// columns beyond the square are not built.
func TestFrameBoundKeepsInsideColumnsAndDropsOutside(t *testing.T) {
	in := floors.Input{Meshes: []source2.Mesh{boundQuad(-400, 100, 1400, 200, 0)}}
	full, _, err := floors.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Keep = frameBound{x0: 0, y0: 0, x1: 1024, y1: 1024}
	bounded, _, err := floors.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	inside := func(c floors.Column) bool {
		x := float64(c.GX)*float64(full.Cell) + float64(full.OffX)
		y := float64(c.GY)*float64(full.Cell) + float64(full.OffY)
		return x >= 0 && x <= 1024 && y >= 0 && y <= 1024
	}
	byKey := map[[2]int32]floors.Column{}
	for _, c := range bounded.Columns {
		byKey[[2]int32{c.GX, c.GY}] = c
	}
	nIn := 0
	for _, c := range full.Columns {
		if !inside(c) {
			continue
		}
		nIn++
		b, ok := byKey[[2]int32{c.GX, c.GY}]
		if !ok {
			t.Fatalf("column (%d,%d) inside the square is missing from the bounded build", c.GX, c.GY)
		}
		if len(b.Heights) != len(c.Heights) {
			t.Fatalf("column (%d,%d) heights differ inside the square: %v vs %v", c.GX, c.GY, b.Heights, c.Heights)
		}
		for i := range c.Heights {
			if b.Heights[i] != c.Heights[i] {
				t.Fatalf("column (%d,%d) height %d differs inside the square", c.GX, c.GY, i)
			}
		}
	}
	if nIn == 0 {
		t.Fatal("no unbounded column inside the square: the test proves nothing")
	}
	// A cell is built when its box reaches the square, so a column may sit up to
	// one cell reach (keepReach, 40 units) beyond the square, never further.
	const reach = 40
	for _, c := range bounded.Columns {
		x := float64(c.GX)*float64(full.Cell) + float64(full.OffX)
		if x > 1024+reach || x < -reach {
			t.Fatalf("bounded build kept column at x=%v beyond the square and its reach", x)
		}
	}
	if len(bounded.Columns) >= len(full.Columns) {
		t.Fatalf("bound dropped nothing: %d vs %d columns", len(bounded.Columns), len(full.Columns))
	}
}
