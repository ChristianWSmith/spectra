package radartiles

import (
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

func TestJoinedDropsScraps(t *testing.T) {
	const w, h = 8, 8
	keep := make([]bool, w*h)
	F := make([]bool, w*h)
	for x := 0; x < 3; x++ { // a strip on the floor
		F[1*w+x] = true
		keep[1*w+x] = true
	}
	for x := 5; x < 7; x++ { // a scrap of wall that touches no floor
		keep[6*w+x] = true
	}
	out := joined(keep, make([]bool, w*h), F, w, h)
	if !out[1*w+1] {
		t.Fatal("the strip on the floor is dropped")
	}
	if out[6*w+5] {
		t.Fatal("a scrap with no floor is kept")
	}
}

func TestApplySlitRule(t *testing.T) {
	// 60 x 60 px decided at 4 px per radar px (a 15 radar px box), 1 unit per px: a 2 x 2 px gap is a
	// slit and is drawn dark; a 50 x 50 gap is a hole one sees through and stays clear.
	const n = 60
	keep := make([]bool, n*n)
	for i := range keep {
		keep[i] = true
	}
	d := &Decision{W: n, H: n, K: 4, Keep: keep}
	sh := &Shot{W: n, H: n, RGB: make([]uint8, 3*n*n), ID: make([]int32, n*n), Dist: make([]float32, n*n),
		Inside: make([]bool, n*n), Near: make([]bool, n*n), Z: make([]float32, n*n)}
	for i := range sh.ID {
		sh.ID[i] = -1
		sh.Dist[i] = 1
	}
	// the gaps are cut walls (inside): the blur of keep would fill a small gap of keep itself
	insideRect := func(x0, y0, x1, y1 int) {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				sh.Inside[y*n+x] = true
			}
		}
	}
	insideRect(5, 5, 6, 6)
	insideRect(8, 8, 57, 57)
	edge := Apply(sh, &Pieces{}, d, Box{0, 0, 15, 15}, 4, 1)
	small, big := 5*n+5, 30*n+30
	if !edge.Cap[small] || sh.RGB[3*small] != CutRGB[0] {
		t.Fatal("a 2 x 2 px slit is not drawn dark")
	}
	if edge.Shown[big] {
		t.Fatal("a 50 x 50 gap is shown; it is a hole one sees through")
	}
}

func TestDecideKeepsThingWhole(t *testing.T) {
	// a crate (material 1) standing on an open floor: a thing, drawn whole
	floor := quadTris(0, 0, 128, 128, 0)
	crate := append(quadTris(40, 40, 80, 80, 40), Tri{{40, 40, 0}, {80, 40, 0}, {80, 40, 40}})
	tris := append(append([]Tri(nil), floor...), crate...)
	mat := []int32{0, 0, 1, 1, 1}
	mats := []orthodraw.Material{plainMat(1, 1, 1), plainMat(0, 0, 1)}
	lv := synthLevel(t, tris, mat, mats, 1e6)
	const k = .25
	sh := lv.Shoot(Box{0, 0, 1024, 1024}, k, nil)
	pc := SplitPieces(synthGeo(tris, mat), []bool{false, false})
	things := Standing(pc, lv.W, lv.H)
	gaps := make([]bool, len(sh.ID))
	dec := Decide(sh, pc, things, gaps, lv.In.Scale/k, k)
	if !dec.Things[pc.Of[2]] {
		t.Fatal("the crate is not a thing")
	}
	if !dec.Use[pc.Of[2]] {
		t.Fatal("the crate on the open floor is not drawn whole")
	}
	edge := Apply(sh, pc, dec, Box{0, 0, 1024, 1024}, k, lv.In.Scale/k)
	c := pixelAt(sh, 128, 128)
	if !edge.Shown[c] || !edge.Thing[c] {
		t.Fatal("the crate's pixels are not shown as the thing")
	}
}

