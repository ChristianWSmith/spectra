// Package orthodraw draws the textured radar picture: the map seen straight from above, every triangle
// textured and tinted, with a cut height per place so that roofs and upper storeys over the floor are
// left out. It is the Go port of the research renderer's native ortho step (radar/native/ortho.cpp) and
// of the picture steps around it in make.py (relief, shrinking) and tiles.py (half size).
//
// The package takes plain slices and small structs: geometry as flat arrays, the material table, the
// textures as RGBA bytes. It reads no files and imports no other package of this module. Everything
// runs on one goroutine; a Scene keeps reusable buffers, so it must not be used by two callers at once.
package orthodraw

import (
	"fmt"
	"math"
)

// Material kinds, as in the research renderer.
const (
	KindOpaque     = 0 // drawn; the nearest one wins
	KindAlphaTest  = 1 // drawn where its colour alpha reaches Cutoff
	KindSeeThrough = 2 // laid over what is drawn below, by its alpha
	KindNotDrawn   = 3 // never drawn
)

// Material is one entry of the material table. Index -1 in Color, Color2, Mask or Paint means none.
// Paint: -1 paints everywhere, -2 paints by the alpha of the colour textures, >= 0 paints by that texture.
type Material struct {
	Color, Color2, Mask, Kind int32
	SU, SV, OU, OV            float32 // texture scale and offset of Color (and Mask, and Paint's fallback)
	SU2, SV2, OU2, OV2        float32 // the same for Color2
	R, G, B                   float32 // the object's colour, 0..1
	Cutoff                    float32 // alpha test threshold, 0..1
	Paint                     int32
	Amount                    float32 // strength of the object's own paint
}

// Texture is an RGBA picture, row-major, top row first. The smaller mips are made by the Scene.
type Texture struct {
	Pix  []uint8 // 4 bytes per pixel
	W, H int
}

// Geometry is the triangle soup. Triangle t has its corners at Pos[9t:9t+9] (x y z per corner).
type Geometry struct {
	Pos   []float32 // 9 per triangle
	UV    []float32 // 6 per triangle (u v per corner); NaN u means no UV. Nil: none has UV.
	Col   []uint8   // 12 per triangle (RGBA per corner); nil: opaque white
	Blend []uint8   // 12 per triangle (RGBA per corner, the first channel is used); nil: zero
	Tint  []uint8   // 3 per triangle (the object's own paint, RGB); nil: none
	Mat   []int32   // material index per triangle
}

// level is one mip of a texture.
type level struct {
	w, h int
	pix  []uint8
}

// texture holds the mip chain of one Texture, level 0 the full picture.
type texture struct {
	levels []level
}

// Scene is the geometry prepared for drawing: textures with their mips, the normal of every triangle
// and the triangles binned into a coarse world grid, so that a view only looks at the triangles near it.
type Scene struct {
	geo  Geometry
	mats []Material
	tex  []texture
	nz   []float32 // up component of every triangle's normal, normalised (negative: its back is up)

	ox, oy       float64 // lower left corner of the grid
	nx, ny       int     // grid cells
	cellStart    []int32 // compact offsets: triangles of cell c are cellTris[cellStart[c]:cellStart[c+1]]
	cellTris     []int32
	stamp        []uint32 // per triangle: the last render that looked at it
	slot         []int32  // per triangle: its setup in the current render
	stampID      uint32
	setups       []setup
	over         []overlay
}

// binCell is the side of a grid cell in world units.
const binCell = 128.0

// setup is what a render needs about one triangle in the view: corners in pixels, its determinant and
// its texture levels of detail.
type setup struct {
	t                      int32
	ax, ay, bx, by, cx, cy float64
	det                    float64
	has                    bool
	lod, lod2              float32
}

// overlay is one see-through fragment, kept to be laid over the opaque picture afterwards.
type overlay struct {
	pix int32
	t   int32
	z   float32
	c   [4]float32 // colour, alpha 0..255
}

