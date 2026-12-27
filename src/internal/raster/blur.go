package raster

import (
	"math"
	"sort"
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
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	if sigma <= 0 || w < 2 || h < 2 {
		copy(dst.Pix, src.Pix)
		return dst
	}
	tmp := make([]float32, w*h)
	if sigma <= exactSigma {
		k := gaussKernel(sigma)
		convolveRows(src, k, tmp, w, h)
		convolveCols(tmp, k, dst, w, h)
		return dst
	}
	// Three boxes of width 2r+1 have variance 3*((2r+1)^2-1)/12; solve for r at sigma.
	r := int(math.Round((math.Sqrt(4*sigma*sigma+1) - 1) / 2))
	copy(tmp, src.Pix)
	buf := make([]float32, 0)
	for pass := 0; pass < 3; pass++ {
		buf = boxRows(tmp, w, h, r, buf)
		copy(tmp, buf)
	}
	copy(dst.Pix, tmp)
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

// boxRows is a box blur of radius r along the rows of in, with reflect-101 borders. out is
// reused when it has room; the pass result is returned (length w*h).
func boxRows(in []float32, w, h, r int, out []float32) []float32 {
	if cap(out) < w*h {
		out = make([]float32, w*h)
	}
	out = out[:w*h]
	inv := 1 / float32(2*r+1)
	for y := 0; y < h; y++ {
		row := in[y*w : (y+1)*w]
		o := out[y*w : (y+1)*w]
		var s float32
		for i := -r; i <= r; i++ {
			s += row[reflect101(i, w)]
		}
		for x := 0; x < w; x++ {
			o[x] = s * inv
			s += row[reflect101(x+r+1, w)] - row[reflect101(x-r, w)]
		}
	}
	// Columns: the same running sum down each column, reading the row pass output.
	col := make([]float32, w*h)
	copy(col, out)
	for x := 0; x < w; x++ {
		var s float32
		for i := -r; i <= r; i++ {
			s += col[reflect101(i, h)*w+x]
		}
		for y := 0; y < h; y++ {
			out[y*w+x] = s * inv
			s += col[reflect101(y+r+1, h)*w+x] - col[reflect101(y-r, h)*w+x]
		}
	}
	return out
}

// Median5 is cv2.medianBlur(src, 5) on float32 with BORDER_REPLICATE. Each row keeps its 25 values
// sorted in a window that slides one column at a time: five values leave, five enter.
func Median5(src Grid[float32], dst Grid[float32]) Grid[float32] {
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	win := make([]float32, 0, 25)
	col := func(x, y int) float32 {
		return src.Pix[clamp(y, 0, h-1)*w+clamp(x, 0, w-1)]
	}
	for y := 0; y < h; y++ {
		win = win[:0]
		for dx := -2; dx <= 2; dx++ {
			for dy := -2; dy <= 2; dy++ {
				win = insertSorted(win, col(dx, y+dy))
			}
		}
		for x := 0; x < w; x++ {
			dst.Pix[y*w+x] = win[12]
			if x+1 == w {
				break
			}
			// Slide: drop column x-2 and take in column x+3.
			for dy := -2; dy <= 2; dy++ {
				win = removeSorted(win, col(x-2, y+dy))
				win = insertSorted(win, col(x+3, y+dy))
			}
		}
	}
	return dst
}

// insertSorted puts v into the sorted slice s, keeping it sorted.
func insertSorted(s []float32, v float32) []float32 {
	i := sort.Search(len(s), func(i int) bool { return s[i] >= v })
	s = append(s, 0)
	copy(s[i+1:], s[i:])
	s[i] = v
	return s
}

// removeSorted takes one copy of v out of the sorted slice s.
func removeSorted(s []float32, v float32) []float32 {
	i := sort.Search(len(s), func(i int) bool { return s[i] >= v })
	copy(s[i:], s[i+1:])
	return s[:len(s)-1]
}

func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}
