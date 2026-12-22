package fpview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Scene is the geometry of one still: the world meshes (positions, UV0 and
// triangles, read in place, not copied), the per-triangle material index of
// each mesh (Mats[mesh][triangle]; a missing index draws in a neutral colour),
// and the material name per index (an empty name has no texture). A mesh
// without UVs, or a triangle whose indices fall outside its UV set, is drawn
// in its material's fallback colour. Texture decodes a material's base colour
// texture on demand; nil, or a nil result, means the fallback colour. It is
// called at most once per material per frame.
type Scene struct {
	Meshes  []source2.Mesh
	Mats    [][]uint16
	Names   []string
	Texture func(name string) *image.NRGBA
}

// Stats reports how much of the scene a frame used.
type Stats struct {
	Triangles         int // triangles drawn (after culling)
	TexturedTriangles int // drawn with a decoded texture
}

// sunDir is the fixed key light (two-sided Lambert with a 0.42 ambient floor).
var sunDir = normalize([3]float64{0.45, 0.30, 0.84})

// Render draws the scene from cam at the fixed still size.
func Render(s Scene, cam Camera) (*image.RGBA, Stats) {
	img, st, _ := RenderContext(context.Background(), s, cam)
	return img, st
}

// RenderContext is Render, abortable: ctx is checked between mesh
// iterations, and a cancelled ctx returns its error with no frame.
func RenderContext(ctx context.Context, s Scene, cam Camera) (*image.RGBA, Stats, error) {
	return renderFrameCtx(ctx, s, cam, Width, Height)
}

// pngEncoder is the still's PNG encoder. BestSpeed picks a faster deflate
// level than the default; the pixels are unchanged (lossless), only the
// compressed stream differs, so the decoded image is byte-equal to the
// default encoder's.
var pngEncoder = png.Encoder{CompressionLevel: png.BestSpeed}

// EncodePNG encodes a frame as PNG bytes.
func EncodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := pngEncoder.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// clipVert is a camera-space vertex carrying its UV, so clipping against the
// near plane keeps each corner's texture coordinate exact.
type clipVert struct {
	c    [3]float64
	u, v float64
}

// matState is a material's resolved draw state.
type matState struct {
	tex  *image.NRGBA
	base [3]float64
}

// renderFrame is Render at an arbitrary size (tests use small frames).
func renderFrame(s Scene, cam Camera, w, h int) (*image.RGBA, Stats) {
	img, st, _ := renderFrameCtx(context.Background(), s, cam, w, h)
	return img, st
}

// renderFrameCtx is renderFrame with cancellation between mesh iterations.
func renderFrameCtx(ctx context.Context, s Scene, cam Camera, w, h int) (*image.RGBA, Stats, error) {
	b := NewBasis(cam, w, h)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	depth := make([]float64, w*h) // 1/z; 0 = empty
	fillSky(img)

	// Materials resolve lazily: the texture is decoded on first use only.
	resolved := make([]bool, len(s.Names))
	states := make([]matState, len(s.Names))
	state := func(mat int) matState {
		if mat < 0 || mat >= len(states) {
			return matState{base: [3]float64{0.5, 0.5, 0.5}}
		}
		if !resolved[mat] {
			resolved[mat] = true
			states[mat].base = fallbackColor(s.Names[mat])
			if s.Texture != nil && s.Names[mat] != "" {
				states[mat].tex = s.Texture(s.Names[mat])
			}
		}
		return states[mat]
	}

	// Frustum side planes in camera space: a point is outside the right side
	// when x > z*tanH, and so on.
	tanV := float64(h) / 2 / b.Focal
	tanH := tanV * float64(w) / float64(h)

	var st Stats
	for mi := range s.Meshes {
		if err := ctx.Err(); err != nil {
			return nil, st, err
		}
		m := &s.Meshes[mi]
		for ti, t := range m.Triangles {
			var world [3][3]float64
			var cv [3]clipVert
			hasUV := len(m.UVs) > 0
			ok := true
			for k := 0; k < 3; k++ {
				vi := int(t[k])
				if vi < 0 || vi >= len(m.Vertices) {
					ok = false
					break
				}
				p := m.Vertices[vi]
				world[k] = [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}
				if hasUV && vi < len(m.UVs) {
					cv[k].u, cv[k].v = float64(m.UVs[vi][0]), float64(m.UVs[vi][1])
				} else {
					hasUV = false
				}
			}
			if !ok {
				continue
			}
			for k := 0; k < 3; k++ {
				cv[k].c = b.ToCamera(world[k])
			}
			if outsideFrustum(cv, tanH, tanV) {
				continue
			}
			mat := -1
			if mi < len(s.Mats) && ti < len(s.Mats[mi]) {
				mat = int(s.Mats[mi][ti])
			}
			ms := state(mat)
			useTex := ms.tex != nil && hasUV
			n := normalize(cross(sub(world[1], world[0]), sub(world[2], world[0])))
			lum := 0.42 + 0.58*math.Abs(dot(n, sunDir))
			drawn := false
			for _, poly := range clipNear(cv) {
				if drawPolygon(img, depth, b, poly, ms, useTex, lum) {
					drawn = true
				}
			}
			if drawn {
				st.Triangles++
				if useTex {
					st.TexturedTriangles++
				}
			}
		}
	}
	drawCrosshair(img)
	return img, st, nil
}

// Crosshair geometry, in pixels: the mark is centred on the frame centre, which
// is where the view axis projects. Each horizontal and vertical arm runs from
// crossReach pixels out to crossGap pixels from the centre, leaving the centre
// pixel itself clear, and is one pixel wide.
const (
	crossReach = 12
	crossGap   = 4
)

// crossColour is the mark's colour: opaque green.
var crossColour = color.RGBA{0, 255, 0, 255}

// drawCrosshair bakes the aim mark into the frame after the scene, so it sits
// on top of the geometry and is saved with the image. It depends only on the
// frame size, so it is deterministic for a given camera.
func drawCrosshair(img *image.RGBA) {
	b := img.Bounds()
	cx := b.Min.X + b.Dx()/2
	cy := b.Min.Y + b.Dy()/2
	put := func(x, y int) {
		if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
			return
		}
		o := img.PixOffset(x, y)
		img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = crossColour.R, crossColour.G, crossColour.B, crossColour.A
	}
	for d := crossGap; d <= crossReach; d++ {
		put(cx-d, cy)
		put(cx+d, cy)
		put(cx, cy-d)
		put(cx, cy+d)
	}
}

