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

// pixBox is the world box inside pixel (c, r) of keepRadar, clear of its edges.
func pixBox(c, r int) (float64, float64, float64, float64) {
	return float64(16*c + 5), float64(-16*r - 11), float64(16*c + 11), float64(-16*r - 5)
}

// ring paints the closed rectangle outline from (x0,y0) to (x1,y1) inclusive.
func ring(paint map[[2]int]uint8, x0, y0, x1, y1 int) {
	for x := x0; x <= x1; x++ {
		paint[[2]int{x, y0}] = 255
		paint[[2]int{x, y1}] = 255
	}
	for y := y0; y <= y1; y++ {
		paint[[2]int{x0, y}] = 255
		paint[[2]int{x1, y}] = 255
	}
}

// keptPixels keeps an enclosed transparent area: the flood starts at the
// image border and walks clear pixels four-directionally, so a transparent
// pocket inside the painted footprint is never reached (kept), while the
// transparent exterior is (culled). Direct pin of the kept-pixel step, with
// the synthetic image the keeper tests drive through newRadarKeeper.
func TestKeptPixelsKeepsEnclosedTransparency(t *testing.T) {
	const w, h = 16, 16
	paint := make([]bool, w*h)
	// A closed square outline of painted pixels from (4,4) to (11,11).
	for x := 4; x <= 11; x++ {
		paint[4*w+x], paint[11*w+x] = true, true
	}
	for y := 4; y <= 11; y++ {
		paint[y*w+4], paint[y*w+11] = true, true
	}
	kept := keptPixels(paint, w, h)
	if !kept[7*w+7] {
		t.Error("transparent pixel enclosed by paint: want kept, got culled")
	}
	if kept[0] {
		t.Error("clear border pixel: want culled (the flood reaches it)")
	}
	if kept[1*w+1] {
		t.Error("clear pixel open to the border: want culled")
	}
	if !kept[4*w+4] {
		t.Error("painted pixel: want kept")
	}
}

// Clear pixels enclosed by paint are not outside, so their cells are kept.
func TestKeeperEnclosedClearPocketIsKept(t *testing.T) {
	paint := map[[2]int]uint8{}
	ring(paint, 20, 20, 30, 30)
	k := keeperOf(t, keepRadar(paint))
	if !k.Keeps(pixBox(25, 25)) {
		t.Fatal("clear pocket enclosed by paint is culled; want kept")
	}
	if k.Keeps(pixBox(10, 10)) {
		t.Fatal("clear area open to the border is kept; want culled")
	}
}

// A clear bay open to the border (the ring has a gap) is outside, so culled.
func TestKeeperClearBayOpenToBorderIsCulled(t *testing.T) {
	paint := map[[2]int]uint8{}
	ring(paint, 20, 20, 30, 30)
	for x := 24; x <= 27; x++ {
		delete(paint, [2]int{x, 20})
	}
	k := keeperOf(t, keepRadar(paint))
	if k.Keeps(pixBox(25, 25)) {
		t.Fatal("clear bay reached through a gap in the paint is kept; want culled")
	}
}

// The ring's corner (30,30) is clear, and (29,29) inside touches it only
// diagonally. Four-way flooding cannot cross that, so the pocket stays kept.
func TestKeeperDiagonalGapDoesNotLeak(t *testing.T) {
	paint := map[[2]int]uint8{}
	ring(paint, 20, 20, 30, 30)
	delete(paint, [2]int{30, 30})
	k := keeperOf(t, keepRadar(paint))
	if !k.Keeps(pixBox(29, 29)) {
		t.Fatal("pocket that touches the outside only diagonally is culled; want kept")
	}
}

// The pocket is sealed only by the union of two layers: layer one has a gap
// along the top edge that layer two fills. Merged, it is enclosed and kept.
func TestKeeperPocketEnclosedByTwoLayersIsKept(t *testing.T) {
	one := map[[2]int]uint8{}
	ring(one, 20, 20, 30, 30)
	for x := 20; x <= 30; x++ {
		delete(one, [2]int{x, 20})
	}
	two := map[[2]int]uint8{}
	for x := 20; x <= 30; x++ {
		two[[2]int{x, 20}] = 255
	}
	if k := keeperOf(t, keepRadar(one)); k.Keeps(pixBox(25, 25)) {
		t.Fatal("layer one alone: pocket kept; want culled (it opens to the border)")
	}
	if k := keeperOf(t, keepRadar(one), keepRadar(two)); !k.Keeps(pixBox(25, 25)) {
		t.Fatal("pocket enclosed by the union of two layers is culled; want kept")
	}
}

// Hidden text or a letter in the top-left corner (a closed O here) must not
// hem the fill in: the clear area beyond it still counts as outside, while the
// enclosed clear inside the O is kept.
func TestKeeperCornerPaintDoesNotHemFill(t *testing.T) {
	paint := map[[2]int]uint8{}
	ring(paint, 0, 0, 6, 6)
	k := keeperOf(t, keepRadar(paint))
	if !k.Keeps(pixBox(3, 3)) {
		t.Fatal("clear inside a closed letter is culled; want kept (enclosed)")
	}
	if k.Keeps(pixBox(10, 10)) {
		t.Fatal("clear area beyond a corner letter is kept; want culled (open to the border)")
	}
	if k.Keeps(pixBox(12, 0)) {
		t.Fatal("clear border pixel beside a corner letter is kept; want culled")
	}
}

// Layers of different sizes cannot be merged pixel for pixel: no keeper.
func TestKeeperDifferentSizesGivesNoKeeper(t *testing.T) {
	small := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	small.SetNRGBA(1, 1, color.NRGBA{A: 255})
	if got := newRadarKeeper([]*image.NRGBA{keepRadar(map[[2]int]uint8{{5, 5}: 255}), small}, keepOverview()); got != nil {
		t.Fatal("layers of different sizes: keeper, want nil (no cull)")
	}
}
