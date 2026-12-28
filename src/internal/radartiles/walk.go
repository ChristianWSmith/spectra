package radartiles

import (
	"errors"
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// errNoSpawn is returned when no spawn stands on the ground.
var errNoSpawn = errors.New("radartiles: no spawn on the ground")

// BuildWalk is flood.grid: the walkable floor of one level on the 2 unit grid, from the coarse
// flood of the spawns (reach, with the ladders), grown over the fine cells, then the roofs, the
// thin strips, the cracks, the lids of hollow things and the one-sided sheets taken out or added.
// Row 0 is the south edge. The columns it built are kept on the Walk for BuildClimb, which
// releases them after its one use.
func BuildWalk(in *Input) (*Walk, error) {
	s := in.Scale
	x0, y0 := in.PosX, in.PosY-1024*s
	n := size(s)
	nn := n * n
	cols := buildColumns(in.Solids, x0, y0, Cell, n)
	S := len(cols.Z)
	bar := barriers(in.Solids, x0, y0, Cell, n, cols.Off, cols.Z, Step, Head)
	f, foot, err := reach(in)
	if err != nil {
		return nil, err
	}
	ok := seeded(cols, f, in.Z0, in.Z1, x0, y0)
	grow(cols, bar, ok, float32(Step))
	fl, met := make([]bool, S), make([]bool, S)
	for q, v := range ok {
		fl[q], met[q] = v == 3, v == 4
	}
	if len(f) > len(foot) {
		// Ground only a ladder leads to never hides a floor one can walk to: a roof over rooms goes, a platform stays.
		ok = seeded(cols, foot, in.Z0, in.Z1, x0, y0)
		grow(cols, bar, ok, float32(Step))
		extra := make([]bool, S)
		e := make([]bool, nn)
		h := make([]float32, nn)
		for c := 0; c < nn; c++ {
			for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
				if fl[q] && ok[q] != 3 {
					extra[q] = true
					e[c] = true
					h[c] = cols.Z[q] // the last such surface: the highest
				}
			}
		}
		lab, nl := pieces(h, e, n, Step)
		under := underRoof(cols, ok, n)
		sz := make([]int, nl+1)
		for _, l := range lab {
			sz[l]++
		}
		count := make([]int, nl+1)
		for c := 0; c < nn; c++ {
			if under[c] {
				count[lab[c]]++
			}
		}
		roof := make([]bool, nl+1)
		for l := 1; l <= nl; l++ {
			roof[l] = float64(count[l]) > .3*float64(max(sz[l], 1))
		}
		roof[0] = false
		roofCell := make([]bool, nn)
		for c := range roofCell {
			roofCell[c] = roof[lab[c]]
		}
		cut := dilate3(roofCell, n)
		for c := 0; c < nn; c++ {
			for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
				if extra[q] && roofCell[c] {
					fl[q] = false
				}
				if cut[c] && ok[q] != 4 {
					met[q] = false
				}
			}
		}
	}
	// A player is 32 units wide: a separate strip of floor too narrow for that lies behind a fence.
	anyFl := anySurf(cols, fl)
	part, np := components4(anyFl, n)
	w := int(30 / Cell)
	wide := raster.Erode(maskOf(anyFl, n), raster.Rect(w, w), raster.Grid[bool]{})
	real := make([]bool, np+1)
	for c := 0; c < nn; c++ {
		if wide.Pix[c] && part[c] > 0 {
			real[part[c]] = true
		}
	}
	for c := 0; c < nn; c++ {
		keep := real[part[c]]
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			fl[q] = fl[q] && keep
		}
	}
	anyFl = anySurf(cols, fl)
	grownFl := dilate3(anyFl, n)
	for c := 0; c < nn; c++ {
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			met[q] = met[q] && grownFl[c]
		}
	}
	// The surface each cell stands on: the highest that is floor or fence.
	floor, fence := make([]bool, nn), make([]bool, nn)
	z, ztop := make([]float32, nn), make([]float32, nn)
	for c := 0; c < nn; c++ {
		sel := int32(-1)
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			if fl[q] || met[q] {
				sel = q
			}
		}
		if sel < 0 {
			z[c], ztop[c] = float32(math.NaN()), float32(math.NaN())
			continue
		}
		floor[c], fence[c] = fl[sel], met[sel]
		z[c], ztop[c] = cols.Z[sel], bar[sel]
	}
	base := nearestFloorHeight(floor, z, n)
	// has: a surface above the ground (top) with air over it at least AIR; zt the lowest such.
	has := make([]bool, nn)
	zt := make([]float32, nn)
	b32 := float32(Step)
	for c := 0; c < nn; c++ {
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			if cols.Z[q] >= base[c]-b32 && cols.C[q] >= float32(Air) && !(cols.Z[q] < base[c]+b32 && cols.C[q] < 1e5) {
				has[c] = true
				zt[c] = cols.Z[q]
				break
			}
		}
	}
	solid := make([]bool, nn)
	for c := 0; c < nn; c++ {
		solid[c] = has[c] && zt[c] >= base[c]+b32 && !floor[c] && !fence[c]
	}
	side := dilate3(solid, n)
	for c := 0; c < nn; c++ {
		if fence[c] && side[c] {
			floor[c] = true
		}
		fence[c] = fence[c] && !side[c]
	}
	for c := 0; c < nn; c++ {
		switch {
		case floor[c]: // keeps z
		case fence[c]:
			z[c] = ztop[c]
		case has[c]:
			z[c] = zt[c]
		default:
			z[c] = float32(math.NaN())
		}
	}
	stop := barriers(in.Solids, x0, y0, Cell, n, nil, base, Step, Head)
	stopped := make([]bool, nn)
	for c := range stopped {
		stopped[c] = !math.IsNaN(float64(stop[c]))
	}
	crack := cracks(floor, z, n)
	stoppedNear := dilate3(stopped, n)
	for c := 0; c < nn; c++ {
		crack[c] = crack[c] && !floor[c] && !stoppedNear[c]
	}
	bodyCrack := body(in.Solids, crack, base, n, x0, y0)
	bodyNear := dilateRect(bodyCrack, n, 7)
	for c := 0; c < nn; c++ {
		crack[c] = crack[c] && !bodyNear[c]
		if crack[c] {
			floor[c] = true
			z[c] = base[c]
		}
	}
	// A one-sided sheet far above (cables, a roof) looks like the top of a solid. A solid has sides: a patch the
	// floor runs up to, with nothing at body height in it or around it, is floor.
	high := make([]bool, nn)
	for c := 0; c < nn; c++ {
		high[c] = !floor[c] && has[c] && zt[c]-base[c] > float32(Head) && !stopped[c]
	}
	lab, stats, nl := components4Stats(high, n)
	okLab := make([]bool, nl+1)
	for l := 1; l <= nl; l++ {
		okLab[l] = stats[l].Area*Cell*Cell < 20000
	}
	onLab := make([]bool, nn)
	for c := range onLab {
		onLab[c] = high[c] && okLab[lab[c]]
	}
	hitBody := body(in.Solids, onLab, base, n, x0, y0)
	hitCount := make([]int, nl+1)
	for c := range hitBody {
		if hitBody[c] {
			hitCount[lab[c]]++
		}
	}
	for l := 1; l <= nl; l++ {
		okLab[l] = okLab[l] && hitCount[l] == 0
	}
	okLab[0] = false
	// ring: the largest label in the 3x3 neighbourhood, for cells that are not high.
	ring := maxLabel3(lab, high, n)
	all := make([]int, nl+1)
	onFloor := make([]int, nl+1)
	post := make([]int, nl+1)
	for c := 0; c < nn; c++ {
		l := ring[c]
		all[l]++
		if floor[c] {
			onFloor[l]++
		}
		if stopped[c] {
			post[l]++
		}
	}
	for l := 1; l <= nl; l++ {
		den := .9 * float64(max(all[l], 1))
		okLab[l] = okLab[l] && float64(onFloor[l]) > den
		okLab[l] = okLab[l] && float64(post[l]) < .1*float64(max(all[l], 1))
	}
	okLab[0] = false
	for c := 0; c < nn; c++ {
		if okLab[lab[c]] {
			floor[c] = true
			z[c] = base[c]
		}
	}
	return &Walk{N: n, X0: x0, Y0: y0, Floor: floor, Z: z, Base: base, cols: cols}, nil
}

