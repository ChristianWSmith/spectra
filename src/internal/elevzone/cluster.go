package elevzone

import "sort"

// Stage 4c — box clustering (the owner's "clustering-style algorithm to
// merge them together and get them closer to the hand boxes", 2026-12-06).
//
// Stage 4 emits one region per (cell, cluster-pair) signature, so a map's
// zones arrive as hundreds of small rectangles describing a handful of
// real places: de_nuke's hand reference draws 12 connected footprints and
// the pipeline emitted 403 (942 once pairing widens the cells). This post
// step groups boxes that describe the SAME place and returns one
// axis-aligned region per group.
//
// THE RULE (one global parameter — no map-specific constants):
//
//   - proximity: two boxes LINK when the distance between their CENTRES
//     is ≤ ClusterRadius (default 2·CellSize — two lattice cells; a box
//     centre is already the average of the cells it covers, so the
//     lattice is the only scale the rule may use). Edge distance is NOT
//     used: stage 4 tiles cells, so neighbouring boxes always touch and
//     edge distance would chain the whole map at radius 0.
//   - band: only boxes of the SAME level band link (bandIndexFor over
//     the pack's layers, the same partition stage 4 pairs within) — a
//     Lower zone never merges into an Upper one, so one region never
//     spans two panels.
//   - linkage: single-linkage (union-find over box index order), so a
//     chain of nearby boxes becomes one group — exactly how the hand
//     footprints are drawn (connected multi-rectangle regions).
//
// THE OUTPUT region is the group's bounding rectangle with the z-range
// union, recomputed with region semantics' own formulas:
//
//	z_min/z_max = the union of the members' scopes,
//	reference_z = (z_min + z_max) / 2   (the midpoint, as mergeCells'),
//	above = below = (z_max - z_min) / 2 − Headroom.
//
// A group of one passes its member through VERBATIM (byte-identical), so
// clustering only ever adds XY area: the members' union is a subset of
// the bounding rectangle, which makes FN (reference area the output does
// not cover) monotonically non-increasing — coverage can never regress.
//
// Determinism: union-find over ascending index pairs, groups emitted in
// ascending minimum-member order, then the usual sortRegions total order.
// Run twice over the same input and the bytes are identical.
//
// Placement: this is a NAV-PATH post-step the dev tools opt into
// (`cs2find navzones`, default ON). The geometric Analyze never calls it,
// and nothing here changes stage 4's own output.

// ClusterRadius is the default centre-to-centre proximity for
// ClusterRegions: two lattice cells. Derived from the lattice alone, so
// it is the same number on every map.
const ClusterRadius = 2 * CellSize

// ClusterRegions groups boxes (same band, centres within radius, single
// linkage) and returns one region per group — a group of one verbatim.
// radius ≤ 0 disables grouping and returns the input unchanged.
func ClusterRegions(boxes []Region, bands []Band, radius float64) []Region {
	out, _ := ClusterRegionsTraced(boxes, bands, radius)
	return out
}

// ClusterRegionsTraced is ClusterRegions plus the merge group of each
// output region: groups[i] holds the INPUT box indices whose union made
// out[i] (one index per member, ascending) — the --zoneprov dump's
// "ClusterRadius 32 merge group" field. Order matches out exactly,
// including sortRegions' reordering.
func ClusterRegionsTraced(boxes []Region, bands []Band, radius float64) ([]Region, [][]int) {
	if radius <= 0 || len(boxes) < 2 {
		groups := make([][]int, len(boxes))
		for i := range boxes {
			groups[i] = []int{i}
		}
		return boxes, groups
	}
	// Union-find over ascending index pairs: the root of a group is always
	// its minimum member index, so group order never depends on map
	// iteration.
	parent := make([]int, len(boxes))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int { // iterative path compression (no self-reference)
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	link := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		if rb < ra {
			ra, rb = rb, ra
		}
		parent[rb] = ra
	}
	type pt struct{ x, y float64 }
	centres := make([]pt, len(boxes))
	bandsOf := make([]int, len(boxes))
	for i, b := range boxes {
		centres[i] = pt{b.X + b.W/2, b.Y + b.H/2}
		bandsOf[i] = bandIndexFor(b.ReferenceZ, bands)
	}
	r2 := radius * radius
	for i := range boxes {
		for j := i + 1; j < len(boxes); j++ {
			if bandsOf[i] != bandsOf[j] {
				continue // different panel — never one region
			}
			dx := centres[i].x - centres[j].x
			dy := centres[i].y - centres[j].y
			if dx*dx+dy*dy <= r2 {
				link(i, j)
			}
		}
	}
	groups := make(map[int][]int, len(boxes))
	for i := range boxes {
		r := find(i)
		groups[r] = append(groups[r], i)
	}
	roots := make([]int, 0, len(groups))
	for r := range groups {
		roots = append(roots, r)
	}
	sort.Ints(roots) // ascending minimum-member order

	type grp struct {
		r Region
		m []int
	}
	out := make([]grp, 0, len(boxes))
	for _, r := range roots {
		m := groups[r]
		if len(m) == 1 {
			out = append(out, grp{r: boxes[m[0]], m: m}) // verbatim
			continue
		}
		out = append(out, grp{r: fuseGroup(boxes, m), m: m})
	}
	sort.Slice(out, func(i, j int) bool { return regionLess(out[i].r, out[j].r) })
	regions := make([]Region, len(out))
	members := make([][]int, len(out))
	for i, g := range out {
		regions[i] = g.r
		members[i] = g.m
	}
	return regions, members
}

// fuseGroup is one group's region: bounding rectangle over the members'
// XY, z-range union, thresholds recomputed by the region semantics.
func fuseGroup(boxes []Region, m []int) Region {
	b := boxes[m[0]]
	x0, y0 := b.X, b.Y
	x1, y1 := b.X+b.W, b.Y+b.H
	z0, z1 := 0.0, 0.0
	first := true
	for _, i := range m {
		r := boxes[i]
		x0, y0 = min(x0, r.X), min(y0, r.Y)
		x1, y1 = max(x1, r.X+r.W), max(y1, r.Y+r.H)
		// A box without a z scope (never produced by stage 4, but the
		// type allows it) cannot contribute a bound: its threshold span
		// is the fallback, exactly as zSpan reads it.
		lo, hi := r.ZMin, r.ZMax
		if lo == nil || hi == nil {
			l := r.ReferenceZ - r.Above - Headroom
			h := r.ReferenceZ + r.Above + Headroom
			lo, hi = &l, &h
		}
		if first {
			z0, z1 = *lo, *hi
			first = false
			continue
		}
		z0, z1 = min(z0, *lo), max(z1, *hi)
	}
	zMin, zMax := z0, z1
	return Region{
		X: x0, Y: y0, W: x1 - x0, H: y1 - y0,
		ReferenceZ: (z0 + z1) / 2,
		Above:      (z1-z0)/2 - Headroom,
		Below:      (z1-z0)/2 - Headroom,
		ZMin:       &zMin,
		ZMax:       &zMax,
	}
}
