package elevzone

import (
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Stage 1 — candidate walkable surfaces.
//
// A triangle is walkable when its face normal's z component is at least
// WalkableNormalZ (the owner-given slope bound, arccos(0.7) ≈ 45.6°).
// Walkable triangles are flood-filled into connected patches over shared
// edges (only walkable triangles are in the graph, so "both endpoints
// walkable" holds by construction). Vertices are welded by quantized
// position so a shared geometric edge matches even when two triangles
// store it as different vertex indices.
//
// The same stage rasterizes walkable triangles onto the CellSize lattice:
// for every node whose centre lies inside a walkable triangle's XY
// projection, the plane's z at that centre is a standing-surface candidate.
// One node may hold several surfaces (a catwalk over a floor) — they stay
// separate, sorted z descending. The point-in-triangle test is exact
// (float64 arithmetic on the float32 vertex values): a centre exactly on a
// shared edge falls in both triangles with the same z and collapses below
// through SurfaceDedupe.

// weldGrid quantizes vertex coordinates so coincident-but-differently-
// written float positions weld into one key. 1/1024 unit is far below any
// real geometry separation and far above float32 noise at map scale.
const weldGrid = 1024.0

type vkey struct{ x, y, z int64 }

type edgeKey struct{ a, b vkey }

// walkRef identifies a walkable triangle by mesh and triangle index.
type walkRef struct{ mesh, tri int32 }

// buildWalkable computes Walkable + Patches and rasterizes standing
// surfaces onto the lattice (both derive from the same walkable set).
func (a *Analysis) buildWalkable() error {
	// Union-find over walkable triangle ids (global counter across meshes).
	var uf []int32
	find := func(x int32) int32 {
		for uf[x] != x {
			uf[x] = uf[uf[x]]
			x = uf[x]
		}
		return x
	}
	union := func(x, y int32) {
		rx, ry := find(x), find(y)
		if rx != ry {
			if rx < ry { // deterministic: smaller root wins
				uf[ry] = rx
			} else {
				uf[rx] = ry
			}
		}
	}
	// Pass 1: collect walkable triangles (normal z ≥ WalkableNormalZ).
	var walk []walkRef
	for mi := range a.Meshes {
		m := &a.Meshes[mi]
		for ti := range m.Triangles {
			if walkableZ2(m, m.Triangles[ti]) {
				uf = append(uf, int32(len(walk)))
				walk = append(walk, walkRef{int32(mi), int32(ti)})
			}
		}
	}
	// Pass 2: shared-edge flood fill. edge → the first walkable triangle
	// that used it; a second triangle seeing the same edge unions with it.
	edgeOwner := make(map[edgeKey]int32, len(walk)*2)
	for id, wr := range walk {
		m := &a.Meshes[wr.mesh]
		t := m.Triangles[wr.tri]
		k := [3]vkey{weld(m.Vertices[t[0]]), weld(m.Vertices[t[1]]), weld(m.Vertices[t[2]])}
		for e := 0; e < 3; e++ {
			p, q := k[e], k[(e+1)%3]
			ek := edgeKey{p, q} // canonical (sorted) orientation
			if ek.a.x > q.x || (ek.a.x == q.x && (ek.a.y > q.y || (ek.a.y == q.y && ek.a.z > q.z))) {
				ek = edgeKey{q, p}
			}
			if prev, ok := edgeOwner[ek]; ok {
				union(prev, int32(id))
			} else {
				edgeOwner[ek] = int32(id)
			}
		}
	}
	// Flatten union-find into dense patch ids, deterministic (mesh,tri) order.
	patchOf := make(map[int32]int32)
	a.Walkable = make([]WalkTri, len(walk))
	for id := range walk {
		r := find(int32(id))
		pid, ok := patchOf[r]
		if !ok {
			pid = int32(len(patchOf))
			patchOf[r] = pid
		}
		a.Walkable[id] = WalkTri{Mesh: walk[id].mesh, Tri: walk[id].tri, Patch: pid}
	}
	a.Patches = int32(len(patchOf))
	a.rasterizeSurfaces(walk)
	return nil
}

// walkableZ2 reports whether triangle t is up-facing with normal
// z ≥ WalkableNormalZ (compared on |n|², no square roots).
func walkableZ2(m *source2.Mesh, t source2.Triangle) bool {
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
	return len2 > 0 && cz*cz >= WalkableNormalZ*WalkableNormalZ*len2
}

func weld(v source2.Vec3) vkey {
	return vkey{
		x: int64(math.Round(float64(v[0]) * weldGrid)),
		y: int64(math.Round(float64(v[1]) * weldGrid)),
		z: int64(math.Round(float64(v[2]) * weldGrid)),
	}
}

type surfCand struct {
	z                float64
	patch, mesh, tri int32
}

// rasterizeSurfaces fills a.Nodes / a.Surfaces from the walkable triangles:
// every node centre inside a triangle's XY projection takes that plane's z.
func (a *Analysis) rasterizeSurfaces(walk []walkRef) {
	byNode := make(map[nodeKey][]surfCand)
	for id, wr := range walk {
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
			continue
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
			continue
		}
		for gy := gy0; gy <= gy1; gy++ {
			for gx := gx0; gx <= gx1; gx++ {
				cx := (float64(gx) + 0.5) * CellSize
				cy := (float64(gy) + 0.5) * CellSize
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
					z: z, patch: a.Walkable[id].Patch, mesh: wr.mesh, tri: wr.tri,
				})
			}
		}
	}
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
				node: int32(i), z: c.z, patch: c.patch, mesh: c.mesh, tri: c.tri,
				seed: -1, parent: -1, depth: -1,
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