// outsideFrustum reports whether all three camera-space vertices lie beyond
// one side of the view frustum, or all behind the near plane.
func outsideFrustum(cv [3]clipVert, tanH, tanV float64) bool {
	allBehind, allRight, allLeft, allUp, allDown := true, true, true, true, true
	for k := 0; k < 3; k++ {
		p := cv[k].c
		allBehind = allBehind && p[2] < nearPlane
		allRight = allRight && p[0] > p[2]*tanH
		allLeft = allLeft && p[0] < -p[2]*tanH
		allUp = allUp && p[1] > p[2]*tanV
		allDown = allDown && p[1] < -p[2]*tanV
	}
	return allBehind || allRight || allLeft || allUp || allDown
}

// clipNear clips a camera-space triangle against depth >= nearPlane
// (Sutherland-Hodgman, UVs interpolated along the cut edge) and
// fan-triangulates the result.
func clipNear(in [3]clipVert) [][3]clipVert {
	if in[0].c[2] >= nearPlane && in[1].c[2] >= nearPlane && in[2].c[2] >= nearPlane {
		return [][3]clipVert{in}
	}
	var poly []clipVert
	for i := 0; i < 3; i++ {
		a, c := in[i], in[(i+1)%3]
		ain, cin := a.c[2] >= nearPlane, c.c[2] >= nearPlane
		if ain {
			poly = append(poly, a)
		}
		if ain != cin {
			t := (nearPlane - a.c[2]) / (c.c[2] - a.c[2])
			poly = append(poly, clipVert{
				c: [3]float64{a.c[0] + (c.c[0]-a.c[0])*t, a.c[1] + (c.c[1]-a.c[1])*t, nearPlane},
				u: a.u + (c.u-a.u)*t,
				v: a.v + (c.v-a.v)*t,
			})
		}
	}
	var out [][3]clipVert
	for i := 2; i < len(poly); i++ {
		out = append(out, [3]clipVert{poly[0], poly[i-1], poly[i]})
	}
	return out
}

