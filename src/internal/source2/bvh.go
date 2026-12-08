package source2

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

// bvhLeafSize is the most triangles a leaf holds. Smaller leaves prune the
// probe boxes sooner: on the floor build's probe-bound maps, 2 is ~12% faster
// than 8, and 1 gains nothing more while doubling the node count.
const bvhLeafSize = 2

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
	// Median split: the left half gets the n/2 smallest centroids (ties may go
	// either way), which is all the tree needs and costs O(n) per level.
	selectNth(part, n/2, func(ti int32) float32 { return cent[ti][axis] })
	mid := start + n/2
	b.build(start, mid, cent)
	right := b.build(mid, end, cent)
	b.nodes[idx] = bvhNode{lo: lo, hi: hi, right: right}
	return idx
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

// boxContactEps shrinks a probe box before a triangle/hull overlap test, in
// world units. It exists so that RESTING CONTACT does not read as a hit: a
// floor plane touching a probe's bottom face, or a wall flush with a probe's
// side, is geometric contact, not obstruction. Source coordinates are float32
// (~1e-3 ulp at ±10000), so 0.01 sits well above representation noise while
// staying far below any gameplay-relevant thickness (1 unit = 1/16 grid).
const boxContactEps = 0.01

// BoxHits reports whether any triangle of the mesh overlaps the INTERIOR of
// the given box: a positive-volume intersection. Contact (a triangle lying on
// a box face, or flush against it) is not a hit — the box is shrunk by
// boxContactEps on every side first, which is what makes "stand on the floor"
// and "stand flush against a wall" clearance tests possible.
func (b *BVH) BoxHits(mn, mx Vec3) bool {
	if len(b.nodes) == 0 {
		return false
	}
	smn := Vec3{mn[0] + boxContactEps, mn[1] + boxContactEps, mn[2] + boxContactEps}
	smx := Vec3{mx[0] - boxContactEps, mx[1] - boxContactEps, mx[2] - boxContactEps}
	if smn[0] >= smx[0] || smn[1] >= smx[1] || smn[2] >= smx[2] {
		return false
	}
	var stack [128]int32
	sp := 0
	stack[sp] = 0
	sp++
	for sp > 0 {
		sp--
		i := stack[sp]
		n := &b.nodes[i]
		if n.lo[0] >= smx[0] || n.hi[0] <= smn[0] ||
			n.lo[1] >= smx[1] || n.hi[1] <= smn[1] ||
			n.lo[2] >= smx[2] || n.hi[2] <= smn[2] {
			continue
		}
		if n.count > 0 {
			for _, ti := range b.order[n.first : n.first+n.count] {
				t := b.mesh.Triangles[ti]
				if triBoxOverlap(b.mesh.Vertices[t[0]], b.mesh.Vertices[t[1]], b.mesh.Vertices[t[2]], smn, smx) {
					return true
				}
			}
			continue
		}
		stack[sp] = n.right
		sp++
		stack[sp] = i + 1
		sp++
	}
	return false
}

