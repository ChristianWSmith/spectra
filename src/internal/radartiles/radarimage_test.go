package radartiles

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/image/draw"
)

// testRadar is a square picture with a gradient of colour and alpha, so every kernel tap matters.
func testRadar(n int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			o := im.PixOffset(x, y)
			im.Pix[o] = uint8(x * 255 / n)
			im.Pix[o+1] = uint8(y * 255 / n)
			im.Pix[o+2] = uint8((x*7 + y*13) % 256)
			im.Pix[o+3] = uint8(255 - (x*y*5)%256)
		}
	}
	return im
}

// wholeUpscale is the reference: the whole picture scaled at once, converted like upscaleBlock does.
func wholeUpscale(src *image.NRGBA, factor int) *image.NRGBA {
	w := src.Rect.Dx() * factor
	rgba := image.NewRGBA(image.Rect(0, 0, w, w))
	lanczos3.Scale(rgba, rgba.Bounds(), src, src.Rect, draw.Src, nil)
	out := image.NewNRGBA(image.Rect(0, 0, w, w))
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := rgba.Pix[i+3]
		if a == 0 {
			continue
		}
		for c := 0; c < 3; c++ {
			out.Pix[i+c] = uint8((int(rgba.Pix[i+c])*255 + int(a)/2) / int(a))
		}
		out.Pix[i+3] = a
	}
	return out
}

// maxStep is the largest difference of one channel of two images of the same size.
func maxStep(a, b *image.NRGBA) int {
	m := 0
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		if d < 0 {
			d = -d
		}
		m = max(m, d)
	}
	return m
}

// The blocks of a picture, scaled one by one, give the picture of the whole scaling: the same pixels,
// bit for bit (the margin reads the same source pixels, and the window's ratio is exact).
func TestUpscaleBlocksEqualWhole(t *testing.T) {
	for _, tc := range []struct{ n, factor, size int }{
		{37, 4, 16}, {37, 2, 32}, {24, 8, 64}, {16, 1, 8},
	} {
		src := testRadar(tc.n)
		whole := wholeUpscale(src, tc.factor)
		w := tc.n * tc.factor
		got := image.NewNRGBA(image.Rect(0, 0, w, w))
		for by := 0; by < w; by += tc.size {
			for bx := 0; bx < w; bx += tc.size {
				b := upscaleBlock(src, tc.factor, w, bx, by, tc.size)
				for y := 0; y < tc.size && by+y < w; y++ {
					for x := 0; x < tc.size && bx+x < w; x++ {
						copy(got.Pix[got.PixOffset(bx+x, by+y):][:4], b.Pix[b.PixOffset(x, y):][:4])
					}
				}
			}
		}
		if d := maxStep(got, whole); d != 0 {
			t.Errorf("n=%d factor=%d block=%d: blocks differ from the whole picture by %d", tc.n, tc.factor, tc.size, d)
		}
	}
}

// A transparent pixel next to a coloured one adds no dark or coloured fringe: every pixel with alpha
// keeps the colour of the opaque side.
func TestUpscaleAlphaEdgeNoFringe(t *testing.T) {
	const n = 16
	src := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n/2; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	w := n * 4
	b := upscaleBlock(src, 4, w, 0, 0, w)
	edge := 0
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			c := b.NRGBAAt(x, y)
			// the kernel reaches 3 source px (12 px here) past the edge; beyond that nothing is painted
			if x >= w/2+12+4 && c.A != 0 {
				t.Fatalf("transparent side painted at %d,%d: %v", x, y, c)
			}
			if c.A == 0 || c.A == 255 {
				continue
			}
			edge++
			if c.R < 250 || c.G > 4 || c.B > 4 {
				t.Fatalf("edge pixel %d,%d is not the red of the opaque side: %v", x, y, c)
			}
		}
	}
	if edge == 0 {
		t.Fatal("no partly transparent pixel at the edge: the test does not see the edge")
	}
}

// A radar set is written like a drawn one, with its upp, width and source in index.json, and its
// tiles listed in the index are the files on disk.
func TestWriteRadarSetIndex(t *testing.T) {
	const n, factor = 300, 4
	src := testRadar(n)
	dir := t.TempDir()
	idx, err := WriteRadarSet(context.Background(), dir, src, factor, 4.5, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := n * factor
	if idx.Width != w || idx.Height != w || idx.Tile != TileSize || idx.Source != RadarSource {
		t.Fatalf("index geometry %+v", idx)
	}
	if want := 4.5 * 1024 / float64(w); idx.Upp != want {
		t.Fatalf("upp %v, want %v", idx.Upp, want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var back Index
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Source != RadarSource || back.Levels != idx.Levels {
		t.Fatalf("index.json %s", raw)
	}
	for level, names := range idx.Have {
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(dir, strconv.Itoa(level), name+".webp")); err != nil {
				t.Errorf("tile %d/%s listed but not written: %v", level, name, err)
			}
		}
	}
	if len(idx.Have[0]) != 3*3 {
		t.Errorf("level 0 has %d tiles, want the 3x3 of a 1200 px picture", len(idx.Have[0]))
	}
}

// A drawn set's index has no source field: its document is what it was.
func TestDrawnIndexHasNoSource(t *testing.T) {
	raw, err := json.Marshal(Index{Tile: TileSize, Upp: 1.1, Width: 8, Height: 8, Levels: 1, Have: [][]string{{}}})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"tile":512,"upp":1.1,"width":8,"height":8,"levels":1,"have":[[]]}` {
		t.Fatalf("drawn index %s", raw)
	}
}
