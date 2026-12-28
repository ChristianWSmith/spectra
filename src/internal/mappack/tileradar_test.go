package mappack

import (
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// TestRadarDetailKeys pins the radar detail: it is the default, an unset or unknown key reads as it, it
// has no drawn units per px, and only the drawn details draw.
func TestRadarDetailKeys(t *testing.T) {
	if TileDetailDefault != TileDetailRadar || TileDetailRadar != "radar" {
		t.Fatalf("default %q, radar %q", TileDetailDefault, TileDetailRadar)
	}
	for _, key := range []string{"", "bogus", "radar"} {
		if got := NormalizeTileDetail(key); got != "radar" {
			t.Errorf("NormalizeTileDetail(%q) = %q, want radar", key, got)
		}
	}
	if TileDetailUpp("radar") != 0 || TileDetailUpp("") != 0 {
		t.Error("the radar detail has units per px")
	}
	if TileDetailDrawn("radar") || TileDetailDrawn("") {
		t.Error("the radar detail draws the map")
	}
	for _, key := range []string{"fhd", "qhd", "uhd4k", "uhd8k"} {
		if !TileDetailDrawn(key) {
			t.Errorf("%s does not draw the map", key)
		}
	}
	if NormalizeTileDetail("fhd") != "fhd" {
		t.Error("a drawn detail is not kept")
	}
	if key, ok := TileDetailKeyOf(0); ok {
		t.Errorf("units per px 0 named the detail %q", key)
	}
	if TileDetailFiner("radar", 0.7) {
		t.Error("the radar detail is finer than a drawn one")
	}
}

// TestRadarFactorIsTheSmallestPowerForFhd pins the factor rule: the smallest power of two that makes the
// picture at least as fine as the fhd detail, which the picture's units per px then shows.
func TestRadarFactorIsTheSmallestPowerForFhd(t *testing.T) {
	fhd := TileDetailUpp("fhd")
	for _, tc := range []struct {
		srcW  int
		scale float64
		want  int
	}{
		{1024, 1.0, 1},
		{1024, 4.5, 4},
		{1024, 5.0, 4},
		{512, 4.5, 8},
		{2048, 4.5, 2},
	} {
		got := radarFactor(tc.srcW, tc.scale)
		if got != tc.want {
			t.Errorf("radarFactor(%d, %v) = %d, want %d", tc.srcW, tc.scale, got, tc.want)
		}
		upp := tc.scale * 1024 / float64(tc.srcW*got)
		if upp > fhd+1e-9 {
			t.Errorf("radarFactor(%d, %v): units per px %v is coarser than fhd %v", tc.srcW, tc.scale, upp, fhd)
		}
		if got > 1 && tc.scale*1024/float64(tc.srcW*got/2) <= fhd {
			t.Errorf("radarFactor(%d, %v) = %d is not the smallest power", tc.srcW, tc.scale, got)
		}
	}
}

// TestRadarTileWeights pins the progress share of a radar map: no planning, and a drawing share that
// fits the drawn ones.
func TestRadarTileWeights(t *testing.T) {
	plan, draw := TileWeights(0)
	if plan != 0 || draw != radarTileWeight {
		t.Errorf("radar weights = %d+%d, want 0+%d", plan, draw, radarTileWeight)
	}
	if TileWeight(0) != radarTileWeight {
		t.Errorf("TileWeight(0) = %d", TileWeight(0))
	}
	if radarTileWeight >= mapPartTiles {
		t.Errorf("radar tiles weigh %d, not less than the finest drawn ones (%d)", radarTileWeight, mapPartTiles)
	}
}

// TestRadarMapTakesNoHeavySlot pins the memory rule: a radar map job takes an ordinary token only, and a
// drawn one still takes the heavy token.
func TestRadarMapTakesNoHeavySlot(t *testing.T) {
	b := budget.New(1)
	radar := extractConfig{budget: b}
	h, release := radar.takeMapToken("de_radar")
	if h != nil {
		t.Error("a radar map took the heavy slot")
	}
	if workTokenFree(b) {
		t.Error("a radar map holds no work token")
	}
	release()
	if !workTokenFree(b) {
		t.Error("release did not give the work token back")
	}

	drawn := extractConfig{budget: b}
	WithTileDetail("fhd")(&drawn)
	hd, releaseD := drawn.takeMapToken("de_drawn")
	if hd == nil {
		t.Error("a drawn map did not take the heavy slot")
	}
	if workTokenFree(b) {
		t.Error("a drawn map holds no work token")
	}
	releaseD()
	if !workTokenFree(b) {
		t.Error("release of the drawn map did not give the token back")
	}

	var none extractConfig
	h0, release0 := none.takeMapToken("x")
	if h0 != nil {
		t.Error("an unbudgeted radar map took a heavy slot")
	}
	release0()
}

// workTokenFree reports whether a work token of b is free now (a parked acquire with a closed done gives up
// at once when no token is free).
func workTokenFree(b *budget.Budget) bool {
	done := make(chan struct{})
	close(done)
	if b.AcquireWait(done) {
		b.Release()
		return true
	}
	return false
}

// TestTileDetailDiffersByKind pins that the kind of a set decides the redraw, both ways: a radar set is
// not a drawn detail even at the same units per px, and a drawn set is not the radar image.
func TestTileDetailDiffersByKind(t *testing.T) {
	mapDir := t.TempDir()
	if TileDetailDiffers(mapDir, 0) || TileDetailDiffers(mapDir, 1.1) {
		t.Fatal("a map with no tiles counts as differing")
	}
	writeSet := func(idx radartiles.Index) {
		t.Helper()
		dir := filepath.Join(mapDir, tilesDirName, "default")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(idx)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a radar set at 1.1 units per px
	writeSet(radartiles.Index{Tile: 512, Upp: 1.1, Width: 4096, Height: 4096, Levels: 1, Have: [][]string{{}}, Source: radartiles.RadarSource})
	if TileDetailDiffers(mapDir, 0) {
		t.Error("the radar detail counts a radar set as differing")
	}
	if !TileDetailDiffers(mapDir, 1.1) {
		t.Error("a drawn detail at the radar set's units per px counts the radar set as the same")
	}
	if !TileDetailDiffers(mapDir, 1.4) {
		t.Error("a drawn detail counts a radar set as the same")
	}
	if upp, ok := TilesUpp(mapDir); !ok || upp != 0 {
		t.Errorf("TilesUpp of a radar set = %v, %v; want 0, true", upp, ok)
	}

	// a drawn set at 1.1 units per px
	writeSet(radartiles.Index{Tile: 512, Upp: 1.1, Width: 900, Height: 900, Levels: 1, Have: [][]string{{}}})
	if TileDetailDiffers(mapDir, 1.1) {
		t.Error("a drawn set at the chosen detail counts as differing")
	}
	if !TileDetailDiffers(mapDir, 0) {
		t.Error("the radar detail does not count a drawn set as differing")
	}
	if upp, ok := TilesUpp(mapDir); !ok || upp != 1.1 {
		t.Errorf("TilesUpp of a drawn set = %v, %v", upp, ok)
	}
}

// TestEmptyRadarSectionKeepsTheSet pins the failed section of a radar map: a missing texture gives a set
// with no tile at the default's geometry, and the default section's own texture is what it upscales.
func TestEmptyRadarSectionKeepsTheSet(t *testing.T) {
	const scale = 4.5
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	src.Pix[3] = 255
	t0 := &imageTiles{
		cs2Dir: t.TempDir(), mapName: "de_none", scale: scale,
		sections: []string{"default", "upper"}, def: src,
		defWidth: 64 * radarFactor(64, scale),
	}
	lv, err := t0.Level(context.Background(), "upper")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lv.(*emptyImageLevel); !ok {
		t.Fatalf("a section with no texture is %T, want an empty set", lv)
	}
	dir := t.TempDir()
	idx, err := lv.WriteSet(context.Background(), dir, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if idx.Source != radartiles.RadarSource || idx.Width != t0.defWidth || len(idx.Have[0]) != 0 {
		t.Errorf("empty set = %+v", idx)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.json")); err != nil {
		t.Errorf("empty set has no index.json: %v", err)
	}
	if _, err := t0.Level(context.Background(), "nope"); err == nil {
		t.Error("an unknown section is decided")
	}
}
