package orthodraw

import (
	"math"
	"testing"
)

// flat is a horizontal triangle at height z covering the whole test view (x -5..30, y -5..30). Counter
// clockwise seen from above (up component +1); reversed it is a back side (-1).
func flat(z float32, back bool) []float32 {
	if back {
		return []float32{-5, -5, z, -5, 30, z, 30, -5, z}
	}
	return []float32{-5, -5, z, 30, -5, z, -5, 30, z}
}

// view is 10 x 10 pixels of 1 unit, the north edge at y = 10: pixel (x, y) is centred on (x+.5, 9.5-y).
var view = View{X0: 0, Y1: 10, Upp: 1, W: 10, H: 10}

// world builds a scene from triangles (9 floats each), their materials and textures. No vertex colour,
// blend, tint or UV unless the test sets them.
func world(t *testing.T, tris [][]float32, mat []int32, mats []Material, tex []Texture) *Scene {
	t.Helper()
	var pos []float32
	for _, p := range tris {
		pos = append(pos, p...)
	}
	s, err := NewScene(Geometry{Pos: pos, Mat: mat}, mats, tex)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// noCut is a cut that lets everything through.
func noCut() *Cut {
	return &Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1000, GY: -1000, Cell: 4000}
}

func plain(rgb [3]float32, kind int32) Material {
	return Material{Color: -1, Color2: -1, Mask: -1, Paint: -1, Kind: kind, SU: 1, SV: 1, SU2: 1, SV2: 1, R: rgb[0], G: rgb[1], B: rgb[2], Cutoff: .5, Amount: 1}
}

func pixel(f *Frame, x, y int) (rgba [4]uint8, z float32, nz float32, id int32) {
	i := y*f.W + x
	copy(rgba[:], f.RGBA[4*i:4*i+4])
	return rgba, f.Z[i], f.NZ[i], f.ID[i]
}

func TestNearerOpaqueWinsAndTieGoesToLowerIndex(t *testing.T) {
	mats := []Material{plain([3]float32{1, 0, 0}, KindOpaque), plain([3]float32{0, 0, 1}, KindOpaque)}
	s := world(t, [][]float32{flat(5, false), flat(7, false), flat(7, false)}, []int32{0, 1, 0}, mats, nil)
	var f Frame
	s.Render(view, noCut(), &f)
	_, z, nz, id := pixel(&f, 3, 3)
	if id != 1 || z != 7 || nz != 1 {
		t.Fatalf("nearer triangle: id %d z %v nz %v, want 1 7 1", id, z, nz)
	}
	rgba, _, _, _ := pixel(&f, 3, 3)
	if rgba != [4]uint8{0, 0, 255, 255} {
		t.Fatalf("colour of the nearer one: %v", rgba)
	}
	// Two triangles at the same height: the one with the lower index is drawn, as the research renderer does.
	s = world(t, [][]float32{flat(4, false), flat(4, false)}, []int32{1, 0}, mats, nil)
	s.Render(view, noCut(), &f)
	rgba, _, _, id = pixel(&f, 0, 0)
	if id != 0 || rgba[0] != 0 || rgba[2] != 255 {
		t.Fatalf("tie: id %d colour %v, want the lower index 0 (blue)", id, rgba)
	}
}

func TestCutHeightRemovesWhatIsAbove(t *testing.T) {
	mats := []Material{plain([3]float32{1, 1, 1}, KindOpaque)}
	s := world(t, [][]float32{flat(5, false), flat(7, false)}, []int32{0, 0}, mats, nil)
	cut := &Cut{H: []float32{6}, GW: 1, GH: 1, GX: -1000, GY: -1000, Cell: 4000}
	var f Frame
	s.Render(view, cut, &f)
	if _, z, _, id := pixel(&f, 5, 5); id != 0 || z != 5 {
		t.Fatalf("with cut 6 the z 7 triangle must go: id %d z %v", id, z)
	}
	cut.H[0] = 4
	s.Render(view, cut, &f)
	if _, _, _, id := pixel(&f, 5, 5); id != -1 {
		t.Fatalf("with cut 4 nothing is seen: id %d", id)
	}
}

