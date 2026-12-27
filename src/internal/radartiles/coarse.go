package radartiles

import (
	"math"
)

// Port of radar/native/flood.cpp and of the reach part of flood.py and ladders.py: the coarse flood
// of the walkable ground over 16 unit tiles, run twice (half a tile apart) and again with the
// landings of every ladder it reaches.

// ftri is a triangle of the coarse flood with its unit normal and its height range.
type ftri struct {
	a, b, c [3]float64
	n       [3]float64
	z0, z1  float64
}

// surface is one walkable height of a tile (flood.cpp Surf): the height, the normal's z, the sample
// point it was found at, and the node id.
type surface struct {
	z, nz, x, y float64
	id          int32
}

// hitZ is a triangle hit over a sample point.
type hitZ struct{ z, nz float64 }

// coarseFlood is one run of the coarse flood over a rectangle of tiles.
type coarseFlood struct {
	tris     []ftri
	bins     [][]int32
	nx, ny   int
	x0, y0   float64
	tile     float64
	cosmax   float64
	tanmax   float64
	surf     [][]surface
	done     []bool
	nodeZ    []surface // the surface of every node id (x, y and z, nz)
	seen     []bool
	hitsBuf  []hitZ
	stepUp   float64
	headUp   float64
	jumpUp   float64
	seeded   int
	outTiles [][4]float64
}

// tiles is flood.tiles: the coarse flood from the seeds over the tiles of area (x0, y0) of nx x ny
// tiles. It returns the tile centres and heights of the ground it reaches, crouch jumps included,
// and the number of seeds that stood on the ground.
func tiles(tris []Tri, seeds [][3]float64, x0, y0 float64, nx, ny int, tile float64) ([][3]float64, int) {
	f := &coarseFlood{nx: nx, ny: ny, x0: x0, y0: y0, tile: tile,
		cosmax: math.Cos(Slope * math.Pi / 180), stepUp: Step, headUp: Head, jumpUp: Jump}
	f.tanmax = math.Sqrt(1/(f.cosmax*f.cosmax) - 1)
	f.build(tris)
	f.run(seeds)
	out := make([][3]float64, len(f.outTiles))
	for i, t := range f.outTiles {
		out[i] = [3]float64{x0 + (t[0]+.5)*tile, y0 + (t[1]+.5)*tile, t[2]}
	}
	return out, f.seeded
}

func (f *coarseFlood) build(tris []Tri) {
	f.tris = make([]ftri, 0, len(tris))
	f.bins = make([][]int32, f.nx*f.ny)
	for _, p := range tris {
		t := ftri{a: p[0], b: p[1], c: p[2]}
		t.n = cross(sub(t.b, t.a), sub(t.c, t.a))
		l := norm(t.n)
		if l < 1e-9 {
			f.tris = append(f.tris, t) // stored, never binned (its index still counts)
			continue
		}
		for k := range t.n {
			t.n[k] /= l
		}
		t.z0 = min3(t.a[2], t.b[2], t.c[2])
		t.z1 = max3(t.a[2], t.b[2], t.c[2])
		id := int32(len(f.tris))
		f.tris = append(f.tris, t)
		i0 := max(0, f.cx(min3(t.a[0], t.b[0], t.c[0])))
		i1 := min(f.nx-1, f.cx(max3(t.a[0], t.b[0], t.c[0])))
		j0 := max(0, f.cy(min3(t.a[1], t.b[1], t.c[1])))
		j1 := min(f.ny-1, f.cy(max3(t.a[1], t.b[1], t.c[1])))
		for j := j0; j <= j1; j++ {
			for i := i0; i <= i1; i++ {
				f.bins[j*f.nx+i] = append(f.bins[j*f.nx+i], id)
			}
		}
	}
	f.surf = make([][]surface, f.nx*f.ny)
	f.done = make([]bool, f.nx*f.ny)
}

func (f *coarseFlood) cx(x float64) int { return int(math.Floor((x - f.x0) / f.tile)) }
func (f *coarseFlood) cy(y float64) int { return int(math.Floor((y - f.y0) / f.tile)) }

