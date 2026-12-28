package orthodraw

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

// randScene is a random scene: textures of random sizes, materials that use them in every role, and
// triangles of random material, position and UV, some without UV.
func randScene(rng *rand.Rand, nTex, nTri int) (Geometry, []Material, []Texture) {
	tex := make([]Texture, nTex)
	for i := range tex {
		w, h := 1<<rng.Intn(7), 1<<rng.Intn(7)
		pix := make([]uint8, w*h*4)
		rng.Read(pix)
		tex[i] = Texture{Pix: pix, W: w, H: h}
	}
	pick := func(p float64) int32 { // a texture index or -1
		if rng.Float64() < p {
			return -1
		}
		return int32(rng.Intn(nTex))
	}
	mats := make([]Material, 6)
	for i := range mats {
		mats[i] = Material{Color: pick(.1), Color2: pick(.5), Mask: pick(.5), Paint: pick(.5), Kind: int32(rng.Intn(3)),
			SU: float32(.2 + rng.Float64()*3), SV: float32(.2 + rng.Float64()*3), SU2: float32(.2 + rng.Float64()*3), SV2: 1,
			R: 1, G: 1, B: 1, Amount: 1, Cutoff: .5}
	}
	mats[5].Kind = KindNotDrawn
	var g Geometry
	g.Pos = make([]float32, 9*nTri)
	g.UV = make([]float32, 6*nTri)
	g.Mat = make([]int32, nTri)
	g.Tint = make([]uint8, 3*nTri)
	for t := 0; t < nTri; t++ {
		x, y := float32(rng.Float64()*600), float32(rng.Float64()*600)
		size := float32(1 + rng.Float64()*rng.Float64()*200)
		for c := 0; c < 3; c++ {
			g.Pos[9*t+3*c] = x + size*float32(rng.Float64())
			g.Pos[9*t+3*c+1] = y + size*float32(rng.Float64())
			g.Pos[9*t+3*c+2] = float32(rng.Float64() * 50)
			g.UV[6*t+2*c] = float32(rng.Float64() * 4)
			g.UV[6*t+2*c+1] = float32(rng.Float64() * 4)
		}
		if rng.Intn(8) == 0 {
			g.UV[6*t] = float32(math.NaN())
		}
		g.Mat[t] = int32(rng.Intn(len(mats)))
		g.Tint[3*t] = uint8(rng.Intn(200))
		g.Tint[3*t+1] = 255
		g.Tint[3*t+2] = 255
	}
	return g, mats, tex
}

// bruteKeep is the first mip level to keep for every texture, worked out from the triangles directly in
// world units (no setup, no scene): the lod of a triangle is .5 log2 of its texel area per pixel area
// (texture area per picture area, both per unit squared, times the texture's top size, times the scale),
// at units per px upp, with the levels rounded and clamped as sample does.
func bruteKeep(g Geometry, mats []Material, sizes [][2]int, upp float64) []int {
	keep := make([]int, len(sizes))
	for i, sz := range sizes {
		keep[i] = mipCount(sz[0], sz[1])
	}
	level := func(tx int32, lod float64) int {
		n := mipCount(sizes[tx][0], sizes[tx][1])
		return int(math.Max(0, math.Min(math.Round(lod), float64(n-1))))
	}
	// lodAt is the lod of triangle t for the colour texture tx with scale sc
	lodAt := func(t int, tx int32, sc float64) float64 {
		p := g.Pos[9*t : 9*t+9]
		q := g.UV[6*t : 6*t+6]
		worldDet := math.Abs(float64(p[3]-p[0])*float64(p[7]-p[1]) - float64(p[6]-p[0])*float64(p[4]-p[1]))
		uvArea := math.Abs(float64(q[2]-q[0])*float64(q[5]-q[1]) - float64(q[4]-q[0])*float64(q[3]-q[1]))
		d := uvArea * upp * upp / worldDet // texture area per picture pixel area
		return .5 * math.Log2(d*math.Abs(sc)*float64(sizes[tx][0])*float64(sizes[tx][1]))
	}
	for t := range g.Mat {
		m := mats[g.Mat[t]]
		if m.Kind == KindNotDrawn {
			continue
		}
		q := g.UV[6*t : 6*t+6]
		hasUV := q[0] == q[0]
		if hasUV && m.Color >= 0 {
			lod := lodAt(t, m.Color, float64(m.SU*m.SV))
			keep[m.Color] = min(keep[m.Color], level(m.Color, lod))
			if m.Color2 >= 0 {
				lod2 := lodAt(t, m.Color2, float64(m.SU2*m.SV2))
				keep[m.Color2] = min(keep[m.Color2], level(m.Color2, lod2))
				if m.Mask >= 0 {
					keep[m.Mask] = min(keep[m.Mask], level(m.Mask, lod))
				}
			}
			if g.Tint != nil && m.Paint >= 0 {
				keep[m.Paint] = min(keep[m.Paint], level(m.Paint, lod))
			}
		} else if hasUV && g.Tint != nil && m.Paint >= 0 {
			keep[m.Paint] = min(keep[m.Paint], level(m.Paint, 0))
		}
	}
	return keep
}

