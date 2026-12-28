package orthodraw

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// View is a rectangle of the map in world units: W x H pixels of Upp units each, row 0 at the north
// edge Y1, column 0 at X0.
//
// X0, Y1 are the origin of the whole picture (the map's): every pixel centre is at
// X0 + (Col0+x+.5)*Upp and Y1 - (Row0+y+.5)*Upp. A view that shows part of the picture sets Col0 and
// Row0 (whole px, supersampled as the view is), so every projection is the same bits as in the whole
// picture: the coordinates are shifted by whole numbers only.
type View struct {
	X0, Y1, Upp float64
	W, H        int
	Col0, Row0  int
}

// Cut is the height above which nothing is seen, per cell: H holds GH rows of GW cells, row 0 at the
// south edge GY, cells Cell units wide from (GX, GY).
type Cut struct {
	H            []float32
	GW, GH       int
	GX, GY, Cell float64
}

// Frame holds one rendered view. RGBA is W x H x 4 (alpha 255 where something opaque is seen, 0 where
// nothing is), Z the height of what is seen (-1e9 for nothing), NZ its up component (negative: a back
// side) and ID the triangle seen (-1 for nothing). Its slices are reused by the next Render.
type Frame struct {
	W, H int
	RGBA []uint8
	Z    []float32
	NZ   []float32
	ID   []int32
}

const noZ = -1e9

func (f *Frame) size(w, h int) {
	n := w * h
	f.W, f.H = w, h
	f.RGBA = resize(f.RGBA, 4*n)
	f.Z = resize(f.Z, n)
	f.NZ = resize(f.NZ, n)
	f.ID = resize(f.ID, n)
}

