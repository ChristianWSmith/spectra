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
	// JumpHashCell is the spatial-hash cell for jump-candidate pairs. It is
	// exactly JumpDist so any pair within JumpDist shares a 3×3 neighbourhood
	// — O(n·k), never all-pairs.
	JumpHashCell = 250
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
}

// Rejection reasons attached to a clearance-rejected surface.
const (
	ReasonMesh = "mesh" // blocked by triangle-mesh geometry
	ReasonHull = "hull" // blocked by convex-hull (brush clip) geometry
)

// surface is one standing candidate: a walkable plane under one lattice node.
type surface struct {
	node   int32   // node index (nodes are sorted (gy,gx))
	z      float64 // standing z (the plane's height at the node centre)
	patch  int32   // Stage-1 patch of the representative triangle
	mesh   int32   // provenance: representative triangle's mesh index
	tri    int32   // provenance: representative triangle index
	occ    bool    // Stage 2: walkable floor + free crouch clearance
	reason string  // Stage 2 rejection reason ("" when occupied)
	reach  bool    // Stage 3: reachable from a seed
	seed   int32   // Stage 3: seed index that reached it (-1 = none)
	parent int32   // Stage 3: BFS parent surface index (-1 = seed itself)
	depth  int32   // Stage 3: BFS hops from its seed (-1 = unreached)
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
	Meshes    []source2.Mesh
	Walkable  []WalkTri     // Stage 1
	Patches   int32         // Stage 1 patch count
	Nodes     []node        // sorted (gy,gx)
	Surfaces  []surface     // grouped by node, z descending within a node
	Seeds     []SeedOutcome // sorted by label
	Jumps     []jumpEdge    // accepted jump transitions (rise ≥ 0)
	Falls     []fallEdge    // accepted fall transitions (down-only, any depth)
	HullSpace HullSpaceCheck
	bvhs      []*source2.BVH
	hulls     *hullIndex
	nodeAt    map[nodeKey]int32
	// Stages (seconds) and Probes (counts) are runtime diagnostics.
	Stages    map[string]float64
	Probes    int
	OccProbes int
	// OccShifted counts surfaces occupied only because a CELL-CORNER
	// placement fits where the centred probe was blocked (Stage-2
	// placement diagnostics).
	OccShifted int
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
		Stages: map[string]float64{}}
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
	sort.Slice(rs, func(i, j int) bool {
		ai, aj := rs[i].W*rs[i].H, rs[j].W*rs[j].H
		if ai != aj {
			return ai < aj
		}
		si, sj := zSpan(rs[i]), zSpan(rs[j])
		if si != sj {
			return si < sj
		}
		if rs[i].X != rs[j].X {
			return rs[i].X < rs[j].X
		}
		if rs[i].Y != rs[j].Y {
			return rs[i].Y < rs[j].Y
		}
		if rs[i].W != rs[j].W {
			return rs[i].W < rs[j].W
		}
		if rs[i].H != rs[j].H {
			return rs[i].H < rs[j].H
		}
		if rs[i].ReferenceZ != rs[j].ReferenceZ {
			return rs[i].ReferenceZ < rs[j].ReferenceZ
		}
		return rs[i].Above < rs[j].Above
	})
}
