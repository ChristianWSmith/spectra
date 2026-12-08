package mappack

import (
	"image"
	"image/color"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// keepRadar is a 64x64 radar on the overview transform pos (0,0), scale 1
// (16 world units per pixel): pixel (c, r) covers x in [16c, 16c+16) and
// y in [-16r-16, -16r).
func keepRadar(paint map[[2]int]uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for p, a := range paint {
		img.SetNRGBA(p[0], p[1], color.NRGBA{A: a})
	}
	return img
}

func keepOverview() *Overview {
	return &Overview{PosX: 0, PosY: 0, Scale: 1}
}

func keeperOf(t *testing.T, imgs ...*image.NRGBA) floors.Keeper {
	t.Helper()
	k := newRadarKeeper(imgs, keepOverview())
	if k == nil {
		t.Fatal("newRadarKeeper = nil, want a keeper")
	}
	return k
}

// Pixel (10, 10) of keepRadar spans x [160, 176) and y [-176, -160).
func TestKeeperSkipsFullyClearBox(t *testing.T) {
	k := keeperOf(t, keepRadar(map[[2]int]uint8{{10, 10}: 255}))
	if k.Keeps(0, -100, 100, -50) {
		t.Fatal("a box over only clear pixels is kept; want skipped")
	}
}

func TestKeeperKeepsPaintedPixel(t *testing.T) {
	k := keeperOf(t, keepRadar(map[[2]int]uint8{{10, 10}: 255}))
	if !k.Keeps(165, -170, 170, -165) {
		t.Fatal("a box over an opaque pixel is skipped; want kept")
	}
}

// Alpha exactly 0 is the only clear value: alpha 1 keeps.
func TestKeeperAlphaOneKeeps(t *testing.T) {
	k := keeperOf(t, keepRadar(map[[2]int]uint8{{10, 10}: 1}))
	if !k.Keeps(165, -170, 170, -165) {
		t.Fatal("alpha 1 pixel is skipped; want kept (no threshold)")
	}
}

// A cell whose 32-unit margin reaches a painted pixel stays: the cell centre
// at x = 130 has its box [90, 170] over the pixel's column at [160, 176).
func TestKeeperCellMarginKeepsNeighbour(t *testing.T) {
	k := keeperOf(t, keepRadar(map[[2]int]uint8{{10, 10}: 255}))
	const cx, cy = 130.0, -168.0
	if !k.Keeps(cx-40, cy-40, cx+40, cy+40) {
		t.Fatal("cell within the margin of a painted pixel is skipped")
	}
	if k.Keeps(100-40, -168-40, 100+40, -168+40) {
		t.Fatal("cell 60 units from the pixel is kept; want skipped")
	}
}

// Everything beyond the image edge is clear (owner ruling): a box entirely
// outside keeps nothing, while a box straddling the edge keeps the part inside.
func TestKeeperOutsideImageIsClear(t *testing.T) {
	k := keeperOf(t, keepRadar(map[[2]int]uint8{{0, 0}: 255}))
	if k.Keeps(2000, 2000, 2100, 2100) {
		t.Fatal("box beyond the image is kept; want culled")
	}
	if k.Keeps(-100, 10, -1, 30) {
		t.Fatal("box left of the image is kept; want culled")
	}
	if !k.Keeps(-100, -8, 8, 8) {
		t.Fatal("box straddling the image corner over a painted pixel is skipped")
	}
}

// A second layer (nuke's lower radar) keeps what the primary clears.
func TestKeeperSecondLayerKeeps(t *testing.T) {
	k := keeperOf(t,
		keepRadar(map[[2]int]uint8{{0, 0}: 255}),
		keepRadar(map[[2]int]uint8{{40, 40}: 255}),
	)
	// Pixel (40, 40) of layer two spans x [640, 656), y [-656, -640).
	if !k.Keeps(645, -650, 650, -645) {
		t.Fatal("box over a second-layer painted pixel is skipped")
	}
}

func TestKeeperFallbacks(t *testing.T) {
	if got := newRadarKeeper(nil, keepOverview()); got != nil {
		t.Fatal("no layers: keeper, want nil (no cull)")
	}
	clear := keepRadar(nil)
	if got := newRadarKeeper([]*image.NRGBA{clear}, keepOverview()); got != nil {
		t.Fatal("fully transparent radar: keeper, want nil (no cull)")
	}
	if got := newRadarKeeper([]*image.NRGBA{image.NewNRGBA(image.Rect(0, 0, 0, 0))}, keepOverview()); got != nil {
		t.Fatal("empty image: keeper, want nil")
	}
	// A fully opaque radar naturally culls nothing.
	full := keepRadar(map[[2]int]uint8{})
	for i := range full.Pix {
		if i%4 == 3 {
			full.Pix[i] = 255
		}
	}
	k := keeperOf(t, full)
	if !k.Keeps(0, -10, 10, 0) {
		t.Fatal("opaque radar culls its own pixels")
	}
}

// No install (or no radar) is no keeper, never an error.
func TestLoadFloorKeeperWithoutInstallIsNil(t *testing.T) {
	if got := loadFloorKeeper(t.TempDir(), "de_nuke"); got != nil {
		t.Fatal("no install: keeper, want nil")
	}
}
