package orthodraw

import (
	"math"
	"math/rand"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// shrinkWhole is the Shrink of before the bands: the whole picture's float copies at once, through
// raster.AreaResize. Shrink must give its bytes exactly.
func shrinkWhole(rgb []uint8, shown []bool, w, h, dw, dh int) []uint8 {
	cl := make([]float32, 3*w*h)
	cov := make([]float32, w*h)
	for i := range cov {
		if shown[i] {
			cov[i] = 255
		}
		for c := 0; c < 3; c++ {
			if shown[i] {
				cl[3*i+c] = float32(rgb[3*i+c])
			}
		}
	}
	cc := raster.AreaResize(cl, w, h, 3, dw, dh, nil)
	ca := raster.AreaResize(cov, w, h, 1, dw, dh, nil)
	out := make([]uint8, 4*dw*dh)
	for i := 0; i < dw*dh; i++ {
		a := float32(math.RoundToEven(float64(ca[i])))
		den := math.Max(float64(a), 1)
		for c := 0; c < 3; c++ {
			v := float64(cc[3*i+c]) * (255 / den)
			out[4*i+c] = uint8(math.Max(0, math.Min(math.RoundToEven(v), 255)))
		}
		out[4*i+3] = uint8(a)
	}
	return out
}

// TestShrinkBandsMatchWhole compares the banded Shrink with the whole-picture one on random sizes,
// including ratios that are not whole numbers and pictures taller than one band. The scratch is
// reused across calls and filled with garbage first, so a read of an unwritten value shows.
func TestShrinkBandsMatchWhole(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	sc := &Scratch{}
	for trial := 0; trial < 120; trial++ {
		w, h := 1+rnd.Intn(300), 1+rnd.Intn(300)
		if trial%10 == 0 {
			w, h = 4296, 4296
		}
		dw, dh := 1+rnd.Intn(w), 1+rnd.Intn(h)
		if trial%3 == 0 {
			dw, dh = (w+1)/2, (h+1)/2
		}
		rgb := make([]uint8, 3*w*h)
		shown := make([]bool, w*h)
		for i := range rgb {
			rgb[i] = uint8(rnd.Intn(256))
		}
		for i := range shown {
			shown[i] = rnd.Intn(3) != 0
		}
		for i := range sc.mid {
			sc.mid[i] = 1e9
		}
		for i := range sc.rgba {
			sc.rgba[i] = 0xEE
		}
		want := shrinkWhole(rgb, shown, w, h, dw, dh)
		got := Shrink(rgb, shown, w, h, dw, dh, sc)
		if len(got) != len(want) {
			t.Fatalf("trial %d: %d bytes, want %d", trial, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("trial %d (%dx%d to %dx%d): byte %d is %d, want %d", trial, w, h, dw, dh, i, got[i], want[i])
			}
		}
	}
}
