package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/native/climb.cpp and radar/climb.py: the camera that stays just above whatever is
// below the floor, and climbs at most Boost units at a time, again and again, blocked by upright
// walls and by ceilings.

// Climb is what the camera gets to, per cell (row 0 south). It holds everything the heights need
// that does not depend on a picture mask, so BuildHeightsFrom can run once per mask.
type Climb struct {
	Top    []float32 // height of the lowest surface the camera reaches (NaN where it does not); the floor height on floor cells
	Base   []float32 // height of the nearest floor cell (climb.py base)
	Floor  []bool    // the walkable floor (floor and finite z)
	Dist   []float32 // distance to the floor in units (cut.py dist)
	Ground []float32 // the floor height, median of 5 (cut.py base)
}

// BuildClimb is climb.climb(place, around) together with the parts of cut.heights that do not
// depend on the picture: around is the width (units) of ground beside the floor that is drawn at
// all (Around). The columns are taken from w when BuildWalk left them there; they are released
// after this call (a second BuildClimb on the same walk rebuilds them from in.Solids).
func BuildClimb(in *Input, w *Walk, around float64) *Climb {
	cols := w.cols
	if cols == nil {
		cols = buildColumns(in.Solids, w.X0, w.Y0, Cell, w.N)
	}
	w.cols = nil
	n := w.N
	nn := n * n
	F := make([]bool, nn)
	for c := range F {
		F[c] = w.Floor[c] && !math.IsNaN(float64(w.Z[c]))
	}
	dist, idx := raster.EDT(raster.Grid[bool]{W: n, H: n, Pix: F}, raster.Grid[float32]{}, raster.Grid[int32]{})
	base := make([]float32, nn)
	for c := range base {
		if k := idx.Pix[c]; k >= 0 && F[k] {
			base[c] = w.Z[k]
		}
	}
	// cut.py gathers where(F, z, 0) at the nearest floor cell, which is this base; then a 5 x 5 median.
	ground := raster.Median5(raster.Grid[float32]{W: n, H: n, Pix: base}, raster.Grid[float32]{}).Pix

	b32 := float32(Step)
	ok := make([]uint8, len(cols.Z))
	open := raster.Erode(raster.Grid[bool]{W: n, H: n, Pix: F}, raster.Rect(3, 3), raster.Grid[bool]{}).Pix
	for c := 0; c < nn; c++ {
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			over := cols.Z[q] - base[c]
			beside := abs32(over) <= b32 && float64(dist.Pix[c])*Cell <= around
			things := over > b32 && !F[c]
			edge := F[c] && abs32(over) <= b32
			if (beside || things || edge) && cols.Flg[q]&flUp != 0 && cols.C[q] >= float32(Air) {
				ok[q] = 1
			}
			// Beside the floor, a cell that is open to the air and within a step of it starts the camera.
			if open[c] && abs32(over) <= b32 {
				ok[q] = 2
			}
		}
	}
	climbFlood(in.Solids, w.X0, w.Y0, Cell, n, cols, ok, Boost, int(Player/Cell), Air)
	top := make([]float32, nn)
	for c := 0; c < nn; c++ {
		top[c] = float32(math.NaN())
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			if ok[q] == 3 {
				top[c] = cols.Z[q]
				break
			}
		}
		if F[c] {
			top[c] = w.Z[c]
		}
	}
	dOut := dist.Pix // scaled in place, after the rules that read it in cells
	for c := range dOut {
		dOut[c] *= Cell
	}
	return &Climb{Top: top, Base: base, Floor: F, Dist: dOut, Ground: ground}
}

// upSpan is one upright wall over a cell: the heights it spans.
type upSpan struct{ lo, hi float32 }

