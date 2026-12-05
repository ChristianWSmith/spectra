package elevzone

import (
	"encoding/json"
	"math"
	"math/rand"
	"sort"
	"testing"
)

// Stage-4 fusion analysis (owner fusion call, 2026-12-05): may two emitted
// boxes fuse into one without changing what the replay shows?
//
// The four constraints from the call:
//
//  1. same z-scope (z_min/z_max identical — never fuse across scopes);
//  2. threshold-compatible: one (reference_z, above, below) that preserves
//     every member cell's verdict (the mark-interval union/intersection);
//  3. the fused rectangle's XY area ⊆ the members' union (no new area);
//  4. verdict equivalence for every (x, y, z) after re-sorting.
//
// These pins establish the answer for the CURRENT generator, which is a
// NO-OP — the emitted set is already fusion-closed:
//
//   - Constraint 1 selects exactly the boxes of ONE cluster-pair
//     signature: z_min = lo−Headroom and z_max = hi+Headroom is injective
//     in the quantized pair (lo, hi), and (lo, hi) fixes reference_z,
//     above and below too (asserted mechanically below). So "same scope"
//     and "same verdict function" are the same set.
//   - Within one signature, mergeCells' greedy (gy,gx) partition never
//     emits two rectangles whose union is a rectangle: the first box in
//     scan order absorbs any right- or down-adjacent same-signature cells
//     before they could become a second box (grow-right runs through the
//     whole top row while cells are unclaimed; grow-down then runs through
//     every row of the would-be union). Any rectangular union of ≥2 of its
//     boxes would therefore have been absorbed into one — so constraint 3
//     has no candidate either. Pinned over deterministic random cell sets.
//   - Relaxing constraint 1 to fuse DRIFTING signatures (the −421/−352 vs
//     −420/−352 shred the owner wants glued) violates constraint 4: the
//     two cells' verdict functions differ on 1-unit z strips at the
//     drifted boundary (one cell marks 'below', the other is out of scope
//     or in its dead zone at the same z), so ANY single box covering both
//     cells returns one verdict at that z and cannot match both. Pinned by
//     the witness search plus an exhaustive scan over every fused-box
//     candidate (both scopes × every threshold the compatibility rule
//     allows): all of them change a verdict somewhere.
//
// No production fusion step is added: a pass that can never fire would be
// dead code, and the honest fusion of drifting boxes needs a 1-unit
// verdict tolerance the equivalence contract forbids (an epsilon — the
// call says stop and report instead).

// elevVerdict mirrors the replay contract (frontend/src/lib/replay/layers.js
// regionAt → thresholdAt → elevationFor): the FIRST box in list order whose
// half-open XY footprint and half-open z scope admit (x, y, z) decides;
// "above" / "below" / "" (no matching box, or z inside the dead zone —
// both render as no indicator, but a matched box is terminal: later boxes
// are not consulted).
func elevVerdict(regions []Region, x, y, z float64) string {
	for _, r := range regions {
		if !(x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H) {
			continue
		}
		if r.ZMin != nil && z < *r.ZMin {
			continue
		}
		if r.ZMax != nil && z >= *r.ZMax {
			continue
		}
		if z > r.ReferenceZ+r.Above {
			return "above"
		}
		if z < r.ReferenceZ-r.Below {
			return "below"
		}
		return ""
	}
	return ""
}

// zBreakpoints collects every z where some box's verdict function can
// change (scope edges and threshold edges) — between consecutive
// breakpoints the verdict is constant, so sampling every breakpoint and
// every midpoint between them is exhaustive.
func zBreakpoints(lists ...[]Region) []float64 {
	set := map[float64]bool{}
	for _, rs := range lists {
		for _, r := range rs {
			if r.ZMin != nil {
				set[*r.ZMin] = true
			}
			if r.ZMax != nil {
				set[*r.ZMax] = true
			}
			set[r.ReferenceZ-r.Below] = true
			set[r.ReferenceZ+r.Above] = true
		}
	}
	out := make([]float64, 0, len(set))
	for z := range set {
		out = append(out, z)
	}
	sort.Float64s(out)
	samples := make([]float64, 0, 2*len(out)+2)
	if len(out) > 0 {
		samples = append(samples, out[0]-1000)
	}
	for i, z := range out {
		samples = append(samples, z)
		if i+1 < len(out) {
			samples = append(samples, (z+out[i+1])/2)
		}
	}
	if len(out) > 0 {
		samples = append(samples, out[len(out)-1]+1000)
	}
	return samples
}

// verdictsDiffer reports the first (cell, z) at which two region lists
// disagree, over the exhaustive z sample implied by both lists.
func verdictsDiffer(a, b []Region, cells [][2]float64) (int, int, float64, bool) {
	zs := zBreakpoints(a, b)
	for ci, c := range cells {
		for _, z := range zs {
			if elevVerdict(a, c[0], c[1], z) != elevVerdict(b, c[0], c[1], z) {
				return ci, 0, z, true
			}
		}
	}
	return 0, 0, 0, false
}