// surfaces returns the walkable heights of tile (i, j), found once from five sample points (the
// centre first, then four points off it: clutter on the centre must not lose the tile).
func (f *coarseFlood) surfaces(i, j int) []surface {
	q := j*f.nx + i
	if f.done[q] {
		return f.surf[q]
	}
	f.done[q] = true
	off := [5][2]float64{{0, 0}, {-.3, -.3}, {.3, -.3}, {-.3, .3}, {.3, .3}}
	for _, o := range off {
		x := f.x0 + (float64(i)+.5+o[0])*f.tile
		y := f.y0 + (float64(j)+.5+o[1])*f.tile
		hs := f.hitsBuf[:0]
		for _, id := range f.bins[q] {
			t := &f.tris[id]
			if math.Abs(t.n[2]) < 1e-3 {
				continue
			}
			d1 := (t.b[0]-t.a[0])*(y-t.a[1]) - (t.b[1]-t.a[1])*(x-t.a[0])
			d2 := (t.c[0]-t.b[0])*(y-t.b[1]) - (t.c[1]-t.b[1])*(x-t.b[0])
			d3 := (t.a[0]-t.c[0])*(y-t.c[1]) - (t.a[1]-t.c[1])*(x-t.c[0])
			if (d1 < 0 || d2 < 0 || d3 < 0) && (d1 > 0 || d2 > 0 || d3 > 0) {
				continue
			}
			// The faces are oriented: a face that points down is no ground (drop 2).
			hs = append(hs, hitZ{t.a[2] - (t.n[0]*(x-t.a[0])+t.n[1]*(y-t.a[1]))/t.n[2], t.n[2]})
		}
		f.hitsBuf = hs
		stdSort(hs, func(a, b hitZ) bool { return a.z < b.z })
		for k := range hs {
			if hs[k].nz < f.cosmax {
				continue
			}
			m := k + 1
			for m < len(hs) && hs[m].z < hs[k].z+2 { // the same surface twice
				m++
			}
			if m < len(hs) && hs[m].z < hs[k].z+f.headUp {
				continue
			}
			if m < len(hs) && hs[m].nz > 0 { // inside a solid or a player clip
				continue
			}
			dup := false
			for _, s := range f.surf[q] {
				if math.Abs(s.z-hs[k].z) < 12 {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			s := surface{z: hs[k].z, nz: hs[k].nz, x: x, y: y, id: int32(len(f.nodeZ))}
			f.surf[q] = append(f.surf[q], s)
			f.nodeZ = append(f.nodeZ, s)
			f.seen = append(f.seen, false)
		}
	}
	return f.surf[q]
}

// blocked reports whether a triangle crosses the segment p-q (the two-sided test of flood.cpp).
func (f *coarseFlood) blocked(p, q [3]float64) bool {
	i0 := max(0, f.cx(math.Min(p[0], q[0])))
	i1 := min(f.nx-1, f.cx(math.Max(p[0], q[0])))
	j0 := max(0, f.cy(math.Min(p[1], q[1])))
	j1 := min(f.ny-1, f.cy(math.Max(p[1], q[1])))
	d := sub(q, p)
	zlo, zhi := math.Min(p[2], q[2]), math.Max(p[2], q[2])
	for j := j0; j <= j1; j++ {
		for i := i0; i <= i1; i++ {
			for _, id := range f.bins[j*f.nx+i] {
				t := &f.tris[id]
				if t.z1 < zlo || t.z0 > zhi {
					continue
				}
				e1, e2 := sub(t.b, t.a), sub(t.c, t.a)
				h := cross(d, e2)
				a := dot(e1, h)
				if math.Abs(a) < 1e-9 {
					continue
				}
				s := sub(p, t.a)
				u := dot(s, h) / a
				if u < 0 || u > 1 {
					continue
				}
				k := cross(s, e1)
				v := dot(d, k) / a
				if v < 0 || u+v > 1 {
					continue
				}
				w := dot(e2, k) / a
				if w >= 0 && w <= 1 {
					return true
				}
			}
		}
	}
	return false
}

// run is the flood itself: seeds select the surface under each spawn, then a breadth-first walk
// goes from tile to tile over the surfaces that are walkable from one to the next.
func (f *coarseFlood) run(seeds [][3]float64) {
	type item struct {
		i, j int
		id   int32
	}
	var todo []item
	for _, sd := range seeds {
		i, j := f.cx(sd[0]), f.cy(sd[1])
		if i < 0 || j < 0 || i >= f.nx || j >= f.ny {
			continue
		}
		best := int32(-1)
		bd := 1e9
		for _, s := range f.surfaces(i, j) { // a spawn may float above its ground
			d := sd[2] - s.z
			if d > -24 && d < 100 && math.Abs(d) < bd {
				bd = math.Abs(d)
				best = s.id
			}
		}
		if best < 0 {
			continue
		}
		f.seeded++
		if !f.seen[best] {
			f.seen[best] = true
			todo = append(todo, item{i, j, best})
		}
	}
	D := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for h := 0; h < len(todo); h++ {
		c := todo[h]
		a := f.nodeZ[c.id]
		f.outTiles = append(f.outTiles, [4]float64{float64(c.i), float64(c.j), a.z, a.nz})
		for _, d := range D {
			i, j := c.i+d[0], c.j+d[1]
			if i < 0 || j < 0 || i >= f.nx || j >= f.ny {
				continue
			}
			fs := f.surfaces(i, j)
			landing := -1e9 // a fall ends on the first ground below
			for _, b := range fs {
				if b.z <= a.z+f.stepUp {
					landing = math.Max(landing, b.z)
				}
			}
			for _, b := range fs {
				if f.seen[b.id] {
					continue
				}
				dist := math.Hypot(b.x-a.x, b.y-a.y)
				lim := f.stepUp
				dz := b.z - a.z
				if a.nz < .99 || b.nz < .99 {
					lim = math.Max(lim, dist*f.tanmax)
				}
				ok := math.Abs(dz) <= lim || (dz > 0 && dz <= f.jumpUp) || (dz < 0 && b.z == landing && -dz <= f.jumpUp)
				if !ok {
					continue
				}
				hi := math.Max(a.z, b.z)
				px := -(b.y - a.y) / dist * f.tile * .44
				py := (b.x - a.x) / dist * f.tile * .44
				wall := false
				for _, hh := range [3]float64{f.stepUp + 1, 36, f.headUp - 2} {
					for s := -1.0; s <= 1 && !wall; s++ {
						wall = f.blocked([3]float64{a.x + px*s, a.y + py*s, hi + hh}, [3]float64{b.x + px*s, b.y + py*s, hi + hh})
					}
				}
				if wall {
					continue
				}
				f.seen[b.id] = true
				todo = append(todo, item{i, j, b.id})
			}
		}
	}
}

// coarseRun is flood.reach's run for one seed set: two tile grids, half a tile apart, so a thin top
// one pass misses the other one hits. Their tiles are concatenated.
func coarseRun(in *Input, tris []Tri, seeds [][3]float64) ([][3]float64, error) {
	s, x, y := in.Scale, in.PosX, in.PosY
	var out [][3]float64
	for _, d := range [2]float64{0, Tile / 2} {
		ax0, ay0 := x-d, y-1024*s-d
		ax1, ay1 := x+1024*s, y
		nx := int(math.Ceil((ax1 - ax0) / Tile))
		ny := int(math.Ceil((ay1 - ay0) / Tile))
		got, seeded := tiles(tris, seeds, ax0, ay0, nx, ny, Tile)
		if seeded == 0 {
			return nil, errNoSpawn
		}
		out = append(out, got...)
	}
	return out, nil
}

// ladderFlood is ladders.flood: the reach from the spawns; then, for every ladder group the flood
// reaches (a landing with flooded ground within 12 units in x and y and under a step in z), the
// landings it does not reach yet become seeds, and the flood runs again, until no group leads to
// anything new. It returns the flood with the ladders and the flood without them.
func ladderFlood(in *Input) (f, foot [][3]float64, err error) {
	// The reach uses the solids with player clips (flood.reach).
	seeds := in.Spawns
	first, err := coarseRun(in, in.Clips, seeds)
	if err != nil {
		return nil, nil, err
	}
	f = first
	used := make([]bool, len(in.Landings))
	for {
		var added [][3]float64
		for k, l := range in.Landings {
			if used[k] || len(l) == 0 {
				continue
			}
			mx, my := 0.0, 0.0
			for _, p := range l {
				mx += p[0]
				my += p[1]
			}
			mx /= float64(len(l))
			my /= float64(len(l))
			var near [][3]float64
			for _, q := range f {
				if math.Abs(q[0]-mx) < 200 && math.Abs(q[1]-my) < 200 {
					near = append(near, q)
				}
			}
			on := make([]bool, len(l))
			hit := false
			for i, p := range l {
				for _, q := range near {
					if math.Abs(p[0]-q[0]) <= 12 && math.Abs(p[1]-q[1]) <= 12 && math.Abs(p[2]-q[2]) < Step {
						on[i] = true
						hit = true
						break
					}
				}
			}
			if hit {
				used[k] = true
				for i, p := range l {
					if !on[i] {
						added = append(added, p)
					}
				}
			}
		}
		if len(added) == 0 {
			return f, first, nil
		}
		seeds = append(append([][3]float64{}, seeds...), added...)
		f, err = coarseRun(in, in.Clips, seeds)
		if err != nil {
			return nil, nil, err
		}
	}
}
