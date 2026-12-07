// Package elevzone generates elevation_regions boxes (the replay's
// above/below indicator regions in a map pack's meta.json) from a map's
// physics geometry. It is the prototype of the geometry pipeline: walkable
// surfaces → occupancy → reachability → ambiguity boxes, evaluated against
// the hand-authored reference zones by exact symmetric difference.
//
// The pipeline is PURE and DETERMINISTIC: fixed lattices, sorted iteration,
// stable sorts — identical input yields byte-identical output (pinned by a
// test). Every constant below carries the gameplay basis it comes from;
// there are deliberately NO map-specific parameters or branches anywhere in
// this package (owner rule: generic geometry only).
//
// Stages (the design spec is the phase-1 assessment in WORKING-DOC.md):
//
//  1. Walkable triangles (face normal z ≥ 0.7) flood-filled into connected
//     patches over shared edges.
//  2. Occupancy: a 16-unit world lattice; per node per surface under it, a
//     32×32 crouch box (32 wide, 54 tall) above the standing point is tested
//     against the triangle meshes AND the convex hulls (brush clip geometry —
//     both block player space). Occupied = walkable floor + free clearance.
//  3. Reachability: BFS from spawn/bomb-site seeds over walk edges (8-neighbour,
//     |Δz| ≤ step), jump edges (coupled quarter-ellipse envelope, rise ≥ 0
//     only) and fall edges (down-only, any drop depth — the descent column
//     swept with the crouch box). Occupied but unreachable surfaces are
//     recorded separately — occupancy is not reachability.
//  4. Ambiguity → boxes: per cell, the reachable standing z's are clustered
//     and partitioned by level band (the pack's layers[]); a cell with ≥2
//     clusters in ONE band is ambiguous — cross-band overlap is the
//     multi-panel display's separation, never a box — cells merge greedily
//     into axis-aligned boxes with uniform thresholds, and z_min/z_max
//     scope each box to the span of its own clusters.
package elevzone

