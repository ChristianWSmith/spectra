package source2

import "sort"

// BVH is a bounding-volume hierarchy over one mesh's triangles, built by
// median splits on the longest axis of the triangle centroids. It answers the
// same question as Mesh.Blocked, with a ray visiting only the boxes it crosses.
type BVH struct {
	mesh  *Mesh
	nodes []bvhNode
	order []int32 // triangle indices, grouped by leaf
}

type bvhNode struct {
	lo, hi Vec3
	first  int32 // leaf: first index into order
	count  int32 // leaf: number of triangles (0 for an inner node)
	right  int32 // inner: index of the right child (the left child is the next node)
}

const bvhLeafSize = 8

// BuildBVH builds the hierarchy for m. m must not change afterwards.
func BuildBVH(m *Mesh) *BVH {
	b := &BVH{mesh: m, order: make([]int32, len(m.Triangles))}
	for i := range b.order {
		b.order[i] = int32(i)
	}
	cent := make([]Vec3, len(m.Triangles))
	for i, t := range m.Triangles {
		for k := 0; k < 3; k++ {
			cent[i][k] = (m.Vertices[t[0]][k] + m.Vertices[t[1]][k] + m.Vertices[t[2]][k]) / 3
		}
	}
	if len(m.Triangles) > 0 {
		b.build(0, len(b.order), cent)
	}
	return b
}

func (b *BVH) build(start, end int, cent []Vec3) int32 {
	idx := int32(len(b.nodes))
	b.nodes = append(b.nodes, bvhNode{})
	var lo, hi Vec3
	var clo, chi Vec3
	seen := 0 // vertices and centroids folded into the bounds so far
	for _, ti := range b.order[start:end] {
		t := b.mesh.Triangles[ti]
		for _, vi := range t {
			v := b.mesh.Vertices[vi]
			for k := 0; k < 3; k++ {
				if seen == 0 || v[k] < lo[k] {
					lo[k] = v[k]
				}
				if seen == 0 || v[k] > hi[k] {
					hi[k] = v[k]
				}
			}
			seen++
		}
	}
	seen = 0
	for _, ti := range b.order[start:end] {
		c := cent[ti]
		for k := 0; k < 3; k++ {
			if seen == 0 || c[k] < clo[k] {
				clo[k] = c[k]
			}
			if seen == 0 || c[k] > chi[k] {
				chi[k] = c[k]
			}
		}
		seen++
	}
	n := end - start
	if n <= bvhLeafSize {
		b.nodes[idx] = bvhNode{lo: lo, hi: hi, first: int32(start), count: int32(n)}
		return idx
	}
	axis := 0
	for k := 1; k < 3; k++ {
		if chi[k]-clo[k] > chi[axis]-clo[axis] {
			axis = k
		}
	}
	part := b.order[start:end]
	sort.Slice(part, func(i, j int) bool { return cent[part[i]][axis] < cent[part[j]][axis] })
	mid := start + n/2
	b.build(start, mid, cent)
	right := b.build(mid, end, cent)
	b.nodes[idx] = bvhNode{lo: lo, hi: hi, right: right}
	return idx
}

// Hit is one vertical-ray/mesh intersection: Z is the world Z of the hit
// and Tri indexes Triangles (its face normal is the caller's to read).
type Hit struct {
	Z   float64
	Tri int32
}

// VerticalHits casts the vertical segment (x, y, zTop) → (x, y, zBottom)
// and returns EVERY triangle intersection, sorted by Z descending (highest
// first). This is the traversal the elevation derivation runs — a vertical
// ray must collect all surface Zs under a point, not the boolean answer
// Blocked/BlockedBy give. It is a ray-vs-triangle test in the XY projection
// (a vertical ray's XY is constant): a triangle with no XY extent is
// skipped — it can only be grazed edge-on — and hits are open, so a ray
// exactly through a shared edge counts once on either side; callers cluster
// Zs within a tolerance instead of counting them.
func (b *BVH) VerticalHits(x, y, zTop, zBottom float64) []Hit {
	if len(b.nodes) == 0 || zTop <= zBottom {
		return nil
	}
	var hits []Hit
	stack := []int32{0}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n := &b.nodes[i]
		if x < float64(n.lo[0]) || x > float64(n.hi[0]) || y < float64(n.lo[1]) || y > float64(n.hi[1]) {
			continue
		}
		if float64(n.lo[2]) > zTop || float64(n.hi[2]) < zBottom {
			continue
		}
		if n.count > 0 {
			for _, ti := range b.order[n.first : n.first+n.count] {
				z, ok := triAtXY(b.mesh, ti, x, y)
				if !ok || z > zTop || z < zBottom {
					continue
				}
				hits = append(hits, Hit{Z: z, Tri: ti})
			}
			continue
		}
		// Left child is the next node (built first); right child is stored.
		stack = append(stack, n.right, i+1)
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Z > hits[j].Z })
	return hits
}

// triAtXY returns the world Z where the vertical line through (x, y)
// crosses triangle ti, and whether it crosses at all (barycentric inside
// the XY projection, plane not vertical).
func triAtXY(m *Mesh, ti int32, x, y float64) (float64, bool) {
	t := m.Triangles[ti]
	v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
	ax, ay := float64(v0[0]), float64(v0[1])
	bx, by := float64(v1[0])-ax, float64(v1[1])-ay
	cx, cy := float64(v2[0])-ax, float64(v2[1])-ay
	det := bx*cy - by*cx
	if det == 0 {
		return 0, false
	}
	px, py := x-ax, y-ay
	// Barycentric (u along AB, v along AC): inside when u >= 0, v >= 0,
	// u + v <= 1, with a hair of slack — a ray exactly down a shared edge
	// may then be claimed by either neighbour triangle.
	u := (px*cy - py*cx) / det
	v := (bx*py - by*px) / det
	if u < -1e-9 || v < -1e-9 || u+v > 1+1e-9 {
		return 0, false
	}
	// Plane n·(p − v0) = 0 solved for z. With b, c the XY edges and bz the
	// Z edges: n = (by·bz2 − bz1·cy, bz1·cx − bx·bz2, det).
	z0 := float64(v0[2])
	bz1, bz2 := float64(v1[2])-z0, float64(v2[2])-z0
	nx := by*bz2 - bz1*cy
	ny := bz1*cx - bx*bz2
	z := z0 - (nx*px+ny*py)/det
	return z, true
}

// Blocked reports whether any triangle of the mesh is hit by the segment.
func (b *BVH) Blocked(seg Segment) bool {
	_, ok := b.BlockedBy(seg)
	return ok
}

// BlockedBy returns the index (into Triangles) of a triangle the segment hits, if
// any. Which hit is returned when there are several is unspecified.
func (b *BVH) BlockedBy(seg Segment) (int, bool) {
	if len(b.nodes) == 0 {
		return -1, false
	}
	var stack [128]int32
	sp := 0
	stack[sp] = 0
	sp++
	for sp > 0 {
		sp--
		i := stack[sp]
		n := &b.nodes[i]
		if !segHitsBox(seg, n.lo, n.hi) {
			continue
		}
		if n.count > 0 {
			for _, ti := range b.order[n.first : n.first+n.count] {
				t := b.mesh.Triangles[ti]
				if segHitsTri(seg, b.mesh.Vertices[t[0]], b.mesh.Vertices[t[1]], b.mesh.Vertices[t[2]]) {
					return int(ti), true
				}
			}
			continue
		}
		// Left child is the next node (built first); right child is stored.
		stack[sp] = n.right
		sp++
		stack[sp] = i + 1
		sp++
	}
	return -1, false
}