// NewScene validates the inputs and prepares the scene. The slices are not copied: the caller keeps them
// unchanged while the scene is in use.
func NewScene(geo Geometry, mats []Material, tex []Texture) (*Scene, error) {
	n := len(geo.Mat)
	if len(geo.Pos) != 9*n {
		return nil, fmt.Errorf("orthodraw: %d positions for %d triangles", len(geo.Pos), n)
	}
	if geo.UV != nil && len(geo.UV) != 6*n {
		return nil, fmt.Errorf("orthodraw: %d uv for %d triangles", len(geo.UV), n)
	}
	if geo.Col != nil && len(geo.Col) != 12*n {
		return nil, fmt.Errorf("orthodraw: %d colours for %d triangles", len(geo.Col), n)
	}
	if geo.Blend != nil && len(geo.Blend) != 12*n {
		return nil, fmt.Errorf("orthodraw: %d blends for %d triangles", len(geo.Blend), n)
	}
	if geo.Tint != nil && len(geo.Tint) != 3*n {
		return nil, fmt.Errorf("orthodraw: %d tints for %d triangles", len(geo.Tint), n)
	}
	s := &Scene{geo: geo, mats: mats, tex: make([]texture, len(tex))}
	for i, t := range tex {
		if len(t.Pix) != t.W*t.H*4 || t.W < 1 || t.H < 1 {
			return nil, fmt.Errorf("orthodraw: texture %d is %dx%d with %d bytes", i, t.W, t.H, len(t.Pix))
		}
		s.tex[i] = makeMips(t)
	}
	for i, m := range mats {
		for _, x := range []int32{m.Color, m.Color2, m.Mask, m.Paint} {
			if x >= int32(len(tex)) {
				return nil, fmt.Errorf("orthodraw: material %d uses texture %d of %d", i, x, len(tex))
			}
		}
	}
	for t, m := range geo.Mat {
		if m < 0 || int(m) >= len(mats) {
			return nil, fmt.Errorf("orthodraw: triangle %d has material %d of %d", t, m, len(mats))
		}
	}
	s.nz = make([]float32, n)
	s.stamp = make([]uint32, n)
	s.slot = make([]int32, n)
	s.bin()
	return s, nil
}

// makeMips builds the mip chain as the research renderer does: 2 x 2 box averages, rounded, edges clamped.
func makeMips(t Texture) texture {
	top := level{w: t.W, h: t.H, pix: t.Pix}
	out := texture{levels: []level{top}}
	for w, h := t.W, t.H; w > 1 || h > 1; {
		W, H := max(1, w/2), max(1, h/2)
		s := out.levels[len(out.levels)-1]
		o := make([]uint8, W*H*4)
		for y := 0; y < H; y++ {
			y0, y1 := min(2*y, h-1), min(2*y+1, h-1)
			for x := 0; x < W; x++ {
				x0, x1 := min(2*x, w-1), min(2*x+1, w-1)
				i00, i01 := (y0*w+x0)*4, (y0*w+x1)*4
				i10, i11 := (y1*w+x0)*4, (y1*w+x1)*4
				for c := 0; c < 4; c++ {
					sum := int(s.pix[i00+c]) + int(s.pix[i01+c]) + int(s.pix[i10+c]) + int(s.pix[i11+c])
					o[(y*W+x)*4+c] = uint8((sum + 2) / 4)
				}
			}
		}
		out.levels = append(out.levels, level{w: W, h: H, pix: o})
		w, h = W, H
	}
	return out
}

