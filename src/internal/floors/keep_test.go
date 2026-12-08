package floors

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// boxKeeper keeps the world box [x0, x1] x [y0, y1] (touching counts).
type boxKeeper struct{ x0, y0, x1, y1 float64 }

func (b boxKeeper) Keeps(x0, y0, x1, y1 float64) bool {
	return x0 <= b.x1 && x1 >= b.x0 && y0 <= b.y1 && y1 >= b.y0
}

// keepScene is two walkable floors: a wide one at z=0 and a ramp up to z=40
// further east, with a ceiling over part of the floor.
func keepScene() Input {
	return Input{
		Meshes: []source2.Mesh{
			quadMesh(0, 0, 400, 200, 0),
			rampMesh(400, 0, 0, 600, 200, 40),
			ceilingMesh(64, 64, 128, 128, 60),
		},
	}
}

// A cell far outside the keeper's box is never rasterized.
func TestKeeperSkipsCellsOutsideKeptBox(t *testing.T) {
	in := keepScene()
	in.Keep = boxKeeper{0, 0, 100, 200}
	f, _, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Columns) == 0 {
		t.Fatal("no columns inside the kept box")
	}
	for _, c := range f.Columns {
		x := float64(c.GX)*CellSize + float64(f.OffX)
		if x > 100+keepReach {
			t.Fatalf("column at x=%v survives a box ending at x=100", x)
		}
	}
}

// A cell is kept when its box keepReach around its centre meets the kept
// box, so a centre just inside keepReach of the box is kept and one just
// outside is not.
func TestKeeperMarginDecidesCell(t *testing.T) {
	a := &Analysis{keep: boxKeeper{200, 0, 200.5, 200}}
	if !a.cellKept(200-keepReach+1, 100) {
		t.Fatal("cell inside keepReach of the kept box is skipped")
	}
	if a.cellKept(200-keepReach-1, 100) {
		t.Fatal("cell outside keepReach of the kept box is kept")
	}
	if !(&Analysis{}).cellKept(-1e9, -1e9) {
		t.Fatal("nil keeper must keep every cell")
	}
}

// Dropping triangles and hulls the keeper rejects changes nothing versus
// skipping cells alone.
func TestFaceDropMatchesCellSkipOnly(t *testing.T) {
	in := keepScene()
	in.Keep = boxKeeper{0, 0, 300, 200}
	withDrop, _, err := build(in, true)
	if err != nil {
		t.Fatal(err)
	}
	cellsOnly, _, err := build(in, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(withDrop, cellsOnly) {
		t.Fatal("dropping faces changed the floor map versus cell skipping alone")
	}
}

// A keeper that keeps everything gives the same floors as no keeper, so the
// join is unchanged by the cull plumbing.
func TestKeepAllGivesSameFloors(t *testing.T) {
	plain, _, err := Build(keepScene())
	if err != nil {
		t.Fatal(err)
	}
	in := keepScene()
	in.Keep = boxKeeper{-1e6, -1e6, 1e6, 1e6}
	kept, _, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plain, kept) {
		t.Fatal("keeping every cell changed the floor map")
	}
}
