// Package floors extracts a map's floor map from its collision geometry: every
// height a player can stand at on a 16-unit lattice, grouped into floors (the
// standable heights connected by walking). Anyone standing on a floor, in any
// match, confirms the whole floor for every match on that map.
//
// Everything here is an engine fact, never a per-map parameter: the 16-unit
// grid, the 18-unit step, the 54-unit crouched height and the 32-unit player
// width. Identical input yields byte-identical output (sorted iteration,
// first-seen floor ids).
package floors

import (
	"github.com/ChristianWSmith/spectra/internal/source2"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Engine constants.
const (
	// CellSize is the lattice spacing: half the player width, so two adjacent
	// lattice points can never both sit inside one player's footprint.
	CellSize = 16
	// PlayerWidth is the player hull width (the clearance box is square).
	PlayerWidth = thresholds.FloorPlayerWidth
	// CrouchHeight is the crouched hull height (the clearance box top).
	CrouchHeight = thresholds.FloorCrouchHeight
	// StepHeight is sv_stepsize: the step band reserved above a standing point
	// and the largest height change walked over without jumping.
	StepHeight = thresholds.FloorStepHeight
	// WalkableNormalZ is the minimum face-normal z of a walkable surface
	// (arccos(0.7) is about 45.6 degrees).
	WalkableNormalZ = thresholds.FloorWalkableNormalZ
	// SurfaceDedupe merges candidate planes closer than this (world units).
	SurfaceDedupe = 0.01
)

// Input is the physics geometry the floor map is built from: the collision
// meshes and convex hulls mappack decodes from maps/<map>.vpk.
type Input struct {
	Meshes []source2.Mesh
	Hulls  []source2.Hull
	// Keep limits the build to the lattice cells it keeps (see Keeper). Nil
	// keeps every cell.
	Keep Keeper
}

// Keeper says which parts of the world can change the floor map. Keeps
// reports whether any part of the world XY box [x0, x1] x [y0, y1] may
// matter; false means every point of the box is known not to. A build
// skips the cells the keeper rejects and drops the geometry that cannot
// reach a kept cell, so the answer must be conservative (true when unsure).
type Keeper interface {
	Keeps(x0, y0, x1, y1 float64) bool
}

// surface is one walkable plane over one lattice point.
type surface struct {
	node int32   // index into Analysis.Nodes
	z    float64 // standing height (the plane's height at the lattice point)
	nz   float64 // face normal z (the floor angle)
	mesh int32   // provenance: mesh index, -1 for a hull face
	tri  int32   // provenance: triangle index, or the hull index for a hull face
}

// node is one lattice point with its surfaces (sorted z descending).
type node struct {
	gx, gy    int32
	x, y      float64
	surfStart int32 // into Analysis.Surfaces
	surfEnd   int32 // exclusive
}

type nodeKey struct{ gx, gy int32 }

// Analysis is the stage-1 rasterization of one map plus the lazily built
// clearance state the standable probe needs.
type Analysis struct {
	Meshes   []source2.Mesh
	Nodes    []node    // sorted (gy, gx)
	Surfaces []surface // grouped by node, z descending within a node
	hulls    *hullIndex
	nodeAt   map[nodeKey]int32
	bvhs     []*source2.BVH
	// keep is Input.Keep (nil keeps every cell).
	keep Keeper
	// skipped counts walkable faces the rasterizer dropped without
	// rasterizing them — degenerate geometry or a corrupt-scale span (see
	// rasterizeMeshSurfaces, rasterizeHullFaces, rasterizeRing). Counted,
	// never silent: build reports it as Stats.Skipped.
	skipped int
	// triOrig[mesh][tri] is the input index of a kept triangle, and hullOrig[h]
	// the input index of a kept hull: provenance for SurfaceDedupe's tie-break
	// stays the input's order when geometry was dropped. Nil when nothing was.
	triOrig  [][]int32
	hullOrig []int32
}