func TestCutIsPerCell(t *testing.T) {
	mats := []Material{plain([3]float32{1, 1, 1}, KindOpaque)}
	s := world(t, [][]float32{flat(5, false)}, []int32{0}, mats, nil)
	// Two cells side by side, 5 units wide: the left one cuts at 4, the right one at 9.
	cut := &Cut{H: []float32{4, 9}, GW: 2, GH: 1, GX: 0, GY: 0, Cell: 5}
	var f Frame
	s.Render(View{X0: 0, Y1: 10, Upp: 1, W: 10, H: 10}, cut, &f)
	if _, _, _, id := pixel(&f, 1, 5); id != -1 {
		t.Fatalf("left cell cut at 4 must hide z 5")
	}
	if _, _, _, id := pixel(&f, 7, 5); id != 0 {
		t.Fatalf("right cell cut at 9 must show z 5")
	}
}

func TestSeeThroughIsLaidOverTheOpaqueColour(t *testing.T) {
	// The see-through texel has colour 0 and alpha 128: over pure red it leaves about half.
	tex := []Texture{{Pix: []uint8{0, 0, 0, 128}, W: 1, H: 1}}
	red := plain([3]float32{1, 0, 0}, KindOpaque)
	glass := plain([3]float32{1, 1, 1}, KindSeeThrough)
	glass.Color = 0
	s := world(t, [][]float32{flat(5, false), flat(6, false)}, []int32{0, 1}, []Material{red, glass}, tex)
	s.geo.UV = repeat([]float32{0, 0, 0, 0, 0, 0}, 2)
	var f Frame
	s.Render(view, noCut(), &f)
	rgba, z, _, id := pixel(&f, 4, 4)
	if id != 0 || z != 5 {
		t.Fatalf("the opaque red must stay the seen triangle: id %d z %v", id, z)
	}
	want := 255 + (0-255)*(128.0/255)
	if math.Abs(float64(rgba[0])-want) > 1.5 || rgba[1] != 0 {
		t.Fatalf("laid over red: got %v, want red about %.1f", rgba, want)
	}
}

func TestSeeThroughBelowOpaqueIsNotDrawn(t *testing.T) {
	tex := []Texture{{Pix: []uint8{0, 0, 0, 255}, W: 1, H: 1}}
	glass := plain([3]float32{1, 1, 1}, KindSeeThrough)
	glass.Color = 0
	s := world(t, [][]float32{flat(5, false), flat(3, false)}, []int32{1, 0}, []Material{glass, plain([3]float32{1, 0, 0}, KindOpaque)}, tex)
	s.geo.UV = repeat([]float32{0, 0, 0, 0, 0, 0}, 2)
	var f Frame
	s.Render(view, noCut(), &f)
	rgba, _, _, _ := pixel(&f, 2, 2)
	if rgba != [4]uint8{255, 0, 0, 255} {
		t.Fatalf("a see-through lower than the opaque one must not change it: %v", rgba)
	}
}

func TestBackFaceKeepsItsSign(t *testing.T) {
	mats := []Material{plain([3]float32{1, 1, 1}, KindOpaque)}
	s := world(t, [][]float32{flat(5, true)}, []int32{0}, mats, nil)
	var f Frame
	s.Render(view, noCut(), &f)
	if _, _, nz, id := pixel(&f, 1, 1); id != 0 || nz != -1 {
		t.Fatalf("back side: id %d nz %v, want 0 -1", id, nz)
	}
}

func TestMipsAverageAndLevelChoice(t *testing.T) {
	// 2 x 2 checker: 0 and 255 alternate; the one mip is their average, (2*0 + 2*255 + 2) / 4 = 128.
	tx := makeMips(Texture{Pix: []uint8{0, 0, 0, 255, 255, 255, 255, 255, 255, 255, 255, 255, 0, 0, 0, 255}, W: 2, H: 2})
	if len(tx.levels) != 2 || tx.levels[1].w != 1 || tx.levels[1].pix[0] != 128 {
		t.Fatalf("mip chain: %d levels, mip 1 %v", len(tx.levels), tx.levels[len(tx.levels)-1].pix)
	}
	var c [4]float32
	tx.sample(.25, .25, 0, &c)
	if c[0] != 0 {
		t.Fatalf("level 0 at the first texel: %v", c)
	}
	tx.sample(.25, .25, 1, &c)
	if c[0] != 128 {
		t.Fatalf("level 1 (lod rounds to 1): %v", c)
	}
	tx.sample(.25, .25, .4, &c)
	if c[0] != 0 {
		t.Fatalf("lod .4 rounds to level 0: %v", c)
	}
}

