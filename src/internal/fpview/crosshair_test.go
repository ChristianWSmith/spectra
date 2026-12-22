package fpview

import (
	"image"
	"image/color"
	"testing"
)

// TestCrosshairBakedIntoFrame checks that the aim mark is part of the rendered
// image: an arm pixel carries the mark colour, the centre pixel is left clear
// (the gap), and a pixel well away from the mark is not the mark colour.
func TestCrosshairBakedIntoFrame(t *testing.T) {
	const w, h = 320, 180
	img, _ := renderFrame(Scene{}, Camera{}, w, h)
	cx, cy := w/2, h/2
	mark := color.RGBA{0, 255, 0, 255}

	arms := []image.Point{
		{cx - crossReach, cy}, {cx + crossReach, cy},
		{cx, cy - crossReach}, {cx, cy + crossReach},
	}
	for _, p := range arms {
		if got := img.RGBAAt(p.X, p.Y); got != mark {
			t.Fatalf("arm pixel %v = %v, want mark %v", p, got, mark)
		}
	}
	if got := img.RGBAAt(cx, cy); got == mark {
		t.Fatalf("centre pixel %v is the mark colour, want the gap clear", got)
	}
	if got := img.RGBAAt(10, 10); got == mark {
		t.Fatalf("pixel %v far from the mark is the mark colour", got)
	}
}

// TestCrosshairIsDeterministic checks that the same camera renders the same
// mark pixels twice, so the still cache key needs no mark inputs.
func TestCrosshairIsDeterministic(t *testing.T) {
	a, _ := renderFrame(Scene{}, Camera{}, 320, 180)
	b, _ := renderFrame(Scene{}, Camera{}, 320, 180)
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			t.Fatalf("frames differ at byte %d", i)
		}
	}
}
