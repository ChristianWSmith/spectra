package raster

import (
	"math"
	"math/rand"
	"testing"
)

// refBoxRows is the column-at-a-time box pass boxPass replaced, with the float64 running sums boxPass
// uses now. The new pass must give the same bits, so this stays here as the reference.
func refBoxRows(in []float32, w, h, r int) []float32 {
	out := make([]float32, w*h)
	inv := 1 / float64(2*r+1)
	for y := 0; y < h; y++ {
		row := in[y*w : (y+1)*w]
		o := out[y*w : (y+1)*w]
		var s float64
		for i := -r; i <= r; i++ {
			s += float64(row[reflect101(i, w)])
		}
		for x := 0; x < w; x++ {
			o[x] = float32(s * inv)
			s += float64(row[reflect101(x+r+1, w)]) - float64(row[reflect101(x-r, w)])
		}
	}
	col := make([]float32, w*h)
	copy(col, out)
	for x := 0; x < w; x++ {
		var s float64
		for i := -r; i <= r; i++ {
			s += float64(col[reflect101(i, h)*w+x])
		}
		for y := 0; y < h; y++ {
			out[y*w+x] = float32(s * inv)
			s += float64(col[reflect101(y+r+1, h)*w+x]) - float64(col[reflect101(y-r, h)*w+x])
		}
	}
	return out
}

// oldGaussianBoxes is GaussianBlur above exactSigma with refBoxRows (the reference of boxPass).
func oldGaussianBoxes(src []float32, w, h int, sigma float64) []float32 {
	r := int(math.Round((math.Sqrt(4*sigma*sigma+1) - 1) / 2))
	tmp := append([]float32(nil), src...)
	for pass := 0; pass < 3; pass++ {
		copy(tmp, refBoxRows(tmp, w, h, r))
	}
	return tmp
}

// TestBoxPassSameBits checks the reused, row-major box blur against the column-at-a-time one on random
// grids of odd sizes, small and large radii, including radii larger than the grid.
func TestBoxPassSameBits(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	cases := []struct {
		w, h  int
		sigma float64
	}{{2, 2, 3.5}, {5, 3, 4}, {37, 61, 9}, {64, 40, 34}, {129, 77, 126}, {20, 150, 40}}
	for _, c := range cases {
		src := make([]float32, c.w*c.h)
		for i := range src {
			src[i] = float32(rng.Float64()*255 - 3)
		}
		want := oldGaussianBoxes(src, c.w, c.h, c.sigma)
		got := GaussianBlur(Grid[float32]{W: c.w, H: c.h, Pix: src}, c.sigma, Grid[float32]{})
		for i := range want {
			if math.Float32bits(got.Pix[i]) != math.Float32bits(want[i]) {
				t.Fatalf("%dx%d sigma %g: pixel %d = %v, want %v", c.w, c.h, c.sigma, i, got.Pix[i], want[i])
			}
		}
	}
}

// TestBoxPassReusesDst checks that a dst of the right size that already holds other values gives the
// same result as a fresh one.
func TestBoxPassReusesDst(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	w, h := 50, 44
	src := make([]float32, w*h)
	for i := range src {
		src[i] = float32(rng.Intn(256))
	}
	fresh := GaussianBlur(Grid[float32]{W: w, H: h, Pix: src}, 30, Grid[float32]{})
	dirty := Grid[float32]{W: w, H: h, Pix: make([]float32, w*h)}
	for i := range dirty.Pix {
		dirty.Pix[i] = 1e6
	}
	again := GaussianBlur(Grid[float32]{W: w, H: h, Pix: src}, 30, dirty)
	for i := range fresh.Pix {
		if fresh.Pix[i] != again.Pix[i] {
			t.Fatalf("pixel %d: %v with a reused dst, %v fresh", i, again.Pix[i], fresh.Pix[i])
		}
	}
}

// TestBoxPassStartIndependent checks that a block of a picture blurs like the picture: the rows of a
// window that are far enough from its edges (three box passes of radius r) differ from the whole
// picture's only by float32 rounding, which the float64 sums keep to one ulp or so.
func TestBoxPassStartIndependent(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	const w, h, sigma = 40, 300, 9.0
	src := make([]float32, w*h)
	for i := range src {
		src[i] = float32(rng.Float64() * 255)
	}
	full := GaussianBlur(Grid[float32]{W: w, H: h, Pix: src}, sigma, Grid[float32]{})
	const y0, y1 = 60, 240
	sub := GaussianBlur(Grid[float32]{W: w, H: y1 - y0, Pix: src[y0*w : y1*w]}, sigma, Grid[float32]{})
	worst := 0.0
	for y := 90; y < 210; y++ {
		for x := 0; x < w; x++ {
			d := math.Abs(float64(full.Pix[y*w+x]) - float64(sub.Pix[(y-y0)*w+x]))
			worst = math.Max(worst, d)
		}
	}
	if worst > 1e-4 {
		t.Fatalf("a window blurs differently from the picture: %g", worst)
	}
}
