package floors

import (
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Stage 1 — candidate walkable surfaces (trimmed copy for the floors package;
// the patch flood fill, which no floor output reads, is dropped).
//
// A triangle is walkable when its face normal's z component is at least
// WalkableNormalZ (the owner-given slope bound, arccos(0.7) ≥ 45.6°).
// Walkable triangles are flood-filled into connected patches over shared
// edges (only walkable triangles are in the graph, so "both endpoints
// walkable" holds by construction). Vertices are welded by quantized
// position so a shared geometric edge matches even when two triangles
// store it as different vertex indices.
//
// Hull faces count too: a convex hull's face whose PLANE normal z ≥
// WalkableNormalZ is floor geometry exactly as a mesh triangle is — both
// meshes and hulls (brush clip) block player space AND provide floors
// where walkable (owner rule). This is what makes stairs/ramps built as
// hull brushes standable: their tread tops enter the lattice as standing
// surfaces, so a staircase has intermediate surfaces to walk up instead of
// a 50u z-transition with no floor between.
//
// The same stage rasterizes walkable surfaces onto the CellSize lattice:
// for every node whose centre lies inside a walkable triangle's XY
// projection (or a hull up-face's), the plane's z at that centre is a
// standing-surface candidate. One node may hold several surfaces (a
// catwalk over a floor) — they stay separate, sorted z descending. The
// point-in-triangle test is exact (float64 arithmetic on the float32
// vertex values): a centre exactly on a shared edge falls in both
// triangles with the same z and collapses below through SurfaceDedupe.

// walkRef identifies a walkable triangle by mesh and triangle index.
type walkRef struct{ mesh, tri int32 }

// buildWalkable rasterizes the standing surfaces onto the lattice from the
// walkable triangles (meshes) and the walkable hull up-faces.
func (a *Analysis) buildWalkable() error {
	var walk []walkRef
	for mi := range a.Meshes {
		m := &a.Meshes[mi]
		for ti := range m.Triangles {
			if walkableZ2(m, m.Triangles[ti], WalkableNormalZ) {
				walk = append(walk, walkRef{int32(mi), int32(ti)})
			}
		}
	}
	byNode := make(map[nodeKey][]surfCand)
	a.rasterizeMeshSurfaces(walk, byNode)
	a.rasterizeHullFaces(byNode)
	a.assembleNodes(byNode)
	return nil
}

// walkableZ2 reports whether triangle t is up-facing with normal
// z ≥ normalZ (compared on |n|², no square roots).
func walkableZ2(m *source2.Mesh, t source2.Triangle, normalZ float64) bool {
	v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
	e1x, e1y, e1z := float64(v1[0]-v0[0]), float64(v1[1]-v0[1]), float64(v1[2]-v0[2])
	e2x, e2y, e2z := float64(v2[0]-v0[0]), float64(v2[1]-v0[1]), float64(v2[2]-v0[2])
	cz := e1x*e2y - e1y*e2x
	if cz <= 0 {
		return false
	}
	cx := e1y*e2z - e1z*e2y
	cy := e1z*e2x - e1x*e2z
	len2 := cx*cx + cy*cy + cz*cz
	return len2 > 0 && cz*cz >= normalZ*normalZ*len2
}

type surfCand struct {
	z         float64
	nz        float64 // face normal z (the floor angle)
	mesh, tri int32
}

// rasterizeMeshSurfaces collects standing-surface candidates from the
// walkable triangles: every node centre inside a triangle's XY projection
// takes that plane's z.
func (a *Analysis) rasterizeMeshSurfaces(walk []walkRef, byNode map[nodeKey][]surfCand) {
	for _, wr := range walk {
		m := &a.Meshes[wr.mesh]
		t := m.Triangles[wr.tri]
		v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
		x0, y0, z0 := float64(v0[0]), float64(v0[1]), float64(v0[2])
		x1, y1, z1 := float64(v1[0]), float64(v1[1]), float64(v1[2])
		x2, y2, z2 := float64(v2[0]), float64(v2[1]), float64(v2[2])
		// Signed XY area of the projection: positive for an up-facing
		// triangle (z-up, counter-clockwise winding).
		area := (x1-x0)*(y2-y0) - (x2-x0)*(y1-y0)
		if area == 0 {
			a.skipped++ // degenerate projection: counted, never silent
			continue
		}
		// Face normal z (the floor angle's cosine) — the same cross
		// product walkableZ2 judged; recorded for the --zoneprov dump.
		ecx, ecy, ecz := x1-x0, y1-y0, z1-z0
		fcx, fcy, fcz := x2-x0, y2-y0, z2-z0
		ncx := ecy*fcz - ecz*fcy
		ncy := ecz*fcx - ecx*fcz
		nz := math.Abs(ecx*fcy - ecy*fcx)
		if nlen := math.Sqrt(ncx*ncx + ncy*ncy + nz*nz); nlen > 0 {
			nz /= nlen
		} else {
			nz = 0
		}
		// XY bounds → candidate node range (centre x ∈ [gx·CellSize,
		// (gx+1)·CellSize) for node gx).
		minx := math.Min(x0, math.Min(x1, x2))
		maxx := math.Max(x0, math.Max(x1, x2))
		miny := math.Min(y0, math.Min(y1, y2))
		maxy := math.Max(y0, math.Max(y1, y2))
		gx0 := int32(math.Floor(minx / CellSize))
		gx1 := int32(math.Floor(maxx / CellSize))
		gy0 := int32(math.Floor(miny / CellSize))
		gy1 := int32(math.Floor(maxy / CellSize))
		if int64(gx1-gx0+1)*int64(gy1-gy0+1) > 1<<24 {
			// A triangle spanning a quarter of the world would mean corrupt
			// input; skip rather than stall (real maps stay far below).
			// Counted: a skipped walkable face is reported, never silent.
			a.skipped++
			continue
		}
		for gy := gy0; gy <= gy1; gy++ {
			for gx := gx0; gx <= gx1; gx++ {
				cx := (float64(gx) + 0.5) * CellSize
				cy := (float64(gy) + 0.5) * CellSize
				if !a.cellKept(cx, cy) {
					continue
				}
				// Edge cross products of q against the XY projection.
				c0 := (x1-cx)*(y2-cy) - (x2-cx)*(y1-cy) // opposite p0
				c1 := (x2-cx)*(y0-cy) - (x0-cx)*(y2-cy) // opposite p1
				c2 := (x0-cx)*(y1-cy) - (x1-cx)*(y0-cy) // opposite p2
				// Inside (closed): all three share area's sign; a centre
				// exactly on an edge has c == 0 and falls in both triangles.
				if !insideSign(c0, area) || !insideSign(c1, area) || !insideSign(c2, area) {
					continue
				}
				// Barycentric z: λ_i = c_i / area, Σλ = 1.
				z := (c0*z0 + c1*z1 + c2*z2) / area
				key := nodeKey{gx, gy}
				byNode[key] = append(byNode[key], surfCand{
					z: z, nz: nz, mesh: wr.mesh, tri: a.triProvenance(wr.mesh, wr.tri),
				})
			}
		}
	}
}

// assembleNodes turns the collected candidates into a.Nodes / a.Surfaces:
// deterministic node order (gy, gx) ascending, surfaces z descending
// within a node (ties → provenance ascending), SurfaceDedupe collapsing
// coincident planes.
func (a *Analysis) assembleNodes(byNode map[nodeKey][]surfCand) {
	// Deterministic node order: (gy, gx) ascending.
	keys := make([]nodeKey, 0, len(byNode))
	for k := range byNode {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].gy != keys[j].gy {
			return keys[i].gy < keys[j].gy
		}
		return keys[i].gx < keys[j].gx
	})
	a.Nodes = make([]node, len(keys))
	a.Surfaces = make([]surface, 0, len(keys)*2)
	a.nodeAt = make(map[nodeKey]int32, len(keys))
	for i, k := range keys {
		cands := byNode[k]
		// z descending; ties → provenance ascending (fully deterministic).
		sort.Slice(cands, func(p, q int) bool {
			if cands[p].z != cands[q].z {
				return cands[p].z > cands[q].z
			}
			if cands[p].mesh != cands[q].mesh {
				return cands[p].mesh < cands[q].mesh
			}
			return cands[p].tri < cands[q].tri
		})
		start := int32(len(a.Surfaces))
		for _, c := range cands {
			if len(a.Surfaces) > int(start) {
				last := a.Surfaces[len(a.Surfaces)-1]
				if math.Abs(last.z-c.z) < SurfaceDedupe {
					continue // same plane seen through a shared edge
				}
			}
			a.Surfaces = append(a.Surfaces, surface{
				node: int32(i), z: c.z, nz: c.nz, mesh: c.mesh, tri: c.tri,
			})
		}
		a.Nodes[i] = node{
			gx: k.gx, gy: k.gy,
			x:         (float64(k.gx) + 0.5) * CellSize,
			y:         (float64(k.gy) + 0.5) * CellSize,
			surfStart: start, surfEnd: int32(len(a.Surfaces)),
		}
		a.nodeAt[k] = int32(i)
	}
}

