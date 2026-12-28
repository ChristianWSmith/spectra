package radartiles

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"

	"golang.org/x/image/draw"
)

// The game's own radar image as a tile set (WriteRadarSet): the picture is upscaled with Lanczos-3 by an
// integer factor, cut into the same 512 px tiles and levels as a drawn set, so the viewers read both alike.
// The source is small (a 1024 px texture), so it stays in memory; the upscaled picture (up to 8192 px a
// side) is never held whole: each block is scaled from the source on its own.

// RadarSource is the Source of an index of WriteRadarSet.
const RadarSource = "radar"

// lanczosTaps is the reach of the Lanczos-3 kernel in source px on each side of a sample.
const lanczosTaps = 3

// lanczosMargin is the source px a block is scaled with beyond the ones it covers: the kernel's reach,
// plus one px of rounding, so a block's pixels read the same source pixels the whole picture reads.
const lanczosMargin = lanczosTaps + 1

// WriteRadarSet writes the radar image src (square, straight alpha) upscaled by factor (a power of two,
// at most BlockSize) into dir, the way WriteSet writes a drawn map: <dir>/<level>/<x>_<y>.webp, then
// <dir>/index.json last. mapScale is the overview's units per px of the 1024 px frame, so the level 0
// picture is w = len(src) * factor px wide and Upp = mapScale * 1024 / w.
func WriteRadarSet(ctx context.Context, dir string, src *image.NRGBA, factor int, mapScale float64, progress Progress) (*Index, error) {
	if src == nil {
		return nil, errors.New("radartiles: no radar image")
	}
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw <= 0 || sw != sh || src.Rect.Min != (image.Point{}) {
		return nil, fmt.Errorf("radartiles: radar image %dx%d is not a square at the origin", sw, sh)
	}
	if factor < 1 || factor&(factor-1) != 0 || factor > BlockSize {
		return nil, fmt.Errorf("radartiles: radar factor %d is not a power of two up to %d", factor, BlockSize)
	}
	if !(mapScale > 0) {
		return nil, errors.New("radartiles: radar image needs a positive map scale")
	}
	w := sw * factor
	n := int(math.Ceil(float64(w)/TileSize)) * TileSize
	have, levels, err := renderGrid(ctx, n,
		func(bx, by int) bool { return bx < w && by < w },
		func(bx, by int) (*image.NRGBA, error) {
			return upscaleBlock(src, factor, w, bx, by, BlockSize), nil
		},
		fileSink(dir), progress)
	if err != nil {
		return nil, err
	}
	idx := &Index{Tile: TileSize, Upp: mapScale * 1024 / float64(w), Width: w, Height: w, Levels: levels, Have: have,
		Source: RadarSource, SourceUpp: mapScale * 1024 / float64(sw)}
	return idx, writeIndex(dir, idx)
}

// WriteEmptySet writes a radar set with no tiles (a section whose radar image is missing), at the
// geometry of a radar set of w px wide at the map scale: one level with no tile, like a drawn set
// with nothing drawn.
func WriteEmptySet(dir string, mapScale float64, w int) (*Index, error) {
	if w <= 0 || !(mapScale > 0) {
		return nil, errors.New("radartiles: empty set needs a width and a map scale")
	}
	idx := &Index{Tile: TileSize, Upp: mapScale * 1024 / float64(w), Width: w, Height: w, Levels: 1,
		Have: [][]string{{}}, Source: RadarSource}
	return idx, writeIndex(dir, idx)
}

// upscaleBlock returns the size square of the upscaled picture at level-0 px (bx, by), the picture being
// w px wide and src scaled by factor. The block is scaled from the source window that covers it plus the
// kernel's margin; the window stops at the source's edges, as the whole picture does, so the pixels are
// those of the whole picture. Pixels outside the picture are transparent. draw's kernels read RGBA
// values (premultiplied), so transparent pixels add no colour to their neighbours.
func upscaleBlock(src *image.NRGBA, factor, w, bx, by, size int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	if bx >= w || by >= w {
		return out
	}
	x1, y1 := min(bx+size, w), min(by+size, w)
	sw := src.Rect.Dx()
	sx0 := max(bx/factor-lanczosMargin, 0)
	sy0 := max(by/factor-lanczosMargin, 0)
	sx1 := min(ceilDiv(x1, factor)+lanczosMargin, sw)
	sy1 := min(ceilDiv(y1, factor)+lanczosMargin, sw)
	// the window is whole source px at factor level-0 px each, so the scaling ratio is exactly 1/factor
	tmp := image.NewRGBA(image.Rect(0, 0, (sx1-sx0)*factor, (sy1-sy0)*factor))
	lanczos3.Scale(tmp, tmp.Bounds(), src, image.Rect(sx0, sy0, sx1, sy1), draw.Src, nil)
	ox, oy := sx0*factor, sy0*factor
	for y := by; y < y1; y++ {
		for x := bx; x < x1; x++ {
			p := tmp.PixOffset(x-ox, y-oy)
			a := tmp.Pix[p+3]
			if a == 0 {
				continue
			}
			o := out.PixOffset(x-bx, y-by)
			for c := 0; c < 3; c++ {
				out.Pix[o+c] = uint8((int(tmp.Pix[p+c])*255 + int(a)/2) / int(a))
			}
			out.Pix[o+3] = a
		}
	}
	return out
}

// lanczos3 is the Lanczos-3 kernel (a = 3): L(t) = sinc(t)·sinc(t/3), drawn from the closed form (x/image/
// draw ships no Lanczos scaler; a *draw.Kernel is its extension point). No other filter is applied.
var lanczos3 = &draw.Kernel{
	Support: lanczosTaps,
	At: func(t float64) float64 {
		if t < 0 {
			t = -t
		}
		if t == 0 {
			return 1
		}
		if t >= lanczosTaps {
			return 0
		}
		return sinc(t) * sinc(t/lanczosTaps)
	},
}

// sinc is the normalized cardinal sine sin(pi x)/(pi x), sinc(0) = 1.
func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	px := math.Pi * x
	return math.Sin(px) / px
}

// ceilDiv is the ceiling of a / b for b > 0.
func ceilDiv(a, b int) int {
	return (a + b - 1) / b
}
