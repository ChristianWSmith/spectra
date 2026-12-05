package elevzone

import (
	"encoding/json"
	"math"
	"math/rand"
	"sort"
	"testing"
)

// Stage-4 fusion analysis and pins (owner ruling, 2026-12-05).
//
// The fusion stage (fusion.go) fuses emitted boxes under the ruling:
//
//	"Fusion may shift verdicts within the existing ZQuantum (1 unit) at
//	drifted boundaries — verdict pins relax from exact to ≤1u; no-new-area
//	still enforced."
//
// The contract this file pins, stated exactly: for every (x, y) in the
// emitted XY union, the disagreement set
//
//	D(x, y) = { z : V_pre(x, y, z) ≠ V_post(x, y, z) }
//
// (V = first-match elevVerdict over the sortRegions-ordered list) is a
// finite union of intervals each of length ≤ ZQuantum, whose endpoints
// are breakpoints (z_min, z_max, reference_z±thresholds) of a box
// covering (x, y) pre or post — the endpoint clause is automatic for a
// difference of two such piecewise-constant functions, so the
// load-bearing bound is the LENGTH. The XY union is preserved exactly.
//
// The file is organised honestly in two halves:
//
//   - WHY the tolerance exists (the strict proofs, kept from the
//     pre-ruling wave): the pre-fusion partition is verdict-closed under
//     EXACT equivalence — same-scope boxes never form a rectangular
//     union, and drifted signatures cannot fuse exactly. These pins are
//     still true of mergeCells' per-signature output and document why
//     the ruling had to relax the verdict pin to ≤1u.
//   - The relaxed pins: the exhaustive ≤1u divergence scan (the
//     load-bearing test), exact XY-area identity, the ordering /
//     first-match fixture, and determinism.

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

// --- half 1: the strict proofs (WHY ZQuantum is the tolerance) --------------

// sameScopeThresholds pins constraint 1 ⇒ constraint 2 for the
// pre-fusion generator: a generated box's thresholds are its z-scope, so
// two boxes with the same z_min/z_max already share one (reference_z,
// above, below) — the compatibility interval is never empty and never
// needs choosing.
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
// exact verdict equivalence allows).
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

// TestPreFusionPartitionIsVerdictClosed pins why the pre-ruling fusion
// had no legal move: the PRE-fusion partition (mergeCells' per-signature
// output) is verdict-closed under exact equivalence — for every
// signature, no two of its boxes have a rectangular union (constraints
// 1–3 yield zero candidates), so an exactly-verdict-equivalent fusion
// pass over it removes nothing. The fusion stage below (fusion.go)
// relaxes the verdict pin within ZQuantum, which is what makes drifting
// signatures fusable at all. Deterministic random cell sets over an
// 8×10 lattice, plus the hand L-shape and full-block shapes.
func TestPreFusionPartitionIsVerdictClosed(t *testing.T) {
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
			t.Errorf("set %d: %d boxes of one signature tile a rectangle — exact-fusion candidate", i, len(boxes))
		}
		for a := 0; a < len(boxes); a++ {
			for b := a + 1; b < len(boxes); b++ {
				pair := []Region{boxes[a], boxes[b]}
				if rectUnionIsRectangle(pair) {
					t.Errorf("set %d: boxes %d,%d have a rectangular union — exact-fusion candidate", i, a, b)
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

// TestDriftedSignaturesCannotFuseExactly pins the impossibility that
// forced the ruling: at the drifted boundary the two cells disagree
// about some z (one marks, the other does not), so no single box covering
// both can be verdict-EQUIVALENT — and every fused box the compatibility
// rule allows, under either scope, changes a verdict somewhere. The
// changed verdicts are exactly the 1-unit strips the 2026-12-05 ruling
// now tolerates (pinned by TestFusionDriftPairWithinOneUnit and the
// exhaustive scan below); what this test still proves is that exact
// fusion is impossible, i.e. why the tolerance is needed.
func TestDriftedSignaturesCannotFuseExactly(t *testing.T) {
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

	// Candidate fused boxes: footprint = the members' union (no-new-area
	// exact), scope = union or intersection of the members' scopes, and
	// every (reference_z, above, below) the pre-ruling compatibility rule
	// permitted (ref anywhere in [max lower, min upper]; here the rule's
	// endpoints and midpoint, plus each member's own thresholds for
	// completeness).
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
				t.Errorf("fused candidate (scope [%v,%v), ref %v, above %v, below %v) preserves every verdict — exact fusion IS possible, revisit the analysis",
					zMin, zMax, ref, f.Above, f.Below)
				continue
			}
			t.Logf("candidate (scope [%v,%v), ref %v) changes a verdict at z=%v", zMin, zMax, ref, z)
		}
	}
	if checked == 0 {
		t.Fatal("no fused candidates were constructed — the pin checks nothing")
	}
	t.Logf("witness: cells disagree at z=%v — no single box can cover both exactly", witZ)
}