// insideSign: c (an edge cross product) must have area's sign or be exactly
// zero (q on the edge — shared-edge centres fall inside both triangles).
func insideSign(c, area float64) bool {
	if area > 0 {
		return c >= 0
	}
	return c <= 0
}

// --- hull up-faces -----------------------------------------------------------

// faceTol is how close (world units) a hull vertex must sit to one of its
// face planes to count as that face's corner: far above float32 plane-fit
// error at map scale (~1e-3), far below any real brush feature size, so a
// corner on the face never misses and a corner on another face never joins.
const faceTol = 0.1

// ringPt is one face-corner projection (XY of an on-plane hull vertex).
type ringPt struct{ x, y float64 }

// rasterizeHullFaces adds standing-surface candidates from every convex
// hull face whose PLANE normal z ≥ WalkableNormalZ — the hull half of the
// rule "meshes and hulls both block player space AND provide floors where
// walkable". A convex polyhedron's on-plane vertices are exactly its face's
// corners, so the face is the angularly ordered ring of the hull's vertices
// within faceTol of the plane; each node centre inside the ring's XY
// projection takes the plane's z there. This is what makes a staircase
// built from hull brushes walkable: every tread top is a surface.
//
// Provenance: mesh=-1 (not a mesh reference), tri=hull index.
// (hull faces are outside the mesh patch graph — patches count only mesh
// triangles). At an equal z a hull face sorts before mesh provenance, so
// a clip hull flush with its visual mesh dedupes to the hull face.
func (a *Analysis) rasterizeHullFaces(byNode map[nodeKey][]surfCand) {
	if a.hulls == nil {
		return
	}
	for hi := range a.hulls.hulls {
		h := &a.hulls.hulls[hi]
		for pi := range h.Planes {
			p := h.Planes[pi]
			nx, ny, nz, d := float64(p[0]), float64(p[1]), float64(p[2]), float64(p[3])
			l := math.Sqrt(nx*nx + ny*ny + nz*nz)
			if l == 0 {
				a.skipped++ // degenerate plane: cannot be judged, counted rather than silent
				continue
			}
			nx, ny, nz, d = nx/l, ny/l, nz/l, d/l
			if nz < WalkableNormalZ {
				continue // not a floor face (wall, slope, ceiling)
			}
			// Corner ring: on-plane vertices in hull order.
			ring := make([]ringPt, 0, len(h.Vertices))
			for _, v := range h.Vertices {
				vx, vy, vz := float64(v[0]), float64(v[1]), float64(v[2])
				if math.Abs(nx*vx+ny*vy+nz*vz-d) <= faceTol {
					ring = append(ring, ringPt{x: vx, y: vy})
				}
			}
			if len(ring) < 3 {
				a.skipped++ // a walkable face with fewer than three corners: counted, never silent
				continue
			}
			orderRing(ring)
			a.rasterizeRing(ring, nx, ny, nz, d, a.hullProvenance(int32(hi)), byNode)
		}
	}
}

