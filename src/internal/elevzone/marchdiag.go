package elevzone

import "github.com/ChristianWSmith/spectra/internal/source2"

// Diagnostic reads for the marchzones side-view dump (report-only: these
// expose stage-1 rasterization and stage-2 clearance facts to the dev
// tool's visualization flag — no pipeline behavior changes, and production
// paths never call them).

// ensureBVHs builds the mesh BVH index once (stage 2 owns it in Analyze;
// the March path never runs stage 2, so a diagnostic clearance probe builds
// it lazily here — same construction, same order, deterministic).
func (a *Analysis) ensureBVHs() {
	if a.bvhs != nil {
		return
	}
	a.bvhs = make([]*source2.BVH, len(a.Meshes))
	for i := range a.Meshes {
		a.bvhs[i] = source2.BuildBVH(&a.Meshes[i])
	}
}

// DiagCellSurfaces returns every walkable surface z under the lattice cell
// (gx, gy), descending — the raw stage-1 rasterization of that cell before
// any clustering, so a side view can show the full level stack a flagged
// cell sits on (false = the cell holds no walkable surface). hull[i] marks
// whether surface i is a hull (brush clip) face rather than a mesh triangle
// (the map-wide-floor question: a real mesh floor vs a hull brush top).
func (a *Analysis) DiagCellSurfaces(gx, gy int) (zs []float64, hull []bool, ok bool) {
	ni, found := a.nodeAt[nodeKey{int32(gx), int32(gy)}]
	if !found {
		return nil, nil, false
	}
	nd := &a.Nodes[ni]
	zs = make([]float64, 0, nd.surfEnd-nd.surfStart)
	hull = make([]bool, 0, nd.surfEnd-nd.surfStart)
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		zs = append(zs, a.Surfaces[j].z)
		hull = append(hull, a.Surfaces[j].mesh < 0) // mesh=-1 = hull face
	}
	return zs, hull, true
}

// DiagStandable reports whether a player can stand on the walkable surface
// at (x, y, z): stage 2's placement rule exactly — the crouch-box clearance
// probe at the cell centre first, then the four cell corners (the Stage 2
// doc comment in clearance.go); clear at any placement = standable. A
// walkable surface that fails this has no room for a player above it (a
// level nobody can stand on).
func (a *Analysis) DiagStandable(x, y, z float64) bool {
	a.ensureBVHs()
	for _, off := range placementOffsets {
		if !a.probeHit(x+off[0], y+off[1], z) {
			return true
		}
	}
	return false
}
