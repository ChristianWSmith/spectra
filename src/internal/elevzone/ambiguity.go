package elevzone

import (
	"math"
	"sort"
)

// Stage 4 — ambiguity → elevation_regions boxes.
//
// Per lattice cell, the REACHABLE standing z's are clustered by the gap
// parameter (single-linkage: a new cluster starts when consecutive z's are
// more than gap apart — a staircase chains into one cluster, a catwalk over
// a floor splits in two). Each cluster then takes the LEVEL BAND its
// quantized mean falls in (bands.go, the pack's layers[] half-open
// convention), and a cell is ambiguous only when ≥2 clusters share ONE
// band (owner ruling, 2026-12-04): clusters in different bands are already
// separated by the multi-panel display, so a cross-band overlap is never
// indicator ambiguity — every hand-authored box is intra-band with
// band-boundary z_min/z_max scopes. With no bands declared (a single-band
// map) every cluster is band 0 and every multi-cluster cell is eligible —
// on one panel the indicator is the only disambiguation.
//
// An ambiguous cell's cluster means are quantized to ZQuantum so
// thresholds are uniform, and cells are merged greedily into axis-aligned
// boxes per (pair) signature:
//
//   - reference_z = midpoint of the box's two cluster z's;
//   - above = below = half the gap MINUS Headroom — the hand convention
//     (README.md: "their midpoint", "half the gap minus headroom"; the
//     value 8 is reverse-engineered from all three hand Nuke boxes);
//   - z_min/z_max = the span of the box's OWN clusters ± Headroom, so both
//     standing surfaces are always admitted while unrelated floors at the
//     same XY are not (no floor-wide marking).
//
// A cell with ≥3 clusters contributes one box per cluster PAIR; the
// contract's first-match ordering (smaller area first, then a total
// coordinate order) resolves the overlap.
//
// Stage 4b then fuses the per-signature boxes under the owner's
// ZQuantum verdict tolerance (fusion.go): drifting signatures within
// one quantization unit of a shared verdict edge merge into one box,
// multi-class cells keep their boxes verbatim, and the XY union is
// preserved exactly before sortRegions re-establishes first-match
// order.

// AmbCell is one ambiguous cell in the layer report: its cluster z's
// (quantized, ascending) with member counts, the level band each cluster
// belongs to, and the pair signatures the cell contributes boxes for —
// same-band pairs only (cross-band pairs are the display's separation,
// never indicator ambiguity).
type AmbCell struct {
	GX     int      `json:"gx"`
	GY     int      `json:"gy"`
	Z      []int    `json:"z"`
	Counts []int    `json:"counts"`
	Bands  []int    `json:"bands"`
	Pairs  [][2]int `json:"pairs"`
}

// Stage4Opts tunes stage 4's machinery for the dev tools: FusionOff
// skips stage 4b (box fusion under the ZQuantum verdict tolerance), and
// PairRadius widens the per-cell surface set (below). The zero value is
// today's behavior (fusion ON, per-cell pairing) only through
// AmbiguityWith's caller convention — Ambiguity always fuses and always
// pairs per cell; the tools send their choice explicitly.
type Stage4Opts struct {
	FusionOff bool `json:"fusion_off"`
	// PairRadius widens the cell's surface set to every reachable surface
	// whose cell centre lies within PairRadius lattice steps in x and y
	// (0 = today's per-cell set). Two standing surfaces whose footprints
	// TOUCH across a cell boundary — a walkway narrower than one16u cell
	// beside the floor it overlooks — never share a cell, so the cell that
	// holds one of them finds no same-band partner and contributes no box
	// (measured on de_nuke's rafter arms: the rafter areas rasterize and
	// are directed-reachable, but the Upper floor sits in the adjacent
	// column). The widened set only ever ADDS a pair to a cell that could
	// not form one; a cell still needs ≥1 surface of its own to emit.
	// Default off: every pre-existing pin and the geometric Analyze run
	// with the per-cell set.
	PairRadius int `json:"pair_radius,omitempty"`
}

// Ambiguity runs stage 4 at one gap candidate over the map's level bands
// (nil/empty = one band covering everything): the ambiguous cells — cells
// with a same-band cluster pair — and the merged, threshold-uniform boxes
// built from them. Production behavior: fusion ON (today's Ambiguity).
func (a *Analysis) Ambiguity(gap int, bands []Band) (cells []AmbCell, boxes []Region) {
	return a.AmbiguityWith(gap, bands, Stage4Opts{})
}

