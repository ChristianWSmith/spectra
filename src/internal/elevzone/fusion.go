package elevzone

import "sort"

// Stage 4b — box fusion under the ZQuantum verdict tolerance
// (owner ruling, 2026-12-05):
//
//	"Fusion may shift verdicts within the existing ZQuantum (1 unit) at
//	drifted boundaries — verdict pins relax from exact to ≤1u; no-new-area
//	still enforced."
//
// WHY the tolerance exists (the strict proofs live in fusion_test.go):
// the pre-fusion partition is verdict-closed under EXACT equivalence —
// same-scope boxes never form a rectangular union, and drifting
// signatures (−421/−352 vs −420/−352) disagree on 1-unit z strips, so no
// exactly-verdict-equivalent fused box exists. The ruling admits those
// strips; the tolerance IS the existing quantization granularity — there
// is no epsilon here beyond ZQuantum.
//
// FORMAL RULE (the ≤1u divergence contract this file implements and
// fusion_test.go pins exhaustively): for every point (x, y) in the
// emitted XY union, let V_pre / V_post be the FIRST-MATCH verdict
// (elevVerdict — the box list in sortRegions order, half-open footprint,
// half-open z scope, strict thresholds) before and after fusion, and
//
//	D(x, y) = { z : V_pre(x, y, z) ≠ V_post(x, y, z) }.
//
// Fusion is legal iff D(x, y) is a finite union of intervals each of
// length ≤ ZQuantum whose endpoints are breakpoints (z_min, z_max,
// reference_z−below, reference_z+above) of a box covering (x, y) pre or
// post. The endpoint clause is automatic — D is the disagreement of two
// piecewise-constant functions with exactly those breakpoints — so the
// load-bearing bound is the LENGTH: no disagreement component may
// exceed the one quantization unit. No-new-XY-area is exact: the post
// union EQUALS the pre union (fused rectangles tile subsets of the
// members' cells; nothing is added or dropped).
//
// ALGORITHM (simplest correct approach — no union-find needed):
//
//  1. Compatibility classes: signatures (lo, hi) are binned in sorted
//     order so that within a class every mark-interval edge —
//     l = reference_z−below = lo+Headroom, u = reference_z+above =
//     hi−Headroom — spans at most 2·ZQuantum. A span ≤ 2·ZQuantum is
//     exactly the condition that ONE fused edge exists within ZQuantum
//     of every member edge (the ruling's budget), and the fused edge is
//     union-derived: l_F = l_min + trim, u_F = u_max − trim with
//     trim = max(0, span−ZQuantum) — the union edge, pulled in by one
//     unit only when the span needs it. Greedy first-fit over sorted
//     sigs is deterministic and never merges two classes whose combined
//     span would exceed the budget.
//
//  2. A cell whose pairs land in MORE THAN ONE class (a ≥3-cluster cell
//     with far-apart pairs) is MULTI-CLASS: its pre-fusion boxes are
//     kept VERBATIM (same rects, same thresholds). Those boxes'
//     first-match order is therefore identical pre and post at that
//     cell — zero divergence there, by identity.
//
//  3. Each class greedily re-merges its SINGLE-CLASS cells (the
//     mergeCells row/column growth, full-edge adjacency only) into
//     rectangles with the class's fused thresholds. Coverage stays
//     exact: class rects cover only single-class cells, kept rects are
//     untouched pre rects, together they tile the same union.
//
//  4. The caller re-sorts with sortRegions (total order — first-match
//     semantics: the first box whose footprint and scope admit (x, y, z)
//     decides; a later box is never consulted).
//
// WHY THE OUTPUT IS ≤1u (the proof the tests pin mechanically):
//
//   - At a MULTI-CLASS cell the box list is byte-identical to pre (step
//     2), so D = ∅.
//   - At a SINGLE-CLASS cell every pre box and the fused box belong to
//     ONE class, so each member edge is within ZQuantum of the fused
//     edge (step 1) — every member's verdict function (thresholds AND
//     scope, whose edges move with them by the same ±Headroom offset)
//     differs from the fused one only on ≤ ZQuantum strips at its own
//     edges. The fused box admits z only inside the members' scopes
//     widened by ZQuantum, so the first-match composite changes only on
//     those strips, wherever the boxes sit in the order.
//
// pairSig is one quantized cluster pair (ZQuantum units) — stage 4's
// merge key and fusion's classing input.
type pairSig struct{ lo, hi int64 }

// fuseClass is one compatibility class: the member signatures and the
// mark-interval edge span their members cover.
type fuseClass struct {
	lmin, lmax int64 // member l = lo + Headroom edges
	umin, umax int64 // member u = hi − Headroom edges
	members    []pairSig
}

