package mappack

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The loading-screen tile's extraction contract (loadingscreen.go):
// the slide is cropped to a centered square, Gaussian-downscaled to
// loadingTileSize and dimmed; the pack pass writes it beside the radar
// (best-effort — a missing slide is a note, never an error). Fixtures
// are synthetic: no Valve asset is committed (the acquisition posture).

// solidSlide builds a slide whose MARGINS (outside the centered square
// crop) are red and whose square is green: a crop that takes the wrong
// horizontal window leaks red into the tile, which the pixel checks
// below catch. 160×90 keeps the same 16:9 shape as the real slides.
func solidSlide(t *testing.T) *image.NRGBA {
	t.Helper()
	const w, h = 160, 90
	const red, green = 255, 255 // the MARGIN pixels are red, the square's green
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	margin := (w - h) / 2 // the centered square is [margin, margin+h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := img.PixOffset(x, y)
			if x < margin || x >= margin+h {
				img.Pix[o+0] = red // R
				img.Pix[o+1] = 0   // G
			} else {
				img.Pix[o+1] = green // G
			}
			img.Pix[o+2] = 0   // B
			img.Pix[o+3] = 255 // A
		}
	}
	return img
}

// TestLoadingTileFrom pins the three mutations: the output is
// loadingTileSize square with opaque alpha, the centered crop drops the
// red margins, and RGB is multiplied by loadingDim.
func TestLoadingTileFrom(t *testing.T) {
	tile := loadingTileFrom(solidSlide(t))
	if b := tile.Bounds(); b.Dx() != loadingTileSize || b.Dy() != loadingTileSize {
		t.Fatalf("tile bounds %v, want %d×%d", b, loadingTileSize, loadingTileSize)
	}
	greenDimmed := float64(255) * loadingDim // the dimmed green
	want := uint8(greenDimmed + 0.5)
	check := func(x, y int) {
		c := tile.NRGBAAt(x, y)
		if c.A != 255 {
			t.Errorf("(%d,%d) alpha = %d, want opaque 255", x, y, c.A)
		}
		if c.R > 30 {
			t.Errorf("(%d,%d) R = %d — the red margin leaked past the centered crop", x, y, c.R)
		}
		if c.G < want-8 || c.G > want+8 {
			t.Errorf("(%d,%d) G = %d, want the dimmed green ~%d", x, y, c.G, want)
		}
	}
	check(loadingTileSize/2, loadingTileSize/2) // interior
	check(0, loadingTileSize/2)                 // left edge (a left-aligned crop would be red here)
	check(loadingTileSize-1, loadingTileSize/2) // right edge
}

// slideVPK builds a synthetic install whose VPK holds one radar and, at
// the given tier path ("" for none), one PNG_DXT5 loading-screen slide.
func slideVPK(t *testing.T, slidePath string) (install string) {
	t.Helper()
	install = t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c": buildVTex(t, 8, 8, vtexFormatBGRA8888, bgraPix(8, 8), true),
	}
	if slidePath != "" {
		files[slidePath] = buildVTex(t, 160, 90, vtexFormatPNGDXT5, pngBytes(t, solidSlide(t)), false)
	}
	buildVPK(t, csgo, files)
	return install
}

// TestExtractMapPackWritesLoadingScreen: a pack job writes the map's
// loading.png (512², opaque) beside the radar and reports no note — the
// happy path of the tile background.
func TestExtractMapPackWritesLoadingScreen(t *testing.T) {
	install := slideVPK(t, loadingScreenPfx+"1080p/de_dust2_png.vtex_c")
	out := t.TempDir()

	maps, _, errs, err := ExtractMapPacksAndGeometry(install, out, WithMapSet([]string{"de_dust2"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(maps) != 1 || maps[0].Map != "de_dust2" {
		t.Fatalf("maps = %+v", maps)
	}
	if len(maps[0].Notes) != 0 {
		t.Errorf("notes = %v, want none (the slide is present)", maps[0].Notes)
	}
	raw, err := os.ReadFile(filepath.Join(out, "de_dust2", packLoadingPNG))
	if err != nil {
		t.Fatalf("loading.png: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("loading.png decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != loadingTileSize || b.Dy() != loadingTileSize {
		t.Errorf("loading.png bounds %v, want %d×%d", b, loadingTileSize, loadingTileSize)
	}
}

// TestExtractMapPackLoadingScreenMissing: a map whose install has no
// slide still extracts its pack — the background is a NOTE on the
// result, never an error, and no loading.png is written.
func TestExtractMapPackLoadingScreenMissing(t *testing.T) {
	install := slideVPK(t, "")
	out := t.TempDir()

	maps, _, errs, err := ExtractMapPacksAndGeometry(install, out, WithMapSet([]string{"de_dust2"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("a missing loading screen must not fail the run, got: %v", errs)
	}
	if len(maps) != 1 {
		t.Fatalf("maps = %+v, want the pack to extract anyway", maps)
	}
	if len(maps[0].Notes) != 1 {
		t.Errorf("notes = %v, want exactly one missing-screen note", maps[0].Notes)
	}
	if _, err := os.Stat(filepath.Join(out, "de_dust2", packLoadingPNG)); !os.IsNotExist(err) {
		t.Errorf("loading.png stat = %v, want not-exist", err)
	}
}

// TestExtractLoadingScreenTierFallback: the 1080p slide is preferred,
// and a tier gap falls back to the next tier the install does have
// (360p here) instead of reporting the screen missing.
func TestExtractLoadingScreenTierFallback(t *testing.T) {
	install := slideVPK(t, loadingScreenPfx+"360p/de_dust2_png.vtex_c")
	pak := filepath.Join(install, "game", "csgo", "pak01_dir.vpk")
	v, err := openVPK(pak)
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()

	dir := t.TempDir()
	if note := extractLoadingScreen(v, "de_dust2", dir); note != "" {
		t.Fatalf("360p-only install reported a note: %s", note)
	}
	if _, err := os.Stat(filepath.Join(dir, packLoadingPNG)); err != nil {
		t.Fatalf("loading.png from the 360p tier: %v", err)
	}
}