func resize[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// Render draws the view. The result is the research renderer's picture: the nearest opaque triangle per
// pixel (ties: the lower triangle index), alpha tested ones only where their alpha passes, cut and
// back sides as there, and see-through triangles laid over the opaque colour in height order.
//
// It works in two passes. The first finds for every pixel the triangle that is seen (depth and alpha
// only, no colour); the second shades that one triangle per pixel. See-through fragments are shaded in
// the first pass and blended at the end.
func (s *Scene) Render(v View, cut *Cut, f *Frame) {
	s.render(v, cut, f, true)
}

// RenderGeometry is Render without the colours: ID, Z and NZ are exactly those of Render, and RGBA is
// left clear. It is for the callers that read only what is seen and its height (the cut and the
// masks of a map): the alpha test still reads the colour texture's alpha, as it decides what is seen.
func (s *Scene) RenderGeometry(v View, cut *Cut, f *Frame) {
	s.render(v, cut, f, false)
}

// render is Render (shade) or RenderGeometry (!shade).
func (s *Scene) render(v View, cut *Cut, f *Frame, shade bool) {
	if s.minUpp > 0 && v.Upp < s.minUpp*(1-1e-9) {
		panic(fmt.Sprintf("orthodraw: a view at %g units per px is finer than the scene was made for (%g): its fine mip levels were dropped", v.Upp, s.minUpp))
	}
	f.size(v.W, v.H)
	if v.H <= 2*bandRows {
		s.renderRows(v, cut, f, shade)
		return
	}
	// A whole-map view keeps the setups of all its triangles alive while it is drawn. Drawn in bands
	// of rows, only the triangles of one band have setups at a time. A band is a view of the rows of f
	// (the same bits: every pixel is drawn from the same triangles, and its overlays are blended in
	// the same order), so the bands are sub-slices of f and nothing is copied.
	for r := 0; r < v.H; r += bandRows {
		h := min(bandRows, v.H-r)
		bv := v
		bv.Row0 += r
		bv.H = h
		a, b := r*v.W, (r+h)*v.W
		sub := Frame{W: v.W, H: h, RGBA: f.RGBA[4*a : 4*b], Z: f.Z[a:b], NZ: f.NZ[a:b], ID: f.ID[a:b]}
		s.renderRows(bv, cut, &sub, shade)
	}
}

// bandRows is the height of the bands a view taller than two of them is drawn in (see render).
const bandRows = 512

// renderRows is render for a view that f holds exactly: f is sized to v.
func (s *Scene) renderRows(v View, cut *Cut, f *Frame, shade bool) {
	s.gather(v)
	for i := range f.Z {
		f.Z[i] = noZ
		f.ID[i] = -1
		f.NZ[i] = 0
	}
	clear(f.RGBA)
	colCut := make([]int32, v.W)
	for x := range colCut {
		colCut[x] = int32(cutIndex(v.X0+(float64(v.Col0+x)+.5)*v.Upp, cut.GX, cut.Cell, cut.GW))
	}
	rowCut := make([]int32, v.H)
	for y := range rowCut {
		rowCut[y] = int32(cutIndex(v.Y1-(float64(v.Row0+y)+.5)*v.Upp, cut.GY, cut.Cell, cut.GH))
	}
	s.over = s.over[:0]
	for k := range s.setups {
		s.pass1(&s.setups[k], v, f, cut, colCut, rowCut, shade)
	}
	if shade {
		s.shadeVisible(v, f)
		s.blendOverlays(f)
		return
	}
	for i, t := range f.ID {
		if t >= 0 {
			f.NZ[i] = s.nz[t]
		}
	}
}

// ReleaseView drops the setups and see-through fragments of the last Render. Each Render rebuilds them,
// so this only frees memory: a whole-map view keeps one setup per triangle in it, which a block does not need.
func (s *Scene) ReleaseView() {
	s.setups = nil
	s.over = nil
}

// gather lists the triangles whose box meets the view, once each, with their setup in the view.
func (s *Scene) gather(v View) {
	s.stampID++
	if s.stampID == 0 {
		clear(s.stamp)
		s.stampID = 1
	}
	s.setups = s.setups[:0]
	// the shown part, one px wider on every side so that rounding never drops a triangle at its edge
	x0 := v.X0 + float64(v.Col0-1)*v.Upp
	x1 := v.X0 + float64(v.Col0+v.W+1)*v.Upp
	yHigh := v.Y1 - float64(v.Row0-1)*v.Upp
	yLow := v.Y1 - float64(v.Row0+v.H+1)*v.Upp
	i0, i1 := cellRange(x0, x1, s.ox, s.nx)
	j0, j1 := cellRange(yLow, yHigh, s.oy, s.ny)
	g := &s.geo
	for j := j0; j <= j1; j++ {
		for i := i0; i <= i1; i++ {
			c := j*s.nx + i
			for _, t := range s.cellTris[s.cellStart[c]:s.cellStart[c+1]] {
				if s.stamp[t] == s.stampID {
					continue
				}
				s.stamp[t] = s.stampID
				lx, hx, ly, hy := bounds(g.Pos[9*int(t) : 9*int(t)+9])
				if hx < x0 || lx > x1 || hy < yLow || ly > yHigh {
					continue
				}
				su, ok := s.setupFor(t, v)
				if !ok {
					continue
				}
				s.slot[t] = int32(len(s.setups))
				s.setups = append(s.setups, su)
			}
		}
	}
}

// cutIndex is the cell of a coordinate, clamped, as the research renderer computes it (truncating).
func cutIndex(p, org, cell float64, n int) int {
	c := int((p - org) / cell)
	return min(max(c, 0), n-1)
}

// setupFor projects a triangle into the view and works out its texture levels of detail. It is not
// drawn when it is degenerate in the view.
func (s *Scene) setupFor(t int32, v View) (setup, bool) {
	g := &s.geo
	p := g.Pos[9*int(t) : 9*int(t)+9]
	// In px of the whole picture, never of the shown part: subtracting Col0 and Row0 here would round
	// the last bits differently for every block and band, and where two surfaces lie at the same
	// height that picks another one. bary adds them to the pixel instead, which is exact.
	ax := (float64(p[0]) - v.X0) / v.Upp
	ay := (v.Y1 - float64(p[1])) / v.Upp
	bx := (float64(p[3]) - v.X0) / v.Upp
	by := (v.Y1 - float64(p[4])) / v.Upp
	cx := (float64(p[6]) - v.X0) / v.Upp
	cy := (v.Y1 - float64(p[7])) / v.Upp
	det := (bx-ax)*(cy-ay) - (cx-ax)*(by-ay)
	if math.Abs(det) < 1e-9 {
		return setup{}, false
	}
	su := setup{t: t, ax: ax, ay: ay, bx: bx, by: by, cx: cx, cy: cy, det: det}
	if g.UV == nil {
		return su, true
	}
	q := g.UV[6*int(t) : 6*int(t)+6]
	su.has = q[0] == q[0]
	if !su.has {
		return su, true
	}
	m := &s.mats[g.Mat[t]]
	if m.Color < 0 {
		return su, true
	}
	// Area of the texture triangle per area of the picture triangle: the level that keeps texels one pixel.
	d1 := float64(q[2]-q[0]) * float64(q[5]-q[1])
	d2 := float64(q[4]-q[0]) * float64(q[3]-q[1])
	d := math.Abs(d1-d2) / math.Abs(det)
	tx := &s.tex[m.Color]
	su.lod = lodOf(d, m.SU*m.SV, tx.levels[0])
	if m.Color2 >= 0 {
		su.lod2 = lodOf(d, m.SU2*m.SV2, s.tex[m.Color2].levels[0])
	}
	return su, true
}

func lodOf(d float64, scale float32, top level) float32 {
	sc := float64(float32(math.Abs(float64(scale))))
	return float32(.5 * math.Log2(d*sc*float64(top.w)*float64(top.h)+1e-20))
}

// bary gives the barycentric weights of the pixel centre (x, y), counted in the whole picture, in the
// triangle of su.
func (su *setup) bary(x, y int) (u, v, w float64, ok bool) {
	X := float64(x) + .5 - su.ax
	Y := float64(y) + .5 - su.ay
	v = (X*(su.cy-su.ay) - (su.cx-su.ax)*Y) / su.det
	w = ((su.bx-su.ax)*Y - X*(su.by-su.ay)) / su.det
	u = 1 - v - w
	ok = u >= -1e-9 && v >= -1e-9 && w >= -1e-9
	return
}

// pass1 finds, for every pixel the triangle covers, its depth, and keeps the nearest opaque one (on
// an exact tie the lower triangle index). Alpha tested fragments pass their alpha test here, so the depth
// they write is the one the research renderer writes. See-through fragments are collected.
// shade false leaves out the see-through fragments, which only the colours need.
func (s *Scene) pass1(su *setup, view View, f *Frame, cut *Cut, colCut, rowCut []int32, shade bool) {
	t := su.t
	p := s.geo.Pos[9*int(t) : 9*int(t)+9]
	m := &s.mats[s.geo.Mat[t]]
	W, H := f.W, f.H
	col, line := view.Col0, view.Row0
	xa := int(math.Max(0, math.Ceil(math.Min(su.ax, math.Min(su.bx, su.cx))-.5)-float64(col)))
	xb := int(math.Min(float64(W-1), math.Floor(math.Max(su.ax, math.Max(su.bx, su.cx))-.5)-float64(col)))
	ya := int(math.Max(0, math.Ceil(math.Min(su.ay, math.Min(su.by, su.cy))-.5)-float64(line)))
	yb := int(math.Min(float64(H-1), math.Floor(math.Max(su.ay, math.Max(su.by, su.cy))-.5)-float64(line)))
	for y := ya; y <= yb; y++ {
		row := y * W
		for x := xa; x <= xb; x++ {
			u, v, w, ok := su.bary(col+x, line+y)
			if !ok {
				continue
			}
			z := float32(u*float64(p[2]) + v*float64(p[5]) + w*float64(p[8]))
			i := row + x
			if m.Kind == KindSeeThrough {
				if z <= f.Z[i]-.5 {
					continue
				}
				gj := int(rowCut[y])
				if z > cut.H[gj*cut.GW+int(colCut[x])] {
					continue
				}
				if shade {
					s.over = append(s.over, overlay{pix: int32(i), t: t, z: z, c: s.colour(t, su, u, v, w)})
				}
				continue
			}
			// Nearer wins; on an exact tie the lower triangle index, which the research renderer draws first.
			if !(z > f.Z[i] || (z == f.Z[i] && t < f.ID[i])) {
				continue
			}
			if z > cut.H[int(rowCut[y])*cut.GW+int(colCut[x])] {
				continue
			}
			if m.Kind == KindAlphaTest && s.colour(t, su, u, v, w)[3] < m.Cutoff*255 {
				continue
			}
			f.Z[i] = z
			f.ID[i] = t
		}
	}
}

// shadeVisible colours each pixel from the triangle that won it in pass1.
func (s *Scene) shadeVisible(v View, f *Frame) {
	W := f.W
	for i, t := range f.ID {
		if t < 0 {
			continue
		}
		su := &s.setups[s.slot[t]]
		x, y := i%W, i/W
		u, vv, w, _ := su.bary(v.Col0+x, v.Row0+y)
		c := s.colour(t, su, u, vv, w)
		o := 4 * i
		for a := 0; a < 3; a++ {
			f.RGBA[o+a] = uint8(math.Max(0, math.Min(float64(c[a]), 255)))
		}
		f.RGBA[o+3] = 255
		f.NZ[i] = s.nz[t]
	}
}

// blendOverlays lays the see-through fragments over the opaque colour, nearest first, in pixel order.
func (s *Scene) blendOverlays(f *Frame) {
	slices.SortFunc(s.over, func(a, b overlay) int {
		if a.pix != b.pix {
			return cmp.Compare(a.pix, b.pix)
		}
		if a.z != b.z {
			return cmp.Compare(a.z, b.z)
		}
		return cmp.Compare(a.t, b.t)
	})
	for _, o := range s.over {
		i := int(o.pix)
		if o.z <= f.Z[i]-.5 || f.ID[i] < 0 {
			continue
		}
		a := o.c[3] / 255
		for k := 0; k < 3; k++ {
			px := &f.RGBA[4*i+k]
			val := float32(*px) + (o.c[k]-float32(*px))*a
			*px = uint8(math.Max(0, math.Min(float64(val), 255)))
		}
	}
}

// colour is the shaded colour of triangle t at barycentric weights u, v, w: texture, the second layer
// with its mask, the object's colour, its own paint and the vertex colour, as the research renderer
// multiplies them. Alpha is the colour texture's (or 255).
func (s *Scene) colour(t int32, su *setup, u, v, w float64) [4]float32 {
	g := &s.geo
	m := &s.mats[g.Mat[t]]
	c := [4]float32{m.R * 255, m.G * 255, m.B * 255, 255}
	var q []float32
	if su.has {
		q = g.UV[6*int(t) : 6*int(t)+6]
	}
	if su.has && m.Color >= 0 {
		U := float32(u*float64(q[0]) + v*float64(q[2]) + w*float64(q[4]))
		V := float32(u*float64(q[1]) + v*float64(q[3]) + w*float64(q[5]))
		s.tex[m.Color].sample(U*m.SU+m.OU, V*m.SV+m.OV, su.lod, &c)
		if m.Color2 >= 0 {
			var d, e [4]float32
			s.tex[m.Color2].sample(U*m.SU2+m.OU2, V*m.SV2+m.OV2, su.lod2, &d)
			var f float32
			if g.Blend != nil {
				bl := g.Blend[12*int(t) : 12*int(t)+12]
				f = float32((u*float64(bl[0]) + v*float64(bl[4]) + w*float64(bl[8])) / 255)
			}
			if m.Mask >= 0 {
				const sm = float32(.15)
				s.tex[m.Mask].sample(U*m.SU+m.OU, V*m.SV+m.OV, su.lod, &e)
				f = min(max((f*(1+2*sm)-e[0]/255)/(2*sm), 0), 1)
			}
			n := 3
			if m.Paint == -2 {
				n = 4
			}
			for a := 0; a < n; a++ {
				c[a] += (d[a] - c[a]) * f
			}
		}
		c[0] *= m.R
		c[1] *= m.G
		c[2] *= m.B
	}
	if g.Tint != nil {
		T := g.Tint[3*int(t) : 3*int(t)+3]
		if int(T[0])+int(T[1])+int(T[2]) < 765 {
			f := m.Amount
			if m.Paint == -2 {
				f *= c[3] / 255
			}
			if m.Paint >= 0 && su.has {
				var e [4]float32
				pu := float32((u*float64(q[0])+v*float64(q[2])+w*float64(q[4]))*float64(m.SU) + float64(m.OU))
				pv := float32((u*float64(q[1])+v*float64(q[3])+w*float64(q[5]))*float64(m.SV) + float64(m.OV))
				s.tex[m.Paint].sample(pu, pv, su.lod, &e)
				f *= e[0] / 255
			}
			for a := 0; a < 3; a++ {
				c[a] *= 1 + (float32(T[a])/255-1)*f
			}
		}
	}
	if g.Col != nil {
		G := g.Col[12*int(t) : 12*int(t)+12]
		for a := 0; a < 3; a++ {
			c[a] = float32(float64(c[a]) * ((u*float64(G[a]) + v*float64(G[4+a]) + w*float64(G[8+a])) / 255))
		}
	}
	return c
}
