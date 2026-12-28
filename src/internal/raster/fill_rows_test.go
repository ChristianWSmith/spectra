package raster

import (
	"math/rand"
	"sort"
	"testing"
)

// oldFillPolygon is FillPolygon before it skipped the rows outside the polygon's vertical extent.
func oldFillPolygon(pts [][2]int32, w, h int) []uint8 {
	dst := make([]uint8, w*h)
	if len(pts) < 3 {
		return dst
	}
	n := len(pts)
	var xs []int64
	for y := 0; y < h; y++ {
		cy := int64(16*y + 8)
		xs = xs[:0]
		for i := 0; i < n; i++ {
			a, b := pts[i], pts[(i+1)%n]
			if (int64(a[1]) <= cy) == (int64(b[1]) <= cy) {
				continue
			}
			num := int64(a[0]-b[0]) * (cy - int64(b[1]))
			den := int64(a[1] - b[1])
			xs = append(xs, int64(b[0])+floorDiv(num+floorDiv(den, 2), den))
		}
		sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
		row := dst[y*w : (y+1)*w]
		for k := 0; k+1 < len(xs); k += 2 {
			x0 := floorDiv(xs[k]-8+15, 16)
			x1 := floorDiv(xs[k+1]-8+15, 16)
			for x := max(x0, 0); x < x1 && x < int64(w); x++ {
				row[x] = 1
			}
		}
	}
	return dst
}

// TestFillPolygonRowsSameAsAll checks the rows-in-range FillPolygon against the full scan on random
// polygons, some of them partly off the picture, some small and some spanning it.
func TestFillPolygonRowsSameAsAll(t *testing.T) {
	rng := rand.New(rand.NewSource(13))
	for trial := 0; trial < 400; trial++ {
		w, h := 1+rng.Intn(120), 1+rng.Intn(120)
		k := 3 + rng.Intn(8)
		span := 1 + rng.Intn(3*max(w, h))
		cx, cy := rng.Intn(w*16+200)-100, rng.Intn(h*16+200)-100
		pts := make([][2]int32, k)
		for i := range pts {
			pts[i] = [2]int32{int32(cx + rng.Intn(span) - span/2), int32(cy + rng.Intn(span) - span/2)}
		}
		want := oldFillPolygon(pts, w, h)
		got := FillPolygon(pts, w, h, Grid[uint8]{}).Pix
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("trial %d (%dx%d, %v): pixel (%d,%d) = %d, want %d", trial, w, h, pts, i%w, i/w, got[i], want[i])
			}
		}
	}
}