// --- half 2: the relaxed pins (the ≤1u contract) ----------------------------

// rectCells expands a box to its lattice cells (boxes are CellSize-
// aligned by construction).
func rectCells(r Region) [][2]int32 {
	x0 := int32(r.X / CellSize)
	y0 := int32(r.Y / CellSize)
	x1 := int32((r.X+r.W)/CellSize) - 1
	y1 := int32((r.Y+r.H)/CellSize) - 1
	out := make([][2]int32, 0, int((x1-x0+1)*(y1-y0+1)))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			out = append(out, [2]int32{x, y})
		}
	}
	return out
}

// cellUnion expands a box list to its XY footprint as a cell set — the
// exactness domain of the no-new-area rule.
func cellUnion(rs []Region) map[[2]int32]bool {
	set := map[[2]int32]bool{}
	for _, r := range rs {
		for _, c := range rectCells(r) {
			set[c] = true
		}
	}
	return set
}

// boxesAtCell returns the sub-list of rs whose footprint admits the
// lattice cell (x, y), preserving list order — the first-match
// candidates there.
func boxesAtCell(rs []Region, x, y float64) []Region {
	var out []Region
	for _, r := range rs {
		if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			out = append(out, r)
		}
	}
	return out
}

// divergenceLengths returns the measure of every maximal disagreement
// component between the pre and post first-match verdicts at (x, y).
// The z line is partitioned by every breakpoint of both box lists (scope
// edges and threshold edges — the only places either verdict can change);
// each partition segment is constant, so the sweep is exhaustive.
// Components are maximal runs of consecutive disagreeing segments —
// points contribute measure 0, gaps their length, the two unbounded
// outer segments +Inf (a disagreement out there can never be ≤ ZQuantum).
// By construction each component's endpoints are breakpoints of a box
// covering (x, y) — the formal rule's "at interval edges" clause.
func divergenceLengths(pre, post []Region, x, y float64) []float64 {
	preC := boxesAtCell(pre, x, y)
	postC := boxesAtCell(post, x, y)
	bps := map[float64]bool{}
	collect := func(rs []Region) {
		for _, r := range rs {
			if r.ZMin != nil {
				bps[*r.ZMin] = true
			}
			if r.ZMax != nil {
				bps[*r.ZMax] = true
			}
			bps[r.ReferenceZ-r.Below] = true
			bps[r.ReferenceZ+r.Above] = true
		}
	}
	collect(preC)
	collect(postC)
	if len(bps) == 0 {
		return nil // no box anywhere near (x, y): both verdicts are ""
	}
	zs := make([]float64, 0, len(bps))
	for z := range bps {
		zs = append(zs, z)
	}
	sort.Float64s(zs)
	// Segment walk: outer-left, each breakpoint, each gap, outer-right.
	disagree := func(z float64) bool {
		return elevVerdict(preC, x, y, z) != elevVerdict(postC, x, y, z)
	}
	var out []float64
	cur, open := 0.0, false
	flush := func() {
		if open {
			out = append(out, cur)
		}
		cur, open = 0.0, false
	}
	if disagree(zs[0] - 1000) {
		cur, open = math.Inf(1), true // unbounded outer segment
	}
	for i, z := range zs {
		if disagree(z) {
			open = true // a point adds measure 0
		} else {
			flush()
		}
		if i+1 < len(zs) {
			mid := (z + zs[i+1]) / 2
			if disagree(mid) {
				if open {
					cur += zs[i+1] - z
				} else {
					cur, open = zs[i+1]-z, true
				}
			} else {
				flush()
			}
		}
	}
	if disagree(zs[len(zs)-1] + 1000) {
		if open {
			cur = math.Inf(1)
		} else {
			out = append(out, math.Inf(1))
		}
	}
	flush()
	return out
}

