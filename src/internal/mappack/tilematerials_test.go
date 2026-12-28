package mappack

import (
	"image"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// TestTileHalveRoundsHalfUp pins the 2×2 mean of the texture halving: the
// sum of four bytes plus two, divided by four (cv2 INTER_AREA at half size).
func TestTileHalveRoundsHalfUp(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	// Channel R: 0,0,1,0 -> (1+2)/4 = 0; channel G: 1,1,0,0 -> 1;
	// channel B: 2,1,1,0 -> 1; channel A: 255 everywhere -> 255.
	r := []uint8{0, 0, 1, 0}
	g := []uint8{1, 1, 0, 0}
	b := []uint8{2, 1, 1, 0}
	for i := 0; i < 4; i++ {
		im.Pix[i*4], im.Pix[i*4+1], im.Pix[i*4+2], im.Pix[i*4+3] = r[i], g[i], b[i], 255
	}
	out := tileHalve(im)
	if out.Rect.Dx() != 1 || out.Rect.Dy() != 1 {
		t.Fatalf("halved to %v, want 1×1", out.Rect)
	}
	if got := out.Pix; got[0] != 0 || got[1] != 1 || got[2] != 1 || got[3] != 255 {
		t.Fatalf("halved pixel = %v, want [0 1 1 255]", got)
	}
}

// TestTileHalveLimit keeps halving until the longest side fits, and never
// goes below one pixel.
func TestTileHalveLimit(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 16, 4))
	for most, want := range map[int][2]int{16: {16, 4}, 8: {8, 2}, 3: {2, 1}} {
		got := im
		for max(got.Rect.Dx(), got.Rect.Dy()) > most {
			got = tileHalve(got)
		}
		if got.Rect.Dx() != want[0] || got.Rect.Dy() != want[1] {
			t.Errorf("most %d: %v, want %v", most, got.Rect, want)
		}
	}
}

// TestTileObjectTint is the object paint of radar/materials.py load(): a
// missing tint is white, 0..255 values are scaled down, bytes are rounded half
// to even.
func TestTileObjectTint(t *testing.T) {
	cases := []struct {
		in   *[4]float64
		want [3]uint8
	}{
		{nil, [3]uint8{255, 255, 255}},
		{&[4]float64{1, 0.5, 0, 1}, [3]uint8{255, 128, 0}},     // 127.5 rounds to even: 128
		{&[4]float64{255, 127.5, 0, 1}, [3]uint8{255, 128, 0}}, // 0..255 written
		{&[4]float64{0.2, 0.2, 0.2, 1}, [3]uint8{51, 51, 51}},
		{&[4]float64{1.5, 0, 0, 1}, [3]uint8{2, 0, 0}}, // a channel above 1 means 0..255: 1.5/255 is 2 of 255
	}
	for i, c := range cases {
		if got := tileObjectTint(c.in); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}

// TestTileLayerTintMask applies an environment layer to a two-pixel picture:
// the first pixel has a full mask (green 255), the second none. The tint of
// red (0.5) halves the first pixel's red and leaves the second alone; the
// alpha takes the mask.
func TestTileLayerTintMask(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	im.Pix = []uint8{200, 100, 50, 255, 200, 100, 50, 255}
	mask := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	mask.Pix = []uint8{0, 255, 0, 255, 0, 0, 0, 255}
	tileLayerTint(im, mask, tileLayer{layered: true, tint: [3]float32{0.5, 1, 1}, bright: 1, contrast: 1, model: 1})
	if got := im.Pix[0:4]; got[0] != 100 || got[1] != 100 || got[2] != 50 || got[3] != 255 {
		t.Errorf("masked pixel = %v, want [100 100 50 255]", got)
	}
	if got := im.Pix[4:8]; got[0] != 200 || got[3] != 0 {
		t.Errorf("unmasked pixel = %v, want red 200 and alpha 0", got)
	}
}

// TestTileMaterialTableNotDrawn: effects, tools and unused materials are not
// drawn, read no texture and keep the not-drawn defaults. A material with no
// colour texture takes the lost colour, and holes or see-through come from
// the triangle flags.
func TestTileMaterialTableNotDrawn(t *testing.T) {
	mats := []vmatParams{
		{Name: "materials/a/b.vmat", Shader: "csgo_lightmappedgeneric"},
		{Name: "materials/tools/toolsnodraw.vmat", Shader: "csgo_lightmappedgeneric"},
		{Name: "materials/a/fx.vmat", Shader: "csgo_effects"},
		{Name: "materials/a/cutout.vmat", Shader: "csgo_vertexlitgeneric"},
		{Name: "materials/a/unused.vmat", Shader: "csgo_vertexlitgeneric"},
	}
	holes := []bool{false, false, false, true, false}
	clear := []bool{false, false, false, false, false}
	used := []bool{true, true, true, true, false}
	tab := tileMaterialTable(nil, mats, holes, clear, used, 64)
	if len(tab.Tex) != 0 {
		t.Fatalf("%d textures read, want none", len(tab.Tex))
	}
	for _, i := range []int{1, 2, 4} {
		if tab.Mats[i].Kind != orthodraw.KindNotDrawn {
			t.Errorf("material %d kind %d, want not drawn", i, tab.Mats[i].Kind)
		}
	}
	if m := tab.Mats[0]; m.Kind != orthodraw.KindOpaque || m.RGB != [3]float32{.4, .4, .4} || m.Color != -1 || m.Paint != -1 || m.Cutoff != .5 {
		t.Errorf("lost-colour material = %+v", m)
	}
	if m := tab.Mats[3]; m.Kind != orthodraw.KindAlphaTest {
		t.Errorf("alpha tested material kind %d, want holes", m.Kind)
	}
}

// TestTileWaterColour: water without a picture takes the mean of its fog and
// decay colours, darkened to 80%; with neither, the default dark teal.
func TestTileWaterColour(t *testing.T) {
	want := [3]float64{.3 * .8, .4 * .8, .4 * .8}
	if got := tileWaterColour(map[string][]float64{}); math.Abs(float64(got[0])-want[0]) > 1e-6 || math.Abs(float64(got[2])-want[2]) > 1e-6 {
		t.Errorf("default water colour = %v", got)
	}
	v := map[string][]float64{"g_vWaterFogColor": {1, 0.5, 0, 0}, "g_vWaterDecayColor": {0, 0.5, 1, 0}}
	if got := tileWaterColour(v); got != [3]float32{.4, .4, .4} {
		t.Errorf("water colour = %v, want [.4 .4 .4]", got)
	}
}
