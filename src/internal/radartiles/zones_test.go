package radartiles

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// zoneWorld is a flat floor, the picture its north west 128 units (256 radar px at 0.5 units per radar
// px, decided at decideK px per radar px). A bombsite box of 40 units sits in it, at world x, y 40..80.
func zoneWorld(t *testing.T) (*Input, *Shot, *Edge, []Zone) {
	t.Helper()
	tris := quadTris(0, 0, 128, 128, 0)
	lv := synthLevel(t, tris, []int32{0, 0}, []orthodraw.Material{plainMat(.5, .5, .5)}, 1e6)
	lv.In.Scale, lv.In.PosY = .5, 128
	sh := lv.Shoot(Box{0, 0, 256, 256}, decideK, nil)
	edge := &Edge{Shown: make([]bool, sh.W*sh.H), Cap: make([]bool, sh.W*sh.H), Thing: make([]bool, sh.W*sh.H)}
	for i := range edge.Shown {
		edge.Shown[i] = true
	}
	hull := [][][3]float64{{{40, 40, 0}, {80, 40, 60}, {80, 80, 60}, {40, 80, 0}}}
	return lv.In, sh, edge, []Zone{{Kind: "bombsite", Hulls: hull}}
}

// pictureIndex is the index of the world point (x, y) on a picture of w px (row 0 north).
func pictureIndex(in *Input, w int, x, y float64) int {
	px := int((x - in.PosX) / in.Scale * decideK)
	py := int((in.PosY - y) / in.Scale * decideK)
	return py*w + px
}

func TestZoneDecidedInsideTheHull(t *testing.T) {
	in, sh, edge, zones := zoneWorld(t)
	regs := DecideZones(in, sh, edge, zones, nil)
	if len(regs) != 1 {
		t.Fatalf("%d regions, want 1", len(regs))
	}
	r := regs[0]
	c := pictureIndex(in, r.W, 60, 60)  // a point of the zone
	o := pictureIndex(in, r.W, 100, 60) // a point outside it
	if !r.Both[c] || r.Depth[c] <= 0 {
		t.Fatalf("the zone is not decided at its centre: both %v depth %v", r.Both[c], r.Depth[c])
	}
	if r.Both[o] || r.Depth[o] != 0 {
		t.Fatalf("outside the zone: both %v depth %v", r.Both[o], r.Depth[o])
	}
}

func TestZoneBorderHasNoSeamAtBlockEdge(t *testing.T) {
	in, sh, edge, zones := zoneWorld(t)
	regs := DecideZones(in, sh, edge, zones, nil)
	const kb = decideK // the blocks are at the decision scale
	upp := in.Scale / kb
	whole := make([]uint8, 3*1024*1024)
	for i := range whole {
		whole[i] = 128
	}
	freeWhole := make([]bool, 1024*1024)
	for i := range freeWhole {
		freeWhole[i] = true
	}
	DrawZones(whole, 1024, 1024, Box{0, 0, 256, 256}, kb, upp, freeWhole, regs)
	// two blocks side by side, the zone crosses their edge (x = 64 units)
	left := make([]uint8, 3*512*1024)
	right := make([]uint8, 3*512*1024)
	for i := range left {
		left[i], right[i] = 128, 128
	}
	free := make([]bool, 512*1024)
	for i := range free {
		free[i] = true
	}
	DrawZones(left, 512, 1024, Box{0, 0, 128, 256}, kb, upp, free, regs)
	DrawZones(right, 512, 1024, Box{128, 0, 128, 256}, kb, upp, free, regs)
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			var got []uint8
			if x < 512 {
				got = left[3*(y*512+x):]
			} else {
				got = right[3*(y*512+x-512):]
			}
			w := whole[3*(y*1024+x):]
			if got[0] != w[0] || got[1] != w[1] || got[2] != w[2] {
				t.Fatalf("pixel %d,%d: block %v, whole picture %v", x, y, got[:3], w[:3])
			}
		}
	}
	c := 3 * pictureIndex(in, 1024, 60, 60)
	if whole[c] == 128 && whole[c+1] == 128 && whole[c+2] == 128 {
		t.Fatal("the zone's centre is not painted")
	}
}