// climbFlood is climb.cpp's climb: ok 1 = may be entered, 2 = start; 3 = got there. most is the
// most the camera rises or falls at one step, gap the cells it crosses in one go, air the least
// opening under a lid it passes. The surfaces are read from cols (CSR), ok is per surface.
func climbFlood(tris []Tri, x0, y0, cell float64, n int, cols *Columns, ok []uint8, most float64, gap int, air float64) {
	// Upright walls, collected per cell: the cell's list is the walls in order (one entry of
	// consecutive duplicates skipped, as climb.cpp does), then grouped by cell.
	type entry struct {
		c      int32
		lo, hi float32
	}
	var entries []entry
	nc := n * n
	lastLo := make([]float32, nc)
	lastHi := make([]float32, nc)
	hasLast := make([]bool, nc)
	for _, p := range tris {
		e, f := sub(p[1], p[0]), sub(p[2], p[0])
		nrm := cross(e, f)
		l := norm(nrm)
		hl := math.Hypot(nrm[0], nrm[1])
		if l < 1e-9 || math.Abs(nrm[2])/l > .1 {
			continue
		}
		ux, uy := -nrm[1]/hl, nrm[0]/hl
		var t [3]float64
		lo, hi := 1e18, -1e18
		for k := 0; k < 3; k++ {
			t[k] = p[k][0]*ux + p[k][1]*uy
			lo = math.Min(lo, t[k])
			hi = math.Max(hi, t[k])
		}
		N := int(math.Ceil((hi-lo)/(.4*cell))) + 1
		for s := 0; s <= N; s++ {
			w := lo + (hi-lo)*float64(s)/float64(N)
			z0, z1 := 1e18, -1e18
			var X, Y float64
			c := 0
			for k := 0; k < 3; k++ {
				m := (k + 1) % 3
				g := t[m] - t[k]
				if math.Abs(g) < 1e-9 {
					continue
				}
				r := (w - t[k]) / g
				if r < -1e-9 || r > 1+1e-9 {
					continue
				}
				z := p[k][2] + r*(p[m][2]-p[k][2])
				z0 = math.Min(z0, z)
				z1 = math.Max(z1, z)
				X += p[k][0] + r*(p[m][0]-p[k][0])
				Y += p[k][1] + r*(p[m][1]-p[k][1])
				c++
			}
			if c == 0 || z1-z0 < 1 {
				continue
			}
			a := int(math.Floor((X/float64(c) - x0) / cell))
			b := int(math.Floor((Y/float64(c) - y0) / cell))
			if a < 0 || b < 0 || a >= n || b >= n {
				continue
			}
			ci := b*n + a
			if !hasLast[ci] || float64(lastLo[ci]) > z0 || float64(lastHi[ci]) < z1 {
				entries = append(entries, entry{int32(ci), float32(z0), float32(z1)})
				lastLo[ci], lastHi[ci], hasLast[ci] = float32(z0), float32(z1), true
			}
		}
	}
	// Group the entries by cell (counting sort, order kept).
	start := make([]int32, nc+1)
	for _, en := range entries {
		start[en.c+1]++
	}
	for c := 0; c < nc; c++ {
		start[c+1] += start[c]
	}
	spans := make([]upSpan, len(entries))
	fill := make([]int32, nc)
	copy(fill, start[:nc])
	for _, en := range entries {
		spans[fill[en.c]] = upSpan{en.lo, en.hi}
		fill[en.c]++
	}
	shut := func(c int, h float64) bool {
		for _, u := range spans[start[c]:start[c+1]] {
			if float64(u.lo) < h && float64(u.hi) > h {
				return true
			}
		}
		return false
	}
	const over = 2.0 // the camera's height above a surface
	var todo []int32
	for q := range ok {
		if ok[q] == 2 {
			ok[q] = 3
			todo = append(todo, int32(q))
		}
	}
	D := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for h := 0; h < len(todo); h++ {
		q := todo[h]
		c := cellOf(cols, q)
		i, j := c%n, c/n
		za := float64(cols.Z[q])
		la := za + float64(cols.C[q])
		for _, d := range D {
			for g := 1; g <= gap; g++ {
				a, b := i+d[0]*g, j+d[1]*g
				if a < 0 || b < 0 || a >= n || b >= n {
					break
				}
				e := b*n + a
				for p := cols.Off[e]; p < cols.Off[e+1]; p++ {
					if ok[p] != 1 {
						continue
					}
					zb := float64(cols.Z[p])
					hh := math.Max(za, zb) + over
					if math.Abs(zb-za) > most || hh-over+air > math.Min(la, zb+float64(cols.C[p])) {
						continue
					}
					blockedAt := false
					for m := 0; m <= g && !blockedAt; m++ {
						blockedAt = shut((j+d[1]*m)*n+i+d[0]*m, hh)
					}
					if blockedAt {
						continue
					}
					ok[p] = 3
					todo = append(todo, p)
				}
			}
		}
	}
}

// cellOf is the cell that owns surface q (binary search over the CSR offsets).
func cellOf(cols *Columns, q int32) int {
	lo, hi := 0, cols.N*cols.N-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if cols.Off[mid] <= q {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}
