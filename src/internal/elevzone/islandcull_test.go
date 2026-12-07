package elevzone

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The island cull (stage 3.5): the owner's dependency-chain model.
// Fixtures are floor plates on the lattice; every assertion is about
// which levels survive to stage 4:
//
//   - only a SPAWN ROOT validates an island (no cell-bottom seed, no
//     unconditional ladder root);
//   - validity flows along jump edges (lower→higher AND rise-0 lateral)
//     and along ladder spans that a known-valid island has already
//     touched (the conditional ladder — the fixpoint);
//   - an island with no chain to a root loses its surfaces individually.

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

// groundRoot is a spawn root standing on the (0,0)-plate's floor: the
// origin sits ON the floor, so the nearest island at-or-below it is that
// plate.
func groundRoot() Root { return Root{X: 8, Y: 8, Z: 0, ZKnown: true} }

// A map-wide roof 600u above the ground has no jump chain to it and no
// ladder under it: its island is culled (the cell stops flagging), while a
// stepped chain 0→60→120 across adjacent cells keeps its top and the
// stacked cell still flags — the rule kills exactly the unreachable-up
// levels, nothing else.
func TestIslandCullDropsUnreachableRoof(t *testing.T) {
	stackedLow := floorRect(0, 0, 64, 64, 0)     // cells gx,gy ∈ [0,3] — the chain's base (root)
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

	stats := a.CullIslands(nil, nil, []Root{groundRoot()})
	if stats.Culled < 1 {
		t.Fatalf("Culled = %d, want ≥1 (the 600u roof island)", stats.Culled)
	}
	if stats.Seeds != 1 {
		t.Errorf("Seeds = %d, want 1 (one spawn root island)", stats.Seeds)
	}
	if got := cullCount(a, 600); got != 0 {
		t.Errorf("roof surfaces counted = %d, want 0 (culled)", got)
	}
	for _, keep := range []float64{0, 60, 120} {
		if got := cullCount(a, keep); got == 0 {
			t.Errorf("z=%g surfaces counted = 0, want >0 (rooted or chained)", keep)
		}
	}
	// All three ground levels survive: the root plate (16), the roofBase
	// plate laterally (same height, node distance 208 ≤ JumpDist — a
	// rise-0 edge), and the stackedHigh plate under the stepped top
	// (80u from the root plate).
	if got := cullCount(a, 0); got != 48 {
		t.Errorf("ground surfaces counted = %d, want 48 (root plate + two laterally chained plates)", got)
	}
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("post-cull flagged cells = %d, want 16 (only the stepped stack; the roof cell died)", len(cells))
	}
	if len(boxes) != 1 {
		t.Errorf("post-cull boxes = %d, want 1 (the stepped stack is one signature)", len(boxes))
	}
}

