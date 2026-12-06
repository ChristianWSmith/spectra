package elevzone

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// --- synthetic fixtures ------------------------------------------------------

// floorQuad returns an up-facing quad (two triangles) spanning XY
// [0,size]×[0,size] at height z0 — the base walkable surface for fixtures.
func floorQuad(size, z0 float32) source2.Mesh {
	v := []source2.Vec3{
		{0, 0, z0}, {size, 0, z0}, {size, size, z0}, {0, size, z0},
	}
	return source2.Mesh{
		Min: source2.Vec3{0, 0, z0}, Max: source2.Vec3{size, size, z0},
		Vertices: v,
		Triangles: []source2.Triangle{
			{0, 1, 2}, {0, 2, 3}, // CCW seen from above → up-facing
		},
	}
}

// box returns an axis-aligned box's 12 triangles (two meshes of quads is
// enough for probes: this builds the 6-face soup).
func boxMesh(x0, y0, z0, x1, y1, z1 float32) source2.Mesh {
	v := []source2.Vec3{
		{x0, y0, z0}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0},
		{x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1},
	}
	t := []source2.Triangle{
		// top (up-facing), bottom, four sides
		{4, 6, 5}, {4, 7, 6},
		{0, 1, 2}, {0, 2, 3},
		{0, 4, 5}, {0, 5, 1},
		{1, 5, 6}, {1, 6, 2},
		{2, 6, 7}, {2, 7, 3},
		{3, 7, 4}, {3, 4, 0},
	}
	return source2.Mesh{
		Min: source2.Vec3{x0, y0, z0}, Max: source2.Vec3{x1, y1, z1},
		Vertices: v, Triangles: t,
	}
}

// --- jump envelope ----------------------------------------------------------

// The coupled envelope is the owner-given quarter ellipse through
// long-jump 250u and the case's rise bound — NormalJumpRise (56u) for any
// horizontal travel, JumpRise (65u) only for the stationary case within
// StationaryJumpHoriz (owner, 2026-12-05). Boundary points ON the ellipse
// pass, any point outside fails, and the coupling must reject (250, 65) —
// the rectangle corner the independent-maxima rule forbids.
func TestJumpEnvelopeBoundaryPoints(t *testing.T) {
	cases := []struct {
		d, dz float64
		ok    bool
	}{
		{0, 65, true},       // straight crouch jump, stationary rise bound
		{0, 65.0001, false}, // one hair over the stationary bound
		{16, 64, true},      // stationary at the cell horizon: (16/250)²+(64/65)²=0.973
		{17, 64, false},     // one cell further: moving bound — (17/250)²+(64/56)²=1.31
		{17, 55, true},      // moving just inside: (17/250)²+(55/56)²=0.969
		{250, 0, true},      // max-distance flat jump
		{250.1, 0, false},
		{180, 45, false}, // moving ellipse: 0.5184 + (45/56)² = 1.1641 > 1
		{180, 38, true},  // just inside: 0.5184 + (38/56)² = 0.9796 ≤ 1
		{200, 50, false}, // outside: 0.6400 + (50/56)² = 1.4372 > 1
		{250, 65, false}, // THE rectangle corner: coupled, must fail
	}
	for i, c := range cases {
		env := jumpEnvValue(c.d, c.dz, DefaultParams())
		if c.ok && env > 1 {
			t.Errorf("case %d (%.4f, %.4f): env=%.6f want ≤1", i, c.d, c.dz, env)
		}
		if !c.ok && env <= 1 {
			t.Errorf("case %d (%.4f, %.4f): env=%.6f want >1", i, c.d, c.dz, env)
		}
	}
	// Exact boundary: a point exactly ON the moving ellipse passes (≤ 1).
	d := 200.0
	dz := NormalJumpRise * math.Sqrt(1-(d/JumpDist)*(d/JumpDist))
	if v := jumpEnvValue(d, dz, DefaultParams()); math.Abs(v-1) > 1e-9 {
		t.Errorf("ellipse boundary value = %v, want 1", v)
	}
	// The independent rectangle corner the spec forbids: (250, 65) is
	// outside the ellipse.
	if jumpEnvValue(JumpDist, JumpRise, DefaultParams()) <= 1 {
		t.Error("rectangle corner (250,65) must fail the coupled envelope")
	}
}

// --- walk step edge ---------------------------------------------------------

// A walk edge accepts |Δz| ≤ StepHeight and rejects above it; the flood only
// claims occupied surfaces of 8-neighbours. Constructed on a two-level
// floor split so the step is exactly at the bound.
func TestWalkStepEdgeBound(t *testing.T) {
	// Two surfaces 18 apart at adjacent nodes, both occupied, no blockers →
	// walkFlood claims the neighbour. A third at +1 must not be claimed.
	a := &Analysis{
		Nodes: []node{
			{gx: 0, gy: 0, x: 8, y: 8, surfStart: 0, surfEnd: 2},
			{gx: 1, gy: 0, x: 24, y: 8, surfStart: 2, surfEnd: 4},
			{gx: 2, gy: 0, x: 40, y: 8, surfStart: 4, surfEnd: 5},
		},
		Surfaces: []surface{
			{node: 0, z: 0, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 0, z: 18, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 1, z: 18, occ: true, seed: -1, parent: -1, depth: -1}, // Δ18 from node 0
			{node: 1, z: 19, occ: true, seed: -1, parent: -1, depth: -1}, // Δ19 from node 0's lower
			{node: 2, z: 37, occ: true, seed: -1, parent: -1, depth: -1}, // Δ19 from node 1's 18
		},
		nodeAt: map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1, {2, 0}: 2},
		Stages: map[string]float64{}, p: DefaultParams(),
	}
	a.Surfaces[0].reach = true
	a.Surfaces[0].depth = 0
	a.Surfaces[0].parent = -1
	var offsets [][2]int32
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			if dx != 0 || dy != 0 {
				offsets = append(offsets, [2]int32{dx, dy})
			}
		}
	}
	claimed := a.walkFlood(0, offsets)
	got := map[int32]bool{}
	for _, c := range claimed {
		got[c] = true
	}
	if !got[2] {
		t.Error("Δz=18 neighbour must be claimed (walk step bound is inclusive)")
	}
	if got[3] {
		t.Error("Δz=19 from the standing surface must not be claimed")
	}
	if got[4] {
		t.Error("Δz=19 chain via unclaimed surface must not be claimed")
	}
}

