package radartiles

import (
	"math"
)

// Port of radar/native/column.cpp: the surfaces over every fine cell, the upright faces that
// stop a walk, and the flood of the fine grid from the coarse ground.

// colTri is a triangle with its unit normal, for the column search.
type colTri struct {
	a, b, c [3]float64
	n       [3]float64
}

// hit is one surface over a point: its height and the normal's z.
type hit struct{ z, nz float64 }

// columns returns, per cell and per surface k (lowest first), the EXPOSED surfaces: Z the height,
// N the normal's z (up-facing > 0), C the air above it (to the next surface, 1e6 when none). Only
// up-facing ground with air above it is kept; an up-facing surface whose next surface above also
// faces up is buried in a solid and is skipped. Surfaces closer than 1 unit in height are the same.
// Triangles with a normal nearly horizontal (|n.z| < 1e-3) are not surfaces at all.
func columns(tris []Tri, x0, y0, cell float64, nx, ny, K int) (Z, N, C []float32) {
	bx := int(math.Ceil(float64(nx)*cell/bin)) + 1
	by := int(math.Ceil(float64(ny)*cell/bin)) + 1
	var tr []colTri
	bins := make([][]int32, bx*by)
	for _, p := range tris {
		e, f := sub(p[1], p[0]), sub(p[2], p[0])
		n := cross(e, f)
		l := norm(n)
		if l < 1e-9 || math.Abs(n[2])/l < 1e-3 {
			continue
		}
		for k := range n {
			n[k] /= l
		}
		t := colTri{a: p[0], b: p[1], c: p[2], n: n}
		i0 := max(0, int(math.Floor((min3(t.a[0], t.b[0], t.c[0])-x0)/bin)))
		i1 := min(bx-1, int(math.Floor((max3(t.a[0], t.b[0], t.c[0])-x0)/bin)))
		j0 := max(0, int(math.Floor((min3(t.a[1], t.b[1], t.c[1])-y0)/bin)))
		j1 := min(by-1, int(math.Floor((max3(t.a[1], t.b[1], t.c[1])-y0)/bin)))
		id := int32(len(tr))
		tr = append(tr, t)
		for j := j0; j <= j1; j++ {
			for k := i0; k <= i1; k++ {
				bins[j*bx+k] = append(bins[j*bx+k], id)
			}
		}
	}
	Z = make([]float32, nx*ny*K)
	N = make([]float32, nx*ny*K)
	C = make([]float32, nx*ny*K)
	var hs []hit
	for j := 0; j < ny; j++ {
		for i := 0; i < nx; i++ {
			q := (j*nx + i) * K
			for k := 0; k < K; k++ {
				Z[q+k] = float32(math.NaN())
			}
			// The sample point is nudged off the cell centre so that it misses shared edges.
			x := x0 + (float64(i)+.5)*cell + .0137
			y := y0 + (float64(j)+.5)*cell + .0119
			hs = hs[:0]
			for _, id := range bins[int((y-y0)/bin)*bx+int((x-x0)/bin)] {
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
			for s := 0; s < len(hs) && k < K; s++ {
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
				if k > 0 && hs[s].z < float64(Z[q+k-1]+1) {
					continue
				}
				Z[q+k] = float32(hs[s].z)
				N[q+k] = float32(hs[s].nz)
				if m < len(hs) {
					C[q+k] = float32(hs[m].z - hs[s].z)
				} else {
					C[q+k] = 1e6
				}
				k++
			}
		}
	}
	return Z, N, C
}

// barriers returns, per surface of Z (K per cell), the top of an upright face a player standing on
// that surface bumps into: the face must cross the player's body (between step and head height
// above it). NaN where none does. Upright means |n.z| <= .1 in the unnormalised normal.
func barriers(tris []Tri, x0, y0, cell float64, nx, ny, K int, Z []float32, step, head float64) []float32 {
	bar := make([]float32, nx*ny*K)
	for i := range bar {
		bar[i] = float32(math.NaN())
	}
	for _, p := range tris {
		e, f := sub(p[1], p[0]), sub(p[2], p[0])
		n := cross(e, f)
		l := norm(n)
		hl := math.Hypot(n[0], n[1])
		if l < 1e-9 || math.Abs(n[2])/l > .1 {
			continue
		}
		ux, uy := -n[1]/hl, n[0]/hl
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
			if a < 0 || b < 0 || a >= nx || b >= ny {
				continue
			}
			q := (b*nx + a) * K
			for k := 0; k < K && !math.IsNaN(float64(Z[q+k])); k++ {
				if z1 > float64(Z[q+k])+step+1 && z0 < float64(Z[q+k])+head-2 && !(float64(bar[q+k]) >= z1) {
					bar[q+k] = float32(z1)
				}
			}
		}
	}
	return bar
}

// grow floods the fine cells from the coarse ground: ok 2 is a seed (its surface is set to 3 and
// spreads to the four neighbours' surfaces that are 1 (near flooded ground) and within step of it).
// A surface with a barrier on it is reached but not walked on: 4. Seeds on a barrier become 1.
// After grow, 3 is flooded, 4 reached with a barrier, 1 never reached.
func grow(Z, bar []float32, ok []uint8, nx, ny, K int, step float32) {
	queue := make([]int, 0, 1024)
	n := nx * ny * K
	for q := 0; q < n; q++ {
		if ok[q] == 2 {
			if !math.IsNaN(float64(bar[q])) {
				ok[q] = 1
				continue
			}
			ok[q] = 3
			queue = append(queue, q)
		}
	}
	D := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for h := 0; h < len(queue); h++ {
		q := queue[h]
		c := q / K
		i, j := c%nx, c/nx
		for _, d := range D {
			a, b := i+d[0], j+d[1]
			if a < 0 || b < 0 || a >= nx || b >= ny {
				continue
			}
			p := (b*nx + a) * K
			for k := 0; k < K; k++ {
				if ok[p+k] == 1 && abs32(Z[p+k]-Z[q]) <= step {
					if !math.IsNaN(float64(bar[p+k])) {
						ok[p+k] = 4
						continue
					}
					ok[p+k] = 3
					queue = append(queue, p+k)
				}
			}
		}
	}
}

func min3(a, b, c float64) float64 { return math.Min(a, math.Min(b, c)) }
func max3(a, b, c float64) float64 { return math.Max(a, math.Max(b, c)) }