// The fake-root pin (what cell-bottom seeding manufactured): a roof over
// VOID — nothing walkable under it, so it is by definition its own cell's
// LOWEST island — used to seed itself and justify its own chains. With
// roots-only it dies even though it is its cell's bottom island.
func TestIslandCullRoofOverVoidIsNotARoot(t *testing.T) {
	ground := floorRect(0, 0, 64, 64, 0) // the only rooted level
	// Two stacked roofs over void (600 and 700 — beyond DefaultGap, so
	// two islands in one cell): the cell flags pre-cull because its
	// LOWEST island is the lower roof, which is exactly what cell-bottom
	// seeding rooted. Nothing else in the cell or around it does.
	voidRoof := floorRect(1024, 0, 1088, 64, 600)
	voidRoofTop := floorRect(1024, 0, 1088, 64, 700)
	a, _, err := March(Input{Meshes: []source2.Mesh{ground, voidRoof, voidRoofTop}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	cells, _ := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Fatalf("pre-cull flagged cells = %d, want 16 (the stacked void-roof cells)", len(cells))
	}
	stats := a.CullIslands(nil, nil, []Root{groundRoot()})
	if stats.Seeds != 1 {
		t.Errorf("Seeds = %d, want 1", stats.Seeds)
	}
	if got := cullCount(a, 600) + cullCount(a, 700); got != 0 {
		t.Errorf("void-roof surfaces counted = %d, want 0 (a cell's bottom island roots nothing)", got)
	}
	if got := cullCount(a, 0); got != 16 {
		t.Errorf("ground surfaces counted = %d, want 16 (the rooted plate)", got)
	}
	if stats.Culled != 32 {
		t.Errorf("Culled = %d, want 32 (both void-roof levels, per cell)", stats.Culled)
	}
	cells, _ = a.Ambiguity(DefaultGap, nil)
	if len(cells) != 0 {
		t.Errorf("flagged cells = %d, want 0 (nothing survives that can pair)", len(cells))
	}
}

// Rise-0 LATERAL edges are load-bearing for the chain model — ground
// spreads sideways from the spawn before anything climbs. Two flat plates
// of the SAME height with a 176u void between them (no intermediate cell)
// are one jump envelope apart (node distance 192 ≤ JumpDist), so rooting
// the left plate keeps the right one. If the rise window were strict
// (z > src.z) the right plate would die.
func TestIslandCullLateralGroundSpread(t *testing.T) {
	left := floorRect(0, 0, 64, 64, 0)
	right := floorRect(240, 0, 304, 64, 0) // gap 176u, same z
	a, _, err := March(Input{Meshes: []source2.Mesh{left, right}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	stats := a.CullIslands(nil, nil, []Root{groundRoot()})
	if stats.Culled != 0 {
		t.Fatalf("Culled = %d, want 0 (a rise-0 lateral edge spans the gap)", stats.Culled)
	}
	if got := cullCount(a, 0); got != 32 {
		t.Errorf("ground surfaces counted = %d, want 32 (both plates)", got)
	}
}

// A ladder is a CONDITIONAL edge, never a root: with no known-valid
// island touching the span, the roof above it dies; once the root's own
// island sits inside the span's footprint the span activates, greenlights
// everything it touches, and the roof survives (the owner's "greenlight
// every island they touch once they're directly touched by a known valid
// island").
func TestIslandCullLadderActivatesFromRoot(t *testing.T) {
	span := LadderSpan{MinX: 4096, MinY: 0, MaxX: 4160, MaxY: 64,
		ZBottom: 0, ZTop: 600}
	// No known-valid island touches the span: the root's ground plate is
	// >JumpDist from the span's cells, so no jump chain reaches the
	// footprint either. The span never activates, nothing it touches is
	// greenlit, the roof dies.
	a, _, err := March(Input{Meshes: []source2.Mesh{
		floorRect(0, 0, 64, 64, 0),
		floorRect(4096, 0, 4160, 64, 0),
		floorRect(4096, 0, 4160, 64, 600),
	}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	stats := a.CullIslands(nil, []LadderSpan{span}, []Root{{X: 8, Y: 8, Z: 0, ZKnown: true}})
	if stats.LadderSpans != 0 {
		t.Errorf("LadderSpans = %d, want 0 (no valid island touches the span)", stats.LadderSpans)
	}
	if stats.LadderSeeds != 0 {
		t.Errorf("LadderSeeds = %d, want 0 (an inactive span greenlights nothing)", stats.LadderSeeds)
	}
	if got := cullCount(a, 600); got != 0 {
		t.Errorf("roof surfaces counted = %d, want 0 (span never activated)", got)
	}

	// Same geometry, root standing IN the span's footprint: the span
	// activates and greenlights the roof.
	b, _, err := March(Input{Meshes: []source2.Mesh{
		floorRect(4096, 0, 4160, 64, 0),
		floorRect(4096, 0, 4160, 64, 600),
	}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	span2 := LadderSpan{MinX: 4096, MinY: 0, MaxX: 4160, MaxY: 64,
		ZBottom: 0, ZTop: 600}
	stats = b.CullIslands(nil, []LadderSpan{span2}, []Root{{X: 4128, Y: 32, Z: 0, ZKnown: true}})
	if stats.LadderSpans != 1 {
		t.Errorf("LadderSpans = %d, want 1 (rooted island touches the span)", stats.LadderSpans)
	}
	if stats.Culled != 0 {
		t.Errorf("Culled = %d, want 0 (root, ground and ladder-greenlit roof all valid)", stats.Culled)
	}
	// The ground islands chain laterally from the root first (rise-0
	// edges), so the span greenlights exactly the 16 roof islands.
	if stats.LadderSeeds != 16 {
		t.Errorf("LadderSeeds = %d, want 16 (the roof islands; the ground reached them by jump)", stats.LadderSeeds)
	}
	if got := cullCount(b, 600); got == 0 {
		t.Error("with an activated span: roof surfaces counted = 0, want >0 (kept)")
	}
	cells, _ := b.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("flagged cells = %d, want 16 (the ladder-kept roof cell flags again)", len(cells))
	}
}

// Ladder activation is a FIXPOINT: the island a first span greenlights can
// activate a second span that only it touches, so validity climbs span →
// island → span → island. Without the fixpoint (one activation pass) the
// top plate would die, because nothing but the mid plate touches span 2.
func TestIslandCullLadderActivationChains(t *testing.T) {
	ground := floorRect(0, 0, 64, 64, 0)
	mid := floorRect(0, 0, 64, 64, 300)
	top := floorRect(0, 0, 64, 64, 600)
	span1 := LadderSpan{MinX: 0, MinY: 0, MaxX: 64, MaxY: 64, ZBottom: 0, ZTop: 300}
	span2 := LadderSpan{MinX: 0, MinY: 0, MaxX: 64, MaxY: 64, ZBottom: 300, ZTop: 600}
	a, _, err := March(Input{Meshes: []source2.Mesh{ground, mid, top}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	stats := a.CullIslands(nil, []LadderSpan{span1, span2}, []Root{groundRoot()})
	if stats.LadderSpans != 2 {
		t.Errorf("LadderSpans = %d, want 2 (span1 from the root, span2 from the greenlit mid island)", stats.LadderSpans)
	}
	if got := cullCount(a, 600); got == 0 {
		t.Error("top plate counted = 0, want >0 (the chained activation reached it)")
	}
	if stats.Culled != 0 {
		t.Errorf("Culled = %d, want 0", stats.Culled)
	}

	// Control: span 2 alone (nothing the root touches touches it) leaves
	// both upper plates dead — mid is 300u up (no jump) and span 2 is
	// inactive.
	b, _, err := March(Input{Meshes: []source2.Mesh{ground, mid, top}}, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	stats = b.CullIslands(nil, []LadderSpan{span2}, []Root{groundRoot()})
	if stats.LadderSpans != 0 {
		t.Errorf("LadderSpans = %d, want 0 (span2 is only touched by an invalid island)", stats.LadderSpans)
	}
	if got := cullCount(b, 300) + cullCount(b, 600); got != 0 {
		t.Errorf("upper plates counted = %d, want 0 (no chain activates span2)", got)
	}
}

// The unaffected-map pin: when every island has a chain from a spawn root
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
	stats := a.CullIslands(nil, nil, []Root{groundRoot()})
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

// Roots decide which BAND is alive — the per-layer rule is now "a layer
// with no spawn root (and no chain from one) is dead", not "every layer
// seeds its own floor". Two roots (Upper floor at −400, Lower floor at
// −600) keep both floors and still cull the 250u roof; a single Upper
// root kills the whole Lower stack, and nothing but a chain can revive
// it.
func TestIslandCullRootsDecideWhichLayerLives(t *testing.T) {
	lower := floorRect(0, 0, 64, 64, -600)
	upperBase := floorRect(0, 0, 64, 64, -400)
	roof := floorRect(0, 0, 64, 64, 250)
	bands := []Band{
		{ZMin: -10000, ZMax: -495}, // the pack's Lower convention
		{ZMin: -495, ZMax: 10000},  // Upper
	}
	mk := func(t *testing.T) *Analysis {
		t.Helper()
		a, _, err := March(Input{Meshes: []source2.Mesh{lower, upperBase, roof}}, nil)
		if err != nil {
			t.Fatalf("March: %v", err)
		}
		return a
	}

	// Both spawns: both floors alive, roof dead.
	a := mk(t)
	stats := a.CullIslands(bands, nil, []Root{
		{X: 8, Y: 8, Z: -400, ZKnown: true},
		{X: 40, Y: 40, Z: -600, ZKnown: true},
	})
	if stats.Seeds != 2 {
		t.Errorf("Seeds = %d, want 2 (one root island per band)", stats.Seeds)
	}
	if got := cullCount(a, 250); got != 0 {
		t.Errorf("roof surfaces counted = %d, want 0 (no chain within the Upper layer)", got)
	}
	if got := cullCount(a, -400); got == 0 {
		t.Error("Upper floor counted = 0, want >0 (its spawn roots it)")
	}
	if got := cullCount(a, -600); got == 0 {
		t.Error("Lower floor counted = 0, want >0 (its spawn roots it)")
	}

	// Only the Upper spawn: the Lower floor dies with its band (the
	// earlier cell-bottom seeding kept it — that root was manufactured).
	b := mk(t)
	b.CullIslands(bands, nil, []Root{{X: 8, Y: 8, Z: -400, ZKnown: true}})
	if got := cullCount(b, -600); got != 0 {
		t.Errorf("Lower floor counted = %d, want 0 (no root, no chain in its band)", got)
	}
	if got := cullCount(b, -400); got == 0 {
		t.Error("Upper floor counted = 0, want >0")
	}
	// Cross-band pairs are never ambiguity: the survivors are in
	// different panels (and the −600 stack is gone), so the cell stops
	// flagging.
	cells, _ := b.Ambiguity(DefaultGap, bands)
	if len(cells) != 0 {
		t.Errorf("flagged cells = %d, want 0", len(cells))
	}
}

// The root mapping itself: nearest island AT-OR-BELOW the spawn's foot
// (the floor the origin stands on), within the hull's own cell window; a
// source without a height takes its own cell's LOWEST island (the floor
// under the origin — a spawn never floats).
func TestRootIslandMapping(t *testing.T) {
	// Three islands in one cell: floor −400, ledge −380, roof 250 — plus
	// one in the neighbouring cell at −420 (outside the origin's cell).
	isl := []cullIsland{
		{node: 0, z: -400},
		{node: 0, z: -380},
		{node: 0, z: 250},
		{node: 1, z: -420},
	}
	byCell := map[cullCellKey][]int{
		{gx: 0, gy: 0}: {0, 1, 2},
		{gx: 1, gy: 0}: {3},
	}
	// Origin's foot ON the floor: the floor (−400), not the ledge above.
	if got := rootIsland(isl, byCell, Root{X: 8, Y: 8, Z: -400, ZKnown: true}); got != 0 {
		t.Errorf("root on the floor mapped to island %d, want 0", got)
	}
	// Origin a hair above the ledge: the ledge is nearer at-or-below than
	// the floor, the roof (250) is above and loses.
	if got := rootIsland(isl, byCell, Root{X: 8, Y: 8, Z: -375, ZKnown: true}); got != 1 {
		t.Errorf("root at −375 mapped to island %d, want 1 (the ledge at −380)", got)
	}
	// No height at all: the origin's own cell's lowest island — never the
	// deeper neighbour cell, never the roof.
	if got := rootIsland(isl, byCell, Root{X: 8, Y: 8}); got != 0 {
		t.Errorf("z-less root mapped to island %d, want 0 (own cell's floor)", got)
	}
	// Nothing in the origin's own cell: the neighbour cell's island sits
	// inside the hull window (±CellSize), so it is the floor under the
	// origin's footprint and wins (the deeper −400 floor at gx 0 is
	// outside the window).
	if got := rootIsland(isl, byCell, Root{X: 40, Y: 8, Z: -300, ZKnown: true}); got != 3 {
		t.Errorf("root over the cell edge mapped to island %d, want 3 (the in-window floor −420)", got)
	}
}