// orderRing sorts a convex face's corner projections angularly around
// their centroid — the XY projection of a face with normal z ≥ 0.7 is
// convex and non-degenerate, so the angular order is the boundary order.
// Ties (collinear angles) break by radius: a total, deterministic order
// for identical input.
func orderRing(ring []ringPt) {
	cx, cy := 0.0, 0.0
	for _, p := range ring {
		cx += p.x
		cy += p.y
	}
	cx /= float64(len(ring))
	cy /= float64(len(ring))
	sort.SliceStable(ring, func(i, j int) bool {
		ai := math.Atan2(ring[i].y-cy, ring[i].x-cx)
		aj := math.Atan2(ring[j].y-cy, ring[j].x-cx)
		if ai != aj {
			return ai < aj
		}
		di := (ring[i].x-cx)*(ring[i].x-cx) + (ring[i].y-cy)*(ring[i].y-cy)
		dj := (ring[j].x-cx)*(ring[j].x-cx) + (ring[j].y-cy)*(ring[j].y-cy)
		return di < dj
	})
}

// rasterizeRing fills byNode with the plane's z at every node centre
// inside the ordered ring (closed convex point-in-polygon, same sign rule
// as the triangle test). A ring it cannot rasterize — zero projected area
// or a corrupt-scale span — is counted (Analysis.skipped → Stats.Skipped),
// never dropped silently.
func (a *Analysis) rasterizeRing(ring []ringPt, nx, ny, nz, d float64, hull int32, byNode map[nodeKey][]surfCand) {
	// Signed XY area (shoelace) fixes the ring's orientation.
	area2 := 0.0
	minx, maxx := ring[0].x, ring[0].x
	miny, maxy := ring[0].y, ring[0].y
	for i := range ring {
		p, q := ring[i], ring[(i+1)%len(ring)]
		area2 += p.x*q.y - q.x*p.y
		if p.x < minx {
			minx = p.x
		}
		if p.x > maxx {
			maxx = p.x
		}
		if p.y < miny {
			miny = p.y
		}
		if p.y > maxy {
			maxy = p.y
		}
	}
	if area2 == 0 {
		a.skipped++ // degenerate ring (zero projected area): counted, never silent
		return
	}
	gx0 := int32(math.Floor(minx / CellSize))
	gx1 := int32(math.Floor(maxx / CellSize))
	gy0 := int32(math.Floor(miny / CellSize))
	gy1 := int32(math.Floor(maxy / CellSize))
	if int64(gx1-gx0+1)*int64(gy1-gy0+1) > 1<<24 {
		// Corrupt-scale face; skip rather than stall (real maps stay far
		// below). Counted: a skipped walkable face is reported, never silent.
		a.skipped++
		return
	}
	n := len(ring)
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			cx := (float64(gx) + 0.5) * CellSize
			cy := (float64(gy) + 0.5) * CellSize
			if !a.cellKept(cx, cy) {
				continue
			}
			inside := true
			for i := 0; i < n && inside; i++ {
				p, q := ring[i], ring[(i+1)%n]
				c := (q.x-p.x)*(cy-p.y) - (q.y-p.y)*(cx-p.x)
				if area2 > 0 {
					inside = c >= 0
				} else {
					inside = c <= 0
				}
			}
			if !inside {
				continue
			}
			z := (d - nx*cx - ny*cy) / nz
			byNode[nodeKey{gx, gy}] = append(byNode[nodeKey{gx, gy}], surfCand{
				z: z, nz: nz, mesh: -1, tri: hull,
			})
		}
	}
}
