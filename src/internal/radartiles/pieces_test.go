package radartiles

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// thingTris is a box of the given extent (x, y, z) standing at the corner (x0, y0, z0), as one
// triangle that spans it: enough for the piece boxes.
func thingTris(x0, y0, z0, ex, ey, ez float64) []Tri {
	return []Tri{{{x0, y0, z0}, {x0 + ex, y0 + ey, z0 + ez}, {x0, y0 + ey, z0}}}
}

func TestSplitPiecesJoinsTrianglesThatShareACorner(t *testing.T) {
	a := Tri{{0, 0, 0}, {10, 0, 0}, {0, 10, 0}}
	b := Tri{{10, 0, 0}, {10, 10, 0}, {0, 10, 0}} // shares an edge with a
	c := Tri{{10, 0, 0}, {20, 0, 0}, {20, 5, 0}}  // touches a at one corner, another material
	d := Tri{{100, 100, 0}, {110, 100, 0}, {100, 110, 0}}
	g := synthGeo([]Tri{a, b, c, d}, []int32{0, 0, 1, 0})
	pc := SplitPieces(g, []bool{false, false})
	if pc.Of[0] != pc.Of[1] {
		t.Fatalf("triangles sharing an edge are in pieces %d and %d", pc.Of[0], pc.Of[1])
	}
	if pc.Of[2] == pc.Of[0] {
		t.Fatalf("a corner touch across materials joins them: piece %d", pc.Of[2])
	}
	if pc.Of[3] == pc.Of[0] {
		t.Fatalf("a far triangle joins the piece: piece %d", pc.Of[3])
	}
	if len(pc.Lo) != 3 {
		t.Fatalf("%d pieces, want 3", len(pc.Lo))
	}
	if pc.Hi[pc.Of[0]][0] != 10 || pc.Hi[pc.Of[0]][1] != 10 {
		t.Fatalf("box of the joined piece %v..%v, want 0..10", pc.Lo[pc.Of[0]], pc.Hi[pc.Of[0]])
	}
}

func TestSplitPiecesCompactAndPlant(t *testing.T) {
	big := synthGeo([]Tri{{{0, 0, 0}, {400, 0, 0}, {0, 400, 0}}}, []int32{0})
	pc := SplitPieces(big, []bool{false})
	if pc.Compact[0] {
		t.Fatal("a piece 400 units across is compact; the largest compact thing is 330")
	}
	leafy := synthGeo([]Tri{{{0, 0, 0}, {10, 0, 0}, {0, 10, 0}}}, []int32{1})
	if !SplitPieces(leafy, []bool{false, true}).Plant[0] {
		t.Fatal("a leafy material does not make its piece a plant")
	}
}

func TestStandingRules(t *testing.T) {
	tris := [][]Tri{
		thingTris(10, 10, 0, 40, 40, 40),    // a crate on the ground: a thing
		thingTris(10, 60, 200, 40, 40, 20),  // a roof high over the floor: not
		thingTris(10, 110, 0, 40, 40, 40),   // a plant on the ground (leafy material): not
		thingTris(10, 160, 0, 5, 40, 40),    // thinner than a detail: not
		thingTris(10, 210, 0, 150, 150, 10), // a slab of ground: not
		thingTris(10, 380, 0, 400, 40, 40),  // too long to be compact: not
	}
	var all []Tri
	var mat []int32
	for i, ts := range tris {
		all = append(all, ts...)
		m := int32(0)
		if i == 2 {
			m = 1
		}
		mat = append(mat, m)
	}
	pc := SplitPieces(synthGeo(all, mat), []bool{false, true})
	lv := synthLevel(t, nil, nil, []orthodraw.Material{plainMat(1, 1, 1), plainMat(0, 1, 0)}, 54)
	st := Standing(pc, lv.W, lv.H)
	want := []bool{true, false, false, false, false, false}
	for i := range all {
		if got := st[pc.Of[i]]; got != want[i] {
			t.Errorf("thing %d standing = %v, want %v", i, got, want[i])
		}
	}
}