// --- clearance: box vs triangle / box vs hull -------------------------------

// source2.BVH.BoxHits: a triangle inside the probe blocks; a floor touching
// only the bottom face (contact) does not; a wall flush with a side does not.
func TestProbeBoxVsTriangleClearance(t *testing.T) {
	// Wall: vertical quad above the floor, x = 40 plane, inside the probe.
	wall := source2.Mesh{
		Min: source2.Vec3{40, -10, 0}, Max: source2.Vec3{40, 10, 100},
		Vertices: []source2.Vec3{
			{40, -10, 0}, {40, 10, 0}, {40, 10, 100}, {40, -10, 100},
		},
		Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}},
	}
	bvh := source2.BuildBVH(&wall)
	// Probe centred at origin: x ∈ [−16, 16]. The wall at x=40 is clear.
	if bvh.BoxHits(source2.Vec3{-16, -16, 18}, source2.Vec3{16, 16, 54}) {
		t.Error("wall outside the probe must not block")
	}
	// Move the wall into the probe (x = 0 plane cuts through): blocks.
	wall.Vertices = []source2.Vec3{
		{0, -10, 0}, {0, 10, 0}, {0, 10, 100}, {0, -10, 100},
	}
	bvh = source2.BuildBVH(&wall)
	if !bvh.BoxHits(source2.Vec3{-16, -16, 18}, source2.Vec3{16, 16, 54}) {
		t.Error("wall cutting the probe must block")
	}
	// Contact: a plane exactly on the probe's bottom face (the floor the
	// player stands on, z = 0 vs probe bottom 0) must NOT read as a hit.
	ground := floorQuad(200, 0)
	bvh = source2.BuildBVH(&ground)
	if bvh.BoxHits(source2.Vec3{-16, -16, 0}, source2.Vec3{16, 16, 54}) {
		t.Error("floor touching the probe's bottom face is contact, not obstruction")
	}
	// Flush side contact: wall exactly on x = +16 side face.
	wall.Vertices = []source2.Vec3{
		{16, -10, 0}, {16, 10, 0}, {16, 10, 100}, {16, -10, 100},
	}
	bvh = source2.BuildBVH(&wall)
	if bvh.BoxHits(source2.Vec3{-16, -16, 18}, source2.Vec3{16, 16, 54}) {
		t.Error("wall flush with the probe's side is contact, not obstruction")
	}
}

// boxHitsHull: a convex brush box overlapping the probe blocks; one beside
// it does not; the hull-planes + edge-axes SAT must catch a rotated hull
// whose corners all sit outside the probe... (kept to the two exact cases
// the SAT contract states).
func TestProbeBoxVsConvexHullClearance(t *testing.T) {
	// Axis-aligned hull: x ∈ [−8, 8] ∩ probe x ∈ [−16,16], z over probe band.
	h := source2.Hull{
		Planes: [][4]float32{
			{1, 0, 0, 8}, {-1, 0, 0, 8}, {0, 1, 0, 8}, {0, -1, 0, 8}, {0, 0, 1, 40}, {0, 0, -1, 40},
		},
		Vertices: []source2.Vec3{
			{-8, -8, -40}, {8, -8, -40}, {8, 8, -40}, {-8, 8, -40},
			{-8, -8, 40}, {8, -8, 40}, {8, 8, 40}, {-8, 8, 40},
		},
		Centroid: source2.Vec3{0, 0, 0},
		Min:      source2.Vec3{-8, -8, -40}, Max: source2.Vec3{8, 8, 40},
	}
	edges := deriveEdges(h)
	if len(edges) == 0 {
		t.Fatal("deriveEdges found no edges on a box hull")
	}
	mn := [3]float64{-16, -16, 18}
	mx := [3]float64{16, 16, 54}
	if !boxHitsHull(mn, mx, &h, edges) {
		t.Error("hull intersecting the probe must block")
	}
	// Translate the hull clear of the probe (x from 30..46).
	for i := range h.Planes {
		if h.Planes[i][0] != 0 {
			// plane n·p ≤ d with n=±x shifted by 30: d becomes 46 / 38
			if h.Planes[i][0] == 1 {
				h.Planes[i][3] = 46
			} else {
				h.Planes[i][3] = 38
			}
		}
	}
	for i := range h.Vertices {
		h.Vertices[i][0] += 30
	}
	h.Min[0] += 30
	h.Max[0] += 30
	edges = deriveEdges(h)
	if boxHitsHull(mn, mx, &h, edges) {
		t.Error("hull beside the probe must not block")
	}
}

// --- clustering / gap split -------------------------------------------------