// checkFusion pins the fusion contract on one (pre, post) pair:
//
//  1. exact XY-union identity (cell sets equal — no-new-area, and
//     nothing dropped either), and
//  2. ≤1u verdict divergence at EVERY cell of the union, over the
//     exhaustive breakpoint partition of both lists.
//
// Both lists are sorted first, mirroring the production first-match
// order (Ambiguity sorts the pre-fusion list and re-sorts the fused
// list with sortRegions).
func checkFusion(t *testing.T, name string, pre, post []Region) {
	t.Helper()
	pre = append([]Region(nil), pre...)
	post = append([]Region(nil), post...)
	sortRegions(pre)
	sortRegions(post)
	preCells, postCells := cellUnion(pre), cellUnion(post)
	for c := range preCells {
		if !postCells[c] {
			t.Errorf("%s: cell (%d,%d) lost by fusion — XY union not preserved", name, c[0], c[1])
		}
	}
	for c := range postCells {
		if !preCells[c] {
			t.Errorf("%s: cell (%d,%d) is NEW area — XY union not preserved", name, c[0], c[1])
		}
	}
	union := map[[2]int32]bool{}
	for c := range preCells {
		union[c] = true
	}
	for c := range postCells {
		union[c] = true
	}
	for c := range union {
		x, y := float64(c[0])*CellSize+CellSize/2, float64(c[1])*CellSize+CellSize/2
		for _, L := range divergenceLengths(pre, post, x, y) {
			if L > ZQuantum+1e-9 {
				t.Errorf("%s: cell (%d,%d): verdict disagreement component of %v z-units exceeds ZQuantum=%v\n  pre=%v\n  post=%v",
					name, c[0], c[1], L, ZQuantum,
					boxesAtCell(pre, x, y), boxesAtCell(post, x, y))
			}
		}
	}
}

// preFusionBoxes rebuilds the pre-fusion list from Ambiguity's cell
// report — mergeCells per signature, signature order — the exact list
// stage 4 produced before fusion ran.
func preFusionBoxes(cells []AmbCell) []Region {
	cellsOf := map[pairSig][]nodeKey{}
	for _, c := range cells {
		for _, p := range c.Pairs {
			s := pairSig{int64(p[0]), int64(p[1])}
			cellsOf[s] = append(cellsOf[s], nodeKey{int32(c.GX), int32(c.GY)})
		}
	}
	sigs := make([]pairSig, 0, len(cellsOf))
	for s := range cellsOf {
		sigs = append(sigs, s)
	}
	sort.Slice(sigs, func(i, j int) bool {
		if sigs[i].lo != sigs[j].lo {
			return sigs[i].lo < sigs[j].lo
		}
		return sigs[i].hi < sigs[j].hi
	})
	var out []Region
	for _, s := range sigs {
		out = append(out, mergeCells(cellsOf[s], s.lo, s.hi)...)
	}
	return out
}

// driftAnalysis is the end-to-end drift fixture: two ADJACENT lattice
// nodes whose quantized cluster pairs drift by one unit — the owner's
// shred case run through the whole stage-4 pipeline.
func driftAnalysis() *Analysis {
	mk := func(gx int32, zs ...float64) node {
		all := make([]surface, len(zs))
		for i, z := range zs {
			all[i] = surface{z: z, occ: true, reach: true, seed: -1, parent: -1, depth: -1}
		}
		return node{gx: gx, gy: 0, x: float64(gx)*CellSize + CellSize/2, y: CellSize / 2,
			surfStart: 0, surfEnd: int32(len(zs))}
	}
	n0 := mk(0, -421, -352)
	n1 := mk(1, -420, -352)
	n1.surfStart, n1.surfEnd = 2, 4
	surfaces := []surface{
		{node: 0, z: -421, occ: true, reach: true, seed: -1, parent: -1, depth: -1},
		{node: 0, z: -352, occ: true, reach: true, seed: -1, parent: -1, depth: -1},
		{node: 1, z: -420, occ: true, reach: true, seed: -1, parent: -1, depth: -1},
		{node: 1, z: -352, occ: true, reach: true, seed: -1, parent: -1, depth: -1},
	}
	n0.surfStart, n0.surfEnd = 0, 2
	return &Analysis{
		Nodes:    []node{n0, n1},
		Surfaces: surfaces,
		nodeAt:   map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1},
		Stages:   map[string]float64{},
	}
}

