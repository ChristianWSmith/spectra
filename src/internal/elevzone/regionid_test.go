package elevzone

import (
	"math"
	"testing"
)

// The zone ID (owner ruling, 2026-12-07): a content hash over the
// canonical box tuple — identical boxes hash identically (runs AND
// configs), any field change hashes differently, and the serialization is
// exact (shortest round-trip decimal, −0 normalized).
func TestRegionContentID(t *testing.T) {
	z := func(v float64) *float64 { return &v }
	base := Region{X: 1408, Y: -2016, W: 16, H: 16,
		ReferenceZ: -585, Above: 47, Below: 47, ZMin: z(-648), ZMax: z(-522)}
	id := base.ContentID()
	if len(id) != 10 {
		t.Fatalf("len(id) = %d, want 10 hex chars", len(id))
	}
	// Determinism: same box, same ID (fresh value — no aliasing).
	if got := (Region{X: 1408, Y: -2016, W: 16, H: 16,
		ReferenceZ: -585, Above: 47, Below: 47, ZMin: z(-648), ZMax: z(-522)}).ContentID(); got != id {
		t.Errorf("identical box hashed to %s, want %s", got, id)
	}
	// Sensitivity: every field of the tuple changes the ID.
	for name, mut := range map[string]func(*Region){
		"x":           func(r *Region) { r.X += 16 },
		"y":           func(r *Region) { r.Y += 16 },
		"w":           func(r *Region) { r.W += 16 },
		"h":           func(r *Region) { r.H += 16 },
		"reference_z": func(r *Region) { r.ReferenceZ += 1 },
		"above":       func(r *Region) { r.Above += 1 },
		"below":       func(r *Region) { r.Below += 1 },
		"z_min":       func(r *Region) { *r.ZMin += 1 },
		"z_max":       func(r *Region) { *r.ZMax += 1 },
	} {
		r := base // deep copy: ZMin/ZMax are pointers into base
		lo, hi := *base.ZMin, *base.ZMax
		r.ZMin, r.ZMax = &lo, &hi
		mut(&r)
		if r.ContentID() == id {
			t.Errorf("mutating %s left the ID at %s — the tuple is not injective", name, id)
		}
	}
	// Canonical floats: −0 and +0 are the same box.
	neg := base
	neg.ReferenceZ = math.Copysign(0, -1) // a real −0.0, not the literal
	pos := base
	pos.ReferenceZ = 0.0
	if neg.ContentID() != pos.ContentID() {
		t.Error("−0.0 hashed differently from 0.0 — canonicalization missing")
	}
	// Half units serialize exactly (ZQuantum midpoints are .5 values).
	h1 := base
	h1.ReferenceZ = -585.5
	h2 := base
	h2.ReferenceZ = -585.5000000000001
	if h1.ContentID() == h2.ContentID() {
		t.Error("distinct half-unit values collided — float serialization is lossy")
	}
	// AssignRegionIDs stamps in place, order untouched.
	rs := []Region{base, h1}
	AssignRegionIDs(rs)
	if rs[0].ID != id || rs[1].ID != h1.ContentID() {
		t.Errorf("AssignRegionIDs wrote %q/%q", rs[0].ID, rs[1].ID)
	}
}