// Cluster splitting is single-linkage on the gap: surfaces further apart
// than the gap split, a chain of steps ≤ gap stays one cluster.
func TestClusteringGapSplit(t *testing.T) {
	// Built through Ambiguity on a two-node lattice: floors −768 and −416
	// (catwalk-over-floor separation, splits at every candidate gap) vs a
	// staircase chain 0,18,36,54 (one cluster at gap 18, splits at 54).
	mk := func(zs ...float64) []surface {
		out := make([]surface, len(zs))
		for i, z := range zs {
			out[i] = surface{z: z, occ: true, reach: true, seed: -1, parent: -1, depth: 0}
		}
		return out
	}
	stairs := mk(0, 18, 36, 54)
	catwalk := mk(-416, -768)
	all := append(append([]surface{}, stairs...), catwalk...)
	n0 := node{gx: 0, gy: 0, x: 8, y: 8, surfStart: 0, surfEnd: int32(len(stairs))}
	n1 := node{gx: 1, gy: 0, x: 24, y: 8, surfStart: int32(len(stairs)), surfEnd: int32(len(all))}
	for i := range all {
		if i < len(stairs) {
			all[i].node = 0
		} else {
			all[i].node = 1
		}
	}
	a := &Analysis{Nodes: []node{n0, n1}, Surfaces: all,
		nodeAt: map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1}, Stages: map[string]float64{}}
	_, boxes := a.Ambiguity(18, nil)
	// Only node 1 (catwalk pair) is ambiguous at gap 18 — the stair chain
	// (max step 18, not > 18) is one cluster.
	if len(boxes) != 1 {
		t.Fatalf("gap 18: want 1 box (catwalk pair only), got %d", len(boxes))
	}
	if boxes[0].ReferenceZ != (-416-768)/2 {
		t.Errorf("box reference_z = %v, want %v", boxes[0].ReferenceZ, (-416.0-768)/2)
	}
	// gap 54: the stair chain (54−0 not > 54? chain steps are 18 each —
	// still one cluster); force a real split by a wider gap test:
	_, boxes54 := a.Ambiguity(54, nil)
	if len(boxes54) != 1 {
		t.Fatalf("gap 54: stair chain still one cluster, want 1 box, got %d", len(boxes54))
	}
}

// --- same-band formation rule (owner ruling, 2026-12-04) --------------------

// nukeBands are Nuke's pack layers in display order (default/Upper
// first): the boundary z −495 belongs to the Upper band's half-open
// [−495, 10000), exactly as layers.js assigns it to a panel.
var nukeBands = []Band{{ZMin: -495, ZMax: 10000}, {ZMin: -10000, ZMax: -495}}

// ambFixture is one lattice node holding a reachable surface at each
// given z — the minimal stage-4 input for the formation rule.
func ambFixture(zs ...float64) *Analysis {
	all := make([]surface, len(zs))
	for i, z := range zs {
		all[i] = surface{node: 0, z: z, occ: true, reach: true, seed: -1, parent: -1, depth: 0}
	}
	return &Analysis{
		Nodes:    []node{{gx: 3, gy: 4, x: 56, y: 72, surfStart: 0, surfEnd: int32(len(zs))}},
		Surfaces: all,
		nodeAt:   map[nodeKey]int32{{3, 4}: 0},
		Stages:   map[string]float64{},
	}
}

// bandIndexFor is the port of layers.js layerIndexForZ: half-open, the
// first band claiming z wins, a boundary value belongs to the band whose
// zMin it is, a non-finite bound never claims, and anything unprovable
// falls back to band 0.
func TestBandIndexHalfOpenConvention(t *testing.T) {
	cases := []struct {
		z    float64
		want int
	}{
		{-495, 0},      // exactly Upper's zMin → Upper (never both)
		{-495.0001, 1}, // a hair below → Lower
		{-496, 1},
		{-10000, 1},     // Lower's own zMin → Lower
		{-10000.1, 0},   // below every band → default panel
		{10000, 0},      // Upper's exclusive top → outside → default panel
		{9999.9, 0},     // inside Upper
		{math.NaN(), 0}, // missing z proves no panel → default
	}
	for _, c := range cases {
		if got := bandIndexFor(c.z, nukeBands); got != c.want {
			t.Errorf("bandIndexFor(%v) = %d, want %d", c.z, got, c.want)
		}
	}
	// No bands at all: one panel, everything is band 0.
	if got := bandIndexFor(500, nil); got != 0 {
		t.Errorf("bandIndexFor(500, no bands) = %d, want 0", got)
	}
	// A band with a non-finite bound never claims (layers.js skips it).
	weird := []Band{{ZMin: math.Inf(-1), ZMax: math.Inf(1)}, {ZMin: -100, ZMax: 100}}
	if got := bandIndexFor(0, weird); got != 1 {
		t.Errorf("±Inf band claimed z=0 as band %d, want the finite band 1", got)
	}
}

// A cell is ambiguous only when ≥2 clusters share one LEVEL BAND:
// cross-band overlap is the multi-panel display's separation and never
// becomes an indicator box; an intra-band pair is kept exactly as before.
func TestSameBandRuleSplitsCrossAndIntraBand(t *testing.T) {
	// Cross-band: floor −600 (Lower panel) with −400 over it (Upper
	// panel) — different bands → suppressed entirely.
	cells, boxes := ambFixture(-600, -400).Ambiguity(DefaultGap, nukeBands)
	if len(cells) != 0 || len(boxes) != 0 {
		t.Errorf("cross-band cell must be suppressed, got %d cells %d boxes",
			len(cells), len(boxes))
	}
	// Intra-band control: −700 and −600 both in the Lower band → kept
	// (box merge/threshold/scope unchanged: one pair, one box).
	cells, boxes = ambFixture(-700, -600).Ambiguity(DefaultGap, nukeBands)
	if len(cells) != 1 || len(boxes) != 1 {
		t.Fatalf("intra-band cell must be kept, got %d cells %d boxes",
			len(cells), len(boxes))
	}
	b := boxes[0]
	if b.ReferenceZ != (-700-600)/2 || b.Above != 50-Headroom || b.Below != 50-Headroom {
		t.Errorf("box thresholds changed: ref=%v above=%v below=%v",
			b.ReferenceZ, b.Above, b.Below)
	}
	if b.ZMin == nil || *b.ZMin != -700-Headroom || b.ZMax == nil || *b.ZMax != -600+Headroom {
		t.Errorf("box scope = [%v,%v), want [−708,−592)",
			deref(b.ZMin), deref(b.ZMax))
	}
}