// TestFusionDriftPairWithinOneUnit pins the motivating case end to end:
// the drifted pair (−421/−352 vs −420/−352) now FUSES into one box over
// both cells, with union-derived edges, and the divergence from each
// member's own verdict is confined to 1-unit strips at its edges —
// exactly the ruling's budget, no more.
func TestFusionDriftPairWithinOneUnit(t *testing.T) {
	a := driftAnalysis()
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 2 {
		t.Fatalf("drift fixture: want 2 ambiguous cells, got %d", len(cells))
	}
	if len(boxes) != 1 {
		t.Fatalf("drift fixture: want 1 fused box, got %d (%v)", len(boxes), boxes)
	}
	f := boxes[0]
	// Union-derived edges: l spans −413/−412 (trim 0 → l_F = −413),
	// u is −360 for both — the fused box takes the union's lower edge.
	if f.ReferenceZ != -386.5 || f.Above != 26.5 || f.Below != 26.5 {
		t.Errorf("fused thresholds ref=%v above=%v below=%v, want −386.5/26.5/26.5 (union-derived)",
			f.ReferenceZ, f.Above, f.Below)
	}
	if deref(f.ZMin) != -429 || deref(f.ZMax) != -344 {
		t.Errorf("fused scope [%v,%v), want [−429,−344)", deref(f.ZMin), deref(f.ZMax))
	}
	// Exact area: both cells, nothing else.
	if f.W != 2*CellSize || f.H != CellSize {
		t.Errorf("fused footprint %v×%v, want %v×%v (both cells exactly)",
			f.W, f.H, 2*CellSize, CellSize)
	}
	// The contract: pre vs post divergence, exhaustive over breakpoints.
	pre := preFusionBoxes(cells)
	checkFusion(t, "drift-pair", pre, boxes)
	// The tolerance is actually USED (not a vacuous pin): the member
	// cell's verdicts do shift, on strips of exactly ZQuantum.
	shifts := 0
	for _, L := range divergenceLengths(pre, boxes, boxes[0].X+CellSize+CellSize/2, boxes[0].Y+CellSize/2) {
		if L > 0 {
			shifts++
			if L != ZQuantum {
				t.Errorf("drift strip length %v, want exactly ZQuantum=%v", L, ZQuantum)
			}
		}
	}
	if shifts == 0 {
		t.Error("drift fixture fused with zero divergence — tolerance never exercised, fixture is wrong")
	}
}

// randomCellsOf builds a deterministic random stage-4 cell report over
// an 8×10 lattice: signatures are drawn from a DRIFTED pool (neighbouring
// cells often share or sit one unit off a pair), cells take 1–3 pairs —
// exercising same-class merges, drifted-class merges, and multi-class
// (≥3-cluster) cells alike.
func randomCellsOf(rng *rand.Rand) map[pairSig][]nodeKey {
	los := []int64{-430, -429, -428, -421, -420, -419}
	his := []int64{-355, -354, -353, -352, -351}
	cellsOf := map[pairSig][]nodeKey{}
	seen := map[[3]int64]bool{}
	for gx := int32(0); gx < 8; gx++ {
		for gy := int32(0); gy < 10; gy++ {
			n := 1 + rng.Intn(3)
			for i := 0; i < n; i++ {
				s := pairSig{los[rng.Intn(len(los))], his[rng.Intn(len(his))]}
				key := [3]int64{int64(gx), int64(gy), s.lo*1000 + s.hi}
				if seen[key] {
					continue
				}
				seen[key] = true
				cellsOf[s] = append(cellsOf[s], nodeKey{gx, gy})
			}
		}
	}
	for s := range cellsOf {
		keys := cellsOf[s]
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].gy != keys[j].gy {
				return keys[i].gy < keys[j].gy
			}
			return keys[i].gx < keys[j].gx
		})
		cellsOf[s] = keys
	}
	return cellsOf
}

