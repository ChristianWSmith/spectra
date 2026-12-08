package source2

import (
	"math/rand"
	"sort"
	"testing"
)

// TestBVHMatchesBrute checks the hierarchy against a scan of every triangle, on
// random triangles and random segments.
func TestBVHMatchesBrute(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	r := func() float32 { return float32(rng.Float64()*2000 - 1000) }
	m := &Mesh{}
	for i := 0; i < 600; i++ {
		base := int32(len(m.Vertices))
		cx, cy, cz := r(), r(), r()*0.2
		for k := 0; k < 3; k++ {
			m.Vertices = append(m.Vertices, Vec3{cx + float32(rng.Float64()*120-60), cy + float32(rng.Float64()*120-60), cz + float32(rng.Float64()*120-60)})
		}
		m.Triangles = append(m.Triangles, Triangle{base, base + 1, base + 2})
	}
	b := BuildBVH(m)
	mismatch, hits := 0, 0
	for i := 0; i < 4000; i++ {
		seg := Segment{A: Vec3{r(), r(), r() * 0.2}, B: Vec3{r(), r(), r() * 0.2}}
		brute := bruteBlocked(m, seg)
		tree := b.Blocked(seg)
		if brute {
			hits++
		}
		if brute != tree {
			mismatch++
		}
	}
	if mismatch != 0 {
		t.Fatalf("BVH disagrees with brute force on %d of 4000 segments", mismatch)
	}
	if hits < 100 {
		t.Fatalf("test too weak: only %d segments hit", hits)
	}
}

// bruteBlocked is the reference answer: does any triangle of m block seg.
func bruteBlocked(m *Mesh, seg Segment) bool {
	for _, t := range m.Triangles {
		if segHitsTri(seg, m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]) {
			return true
		}
	}
	return false
}

// A triangle lying exactly on a box face is contact, not a hit, whatever the
// tree shape: BoxHits must agree with the leaf test for the same mesh however
// the triangles are grouped.
func TestBoxHitsContactIsNotAHitInAnyTreeShape(t *testing.T) {
	m := &Mesh{}
	// Filler triangles far from the box force several tree levels.
	for i := 0; i < 40; i++ {
		x := float32(100 + 3*i)
		base := int32(len(m.Vertices))
		m.Vertices = append(m.Vertices, Vec3{x, 0, 0}, Vec3{x + 1, 0, 0}, Vec3{x, 1, 1})
		m.Triangles = append(m.Triangles, Triangle{base, base + 1, base + 2})
	}
	// The contact triangle sits on the box's +X face (x = 10 - boxContactEps
	// after the shrink, so its minimum x equals the shrunk maximum).
	base := int32(len(m.Vertices))
	m.Vertices = append(m.Vertices, Vec3{9.99, 0, 0}, Vec3{9.99, 5, 0}, Vec3{9.99, 0, 5})
	m.Triangles = append(m.Triangles, Triangle{base, base + 1, base + 2})
	b := BuildBVH(m)
	if b.BoxHits(Vec3{0, 0, 0}, Vec3{10, 10, 10}) {
		t.Fatal("a triangle touching the box face counted as a hit")
	}
	// A triangle well inside the box is a hit.
	base = int32(len(m.Vertices))
	m.Vertices = append(m.Vertices, Vec3{5, 1, 1}, Vec3{6, 1, 1}, Vec3{5, 2, 2})
	m.Triangles = append(m.Triangles, Triangle{base, base + 1, base + 2})
	if !BuildBVH(m).BoxHits(Vec3{0, 0, 0}, Vec3{10, 10, 10}) {
		t.Fatal("a triangle inside the box was not a hit")
	}
}

// selectNth must give the k-th smallest key at k and partition around it, for
// random keys with many duplicates.
func TestSelectNthMatchesSort(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for trial := 0; trial < 300; trial++ {
		n := 1 + rng.Intn(300)
		keys := make([]float32, n)
		for i := range keys {
			keys[i] = float32(rng.Intn(7)) // few distinct values: heavy ties
		}
		part := make([]int32, n)
		for i := range part {
			part[i] = int32(i)
		}
		k := rng.Intn(n)
		want := append([]float32(nil), keys...)
		sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
		selectNth(part, k, func(i int32) float32 { return keys[i] })
		if got := keys[part[k]]; got != want[k] {
			t.Fatalf("trial %d: part[%d] key = %v, want %v", trial, k, got, want[k])
		}
		for i := 0; i < k; i++ {
			if keys[part[i]] > want[k] {
				t.Fatalf("trial %d: key %v before k-th %v", trial, keys[part[i]], want[k])
			}
		}
		for i := k + 1; i < n; i++ {
			if keys[part[i]] < want[k] {
				t.Fatalf("trial %d: key %v after k-th %v", trial, keys[part[i]], want[k])
			}
		}
		seen := make(map[int32]bool, n)
		for _, v := range part {
			seen[v] = true
		}
		if len(seen) != n {
			t.Fatalf("trial %d: selection lost or duplicated elements", trial)
		}
	}
}

// BVH answers match a scan of every triangle when many centroids tie on the
// split axis (a grid of identical slabs), the case quickselect must handle.
func TestBVHMatchesBruteOnTiedCentroids(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	m := &Mesh{}
	for x := 0; x < 12; x++ {
		for y := 0; y < 12; y++ {
			base := int32(len(m.Vertices))
			fx, fy := float32(x*8), float32(y*8)
			m.Vertices = append(m.Vertices, Vec3{fx, fy, 0}, Vec3{fx + 4, fy, 0}, Vec3{fx, fy + 4, 0})
			m.Triangles = append(m.Triangles, Triangle{base, base + 1, base + 2})
		}
	}
	b := BuildBVH(m)
	for q := 0; q < 400; q++ {
		x0 := float32(rng.Intn(100))
		y0 := float32(rng.Intn(100))
		mn := Vec3{x0, y0, -1}
		mx := Vec3{x0 + float32(1+rng.Intn(20)), y0 + float32(1+rng.Intn(20)), 1}
		want := false
		smn := Vec3{mn[0] + boxContactEps, mn[1] + boxContactEps, mn[2] + boxContactEps}
		smx := Vec3{mx[0] - boxContactEps, mx[1] - boxContactEps, mx[2] - boxContactEps}
		for _, tr := range m.Triangles {
			if triBoxOverlap(m.Vertices[tr[0]], m.Vertices[tr[1]], m.Vertices[tr[2]], smn, smx) {
				want = true
				break
			}
		}
		if got := b.BoxHits(mn, mx); got != want {
			t.Fatalf("query %d box %v..%v: BoxHits = %v, brute = %v", q, mn, mx, got, want)
		}
	}
}
