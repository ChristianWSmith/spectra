package elevzone

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The island cull (stage 3.5): the scoped jump+ladder island graph.
// Fixtures are floor plates on the lattice; every assertion is about which
// levels survive to stage 4 — the roof dies with no chain, a stepped chain
// inside the jump envelope keeps its top, a ladder touch is a given, and
// each band seeds its own base (the per-layer rule).

// cullCount counts surfaces at one standing z (quantized the way the cull
// compares them) still in the counted set.
func cullCount(a *Analysis, z float64) int {
	n := 0
	q := quantizeZ(z)
	for i := range a.Surfaces {
		if a.Surfaces[i].reach && quantizeZ(a.Surfaces[i].z) == q {
			n++
		}
	}
	return n
}

// A map-wide roof 600u above the ground has no jump chain to it and no
// ladder under it: its island is culled (the cell stops flagging), while a
// stepped chain 0→60→120 across adjacent cells keeps its top and the
// stacked cell still flags — the rule kills exactly the unreachable-up
// levels, nothing else.
func TestIslandCullDropsUnreachableRoof(t *testing.T) {
	stackedLow := floorRect(0, 0, 64, 64, 0)     // cells gx,gy ∈ [0,3] — the chain's base (seed)
	step := floorRect(64, 0, 128, 64, 60)        // cells [4,7] — 60u up from the base, in envelope
	top := floorRect(128, 0, 192, 64, 120)       // cells [8,11] — 60u up from the step
	stackedHigh := floorRect(128, 0, 192, 64, 0) // cells [8,11] — base under the top → the flag
	roofBase := floorRect(256, 0, 320, 64, 0)    // cells [16,19] — ground under the roof
	roof := floorRect(256, 0, 320, 64, 600)      // cells [16,19] — the unreachable roof
	in := Input{Meshes: []source2.Mesh{
		stackedLow, step, top, stackedHigh, roofBase, roof,
	}}
	a, st, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	if st.Kept != 64 { // 4 distinct x-ranges × 4×4 cells (stacked plates share cells)
		t.Fatalf("Kept = %d, want 64 (every plate marched with no mask)", st.Kept)
	}
	cells, _ := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 32 {
		t.Fatalf("pre-cull flagged cells = %d, want 32 (the stacked and the roof cells)", len(cells))
	}

	stats := a.CullIslands(nil, nil)
	if stats.Culled < 1 {
		t.Fatalf("Culled = %d, want ≥1 (the 600u roof island)", stats.Culled)
	}
	if got := cullCount(a, 600); got != 0 {
		t.Errorf("roof surfaces counted = %d, want 0 (culled)", got)
	}
	for _, keep := range []float64{0, 60, 120} {
		if got := cullCount(a, keep); got == 0 {
			t.Errorf("z=%g surfaces counted = 0, want >0 (seeded or chained)", keep)
		}
	}
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("post-cull flagged cells = %d, want 16 (only the stepped stack; the roof cell died)", len(cells))
	}
	if len(boxes) != 1 {
		t.Errorf("post-cull boxes = %d, want 1 (the stepped stack is one signature)", len(boxes))
	}
}