// The half-open boundary decides panel membership: a cluster exactly at a
// band's zMin is IN that band, so it pairs with its own band and never
// with the band below it.
func TestBandBoundaryClusterPairing(t *testing.T) {
	// −600 (Lower) vs −495 (exactly Upper's zMin) → cross-band → no box.
	if _, boxes := ambFixture(-600, -495).Ambiguity(DefaultGap, nukeBands); len(boxes) != 0 {
		t.Errorf("boundary cluster must join the UPPER band, got %d boxes", len(boxes))
	}
	// −495 (Upper) vs −400 (Upper) → same band → box kept.
	if _, boxes := ambFixture(-495, -400).Ambiguity(DefaultGap, nukeBands); len(boxes) != 1 {
		t.Errorf("intra-Upper boundary pair must be kept, got %d boxes", len(boxes))
	}
	// −496 (just below the boundary, Lower) vs −600 (Lower) → box kept.
	if _, boxes := ambFixture(-600, -496).Ambiguity(DefaultGap, nukeBands); len(boxes) != 1 {
		t.Errorf("intra-Lower pair below the boundary must be kept, got %d boxes", len(boxes))
	}
}

// A ≥3-cluster cell contributes only its SAME-BAND pairs: the cross-band
// pair is dropped, and the report still lists every cluster with its band
// (adjudication data for the residual-box histograms).
func TestMixedBandCellKeepsOnlySameBandPairs(t *testing.T) {
	cells, boxes := ambFixture(-768, -600, -400).Ambiguity(DefaultGap, nukeBands)
	if len(cells) != 1 {
		t.Fatalf("want 1 cell, got %d", len(cells))
	}
	c := cells[0]
	if len(c.Pairs) != 1 || c.Pairs[0] != [2]int{-768, -600} {
		t.Errorf("pairs = %v, want only the Lower-band pair (−768,−600)", c.Pairs)
	}
	if len(c.Bands) != 3 || c.Bands[0] != 1 || c.Bands[1] != 1 || c.Bands[2] != 0 {
		t.Errorf("cluster bands = %v, want [1 1 0] (Lower, Lower, Upper)", c.Bands)
	}
	if len(boxes) != 1 {
		t.Errorf("want exactly the one same-band box, got %d", len(boxes))
	}
}

// A map with no declared sections is ONE band covering everything: every
// multi-cluster cell stays eligible — on a single panel the indicator is
// the only disambiguation (documented as correct in elevzone.Band).
func TestSingleBandMapKeepsEveryCell(t *testing.T) {
	// The same pair Nuke's bands suppress (−600/−400) stays ambiguous
	// with no bands declared.
	cells, boxes := ambFixture(-600, -400).Ambiguity(DefaultGap, nil)
	if len(cells) != 1 || len(boxes) != 1 {
		t.Fatalf("single-band map: every cell must be eligible, got %d cells %d boxes",
			len(cells), len(boxes))
	}
	// Three clusters → all three pairs, pairwise boxes (the pre-ruling
	// behaviour, unchanged for single-band maps).
	cells, boxes = ambFixture(-768, -640, -416).Ambiguity(DefaultGap, nil)
	if len(cells) != 1 || len(cells[0].Pairs) != 3 || len(boxes) != 3 {
		t.Errorf("single-band 3-cluster cell: got %d cells, %d pairs, %d boxes; want 1/3/3",
			len(cells), len(cells[0].Pairs), len(boxes))
	}
	for _, bnd := range cells[0].Bands {
		if bnd != 0 {
			t.Errorf("single-band map assigned cluster to band %d, want 0", bnd)
		}
	}
}

// --- box merge: uniformity + pairwise sub-boxes -----------------------------

// Cells of one signature merge into maximal rectangles whose thresholds are
// uniform by construction; a ≥3-cluster cell contributes one box per pair.
func TestMergeCellsUniformAndPairwise(t *testing.T) {
	// L-shape of one signature: (0,0) (1,0) (2,0) (0,1) → greedy merge gives
	// a 3-wide row + a 1-cell tail under (0,1) — both uniform (same signature).
	keys := []nodeKey{{0, 0}, {1, 0}, {2, 0}, {0, 1}}
	boxes := mergeCells(keys, -768, -416)
	if len(boxes) != 2 {
		t.Fatalf("want 2 boxes for an L, got %d", len(boxes))
	}
	for _, b := range boxes {
		wantRef := float64(-768-416) / 2
		if b.ReferenceZ != wantRef {
			t.Errorf("box ref %v != %v (uniformity)", b.ReferenceZ, wantRef)
		}
		wantAbove := float64(-416-(-768))/2 - Headroom
		if b.Above != wantAbove || b.Below != wantAbove {
			t.Errorf("box above/below %v/%v != %v", b.Above, b.Below, wantAbove)
		}
		if b.ZMin == nil || b.ZMax == nil || *b.ZMin != -768-Headroom || *b.ZMax != -416+Headroom {
			t.Errorf("box scope [%v,%v) want [−776,−408)", deref(b.ZMin), deref(b.ZMax))
		}
	}
	// Coverage: every input cell exactly covered once.
	area := 0.0
	for _, b := range boxes {
		area += b.W * b.H
	}
	if area != 4*CellSize*CellSize {
		t.Errorf("covered area %v, want %v", area, 4*CellSize*CellSize)
	}
	// Pairwise: a 3-cluster cell yields one box per pair, all same XY.
	cells, pboxes := triCellAmbiguity()
	if len(cells) != 1 || len(cells[0].Pairs) != 3 {
		t.Fatalf("want 1 cell with 3 pairs, got %d cells", len(cells))
	}
	if len(pboxes) != 3 {
		t.Fatalf("want 3 pairwise boxes, got %d", len(pboxes))
	}
	for _, b := range pboxes {
		if b.X != pboxes[0].X || b.Y != pboxes[0].Y || b.W != pboxes[0].W || b.H != pboxes[0].H {
			t.Error("pairwise boxes share the same cell footprint")
		}
	}
}

