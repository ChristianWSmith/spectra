package raster

// Median5 is cv2.medianBlur(src, 5) on float32 with BORDER_REPLICATE. Most pictures are flat over
// large areas, so a pass first marks the pixels whose whole 5 x 5 neighbourhood holds one value;
// those are copied straight across. Only the other pixels gather their 25 values and select the
// middle one. The result is exact: the selected value is one of the 25 input values.
func Median5(src Grid[float32], dst Grid[float32]) Grid[float32] {
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	// rowFlat[i] is true when the five values of row y centred on x (replicated at the edges)
	// are all equal to the value at (x, y).
	rowFlat := make([]bool, w*h)
	for y := 0; y < h; y++ {
		row := src.Row(y)
		for x := 0; x < w; x++ {
			v := row[x]
			flat := true
			for dx := -2; dx <= 2 && flat; dx++ {
				flat = row[clamp(x+dx, 0, w-1)] == v
			}
			rowFlat[y*w+x] = flat
		}
	}
	var win [25]float32
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			v := src.Pix[i]
			// The 5 x 5 window is flat when each of its rows is flat at this column and holds v.
			flat := true
			for dy := -2; dy <= 2 && flat; dy++ {
				j := clamp(y+dy, 0, h-1)*w + x
				flat = rowFlat[j] && src.Pix[j] == v
			}
			if flat {
				dst.Pix[i] = v
				continue
			}
			if x >= 2 && x < w-2 && y >= 2 && y < h-2 {
				// Interior: the window is five contiguous runs of the picture, no clamping.
				for k := 0; k < 5; k++ {
					o := (y-2+k)*w + x - 2
					copy(win[5*k:5*k+5], src.Pix[o:o+5])
				}
			} else {
				k := 0
				for dy := -2; dy <= 2; dy++ {
					row := src.Row(clamp(y+dy, 0, h-1))
					for dx := -2; dx <= 2; dx++ {
						win[k] = row[clamp(x+dx, 0, w-1)]
						k++
					}
				}
			}
			dst.Pix[i] = selectMiddle(win[:])
		}
	}
	return dst
}

// selectMiddle returns the 13th smallest of the 25 values (the median), reordering them. It is a
// quickselect with median-of-three pivots on a slice the caller owns.
func selectMiddle(a []float32) float32 {
	const want = 12
	lo, hi := 0, len(a)-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		// Median of three as the pivot, moved to hi.
		if a[mid] < a[lo] {
			a[mid], a[lo] = a[lo], a[mid]
		}
		if a[hi] < a[lo] {
			a[hi], a[lo] = a[lo], a[hi]
		}
		if a[mid] < a[hi] {
			a[mid], a[hi] = a[hi], a[mid]
		}
		p := a[hi]
		i := lo
		for j := lo; j < hi; j++ {
			if a[j] < p {
				a[i], a[j] = a[j], a[i]
				i++
			}
		}
		a[i], a[hi] = a[hi], a[i]
		switch {
		case i == want:
			return a[i]
		case i < want:
			lo = i + 1
		default:
			hi = i - 1
		}
	}
	return a[want]
}