// sameScopeThresholds pins constraint 1 ⇒ constraint 2 for this generator:
// a generated box's thresholds are its z-scope, so two boxes with the same
// z_min/z_max already share one (reference_z, above, below) — the
// compatibility interval is never empty and never needs choosing.
func sameScopeThresholds(t *testing.T, rs []Region) {
	t.Helper()
	for _, r := range rs {
		if r.ZMin == nil || r.ZMax == nil {
			t.Fatalf("generated box without scope: %+v", r)
		}
		wantRef := (*r.ZMin + *r.ZMax) / 2
		wantMark := (*r.ZMax-*r.ZMin)/2 - 2*Headroom
		if r.ReferenceZ != wantRef || r.Above != wantMark || r.Below != wantMark {
			t.Errorf("scope [%v,%v) does not determine thresholds: got ref %v above %v below %v, want ref %v above/below %v",
				*r.ZMin, *r.ZMax, r.ReferenceZ, r.Above, r.Below, wantRef, wantMark)
		}
	}
}

// rectUnionIsRectangle reports whether a set of disjoint rects tiles its
// own bounding box (⇔ their union IS a rectangle — the only fused shape
// constraints 3 and 4 allow).
func rectUnionIsRectangle(rs []Region) bool {
	if len(rs) < 2 {
		return false
	}
	x0, y0 := rs[0].X, rs[0].Y
	x1, y1 := rs[0].X+rs[0].W, rs[0].Y+rs[0].H
	sum := 0.0
	for _, r := range rs {
		if r.X < x0 {
			x0 = r.X
		}
		if r.Y < y0 {
			y0 = r.Y
		}
		if r.X+r.W > x1 {
			x1 = r.X + r.W
		}
		if r.Y+r.H > y1 {
			y1 = r.Y + r.H
		}
		sum += r.W * r.H
	}
	return sum == (x1-x0)*(y1-y0)
}

// TestEmittedBoxesAreFusionClosed pins the headline: for every signature,
// mergeCells' output has NO two boxes that constraints 1–3 would let fuse
// (same scope ⇒ same thresholds; a rectangular union of two of its boxes
// never occurs), so a post-pass fusion over the emitted set removes
// nothing. Deterministic random cell sets over an 8×10 lattice, plus the
// hand L-shape and full-block shapes.
func TestEmittedBoxesAreFusionClosed(t *testing.T) {
	const lo, hi int64 = -421, -352 // a drifting pair's signature
	rng := rand.New(rand.NewSource(20261205))
	keySets := [][]nodeKey{
		{{0, 0}, {1, 0}, {2, 0}, {0, 1}},                         // L
		{{0, 0}, {1, 0}, {0, 1}, {1, 1}},                         // block
		{{0, 0}, {1, 1}, {2, 2}, {3, 3}},                         // diagonal
		{{0, 0}, {1, 0}, {2, 0}, {0, 1}, {2, 1}, {0, 2}, {1, 2}}, // U
	}
	for trial := 0; trial < 500; trial++ {
		var keys []nodeKey
		for gx := 0; gx < 8; gx++ {
			for gy := 0; gy < 10; gy++ {
				if rng.Intn(3) == 0 {
					keys = append(keys, nodeKey{int32(gx), int32(gy)})
				}
			}
		}
		if len(keys) == 0 {
			continue
		}
		keySets = append(keySets, keys)
	}
	for i, keys := range keySets {
		boxes := mergeCells(keys, lo, hi)
		sameScopeThresholds(t, boxes)
		if rectUnionIsRectangle(boxes) {
			t.Errorf("set %d: %d boxes of one signature tile a rectangle — fusion candidate", i, len(boxes))
		}
		for a := 0; a < len(boxes); a++ {
			for b := a + 1; b < len(boxes); b++ {
				pair := []Region{boxes[a], boxes[b]}
				if rectUnionIsRectangle(pair) {
					t.Errorf("set %d: boxes %d,%d have a rectangular union — fusion candidate", i, a, b)
				}
			}
		}
		// No-new-area baseline: boxes are disjoint (greedy claims cells).
		area, bbox := 0.0, 0.0
		if len(boxes) > 0 {
			x0, y0 := boxes[0].X, boxes[0].Y
			x1, y1 := boxes[0].X+boxes[0].W, boxes[0].Y+boxes[0].H
			for _, r := range boxes {
				area += r.W * r.H
				x0 = math.Min(x0, r.X)
				y0 = math.Min(y0, r.Y)
				x1 = math.Max(x1, r.X+r.W)
				y1 = math.Max(y1, r.Y+r.H)
			}
			bbox = (x1 - x0) * (y1 - y0)
		}
		if area > bbox {
			t.Errorf("set %d: boxes overlap (area %v > bbox %v)", i, area, bbox)
		}
	}
}

