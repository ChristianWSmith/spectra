package elevzone

import (
	"fmt"
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Stage 2 — occupancy (geometric clearance).
//
// Per lattice node per surface beneath it, the crouch box
// PlayerWidth × PlayerWidth × CrouchHeight standing on that surface is
// tested against BOTH geometry kinds: the triangle meshes (through their
// BVHs) and the convex hulls (brush clip geometry — hulls block player
// space too, assumption A2). The probe's bottom sits at z+StepHeight: the
// step band below is reserved standing space (a walkable slope's rise
// within half a player width is ≈15.7u < 18u, a stair riser is ≤ 18u — see
// StepHeight), so ground geometry never reads as obstruction while a wall,
// ledge or ceiling above the band still blocks. Occupied = walkable floor
// AND free probe. Occupancy is geometric only — reachability is Stage 3.
//
// PLACEMENTS: a lattice node is a 16u cell, and a player may stand at any
// point of it — the standing point is not pinned to the cell centre. The
// probe therefore tries the centre first, then the four cell corners
// (±CellSize/2 offsets), and the surface is occupied if ANY placement
// fits. The Evidence (Phase-2 iteration, nuke): a large share of
// clearance-rejected surfaces sit within one cell of a reachable surface
// at the same level — thin geometry (railing bars, frame edges, pipe
// runs) clipping the CENTRED 32×32 box by a few units while a placement
// shifted within the same cell fits beside it. Allowing the shift is the
// generic resolution of that artifact: no map parameters, one fixed
// placement set, and a box that fits somewhere in the cell is a real
// standing spot (the same "floor extent is not re-tested" simplification
// the centred probe already relies on). Order is fixed (centre first), so
// the result stays deterministic; the shift never moves the standing
// point outside its own cell.

// hullCell is the hull AABB hash cell (world units): small enough that a
// probe touches only a handful of hulls' cells, and a hull bigger than
// hullCellSpan cells is checked globally instead (never skipped).
const (
	hullCell     = 64
	hullCellSpan = 1024
	// contactShrink mirrors source2's box-contact epsilon: the probe is
	// shrunk by this on every side so resting contact (floor under the box,
	// wall flush with a side) never reads as blocked.
	contactShrink = 0.01
	// edgeTol is how close (world units, plane-normalized) a vertex-pair
	// midpoint must sit to two hull planes at once to count as one of the
	// hull's edges — edges carry the SAT cross-product axes.
	edgeTol = 0.01
)

// hullIndex is the spatial index + derived edge set of one map's hulls.
type hullIndex struct {
	hulls []source2.Hull
	// edges[i] holds hull i's edge directions (unit), derived once from
	// vertex pairs that lie on ≥2 planes. Empty = derivation was skipped
	// (no vertex blob); such hulls fall back to conservative AABB overlap.
	edges [][][3]float64
	cell  map[int64][]int32
	big   []int32
}

func buildHullIndex(hulls []source2.Hull) *hullIndex {
	hx := &hullIndex{hulls: hulls, cell: make(map[int64][]int32)}
	for i, h := range hulls {
		hx.edges = append(hx.edges, deriveEdges(h))
		cx0 := int64(math.Floor(float64(h.Min[0]) / hullCell))
		cx1 := int64(math.Floor(float64(h.Max[0]) / hullCell))
		cy0 := int64(math.Floor(float64(h.Min[1]) / hullCell))
		cy1 := int64(math.Floor(float64(h.Max[1]) / hullCell))
		if (cx1-cx0+1)*(cy1-cy0+1) > hullCellSpan {
			hx.big = append(hx.big, int32(i))
			continue
		}
		for cy := cy0; cy <= cy1; cy++ {
			for cx := cx0; cx <= cx1; cx++ {
				k := cx*1_000_000_007 + cy
				hx.cell[k] = append(hx.cell[k], int32(i))
			}
		}
	}
	// Deterministic per-cell order (map iteration never feeds output order).
	for _, v := range hx.cell {
		sort.Slice(v, func(p, q int) bool { return v[p] < v[q] })
	}
	return hx
}

// deriveEdges returns the hull's edge directions: a vertex-pair midpoint
// lying (within edgeTol) on the boundary of ≥2 planes spans an edge of a
// convex polyhedron. Conservative when vertices are absent: nil.
func deriveEdges(h source2.Hull) [][3]float64 {
	if len(h.Vertices) < 2 || len(h.Planes) < 3 {
		return nil
	}
	// Normalize the planes once (n·p ≤ d is the inside test).
	pl := make([][4]float64, len(h.Planes))
	for i, p := range h.Planes {
		n := math.Sqrt(float64(p[0])*float64(p[0]) + float64(p[1])*float64(p[1]) + float64(p[2])*float64(p[2]))
		if n == 0 {
			return nil
		}
		pl[i] = [4]float64{float64(p[0]) / n, float64(p[1]) / n, float64(p[2]) / n, float64(p[3]) / n}
	}
	var out [][3]float64
	n := len(h.Vertices)
	for i := 0; i < n; i++ {
		vi := h.Vertices[i]
		for j := i + 1; j < n; j++ {
			vj := h.Vertices[j]
			mx := (float64(vi[0]) + float64(vj[0])) / 2
			my := (float64(vi[1]) + float64(vj[1])) / 2
			mz := (float64(vi[2]) + float64(vj[2])) / 2
			on := 0
			for k := 0; k < len(pl) && on < 2; k++ {
				d := pl[k][0]*mx + pl[k][1]*my + pl[k][2]*mz - pl[k][3]
				if math.Abs(d) <= edgeTol {
					on++
				}
			}
			if on >= 2 {
				ex, ey, ez := float64(vj[0]-vi[0]), float64(vj[1]-vi[1]), float64(vj[2]-vi[2])
				if l := math.Sqrt(ex*ex + ey*ey + ez*ez); l > 0 {
					out = append(out, [3]float64{ex / l, ey / l, ez / l})
				}
			}
		}
	}
	return out
}

// boxHitsHull: does the (already contact-shrunk) box overlap the hull's
// interior? Separating-axis test over the hull's face planes, the box's
// face normals, and the hull-edge × box-axis cross products. Hulls without
// a vertex blob fall back to conservative AABB overlap (over-blocking,
// reported — never under-blocking).
func boxHitsHull(mn, mx [3]float64, h *source2.Hull, edges [][3]float64) bool {
	// Project the hull's vertices (or bounds) once for the box-axis and
	// cross-product tests.
	cx := (mn[0] + mx[0]) / 2
	cy := (mn[1] + mx[1]) / 2
	cz := (mn[2] + mx[2]) / 2
	hx := (mx[0] - mn[0]) / 2
	hy := (mx[1] - mn[1]) / 2
	hz := (mx[2] - mn[2]) / 2
	// 1. Hull face-plane axes: separate if the box is fully outside any plane.
	for _, p := range h.Planes {
		nx, ny, nz, d := float64(p[0]), float64(p[1]), float64(p[2]), float64(p[3])
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if l == 0 {
			continue
		}
		nx, ny, nz, d = nx/l, ny/l, nz/l, d/l
		r := hx*math.Abs(nx) + hy*math.Abs(ny) + hz*math.Abs(nz)
		if nx*cx+ny*cy+nz*cz-d > r {
			return false
		}
	}
	// 2. Box face axes vs hull vertices (or bounds when vertices are absent).
	if len(h.Vertices) == 0 {
		// Conservative AABB overlap already checked by the caller's bucket;
		// verify properly here from bounds.
		if float64(h.Min[0]) > mx[0] || float64(h.Max[0]) < mn[0] ||
			float64(h.Min[1]) > mx[1] || float64(h.Max[1]) < mn[1] ||
			float64(h.Min[2]) > mx[2] || float64(h.Max[2]) < mn[2] {
			return false
		}
		return true // conservative: no axes to refine with
	}
	for axis := 0; axis < 3; axis++ {
		lo, hi := float64(h.Vertices[0][axis]), float64(h.Vertices[0][axis])
		for _, v := range h.Vertices[1:] {
			fv := float64(v[axis])
			if fv < lo {
				lo = fv
			}
			if fv > hi {
				hi = fv
			}
		}
		if hi < mn[axis] || lo > mx[axis] {
			return false
		}
	}
	// 3. Hull-edge × box-axis cross-product axes.
	boxAxes := [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	for _, e := range edges {
		for _, u := range boxAxes {
			ax := [3]float64{e[1]*u[2] - e[2]*u[1], e[2]*u[0] - e[0]*u[2], e[0]*u[1] - e[1]*u[0]}
			l := math.Sqrt(ax[0]*ax[0] + ax[1]*ax[1] + ax[2]*ax[2])
			if l == 0 {
				continue
			}
			r := hx*math.Abs(ax[0]) + hy*math.Abs(ax[1]) + hz*math.Abs(ax[2])
			// Box centre projected onto the axis:
			pc := ax[0]*cx + ax[1]*cy + ax[2]*cz
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, v := range h.Vertices {
				proj := ax[0]*float64(v[0]) + ax[1]*float64(v[1]) + ax[2]*float64(v[2])
				if proj < lo {
					lo = proj
				}
				if proj > hi {
					hi = proj
				}
			}
			if lo-pc > r || hi-pc < -r {
				return false
			}
		}
	}
	return true
}

// probeBox is the clearance box above a standing point: XY centred on the
// point, z ∈ [z+StepHeight, z+CrouchHeight] (the step band below is
// standing space — see the Stage 2 doc comment).
func probeBox(x, y, z float64, p Params) (mn, mx [3]float64) {
	return [3]float64{x - p.PlayerWidth/2, y - p.PlayerWidth/2, z + p.StepHeight},
		[3]float64{x + p.PlayerWidth/2, y + p.PlayerWidth/2, z + p.CrouchHeight}
}

// probeHit reports whether the clearance box above (x, y, z) intersects any
// mesh triangle or hull (contact excluded — source2 shrinks the probe by
// boxContactEps before its overlap tests).
func (a *Analysis) probeHit(x, y, z float64) bool {
	return a.probeRange(x, y, z+a.p.StepHeight, z+a.p.CrouchHeight)
}

// probeRange is the XY-centred box from bottom to top tested against all
// geometry. An empty range (top ≤ bottom) is clear.
func (a *Analysis) probeRange(x, y, bottom, top float64) bool {
	a.Probes++
	if top <= bottom {
		return false
	}
	mn := [3]float64{x - PlayerWidth/2, y - PlayerWidth/2, bottom}
	mx := [3]float64{x + PlayerWidth/2, y + PlayerWidth/2, top}
	// Meshes, in index order (deterministic reason reporting).
	for i := range a.bvhs {
		b := a.bvhs[i]
		if b == nil {
			continue
		}
		mbMin := a.Meshes[i].Min
		mbMax := a.Meshes[i].Max
		if float64(mbMin[0]) >= mx[0] || float64(mbMax[0]) <= mn[0] ||
			float64(mbMin[1]) >= mx[1] || float64(mbMax[1]) <= mn[1] ||
			float64(mbMin[2]) >= mx[2] || float64(mbMax[2]) <= mn[2] {
			continue
		}
		if b.BoxHits(source2.Vec3{float32(mn[0]), float32(mn[1]), float32(mn[2])},
			source2.Vec3{float32(mx[0]), float32(mx[1]), float32(mx[2])}) {
			return true
		}
	}
	return a.hullHit(mn, mx)
}

// hullHit: the hull-hash lookup + per-hull overlap for the probe box.
func (a *Analysis) hullHit(mn, mx [3]float64) bool {
	hx := a.hulls
	if hx == nil {
		return false
	}
	// Contact shrink (source2's boxContactEps, mirrored here): resting on
	// or flush against a hull must not read as a hit.
	mn = [3]float64{mn[0] + contactShrink, mn[1] + contactShrink, mn[2] + contactShrink}
	mx = [3]float64{mx[0] - contactShrink, mx[1] - contactShrink, mx[2] - contactShrink}
	if mn[0] >= mx[0] || mn[1] >= mx[1] || mn[2] >= mx[2] {
		return false
	}
	cx0 := int64(math.Floor(mn[0] / hullCell))
	cx1 := int64(math.Floor(mx[0] / hullCell))
	cy0 := int64(math.Floor(mn[1] / hullCell))
	cy1 := int64(math.Floor(mx[1] / hullCell))
	// A probe spans at most a few 64u cells; dedupe in a stack buffer
	// (no per-call allocation — this runs millions of times).
	var seen [12]int32
	seenN := 0
	test := func(i int32) bool {
		for k := 0; k < seenN; k++ {
			if seen[k] == i {
				return false
			}
		}
		if seenN < len(seen) {
			seen[seenN] = i
			seenN++
		}
		h := &hx.hulls[i]
		// AABB reject first (the bucket may over-list on cell bounds).
		if float64(h.Min[0]) >= mx[0] || float64(h.Max[0]) <= mn[0] ||
			float64(h.Min[1]) >= mx[1] || float64(h.Max[1]) <= mn[1] ||
			float64(h.Min[2]) >= mx[2] || float64(h.Max[2]) <= mn[2] {
			return false
		}
		return boxHitsHull(mn, mx, h, hx.edges[i])
	}
	for cy := cy0; cy <= cy1; cy++ {
		for cx := cx0; cx <= cx1; cx++ {
			for _, i := range hx.cell[cx*1_000_000_007+cy] {
				if test(i) {
					return true
				}
			}
		}
	}
	for _, i := range hx.big {
		if test(i) {
			return true
		}
	}
	return false
}

// probeReason is probeHit plus WHY it blocked ("" = clear): which geometry
// kind first reports the hit — meshes in index order, then hulls.
func (a *Analysis) probeReason(x, y, z float64) string {
	a.OccProbes++
	mn, mx := probeBox(x, y, z, a.p)
	for i := range a.bvhs {
		b := a.bvhs[i]
		if b == nil {
			continue
		}
		if b.BoxHits(source2.Vec3{float32(mn[0]), float32(mn[1]), float32(mn[2])},
			source2.Vec3{float32(mx[0]), float32(mx[1]), float32(mx[2])}) {
			return fmt.Sprintf("%s:%d", ReasonMesh, i)
		}
	}
	if a.hullHit(mn, mx) {
		return ReasonHull
	}
	return ""
}

// buildOccupancy runs Stage 2 over every surface (centre placement first,
// then the cell corners — see the Stage 2 doc comment).
func (a *Analysis) buildOccupancy() error {
	a.bvhs = make([]*source2.BVH, len(a.Meshes))
	for i := range a.Meshes {
		a.bvhs[i] = source2.BuildBVH(&a.Meshes[i])
	}
	for i := range a.Surfaces {
		s := &a.Surfaces[i]
		nd := a.Nodes[s.node]
		s.occ = false
		s.reason = ""
		for p, off := range placementOffsets {
			r := a.probeReason(nd.x+off[0], nd.y+off[1], s.z)
			if r == "" {
				s.occ = true
				if p > 0 {
					a.OccShifted++ // occupied only thanks to a corner placement
				}
				break
			}
			if p == 0 {
				s.reason = r // the centred probe's reason (still rejected at the end)
			}
		}
	}
	return nil
}

// placementOffsets are the standing-point candidates inside one cell, in
// probe order: the node centre (the historical placement), then the four
// corners. CellSize/2 keeps every placement inside the cell it belongs to.
var placementOffsets = [][2]float64{
	{0, 0}, // checked by the caller first; kept for a uniform list
	{-CellSize / 2, -CellSize / 2},
	{-CellSize / 2, CellSize / 2},
	{CellSize / 2, -CellSize / 2},
	{CellSize / 2, CellSize / 2},
}

// buildHullSpaceCheck validates assumption A2: every hull AABB must overlap
// the mesh union's bounds (hulls living elsewhere would mean the two spaces
// differ — reported, never silently transformed).
func (a *Analysis) buildHullSpaceCheck() {
	var mb [6]float64
	first := true
	for _, m := range a.Meshes {
		for k := 0; k < 3; k++ {
			if first || float64(m.Min[k]) < mb[k] {
				mb[k] = float64(m.Min[k])
			}
			if first || float64(m.Max[k]) > mb[k+3] {
				mb[k+3] = float64(m.Max[k])
			}
		}
		first = false
	}
	c := HullSpaceCheck{MeshBounds: mb}
	for i, h := range a.hulls.hulls {
		c.Hulls++
		out := float64(h.Max[0]) < mb[0] || float64(h.Min[0]) > mb[3] ||
			float64(h.Max[1]) < mb[1] || float64(h.Min[1]) > mb[4] ||
			float64(h.Max[2]) < mb[2] || float64(h.Min[2]) > mb[5]
		if out {
			c.Outside++
			if len(c.OutsideSamples) < 5 {
				c.OutsideSamples = append(c.OutsideSamples, fmt.Sprintf(
					"hull %d bounds [%.0f %.0f %.0f]..[%.0f %.0f %.0f]",
					i, h.Min[0], h.Min[1], h.Min[2], h.Max[0], h.Max[1], h.Max[2]))
			}
		}
	}
	a.HullSpace = c
}