// reach is the walk's coarse flood with its ladders (ladders.flood over run), returning the
// flooded surfaces (with the ladders) and the flooded surfaces without them.
func reach(in *Input) (f, foot [][3]float64, err error) {
	return ladderFlood(in)
}

// underRoof is the closing (25 x 25) of the cells that have a floor surface, padded by Pad cells and
// cut back, as flood.grid's `under`.
func underRoof(cols *Columns, ok []uint8, n int) []bool {
	pn := n + 2*Pad
	src := raster.NewGrid[bool](pn, pn)
	for c := 0; c < n*n; c++ {
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			if ok[q] == 3 {
				src.Pix[(c/n+Pad)*pn+c%n+Pad] = true
				break
			}
		}
	}
	closed := raster.Close(src, raster.Rect(25, 25), raster.Grid[bool]{}, raster.Grid[bool]{})
	out := make([]bool, n*n)
	for c := range out {
		out[c] = closed.Pix[(c/n+Pad)*pn+c%n+Pad]
	}
	return out
}

// seeded is flood.grid's seeded(): per surface 1 near coarse flooded ground, 2 for the seed surface
// under each coarse point. A surface is good when it is steep and has head room.
func seeded(cols *Columns, pts [][3]float64, lo, hi, x0, y0 float64) []uint8 {
	n := cols.N
	ok := make([]uint8, len(cols.Z))
	r := int(math.Ceil(Near / Cell))
	good := func(q int32) bool { return cols.Flg[q]&flSteep != 0 && cols.C[q] >= float32(Head) }
	for _, p := range pts {
		if !(p[2] >= lo && p[2] < hi) {
			continue
		}
		i := int((p[0] - x0) / Cell) // truncation toward zero, as numpy's astype(int)
		j := int((p[1] - y0) / Cell)
		a, b := clampInt(j-r, 0, n), clampInt(j+r+1, 0, n)
		c, d := clampInt(i-r, 0, n), clampInt(i+r+1, 0, n)
		for jj := a; jj < b; jj++ {
			for ii := c; ii < d; ii++ {
				cell := jj*n + ii
				for q := cols.Off[cell]; q < cols.Off[cell+1]; q++ {
					if good(q) && math.Abs(float64(cols.Z[q])-p[2]) <= Near && ok[q] < 1 {
						ok[q] = 1
					}
				}
			}
		}
		if 0 <= j && j < n && 0 <= i && i < n {
			cell := j*n + i
			for q := cols.Off[cell]; q < cols.Off[cell+1]; q++ {
				if good(q) && math.Abs(float64(cols.Z[q])-p[2]) <= Step {
					ok[q] = 2
				}
			}
		}
	}
	return ok
}

