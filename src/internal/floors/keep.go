package floors

import (
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Keep reach. A kept cell is one whose box keepReach around its centre the
// keeper accepts. The cell's rasterization and clearance probes read only
// geometry within probeReach of its centre (the 8-unit corner offset plus the
// 16-unit box half width), and join midpoints lie within 8 units of a kept
// centre, so the geometry a kept cell can read lies within probeReach of its
// centre. Triangles and hulls are dropped only when the keeper rejects their
// bounds grown by faceReach, which covers both: a dropped face is then never
// inside a kept cell's reach.
const (
	probeReach = CellSize/2 + PlayerWidth/2
	keepReach  = CellSize/2 + PlayerWidth
	faceReach  = probeReach + keepReach
)

// cellKept reports whether the lattice cell centred at (x, y) is kept.
func (a *Analysis) cellKept(x, y float64) bool {
	if a.keep == nil {
		return true
	}
	return a.keep.Keeps(x-keepReach, y-keepReach, x+keepReach, y+keepReach)
}

// triProvenance is the input index of kept triangle tri of mesh mesh.
func (a *Analysis) triProvenance(mesh, tri int32) int32 {
	if a.triOrig == nil {
		return tri
	}
	return a.triOrig[mesh][tri]
}

// hullProvenance is the input index of kept hull h.
func (a *Analysis) hullProvenance(h int32) int32 {
	if a.hullOrig == nil {
		return h
	}
	return a.hullOrig[h]
}

// dropUnkept returns the meshes and hulls with every triangle and hull the
// keeper rejects (over its bounds grown by faceReach) removed, and the input
// index of each kept triangle and hull. Meshes keep their count and order, so
// mesh provenance is unchanged.
func dropUnkept(k Keeper, meshes []source2.Mesh, hulls []source2.Hull) ([]source2.Mesh, [][]int32, []source2.Hull, []int32) {
	outMeshes := make([]source2.Mesh, len(meshes))
	triOrig := make([][]int32, len(meshes))
	for mi := range meshes {
		m := &meshes[mi]
		out := *m
		out.Triangles = nil
		var orig []int32
		for ti, t := range m.Triangles {
			mn, mx := triangleXYBounds(m, t)
			if k.Keeps(mn[0]-faceReach, mn[1]-faceReach, mx[0]+faceReach, mx[1]+faceReach) {
				out.Triangles = append(out.Triangles, t)
				orig = append(orig, int32(ti))
			}
		}
		outMeshes[mi] = out
		triOrig[mi] = orig
	}
	var outHulls []source2.Hull
	var hullOrig []int32
	for hi := range hulls {
		h := &hulls[hi]
		if k.Keeps(float64(h.Min[0])-faceReach, float64(h.Min[1])-faceReach,
			float64(h.Max[0])+faceReach, float64(h.Max[1])+faceReach) {
			outHulls = append(outHulls, *h)
			hullOrig = append(hullOrig, int32(hi))
		}
	}
	return outMeshes, triOrig, outHulls, hullOrig
}

// triangleXYBounds is the XY bounding box of triangle t of mesh m.
func triangleXYBounds(m *source2.Mesh, t source2.Triangle) (mn, mx [2]float64) {
	v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
	mn = [2]float64{float64(min(v0[0], v1[0], v2[0])), float64(min(v0[1], v1[1], v2[1]))}
	mx = [2]float64{float64(max(v0[0], v1[0], v2[0])), float64(max(v0[1], v1[1], v2[1]))}
	return mn, mx
}
