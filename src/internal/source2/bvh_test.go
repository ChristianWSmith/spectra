package source2

import (
	"math/rand"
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
