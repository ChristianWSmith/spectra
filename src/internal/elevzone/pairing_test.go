package elevzone

// Pairing across a cell boundary (Stage4Opts.PairRadius).
//
// A standing surface narrower than one 16u lattice cell sits BESIDE the
// floor it overlooks, so the two footprints touch along an edge and land
// in ADJACENT cells: no cell ever holds both z's, stage 4 finds no
// same-band pair, and the pair's region never emits. That is exactly the
// shape of de_nuke's rafter arms (CS2.md "Nuke Mini's roof" — the
// rafter areas rasterize and are directed-reachable; the Upper floor is
// one column over, and the cells that do stack only stack cross-band
// Lower surfaces).
//
// These pins fix the rule: with PairRadius 0 every pre-existing behavior
// stands (a split pair yields no box); with PairRadius 1 the walkway
// cell and the floor cell beside it both see the pair, so one rectangle
// covers the walkway column plus the floor's edge column — the hand
// rafter boxes' shape; a neighbour in ANOTHER band never pairs (the
// owner's band ruling is untouched).

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/navmesh"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// pairNav builds the two-level fixture:
//
//	W  walkway  z −124 (Upper): x  0..16, y   0..96   — cells (0, 0..5)
//	F  floor    z −400 (Upper): x 16..64, y   0..48   — cells (1..3, 0..2)
//	L  lower    z −700 (Lower): x  0..16, y  96..160  — cells (0, 6..9)
//
// W and F share the edge x = 16 but NO cell contains both (each
// footprint is exactly one cell wide where they touch); W and L are
// edge-adjacent too, but in different bands, and nothing else is within
// a cell of them. The seed stands on F and both neighbours connect to
// it, so every area is directed-reachable (the island pass is not
// involved).
func pairNav() (Input, *navmesh.File) {
	quad := func(x0, y0, z0, x1, y1 float32) []navmesh.Vec3 {
		return []navmesh.Vec3{
			{X: x0, Y: y0, Z: z0}, {X: x1, Y: y0, Z: z0},
			{X: x1, Y: y1, Z: z0}, {X: x0, Y: y1, Z: z0},
		}
	}
	nav := &navmesh.File{
		Areas: []navmesh.Area{
			{ID: 1, Corners: quad(16, 0, -400, 64, 48),
				Connections: [][]navmesh.Connection{
					{{Area: 2, Edge: 0}, {Area: 3, Edge: 0}}, {}, {}, {}}},
			{ID: 2, Corners: quad(0, 0, -124, 16, 96),
				Connections: [][]navmesh.Connection{
					{{Area: 1, Edge: 0}}, {}, {}, {}}},
			{ID: 3, Corners: quad(0, 96, -700, 16, 160),
				Connections: [][]navmesh.Connection{
					{{Area: 1, Edge: 0}}, {}, {}, {}}},
		},
		AreaByID: map[uint32]int{1: 0, 2: 1, 3: 2},
		Bounds: navmesh.Bounds{
			Min: navmesh.Vec3{X: 0, Y: 0, Z: -700},
			Max: navmesh.Vec3{X: 64, Y: 160, Z: -124},
		},
	}
	in := Input{
		Meshes: []source2.Mesh{boxMesh(-80, -80, -800, 144, 224, 64)},
		Seeds:  []Seed{{Label: "s", X: 40, Y: 24}},
	}
	return in, nav
}

// nukeLikeBands is the de_nuke panel split (Upper ≥ −495, Lower below).
func nukeLikeBands() []Band {
	return []Band{{ZMin: -495, ZMax: 10000}, {ZMin: -10000, ZMax: -495}}
}

func TestPairRadiusPairsAdjacentCellSurfaces(t *testing.T) {
	in, nav := pairNav()
	a, _, err := AnalyzeNav(in, nav)
	if err != nil {
		t.Fatalf("AnalyzeNav: %v", err)
	}
	bands := nukeLikeBands()

	// Per-cell pairing (today's default): the walkway and the floor never
	// share a cell, so nothing is ambiguous — zero boxes.
	if _, boxes := a.AmbiguityWith(DefaultGap, bands, Stage4Opts{}); len(boxes) != 0 {
		t.Errorf("PairRadius 0: %d boxes, want 0 (pair split across a cell boundary)", len(boxes))
	}

	// Widened pairing: the walkway cells beside the floor and the floor's
	// edge cells both see the pair, so the region covers the walkway
	// column plus the floor's edge column — the hand rafter boxes' shape.
	_, boxes := a.AmbiguityWith(DefaultGap, bands, Stage4Opts{PairRadius: 1})
	if len(boxes) != 2 {
		t.Fatalf("PairRadius 1: %d boxes, want 2: %+v", len(boxes), boxes)
	}
	want := []struct{ x, y, w, h float64 }{
		// sortRegions' first-match order: smaller area first, then the
		// total coordinate order.
		{0, 3 * CellSize, CellSize, CellSize},
		{0, 0, 2 * CellSize, 3 * CellSize},
	}
	for i, w := range want {
		b := boxes[i]
		if b.X != w.x || b.Y != w.y || b.W != w.w || b.H != w.h {
			t.Errorf("box[%d] = (%v,%v %vx%v), want (%v,%v %vx%v)",
				i, b.X, b.Y, b.W, b.H, w.x, w.y, w.w, w.h)
		}
		if b.ReferenceZ != (-400-124)/2 {
			t.Errorf("box[%d] reference_z = %v, want %v (midpoint of the pair)",
				i, b.ReferenceZ, (-400-124)/2)
		}
		if b.ZMin == nil || *b.ZMin != -400-Headroom || b.ZMax == nil || *b.ZMax != -124+Headroom {
			t.Errorf("box[%d] z scope = [%v,%v], want [%v,%v]",
				i, deref(b.ZMin), deref(b.ZMax), -400-Headroom, -124+Headroom)
		}
	}

	// The walkway's far end sits beside the LOWER level only: the owner's
	// band ruling stands, so no box may reach it (a cross-band neighbour
	// never pairs, however many clusters it contributes).
	for _, b := range boxes {
		if b.Y >= 5*CellSize {
			t.Errorf("box at y=%v reaches the cross-band walkway cell — band ruling violated", b.Y)
		}
	}
}