// TestFusedVerdictDivergenceWithinOneUnit is the load-bearing pin: for
// every emitted candidate the fused list's first-match verdicts may
// differ from the pre-fusion list only on z-intervals of length ≤
// ZQuantum at interval edges. Two sources:
//
//   - end-to-end Ambiguity output on synthetic maps (the drift pair and
//     a multi-node drifted/3-cluster map — the real pipeline's shapes);
//   - a deterministic random sweep over drifted signatures and
//     multi-class cells, pre vs post, every cell, every breakpoint of
//     both lists (exhaustive — the verdict is constant between
//     breakpoints).
//
// Production maps are re-checked by the cs2find zones evaluation (the
// 10-map run); this pin carries the contract without any Valve-derived
// fixture in the tree.
func TestFusedVerdictDivergenceWithinOneUnit(t *testing.T) {
	// End-to-end: drift pair through Ambiguity.
	a := driftAnalysis()
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	checkFusion(t, "drift end-to-end", preFusionBoxes(cells), boxes)

	// End-to-end: a three-node map — one node with a far-apart
	// 3-cluster cell (multi-class, boxes kept verbatim), two neighbours
	// with drifted pairs (fusable), all adjacent.
	mkNode := func(gx int32, zs ...float64) ([]surface, node) {
		all := make([]surface, len(zs))
		for i, z := range zs {
			all[i] = surface{z: z, occ: true, reach: true, seed: -1, parent: -1, depth: -1}
		}
		nd := node{gx: gx, gy: 0, x: float64(gx)*CellSize + CellSize/2, y: CellSize / 2,
			surfStart: 0, surfEnd: int32(len(zs))}
		return all, nd
	}
	s0, n0 := mkNode(0, -768, -640, -416)
	s1, n1 := mkNode(1, -421, -352)
	s1[0].node, s1[1].node = 1, 1
	s2, n2 := mkNode(2, -420, -352)
	s2[0].node, s2[1].node = 2, 2
	n1.surfStart, n1.surfEnd = 3, 5
	n2.surfStart, n2.surfEnd = 5, 7
	mixed := &Analysis{
		Nodes:    []node{n0, n1, n2},
		Surfaces: append(append(append([]surface{}, s0...), s1...), s2...),
		nodeAt:   map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1, {2, 0}: 2},
		Stages:   map[string]float64{},
	}
	cells2, boxes2 := mixed.Ambiguity(DefaultGap, nil)
	if len(cells2) != 3 {
		t.Fatalf("mixed fixture: want 3 ambiguous cells, got %d", len(cells2))
	}
	checkFusion(t, "mixed end-to-end", preFusionBoxes(cells2), boxes2)

	// Deterministic random sweep: 300 drifted cell sets.
	rng := rand.New(rand.NewSource(20261205))
	for trial := 0; trial < 300; trial++ {
		cellsOf := randomCellsOf(rng)
		var pre []Region
		sigs := make([]pairSig, 0, len(cellsOf))
		for s := range cellsOf {
			sigs = append(sigs, s)
		}
		sort.Slice(sigs, func(i, j int) bool {
			if sigs[i].lo != sigs[j].lo {
				return sigs[i].lo < sigs[j].lo
			}
			return sigs[i].hi < sigs[j].hi
		})
		for _, s := range sigs {
			pre = append(pre, mergeCells(cellsOf[s], s.lo, s.hi)...)
		}
		post := fuseRegions(cellsOf, pre)
		checkFusion(t, "random trial", pre, post)
		if testing.Short() && trial >= 20 {
			break
		}
	}
}

