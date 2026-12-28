package raster

import (
	"math"
)

// exactSigma is the largest sigma blurred with the true Gaussian kernel. Above it the kernel is
// wider than a few dozen taps and three box passes replace it (see GaussianBlur).
const exactSigma = 3.0

// reflect101 maps index i into [0, n) by mirroring about the edge pixels without repeating them
// (OpenCV BORDER_REFLECT_101, the gfedcb|abcdefgh|gfedcba rule). n must be at least 2.
func reflect101(i, n int) int {
	for i < 0 || i >= n {
		if i < 0 {
			i = -i
		}
		if i >= n {
			i = 2*(n-1) - i
		}
	}
	return i
}

// gaussKernel is cv2.getGaussianKernel for ksize 0: size round(8*sigma+1) forced odd, normalised to
// sum 1. The kernel is returned radius-first (the centre is k[r]).
func gaussKernel(sigma float64) []float32 {
	n := int(math.Round(sigma*4*2+1)) | 1
	r := n / 2
	k := make([]float32, n)
	sum := 0.0
	for i := range k {
		x := float64(i - r)
		v := math.Exp(-x * x / (2 * sigma * sigma))
		k[i] = float32(v)
		sum += v
	}
	for i := range k {
		k[i] = float32(float64(k[i]) / sum)
	}
	return k
}

// GaussianBlur is cv2.GaussianBlur(src, (0, 0), sigma) on a float32 grid with BORDER_REFLECT_101.
// Up to sigma 3 it convolves with the exact cv2 kernel. Above that it runs three box passes whose
// variances add up to sigma^2, each pass a running sum (O(1) per pixel whatever the sigma); the
// difference from cv2 is measured in the tests and reported there. dst is reused when it fits.
func GaussianBlur(src Grid[float32], sigma float64, dst Grid[float32]) Grid[float32] {
	return GaussianBlurWith(src, sigma, dst, nil, nil)
}

// GaussianBlurWith is GaussianBlur with its two temporaries given: tmp and rows are reused when they
// have room (each w*h). They are not read before they are written.
func GaussianBlurWith(src Grid[float32], sigma float64, dst Grid[float32], tmp, rows []float32) Grid[float32] {
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	if sigma <= 0 || w < 2 || h < 2 {
		copy(dst.Pix, src.Pix)
		return dst
	}
	tmp = fitF32(tmp, w*h)
	if sigma <= exactSigma {
		k := gaussKernel(sigma)
		convolveRows(src, k, tmp, w, h)
		convolveCols(tmp, k, dst, w, h)
		return dst
	}
	// Three boxes of width 2r+1 have variance 3*((2r+1)^2-1)/12; solve for r at sigma.
	r := int(math.Round((math.Sqrt(4*sigma*sigma+1) - 1) / 2))
	copy(tmp, src.Pix)
	rows = fitF32(rows, w*h)
	for pass := 0; pass < 3; pass++ {
		boxPass(tmp, w, h, r, rows, dst.Pix)
		copy(tmp, dst.Pix)
	}
	return dst
}

// convolveRows filters each row of src with the symmetric kernel k into out (w*h).
func convolveRows(src Grid[float32], k []float32, out []float32, w, h int) {
	r := len(k) / 2
	for y := 0; y < h; y++ {
		row := src.Row(y)
		o := out[y*w : (y+1)*w]
		for x := 0; x < w; x++ {
			var s float32
			for i, kv := range k {
				s += kv * row[reflect101(x+i-r, w)]
			}
			o[x] = s
		}
	}
}

// convolveCols filters each column of in (w*h) with k into dst.
func convolveCols(in []float32, k []float32, dst Grid[float32], w, h int) {
	r := len(k) / 2
	for y := 0; y < h; y++ {
		o := dst.Row(y)
		for x := 0; x < w; x++ {
			var s float32
			for i, kv := range k {
				s += kv * in[reflect101(y+i-r, h)*w+x]
			}
			o[x] = s
		}
	}
}

// boxPass is one box blur of radius r over in (w*h), reflect-101 borders, into out. rows is scratch
// of w*h. The row pass runs along each row; the column pass runs row by row with one running sum per
// column, so memory is read in order. Every column sums the same terms in the same order as a
// column-at-a-time pass would, so the bits are the same.
// boxPass is a box blur of radius r along rows and then columns. The running sums are float64: a
// float32 running sum drifts with every step, and the drift starts at the top of the picture, so the
// same px came out one step apart in a picture that starts elsewhere. The sums are of the same
// float32 values in either precision; only the drift changes. Only the sums are float64; the
// pictures stay float32 (rows and out).
func boxPass(in []float32, w, h, r int, rows, out []float32) {
	inv := 1 / float64(2*r+1)
	for y := 0; y < h; y++ {
		row := in[y*w : (y+1)*w]
		o := rows[y*w : (y+1)*w]
		var s float64
		for i := -r; i <= r; i++ {
			s += float64(row[reflect101(i, w)])
		}
		for x := 0; x < w; x++ {
			o[x] = float32(s * inv)
			s += float64(row[reflect101(x+r+1, w)]) - float64(row[reflect101(x-r, w)])
		}
	}
	sums := make([]float64, w)
	for i := -r; i <= r; i++ {
		src := rows[reflect101(i, h)*w:][:w]
		for x, v := range src {
			sums[x] += float64(v)
		}
	}
	for y := 0; y < h; y++ {
		o := out[y*w : (y+1)*w]
		for x := range o {
			o[x] = float32(sums[x] * inv)
		}
		add := rows[reflect101(y+r+1, h)*w:][:w]
		sub := rows[reflect101(y-r, h)*w:][:w]
		for x := range sums {
			sums[x] += float64(add[x]) - float64(sub[x])
		}
	}
}

func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

// fitF32 returns s with length n, reusing its memory when it has room.
func fitF32(s []float32, n int) []float32 {
	if cap(s) < n {
		return make([]float32, n)
	}
	return s[:n]
}
