package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/objects.py split() and standing(): which triangles hang together. Nothing here is
// drawn differently; the pieces decide what border.go keeps whole and what is a detail of the ground.

// Units of the things rules (objects.py).
const (
	Big   = 330.0 // units: the largest compact thing (a truck)
	Small = 13.0  // units: smaller things are details of the ground
	Flat  = 13.0  // units: flatter things are details of the ground too
	Low   = 72.0  // units: the bottom of a thing that stands there, on the ground or on another one
)

// Pieces are the triangles joined at their corners, of one material (objects.split).
type Pieces struct {
	Of      []int32      // piece of every triangle
	Lo, Hi  [][3]float32 // box of every piece
	Compact []bool       // the box is at most Big across in x and y
	Plant   []bool       // one of its triangles has a leafy material
}

// vertexKey is a corner rounded to 1/8 unit (np.round(pos * 8)) with the material it belongs to.
type vertexKey struct {
	x, y, z int32
	m       int32
}

// SplitPieces joins triangles that share a corner and a material. leafy is per material. Corners are
// matched after rounding to 1/8 unit, as the research program does, so a crate whose corner touches
// the ground of another material is not joined to it.
func SplitPieces(geo orthodraw.Geometry, leafy []bool) *Pieces {
	n := len(geo.Mat)
	ids := make(map[vertexKey]int32, 2*n)
	corner := make([]int32, 3*n)
	for t := 0; t < n; t++ {
		for c := 0; c < 3; c++ {
			p := geo.Pos[9*t+3*c:]
			k := vertexKey{
				x: int32(math.RoundToEven(float64(p[0]) * 8)),
				y: int32(math.RoundToEven(float64(p[1]) * 8)),
				z: int32(math.RoundToEven(float64(p[2]) * 8)),
				m: geo.Mat[t],
			}
			id, ok := ids[k]
			if !ok {
				id = int32(len(ids))
				ids[k] = id
			}
			corner[3*t+c] = id
		}
	}
	parent := make([]int32, len(ids))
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
	for t := 0; t < n; t++ {
		a, b, c := corner[3*t], corner[3*t+1], corner[3*t+2]
		parent[find(b)] = find(a)
		parent[find(c)] = find(a)
	}
	// number the pieces in order of their first triangle
	label := make(map[int32]int32)
	p := &Pieces{Of: make([]int32, n)}
	for t := 0; t < n; t++ {
		r := find(corner[3*t])
		l, ok := label[r]
		if !ok {
			l = int32(len(label))
			label[r] = l
			p.Lo = append(p.Lo, [3]float32{1e9, 1e9, 1e9})
			p.Hi = append(p.Hi, [3]float32{-1e9, -1e9, -1e9})
			p.Plant = append(p.Plant, false)
		}
		p.Of[t] = l
		for c := 0; c < 3; c++ {
			v := geo.Pos[9*t+3*c:]
			for k := 0; k < 3; k++ {
				p.Lo[l][k] = min(p.Lo[l][k], v[k])
				p.Hi[l][k] = max(p.Hi[l][k], v[k])
			}
		}
		if leafy[geo.Mat[t]] {
			p.Plant[l] = true
		}
	}
	p.Compact = make([]bool, len(p.Lo))
	for i := range p.Lo {
		ext := max(p.Hi[i][0]-p.Lo[i][0], p.Hi[i][1]-p.Lo[i][1])
		p.Compact[i] = float64(ext) <= Big
	}
	return p
}

// Standing is objects.standing(): the compact pieces that stand on the ground, as true per piece.
// Roofs, plants and slabs of ground are not things. The floor is looked up at the middle of the box.
func Standing(p *Pieces, w *Walk, h *Heights) []bool {
	out := make([]bool, len(p.Lo))
	for i := range out {
		lo, hi := p.Lo[i], p.Hi[i]
		ext := [3]float64{float64(hi[0] - lo[0]), float64(hi[1] - lo[1]), float64(hi[2] - lo[2])}
		short := math.Min(ext[0], ext[1])
		slab := short > 120 && ext[2] < .2*short
		cx := (float64(lo[0]) + float64(hi[0])) / 2
		cy := (float64(lo[1]) + float64(hi[1])) / 2
		k := walkCell(w, cx, cy)
		base := float64(h.Base[k])
		out[i] = p.Compact[i] && ext[2] <= Big && !p.Plant[i] && !slab && short >= Small && ext[2] >= Flat &&
			float64(lo[2]) <= base+Low && float64(hi[2]) >= base-4
	}
	return out
}

// walkCell is the grid index (row-major, row 0 south) of a world position, clamped to the grid.
func walkCell(w *Walk, x, y float64) int {
	i := clampInt(int(math.Floor((x-w.X0)/Cell)), 0, w.N-1)
	j := clampInt(int(math.Floor((y-w.Y0)/Cell)), 0, w.N-1)
	return j*w.N + i
}

// Uncut is objects.uncut(): the picture where dark walls are drawn though nothing was cut above
// them, at 4 px per radar px. l holds the heights of the call (with or without the free mask). things
// is nil for the first call (compact things only); the second call passes the standing things and
// keeps the open containers too.
//
// top is the open-cut height frame of the whole map (l.Top at 4 px per radar px). It reads the scene,
// the view and the scale of l, never its heights or walk, so both calls of a map get the same frame:
// the first call takes it when top is nil and returns it, and the caller passes it to the second call.
// The frame is kept only as its heights: the other arrays of the frame are released.
func Uncut(l *Level, pc *Pieces, things []bool, top []float32) ([]bool, []float32) {
	sh := l.ShootGeometry(Box{0, 0, 1024, 1024}, 4)
	if top == nil {
		top = l.Top(Box{0, 0, 1024, 1024}, 4)
	}
	l.Work.dropTop() // the open-cut frame of Top is a whole-map frame that nothing else reads; top keeps its heights
	w, h := sh.W, sh.H
	C := pieceOf(sh, pc)
	some := make([]bool, w*h)
	roof := make([]bool, w*h)
	for i := range some {
		some[i] = sh.ID[i] >= 0 && sh.NZ[i] > 0
		roof[i] = top[i]-sh.Z[i] < 1
	}
	room := andAll(sh.Inside, some, roof)
	var a []bool
	if things == nil {
		a = andAll(room, lookup(withFalse(pc.Compact), C))
	} else {
		t := andAll(some, not(sh.Inside), lookup(withFalse(things), C))
		for i := 0; i < max(int(16/l.In.Scale), 1); i++ {
			t = raster.Dilate(raster.Grid[bool]{W: w, H: h, Pix: t}, raster.Rect(3, 3), raster.Grid[bool]{}).Pix
		}
		lab, st := raster.Components(raster.Grid[bool]{W: w, H: h, Pix: room}, 8, raster.Grid[int32]{}, nil)
		hit := make([]bool, len(st))
		for i, g := range t {
			if g && lab.Pix[i] > 0 {
				hit[lab.Pix[i]] = true
			}
		}
		a = make([]bool, w*h)
		for i := range a {
			a[i] = hit[lab.Pix[i]] && sh.Over[i] <= Step && sh.Dist[i] <= Around
		}
	}
	for i := 0; i < 3; i++ {
		a = raster.Dilate(raster.Grid[bool]{W: w, H: h, Pix: a}, raster.Rect(3, 3), raster.Grid[bool]{}).Pix
	}
	return andAll(a, or(room, not(sh.Inside))), top
}
