package elevzone

import "sort"

// Exact symmetric difference over RECTANGLE SETS — the Phase-1 evaluation
// design: box edges (grid lines) decompose the plane into atomic bands, and
// each band's membership is constant, so the areas are EXACT — no
// rasterization error anywhere. Per map: generated area, reference area,
// FP (gen∖ref), FN (ref∖gen), symmetric difference, and sym-diff/reference.

// Rect is a half-open world-space rectangle [X, X+W) × [Y, Y+H).
type Rect struct {
	X, Y, W, H float64
}

// SymResult is one set comparison.
type SymResult struct {
	GenArea float64 `json:"gen_area"`
	RefArea float64 `json:"ref_area"`
	FP      float64 `json:"fp"` // gen ∖ ref
	FN      float64 `json:"fn"` // ref ∖ gen
	SymDiff float64 `json:"sym_diff"`
	// Ratio is SymDiff / RefArea (0 when the reference is empty).
	Ratio float64 `json:"sym_diff_over_ref"`
}

// SymDiff compares two rectangle sets exactly (grid-line decomposition).
func SymDiff(gen, ref []Rect) SymResult {
	// Unique grid lines from both sets.
	xsSet := map[float64]bool{}
	add := func(r Rect) {
		xsSet[r.X] = true
		xsSet[r.X+r.W] = true
	}
	for _, r := range gen {
		add(r)
	}
	for _, r := range ref {
		add(r)
	}
	xs := sortedKeys(xsSet)
	if len(xs) < 2 {
		return SymResult{} // both sets empty — nothing to measure
	}
	var res SymResult
	for xi := 0; xi+1 < len(xs); xi++ {
		x0, x1 := xs[xi], xs[xi+1]
		xm := (x0 + x1) / 2 // membership is constant across the band
		genI := bandIntervals(gen, xm)
		refI := bandIntervals(ref, xm)
		w := x1 - x0
		ga := intervalsLen(genI) * w
		ra := intervalsLen(refI) * w
		fp := intervalsLen(intervalsMinus(genI, refI)) * w
		fn := intervalsLen(intervalsMinus(refI, genI)) * w
		res.GenArea += ga
		res.RefArea += ra
		res.FP += fp
		res.FN += fn
	}
	res.SymDiff = res.FP + res.FN
	if res.RefArea > 0 {
		res.Ratio = res.SymDiff / res.RefArea
	}
	return res
}

// area is a plain sum of rectangle areas (overlaps double-count — used only
// as a degenerate fallback).
func area(rs []Rect) float64 {
	var s float64
	for _, r := range rs {
		s += r.W * r.H
	}
	return s
}

func sortedKeys(m map[float64]bool) []float64 {
	out := make([]float64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Float64s(out)
	return out
}

type interval struct{ lo, hi float64 }

// bandIntervals collects the rects covering x's midpoint, as merged y
// intervals (sorted, disjoint).
func bandIntervals(rs []Rect, xm float64) []interval {
	var raw []interval
	for _, r := range rs {
		if r.X <= xm && xm < r.X+r.W {
			raw = append(raw, interval{r.Y, r.Y + r.H})
		}
	}
	return mergeIntervals(raw)
}

// mergeIntervals sorts and unions overlapping/abutting intervals.
func mergeIntervals(in []interval) []interval {
	if len(in) == 0 {
		return nil
	}
	sort.Slice(in, func(i, j int) bool {
		if in[i].lo != in[j].lo {
			return in[i].lo < in[j].lo
		}
		return in[i].hi < in[j].hi
	})
	out := in[:1]
	for _, iv := range in[1:] {
		last := &out[len(out)-1]
		if iv.lo <= last.hi {
			if iv.hi > last.hi {
				last.hi = iv.hi
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}

// intervalsLen is the total measure of merged (disjoint) intervals.
func intervalsLen(in []interval) float64 {
	var s float64
	for _, iv := range in {
		s += iv.hi - iv.lo
	}
	return s
}

// intervalsMinus computes a ∖ b for merged, disjoint interval sets.
func intervalsMinus(a, b []interval) []interval {
	var out []interval
	for _, ai := range a {
		cur := ai
		for _, bi := range b {
			if bi.hi <= cur.lo || bi.lo >= cur.hi {
				continue
			}
			if bi.lo > cur.lo {
				out = append(out, interval{cur.lo, bi.lo})
			}
			if bi.hi < cur.hi {
				cur.lo = bi.hi
				continue // bi is sorted; later pieces may still cut cur
			}
			cur.lo = cur.hi
			break
		}
		if cur.lo < cur.hi {
			out = append(out, cur)
		}
	}
	return out
}
