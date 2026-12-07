package mappack

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
)

// writeMaskRadar writes a synthetic <name>/radar.png under dir for
// loadMarchMask's first source directory.
func writeMaskRadar(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name, "radar.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
}

// The radar alpha mask's POLARITY, pinned against a synthetic radar:
// playable paint (opaque) is KEPT, transparency is CULLED (the owner's
// "alpha marks non-playable area" verified empirically against real
// radars — bomb-site centres alpha 255, void corners alpha 0–30; the
// semi-transparent playable paint some radars carry (measured 152 on an
// inferno site sample) must survive the 128 threshold), and anything
// outside the radar image is culled. A nil mask keeps everything.
func TestMarchMaskPolarity(t *testing.T) {
	const name = "de_masktest"
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	setA := func(x, y int, a uint8) {
		img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: a})
	}
	setA(0, 0, 255) // opaque → playable
	setA(1, 0, 0)   // transparent → non-playable
	setA(2, 0, 30)  // faint void haze → non-playable
	setA(3, 0, 152) // semi-transparent playable paint → playable
	writeMaskRadar(t, dir, name, img)

	// Transform: pos (0, 64), scale 4 → world x 0..16, y 48..64 maps the
	// 4×4 logical raster 1:1 onto the 4×4 PNG (pw/lw = 1).
	m := loadMarchMask(name, packXform{PosX: 0, PosY: 64, Scale: 4}, 4, 4, dir)
	if m == nil {
		t.Fatal("loadMarchMask returned nil for a present radar.png")
	}
	cases := []struct {
		x, y float64
		want bool
		why  string
	}{
		{2, 62, true, "opaque pixel (255) = playable → kept"},
		{6, 62, false, "transparent pixel (0) = non-playable → culled"},
		{10, 62, false, "void haze (30 < 128) → culled"},
		{14, 62, true, "semi-transparent playable paint (152 ≥ 128) → kept"},
		{20, 62, false, "outside the radar image → culled"},
		{2, 40, false, "outside the radar image in y → culled"},
	}
	for _, c := range cases {
		if got := m.kept(c.x, c.y); got != c.want {
			t.Errorf("kept(%g, %g) = %v, want %v (%s)", c.x, c.y, got, c.want, c.why)
		}
	}
	var nilMask *marchMask
	if !nilMask.kept(1, 1) {
		t.Error("a nil mask must keep everything (the no-radar fallback)")
	}
}

// dropExtentRegions' rule: a region whose bounding rectangle claims more
// than marchExtentShareMax of the marched footprint (kept cells ×
// CellSize²) is the extent, not a place, and leaves the set the eval and
// the renderer consume; everything else passes through in order. keptCells
// = 0 (no mask, no march) must never drop anything.
func TestDropExtentRegions(t *testing.T) {
	const cells = 1000 // 1000 × 16² = 256000 u² of playable footprint
	limit := marchExtentShareMax * float64(cells) * elevzone.CellSize * elevzone.CellSize
	mk := func(w, h float64) elevzone.Region { return elevzone.Region{X: 0, Y: 0, W: w, H: h} }
	in := []elevzone.Region{
		mk(16, 16),   // trivially inside
		mk(512, 512), // 262144 > limit — the extent artifact
		mk(384, 160), // 61440 ≤ limit — a place
		mk(400, 160), // 64000 ≤ limit, still a place
	}
	out, dropped, keep := dropExtentRegions(in, cells)
	if dropped != 1 {
		t.Fatalf("dropped = %d, want 1 (only the 512×512 extent box)", dropped)
	}
	if len(out) != 3 {
		t.Fatalf("len(out) = %d, want 3", len(out))
	}
	want := []float64{16 * 16, 384 * 160, 400 * 160}
	for i, w := range want {
		if out[i].W*out[i].H != w {
			t.Errorf("out[%d] area = %v, want %v (order must be preserved)", i, out[i].W*out[i].H, w)
		}
	}
	// Exactly at the share stays (the bound is strictly greater than):
	// 400×160 = 64000 = marchExtentShareMax × footprint, kept above.
	if out[2].W*out[2].H != limit {
		t.Fatalf("fixture drift: 400×160 = %v, want the limit %v", out[2].W*out[2].H, limit)
	}
	// The keep indices are the survivor's input positions (the --zoneprov
	// merge groups follow them through the drop).
	if len(keep) != 3 || keep[0] != 0 || keep[1] != 2 || keep[2] != 3 {
		t.Errorf("keep = %v, want [0 2 3]", keep)
	}
	// No footprint (nil mask / no march) → nothing is ever dropped.
	if _, d, k := dropExtentRegions(in, 0); d != 0 || len(k) != len(in) {
		t.Errorf("keptCells=0 dropped %d regions (keep %v), want 0 and every index", d, k)
	}
}

// The mask audit's |A| counts the alpha-kept cells over the radar's own
// world extent: a fully opaque 2×2 radar at scale 16 covers exactly 2×2
// lattice cells of 16u, all kept; no mask → no extent, 0 cells.
func TestMarchMaskAuditCells(t *testing.T) {
	const name = "de_maskaudit"
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	writeMaskRadar(t, dir, name, img)
	m := loadMarchMask(name, packXform{PosX: 0, PosY: 64, Scale: 16}, 2, 2, dir)
	if n := auditMarchMask(m); n != 4 {
		t.Errorf("auditMarchMask = %d kept cells, want 4 (2×2 cells of 16u)", n)
	}
	if auditMarchMask(nil) != 0 {
		t.Error("auditMarchMask(nil) must be 0 (no extent to sweep)")
	}
}