// AmbiguityWith is Ambiguity with stage-4 options (the meshlab tool's
// fusion toggle).
func (a *Analysis) AmbiguityWith(gap int, bands []Band, opts Stage4Opts) (cells []AmbCell, boxes []Region) {
	cellsOf := make(map[pairSig][]nodeKey)

	// PairRadius > 0: a read-only lookup of each cell's reachable surface
	// z's, keyed by lattice coordinate (built once, node order — the
	// widening below reads it by key, so iteration stays deterministic).
	var reachZ map[nodeKey][]float64
	if opts.PairRadius > 0 {
		reachZ = make(map[nodeKey][]float64)
		for ni := range a.Nodes {
			nd := &a.Nodes[ni]
			var zs []float64
			for j := nd.surfStart; j < nd.surfEnd; j++ {
				if a.Surfaces[j].reach {
					zs = append(zs, a.Surfaces[j].z)
				}
			}
			if len(zs) > 0 {
				reachZ[nodeKey{nd.gx, nd.gy}] = zs
			}
		}
	}

	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		var zs []float64
		var own int
		for j := nd.surfStart; j < nd.surfEnd; j++ {
			if a.Surfaces[j].reach {
				zs = append(zs, a.Surfaces[j].z)
				own++
			}
		}
		if opts.PairRadius > 0 {
			// Widen to the neighbourhood, then keep only cells that stand
			// on something themselves (a box never lands on an empty cell).
			if own == 0 {
				continue
			}
			var wide []float64
			for dy := -opts.PairRadius; dy <= opts.PairRadius; dy++ {
				for dx := -opts.PairRadius; dx <= opts.PairRadius; dx++ {
					wide = append(wide, reachZ[nodeKey{nd.gx + int32(dx), nd.gy + int32(dy)}]...)
				}
			}
			zs = wide
		}
		if len(zs) < 2 {
			continue
		}
		sort.Float64s(zs)
		// Single-linkage split: new cluster when the step exceeds the gap
		// OR the surfaces straddle a global band boundary
		// (splitLevelClusters — the one split, shared with the island
		// cull, so both cut levels by exactly this rule; bounds are
		// BuildZBands' partition, nil when no histogram was built).
		clusters := splitLevelClusters(zs, gap, a.zBounds)
		if len(clusters) < 2 {
			continue
		}
		qz := make([]int64, len(clusters))
		counts := make([]int, len(clusters))
		collapsed := false
		for i, cl := range clusters {
			sum := 0.0
			for _, z := range cl {
				sum += z
			}
			qz[i] = int64(math.Round(quantizeZ(sum / float64(len(cl)))))
			counts[i] = len(cl)
			if i > 0 && qz[i] == qz[i-1] {
				collapsed = true
			}
		}
		if collapsed {
			continue // quantization collapsed the split — not ambiguous
		}
		// Band partition: each cluster takes the band its quantized mean
		// falls in (half-open — bands.go), so the same z's the box
		// thresholds on decide panel membership.
		n := len(qz)
		bidx := make([]int, n)
		for i := range qz {
			bidx[i] = bandIndexFor(float64(qz[i]), bands)
		}
		// One signature per unordered SAME-BAND cluster pair (≥3 clusters →
		// pairwise; a cross-band pair contributes nothing — the panels
		// already separate it). A cell with no same-band pair is not
		// ambiguous and never enters the report or the merge.
		pairs := make([][2]int, 0, n*(n-1)/2)
		zsOut := make([]int, n)
		for i := 0; i < n; i++ {
			zsOut[i] = int(qz[i])
			for j := i + 1; j < n; j++ {
				if bidx[i] != bidx[j] {
					continue // cross-band overlap: the display's job
				}
				lo, hi := qz[i], qz[j]
				if lo > hi {
					lo, hi = hi, lo
				}
				cellsOf[pairSig{lo, hi}] = append(cellsOf[pairSig{lo, hi}], nodeKey{nd.gx, nd.gy})
				pairs = append(pairs, [2]int{int(lo), int(hi)})
			}
		}
		if len(pairs) == 0 {
			continue // every pair is cross-band — no same-panel ambiguity
		}
		cells = append(cells, AmbCell{
			GX: int(nd.gx), GY: int(nd.gy), Z: zsOut, Counts: counts,
			Bands: bidx, Pairs: pairs,
		})
	}
	// Deterministic cell report order.
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].GY != cells[j].GY {
			return cells[i].GY < cells[j].GY
		}
		return cells[i].GX < cells[j].GX
	})
	// Merge per signature (signature order: lo, then hi — deterministic).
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
		boxes = append(boxes, mergeCells(cellsOf[s], s.lo, s.hi)...)
	}
	// Stage 4b — fusion under the ZQuantum verdict tolerance (fusion.go):
	// fuse drifting signatures that stay within ZQuantum of one verdict
	// edge, keep multi-class cells' boxes verbatim, exact XY area.
	if !opts.FusionOff {
		boxes = fuseRegions(cellsOf, boxes)
	}
	sortRegions(boxes) // first-match order re-established over the fused list
	return cells, boxes
}

// mergeCells greedily merges one signature's cells into maximal
// axis-aligned rectangles: scan cells in (gy, gx) order, grow right while
// the whole run belongs to the signature and is unclaimed, then grow down
// while every cell of each candidate row still is — deterministic, uniform
// by construction (one signature per box).
func mergeCells(keys []nodeKey, lo, hi int64) []Region {
	in := make(map[nodeKey]bool, len(keys))
	for _, k := range keys {
		in[k] = true
	}
	owned := make(map[nodeKey]bool, len(keys))
	var out []Region
	for _, k := range keys { // keys arrive sorted (gy, gx) from Ambiguity
		if owned[k] {
			continue
		}
		maxX := k.gx
		for in[nodeKey{maxX + 1, k.gy}] && !owned[nodeKey{maxX + 1, k.gy}] {
			maxX++
		}
		maxY := k.gy
		grow := true
		for grow {
			for gx := k.gx; gx <= maxX; gx++ {
				nk := nodeKey{gx, maxY + 1}
				if !in[nk] || owned[nk] {
					grow = false
					break
				}
			}
			if grow {
				maxY++
			}
		}
		for gy := k.gy; gy <= maxY; gy++ {
			for gx := k.gx; gx <= maxX; gx++ {
				owned[nodeKey{gx, gy}] = true
			}
		}
		zLo, zHi := float64(lo), float64(hi)
		zMin := zLo - Headroom
		zMax := zHi + Headroom
		out = append(out, Region{
			X:          float64(k.gx) * CellSize,
			Y:          float64(k.gy) * CellSize,
			W:          float64(maxX-k.gx+1) * CellSize,
			H:          float64(maxY-k.gy+1) * CellSize,
			ReferenceZ: (zLo + zHi) / 2,
			Above:      (zHi-zLo)/2 - Headroom,
			Below:      (zHi-zLo)/2 - Headroom,
			ZMin:       &zMin,
			ZMax:       &zMax,
		})
	}
	return out
}