// bin puts every triangle that is drawn into the cells its bounds cover.
func (s *Scene) bin() {
	g := s.geo
	n := len(g.Mat)
	first := true
	var minX, minY, maxX, maxY float64
	for t := 0; t < n; t++ {
		s.nz[t] = normalUp(g.Pos[9*t : 9*t+9])
		if s.mats[g.Mat[t]].Kind == KindNotDrawn {
			continue
		}
		lx, hx, ly, hy := bounds(g.Pos[9*t : 9*t+9])
		if first {
			minX, maxX, minY, maxY = lx, hx, ly, hy
			first = false
		}
		minX, maxX = math.Min(minX, lx), math.Max(maxX, hx)
		minY, maxY = math.Min(minY, ly), math.Max(maxY, hy)
	}
	s.ox, s.oy = minX, minY
	s.nx, s.ny = 1, 1
	if !first {
		s.nx = int((maxX-minX)/binCell) + 1
		s.ny = int((maxY-minY)/binCell) + 1
	}
	cells := s.nx * s.ny
	count := make([]int32, cells+1)
	each := func(t int, f func(c int)) {
		lx, hx, ly, hy := bounds(g.Pos[9*t : 9*t+9])
		i0, i1 := cellRange(lx, hx, s.ox, s.nx)
		j0, j1 := cellRange(ly, hy, s.oy, s.ny)
		for j := j0; j <= j1; j++ {
			for i := i0; i <= i1; i++ {
				f(j*s.nx + i)
			}
		}
	}
	for t := 0; t < n; t++ {
		if s.mats[g.Mat[t]].Kind == KindNotDrawn {
			continue
		}
		each(t, func(c int) { count[c+1]++ })
	}
	for c := 0; c < cells; c++ {
		count[c+1] += count[c]
	}
	s.cellStart = count
	s.cellTris = make([]int32, count[cells])
	fill := make([]int32, cells)
	copy(fill, count[:cells])
	for t := 0; t < n; t++ {
		if s.mats[g.Mat[t]].Kind == KindNotDrawn {
			continue
		}
		each(t, func(c int) {
			s.cellTris[fill[c]] = int32(t)
			fill[c]++
		})
	}
}

// cellRange gives the grid cells along one axis, from origin org with cells cells, that a span of world
// units touches, clamped to the grid.
func cellRange(lo, hi, org float64, cells int) (int, int) {
	return clampCell(math.Floor((lo-org)/binCell), cells), clampCell(math.Floor((hi-org)/binCell), cells)
}

func clampCell(v float64, n int) int {
	return int(math.Max(0, math.Min(v, float64(n-1))))
}

// bounds gives the box of one triangle in world units.
func bounds(p []float32) (lx, hx, ly, hy float64) {
	lx = math.Min(float64(p[0]), math.Min(float64(p[3]), float64(p[6])))
	hx = math.Max(float64(p[0]), math.Max(float64(p[3]), float64(p[6])))
	ly = math.Min(float64(p[1]), math.Min(float64(p[4]), float64(p[7])))
	hy = math.Max(float64(p[1]), math.Max(float64(p[4]), float64(p[7])))
	return
}

// normalUp is the z component of the unit normal of a triangle, as the research renderer computes it.
func normalUp(p []float32) float32 {
	e1 := [3]float64{float64(p[3]) - float64(p[0]), float64(p[4]) - float64(p[1]), float64(p[5]) - float64(p[2])}
	e2 := [3]float64{float64(p[6]) - float64(p[0]), float64(p[7]) - float64(p[1]), float64(p[8]) - float64(p[2])}
	nz := e1[0]*e2[1] - e1[1]*e2[0]
	nx := e1[1]*e2[2] - e1[2]*e2[1]
	ny := e1[2]*e2[0] - e1[0]*e2[2]
	return float32(nz / (math.Sqrt(nx*nx+ny*ny+nz*nz) + 1e-20))
}

// sample reads a texture at (u, v) in texture units with the mip nearest to lod: bilinear, wrapped.
func (t *texture) sample(u, v, lod float32, out *[4]float32) {
	l := math.Round(float64(lod))
	l = math.Max(0, math.Min(l, float64(len(t.levels)-1)))
	lv := &t.levels[int(l)]
	w, h := lv.w, lv.h
	uu := (u-float32(math.Floor(float64(u))))*float32(w) - .5
	vv := (v-float32(math.Floor(float64(v))))*float32(h) - .5
	fx64, fy64 := math.Floor(float64(uu)), math.Floor(float64(vv))
	x, y := int(fx64), int(fy64)
	fx, fy := uu-float32(fx64), vv-float32(fy64)
	x0, x1 := wrap(x, w), wrap(x+1, w)
	y0, y1 := wrap(y, h), wrap(y+1, h)
	p := lv.pix
	i00, i01 := (y0*w+x0)*4, (y0*w+x1)*4
	i10, i11 := (y1*w+x0)*4, (y1*w+x1)*4
	for c := 0; c < 4; c++ {
		a := float32(p[i00+c])*(1-fx) + float32(p[i01+c])*fx
		b := float32(p[i10+c])*(1-fx) + float32(p[i11+c])*fx
		out[c] = a*(1-fy) + b*fy
	}
}

func wrap(a, n int) int {
	a %= n
	if a < 0 {
		a += n
	}
	return a
}