func TestSampleWraps(t *testing.T) {
	tx := makeMips(Texture{Pix: []uint8{10, 0, 0, 255, 200, 0, 0, 255}, W: 2, H: 1})
	var a, b [4]float32
	tx.sample(-.25, .5, 0, &a)
	tx.sample(.75, .5, 0, &b)
	if a != b {
		t.Fatalf("u -0.25 and 0.75 must read the same: %v %v", a, b)
	}
	tx.sample(1.5, .5, 0, &a)
	tx.sample(.5, .5, 0, &b)
	if a != b {
		t.Fatalf("u 1.5 and 0.5 must read the same: %v %v", a, b)
	}
}

func TestTintAmountAndPaint(t *testing.T) {
	mats := []Material{plain([3]float32{1, 1, 1}, KindOpaque)}
	mats[0].Amount = .5
	geo := Geometry{Pos: flat(5, false), Mat: []int32{0}, Tint: []uint8{128, 255, 255}}
	s, err := NewScene(geo, mats, nil)
	if err != nil {
		t.Fatal(err)
	}
	var f Frame
	s.Render(view, noCut(), &f)
	rgba, _, _, _ := pixel(&f, 4, 4)
	want := 255 * (1 + (128.0/255-1)*.5)
	if math.Abs(float64(rgba[0])-want) > 1 || rgba[1] != 255 {
		t.Fatalf("tint: got %v, want red %.1f, green 255", rgba, want)
	}
	// Tint that is white (sum 765) changes nothing.
	s.geo.Tint = []uint8{255, 255, 255}
	s.Render(view, noCut(), &f)
	if rgba, _, _, _ = pixel(&f, 4, 4); rgba[0] != 255 {
		t.Fatalf("white tint must not change the colour: %v", rgba)
	}
}

func TestVertexColourMultiplies(t *testing.T) {
	mats := []Material{plain([3]float32{1, 1, 1}, KindOpaque)}
	col := make([]uint8, 12)
	for k := 0; k < 3; k++ {
		col[4*k], col[4*k+1], col[4*k+2], col[4*k+3] = 255, 128, 0, 255
	}
	s, err := NewScene(Geometry{Pos: flat(5, false), Mat: []int32{0}, Col: col}, mats, nil)
	if err != nil {
		t.Fatal(err)
	}
	var f Frame
	s.Render(view, noCut(), &f)
	rgba, _, _, _ := pixel(&f, 4, 4)
	if rgba[0] != 255 || rgba[1] != 128 || rgba[2] != 0 {
		t.Fatalf("vertex colour (255,128,0) on white: %v", rgba)
	}
}

func TestBlockBordersGiveTheWholePicture(t *testing.T) {
	tex := []Texture{{Pix: []uint8{255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 255, 9, 9, 9, 0}, W: 2, H: 2}}
	m := plain([3]float32{1, .5, 1}, KindAlphaTest)
	m.Color = 0
	m.SU, m.SV = 1, 1
	m2 := plain([3]float32{1, 1, 1}, KindSeeThrough)
	m2.Color = 0
	tris := [][]float32{
		{-5, -5, 3, 30, -5, 3, -5, 30, 3},
		{2, 1, 8, 9, 1, 8, 2, 9, 8},
		{-3, 4, 6, 12, 4, 6, -3, 12, 6},
	}
	s := world(t, tris, []int32{0, 1, 2}, []Material{m, m, m2}, tex)
	s.geo.UV = repeat([]float32{0, 0, 1, 0, 0, 1}, 3)
	s.geo.Col = nil
	big := View{X0: 0, Y1: 16, Upp: 1, W: 16, H: 16}
	var whole, a, b Frame
	s.Render(big, noCut(), &whole)
	left := View{X0: 0, Y1: 16, Upp: 1, W: 8, H: 16}
	right := View{X0: 8, Y1: 16, Upp: 1, W: 8, H: 16}
	s.Render(left, noCut(), &a)
	s.Render(right, noCut(), &b)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			part := &a
			xx := x
			if x >= 8 {
				part, xx = &b, x-8
			}
			wr, wz, wn, wi := pixel(&whole, x, y)
			pr, pz, pn, pi := pixel(part, xx, y)
			if wr != pr || wz != pz || wn != pn || wi != pi {
				t.Fatalf("pixel %d,%d differs: whole %v %v %v %d, block %v %v %v %d", x, y, wr, wz, wn, wi, pr, pz, pn, pi)
			}
		}
	}
}

