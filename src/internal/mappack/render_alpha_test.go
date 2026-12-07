package mappack

import (
	"image"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// fakeReader is a resourceReader over a fixed set of files (missing
// otherwise) — the label tests need no archives.
type fakeReader map[string][]byte

func (f fakeReader) read(name string) ([]byte, bool, error) {
	d, ok := f[name]
	return d, ok, nil
}

// newAlphaTexture builds a 64×64 alpha plane: rows [0, solidRows) fully
// opaque, the rest opaque only where x%4==1 (a bars/wire pattern; the
// one-texel phase keeps the bars OFF the adaptive sampler's fixed lattice
// — x%4==0 sits exactly on it, which is the known fixed-phase aliasing
// mode, and would make this synthetic flip under any sampled verdict).
func newAlphaTexture(solidRows int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := byte(0)
			if y < solidRows || x%4 == 1 {
				a = 255
			}
			img.Pix[img.PixOffset(x, y)+3] = a
		}
	}
	return img
}

// wholeAlphaFraction is the whole-texture metric the band measurement
// reported (fraction of every texel at or above ref).
func wholeAlphaFraction(img *image.NRGBA, ref uint8) float64 {
	opaque, total := 0, 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			total++
			if img.Pix[img.PixOffset(x, y)+3] >= ref {
				opaque++
			}
		}
	}
	return float64(opaque) / float64(total)
}

// quadUVs is a rectangle in UV space (two triangles).
func quadUVs(u0, v0, u1, v1 float32) ([]source2.Vec2, []source2.Triangle) {
	uvs := []source2.Vec2{{u0, v0}, {u1, v0}, {u0, v1}, {u1, v1}}
	tris := []source2.Triangle{{0, 1, 2}, {1, 3, 2}}
	return uvs, tris
}

// TestComposedCoverageMeasuresDrawnPortionOnly pins the composition step:
// coverage is over the FOOTPRINT the draw maps, not the whole texture.
// Texture A (solid top half, bars bottom): whole 0.625 says solid, a draw
// over the bars region measures 0.25 exactly on the full-resolution
// raster → clear; the adaptive compose reaches the same side of the
// threshold from its samples. Texture B (one solid band among bars): whole
// 0.344 says clear, a draw over the band measures 1.0 → solid. Both
// divergences are the reason the measure composes.
func TestComposedCoverageMeasuresDrawnPortionOnly(t *testing.T) {
	imgA := newAlphaTexture(32)
	if w := wholeAlphaFraction(imgA, 128); w < 0.5 {
		t.Fatalf("texture A whole = %.4f, want >= 0.5", w)
	}
	uvs, tris := quadUVs(0, 40.0/64, 1, 56.0/64) // rows 40..55: bars only
	mapped := make([]byte, 64*64)
	// The exact raster measures the footprint: 1-in-4 bars = 0.25.
	if cov, ok := composeMaterialExact(imgA, 128, []uvPart{{uvs, tris}}, mapped); !ok || cov != 0.25 {
		t.Errorf("texture A exact composed = %.4f ok=%v, want 0.25 (bars region is 1-in-4)", cov, ok)
	}
	// The adaptive compose must land on the same side of the threshold:
	// its fixed lattice samples the bars' columns as all-failing and exits
	// on the clear side (never a whole-texture verdict).
	cov, ok := composeMaterial(imgA, 128, []uvPart{{uvs, tris}}, mapped)
	if !ok {
		t.Fatal("texture A draw did not compose")
	}
	if cov >= coverageThreshold || wholeAlphaFraction(imgA, 128) < 0.5 {
		t.Errorf("divergence missing: whole solid, composed clear (cov=%.4f)", cov)
	}

	imgB := newAlphaTexture(8) // rows 0..7 solid, rest 1-in-4: whole = 0.34375
	if w := wholeAlphaFraction(imgB, 128); w >= 0.5 {
		t.Fatalf("texture B whole = %.4f, want < 0.5", w)
	}
	uvs2, tris2 := quadUVs(0, 0, 1, 8.0/64) // draw over the solid band only
	if cov2, ok := composeMaterialExact(imgB, 128, []uvPart{{uvs2, tris2}}, mapped); !ok || cov2 != 1.0 {
		t.Errorf("texture B exact composed = %.4f ok=%v, want 1.0 (the band is solid)", cov2, ok)
	}
	cov2, ok := composeMaterial(imgB, 128, []uvPart{{uvs2, tris2}}, mapped)
	if !ok {
		t.Fatal("texture B draw did not compose")
	}
	if cov2 < coverageThreshold {
		t.Errorf("texture B adaptive composed = %.4f, want solid (the band is solid)", cov2)
	}
}

// TestComposedCoverageOpaqueAndDegenerate: a fully opaque footprint
// composes to 1 (kept as-is), and nothing measurable answers not-ok (the
// unknown bucket, never a guessed number).
func TestComposedCoverageOpaqueAndDegenerate(t *testing.T) {
	img := newAlphaTexture(64) // every texel opaque
	mapped := make([]byte, 64*64)
	uvs, tris := quadUVs(0, 0, 1, 1)
	if cov, ok := composeMaterial(img, 128, []uvPart{{uvs, tris}}, mapped); !ok || cov != 1.0 {
		t.Errorf("opaque draw: cov=%.4f ok=%v, want 1.0/true", cov, ok)
	}
	if _, ok := composeMaterial(img, 128, nil, mapped); ok {
		t.Error("no parts composed: want not-ok")
	}
	bad := []source2.Vec2{{0, 0}, {1, 0}, {float32(math.NaN()), 1}, {1, 1}}
	if _, ok := composeMaterial(img, 128, []uvPart{{bad, []source2.Triangle{{0, 1, 2}}}}, mapped); ok {
		t.Error("non-finite UV composed: want not-ok")
	}
}