import (
	"math"
	"sort"
	"time"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Gameplay constants. Each names the bound it is derived from — none is
// tunable per map.
const (
	// CellSize is the world lattice spacing: HALF the player hull width, so
	// two adjacent nodes can never both be occupied inside one player's
	// footprint.
	CellSize = 16
	// PlayerWidth is the player hull's width (32 = 2×CellSize). Nodes snap
	// seeds within 2× this width.
	PlayerWidth = 32
	// CrouchHeight is the crouch hull height: the clearance box above a
	// standing point is PlayerWidth × PlayerWidth × CrouchHeight.
	CrouchHeight = 54
	// StepHeight is sv_stepsize (CS2.md "Player step height"): the highest
	// obstruction a player walks over without jumping. It forms a RESERVED
	// BAND [z, z+StepHeight] above every standing point: clearance probes test
	// only [z+StepHeight, z+CrouchHeight]. This is what lets a walkable slope
	// (its in-footprint rise is at most CellSize·tan(arccos(WalkableNormalZ))
	// ≈ 15.7u < StepHeight) and a staircase riser (≤ StepHeight) be stood on
	// rather than read as obstruction — while a ledge, wall or ceiling topping
	// out above the band still blocks.
	StepHeight = 18
	// WalkableNormalZ is the minimum face-normal z (arccos(0.7) ≈ 45.6°) —
	// the owner-given walkable-slope bound.
	WalkableNormalZ = 0.7
	// WalkStep is the walk-edge bound: a step up to StepHeight is walked
	// without jumping.
	WalkStep = 18
	// JumpDist is the long-jump horizontal bound (250u) — the coupling term
	// of the jump envelope: (d/JumpDist)² + (rise/Rise(d))² ≤ 1. It is
	// also the CONSTANT horizontal bound of a fall: a real drop's horizontal
	// travel (exit speed × fall time) grows with depth, so freezing it at
	// the one existing horizontal gameplay bound never grants a descent
	// more reach than a jump and adds no new tunable (see reach.go).
	JumpDist = 250
	// JumpRise is the STATIONARY crouch-jump vertical bound (65u): the
	// owner-given crouch-jump max, scoped by the owner on 2026-12-05 —
	// "the max height is for a stationary vertical crouch jump" — to the
	// stationary case only (horizontal travel within StationaryJumpHoriz:
	// mounting a tall ledge from beside it). It also remains the absolute
	// rise cap every jump edge is pre-checked against. The envelope is a
	// quarter ELLIPSE through the case's bounds, never an independent
	// rectangle (owner rule), and applies to UP transitions only: every
	// descent is a fall edge (the envelope's lower half is deliberately
	// dead — see reach.go).
	JumpRise = 65
	// NormalJumpRise is the MOVING-jump vertical bound (56u): a normal
	// (non-crouch) jump's maximum height. Ruling basis: owner, 2026-12-05
	// — "normal jumps have a max height of 56 units (without crouching)" —
	// corroborated by awpy/cs2-nav's measured constants (JUMP_HEIGHT
	// 55.83 / CROUCH_JUMP_HEIGHT 66.02, CS2.md "Player step height").
	// Measured across the ten-map corpus before adopting: 2 edges have
	// horizontal ≤ StationaryJumpHoriz at all and NONE of them rise above
	// NormalJumpRise, so the stationary carve-out changes no edge today —
	// the bite is the moving ellipse (2,742 of 6,836 recorded jump bridges
	// fell outside it), exactly the over-tuned population the owner
	// flagged.
	NormalJumpRise = 56
	// StationaryJumpHoriz is the horizontal extent of the stationary jump
	// case: within one cell (CellSize) of standing still — the owner's
	// "zero/within-cell horizontal".
	StationaryJumpHoriz = CellSize
	// JumpSampleStep is the clearance-sampling interval along a jump
	// trajectory or a fall's descent column: at most one player width
	// between samples.
	JumpSampleStep = 32
	// SeedSnap is how far (world units, horizontally) a spawn/site seed may
	// be from an occupied node before it counts as failed: 2× player width.
	SeedSnap = 64
	// Headroom is the threshold headroom: above/below are half the gap
	// MINUS this (frontend/public/maps/README.md "half the gap minus
	// headroom"). Reverse-engineered from the hand-authored Nuke boxes, all
	// three of which are exactly gap/2 − 8 (Rafter −128/−392 → 132−8 = 124;
	// Catwalk −640/−768 → 64−8 = 56; box[0] → 70−8 = 62), so 8 is the hand
	// convention's value. It is also the z-scope pad so both standing
	// surfaces are always inside [z_min, z_max).
	Headroom = 8
	// ZQuantum quantizes clustered standing z's to whole world units — the
	// granularity hand boxes use (every bundled reference_z/above/below is
	// integral) and what makes thresholds UNIFORM across a merged box.
	ZQuantum = 1.0
	// SurfaceDedupe merges surface candidates found at one node closer than
	// this (world units): below any real geometry separation (float32
	// barycentric noise is ~1e-4 here), so shared triangle edges do not
	// double-count one plane.
	SurfaceDedupe = 0.01
	// seedCellPad widens... (unused) — kept out deliberately.
)

// GapCandidates are the a-priori clustering-gap candidates for stage 4, each
// a gameplay bound (step / crouch hull / crouch-jump / standing height); the
// selection among them is model selection by symmetric-difference evaluation,
// then frozen as the documented default.
var GapCandidates = []int{18, 54, 65, 72}

// DefaultGap is the FROZEN stage-4 clustering gap (world units): 65, the
// crouch-jump bound, selected in Phase 2 among the a-priori candidates by
// Nuke inspection + the sample replay + the symmetric-difference table,
// then documented — never tuned per map.
//
// The table (cs2find zones --all; exact symmetric difference, sums over the
// six reference maps; the algorithm exercised on all 10 maps):
//
//	gap  aggregate sym/ref   gen area    FP          FN
//	18   1.5863             3,188,992   2,445,310   2,158,786
//	54   1.5863             3,188,992   2,445,310   2,158,786
//	65   1.4551             2,808,320   2,064,638   2,158,786
//	72   1.1993             2,059,264   1,318,910   2,162,114
//
// Why 65 despite 72's lower ratio — the ratio is an INVESTIGATION AID, not
// the optimization target (owner rule), and Nuke's cluster structure shows
// what 72's extra FP reduction is made of:
//
//   - The cell-cluster separations on Nuke run in bands: 60–69u (2,775
//     cells — the Heaven-class band: surfaces one intra-level step apart,
//     the exact "same broad level, different elevation" case the owner
//     requires zones to handle), 128u (catwalk-over-floor), 210–220u,
//     260–380u (rafter-class), 650–700u (stacked floors).
//   - Gap 72 chains the whole 60–69u band into single clusters: every
//     Heaven-class ambiguity on Nuke disappears (its 73 removed Nuke boxes
//     are worth −733k FP — that is where 72 "wins"). The hand reference
//     never walked those spots (12 boxes, all ≥128u pairs), so the
//     symmetric difference counts genuine intra-level ambiguity as error
//     against an admittedly incomplete reference.
//   - Gap 65 keeps every pair the owner's requirement needs: Nuke's cells
//     in that band separate 66–69u (gaps 18/54/65 give byte-identical Nuke
//     output, so nothing there separates at ≤65), which is > 65 — split —
//     but ≤ 72 — chained. It still cuts
//     the 55–65u near-pair artifacts that inflate gap 54 on inferno (278 →
//     138 boxes, ratio 2.4464 → 1.1593) and mirage (221 → 197).
//   - Gaps 18 and 54 are indistinguishable on the table (identical
//     aggregate areas, identical box counts on every map but train, 866 vs
//     859 — same cells, different partition), so the real choice is
//     54 vs 65 vs 72: 65 wins on the aid table among the choices that keep
//     intra-level ambiguity, and 72 is rejected on the owner's constraint,
//     not on the ratio.
//   - The 50 transcribed Nuke setpos samples score identically at all four
//     gaps (16/50 — every miss is a reachability gap, not gap-dependent),
//     so samples do not discriminate.
//
// If a future phase re-opens this: the decision point is whether the
// 60–69u band is Heaven-class surfaces (keep 65) or duplicate-surface
// artifacts (72 is then justified) — adjudicate from the layers report's
// cluster z's, not from the ratio.
var DefaultGap = 65

// Params are the tunable mesh-derivation parameters — the meshlab dev
// tool's surface (cs2find meshlab) for tuning the reachability bounds
// visually. Every field's zero value means "the documented default above",
// so Params{} (or a nil *Params on Input) resolves to exactly today's
// frozen behavior: production Analyze output is byte-identical with the
// option off (pinned by TestParamsDefaultMatchesFrozenBehavior).
//
// The constants above stay THE documented defaults and the rule text;
// Params is the knob set over them, never a map-specific branch. The
// lattice spacing (CellSize) is deliberately NOT tunable: the rasterizer,
// clearance placements and stage-4's region math all derive from it, so
// changing it is a re-derivation, not a bound (the meshlab tool shows it
// fixed at 16).
type Params struct {
	// PlayerWidth / CrouchHeight shape the clearance box (32 / 54).
	PlayerWidth  float64 `json:"player_width"`
	CrouchHeight float64 `json:"crouch_height"`
	// StepHeight is the reserved step band (18); WalkStep the walk-edge
	// Δz bound (18). Kept separate — they are two rulings that happen to
	// share today's value.
	StepHeight float64 `json:"step_height"`
	WalkStep   float64 `json:"walk_step"`
	// WalkableNormalZ is the face-normal z floor (0.7).
	WalkableNormalZ float64 `json:"walkable_normal_z"`
	// JumpDist is the long-jump horizontal bound (250) and, as today,
	// the constant horizontal bound of a fall and the jump hash cell.
	JumpDist float64 `json:"jump_dist"`
	// JumpRise is the stationary crouch-jump rise bound (65);
	// NormalJumpRise the moving-jump bound (56); StationaryJumpHoriz the
	// horizontal extent of the stationary case (defaults to CellSize).
	JumpRise            float64 `json:"jump_rise"`
	NormalJumpRise      float64 `json:"normal_jump_rise"`
	StationaryJumpHoriz float64 `json:"stationary_jump_horiz"`
	// JumpSampleStep is the clearance-sampling interval (32).
	JumpSampleStep float64 `json:"jump_sample_step"`
	// SeedSnap is the spawn/site seed snapping radius (64).
	SeedSnap float64 `json:"seed_snap"`
	// EnvelopeOff replaces the coupled quarter-ellipse jump envelope
	// with rectangular bounds (rise ≤ the case's bound, d ≤ JumpDist).
	// Default false = the owner-ruled envelope.
	EnvelopeOff bool `json:"envelope_off"`
	// FallMaxDepth caps a fall's drop depth; 0 = any depth (today's
	// unbounded-descend rule).
	FallMaxDepth float64 `json:"fall_max_depth"`
	// SpawnGate roots reachability ONLY at seeds whose label starts with
	// "spawn" (the owner rule: "if you can't reach a spot from spawn, you
	// can't reach it at all"). Default false — production is unchanged
	// until the owner ratifies; the meshlab tool defaults it ON.
	SpawnGate bool `json:"spawn_gate"`
	// LadderMode: 0 = off (today), 1 = ladder candidates visualized only
	// (no reachability effect), 2 = ladder spans act as vertical reach
	// edges (Input.Ladders).
	LadderMode int `json:"ladder_mode"`
	// IslandAdmit runs the NAV path's drop-only-island post-processing
	// (owner ruling, 2026-12-06 — "shipped nav IS the substrate, with our
	// own post-processing on it to find those drop-only islands"): after
	// the directed area-graph BFS, the UNDIRECTED closure of the same
	// graph (stored connections read both ways ∪ ladder links) is flooded
	// from every directed-reachable area; areas it newly reaches are
	// admitted as reachable with island provenance, so stage 4 forms
	// zones over them. Areas the closure does NOT reach (seed-less
	// components) stay unreachable — no evidence a player stands there.
	// Only AnalyzeNav reads it; the geometric path has no area graph.
	// Default false — production and every existing pin are byte-identical
	// with it off; the meshlab lab and `cs2find navzones` default it ON.
	IslandAdmit bool `json:"island_admit"`
}

// LadderSpan is one ladder candidate: an XY footprint with the climb's
// bottom and top z — the vertical edge mode (Params.LadderMode 2) joins
// occupied surfaces at the bottom to occupied surfaces at the top of a
// span. Derived by the caller from the render geometry's ladder-material
// triangles (CS2.md "Ladder identification via RENDER materials").
type LadderSpan struct {
	MinX    float64 `json:"min_x"`
	MinY    float64 `json:"min_y"`
	MaxX    float64 `json:"max_x"`
	MaxY    float64 `json:"max_y"`
	ZBottom float64 `json:"z_bottom"`
	ZTop    float64 `json:"z_top"`
}

// DefaultParams resolves the zero Params to the documented defaults.
func DefaultParams() Params {
	return Params{}.Normalized()
}

// resolveParams is Analyze's entry: nil = the documented defaults
// (production behavior), non-nil = the caller's bounds, zero-filled.
func resolveParams(p *Params) Params {
	if p == nil {
		return DefaultParams()
	}
	return p.Normalized()
}

// Normalized fills every zero-valued numeric bound with its documented
// default (0 is never a legal gameplay bound) and clamps the ladders
// mode to its declared range. Bool fields are taken as given — their zero
// values ARE the production defaults (envelope on, spawn gate off).
func (p Params) Normalized() Params {
	if p.PlayerWidth <= 0 {
		p.PlayerWidth = PlayerWidth
	}
	if p.CrouchHeight <= 0 {
		p.CrouchHeight = CrouchHeight
	}
	if p.StepHeight <= 0 {
		p.StepHeight = StepHeight
	}
	if p.WalkStep <= 0 {
		p.WalkStep = WalkStep
	}
	if p.WalkableNormalZ <= 0 {
		p.WalkableNormalZ = WalkableNormalZ
	}
	if p.JumpDist <= 0 {
		p.JumpDist = JumpDist
	}
	if p.JumpRise <= 0 {
		p.JumpRise = JumpRise
	}
	if p.NormalJumpRise <= 0 {
		p.NormalJumpRise = NormalJumpRise
	}
	if p.StationaryJumpHoriz <= 0 {
		p.StationaryJumpHoriz = StationaryJumpHoriz
	}
	if p.JumpSampleStep <= 0 {
		p.JumpSampleStep = JumpSampleStep
	}
	if p.SeedSnap <= 0 {
		p.SeedSnap = SeedSnap
	}
	if p.FallMaxDepth < 0 {
		p.FallMaxDepth = 0
	}
	if p.LadderMode < 0 || p.LadderMode > 2 {
		p.LadderMode = 0
	}
	return p
}

// Seed is one reachability seed: a spawn anchor or bomb-site center in WORLD
// coordinates (converted from the pack's radar-fraction markers by the
// caller). Label identifies it in the layer report.
type Seed struct {
	Label string
	X, Y  float64
}

// Input is everything Analyze needs: the physics geometry and the seeds.
type Input struct {
	Meshes []source2.Mesh
	Hulls  []source2.Hull
	Seeds  []Seed
	// Params are the tunable bounds (nil = the documented defaults —
	// production behavior, byte-identical).
	Params *Params
	// Ladders are the ladder candidates for Params.LadderMode 2 (ignored
	// otherwise; nil in production).
	Ladders []LadderSpan
}

// Region is one generated elevation_regions box — the exact meta.json field
// shape (world min-corner + size, half-open, with its own thresholds and
// optional floor scope).
type Region struct {
	X          float64  `json:"x"`
	Y          float64  `json:"y"`
	W          float64  `json:"w"`
	H          float64  `json:"h"`
	ReferenceZ float64  `json:"reference_z"`
	Above      float64  `json:"above"`
	Below      float64  `json:"below"`
	ZMin       *float64 `json:"z_min,omitempty"`
	ZMax       *float64 `json:"z_max,omitempty"`
	// ID is the deterministic content hash of the box above (see
	// regionid.go — the naming handle, owner ruling 2026-12-07). Empty
	// until AssignRegionIDs stamps it, so every pre-existing producer
	// serializes byte-identically; it never feeds a computation.
	ID string `json:"id,omitempty"`
}

// Rejection reasons attached to a clearance-rejected surface.
const (
	ReasonMesh = "mesh" // blocked by triangle-mesh geometry
	ReasonHull = "hull" // blocked by convex-hull (brush clip) geometry
)

// surface is one standing candidate: a walkable plane under one lattice node.
type surface struct {
	node int32   // node index (nodes are sorted (gy,gx))
	z    float64 // standing z (the plane's height at the node centre)
	nz   float64 // face normal z — the floor angle (cosine of the slope
	// angle from horizontal; stage 1's walkable predicate compared it to
	// WalkableNormalZ). 0 = unknown (the nav rasterization carries no
	// face normal).
	patch  int32  // Stage-1 patch of the representative triangle
	mesh   int32  // provenance: representative triangle's mesh index
	tri    int32  // provenance: representative triangle index
	occ    bool   // Stage 2: walkable floor + free crouch clearance
	reason string // Stage 2 rejection reason ("" when occupied)
	reach  bool   // Stage 3: reachable from a seed
	seed   int32  // Stage 3: seed index that reached it (-1 = none)
	parent int32  // Stage 3: BFS parent surface index (-1 = seed itself)
	depth  int32  // Stage 3: BFS hops from its seed (-1 = unreached)
	// island marks a surface the nav path's island post-processing
	// admitted (Params.IslandAdmit): reachable ONLY through the
	// undirected closure, never by directed traversal. islandArea is its
	// own nav area ID and islandVia the nav area ID whose edge admitted
	// it (the drop edge's other end; 0 = not an island).
	island     bool
	islandArea int32
	islandVia  int32
}

// node is one lattice cell centre with its surfaces (sorted z descending).
type node struct {
	gx, gy    int32
	x, y      float64
	surfStart int32 // into Analysis.surfaces
	surfEnd   int32 // exclusive
}

// jumpEdge is one accepted jump transition (recorded for the layer report).
// Jumps are rise ≥ 0 only — every down transition is a fallEdge (the
// reach-stage partition), so the two never overlap.
type jumpEdge struct {
	from, to int32   // surface indices
	d        float64 // horizontal centre-to-centre distance
	dz       float64 // rise between the two standing z's
	env      float64 // envelope value (d/250)² + (dz/65)² — must be ≤ 1
	samples  int32   // clearance samples taken along the trajectory
}

// fallEdge is one accepted fall transition: down-only, any drop depth,
// horizontal d ≤ JumpDist and a clear drop path (the quadratic fall
// trajectory — see fallClear). dz is the POSITIVE drop depth
// (from.z − to.z).
type fallEdge struct {
	from, to int32   // surface indices
	d        float64 // horizontal centre-to-centre distance
	dz       float64 // positive drop depth
	samples  int32   // clearance samples taken along the drop path
}

// ladderEdge is one accepted ladder climb (Params.LadderMode 2): a
// vertical transition between two surfaces inside one ladder span's
// footprint — dz is the POSITIVE climb height.
type ladderEdge struct {
	from, to int32   // surface indices
	d        float64 // horizontal centre-to-centre distance (footprint offset)
	dz       float64 // positive climb height
	span     int32   // the LadderSpan index that provided the connection
}

// SeedOutcome reports whether a seed snapped to an occupied node.
type SeedOutcome struct {
	Label string  `json:"label"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	// Snapped is false when no occupied node sat within SeedSnap — such a
	// seed contributes no BFS start (reported honestly, never silently).
	Snapped bool    `json:"snapped"`
	GX      int     `json:"gx"`
	GY      int     `json:"gy"`
	Z       float64 `json:"z"`
	// Gated is true when Params.SpawnGate excluded this (non-spawn) seed
	// from being a BFS root: it snapped, but contributes no reach.
	Gated bool `json:"gated,omitempty"`
}

// HullSpaceCheck validates assumption A2 for one map: every hull's AABB must
// overlap the mesh union's bounds (hulls sitting elsewhere would mean the
// two live in different spaces — never silently transformed).
type HullSpaceCheck struct {
	Hulls          int        `json:"hulls"`
	Outside        int        `json:"outside_mesh_bounds"`
	OutsideSamples []string   `json:"outside_samples,omitempty"`
	MeshBounds     [6]float64 `json:"mesh_bounds"` // min xyz, max xyz
}

// Analysis is the stage-1..3 result for one map — reusable across gap
// candidates (stage 4 is the only stage that consumes the gap).
type Analysis struct {
	Meshes   []source2.Mesh
	Walkable []WalkTri     // Stage 1
	Patches  int32         // Stage 1 patch count
	Nodes    []node        // sorted (gy,gx)
	Surfaces []surface     // grouped by node, z descending within a node
	Seeds    []SeedOutcome // sorted by label
	Jumps    []jumpEdge    // accepted jump transitions (rise ≥ 0)
	Falls    []fallEdge    // accepted fall transitions (down-only, any depth)
	// ladderEdges are accepted ladder climbs (Params.LadderMode 2 only;
	// empty in production).
	ladderEdges []ladderEdge
	// ladderAt indexes ladder span footprints by node (mode 2 only).
	ladderAt map[nodeKey][]int32
	// unreachedCells indexes the OCCUPIED surfaces NOT yet reached, per
	// jump-hash cell (ascending per cell) — phase 2 iterates only these,
	// so a claimed surface leaves its cell's candidate list instead of
	// being re-tested as a no-op by every later source. pendingClaims are
	// claims awaiting removal: removal is deferred to flush points (never
	// mid-scan), because shifting elements under a live range would skip
	// the entries the scan has not read yet. Nil outside the geometric
	// reach (the nav path and direct walkFlood tests never build it).
	unreachedCells map[hashKey][]int32
	pendingClaims  []int32
	HullSpace      HullSpaceCheck
	bvhs           []*source2.BVH
	hulls          *hullIndex
	nodeAt         map[nodeKey]int32
	// Stages (seconds) and Probes (counts) are runtime diagnostics.
	Stages    map[string]float64
	Probes    int
	OccProbes int
	// p are the resolved mesh parameters (defaults when Input.Params is
	// nil); ladders the candidate spans for LadderMode 2.
	p       Params
	ladders []LadderSpan
	// OccShifted counts surfaces occupied only because a CELL-CORNER
	// placement fits where the centred probe was blocked (Stage-2
	// placement diagnostics).
	OccShifted int
	// islandAreas counts nav areas the island post-processing admitted
	// (Params.IslandAdmit; 0 on the geometric path and with it off) —
	// the layers report's island_areas (the per-surface flag lives on
	// each surface).
	islandAreas int
	// navBacked marks an analysis whose stages 1–3 ran over the shipped
	// nav mesh (AnalyzeNav) — RerunReach refuses it (see there).
	navBacked bool
	// zBounds is the global band partition BuildZBands stored (zhist.go):
	// the valley boundaries splitLevelClusters cuts at, shared by
	// Ambiguity and the island cull. Nil until BuildZBands runs (and
	// forever on a map with no detectable band structure) — the level
	// split then behaves exactly as without the histogram.
	zBounds []float64
}

type nodeKey struct{ gx, gy int32 }

// WalkTri is one walkable triangle with its patch id (Stage 1 output).
type WalkTri struct {
	Mesh  int32 `json:"mesh"`
	Tri   int32 `json:"tri"`
	Patch int32 `json:"patch"`
}

// Analyze runs stages 1–3 over the input geometry. Stage durations and
// probe counters land in Stages/Probes (dev-tool diagnostics — never part of
// any serialized output).
func Analyze(in Input) (*Analysis, error) {
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls),
		Stages: map[string]float64{}, p: resolveParams(in.Params)}
	if a.p.LadderMode == 2 {
		a.ladders = append([]LadderSpan(nil), in.Ladders...)
	}
	t := time.Now()
	if err := a.buildWalkable(); err != nil {
		return nil, err
	}
	a.Stages["walkable"] = time.Since(t).Seconds()
	t = time.Now()
	if err := a.buildOccupancy(); err != nil {
		return nil, err
	}
	a.Stages["occupancy"] = time.Since(t).Seconds()
	a.buildHullSpaceCheck()
	t = time.Now()
	if err := a.reach(in.Seeds); err != nil {
		return nil, err
	}
	a.Stages["reach"] = time.Since(t).Seconds()
	return a, nil
}

// --- shared helpers ---------------------------------------------------------

// quantizeZ rounds a clustered standing z to ZQuantum — the one place a z
// becomes the integer-granularity value boxes threshold on.
func quantizeZ(z float64) float64 {
	return math.Round(z/ZQuantum) * ZQuantum
}

// zSpan is one box's z-scope width (ZMax−ZMin, half-open span). Boxes
// without a scope fall back to the threshold span (2·(above+headroom)),
// which is what their scope would be.
func zSpan(r Region) float64 {
	if r.ZMin != nil && r.ZMax != nil {
		return *r.ZMax - *r.ZMin
	}
	return 2 * (r.Above + Headroom)
}

// sortRegions imposes the contract's first-match order: smaller area first
// (a nested box must beat its container), then NARROWEST z-span first —
// the pairwise sub-box rule: a ≥3-cluster cell emits one box per cluster
// pair over the same footprint, and the narrowest pair's verdict must be
// tested first (the wide pair's thresholds would swallow the sample with a
// wrong verdict; Phase-2 recommendation, would flip the catwalk-above
// sample misses) — then a total coordinate order so the result is
// deterministic for equal area and span (scoped-before-unscoped is a no-op
// here — every generated box is z-scoped).
func sortRegions(rs []Region) {
	sort.Slice(rs, func(i, j int) bool { return regionLess(rs[i], rs[j]) })
}

// regionLess is sortRegions' total order, extracted so a parallel sort
// (ClusterRegionsTraced's merge groups) can reorder alongside its regions.
func regionLess(a, b Region) bool {
	ai, aj := a.W*a.H, b.W*b.H
	if ai != aj {
		return ai < aj
	}
	si, sj := zSpan(a), zSpan(b)
	if si != sj {
		return si < sj
	}
	if a.X != b.X {
		return a.X < b.X
	}
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	if a.W != b.W {
		return a.W < b.W
	}
	if a.H != b.H {
		return a.H < b.H
	}
	if a.ReferenceZ != b.ReferenceZ {
		return a.ReferenceZ < b.ReferenceZ
	}
	return a.Above < b.Above
}

// ZScope returns the region's z-scope as the dump prints it: the stored
// z_min/z_max when set (stage 4 always sets them), else the threshold
// span derived from reference_z ± (above+Headroom) — the same fallback
// zSpan uses.
func (r Region) ZScope() (lo, hi float64) {
	if r.ZMin != nil {
		lo = *r.ZMin
	} else {
		lo = r.ReferenceZ - r.Above - Headroom
	}
	if r.ZMax != nil {
		hi = *r.ZMax
	} else {
		hi = r.ReferenceZ + r.Above + Headroom
	}
	return lo, hi
}