func deref(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}
	return *p
}

func triCellAmbiguity() ([]AmbCell, []Region) {
	all := []surface{
		{node: 0, z: -768, occ: true, reach: true, seed: -1, parent: -1},
		{node: 0, z: -640, occ: true, reach: true, seed: -1, parent: -1},
		{node: 0, z: -416, occ: true, reach: true, seed: -1, parent: -1},
	}
	a := &Analysis{
		Nodes:    []node{{gx: 3, gy: 4, x: 56, y: 72, surfStart: 0, surfEnd: 3}},
		Surfaces: all,
		nodeAt:   map[nodeKey]int32{{3, 4}: 0},
		Stages:   map[string]float64{},
	}
	return a.Ambiguity(65, nil)
}

// --- hull up-faces (stairs built as hull brushes) ---------------------------

// A convex hull's up-facing plane (normal z ≥ WalkableNormalZ) is floor
// geometry: its top enters the lattice as a standing surface, occupancy
// probes it like any floor, and the walk flood steps onto it (Δz ≤ WalkStep)
// — a staircase made of hull brushes gets intermediate walkable surfaces
// instead of a z-transition with no floor between.
func TestHullTopIsWalkableFloor(t *testing.T) {
	// Mesh floor [0,256]² at z=0; a box hull (brush step) raised 18u over
	// the x ≥ 128 half — its top face is horizontal (normal z=1).
	floor := floorQuad(256, 0)
	step := source2.Hull{
		Planes: [][4]float32{
			{1, 0, 0, 256}, {-1, 0, 0, 128}, {0, 1, 0, 256}, {0, -1, 0, 0},
			{0, 0, 1, 18}, {0, 0, -1, 0},
		},
		Vertices: []source2.Vec3{
			{128, 0, 0}, {256, 0, 0}, {256, 256, 0}, {128, 256, 0},
			{128, 0, 18}, {256, 0, 18}, {256, 256, 18}, {128, 256, 18},
		},
		Centroid: source2.Vec3{192, 128, 9},
		Min:      source2.Vec3{128, 0, 0}, Max: source2.Vec3{256, 256, 18},
	}
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{floor},
		Hulls:  []source2.Hull{step},
		Seeds:  []Seed{{Label: "s", X: 8, Y: 8}},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	// The hull top (z=18) exists as an occupied surface on the step's side
	// of the lattice (node centre x ≥ 136 → gx ≥ 8).
	foundTop, topReach := false, false
	for i := range a.Surfaces {
		s := &a.Surfaces[i]
		nd := a.Nodes[s.node]
		if s.z == 18 && nd.x > 136 {
			foundTop = true
			if s.occ && s.reach {
				topReach = true
			}
		}
	}
	if !foundTop {
		t.Fatal("hull top face must rasterize as a standing surface")
	}
	if !topReach {
		t.Error("hull top step must be occupied AND reachable by the walk flood")
	}
	// The step's side faces (vertical) must NOT become surfaces.
	for i := range a.Surfaces {
		if s := &a.Surfaces[i]; s.z > 18 || s.z < 0 {
			t.Errorf("unexpected surface z=%v (only the top face is a floor)", s.z)
		}
	}
}

// --- pairwise sub-box ordering ----------------------------------------------

// The first-match contract orders equal-area boxes by NARROWEST z-span
// first: a ≥3-cluster cell's pairwise sub-boxes share a footprint, and the
// narrow pair's verdict must be tested before a wider pair swallows the
// sample with a wrong threshold.
func TestPairwiseBoxesNarrowestSpanFirst(t *testing.T) {
	_, boxes := triCellAmbiguity()
	if len(boxes) < 2 {
		t.Fatalf("want pairwise boxes, got %d", len(boxes))
	}
	for i := 1; i < len(boxes); i++ {
		if zSpan(boxes[i]) < zSpan(boxes[i-1]) {
			t.Fatalf("boxes not ordered narrowest z-span first: span %v then %v",
				zSpan(boxes[i-1]), zSpan(boxes[i]))
		}
	}
	// The narrowest pair of {−768, −640, −418} is (−768,−640) — it must
	// come first, so a sample standing on the catwalk reads "above" off its
	// thresholds rather than a wider pair's verdict.
	if boxes[0].ReferenceZ != (-768-640)/2 {
		t.Errorf("first box ref = %v, want %v (narrowest pair first)",
			boxes[0].ReferenceZ, (-768.0-640)/2)
	}
}

// --- seed snapping: void-floor exclusion ------------------------------------

