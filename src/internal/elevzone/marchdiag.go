package elevzone

import (
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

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

// CellSurfInfo is one raw surface of a cell for the --zoneprov dump: the
// stage-1 stack entry with its floor angle (nz vs WalkableNormalZ), its
// hull-vs-mesh provenance, and whether the island cull still counts it.
type CellSurfInfo struct {
	Z       float64 `json:"z"`
	NZ      float64 `json:"normal_z"`  // face normal z (cosine of the slope angle)
	Angle   float64 `json:"angle_deg"` // degrees from horizontal: acos(nz)
	Walk    bool    `json:"walkable"`  // nz ≥ WalkableNormalZ (stage 1's rule)
	Hull    bool    `json:"hull"`      // hull (brush clip) face, not a mesh triangle
	Counted bool    `json:"counted"`   // still in the cull's counted set (reach)
}

// DiagCellSurfacesInfo is DiagCellSurfaces plus the floor angle and the
// counted flag — the raw surface stack the --zoneprov dump prints per
// covered cell (report-only, same contract as the other Diag reads).
func (a *Analysis) DiagCellSurfacesInfo(gx, gy int) ([]CellSurfInfo, bool) {
	ni, found := a.nodeAt[nodeKey{int32(gx), int32(gy)}]
	if !found {
		return nil, false
	}
	nd := &a.Nodes[ni]
	out := make([]CellSurfInfo, 0, nd.surfEnd-nd.surfStart)
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		s := &a.Surfaces[j]
		angle := 0.0
		if s.nz > 0 && s.nz <= 1 {
			angle = math.Acos(s.nz) * 180 / math.Pi
		}
		out = append(out, CellSurfInfo{
			Z: s.z, NZ: s.nz, Angle: angle,
			Walk: s.nz >= WalkableNormalZ, Hull: s.mesh < 0, Counted: s.reach,
		})
	}
	return out, true
}

// CellCluster is one level cluster of a cell at the evaluated gap: the
// member surface z's (ascending) and the cluster's quantized mean — the
// island the cull judged and stage 4 thresholds on.
type CellCluster struct {
	Z       float64   `json:"z"` // quantized mean (the threshold z)
	Members []float64 `json:"members"`
}

// DiagCellClusters re-runs the one level split (splitLevelClusters at
// DefaultGap over the cell's COUNTED surfaces) so the --zoneprov dump can
// show which surfaces chained into which island. Mirrors the cull's and
// stage 4's own rule exactly — same function, same gap, same bounds.
func (a *Analysis) DiagCellClusters(gx, gy int) ([]CellCluster, bool) {
	ni, found := a.nodeAt[nodeKey{int32(gx), int32(gy)}]
	if !found {
		return nil, false
	}
	nd := &a.Nodes[ni]
	var zs []float64
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		if a.Surfaces[j].reach {
			zs = append(zs, a.Surfaces[j].z)
		}
	}
	if len(zs) == 0 {
		return nil, true
	}
	sort.Float64s(zs)
	clusters := splitLevelClusters(zs, DefaultGap, a.zBounds)
	out := make([]CellCluster, 0, len(clusters))
	for _, cl := range clusters {
		sum := 0.0
		for _, z := range cl {
			sum += z
		}
		members := append([]float64(nil), cl...)
		out = append(out, CellCluster{Z: quantizeZ(sum / float64(len(cl))), Members: members})
	}
	return out, true
}