// pieces labels the standing cells, split where the height jumps by jump or more. Labels are 1..k
// for the on cells (0 is off); cells join through their four neighbours when both are on and their
// heights differ by less than jump (flood.pieces).
func pieces(z []float32, on []bool, n int, jump float64) ([]int32, int) {
	parent := make([]int32, n*n)
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(a int32) int32 {
		for parent[a] != a {
			parent[a] = parent[parent[a]]
			a = parent[a]
		}
		return a
	}
	zz := func(c int) float32 {
		v := z[c]
		if math.IsNaN(float64(v)) {
			return -1e6
		}
		return v
	}
	link := func(a, b int) {
		if on[a] && on[b] && abs32(zz(a)-zz(b)) < float32(jump) {
			parent[find(int32(a))] = find(int32(b))
		}
	}
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			c := j*n + i
			if i+1 < n {
				link(c, c+1)
			}
			if j+1 < n {
				link(c, c+n)
			}
		}
	}
	lab := make([]int32, n*n)
	idOf := make([]int32, n*n) // root -> label, 0 = not yet numbered
	next := int32(0)
	for c := range lab {
		if !on[c] {
			continue
		}
		r := find(int32(c))
		if idOf[r] == 0 {
			next++
			idOf[r] = next
		}
		lab[c] = idOf[r]
	}
	return lab, int(next)
}

// nearestFloorHeight is z at the nearest floor cell of every cell (the distance transform's
// indices). With no floor at all the base is 0.
func nearestFloorHeight(floor []bool, z []float32, n int) []float32 {
	seed := raster.Grid[bool]{W: n, H: n, Pix: floor}
	_, idx := raster.EDT(seed, raster.Grid[float32]{}, raster.Grid[int32]{})
	base := make([]float32, n*n)
	for c := range base {
		if k := idx.Pix[c]; k >= 0 {
			base[c] = z[k]
		}
	}
	return base
}

// cracks marks the cells that sit between two floor cells, at most three cells apart in a line
// (directions: down, across, and the two diagonals), whose heights differ by no more than a step.
func cracks(floor []bool, z []float32, n int) []bool {
	out := make([]bool, n*n)
	dirs := [4][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			for _, d := range dirs {
				for f := 1; f <= 3; f++ {
					for t := 1; t <= 4-f; t++ {
						uy, ux := y+f*d[0], x+f*d[1]
						vy, vx := y-t*d[0], x-t*d[1]
						if uy < 0 || uy >= n || ux < 0 || ux >= n || vy < 0 || vy >= n || vx < 0 || vx >= n {
							continue
						}
						u, v := uy*n+ux, vy*n+vx
						if floor[u] && floor[v] && abs32(z[u]-z[v]) <= float32(Step) {
							out[y*n+x] = true
						}
					}
				}
			}
		}
	}
	return out
}