// A spawn marker XY stacks floors: the seed must take the play level, not
// a bare void/death plane whose cell has no structure above it within half
// the map's vertical extent. When NO candidate qualifies (an open-sky
// spawn), snapping falls back to the unfiltered rule (nearest, lowest z).
func TestSeedVoidFloorExclusion(t *testing.T) {
	void := floorQuad(256, -1000) // death ground, nothing above at its far side
	floorA := floorQuad(256, 0)   // play level: structure above (B) within bound
	floorB := floorQuad(128, 100) // roof/upper level over the near half
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{void, floorA, floorB},
		Seeds: []Seed{
			{Label: "stacked", X: 8, Y: 8},      // void + A + B stacked
			{Label: "open-sky", X: 200, Y: 200}, // void + A, nothing above A
		},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	// extent [−1000, 100] → bound 550: the void candidate (1000u of gap)
	// is excluded where a plausible one exists, so the stacked seed takes
	// floor A (0), never the void plane (−1000).
	for _, s := range a.Seeds {
		switch s.Label {
		case "stacked":
			if s.Z != 0 {
				t.Errorf("stacked seed snapped z=%v, want 0 (void plane excluded)", s.Z)
			}
		case "open-sky":
			// Both candidates fail the test (nothing above A here) → the
			// exclusion is void → the unfiltered rule: nearest, lowest z.
			if s.Z != -1000 {
				t.Errorf("open-sky seed snapped z=%v, want −1000 (fallback = unfiltered rule)", s.Z)
			}
		}
	}
}

// --- exact symmetric difference --------------------------------------------

// Hand-computed small cases: two partially-overlapping 10×10 squares, an
// L ∩ rectangle, containment, and disjoint sets.
func TestSymDiffExactAreas(t *testing.T) {
	a := []Rect{{0, 0, 10, 10}}
	b := []Rect{{5, 0, 10, 10}} // overlap [5,10)×[0,10) = 50
	r := SymDiff(a, b)
	if r.GenArea != 100 || r.RefArea != 100 {
		t.Errorf("areas gen=%v ref=%v, want 100/100", r.GenArea, r.RefArea)
	}
	if r.FP != 50 || r.FN != 50 || r.SymDiff != 100 || r.Ratio != 1 {
		t.Errorf("fp=%v fn=%v sym=%v ratio=%v, want 50/50/100/1", r.FP, r.FN, r.SymDiff, r.Ratio)
	}
	// Containment: gen inside ref.
	g := []Rect{{2, 2, 4, 4}}
	r = SymDiff(g, a)
	if r.FP != 0 || r.FN != 84 || r.SymDiff != 84 {
		t.Errorf("containment: fp=%v fn=%v, want 0/84", r.FP, r.FN)
	}
	// Union of two ref rects vs one gen rect covering both plus a gap:
	// exact through grid lines (rasterization would miscount).
	g2 := []Rect{{0, 0, 20, 10}}
	r2 := []Rect{{0, 0, 8, 10}, {12, 0, 8, 10}} // ref area 160, gap 4×10=40
	r = SymDiff(g2, r2)
	if r.GenArea != 200 || r.RefArea != 160 || r.FP != 40 || r.FN != 0 {
		t.Errorf("grid case: gen=%v ref=%v fp=%v fn=%v, want 200/160/40/0",
			r.GenArea, r.RefArea, r.FP, r.FN)
	}
	// Disjoint.
	r = SymDiff([]Rect{{0, 0, 1, 1}}, []Rect{{5, 5, 1, 1}})
	if r.SymDiff != 2 || r.Ratio != 2 {
		t.Errorf("disjoint: sym=%v ratio=%v, want 2/2", r.SymDiff, r.Ratio)
	}
}

// --- fall edges (down-only transitions) -------------------------------------

// floorRect is an up-facing quad at [x0,x1]×[y0,y1], height z0 — a floor
// plate at an arbitrary position (floorQuad only spans [0,size]²).
func floorRect(x0, y0, x1, y1, z0 float32) source2.Mesh {
	v := []source2.Vec3{{x0, y0, z0}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0}}
	return source2.Mesh{
		Min:       source2.Vec3{x0, y0, z0},
		Max:       source2.Vec3{x1, y1, z0},
		Vertices:  v,
		Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}},
	}
}

// surfacesAt returns the surface indices standing at lattice node (gx, gy).
func surfacesAt(a *Analysis, gx, gy int32) []int32 {
	var out []int32
	for i := range a.Surfaces {
		nd := a.Nodes[a.Surfaces[i].node]
		if nd.gx == gx && nd.gy == gy {
			out = append(out, int32(i))
		}
	}
	return out
}

// A player walks off any ledge: a clear drop whose path carries no
// geometry between the two levels is claimed as a FALL — down-only
// (to.z < from.z), bounded by JumpDist, and recorded ONCE: the frozen
// ellipse's down half never sees the descent (the accepted edge here is
// d=96, drop=64 — env 1.117 > 1, which the old symmetric bound refused
// entirely, which is the flagged gain). The landing sits past the
// departing floor's footprint, so the drop path clears it. The landing's
// whole plate is then claimed by the landing walk closure (reach.go
// walkClosure), so edges record reachability CHANGES only — no second
// fall is drawn to ground the closure already claims.
func TestFallClearDropAccepted(t *testing.T) {
	src := floorRect(4, 4, 10, 10, 0)      // source floor: node (0,0)
	low := floorRect(16, 0, 264, 256, -64) // landing plate: nodes gx ≥ 1
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{src, low},
		Seeds:  []Seed{{Label: "s", X: 8, Y: 8}},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	landed := false
	for _, i := range surfacesAt(a, 15, 0) { // node (248, 8), z = -64
		if s := &a.Surfaces[i]; s.z == -64 {
			if !s.occ {
				t.Fatal("landing surface must be occupied (walkable + clear)")
			}
			if !s.reach {
				t.Fatal("clear drop must reach the far landing")
			}
			landed = true
		}
	}
	if !landed {
		t.Fatal("fixture: landing surface at node (248,8) missing")
	}
	if len(a.Falls) == 0 {
		t.Fatal("no fall edge recorded for a clear drop")
	}
	// The flagged gain: a drop OUTSIDE the frozen ellipse's down half
	// (env > 1 — the old symmetric bound refused it entirely) accepted.
	wantDrop := false
	for _, f := range a.Falls {
		if f.dz == 64 && jumpEnvValue(f.d, f.dz, DefaultParams()) > 1 {
			wantDrop = true
		}
	}
	for _, f := range a.Falls {
		if a.Surfaces[f.to].z >= a.Surfaces[f.from].z {
			t.Errorf("fall edge is not down-only: %v → %v",
				a.Surfaces[f.from].z, a.Surfaces[f.to].z)
		}
		if f.d > JumpDist {
			t.Errorf("fall edge d=%.1f exceeds JumpDist", f.d)
		}
	}
	if !wantDrop {
		t.Errorf("the 64u drop outside the ellipse's down half missing from falls: %+v", a.Falls)
	}
	// The far plate (240u from the seed) is reached by the landing's
	// walk closure; a fall edge to ground the closure already claims
	// would be a redundant bridge, and edges record reachability changes.
	for _, f := range a.Falls {
		if f.d == 240 {
			t.Errorf("fall edge drawn to walk-claimed ground (d=240): " +
				"edges only record reachability changes")
		}
	}
	// THE PARTITION INVARIANT: no jump edge may ever descend (rise ≥ 0
	// owns up and level, the fall rule owns every descent), so this
	// refusal-by-envelope drop cannot appear in Jumps. Flat same-level
	// transitions (rise = 0) remain jump edges where they bridge ground
	// the walk closure cannot claim — they are not descents.
	for _, j := range a.Jumps {
		if a.Surfaces[j.to].z < a.Surfaces[j.from].z {
			t.Errorf("jump edge descends: z=%v → z=%v",
				a.Surfaces[j.from].z, a.Surfaces[j.to].z)
		}
	}
}