func repeat(p []float32, n int) []float32 {
	var out []float32
	for i := 0; i < n; i++ {
		out = append(out, p...)
	}
	return out
}

func TestNewSceneChecksLengths(t *testing.T) {
	if _, err := NewScene(Geometry{Pos: make([]float32, 8), Mat: []int32{0}}, []Material{plain([3]float32{}, 0)}, nil); err == nil {
		t.Fatal("short positions must be refused")
	}
	if _, err := NewScene(Geometry{Pos: make([]float32, 9), Mat: []int32{4}}, []Material{plain([3]float32{}, 0)}, nil); err == nil {
		t.Fatal("a material out of range must be refused")
	}
}

// TestViewPartsGiveTheWholePicture: a picture cut into parts with Col0 and Row0 gives the same bits
// as the whole, with the vertices of the triangles on pixel centres of the whole picture and a
// units-per-px that is not a power of two (the ties of the edges fall on the same px in every part).
func TestViewPartsGiveTheWholePicture(t *testing.T) {
	const upp, n = 0.3, 40
	org := View{X0: -1.7, Y1: 9.9, Upp: upp}
	centre := func(i int, base float64, sign float64) float32 {
		return float32(base + sign*(float64(i)+.5)*upp)
	}
	var tris [][]float32
	var mat []int32
	for k := 0; k < 12; k++ {
		x0, y0 := (k*7)%25, (k*11)%25
		x1, y1 := x0+3+k%5, y0+2+k%4
		z := float32(1 + k%4)
		tri := []float32{
			centre(x0, org.X0, 1), centre(y0, org.Y1, -1), z,
			centre(x1, org.X0, 1), centre(y0+1, org.Y1, -1), z + .5,
			centre(x0+1, org.X0, 1), centre(y1, org.Y1, -1), z - .25,
		}
		tris = append(tris, tri)
		mat = append(mat, 0)
	}
	m := plain([3]float32{1, .5, 1}, KindOpaque)
	s := world(t, tris, mat, []Material{m}, nil)
	whole := View{X0: org.X0, Y1: org.Y1, Upp: upp, W: n, H: n}
	var wf Frame
	s.Render(whole, noCut(), &wf)
	for _, cut := range []struct{ c0, r0, w, h int }{{0, 0, 13, 13}, {13, 0, 14, 13}, {27, 27, 13, 13}, {0, 13, 40, 27}} {
		var pf Frame
		part := View{X0: org.X0, Y1: org.Y1, Upp: upp, W: cut.w, H: cut.h, Col0: cut.c0, Row0: cut.r0}
		s.Render(part, noCut(), &pf)
		for y := 0; y < cut.h; y++ {
			for x := 0; x < cut.w; x++ {
				wr, wz, wn, wi := pixel(&wf, cut.c0+x, cut.r0+y)
				pr, pz, pn, pi := pixel(&pf, x, y)
				if wr != pr || wz != pz || wn != pn || wi != pi {
					t.Fatalf("part %+v pixel %d,%d: whole %v %v %v %d, part %v %v %v %d", cut, x, y, wr, wz, wn, wi, pr, pz, pn, pi)
				}
			}
		}
	}
}

// makeMips builds the full mip chain of t: 2 x 2 box averages, rounded, edges clamped.
func makeMips(t Texture) texture { return prepare(0, t, 0) }
