package raster

import "math"

// Stat is the area and bounding box of one component, the cv2 connectedComponentsWithStats columns.
// X0,Y0 and X1,Y1 are the first and last pixel of the box, both inclusive.
type Stat struct {
	Area           int
	X0, Y0, X1, Y1 int
}

// Components labels the connected true regions of mask, cv2.connectedComponentsWithStats style:
// conn 4 or 8 neighbours, labels 1..n numbered in raster order of their first pixel, 0 for
// background. stats[0] is the background (its box is unused), stats[l] describes label l. labels
// and stats are reused when they already have the right size.
func Components(mask Grid[bool], conn int, labels Grid[int32], stats []Stat) (Grid[int32], []Stat) {
	return components(mask, nil, 0, conn, labels, stats)
}

// ComponentsWithin is Components where neighbouring pixels join only when their values differ by
// less than limit (|a-b| < limit). Pixels outside mask are background. It is the flood-fill
// grouping of heights: a region climbs over steps smaller than limit only. Stats are per label as
// in Components.
func ComponentsWithin(mask Grid[bool], values Grid[float32], limit float32, conn int, labels Grid[int32], stats []Stat) (Grid[int32], []Stat) {
	return components(mask, values.Pix, limit, conn, labels, stats)
}

// components is the two-pass labelling with a union-find over provisional labels. A pixel joins
// its left, upper-left, upper and (for 8 neighbours) upper-right neighbours, when those are in the
// mask and, if values is given, close enough in value.
func components(mask Grid[bool], values []float32, limit float32, conn int, labels Grid[int32], stats []Stat) (Grid[int32], []Stat) {
	labels = Same(labels, mask.W, mask.H)
	w, h := mask.W, mask.H
	parent := make([]int32, 1, 1024) // parent[0] is the background
	joins := func(a, b int) bool {
		if values == nil {
			return true
		}
		d := values[a] - values[b]
		return d < limit && -d < limit
	}
	find := func(a int32) int32 {
		for parent[a] != a {
			parent[a] = parent[parent[a]]
			a = parent[a]
		}
		return a
	}
	union := func(a, b int32) {
		ra, rb := find(a), find(b)
		if ra < rb {
			parent[rb] = ra
		} else if rb < ra {
			parent[ra] = rb
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			labels.Pix[i] = 0
			if !mask.Pix[i] {
				continue
			}
			var nb [4]int
			n := 0
			if x > 0 {
				nb[n] = i - 1
				n++
			}
			if y > 0 {
				nb[n] = i - w
				n++
				if conn == 8 && x > 0 {
					nb[n] = i - w - 1
					n++
				}
				if conn == 8 && x < w-1 {
					nb[n] = i - w + 1
					n++
				}
			}
			var best int32
			for _, j := range nb[:n] {
				if !mask.Pix[j] || !joins(i, j) {
					continue
				}
				l := labels.Pix[j]
				if best == 0 {
					best = l
				} else {
					union(best, l)
				}
			}
			if best == 0 {
				best = int32(len(parent))
				parent = append(parent, best)
			}
			labels.Pix[i] = best
		}
	}
	// Second pass: map provisional labels to their roots, numbered by first appearance.
	final := make([]int32, len(parent))
	var n int32
	for i := 1; i < len(parent); i++ {
		r := find(int32(i))
		if final[r] == 0 {
			n++
			final[r] = n
		}
		final[i] = final[r]
	}
	if cap(stats) < int(n)+1 {
		stats = make([]Stat, n+1)
	}
	stats = stats[:n+1]
	for l := range stats {
		stats[l] = Stat{X0: math.MaxInt32, Y0: math.MaxInt32, X1: -1, Y1: -1}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			p := labels.Pix[i]
			if p == 0 {
				continue
			}
			l := final[p]
			labels.Pix[i] = l
			s := &stats[l]
			s.Area++
			s.X0, s.Y0 = min(s.X0, x), min(s.Y0, y)
			s.X1, s.Y1 = max(s.X1, x), max(s.Y1, y)
		}
	}
	stats[0] = Stat{}
	return labels, stats
}
