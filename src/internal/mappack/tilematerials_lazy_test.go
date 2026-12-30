package mappack

import (
	"fmt"
	"image"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// tileMaterialTable is the eager reference of the table: every texture decoded as it is read, and a
// texture that does not decode is missing (-1), as the table did before the scene loaded textures.
func tileMaterialTable(v resourceReader, mats []vmatParams, holes, clear, used []bool, most int) tileTable {
	bad := map[tileTexKey]bool{}
	for {
		set := tileMaterialSet(v, mats, holes, clear, used, most, bad, nil)
		var ims []*image.NRGBA
		var failed *tileTexKey
		for _, r := range set.Refs {
			im, err := decodeTileTex(v, r.key, most)
			if err != nil {
				failed = &r.key
				break
			}
			ims = append(ims, im)
		}
		if failed == nil {
			return tileTable{Mats: set.Mats, Tex: ims}
		}
		bad[*failed] = true
	}
}

// decodeTileTex decodes a texture of a table to RGBA at its table size, with its environment layer
// applied when it has one (see tileTexCache.tex). Only the eager reference reads a texture this way.
func decodeTileTex(v resourceReader, key tileTexKey, most int) (*image.NRGBA, error) {
	var h tileHeld
	return h.decode(tilePicLoader(v, nil), key, most)
}

// fakeTexReader is a resourceReader over named files.
type fakeTexReader map[string][]byte

func (f fakeTexReader) read(name string) ([]byte, bool, error) {
	d, ok := f[name]
	return d, ok, nil
}

// brokenVTex is a texture whose header reads but whose pixels do not decode: its format is unknown.
func brokenVTex(t *testing.T, w, h int) []byte {
	data := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), false)
	off, _, err := resourceDataBlock(data, "vtex")
	if err != nil {
		t.Fatal(err)
	}
	data[off+26] = 0xEE
	if _, err := decodeVTex(data); err == nil {
		t.Fatal("broken texture decodes: the fixture is wrong")
	}
	return data
}

// TestLazyTableMatchesEager builds the table of a few materials, some with textures that do not decode
// (a colour, a blend mask, a tint mask, and the mask of a layered texture), with the eager reference and
// with the lazy table as the scene loads it (tileRetry), and requires the same material parameters and
// the same pixels from the scene.
func TestLazyTableMatchesEager(t *testing.T) {
	files := fakeTexReader{
		"materials/a.vtex_c":   buildVTex(t, 16, 8, vtexFormatBGRA8888, bgraPix(16, 8), false),
		"materials/c.vtex_c":   buildVTex(t, 8, 8, vtexFormatBGRA8888, bgraPix(8, 8), false),
		"materials/d.vtex_c":   buildVTex(t, 32, 16, vtexFormatBGRA8888, bgraPix(32, 16), false),
		"materials/bad.vtex_c": brokenVTex(t, 8, 8),
	}
	mats := []vmatParams{
		{Name: "materials/m0.vmat", Shader: "csgo_lightmappedgeneric", Tex: map[string]string{"color": "materials/bad.vtex"}},
		{Name: "materials/m1.vmat", Shader: "csgo_lightmappedgeneric", Tex: map[string]string{"color": "materials/a.vtex", "color2": "materials/d.vtex", "blendmask": "materials/bad.vtex"}},
		{Name: "materials/m2.vmat", Shader: "csgo_environment_blend", Tex: map[string]string{"color": "materials/a.vtex", "color2": "materials/d.vtex", "height1": "materials/bad.vtex", "height2": "materials/c.vtex"}},
		{Name: "materials/m3.vmat", Shader: "csgo_lightmappedgeneric", Flags: []string{"F_TINT_MASK"}, Tex: map[string]string{"color": "materials/a.vtex", "tintmask": "materials/bad.vtex"}},
		{Name: "materials/m4.vmat", Shader: "csgo_lightmappedgeneric", Tex: map[string]string{"color": "materials/c.vtex"}},
		{Name: "materials/m5.vmat", Shader: "csgo_lightmappedgeneric", Tex: map[string]string{"color": "materials/missing.vtex"}},
	}
	n := len(mats)
	holes, clear, used := make([]bool, n), make([]bool, n), make([]bool, n)
	for i := range used {
		used[i] = true
	}
	const most = 16
	eager := tileMaterialTable(files, mats, holes, clear, used, most)
	if len(eager.Tex) == 0 {
		t.Fatal("no texture in the eager table")
	}
	if eager.Mats[0].Color != -1 || eager.Mats[1].Mask != -1 || eager.Mats[3].Paint != -1 {
		t.Fatalf("the broken textures are not missing in the eager table: %+v", eager.Mats)
	}
	// the layered texture's broken mask is nil, not a missing colour
	if eager.Mats[2].Color < 0 || eager.Mats[2].Color2 < 0 {
		t.Fatalf("layered material lost its colours: %+v", eager.Mats[2])
	}

	// one triangle per material, the same place with a different height, UV over the unit square
	var g orthodraw.Geometry
	for i := 0; i < n; i++ {
		g.Pos = append(g.Pos, 0, 0, float32(i), 10, 0, float32(i), 0, 10, float32(i))
		g.UV = append(g.UV, 0, 0, 1, 0, 0, 1)
		g.Mat = append(g.Mat, int32(i))
	}

	var set *tileSet
	var lazy *orthodraw.Scene
	err := tileRetry(func(bad map[tileTexKey]bool) error {
		set = tileMaterialSet(files, mats, holes, clear, used, most, bad, nil)
		s, err := orthodraw.NewSceneAt(g, orthoMaterials(tileTable{Mats: set.Mats}), set, 0)
		lazy = s
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(eager.Mats, set.Mats) {
		t.Fatalf("material tables differ:\neager %+v\nlazy  %+v", eager.Mats, set.Mats)
	}
	if len(eager.Tex) != set.Count() {
		t.Fatalf("%d textures eager, %d lazy", len(eager.Tex), set.Count())
	}
	ot := make([]orthodraw.Texture, len(eager.Tex))
	for i, im := range eager.Tex {
		ot[i] = orthodraw.Texture{Pix: im.Pix, W: im.Rect.Dx(), H: im.Rect.Dy()}
	}
	ref, err := orthodraw.NewScene(g, orthoMaterials(eager), ot)
	if err != nil {
		t.Fatal(err)
	}
	cut := &orthodraw.Cut{H: []float32{1e6}, GW: 1, GH: 1, GX: -1e6, GY: -1e6, Cell: 2e6}
	for _, upp := range []float64{10.0 / 64, .05, .3} {
		v := orthodraw.View{X0: 0, Y1: 10, Upp: upp, W: 64, H: 64}
		var fa, fb orthodraw.Frame
		ref.Render(v, cut, &fa)
		lazy.Render(v, cut, &fb)
		if string(fa.RGBA) != string(fb.RGBA) || fmt.Sprint(fa.ID) != fmt.Sprint(fb.ID) {
			t.Fatalf("upp %g: the lazy scene draws other pixels than the eager one", upp)
		}
	}
}
