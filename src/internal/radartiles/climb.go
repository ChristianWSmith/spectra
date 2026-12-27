package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/native/climb.cpp and radar/climb.py: the camera that stays just above whatever is
// below the floor, and climbs at most Boost units at a time, again and again, blocked by upright
// walls and by ceilings.

// Climb is what the camera gets to, per cell (row 0 south): Top is the height of the lowest surface
// the camera reaches (NaN where it does not get; on a floor cell it is the floor's height), Base is
// the height of the nearest floor cell, and Floor is the walkable floor (floor and finite z).
type Climb struct {
	Top   []float32
	Base  []float32
	Floor []bool
}

// BuildClimb is climb.climb(place, around): around is the width (units) of ground beside the floor
// that is drawn at all.
func BuildClimb(in *Input, w *Walk, around float64) *Climb {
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
	Z, N, C := columns(in.Solids, w.X0, w.Y0, Cell, n, n, Surf)
	b32 := float32(Step)
	ok := make([]uint8, nn*Surf)
	open := raster.Erode(raster.Grid[bool]{W: n, H: n, Pix: F}, raster.Rect(3, 3), raster.Grid[bool]{}).Pix
	for c := 0; c < nn; c++ {
		for k := 0; k < Surf; k++ {
			q := c*Surf + k
			over := Z[q] - base[c]
			ground := abs32(over) <= b32 && float64(dist.Pix[c])*Cell <= around
			things := over > b32 && !F[c]
			edge := F[c] && abs32(over) <= b32
			if (ground || things || edge) && N[q] > 0 && C[q] >= float32(Air) {
				ok[q] = 1
			}
			// Beside the floor, a cell that is open to the air and within a step of it starts the camera.
			if open[c] && abs32(over) <= b32 {
				ok[q] = 2
			}
		}
	}
	climbFlood(in.Solids, w.X0, w.Y0, Cell, n, n, Surf, Z, C, ok, Boost, int(Player/Cell), Air)
	top := make([]float32, nn)
	for c := 0; c < nn; c++ {
		top[c] = float32(math.NaN())
		for k := 0; k < Surf; k++ {
			if ok[c*Surf+k] == 3 {
				top[c] = Z[c*Surf+k]
				break
			}
		}
		if F[c] {
			top[c] = w.Z[c]
		}
	}
	return &Climb{Top: top, Base: base, Floor: F}
}

// upSpan is one upright wall over a cell: the heights it spans.
type upSpan struct{ lo, hi float32 }

// climbFlood is climb.cpp's climb: ok 1 = may be entered, 2 = start; 3 = got there. most is the
// most the camera rises or falls at one step, gap the cells it crosses in one go, air the least
// opening under a lid it passes.
func climbFlood(tris []Tri, x0, y0, cell float64, nx, ny, K int, Z, C []float32, ok []uint8, most float64, gap int, air float64) {
	// Upright walls, collected per cell: the cell's list is the walls in order (one entry of
	// consecutive duplicates skipped, as climb.cpp does), then grouped by cell.
	type entry struct {
		c      int32
		lo, hi float32
	}
	var entries []entry
	nc := nx * ny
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
			if a < 0 || b < 0 || a >= nx || b >= ny {
				continue
			}
			ci := b*nx + a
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
	var todo []int
	for q := 0; q < nc*K; q++ {
		if ok[q] == 2 {
			ok[q] = 3
			todo = append(todo, q)
		}
	}
	D := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for h := 0; h < len(todo); h++ {
		q := todo[h]
		c := q / K
		i, j := c%nx, c/nx
		za := float64(Z[q])
		la := za + float64(C[q])
		for _, d := range D {
			for g := 1; g <= gap; g++ {
				a, b := i+d[0]*g, j+d[1]*g
				if a < 0 || b < 0 || a >= nx || b >= ny {
					break
				}
				e := b*nx + a
				for k := 0; k < K; k++ {
					p := e*K + k
					if ok[p] != 1 {
						continue
					}
					zb := float64(Z[p])
					hh := math.Max(za, zb) + over
					if math.Abs(zb-za) > most || hh-over+air > math.Min(la, zb+float64(C[p])) {
						continue
					}
					blockedAt := false
					for m := 0; m <= g && !blockedAt; m++ {
						blockedAt = shut((j+d[1]*m)*nx+i+d[0]*m, hh)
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