// triBoxOverlap is the triangle/AABB separating-axis test: disjoint iff the
// triangle and box are separated on the box's 3 face normals, the triangle
// normal, or any of the 9 edge×axis cross products. Coordinates are the
// already-shrunk probe box (contact tolerance handled by the caller).
func triBoxOverlap(v0, v1, v2, mn, mx Vec3) bool {
	cx := (mn[0] + mx[0]) / 2
	cy := (mn[1] + mx[1]) / 2
	cz := (mn[2] + mx[2]) / 2
	hx := (mx[0] - mn[0]) / 2
	hy := (mx[1] - mn[1]) / 2
	hz := (mx[2] - mn[2]) / 2
	var p [3][3]float32
	for i, v := range [3]Vec3{v0, v1, v2} {
		p[i] = [3]float32{v[0] - cx, v[1] - cy, v[2] - cz}
	}
	// Box face axes: the triangle's AABB must overlap the box's.
	var triMin, triMax [3]float32
	for i := 0; i < 3; i++ {
		triMin[i] = p[0][i]
		triMax[i] = p[0][i]
		for k := 1; k < 3; k++ {
			if p[k][i] < triMin[i] {
				triMin[i] = p[k][i]
			}
			if p[k][i] > triMax[i] {
				triMax[i] = p[k][i]
			}
		}
	}
	half := [3]float32{hx, hy, hz}
	// Touching is contact, not overlap (see BoxHits): every separating test
	// is strict, so the leaf test agrees with the node bounds BoxHits prunes by.
	for i := 0; i < 3; i++ {
		if triMin[i] >= half[i] || triMax[i] <= -half[i] {
			return false
		}
	}
	// Triangle normal (plane) axis.
	e1 := [3]float32{p[1][0] - p[0][0], p[1][1] - p[0][1], p[1][2] - p[0][2]}
	e2 := [3]float32{p[2][0] - p[0][0], p[2][1] - p[0][1], p[2][2] - p[0][2]}
	n := [3]float32{
		e1[1]*e2[2] - e1[2]*e2[1],
		e1[2]*e2[0] - e1[0]*e2[2],
		e1[0]*e2[1] - e1[1]*e2[0],
	}
	d := n[0]*p[0][0] + n[1]*p[0][1] + n[2]*p[0][2]
	r := hx*abs32(n[0]) + hy*abs32(n[1]) + hz*abs32(n[2])
	if n != ([3]float32{}) && (d >= r || d <= -r) {
		return false
	}
	// The 9 edge × box-axis cross-product axes.
	edges := [2][3]float32{e1, e2}
	for _, e := range edges {
		for axis := 0; axis < 3; axis++ {
			var a [3]float32
			// a = e × unit(axis)
			switch axis {
			case 0:
				a = [3]float32{0, -e[2], e[1]}
			case 1:
				a = [3]float32{e[2], 0, -e[0]}
			case 2:
				a = [3]float32{-e[1], e[0], 0}
			}
			proj := p[0][0]*a[0] + p[0][1]*a[1] + p[0][2]*a[2]
			minp, maxp := proj, proj
			for k := 1; k < 3; k++ {
				proj = p[k][0]*a[0] + p[k][1]*a[1] + p[k][2]*a[2]
				if proj < minp {
					minp = proj
				}
				if proj > maxp {
					maxp = proj
				}
			}
			rr := hx*abs32(a[0]) + hy*abs32(a[1]) + hz*abs32(a[2])
			if a != ([3]float32{}) && (minp >= rr || maxp <= -rr) {
				return false
			}
		}
	}
	return true
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// selectNth reorders part so that part[k] holds the element a full sort by key
// would put there, with every element before it no larger and every element
// after it no smaller (quickselect). The pivot is the median of the first,
// middle and last keys, so the choice is deterministic. Equal keys are
// grouped by a three-way partition, so runs of equal centroids (common on
// axis-aligned brushes) are settled in one pass instead of recursing on them.
func selectNth(part []int32, k int, key func(int32) float32) {
	lo, hi := 0, len(part)-1
	for lo < hi {
		pv := median3(key(part[lo]), key(part[lo+(hi-lo)/2]), key(part[hi]))
		lt, i, gt := lo, lo, hi
		for i <= gt {
			switch v := key(part[i]); {
			case v < pv:
				part[lt], part[i] = part[i], part[lt]
				lt++
				i++
			case v > pv:
				part[i], part[gt] = part[gt], part[i]
				gt--
			default:
				i++
			}
		}
		// part[lo:lt] < pv, part[lt:gt+1] == pv, part[gt+1:hi+1] > pv.
		switch {
		case k < lt:
			hi = lt - 1
		case k > gt:
			lo = gt + 1
		default:
			return
		}
	}
}

// median3 returns the median of three keys.
func median3(a, b, c float32) float32 {
	if a > b {
		a, b = b, a
	}
	if b > c {
		b = c
	}
	if a > b {
		return a
	}
	return b
}
