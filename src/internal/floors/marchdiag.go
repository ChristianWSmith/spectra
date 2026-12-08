package floors

import "github.com/ChristianWSmith/spectra/internal/source2"

// ensureBVHs builds the mesh BVH index once. It is built lazily, on the first
// clearance probe, so a rasterization that is never probed pays nothing.
func (a *Analysis) ensureBVHs() {
	if a.bvhs != nil {
		return
	}
	a.bvhs = make([]*source2.BVH, len(a.Meshes))
	for i := range a.Meshes {
		a.bvhs[i] = source2.BuildBVH(&a.Meshes[i])
	}
}

// standable reports whether a player can stand on the walkable surface at
// (x, y, z): the crouch-box clearance probe at the lattice point first, then
// the four cell corners (placementOffsets). Clear at any placement means
// standable.
func (a *Analysis) standable(x, y, z float64) bool {
	a.ensureBVHs()
	for _, off := range placementOffsets {
		if !a.probeHit(x+off[0], y+off[1], z) {
			return true
		}
	}
	return false
}
