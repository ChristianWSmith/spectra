package raster

import "math"

// Kernel is a symmetric structuring element for the binary morphology calls, the shape
// cv2.getStructuringElement gives for MORPH_RECT and MORPH_ELLIPSE. Row dy (from -R to R) holds the
// set pixels from x-Half[dy+R] to x+Half[dy+R]. Symmetry means erosion and dilation need no
// reflection of the kernel.
type Kernel struct {
	R    int
	Half []int
}

// Rect is the cv2 MORPH_RECT element of w x h. Both sides must be odd (the anchor is the centre).
func Rect(w, h int) Kernel {
	if w%2 == 0 || h%2 == 0 || w < 1 || h < 1 {
		panic("raster: Rect needs odd sizes")
	}
	k := Kernel{R: h / 2, Half: make([]int, h)}
	for i := range k.Half {
		k.Half[i] = w / 2
	}
	return k
}

// Disc is the cv2 MORPH_ELLIPSE element of size (2r+1) x (2r+1), cv2.getStructuringElement with
// the square size used by the renderer's disc(r). Row dy reaches round(r*sqrt(1-dy^2/r^2)) to each
// side; this is the rule OpenCV applies, checked against it for every odd size up to 199.
func Disc(r int) Kernel {
	if r < 0 {
		r = 0
	}
	k := Kernel{R: r, Half: make([]int, 2*r+1)}
	for dy := -r; dy <= r; dy++ {
		if r == 0 {
			break
		}
		x := float64(r) * math.Sqrt(1-float64(dy*dy)/float64(r*r))
		k.Half[dy+r] = int(math.Round(x))
	}
	return k
}

// Dilate sets dst to the binary dilation of src by k. Pixels outside the grid count as clear,
// the OpenCV default border for dilation. dst is reused when it has src's size and must not
// alias src. Each row of the kernel costs one pass over the image, with the window count taken
// from a prefix sum, so the cost does not grow with the kernel width.
func Dilate(src Grid[bool], k Kernel, dst Grid[bool]) Grid[bool] {
	dst = Same(dst, src.W, src.H)
	clear(dst.Pix)
	w, h := src.W, src.H
	prefix := make([]int32, w+1)
	for sy := 0; sy < h; sy++ {
		srow := src.Row(sy)
		any := false
		for x, on := range srow {
			prefix[x+1] = prefix[x]
			if on {
				prefix[x+1]++
				any = true
			}
		}
		if !any {
			continue
		}
		for dy := -k.R; dy <= k.R; dy++ {
			y := sy - dy
			if y < 0 || y >= h {
				continue
			}
			hw := k.Half[dy+k.R]
			drow := dst.Row(y)
			for x := 0; x < w; x++ {
				lo, hi := max(0, x-hw), min(w, x+hw+1)
				if prefix[hi] > prefix[lo] {
					drow[x] = true
				}
			}
		}
	}
	return dst
}

// Erode sets dst to the binary erosion of src by k. Pixels outside the grid count as set, the
// OpenCV default border for erosion, so the picture edge never erodes by itself. dst is reused
// when it has src's size and must not alias src.
func Erode(src Grid[bool], k Kernel, dst Grid[bool]) Grid[bool] {
	dst = Same(dst, src.W, src.H)
	for i := range dst.Pix {
		dst.Pix[i] = true
	}
	w, h := src.W, src.H
	prefix := make([]int32, w+1) // prefix sums of clear pixels
	for sy := 0; sy < h; sy++ {
		srow := src.Row(sy)
		any := false
		for x, on := range srow {
			prefix[x+1] = prefix[x]
			if !on {
				prefix[x+1]++
				any = true
			}
		}
		if !any {
			continue
		}
		for dy := -k.R; dy <= k.R; dy++ {
			y := sy - dy
			if y < 0 || y >= h {
				continue
			}
			hw := k.Half[dy+k.R]
			drow := dst.Row(y)
			for x := 0; x < w; x++ {
				lo, hi := max(0, x-hw), min(w, x+hw+1)
				if prefix[hi] > prefix[lo] {
					drow[x] = false
				}
			}
		}
	}
	return dst
}

// Open is erosion then dilation: it removes specks and thin lines smaller than k. tmp holds the
// intermediate erosion; it is reused when it fits.
func Open(src Grid[bool], k Kernel, dst, tmp Grid[bool]) Grid[bool] {
	tmp = Erode(src, k, tmp)
	return Dilate(tmp, k, dst)
}

// Close is dilation then erosion: it fills holes and gaps smaller than k. tmp holds the
// intermediate dilation; it is reused when it fits.
func Close(src Grid[bool], k Kernel, dst, tmp Grid[bool]) Grid[bool] {
	tmp = Dilate(src, k, tmp)
	return Erode(tmp, k, dst)
}

// Dilate3x3Float sets dst to the maximum of each 3 x 3 neighbourhood of a float32 grid (cv2.dilate
// with a ones(3,3) kernel). Outside the grid is ignored. It is separable: a row pass, then a column
// pass. dst is reused when it fits and must not alias src.
func Dilate3x3Float(src Grid[float32], dst Grid[float32]) Grid[float32] {
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	tmp := make([]float32, w*h)
	for y := 0; y < h; y++ {
		row := src.Row(y)
		out := tmp[y*w : (y+1)*w]
		for x := 0; x < w; x++ {
			m := row[x]
			if x > 0 {
				m = max(m, row[x-1])
			}
			if x < w-1 {
				m = max(m, row[x+1])
			}
			out[x] = m
		}
	}
	for y := 0; y < h; y++ {
		out := dst.Row(y)
		for x := 0; x < w; x++ {
			m := tmp[y*w+x]
			if y > 0 {
				m = max(m, tmp[(y-1)*w+x])
			}
			if y < h-1 {
				m = max(m, tmp[(y+1)*w+x])
			}
			out[x] = m
		}
	}
	return dst
}