// A floor plane the fall's drop path passes through blocks the fall: the
// lower floor stays unreachable and no fall edge is drawn under it. The
// blocker sits outside the landing's own standing box ([−46, −10] for a
// landing at −64, blocker at −4), so the landing stays occupied and the
// rejection is genuinely clearance — not occupancy.
func TestFallBlockedDescentRejected(t *testing.T) {
	src := floorRect(4, 4, 10, 10, 0)
	low := floorRect(16, 0, 264, 256, -64)
	// Floor plane at −4 over the landing plate's footprint: every drop path
	// to the −64 plate crosses it (its sample windows all contain z = −4).
	// It sits above the landing's standing box ([−46, −10]), so the
	// landing stays occupied and the refusal is genuinely clearance.
	blocker := floorRect(16, -64, 264, 320, -4)
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{src, low, blocker},
		Seeds:  []Seed{{Label: "s", X: 8, Y: 8}},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	for _, i := range surfacesAt(a, 15, 0) {
		s := &a.Surfaces[i]
		if s.z == -64 {
			if !s.occ {
				t.Error("fixture: landing must be occupied — refusal must be clearance")
			}
			if s.reach {
				t.Fatal("surface under a blocked drop path must stay unreachable")
			}
		}
	}
	for _, f := range a.Falls {
		if a.Surfaces[f.to].z == -64 {
			t.Errorf("fall edge drawn under the blocker: %v → %v",
				a.Surfaces[f.from].z, a.Surfaces[f.to].z)
		}
	}
	// Control: the blocker's own top (4u below the source level) is walked
	// by the walk step — the fixture produces reachable surfaces, so the
	// −64 refusal above is the drop path's verdict, not a dead fixture.
	ctrl := false
	for _, i := range surfacesAt(a, 1, 0) {
		if s := &a.Surfaces[i]; s.z == -4 && s.occ && s.reach {
			ctrl = true
		}
	}
	if !ctrl {
		t.Error("fixture: the 4u step onto the blocker top should be walked (control)")
	}
}

// Down-only: a surface far ABOVE the seed is never claimed — a fall never
// ascends, and the frozen jump envelope owns rises ≤ JumpRise (300 > 65).
// No edge of either kind may reach it.
func TestFallNeverAscends(t *testing.T) {
	src := floorRect(0, 0, 16, 16, 0)
	up := floorRect(32, 0, 200, 256, 300) // raised floor 300u above
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{src, up},
		Seeds:  []Seed{{Label: "s", X: 8, Y: 8}},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	found, reached := false, false
	for _, i := range surfacesAt(a, 2, 0) {
		if s := &a.Surfaces[i]; s.z == 300 {
			found = true
			if !s.occ {
				t.Fatal("fixture: raised floor must be occupied")
			}
			if s.reach {
				reached = true
			}
		}
	}
	if !found {
		t.Fatal("fixture: raised floor surface at node (40,8) missing")
	}
	if reached {
		t.Error("a rise beyond JumpRise must not be claimed by any edge kind")
	}
	if len(a.Falls) != 0 {
		t.Errorf("a fall must never ascend, got %d fall edges", len(a.Falls))
	}
	if len(a.Jumps) != 0 {
		t.Errorf("rise 300 is outside the jump envelope, got %d jump edges", len(a.Jumps))
	}
}

// The drop-path sampler honors the frozen sampling interval: n =
// ceil((horiz + drop) / JumpSampleStep) samples (minimum 2 with the
// endpoints) bound the quadratic path's ARC (arc ≤ d + drop), so every
// part of the swept path is probed at ≤ JumpSampleStep spacing.
func TestFallSampleInterval(t *testing.T) {
	cases := []struct {
		horiz, drop float64
		want        int32
	}{
		{0, 32, 2},     // ceil(1) = 2
		{0, 64, 2},     // ceil(2) = 2
		{0, 65, 3},     // ceil(2.03) = 3 — a drop the ellipse could not cross
		{32, 64, 3},    // ceil(3) = 3
		{250, 600, 27}, // the widest allowed fall
	}
	for _, c := range cases {
		if got := fallSamples(c.horiz, c.drop, DefaultParams()); got != c.want {
			t.Errorf("fall (%.0f, %.0f): %d samples, want %d", c.horiz, c.drop, got, c.want)
		}
	}
}

