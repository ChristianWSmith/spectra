package radartiles

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/raster"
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

// pictureXY is the cell of the world point (x, y) on the whole decision grid (row 0 north).
func pictureXY(in *Input, x, y float64) (int, int) {
	return int((x - in.PosX) / in.Scale * decideK), int((in.PosY - y) / in.Scale * decideK)
}

func TestZoneDecidedInsideTheHull(t *testing.T) {
	in, sh, edge, zones := zoneWorld(t)
	regs := DecideZones(in, sh, edge, zones, nil)
	if len(regs) != 1 {
		t.Fatalf("%d regions, want 1", len(regs))
	}
	r := regs[0]
	cx, cy := pictureXY(in, 60, 60)  // a point of the zone
	ox, oy := pictureXY(in, 100, 60) // a point outside it
	if !r.both(cx, cy) || r.depthAt(cx, cy) <= 0 {
		t.Fatalf("the zone is not decided at its centre: both %v depth %v", r.both(cx, cy), r.depthAt(cx, cy))
	}
	if r.both(ox, oy) || r.depthAt(ox, oy) != 0 {
		t.Fatalf("outside the zone: both %v depth %v", r.both(ox, oy), r.depthAt(ox, oy))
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

// The floor jump test of zones.level is a disc of 2 units (cv2 ellipse of 5 px, its corners out): a
// step at the corner (2, 2) away from a pixel is out of reach, a step at (2, 1) is in it.
func TestLevelCutUsesTheDiscNotASquare(t *testing.T) {
	const n = 7
	v := make([]bool, n*n)
	for i := range v {
		v[i] = true
	}
	floor := make([]float32, n*n)
	floor[5*n+5] = 40 // corner (+2, +2) of the centre pixel (3, 3)
	got := levelCut(v, floor, n, n, 1)
	if !got[3*n+3] {
		t.Fatalf("centre cut by a step at the corner of the disc, which the research program does not reach")
	}
	floor[5*n+5], floor[4*n+5] = 0, 40 // now (+2, +1): inside the disc
	if got := levelCut(v, floor, n, n, 1); got[3*n+3] {
		t.Fatalf("centre kept although a step of 40 lies inside the disc")
	}
}

// The cropped region samples the same depth as the whole grid it was cut from, at every point, edges
// of the grid included (the bilinear sample of the full grid, px by px, is the reference).
func TestCroppedRegionSamplesLikeTheWholeGrid(t *testing.T) {
	const w, h = 40, 30
	both := make([]bool, w*h)
	under := make([]bool, w*h)
	depth := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= 3 && x < 11 && y >= 20 && y < 29 || x >= 0 && x < 2 && y >= 0 && y < 4 {
				both[y*w+x] = true
				depth[y*w+x] = float32((x*7+y*3)%11) + .25
				under[y*w+x] = x%2 == 0 && both[y*w+x]
			}
		}
	}
	r := cropRegion([3]float32{}, w, h, both, under, depth)
	full := raster.Grid[float32]{W: w, H: h, Pix: depth}
	var mx, my []float32
	for y := -2.0; y < h+2; y += .37 {
		for x := -2.0; x < w+2; x += .29 {
			mx = append(mx, float32(x))
			my = append(my, float32(y))
		}
	}
	for i := range mx {
		want := raster.RemapRow(full, mx[i:i+1], my[i], nil)[0]
		if got := r.remapDepth(mx[i], my[i]); got != want {
			t.Fatalf("sample at %v,%v: cropped %v, whole grid %v", mx[i], my[i], got, want)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if r.both(x, y) != both[y*w+x] || r.under(x, y) != under[y*w+x] {
				t.Fatalf("cell %d,%d differs", x, y)
			}
		}
	}
}
