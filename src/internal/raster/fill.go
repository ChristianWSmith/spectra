package raster

import "sort"

// FillHoles is scipy binary_fill_holes with the default 4-connected structure: every clear region
// that does not reach the grid edge becomes set. dst is reused when it fits and must not alias src.
func FillHoles(src Grid[bool], dst Grid[bool]) Grid[bool] {
	dst = Same(dst, src.W, src.H)
	w, h := src.W, src.H
	// Mark the clear pixels reachable from the edge; they stay clear. Everything else is filled.
	outside := make([]bool, w*h)
	stack := make([]int, 0, 2*(w+h))
	push := func(i int) {
		if !src.Pix[i] && !outside[i] {
			outside[i] = true
			stack = append(stack, i)
		}
	}
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y := i%w, i/w
		if x > 0 {
			push(i - 1)
		}
		if x < w-1 {
			push(i + 1)
		}
		if y > 0 {
			push(i - w)
		}
		if y < h-1 {
			push(i + w)
		}
	}
	for i := range dst.Pix {
		dst.Pix[i] = src.Pix[i] || !outside[i]
	}
	return dst
}

// ConvexHull returns the convex hull of pts (cv2.convexHull without the clockwise flag): the
// vertices in counter-clockwise order, starting at the lowest x, with collinear points left out.
// Points are integer pixel positions as in the zones code; the result shares no memory with pts.
func ConvexHull(pts [][2]int32) [][2]int32 {
	p := append([][2]int32(nil), pts...)
	if len(p) < 3 {
		return p
	}
	sort.Slice(p, func(i, j int) bool {
		if p[i][0] != p[j][0] {
			return p[i][0] < p[j][0]
		}
		return p[i][1] < p[j][1]
	})
	cross := func(o, a, b [2]int32) int64 {
		return int64(a[0]-o[0])*int64(b[1]-o[1]) - int64(a[1]-o[1])*int64(b[0]-o[0])
	}
	hull := make([][2]int32, 0, 2*len(p))
	for _, q := range p { // lower chain
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], q) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, q)
	}
	lower := len(hull) + 1
	for i := len(p) - 2; i >= 0; i-- { // upper chain
		q := p[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], q) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, q)
	}
	return hull[:len(hull)-1]
}

// FillPolygon sets dst to 1 inside the polygon with vertices pts, given in 1/16 pixel units (the
// fixed point of cv2.fillPoly with shift 4). A pixel is inside when its centre is inside, using
// the even-odd rule. This is the zones.py raster; it is compared with cv2 in the tests.
func FillPolygon(pts [][2]int32, w, h int, dst Grid[uint8]) Grid[uint8] {
	dst = Same(dst, w, h)
	clear(dst.Pix)
	if len(pts) < 3 {
		return dst
	}
	n := len(pts)
	// Only the rows between the lowest and the highest vertex can have an edge crossing them; the others
	// stay clear, so a small polygon on a big picture costs its own rows. One row of margin each side.
	minY, maxY := pts[0][1], pts[0][1]
	for _, p := range pts[1:] {
		minY, maxY = min(minY, p[1]), max(maxY, p[1])
	}
	y0 := max(0, int(floorDiv(int64(minY)-8, 16))-1)
	y1 := min(h-1, int(floorDiv(int64(maxY)-8, 16))+1)
	var xs []int64
	for y := y0; y <= y1; y++ {
		// Scan the row at pixel centre y+0.5, in 1/16 units: 16*y + 8.
		cy := int64(16*y + 8)
		xs = xs[:0]
		for i := 0; i < n; i++ {
			a, b := pts[i], pts[(i+1)%n]
			if (int64(a[1]) <= cy) == (int64(b[1]) <= cy) {
				continue // the edge does not cross this row
			}
			// x where the edge crosses cy, in 1/16 units, rounded to the nearest unit.
			num := int64(a[0]-b[0]) * (cy - int64(b[1]))
			den := int64(a[1] - b[1])
			xs = append(xs, int64(b[0])+floorDiv(num+floorDiv(den, 2), den))
		}
		sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
		row := dst.Row(y)
		for k := 0; k+1 < len(xs); k += 2 {
			// Pixel centres at 16*x+8 with x0 <= centre < x1 are inside the span.
			x0 := floorDiv(xs[k]-8+15, 16)
			x1 := floorDiv(xs[k+1]-8+15, 16)
			for x := max(x0, 0); x < x1 && x < int64(w); x++ {
				row[x] = 1
			}
		}
	}
	return dst
}

// floorDiv is integer division rounding towards negative infinity.
func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