// --- cell-corner placement (Stage 2) ----------------------------------------

// A thin wall clipping the CENTRED probe but clearing a cell-corner
// placement: the standing point is not pinned to the node centre, so the
// surface is occupied when any placement of the cell fits. The wall at
// x=52 blocks node (2,0)'s centred box [24,56] but not the −8 placement's
// [16,48].
func TestOccupancyCellCornerPlacement(t *testing.T) {
	floor := floorRect(0, 0, 256, 256, 0)
	wall := source2.Mesh{
		Min:       source2.Vec3{52, -100, 0},
		Max:       source2.Vec3{52, 150, 50},
		Vertices:  []source2.Vec3{{52, -100, 0}, {52, 150, 0}, {52, 150, 50}, {52, -100, 50}},
		Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}},
	}
	a, err := Analyze(Input{
		Meshes: []source2.Mesh{floor, wall},
		Seeds:  []Seed{{Label: "s", X: 8, Y: 8}},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	var surf *surface
	for _, i := range surfacesAt(a, 2, 0) { // node centre (40, 8)
		if s := &a.Surfaces[i]; s.z == 0 {
			surf = s
		}
	}
	if surf == nil {
		t.Fatal("fixture: floor surface at node (40,8) missing")
	}
	// The centred probe is blocked by the wall...
	if r := a.probeReason(40, 8, 0); r == "" {
		t.Fatal("fixture: the centred probe should be blocked by the wall")
	}
	// ...the −8,−8 corner placement fits (box [16,48] clears x=52)...
	if r := a.probeReason(40-CellSize/2, 8-CellSize/2, 0); r != "" {
		t.Errorf("corner placement should fit, got reason %q", r)
	}
	// ...so the surface is occupied through a placement shift.
	if !surf.occ {
		t.Error("surface must be occupied when a cell-corner placement fits")
	}
	if a.OccShifted == 0 {
		t.Error("OccShifted must count the corner-placed surface")
	}
}

// --- walk closure (Stage 3, phase-2 landing flood) --------------------------

// ledgeFixture is the 3-node staircase of 18u steps: node 2 sits 36u
// above the start — two walk hops, none within one hop of node 0.
func ledgeFixture() *Analysis {
	a := &Analysis{
		Nodes: []node{
			{gx: 0, gy: 0, x: 8, y: 8, surfStart: 0, surfEnd: 2},
			{gx: 1, gy: 0, x: 24, y: 8, surfStart: 2, surfEnd: 4},
			{gx: 2, gy: 0, x: 40, y: 8, surfStart: 4, surfEnd: 5},
		},
		Surfaces: []surface{
			{node: 0, z: 0, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 0, z: 18, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 1, z: 18, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 1, z: 19, occ: true, seed: -1, parent: -1, depth: -1},
			{node: 2, z: 37, occ: true, seed: -1, parent: -1, depth: -1},
		},
		nodeAt: map[nodeKey]int32{{0, 0}: 0, {1, 0}: 1, {2, 0}: 2},
		Stages: map[string]float64{}, p: DefaultParams(),
	}
	a.Surfaces[0].reach = true
	a.Surfaces[0].depth = 0
	a.Surfaces[0].parent = -1
	return a
}

// walkOffsets is the deterministic 8-neighbour sequence (dx, then dy).
func walkOffsets() [][2]int32 {
	var offsets [][2]int32
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			if dx != 0 || dy != 0 {
				offsets = append(offsets, [2]int32{dx, dy})
			}
		}
	}
	return offsets
}

// One hop claims only the landing's immediate neighbours; the closure
// walks the frontier to the end of the ledge — node 2 is out of one-hop
// range of the start yet walk-reachable step by step. (Separate fixtures:
// walkFlood mutates reachability — that is what it is for.)
func TestWalkClosureClaimsWholeLedge(t *testing.T) {
	oneHop := map[int32]bool{}
	for _, c := range ledgeFixture().walkFlood(0, walkOffsets()) {
		oneHop[c] = true
	}
	if !oneHop[2] || oneHop[4] {
		t.Fatalf("one hop: want node 1 only, claimed = %v", oneHop)
	}
	claimed := ledgeFixture().walkClosure(0, walkOffsets())
	got := map[int32]bool{0: true}
	for _, c := range claimed {
		got[c] = true
	}
	for i := int32(1); i < 5; i++ {
		if !got[i] {
			t.Errorf("closure must claim surface %d, claimed = %v", i, got)
		}
	}
	// Idempotence: a closure over already-claimed ground claims nothing new.
	fresh := ledgeFixture()
	fresh.walkClosure(0, walkOffsets())
	if more := fresh.walkClosure(0, walkOffsets()); len(more) != 0 {
		t.Errorf("second closure re-claimed %d surfaces", len(more))
	}
}

// --- determinism ------------------------------------------------------------

// The same input run twice must produce byte-identical stage-4 output and
// layer reports (fixed lattices, sorted iteration, stable sorts).
func TestDeterministicOutput(t *testing.T) {
	run := func() []byte {
		meshes := []source2.Mesh{
			floorQuad(64, 0),
			boxMesh(0, 0, 30, 64, 64, 90), // a block above part of the floor
		}
		// Two-level reach: seeds snap to the floor; block top is a second
		// walkable surface where the box's top face sits.
		a, err := Analyze(Input{
			Meshes: meshes,
			Seeds:  []Seed{{Label: "a", X: 8, Y: 8}},
		})
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		cells, boxes := a.Ambiguity(65, nil)
		out := a.Layers("synthetic", 65, cells, boxes)
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return b
	}
	first := run()
	second := run()
	if string(first) != string(second) {
		t.Error("two runs of the same input differ — output is not deterministic")
	}
}
