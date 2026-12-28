package radartiles

import (
	"math"
)

// Port of radar/native/column.cpp: the surfaces over every fine cell, the upright faces that
// stop a walk, and the flood of the fine grid from the coarse ground. The surfaces are kept
// compact: cell c owns the surfaces Off[c] .. Off[c+1]-1 (lowest first, at most Surf of them), so
// cells without ground cost nothing (the research code padded every cell to Surf slots).

// Flag bits of a surface.
const (
	flUp    = 1 // the normal's z is above 0 (N > 0 in the research code)
	flSteep = 2 // the normal's z is at least cosLim (N >= COS)
)

// Columns are the exposed surfaces of the grid, in CSR form.
type Columns struct {
	N   int       // the grid is N x N cells
	Off []int32   // cell c holds surfaces Off[c] .. Off[c+1]-1; len N*N+1
	Z   []float32 // height of the surface
	C   []float32 // air above it, to the next surface (1e6 when none)
	Flg []uint8   // flUp, flSteep
}

// hit is one surface over a point: its height and the normal's z.
type hit struct{ z, nz float64 }

// colTri is a triangle with its unit normal, for the column search.
type colTri struct {
	a, b, c [3]float64
	n       [3]float64
}

// buildColumns returns the exposed surfaces of every cell (flood.columns): per cell the up-facing
// ground with air above it, lowest first; an up-facing surface whose next surface above also faces
// up is buried inside a solid and is skipped; surfaces closer than 1 unit are the same. Triangles
// with a nearly horizontal normal (|n.z| < 1e-3) are no surfaces at all. Bins are a counting sort.
func buildColumns(tris []Tri, x0, y0, cell float64, n int) *Columns {
	bx := int(math.Ceil(float64(n)*cell/bin)) + 1
	by := int(math.Ceil(float64(n)*cell/bin)) + 1
	tr := make([]colTri, 0, len(tris))
	rng := make([][4]int32, 0, len(tris)) // i0, i1, j0, j1 per triangle in tr
	for _, p := range tris {
		e, f := sub(p[1], p[0]), sub(p[2], p[0])
		nr := cross(e, f)
		l := norm(nr)
		if l < 1e-9 || math.Abs(nr[2])/l < 1e-3 {
			continue
		}
		for k := range nr {
			nr[k] /= l
		}
		t := colTri{a: p[0], b: p[1], c: p[2], n: nr}
		i0 := max(0, int(math.Floor((min3(t.a[0], t.b[0], t.c[0])-x0)/bin)))
		i1 := min(bx-1, int(math.Floor((max3(t.a[0], t.b[0], t.c[0])-x0)/bin)))
		j0 := max(0, int(math.Floor((min3(t.a[1], t.b[1], t.c[1])-y0)/bin)))
		j1 := min(by-1, int(math.Floor((max3(t.a[1], t.b[1], t.c[1])-y0)/bin)))
		tr = append(tr, t)
		rng = append(rng, [4]int32{int32(i0), int32(i1), int32(j0), int32(j1)})
	}
	// counting sort of the triangle ids into bins
	start := make([]int32, bx*by+1)
	for _, r := range rng {
		for j := r[2]; j <= r[3]; j++ {
			for i := r[0]; i <= r[1]; i++ {
				start[int(j)*bx+int(i)+1]++
			}
		}
	}
	for b := 0; b < bx*by; b++ {
		start[b+1] += start[b]
	}
	ids := make([]int32, start[bx*by])
	fill := make([]int32, bx*by)
	copy(fill, start[:bx*by])
	for id, r := range rng {
		for j := r[2]; j <= r[3]; j++ {
			for i := r[0]; i <= r[1]; i++ {
				b := int(j)*bx + int(i)
				ids[fill[b]] = int32(id)
				fill[b]++
			}
		}
	}

	cols := &Columns{N: n, Off: make([]int32, n*n+1)}
	cols.Z = make([]float32, 0, 2*n*n)
	cols.C = make([]float32, 0, 2*n*n)
	cols.Flg = make([]uint8, 0, 2*n*n)
	var hs []hit
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			// The sample point is nudged off the cell centre so that it misses shared edges.
			x := x0 + (float64(i)+.5)*cell + .0137
			y := y0 + (float64(j)+.5)*cell + .0119
			hs = hs[:0]
			b := int((y-y0)/bin)*bx + int((x-x0)/bin)
			for _, id := range ids[start[b]:start[b+1]] {
				t := &tr[id]
				d1 := (t.b[0]-t.a[0])*(y-t.a[1]) - (t.b[1]-t.a[1])*(x-t.a[0])
				d2 := (t.c[0]-t.b[0])*(y-t.b[1]) - (t.c[1]-t.b[1])*(x-t.b[0])
				d3 := (t.a[0]-t.c[0])*(y-t.c[1]) - (t.a[1]-t.c[1])*(x-t.c[0])
				if (d1 < 0 || d2 < 0 || d3 < 0) && (d1 > 0 || d2 > 0 || d3 > 0) {
					continue
				}
				hs = append(hs, hit{t.a[2] - (t.n[0]*(x-t.a[0])+t.n[1]*(y-t.a[1]))/t.n[2], t.n[2]})
			}
			stdSort(hs, func(a, b hit) bool { return a.z < b.z })
			k := 0
			for s := 0; s < len(hs) && k < Surf; s++ {
				if hs[s].nz <= 0 {
					continue
				}
				m := s + 1
				for m < len(hs) && hs[m].z < hs[s].z+1 { // the same surface twice
					m++
				}
				if m < len(hs) && hs[m].nz > 0 { // buried
					continue
				}
				if k > 0 && hs[s].z < float64(cols.Z[len(cols.Z)-1]+1) {
					continue
				}
				c := float32(1e6)
				if m < len(hs) {
					c = float32(hs[m].z - hs[s].z)
				}
				var f uint8 = flUp
				if float32(hs[s].nz) >= float32(cosLim) {
					f |= flSteep
				}
				cols.Z = append(cols.Z, float32(hs[s].z))
				cols.C = append(cols.C, c)
				cols.Flg = append(cols.Flg, f)
				k++
			}
			cols.Off[j*n+i+1] = int32(len(cols.Z))
		}
	}
	return cols
}