// TestFusionPreservesXYUnionExactly pins no-new-area (and no-lost-area)
// as its own contract: the fused footprint set EQUALS the pre-fusion
// footprint set — on the drift pair, a multi-class fixture, and the
// random sweep. checkFusion does the same check on every divergence
// trial; this pin states it independently so a regression that broke
// only area still names itself.
func TestFusionPreservesXYUnionExactly(t *testing.T) {
	// Drift pair: two cells in, two cells out.
	a := driftAnalysis()
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	pre := preFusionBoxes(cells)
	if len(cellUnion(pre)) != 2 || len(cellUnion(boxes)) != 2 {
		t.Fatalf("drift pair: pre %d cells, post %d cells, want 2/2",
			len(cellUnion(pre)), len(cellUnion(boxes)))
	}
	// Multi-class: a ≥3-cluster cell keeps its boxes — union unchanged.
	tri := ambFixture(-768, -640, -416)
	cells3, boxes3 := tri.Ambiguity(DefaultGap, nil)
	pre3 := preFusionBoxes(cells3)
	for c := range cellUnion(pre3) {
		if !cellUnion(boxes3)[c] {
			t.Errorf("multi-class fusion dropped cell (%d,%d)", c[0], c[1])
		}
	}
	for c := range cellUnion(boxes3) {
		if !cellUnion(pre3)[c] {
			t.Errorf("multi-class fusion added cell (%d,%d)", c[0], c[1])
		}
	}
	// Random sweep: exact set equality every trial.
	rng := rand.New(rand.NewSource(20261206))
	for trial := 0; trial < 100; trial++ {
		cellsOf := randomCellsOf(rng)
		var preR []Region
		for s, keys := range cellsOf {
			preR = append(preR, mergeCells(keys, s.lo, s.hi)...)
		}
		postR := fuseRegions(cellsOf, preR)
		pc, qc := cellUnion(preR), cellUnion(postR)
		if len(pc) != len(qc) {
			t.Fatalf("trial %d: union size %d → %d", trial, len(pc), len(qc))
		}
		for c := range pc {
			if !qc[c] {
				t.Fatalf("trial %d: cell (%d,%d) lost", trial, c[0], c[1])
			}
		}
	}
}

// TestFusionOrderingFirstMatch pins the ordering contract on the FUSED
// list: sortRegions' total order (area, then z-span, then coordinates)
// is re-established after fusion, and first-match is literal — the FIRST
// box in that order whose footprint and scope admit (x, y, z) decides,
// later boxes never consulted. The fixture forces an overlap: a
// multi-class cell's kept box and its class's fused box share XY.
func TestFusionOrderingFirstMatch(t *testing.T) {
	// Two adjacent nodes, each a far-apart 3-cluster cell: every box is
	// kept verbatim (multi-class), and neighbouring sigs drift so the
	// kept rects overlap the neighbouring cell's boxes.
	mk := func(gx int32, zs ...float64) ([]surface, node) {
		all := make([]surface, len(zs))
		for i, z := range zs {
			all[i] = surface{z: z, occ: true, reach: true, seed: -1, parent: -1, depth: -1}
		}
		return all, node{gx: gx, gy: 0, x: float64(gx)*CellSize + CellSize/2, y: CellSize / 2,
			surfStart: 0, surfEnd: int32(len(zs))}
	}
	s0, n0 := mk(0, -768, -640, -416)
	s1, n1 := mk(1, -767, -640, -416)
	s1[0].node, s1[1].node, s1[2].node = 1, 1, 1
	n1.surfStart, n1.surfEnd = 3, 6
	a := &Analysis{
		Nodes:    []node{n0, n1},
		Surfaces: append(append([]surface{}, s0...), s1...),
		nodeAt:   map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1},
		Stages:   map[string]float64{},
	}
	_, boxes := a.Ambiguity(DefaultGap, nil)
	if len(boxes) < 2 {
		t.Fatalf("ordering fixture: want overlapping boxes, got %d", len(boxes))
	}
	// Monotone sortRegions key on the emitted list.
	for i := 1; i < len(boxes); i++ {
		if regionKeyLess(boxes[i], boxes[i-1]) {
			t.Fatalf("fused list not sorted at %d: %+v then %+v", i, boxes[i-1], boxes[i])
		}
	}
	// First-match: at a cell where two emitted boxes overlap, the
	// SMALLER-area box's verdict wins at a z both admit — the later box
	// is never consulted.
	overlap := overlapCell(boxes)
	if overlap == nil {
		t.Fatal("ordering fixture: no overlapping cell — pin checks nothing")
	}
	x, y := float64(overlap[0])*CellSize+CellSize/2, float64(overlap[1])*CellSize+CellSize/2
	cand := boxesAtCell(boxes, x, y)
	if len(cand) < 2 {
		t.Fatalf("ordering fixture: cell (%d,%d) has %d boxes, want ≥2", overlap[0], overlap[1], len(cand))
	}
	// The winner at (x, y, z) must be the RULE's winner — computed
	// independently of list positions: among the covering boxes that
	// admit z, the one sortRegions' key ranks first. Checked at every
	// breakpoint of the covering boxes (exhaustive — verdicts are
	// constant between them), and the fixture must contain at least one
	// z where two covering boxes actually disagree, or the pin is
	// vacuous.
	discriminating := 0
	for _, z := range zBreakpoints(cand) {
		var best *Region
		for i := range cand {
			r := &cand[i]
			if r.ZMin != nil && z < *r.ZMin {
				continue
			}
			if r.ZMax != nil && z >= *r.ZMax {
				continue
			}
			if best == nil || regionKeyLess(*r, *best) {
				best = r
			}
		}
		if best == nil {
			continue
		}
		want := elevVerdict([]Region{*best}, x, y, z)
		// Discrimination: another covering box that admits z disagrees.
		for i := range cand {
			r := &cand[i]
			if r.ZMin != nil && z < *r.ZMin {
				continue
			}
			if r.ZMax != nil && z >= *r.ZMax {
				continue
			}
			if elevVerdict([]Region{*r}, x, y, z) != want {
				discriminating++
				break
			}
		}
		if got := elevVerdict(boxes, x, y, z); got != want {
			t.Errorf("first-match at z=%v: list gives %q, rule wants %q (box %v×%v first) — ordering contract violated",
				z, got, want, best.W, best.H)
		}
	}
	if discriminating == 0 {
		t.Fatal("ordering fixture: no z distinguishes the overlapping boxes — pin checks nothing")
	}
}

