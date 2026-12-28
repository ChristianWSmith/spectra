package radartiles

import (
	"math/rand"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// polygonMaskOld is the mask of the convex hull of pts as it was before the buffers were reused: a
// fresh grid for every call. The new helpers are compared with it.
func polygonMaskOld(pts [][2]int32, w, h int) []bool {
	out := make([]bool, w*h)
	if len(pts) < 3 {
		return out
	}
	m := raster.FillPolygon(raster.ConvexHull(pts), w, h, raster.NewGrid[uint8](w, h))
	for i, v := range m.Pix {
		out[i] = v != 0
	}
	return out
}

// randomPolygon is a polygon of 0 to 7 points in and around a w x h picture (1/16 px units), so
// some of them cross the picture's edge or lie outside it.
func randomPolygon(r *rand.Rand, w, h int) [][2]int32 {
	n := r.Intn(8)
	pts := make([][2]int32, n)
	for i := range pts {
		pts[i] = [2]int32{int32(r.Intn(w*16+800) - 400), int32(r.Intn(h*16+800) - 400)}
	}
	return pts
}

// TestPolygonMaskIntoEqualsOld draws random polygons one after another on one reused grid and one
// reused mask, and compares each with the fresh-memory mask, the way DecideZones reuses them.
func TestPolygonMaskIntoEqualsOld(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	const w, h = 97, 61
	var grid raster.Grid[uint8]
	out := make([]bool, w*h)
	for k := 0; k < 400; k++ {
		pts := randomPolygon(r, w, h)
		want := polygonMaskOld(pts, w, h)
		b := polygonMaskInto(pts, w, h, out, &grid)
		for i := range want {
			if out[i] != want[i] {
				t.Fatalf("polygon %d (%d points): pixel %d differs", k, len(pts), i)
			}
		}
		clearBox(out, w, b)
	}
}

// TestFillAreaIntoEqualsOld unions several random nav polygons and hull masks into one buffer per
// zone, as DecideZones does, and compares with the old union.
func TestFillAreaIntoEqualsOld(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	in := &Input{PosX: 0, PosY: 0, Scale: 4}
	const w, h = 64, 48
	var grid raster.Grid[uint8]
	low := make([]bool, w*h)
	tmp := make([]bool, w*h)
	hullBuf := make([]bool, w*h)
	for k := 0; k < 60; k++ {
		clear(low)
		want := make([]bool, w*h)
		for a := 0; a < 1+r.Intn(4); a++ {
			area := make([][3]float64, r.Intn(8))
			for i := range area {
				area[i] = [3]float64{r.Float64()*400 - 100, r.Float64()*300 - 100, 0}
			}
			pts := make([][2]int32, len(area))
			for i, v := range area {
				pts[i] = toPicture(in, v)
			}
			for i, v := range polygonMaskOld(pts, w, h) {
				if v {
					want[i] = true
				}
			}
			fillAreaInto(in, area, low, w, h, tmp, &grid)
		}
		for i := range want {
			if low[i] != want[i] {
				t.Fatalf("union %d: pixel %d differs", k, i)
			}
		}
		hull := make([][3]float64, r.Intn(7))
		for i := range hull {
			hull[i] = [3]float64{r.Float64()*400 - 100, r.Float64()*300 - 100, 0}
		}
		hp := make([][2]int32, len(hull))
		for i, v := range hull {
			hp[i] = toPicture(in, v)
		}
		wantHull := polygonMaskOld(hp, w, h)
		hb := hullMaskInto(in, hull, w, h, hullBuf, &grid)
		for i := range wantHull {
			if hullBuf[i] != wantHull[i] {
				t.Fatalf("hull %d: pixel %d differs", k, i)
			}
		}
		clearBox(hullBuf, w, hb)
	}
}
