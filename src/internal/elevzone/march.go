package elevzone

import "time"

// March — stage 1 only, plus stage 4's standing-surface predicate: the
// radar-masked, from-above cell march (owner spec, 2026-12-06 — "take the
// collision mesh, cull the non-playable area based on the alpha in the
// radar, march the remainder in 16x16 from-above squares per-layer, flag
// spots with multiple walkable surfaces, merge the flagged cells").
//
// It deliberately runs NEITHER occupancy NOR reachability — neither the
// geometric BFS nor the nav path (both substrates are shelved; this
// replacement has no reach BY DESIGN). The radar alpha mask is the
// playable bound instead: keep(x, y) is the caller's XY cull predicate
// over a cell centre's world position, applied before any flagging
// (nil keep = every cell kept).
//
// "Walkable surface" is exactly stage 1's rule — face normal z ≥
// WalkableNormalZ, meshes and hull faces alike, rasterized onto the
// CellSize lattice at each cell centre (the point-in-triangle /
// point-in-ring test IS the from-above vertical sample: a centre lies
// under a walkable plane exactly when that plane's XY projection
// contains it). Level clustering is stage 4's own (single-linkage at the
// caller's gap — DefaultGap in production, one canonical set of constants
// with ZQuantum / Headroom), and the region semantics stage 4 emits are
// the pack format's, byte-for-byte.
//
// A returned Analysis is ready for Ambiguity/AmbiguityWith per gap, then
// ClusterRegions — the same stage-4 → 4c chain `cs2find zones` and
// `cs2find navzones` run, so the generated boxes and the evaluation
// tooling (symmetric difference, Nuke sample replay) apply unchanged.
//
// THE REACH FLAG: stage 4's standing-surface predicate is
// surface.reach, normally set by the BFS. March marks every surface
// under a KEEPT cell's centre as counted — reach=true here means
// "counted by the march", NOT "reachable from a seed"; no reach stage
// ran, reach.go/navpath.go are untouched and never called. That is the
// whole trick: one new file, no second rasterizer, no second stage 4.
type MarchStats struct {
	// Cells is the number of lattice cells with ≥1 walkable surface
	// (the marched footprint, before the mask cull).
	Cells int
	// Kept is how many of those cells' centres the keep predicate kept
	// (the marched, playable footprint — Cells−Kept were culled).
	Kept int
}

// March runs stage 1 over the input geometry and marks the standing
// surface set for stage 4 through keep. The caller then runs Ambiguity
// per gap and ClusterRegions, exactly as the other runners do.
func March(in Input, keep func(x, y float64) bool) (*Analysis, MarchStats, error) {
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls),
		Stages: map[string]float64{}, p: resolveParams(in.Params)}
	t := time.Now()
	if err := a.buildWalkable(); err != nil {
		return nil, MarchStats{}, err
	}
	a.Stages["walkable"] = time.Since(t).Seconds()
	st := MarchStats{Cells: len(a.Nodes)}
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		if keep == nil || keep(nd.x, nd.y) {
			st.Kept++
			for j := nd.surfStart; j < nd.surfEnd; j++ {
				a.Surfaces[j].reach = true // counted — see the package note above
			}
		}
	}
	return a, st, nil
}
