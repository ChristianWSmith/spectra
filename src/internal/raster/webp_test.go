package raster

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/gen2brain/webp"
)

// TestEncodeWebPRoundTrip encodes a picture with a transparent margin the way a tile looks and
// decodes it again: the size holds, the margin stays transparent, and the colour error stays
// within the lossy bound.
func TestEncodeWebPRoundTrip(t *testing.T) {
	const w, h = 64, 48
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if x < 8 {
				a = 0
			}
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 5), B: uint8((x + y) * 2), A: a})
		}
	}
	b, err := EncodeWebP(src, 90)
	if err != nil {
		t.Fatal(err)
	}
	back, err := webp.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if back.Bounds() != src.Bounds() {
		t.Fatalf("decoded bounds %v, want %v", back.Bounds(), src.Bounds())
	}
	var sum float64
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, _, _, a1 := src.At(x, y).RGBA()
			r1, g1, b1, a2 := back.At(x, y).RGBA()
			if (a1 == 0) != (a2 == 0) {
				t.Fatalf("pixel (%d,%d): alpha %d became %d", x, y, a1, a2)
			}
			if a1 == 0 {
				continue
			}
			r0, g0, b0, _ := src.At(x, y).RGBA()
			sum += math.Abs(float64(r0)-float64(r1))/257 + math.Abs(float64(g0)-float64(g1))/257 + math.Abs(float64(b0)-float64(b1))/257
			n += 3
		}
	}
	// A sanity bound only. The same picture through cv2 at quality 90 averages about 1.2 levels;
	// part of the gap may be the decoder's YUV to RGB step, which was not measured apart.
	if mean := sum / float64(n); mean > 8 {
		t.Fatalf("mean colour error %.2f levels after a quality 90 round trip", mean)
	}
}