// drawPolygon fills one near-clipped camera-space triangle with a z-buffer:
// perspective-correct UVs and the triangle's Lambert shade. It reports whether
// any pixel was written.
func drawPolygon(img *image.RGBA, depth []float64, b Basis, p [3]clipVert, ms matState, useTex bool, lum float64) bool {
	w, h := b.W, b.H
	var sx, sy, iz, au, av [3]float64
	for k := 0; k < 3; k++ {
		sx[k], sy[k] = b.Project(p[k].c)
		iz[k] = 1 / p[k].c[2]
		if useTex {
			au[k] = p[k].u * iz[k]
			av[k] = p[k].v * iz[k]
		}
	}
	minX := math.Max(0, math.Floor(math.Min(sx[0], math.Min(sx[1], sx[2]))))
	maxX := math.Min(float64(w-1), math.Ceil(math.Max(sx[0], math.Max(sx[1], sx[2]))))
	minY := math.Max(0, math.Floor(math.Min(sy[0], math.Min(sy[1], sy[2]))))
	maxY := math.Min(float64(h-1), math.Ceil(math.Max(sy[0], math.Max(sy[1], sy[2]))))
	if maxX < minX || maxY < minY {
		return false
	}
	area := (sx[1]-sx[0])*(sy[2]-sy[0]) - (sx[2]-sx[0])*(sy[1]-sy[0])
	if math.Abs(area) < 1e-9 {
		return false
	}
	inv := 1 / area
	wrote := false
	for yy := int(minY); yy <= int(maxY); yy++ {
		for xx := int(minX); xx <= int(maxX); xx++ {
			px := float64(xx) + 0.5
			py := float64(yy) + 0.5
			w0 := ((sx[1]-px)*(sy[2]-py) - (sx[2]-px)*(sy[1]-py)) * inv
			w1 := ((sx[2]-px)*(sy[0]-py) - (sx[0]-px)*(sy[2]-py)) * inv
			w2 := 1 - w0 - w1
			if w0 < 0 || w1 < 0 || w2 < 0 {
				continue
			}
			izp := w0*iz[0] + w1*iz[1] + w2*iz[2]
			if izp <= 0 {
				continue
			}
			di := yy*w + xx
			if izp <= depth[di] {
				continue
			}
			var r, g, bl float64
			if useTex {
				u := (w0*au[0] + w1*au[1] + w2*au[2]) / izp
				v := (w0*av[0] + w1*av[1] + w2*av[2]) / izp
				r, g, bl = sampleTexel(ms.tex, u, v)
			} else {
				r, g, bl = ms.base[0], ms.base[1], ms.base[2]
			}
			depth[di] = izp
			o := yy*img.Stride + xx*4
			img.Pix[o] = clampByte(r * lum)
			img.Pix[o+1] = clampByte(g * lum)
			img.Pix[o+2] = clampByte(bl * lum)
			img.Pix[o+3] = 255
			wrote = true
		}
	}
	return wrote
}

// sampleTexel reads the texture at (u, v) with wrap addressing.
func sampleTexel(tex *image.NRGBA, u, v float64) (float64, float64, float64) {
	bounds := tex.Bounds()
	tw, th := bounds.Dx(), bounds.Dy()
	if tw == 0 || th == 0 {
		return 0.5, 0.5, 0.5
	}
	tx := int((u - math.Floor(u)) * float64(tw))
	ty := int((v - math.Floor(v)) * float64(th))
	if tx < 0 || tx >= tw {
		tx = 0
	}
	if ty < 0 || ty >= th {
		ty = 0
	}
	o := ty*tex.Stride + tx*4
	if o < 0 || o+2 >= len(tex.Pix) {
		return 0.5, 0.5, 0.5
	}
	return float64(tex.Pix[o]) / 255, float64(tex.Pix[o+1]) / 255, float64(tex.Pix[o+2]) / 255
}

// fallbackColor is the deterministic muted colour an untextured material is
// drawn in, hashed from its name so surfaces stay distinguishable.
func fallbackColor(name string) [3]float64 {
	if name == "" {
		return [3]float64{0.55, 0.55, 0.55}
	}
	var hsh uint32 = 2166136261
	for j := 0; j < len(name); j++ {
		hsh = (hsh ^ uint32(name[j])) * 16777619
	}
	return [3]float64{
		0.35 + 0.4*float64(hsh&7)/7,
		0.35 + 0.4*float64((hsh>>3)&7)/7,
		0.35 + 0.4*float64((hsh>>6)&7)/7,
	}
}

// fillSky paints the background gradient behind the world.
func fillSky(img *image.RGBA) {
	top := [3]float64{0.36, 0.53, 0.78}
	bot := [3]float64{0.72, 0.80, 0.90}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		r := clampByte(top[0] + (bot[0]-top[0])*t)
		g := clampByte(top[1] + (bot[1]-top[1])*t)
		bl := clampByte(top[2] + (bot[2]-top[2])*t)
		for x := 0; x < w; x++ {
			o := y*img.Stride + x*4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, bl, 255
		}
	}
}

func clampByte(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 1:
		return 255
	default:
		return uint8(v*255 + 0.5)
	}
}

func sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