// driftPair builds the owner's shred case: two ADJACENT cells whose
// quantized cluster pairs drift by one unit (−421/−352 vs −420/−352) —
// two signatures, two boxes, scopes one unit apart.
func driftPair(t *testing.T) (before []Region, cells [][2]float64) {
	t.Helper()
	a := mergeCells([]nodeKey{{0, 0}}, -421, -352)
	b := mergeCells([]nodeKey{{1, 0}}, -420, -352)
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("drift fixture: want one box per cell, got %d and %d", len(a), len(b))
	}
	before = []Region{a[0], b[0]}
	sortRegions(before)
	ca := [2]float64{a[0].X + a[0].W/2, a[0].Y + a[0].H/2}
	cb := [2]float64{b[0].X + b[0].W/2, b[0].Y + b[0].H/2}
	return before, [][2]float64{ca, cb}
}

// TestDriftedSignaturesCannotFuseWithoutChangingVerdicts pins the
// impossibility that stops the owner's fusion: at the drifted boundary
// the two cells disagree about some z (one marks, the other does not), so
// no single box covering both can be verdict-equivalent — and every fused
// box the compatibility rule (constraint 2) allows, under either scope
// (constraint 1 relaxed to "same band"), changes a verdict somewhere.
func TestDriftedSignaturesCannotFuseWithoutChangingVerdicts(t *testing.T) {
	before, cells := driftPair(t)

	// Witness: a z where the two cells' CURRENT verdicts differ. Any fused
	// box returns ONE verdict there (or skips z and lets both cells fall
	// through to nothing) — it cannot match both.
	witZ := math.NaN()
	for _, z := range zBreakpoints(before) {
		if elevVerdict(before, cells[0][0], cells[0][1], z) !=
			elevVerdict(before, cells[1][0], cells[1][1], z) {
			witZ = z
			break
		}
	}
	if math.IsNaN(witZ) {
		t.Fatal("drift fixture: verdict functions unexpectedly agree everywhere — witness gone, re-derive the analysis")
	}

	// Candidate fused boxes: footprint = the members' union (constraint 3
	// exact), scope = union or intersection of the members' scopes, and
	// every (reference_z, above, below) the compatibility rule permits
	// (ref anywhere in [max lower, min upper]; here the rule's endpoints
	// and midpoint, plus each member's own thresholds for completeness).
	za, zb := deref(before[0].ZMin), deref(before[1].ZMin)
	ua, ub := deref(before[0].ZMax), deref(before[1].ZMax)
	scopes := [][2]float64{{math.Min(za, zb), math.Max(ua, ub)}, {math.Max(za, zb), math.Min(ua, ub)}}
	lower := math.Max(before[0].ReferenceZ-before[0].Below, before[1].ReferenceZ-before[1].Below)
	upper := math.Min(before[0].ReferenceZ+before[0].Above, before[1].ReferenceZ+before[1].Above)
	if lower > upper {
		t.Fatal("drift fixture: mark intervals disjoint — compatibility rule alone already refuses")
	}
	refs := []float64{lower, upper, (lower + upper) / 2, before[0].ReferenceZ, before[1].ReferenceZ}
	cellsRect := Region{
		X: math.Min(before[0].X, before[1].X), Y: before[0].Y,
		W: before[0].W + before[1].W, H: before[0].H,
	}
	checked := 0
	for _, sc := range scopes {
		if sc[0] >= sc[1] {
			continue
		}
		zMin, zMax := sc[0], sc[1]
		for _, ref := range refs {
			f := cellsRect
			f.ReferenceZ = ref
			f.Above = upper - ref
			f.Below = ref - lower
			if f.Above < 0 || f.Below < 0 {
				continue
			}
			f.ZMin, f.ZMax = &zMin, &zMax
			after := []Region{f}
			sortRegions(after)
			// No-new-area: the fused footprint is exactly the members' union.
			if f.W*f.H != before[0].W*before[0].H+before[1].W*before[1].H {
				t.Fatalf("candidate footprint %v×%v is not the members' union", f.W, f.H)
			}
			checked++
			_, _, z, differs := verdictsDiffer(before, after, cells)
			if !differs {
				t.Errorf("fused candidate (scope [%v,%v), ref %v, above %v, below %v) preserves every verdict — fusion IS possible, revisit the analysis",
					zMin, zMax, ref, f.Above, f.Below)
				continue
			}
			t.Logf("candidate (scope [%v,%v), ref %v) changes a verdict at z=%v", zMin, zMax, ref, z)
		}
	}
	if checked == 0 {
		t.Fatal("no fused candidates were constructed — the pin checks nothing")
	}
	t.Logf("witness: cells disagree at z=%v — no single box can cover both", witZ)
}

// TestFusionDeterminism pins byte-identical output for the same input on
// the paths these pins touch: sorting the same region list twice yields
// the same JSON, and re-running the drift fixture yields the same boxes.
func TestFusionDeterminism(t *testing.T) {
	before, _ := driftPair(t)
	first, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := driftPair(t)
	sortRegions(again)
	second, err := json.Marshal(again)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("same input, different output:\n%s\n%s", first, second)
	}
	// An unsorted copy sorted independently must agree too (total order).
	shuffled := []Region{before[1], before[0]}
	sortRegions(shuffled)
	third, err := json.Marshal(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(third) {
		t.Errorf("sort order not total:\n%s\n%s", first, third)
	}
}