// regionKeyLess is sortRegions' order, exposed for the monotonicity pin.
func regionKeyLess(a, b Region) bool {
	ai, aj := a.W*a.H, b.W*b.H
	if ai != aj {
		return ai < aj
	}
	si, sj := zSpan(a), zSpan(b)
	if si != sj {
		return si < sj
	}
	if a.X != b.X {
		return a.X < b.X
	}
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	if a.W != b.W {
		return a.W < b.W
	}
	if a.H != b.H {
		return a.H < b.H
	}
	if a.ReferenceZ != b.ReferenceZ {
		return a.ReferenceZ < b.ReferenceZ
	}
	return a.Above < b.Above
}

// overlapCell finds a lattice cell covered by ≥2 emitted boxes.
func overlapCell(rs []Region) *[2]int32 {
	count := map[[2]int32]int{}
	for _, r := range rs {
		for _, c := range rectCells(r) {
			count[c]++
			if count[c] >= 2 {
				c := c
				return &c
			}
		}
	}
	return nil
}

// TestFusionDeterminism pins byte-identical output for the same input:
// sorting the same region list twice yields the same JSON, the drift
// fixture re-runs identically, and the fusion stage itself is
// deterministic — same cells (and a shuffled input list) fuse to the
// same bytes.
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
	// Fusion itself: same cell report fused twice — identical bytes,
	// including a pre list fed in shuffled order (kept boxes are
	// re-sorted by the total order, so input order cannot leak).
	rng := rand.New(rand.NewSource(20261207))
	for trial := 0; trial < 20; trial++ {
		cellsOf := randomCellsOf(rng)
		var pre []Region
		for s, keys := range cellsOf {
			pre = append(pre, mergeCells(keys, s.lo, s.hi)...)
		}
		p1 := fuseRegions(cellsOf, pre)
		rev := append([]Region(nil), pre...)
		for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
			rev[i], rev[j] = rev[j], rev[i]
		}
		p2 := fuseRegions(cellsOf, rev)
		sortRegions(p1)
		sortRegions(p2)
		b1, err := json.Marshal(p1)
		if err != nil {
			t.Fatal(err)
		}
		b2, err := json.Marshal(p2)
		if err != nil {
			t.Fatal(err)
		}
		if string(b1) != string(b2) {
			t.Fatalf("trial %d: fusion not deterministic under input order:\n%s\n%s", trial, b1, b2)
		}
	}
}