// TestKeepLevelsBruteForce compares the levels kept with the brute force over the triangles, for a
// few random scenes and detail levels. A brute force that is exact in float64 agrees except where a
// level sits on a rounding boundary, which the random values make unlikely enough not to show.
func TestKeepLevelsBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	dropped := 0
	defer func() {
		if dropped < 20 {
			t.Fatalf("only %d texture levels dropped: the test does not exercise the trim", dropped)
		}
	}()
	for trial := 0; trial < 20; trial++ {
		g, mats, tex := randScene(rng, 6, 300)
		sizes := make([][2]int, len(tex))
		for i, x := range tex {
			sizes[i] = [2]int{x.W, x.H}
		}
		for _, upp := range []float64{.05, .3, 1.1, 4} {
			got := keepLevels(g, mats, sizes, upp)
			want := bruteKeep(g, mats, sizes, upp)
			for i := range got {
				if got[i] > 0 {
					dropped++
				}
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("trial %d upp %g: texture %d keeps from level %d, brute force %d", trial, upp, i, got[i], want[i])
				}
			}
		}
	}
}

// TestSceneAtSamplesAsFull renders random views with a scene made for a detail and with the full scene
// and requires the same pixels, depth and triangles; a view finer than the detail is refused by Render.
func TestSceneAtSamplesAsFull(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	cut := &Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1e6, GY: -1e6, Cell: 2e6}
	for trial := 0; trial < 6; trial++ {
		g, mats, tex := randScene(rng, 5, 400)
		const detail = .25
		full, err := NewScene(g, mats, tex)
		if err != nil {
			t.Fatal(err)
		}
		trim, err := NewSceneAt(g, mats, Textures(tex), detail)
		if err != nil {
			t.Fatal(err)
		}
		for _, upp := range []float64{detail, 1.3 * detail, 2.7 * detail, 9 * detail} {
			v := View{X0: 0, Y1: 600, Upp: upp, W: 96, H: 96}
			var fa, fb Frame
			full.Render(v, cut, &fa)
			trim.Render(v, cut, &fb)
			if string(fa.RGBA) != string(fb.RGBA) || string(u8(fa.ID)) != string(u8(fb.ID)) {
				t.Fatalf("trial %d upp %g: frames differ", trial, upp)
			}
			for i := range fa.Z {
				if fa.Z[i] != fb.Z[i] || fa.NZ[i] != fb.NZ[i] {
					t.Fatalf("trial %d upp %g: depth differs at %d", trial, upp, i)
				}
			}
		}
		// a view finer than the detail is refused
		var f Frame
		func() {
			defer func() {
				r := recover()
				if r == nil || !strings.Contains(r.(string), "finer than the scene") {
					t.Fatalf("trial %d: finer view not refused, recovered %v", trial, r)
				}
			}()
			trim.Render(View{X0: 0, Y1: 600, Upp: detail / 2, W: 8, H: 8}, cut, &f)
		}()
	}
}

// TestDroppedLevelFails samples a level the scene dropped: the sample must panic, naming the texture.
func TestDroppedLevelFails(t *testing.T) {
	tex := []Texture{{Pix: make([]uint8, 64*64*4), W: 64, H: 64}}
	mats := []Material{{Color: 0, Color2: -1, Mask: -1, Paint: -1, Kind: KindOpaque, SU: 1, SV: 1, R: 1, G: 1, B: 1, Amount: 1}}
	g := Geometry{Pos: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}, UV: []float32{0, 0, 1, 0, 0, 1}, Mat: []int32{0}}
	s, err := NewSceneAt(g, mats, Textures(tex), 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.tex[0].levels[0].pix != nil || s.tex[0].levels[0].w != 64 {
		t.Fatalf("level 0 should be dropped and keep its size")
	}
	var out [4]float32
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(r.(string), "texture 0 level 0 was dropped") {
			t.Fatalf("dropped level sampled without a clear failure: %v", r)
		}
	}()
	s.tex[0].sample(.5, .5, 0, &out)
}

func u8(x []int32) []uint8 {
	out := make([]uint8, 4*len(x))
	for i, v := range x {
		out[4*i], out[4*i+1], out[4*i+2], out[4*i+3] = uint8(v), uint8(v>>8), uint8(v>>16), uint8(v>>24)
	}
	return out
}

// TestSceneAtAnyOrigin renders views at the detail and coarser, with random origins, from a scene made
// for the detail: the levels kept must be the ones sampled whatever the view's origin, and the pixels
// must match the full scene.
func TestSceneAtAnyOrigin(t *testing.T) {
	rng := rand.New(rand.NewSource(13))
	cut := &Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1e6, GY: -1e6, Cell: 2e6}
	for trial := 0; trial < 6; trial++ {
		g, mats, tex := randScene(rng, 5, 400)
		const detail = .25
		full, err := NewScene(g, mats, tex)
		if err != nil {
			t.Fatal(err)
		}
		trim, err := NewSceneAt(g, mats, Textures(tex), detail)
		if err != nil {
			t.Fatal(err)
		}
		for k := 0; k < 8; k++ {
			upp := detail * (1 + 3*rng.Float64()*rng.Float64())
			v := View{X0: -1e4 + 2e4*rng.Float64(), Y1: -1e4 + 2e4*rng.Float64(), Upp: upp, W: 64, H: 64}
			var fa, fb Frame
			full.Render(v, cut, &fa)
			trim.Render(v, cut, &fb)
			if string(fa.RGBA) != string(fb.RGBA) {
				t.Fatalf("trial %d view %d (upp %g, origin %g %g): pixels differ", trial, k, upp, v.X0, v.Y1)
			}
		}
	}
}