// fusedLoHi returns the class's fused signature edges as the (lo, hi)
// pair mergeCells builds a box from: the union of the members' mark
// intervals, each end trimmed into the ZQuantum budget. above/below stay
// ≥ 0 because distinct clusters quantize more than `gap` (≥ 18) apart,
// so every member mark is at least gap−2·Headroom ≥ 2 wide and the
// trimmed union keeps u_F ≥ l_F.
func (c *fuseClass) fusedLoHi() (int64, int64) {
	l := c.lmin
	if t := c.lmax - c.lmin - int64(ZQuantum); t > 0 {
		l += t
	}
	u := c.umax
	if t := c.umax - c.umin - int64(ZQuantum); t > 0 {
		u -= t
	}
	return l - Headroom, u + Headroom
}

// fuseRegions runs stage 4b over one Ambiguity output: cellsOf is the
// signature → cells map the boxes were merged from, pre is the
// per-signature box list (mergeCells output, sig order). The result is
// the fused list, UNSORTED — Ambiguity re-establishes the sortRegions
// first-match order afterwards. Deterministic: sorted sig iteration,
// sorted (gy, gx) cell iteration, first-fit classing, pre-order kept
// boxes.
func fuseRegions(cellsOf map[pairSig][]nodeKey, pre []Region) []Region {
	if len(cellsOf) == 0 || len(pre) == 0 {
		return pre
	}
	// Signatures in (lo, hi) order — the classing's deterministic pass.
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
	// Step 1: first-fit compatibility classes (span ≤ 2·ZQuantum).
	classes := make([]fuseClass, 0, len(sigs))
	classOf := make(map[pairSig]int, len(sigs))
	for _, s := range sigs {
		l, u := s.lo+Headroom, s.hi-Headroom
		ci := -1
		for i := range classes {
			c := &classes[i]
			if float64(max64(c.lmax, l)-min64(c.lmin, l)) <= 2*ZQuantum &&
				float64(max64(c.umax, u)-min64(c.umin, u)) <= 2*ZQuantum {
				ci = i
				break
			}
		}
		if ci < 0 {
			classes = append(classes, fuseClass{lmin: l, lmax: l, umin: u, umax: u})
			ci = len(classes) - 1
		}
		c := &classes[ci]
		c.lmin, c.lmax = min64(c.lmin, l), max64(c.lmax, l)
		c.umin, c.umax = min64(c.umin, u), max64(c.umax, u)
		c.members = append(c.members, s)
		classOf[s] = ci
	}
	// Step 2: multi-class cells — pairs landing in >1 class.
	cellClass := make(map[nodeKey]int, len(pre))
	multi := make(map[nodeKey]bool)
	for ci, s := range sigs {
		for _, k := range cellsOf[s] {
			prev, seen := cellClass[k]
			if !seen {
				cellClass[k] = ci
			} else if prev != ci {
				multi[k] = true
			}
		}
	}
	// Step 3: per-class greedy rectangle merge over the class's
	// SINGLE-CLASS cells, with the class's fused thresholds.
	out := make([]Region, 0, len(pre))
	for ci := range classes {
		c := &classes[ci]
		in := make(map[nodeKey]bool)
		for _, s := range c.members {
			for _, k := range cellsOf[s] {
				if !multi[k] {
					in[k] = true
				}
			}
		}
		if len(in) == 0 {
			continue // every cell of this class is multi-class — kept verbatim below
		}
		keys := make([]nodeKey, 0, len(in))
		for k := range in {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { // mergeCells' (gy, gx) contract
			if keys[i].gy != keys[j].gy {
				return keys[i].gy < keys[j].gy
			}
			return keys[i].gx < keys[j].gx
		})
		loF, hiF := c.fusedLoHi()
		out = append(out, mergeCells(keys, loF, hiF)...)
	}
	// Step 2 (kept): every pre box touching a multi-class cell stays
	// VERBATIM — same rect, same thresholds — so those cells' first-match
	// list is identical pre and post. Boxes covering no multi-class cell
	// are fully represented by their class's rects.
	for _, b := range pre {
		gx0 := int32(b.X / CellSize)
		gy0 := int32(b.Y / CellSize)
		gx1 := int32((b.X+b.W)/CellSize) - 1
		gy1 := int32((b.Y+b.H)/CellSize) - 1
		keep := false
		for gy := gy0; gy <= gy1 && !keep; gy++ {
			for gx := gx0; gx <= gx1 && !keep; gx++ {
				if multi[nodeKey{gx, gy}] {
					keep = true
				}
			}
		}
		if keep {
			out = append(out, b)
		}
	}
	return out
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