// barriers returns, per surface, the top of an upright face a player standing on that surface
// bumps into: the face must cross the player's body (between step and head height above it). NaN
// where none does. Upright means |n.z| <= .1 in the unnormalised normal. With off nil the cells
// hold one surface each (surface c is cell c) and zs is the height per cell.
func barriers(tris []Tri, x0, y0, cell float64, n int, off []int32, zs []float32, step, head float64) []float32 {
	bar := make([]float32, len(zs))
	for i := range bar {
		bar[i] = float32(math.NaN())
	}
	span := func(c int) (int, int) {
		if off == nil {
			return c, c + 1
		}
		return int(off[c]), int(off[c+1])
	}
	for _, p := range tris {
		e, f := sub(p[1], p[0]), sub(p[2], p[0])
		nr := cross(e, f)
		l := norm(nr)
		hl := math.Hypot(nr[0], nr[1])
		if l < 1e-9 || math.Abs(nr[2])/l > .1 {
			continue
		}
		ux, uy := -nr[1]/hl, nr[0]/hl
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
			if c == 0 {
				continue
			}
			a := int(math.Floor((X/float64(c) - x0) / cell))
			b := int(math.Floor((Y/float64(c) - y0) / cell))
			if a < 0 || b < 0 || a >= n || b >= n {
				continue
			}
			s0, s1 := span(b*n + a)
			for q := s0; q < s1; q++ {
				if z1 > float64(zs[q])+step+1 && z0 < float64(zs[q])+head-2 && !(float64(bar[q]) >= z1) {
					bar[q] = float32(z1)
				}
			}
		}
	}
	return bar
}

// growItem is a flooded surface: its cell and its index.
type growItem struct{ c, s int32 }

// grow floods the fine cells from the coarse ground: ok 2 is a seed (its surface is set to 3 and
// spreads to the four neighbours' surfaces that are 1 (near flooded ground) and within step of it).
// A surface with a barrier on it is reached but not walked on: 4. Seeds on a barrier become 1.
// After grow, 3 is flooded, 4 reached with a barrier, 1 never reached.
func grow(cols *Columns, bar []float32, ok []uint8, step float32) {
	n := cols.N
	queue := make([]growItem, 0, 1024)
	for c := 0; c < n*n; c++ {
		for s := cols.Off[c]; s < cols.Off[c+1]; s++ {
			if ok[s] == 2 {
				if !math.IsNaN(float64(bar[s])) {
					ok[s] = 1
					continue
				}
				ok[s] = 3
				queue = append(queue, growItem{int32(c), s})
			}
		}
	}
	D := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for h := 0; h < len(queue); h++ {
		it := queue[h]
		i, j := int(it.c)%n, int(it.c)/n
		for _, d := range D {
			a, b := i+d[0], j+d[1]
			if a < 0 || b < 0 || a >= n || b >= n {
				continue
			}
			p := b*n + a
			for t := cols.Off[p]; t < cols.Off[p+1]; t++ {
				if ok[t] == 1 && abs32(cols.Z[t]-cols.Z[it.s]) <= step {
					if !math.IsNaN(float64(bar[t])) {
						ok[t] = 4
						continue
					}
					ok[t] = 3
					queue = append(queue, growItem{int32(p), t})
				}
			}
		}
	}
}

func min3(a, b, c float64) float64 { return math.Min(a, math.Min(b, c)) }
func max3(a, b, c float64) float64 { return math.Max(a, math.Max(b, c)) }
