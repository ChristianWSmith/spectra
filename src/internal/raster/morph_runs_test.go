package raster

import (
	"math/rand"
	"testing"
)

// oldDilate is the row-by-row dilation that the run based Dilate replaced: for every source row and
// every kernel row it widens the whole row with a prefix sum. The new one must give the same booleans.
func oldDilate(src Grid[bool], k Kernel) []bool {
	dst := make([]bool, src.W*src.H)
	w, h := src.W, src.H
	prefix := make([]int32, w+1)
	for sy := 0; sy < h; sy++ {
		srow := src.Row(sy)
		any := false
		for x, on := range srow {
			prefix[x+1] = prefix[x]
			if on {
				prefix[x+1]++
				any = true
			}
		}
		if !any {
			continue
		}
		for dy := -k.R; dy <= k.R; dy++ {
			y := sy - dy
			if y < 0 || y >= h {
				continue
			}
			hw := k.Half[dy+k.R]
			for x := 0; x < w; x++ {
				lo, hi := max(0, x-hw), min(w, x+hw+1)
				if prefix[hi] > prefix[lo] {
					dst[y*w+x] = true
				}
			}
		}
	}
	return dst
}

// TestDilateRunsSameAsRows checks the run based Dilate against the row-by-row one on random grids of
// sparse, dense and striped content, with discs, rectangles and kernels wider than the grid.
func TestDilateRunsSameAsRows(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	kernels := []Kernel{Disc(0), Disc(1), Disc(2), Disc(5), Disc(33), Disc(160), Rect(3, 3), Rect(7, 1), Rect(1, 9), Disc(40)}
	sizes := [][2]int{{1, 1}, {2, 3}, {17, 9}, {64, 64}, {130, 47}, {41, 200}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for _, density := range []float64{0, 0.01, 0.3, 0.9, 1} {
			src := make([]bool, w*h)
			for i := range src {
				src[i] = rng.Float64() < density
			}
			if density == 0.9 {
				// a stripe of whole rows, and one of whole columns
				for x := 0; x < w; x += 5 {
					for y := 0; y < h; y++ {
						src[y*w+x] = true
					}
				}
			}
			g := Grid[bool]{W: w, H: h, Pix: src}
			for _, k := range kernels {
				want := oldDilate(g, k)
				got := Dilate(g, k, Grid[bool]{})
				for i := range want {
					if got.Pix[i] != want[i] {
						t.Fatalf("%dx%d density %g kernel R=%d: pixel (%d,%d) = %v, want %v",
							w, h, density, k.R, i%w, i/w, got.Pix[i], want[i])
					}
				}
			}
		}
	}
}

// TestDilateReusesDst checks that a dst that holds old values is cleared and gives the same result.
func TestDilateReusesDst(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	w, h := 90, 70
	src := make([]bool, w*h)
	for i := range src {
		src[i] = rng.Intn(20) == 0
	}
	g := Grid[bool]{W: w, H: h, Pix: src}
	fresh := Dilate(g, Disc(9), Grid[bool]{})
	dirty := Grid[bool]{W: w, H: h, Pix: make([]bool, w*h)}
	for i := range dirty.Pix {
		dirty.Pix[i] = true
	}
	again := Dilate(g, Disc(9), dirty)
	for i := range fresh.Pix {
		if fresh.Pix[i] != again.Pix[i] {
			t.Fatalf("pixel %d differs with a reused dst", i)
		}
	}
}

// oldErode is the row-by-row erosion that the run based Erode replaced: for every source row and
// every kernel row it clears the destination pixels that a clear pixel reaches, with a prefix sum.
// Pixels outside the grid count as set.
func oldErode(src Grid[bool], k Kernel) []bool {
	dst := make([]bool, src.W*src.H)
	for i := range dst {
		dst[i] = true
	}
	w, h := src.W, src.H
	prefix := make([]int32, w+1)
	for sy := 0; sy < h; sy++ {
		srow := src.Row(sy)
		any := false
		for x, on := range srow {
			prefix[x+1] = prefix[x]
			if !on {
				prefix[x+1]++
				any = true
			}
		}
		if !any {
			continue
		}
		for dy := -k.R; dy <= k.R; dy++ {
			y := sy - dy
			if y < 0 || y >= h {
				continue
			}
			hw := k.Half[dy+k.R]
			for x := 0; x < w; x++ {
				lo, hi := max(0, x-hw), min(w, x+hw+1)
				if prefix[hi] > prefix[lo] {
					dst[y*w+x] = false
				}
			}
		}
	}
	return dst
}

// TestErodeRunsSameAsRows checks the run based Erode against the row-by-row one, as TestDilateRunsSameAsRows
// does for Dilate, and that a reused dst is overwritten completely.
func TestErodeRunsSameAsRows(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	kernels := []Kernel{Disc(0), Disc(1), Disc(2), Disc(5), Disc(33), Disc(160), Rect(3, 3), Rect(25, 25), Rect(7, 1), Rect(1, 9), Disc(40)}
	sizes := [][2]int{{1, 1}, {2, 3}, {17, 9}, {64, 64}, {130, 47}, {41, 200}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for _, density := range []float64{0, 0.01, 0.3, 0.9, 1} {
			src := make([]bool, w*h)
			for i := range src {
				src[i] = rng.Float64() < density
			}
			g := Grid[bool]{W: w, H: h, Pix: src}
			dirty := Grid[bool]{W: w, H: h, Pix: make([]bool, w*h)}
			for i := range dirty.Pix {
				dirty.Pix[i] = rng.Intn(2) == 0
			}
			for _, k := range kernels {
				want := oldErode(g, k)
				got := Erode(g, k, Grid[bool]{})
				again := Erode(g, k, dirty)
				for i := range want {
					if got.Pix[i] != want[i] || again.Pix[i] != want[i] {
						t.Fatalf("%dx%d density %g kernel R=%d: pixel (%d,%d) = %v, want %v",
							w, h, density, k.R, i%w, i/w, got.Pix[i], want[i])
					}
				}
			}
		}
	}
}
