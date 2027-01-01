package mappack

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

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

// TestReadMapTakesOnlyAnOrdinaryToken pins the memory rule of the read: a radar map job takes an ordinary
// work token and no heavy slot, and gives the token back.
func TestReadMapTakesOnlyAnOrdinaryToken(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	c := extractConfig{budget: b}
	release, _ := c.takeMapToken()
	if workTokenFree(b) {
		t.Error("a radar map holds no work token")
	}
	release()
	if !workTokenFree(b) {
		t.Error("release did not give the work token back")
	}
	var none extractConfig
	release, _ = none.takeMapToken()
	release()
}

// workTokenFree reports whether a work token of b is free now (a parked acquire with a closed done gives up
// at once when no token is free).
func workTokenFree(b *budget.Budget) bool {
	done := make(chan struct{})
	close(done)
	if j, ok := b.Acquire(done, "test", ""); ok {
		j.Release()
		return true
	}
	return false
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