// Anything touching a ladder is a given (the owner's rule): the same roof
// cell survives when a ladder span reaches it, ladder seeds counted.
func TestIslandCullLadderTouchKeepsRoof(t *testing.T) {
	roofBase := floorRect(256, 0, 320, 64, 0)
	roof := floorRect(256, 0, 320, 64, 600)
	in := Input{Meshes: []source2.Mesh{roofBase, roof}}
	a, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	// No ladder first: the roof dies — one culled island per roof cell.
	if stats := a.CullIslands(nil, nil); stats.Culled != 16 {
		t.Fatalf("without a ladder: Culled = %d, want 16 (one roof island per cell)", stats.Culled)
	}
	if got := cullCount(a, 600); got != 0 {
		t.Fatalf("without a ladder: roof surfaces counted = %d, want 0", got)
	}

	// Same input, ladder present: the roof island is seeded and kept.
	a2, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	span := LadderSpan{MinX: 256, MinY: 0, MaxX: 320, MaxY: 64,
		ZBottom: 0, ZTop: 600}
	stats := a2.CullIslands(nil, []LadderSpan{span})
	if stats.LadderSeeds != 16 {
		t.Errorf("LadderSeeds = %d, want 16 (one roof island per cell touches the span)", stats.LadderSeeds)
	}
	if stats.Culled != 0 {
		t.Errorf("Culled = %d, want 0 (ladder-touch island is never culled)", stats.Culled)
	}
	if got := cullCount(a2, 600); got == 0 {
		t.Error("with a ladder: roof surfaces counted = 0, want >0 (kept)")
	}
	cells, _ := a2.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("flagged cells = %d, want 16 (the ladder-kept roof cell flags again)", len(cells))
	}
}

// The unaffected-map pin: when every island has a jump chain from a seed
// the cull removes nothing and stage 4's output is byte-identical — the
// cull only ever subtracts, and subtracts nothing here.
func TestIslandCullNoOpWhenFullyChained(t *testing.T) {
	base := floorRect(0, 0, 64, 64, 0)
	step := floorRect(64, 0, 128, 64, 60)
	top := floorRect(128, 0, 192, 64, 120)
	baseUnderTop := floorRect(128, 0, 192, 64, 0)
	in := Input{Meshes: []source2.Mesh{base, step, top, baseUnderTop}}
	a, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	cellsBefore, boxesBefore := a.Ambiguity(DefaultGap, nil)
	stats := a.CullIslands(nil, nil)
	if stats.Culled != 0 || stats.CulledSurfaces != 0 {
		t.Fatalf("cull stats = %+v, want a no-op (every island chained)", stats)
	}
	cellsAfter, boxesAfter := a.Ambiguity(DefaultGap, nil)
	if !reflect.DeepEqual(cellsBefore, cellsAfter) {
		t.Error("flagged cells changed with nothing to cull")
	}
	if !reflect.DeepEqual(boxesBefore, boxesAfter) {
		t.Error("boxes changed with nothing to cull (byte-identity pin)")
	}
}

// Per-layer: each band seeds its own base. The cell's Upper floor (−400)
// is the Upper layer's ground even though a Lower floor (−600) sits below
// it — with bands it survives as the layer's seed; the roof (250, above
// every chain in its layer) still dies.
func TestIslandCullSeedsEachLayersBase(t *testing.T) {
	lower := floorRect(0, 0, 64, 64, -600)
	upperBase := floorRect(0, 0, 64, 64, -400)
	roof := floorRect(0, 0, 64, 64, 250)
	in := Input{Meshes: []source2.Mesh{lower, upperBase, roof}}
	a, _, err := March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	bands := []Band{
		{ZMin: -10000, ZMax: -495}, // the pack's Lower convention
		{ZMin: -495, ZMax: 10000},  // Upper
	}
	stats := a.CullIslands(bands, nil)
	if got := cullCount(a, 250); got != 0 {
		t.Errorf("roof surfaces counted = %d, want 0 (no chain within the Upper layer)", got)
	}
	if got := cullCount(a, -400); got == 0 {
		t.Error("Upper base surfaces counted = 0, want >0 (the Upper layer seeds its own floor)")
	}
	if got := cullCount(a, -600); got == 0 {
		t.Error("Lower base surfaces counted = 0, want >0 (the Lower layer seeds its own floor)")
	}
	if stats.Seeds != 32 {
		t.Errorf("Seeds = %d, want 32 (one Lower + one Upper base per cell, 16 cells)", stats.Seeds)
	}
	// Cross-band pairs are never ambiguity: the surviving −600/−400
	// levels sit in different panels, so the cell stops flagging.
	cells, _ := a.Ambiguity(DefaultGap, bands)
	if len(cells) != 0 {
		t.Errorf("flagged cells = %d, want 0 (the survivors are cross-band)", len(cells))
	}
}