// body returns the cells of `on` that hold a surface of the triangles, however sloped, between
// step and head height above the base (flood.body). Each triangle is sampled at 9 points per on
// cell inside its box.
func body(tris []Tri, on []bool, base []float32, n int, x0, y0 float64) []bool {
	out := make([]bool, n*n)
	m := n + 1
	I := make([]int32, m*m)
	for y := 0; y < n; y++ {
		var run int32
		for x := 0; x < n; x++ {
			if on[y*n+x] {
				run++
			}
			I[(y+1)*m+x+1] = I[y*m+x+1] + run
		}
	}
	clip := func(v float64) int { return clampInt(int(math.Floor(v)), 0, n) }
	for _, p := range tris {
		lo0 := clip((min3(p[0][0], p[1][0], p[2][0])-x0)/Cell - 1)
		lo1 := clip((min3(p[0][1], p[1][1], p[2][1])-y0)/Cell - 1)
		hi0 := clampInt(int(math.Floor((max3(p[0][0], p[1][0], p[2][0])-x0)/Cell))+2, 0, n)
		hi1 := clampInt(int(math.Floor((max3(p[0][1], p[1][1], p[2][1])-y0)/Cell))+2, 0, n)
		cnt := I[hi1*m+hi0] - I[lo1*m+hi0] - I[hi1*m+lo0] + I[lo1*m+lo0]
		if cnt <= 0 {
			continue
		}
		nv := cross(sub(p[1], p[0]), sub(p[2], p[0]))
		if math.Abs(nv[2]) < 1e-3*norm(nv)+1e-9 {
			continue
		}
		for j := lo1; j < hi1; j++ {
			for i := lo0; i < hi0; i++ {
				if !on[j*n+i] {
					continue
				}
				for _, dx := range []float64{.1, .5, .9} {
					for _, dy := range []float64{.1, .5, .9} {
						x := x0 + (float64(i)+dx)*Cell
						y := y0 + (float64(j)+dy)*Cell
						var d [3]float64
						for e, ab := range [3][2]int{{0, 1}, {1, 2}, {2, 0}} {
							a, b := p[ab[0]], p[ab[1]]
							d[e] = (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
						}
						h := p[0][2] - (nv[0]*(x-p[0][0])+nv[1]*(y-p[0][1]))/nv[2] - float64(base[j*n+i])
						pos := d[0] >= 0 && d[1] >= 0 && d[2] >= 0
						neg := d[0] <= 0 && d[1] <= 0 && d[2] <= 0
						if (pos || neg) && h > Step+1 && h < Head-2 {
							out[j*n+i] = true
						}
					}
				}
			}
		}
	}
	return out
}

// anySurf marks the cells that have a surface with its flag set in fl.
func anySurf(cols *Columns, fl []bool) []bool {
	out := make([]bool, cols.N*cols.N)
	for c := range out {
		for q := cols.Off[c]; q < cols.Off[c+1]; q++ {
			if fl[q] {
				out[c] = true
				break
			}
		}
	}
	return out
}

func maskOf(pix []bool, n int) raster.Grid[bool] {
	return raster.Grid[bool]{W: n, H: n, Pix: pix}
}

func dilate3(pix []bool, n int) []bool {
	return raster.Dilate(maskOf(pix, n), raster.Rect(3, 3), raster.Grid[bool]{}).Pix
}

func dilateRect(pix []bool, n, side int) []bool {
	return raster.Dilate(maskOf(pix, n), raster.Rect(side, side), raster.Grid[bool]{}).Pix
}

func components4(pix []bool, n int) ([]int32, int) {
	lab, st := raster.Components(maskOf(pix, n), 4, raster.Grid[int32]{}, nil)
	return lab.Pix, len(st) - 1
}

func components4Stats(pix []bool, n int) ([]int32, []raster.Stat, int) {
	lab, st := raster.Components(maskOf(pix, n), 4, raster.Grid[int32]{}, nil)
	return lab.Pix, st, len(st) - 1
}

func clampInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

// maxLabel3 is the largest label in each 3 x 3 neighbourhood (cv2.dilate of the labels, outside the
// grid ignored); cells marked skip are 0 (the research code's ring).
func maxLabel3(lab []int32, skip []bool, n int) []int32 {
	out := make([]int32, n*n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			c := y*n + x
			if skip[c] {
				continue
			}
			var m int32
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					a, b := x+dx, y+dy
					if a >= 0 && a < n && b >= 0 && b < n && lab[b*n+a] > m {
						m = lab[b*n+a]
					}
				}
			}
			out[c] = m
		}
	}
	return out
}