// TestMaterialLabelBuckets pins the three-bucket classification: the
// declaration rule keeps precedence, non-alpha materials are solid from
// declarations alone, and every undecidable input is unknown (behaves as
// today).
func TestMaterialLabelBuckets(t *testing.T) {
	decls := []*materialDecl{
		nil, // undecodable declaration
		{shader: "csgo_generic", flags: map[string]bool{}}, // renders opaque
		{shader: "csgo_vertexlitgeneric", flags:            // declaration drop wins
		map[string]bool{"F_TRANSLUCENT": true}},
		{shader: "csgo_vertexlitgeneric", flags: // cut-out, but no UVs
		map[string]bool{"F_ALPHA_TEST": true}},
		{shader: "csgo_vertexlitgeneric", flags: // cut-out, texture missing
		map[string]bool{"F_ALPHA_TEST": true}},
	}
	table := []string{"undecodable", "opaque", "translucent", "nouvs", "notex"}
	uvs, tris := quadUVs(0, 0, 1, 1)
	more := append(append([]source2.Triangle{}, tris...), tris...)
	meshes := []source2.Mesh{
		{Vertices: make([]source2.Vec3, 4), Triangles: more, UVs: uvs},
		{Vertices: make([]source2.Vec3, 4), Triangles: tris, UVs: nil},
	}
	// mesh 0 carries undecodable/opaque/translucent/notex; mesh 1 (no UVs)
	// carries nouvs.
	mats := [][]uint16{{0, 1, 2, 4}, {3, 3}}
	labels := materialLabels(table, decls, meshes, mats, fakeReader{})
	want := []uint8{labelUnknown, labelSolid, labelUnknown, labelUnknown, labelUnknown}
	for id := range want {
		if labels[id] != want[id] {
			t.Errorf("%s: label %s, want %s", table[id],
				labelNames[labels[id]], labelNames[want[id]])
		}
	}
}

// TestSidecarLabelRoundTrip: write then read returns the names, the
// per-mesh triangle ids and the labels unchanged — the sidecar format's
// contract.
func TestSidecarLabelRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.render.mats")
	table := []string{"a.vmat", "b.vmat"}
	mats := [][]uint16{{0, 1, 1}, {0}}
	labels := []uint8{labelSolid, labelClear}
	if err := writeMaterials(path, table, mats, labels); err != nil {
		t.Fatalf("writeMaterials: %v", err)
	}
	gotTable, gotMats, gotLabels, err := readMaterials(path)
	if err != nil {
		t.Fatalf("readMaterials: %v", err)
	}
	if len(gotTable) != 2 || gotTable[0] != table[0] || gotTable[1] != table[1] {
		t.Errorf("table = %v, want %v", gotTable, table)
	}
	if len(gotLabels) != 2 || gotLabels[0] != labelSolid || gotLabels[1] != labelClear {
		t.Errorf("labels = %v, want %v", gotLabels, labels)
	}
	if len(gotMats) != 2 || len(gotMats[0]) != 3 || gotMats[0][1] != 1 || gotMats[1][0] != 0 {
		t.Errorf("mats = %v, want %v", gotMats, mats)
	}
}

// TestDecodeUV0Formats pins the TEXCOORD reader against the DXGI formats the
// world and prop meshes carry: R32G32_FLOAT (16) and R16G16_SNORM (37); an
// unknown format yields no UVs (never a misread coordinate).
func TestDecodeUV0Formats(t *testing.T) {
	f32 := []byte{
		0x00, 0x00, 0x00, 0x3f, 0x00, 0x00, 0x80, 0xbe, // 0.5, -0.25
		0x00, 0x00, 0x80, 0x3f, 0x00, 0x00, 0x00, 0x00, // 1.0, 0.0
	}
	got := decodeUV0(f32, 8, 0, 2, dxgiR32G32Float)
	if got == nil || got[0] != (source2.Vec2{0.5, -0.25}) || got[1] != (source2.Vec2{1, 0}) {
		t.Errorf("R32G32_FLOAT = %v", got)
	}
	snorm := []byte{0x00, 0x40, 0x00, 0xc0, 0x00, 0x00, 0x00, 0x00} // +16384, -16384 | 0, 0
	got = decodeUV0(snorm, 4, 0, 2, dxgiR16G16SNorm)
	if got == nil || got[0][0] < 0.49 || got[0][0] > 0.51 || got[0][1] > -0.49 || got[0][1] < -0.51 {
		t.Errorf("R16G16_SNORM = %v", got)
	}
	if decodeUV0(f32, 8, 0, 2, 42) != nil {
		t.Error("unsupported format produced UVs")
	}
	if decodeUV0(f32, 4, 0, 2, dxgiR32G32Float) != nil {
		t.Error("field wider than the element produced UVs")
	}
}

// TestAlphaReferenceScaling: the material's own reference, the conventional
// default, and the byte comparison the renderer applies.
func TestAlphaReferenceScaling(t *testing.T) {
	if got := (&materialDecl{}).alphaReference(); got != 128 {
		t.Errorf("default = %d, want 128 (0.5)", got)
	}
	if got := (&materialDecl{alphaRef: 0.7, hasAlphaRef: true}).alphaReference(); got != 179 {
		t.Errorf("0.7 = %d, want 179 (ceil 178.5)", got)
	}
	if got := (&materialDecl{alphaRef: 1, hasAlphaRef: true}).alphaReference(); got != 255 {
		t.Errorf("1.0 = %d, want 255", got)
	}
	if got := (&materialDecl{alphaRef: -1, hasAlphaRef: true}).alphaReference(); got != 0 {
		t.Errorf("negative = %d, want 0", got)
	}
}