// gapShot is a shot of w x h px in which the px of the rectangles (x0, y0, x1, y1), inclusive, are
// cut walls: the gaps the decision leaves open.
func gapShot(w, h int, rects ...[4]int) *Shot {
	sh := &Shot{W: w, H: h, RGB: make([]uint8, 3*w*h), ID: make([]int32, w*h), Dist: make([]float32, w*h),
		Inside: make([]bool, w*h), Near: make([]bool, w*h), Z: make([]float32, w*h)}
	for i := range sh.ID {
		sh.ID[i] = -1
		sh.Dist[i] = 1
	}
	for _, r := range rects {
		for y := r[1]; y <= r[3]; y++ {
			for x := r[0]; x <= r[2]; x++ {
				sh.Inside[y*w+x] = true
			}
		}
	}
	return sh
}

// subShot is the w x h window of src at (x0, y0): the cut walls of the window, as a block sees them.
func subShot(src *Shot, x0, y0, w, h int) *Shot {
	sub := gapShot(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sub.Inside[y*w+x] = src.Inside[(y0+y)*src.W+x0+x]
		}
	}
	return sub
}

// TestApplyGapAcrossBlockEdge: a small gap that crosses a block's edge is dark on both sides, as on
// the whole map; a large opening stays see-through; a strip wider than the block stays dark.
func TestApplyGapAcrossBlockEdge(t *testing.T) {
	// the whole map: 150 x 150 px at 4 px per radar px, 1 unit per px; blocks of 16 px at the same scale
	const n, k, B, by = 150, 4.0, 16, 36
	keep := make([]bool, n*n)
	for i := range keep {
		keep[i] = true
	}
	whole := &Decision{W: n, H: n, K: k, Keep: keep}
	small := [4]int{28, 40, 31, 42}  // 4 x 3 px: a small gap
	large := [4]int{20, 80, 79, 139} // 60 x 60 px: a hole one sees through
	wide := [4]int{10, 60, 89, 62}   // 80 x 3 px: wider than a block, still small
	ws := gapShot(n, n, small, large, wide)
	wedge := Apply(ws, &Pieces{}, whole, Box{0, 0, n / k, n / k}, k, 1)
	if !wedge.Slit[40*n+29] || wedge.Slit[100*n+50] || !wedge.Slit[61*n+50] {
		t.Fatal("the whole-map plan does not hold the small gaps")
	}
	whole.Gap = slices.Clone(wedge.Slit)

	for _, bx := range []int{29, 30, 31} { // the small gap crosses the block's left edge
		sub := subShot(ws, bx, by, B, B)
		edge := Apply(sub, &Pieces{}, whole, Box{float64(bx) / k, float64(by) / k, B / k, B / k}, k, 1)
		for y := 0; y < B; y++ {
			for x := 0; x < B; x++ {
				if 40 <= by+y && by+y <= 42 && 28 <= bx+x && bx+x <= 31 {
					if i := y*B + x; !edge.Cap[i] || !edge.Slit[i] {
						t.Fatalf("block x=%d: the small gap at (%d,%d) is see-through", bx, bx+x, by+y)
					}
				}
			}
		}
	}
	// a large opening across the edge stays see-through
	for _, bx := range []int{50, 51} {
		sub := subShot(ws, bx, 90, B, B)
		edge := Apply(sub, &Pieces{}, whole, Box{float64(bx) / k, 90 / k, B / k, B / k}, k, 1)
		for i := range sub.Inside {
			if sub.Inside[i] && edge.Shown[i] {
				t.Fatalf("block x=%d: a large opening is shown dark", bx)
			}
		}
	}
	// a strip wider than the block: it covers the block's whole width and stays dark
	for _, bx := range []int{40, 45} {
		sub := subShot(ws, bx, 58, B, B)
		edge := Apply(sub, &Pieces{}, whole, Box{float64(bx) / k, 58.0 / k, B / k, B / k}, k, 1)
		for i := range sub.Inside {
			if sub.Inside[i] && !edge.Cap[i] {
				t.Fatalf("block x=%d: a strip wider than the block is see-through at %d", bx, i)
			}
		}
	}
}
