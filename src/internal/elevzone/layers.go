package elevzone

import "math"

// The layers report — layers_<map>.json: every intermediate layer with its
// per-element reason codes, so a human can see WHY any surface or cell is
// in or out. Rows are arrays under a "columns" header (compact enough for
// lattices of hundreds of thousands of elements).

// Layers is the JSON document (marshalled by the caller).
type Layers struct {
	Map     string              `json:"map"`
	Gap     int                 `json:"gap"`
	Columns map[string][]string `json:"columns"`
	Counts  map[string]int      `json:"counts"`
	A2      HullSpaceCheck      `json:"a2_hull_space"`
	Seeds   []SeedOutcome       `json:"seeds"`
	// Triangles: walkable triangles only — [mesh, tri, patch]. Unwalkable
	// triangles are counted, not listed: "not walkable" is their reason and
	// they number in the millions.
	Triangles [][3]int `json:"triangles"`
	// Surfaces: one row per standing surface per node — occupancy, why it
	// was rejected when it was, reachability and its BFS-path provenance
	// (seed index + parent surface).
	Surfaces [][]any `json:"surfaces"`
	// Jumps: accepted jump transitions with their envelope values.
	Jumps [][]any `json:"jumps"`
	// Falls: accepted fall transitions (down-only, any drop depth).
	Falls [][]any `json:"falls"`
	// Ambiguous: stage-4 cells with cluster z's, counts, pair signatures.
	Ambiguous [][]any `json:"ambiguous_cells"`
	// Boxes: the generated regions for this gap.
	Boxes []Region `json:"boxes"`
}

// Layers builds the report for one run (gap = the stage-4 gap in effect).
func (a *Analysis) Layers(name string, gap int, cells []AmbCell, boxes []Region) *Layers {
	occupied, reachable := a.ReachStats()
	islandSurfaces := 0
	for i := range a.Surfaces {
		if a.Surfaces[i].island {
			islandSurfaces++
		}
	}
	l := &Layers{
		Map: name,
		Gap: gap,
		Columns: map[string][]string{
			"triangles": {"mesh", "tri", "patch"},
			"surfaces":  {"gx", "gy", "z", "occupied", "reject_reason", "reachable", "seed_index", "depth", "parent_gx", "parent_gy", "parent_z", "island"},
			"jumps":     {"from_gx", "from_gy", "from_z", "to_gx", "to_gy", "to_z", "d", "dz", "envelope", "clearance_samples"},
			"falls":     {"from_gx", "from_gy", "from_z", "to_gx", "to_gy", "to_z", "d", "drop", "clearance_samples"},
			"ambiguous": {"gx", "gy", "cluster_z", "cluster_counts", "cluster_bands", "pair_signatures"},
		},
		Counts: map[string]int{
			"meshes": len(a.Meshes), "hulls": len(a.hulls.hulls),
			"walkable_triangles": len(a.Walkable), "patches": int(a.Patches),
			"nodes": len(a.Nodes), "surfaces": len(a.Surfaces),
			"occupied": occupied, "reachable": reachable,
			"jump_edges": len(a.Jumps), "fall_edges": len(a.Falls),
			"ambiguous_cells": len(cells), "boxes": len(boxes),
			// Nav-path island admission (Params.IslandAdmit): admitted
			// areas + their surfaces (0 on the geometric path and with
			// the option off). Provenance only — never a zone shape.
			"island_areas":    a.islandAreas,
			"island_surfaces": islandSurfaces,
		},
		A2:    a.HullSpace,
		Seeds: a.Seeds,
		Boxes: boxes,
	}
	l.Triangles = make([][3]int, len(a.Walkable))
	for i, t := range a.Walkable {
		l.Triangles[i] = [3]int{int(t.Mesh), int(t.Tri), int(t.Patch)}
	}
	l.Surfaces = make([][]any, 0, len(a.Surfaces))
	for i := range a.Surfaces {
		s := &a.Surfaces[i]
		nd := a.Nodes[s.node]
		row := []any{int(nd.gx), int(nd.gy), s.z, s.occ, s.reason, s.reach,
			int(s.seed), s.depth, nil, nil, nil, s.island}
		if s.parent >= 0 {
			pn := a.Nodes[a.Surfaces[s.parent].node]
			row[8], row[9], row[10] = int(pn.gx), int(pn.gy), a.Surfaces[s.parent].z
		}
		l.Surfaces = append(l.Surfaces, row)
	}
	l.Jumps = make([][]any, 0, len(a.Jumps))
	for _, j := range a.Jumps {
		fn := a.Nodes[a.Surfaces[j.from].node]
		tn := a.Nodes[a.Surfaces[j.to].node]
		l.Jumps = append(l.Jumps, []any{
			int(fn.gx), int(fn.gy), a.Surfaces[j.from].z,
			int(tn.gx), int(tn.gy), a.Surfaces[j.to].z,
			round1(j.d), round1(j.dz), round4(j.env), j.samples,
		})
	}
	l.Ambiguous = make([][]any, 0, len(cells))
	for _, c := range cells {
		l.Ambiguous = append(l.Ambiguous, []any{c.GX, c.GY, c.Z, c.Counts, c.Bands, c.Pairs})
	}
	l.Falls = make([][]any, 0, len(a.Falls))
	for _, f := range a.Falls {
		fn := a.Nodes[a.Surfaces[f.from].node]
		tn := a.Nodes[a.Surfaces[f.to].node]
		l.Falls = append(l.Falls, []any{
			int(fn.gx), int(fn.gy), a.Surfaces[f.from].z,
			int(tn.gx), int(tn.gy), a.Surfaces[f.to].z,
			round1(f.d), round1(f.dz), f.samples,
		})
	}
	return l
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// --- tooling read surface (the meshlab dev tool) ----------------------------

// NodeStateCodes returns every node's state in node order (sorted
// (gy, gx)) — the meshlab cell layer's color key (NodeState and its
// states are declared in svg.go, the overlay that draws them).
func (a *Analysis) NodeStateCodes() []NodeState {
	out := make([]NodeState, len(a.Nodes))
	for i := range a.Nodes {
		out[i] = a.nodeState(i)
	}
	return out
}

// NodeRef is one lattice node's grid identity — the meshlab run builder's
// row/column input (nodes are stored sorted (gy, gx)).
type NodeRef struct {
	GX, GY int
	X, Y   float64
}

// NodeRefs returns every node's grid identity in node order.
func (a *Analysis) NodeRefs() []NodeRef {
	out := make([]NodeRef, len(a.Nodes))
	for i := range a.Nodes {
		nd := &a.Nodes[i]
		out[i] = NodeRef{GX: int(nd.gx), GY: int(nd.gy), X: nd.x, Y: nd.y}
	}
	return out
}

// NodeTopOccupiedZ returns each node's highest OCCUPIED standing z
// (-1e30 where no surface is occupied) — the meshlab band-color key.
func (a *Analysis) NodeTopOccupiedZ() []float64 {
	out := make([]float64, len(a.Nodes))
	for i := range out {
		out[i] = -1e30
	}
	for si := range a.Surfaces {
		s := &a.Surfaces[si]
		if !s.occ || s.z <= out[s.node] {
			continue
		}
		out[s.node] = s.z
	}
	return out
}

// EdgeClass distinguishes the graph edge kinds a tool overlays.
type EdgeClass string

const (
	EdgeJump   EdgeClass = "jump"
	EdgeFall   EdgeClass = "fall"
	EdgeLadder EdgeClass = "ladder"
)

// Edge is one accepted graph transition in node coordinates — the
// meshlab edge layer (jump: Dz is the rise; fall: Dz is the drop).
type Edge struct {
	FromGX, FromGY int
	ToGX, ToGY     int
	D, Dz          float64
	Class          EdgeClass
}

// JumpEdges / FallEdges / LadderEdges export the accepted transitions
// (sorted as recorded — deterministic) for the tool overlay.
func (a *Analysis) JumpEdges() []Edge {
	out := make([]Edge, len(a.Jumps))
	for i, j := range a.Jumps {
		fn, tn := a.Nodes[a.Surfaces[j.from].node], a.Nodes[a.Surfaces[j.to].node]
		out[i] = Edge{FromGX: int(fn.gx), FromGY: int(fn.gy),
			ToGX: int(tn.gx), ToGY: int(tn.gy),
			D: j.d, Dz: j.dz, Class: EdgeJump}
	}
	return out
}

func (a *Analysis) FallEdges() []Edge {
	out := make([]Edge, len(a.Falls))
	for i, f := range a.Falls {
		fn, tn := a.Nodes[a.Surfaces[f.from].node], a.Nodes[a.Surfaces[f.to].node]
		out[i] = Edge{FromGX: int(fn.gx), FromGY: int(fn.gy),
			ToGX: int(tn.gx), ToGY: int(tn.gy),
			D: f.d, Dz: f.dz, Class: EdgeFall}
	}
	return out
}

func (a *Analysis) LadderEdges() []Edge {
	out := make([]Edge, len(a.ladderEdges))
	for i, e := range a.ladderEdges {
		fn, tn := a.Nodes[a.Surfaces[e.from].node], a.Nodes[a.Surfaces[e.to].node]
		out[i] = Edge{FromGX: int(fn.gx), FromGY: int(fn.gy),
			ToGX: int(tn.gx), ToGY: int(tn.gy),
			D: e.d, Dz: e.dz, Class: EdgeLadder}
	}
	return out
}

// SurfaceInfo is one standing surface's probe record — the meshlab
// hover/click readout ("why is this cell in or out", the faulty-
// reachability debuggability the tool exists for).
type SurfaceInfo struct {
	GX     int         `json:"gx"`
	GY     int         `json:"gy"`
	Z      float64     `json:"z"`
	Occ    bool        `json:"occupied"`
	Reason string      `json:"reject_reason,omitempty"`
	Reach  bool        `json:"reachable"`
	Seed   int         `json:"seed_index"`
	Depth  int         `json:"depth"`
	Parent *[3]float64 `json:"parent,omitempty"` // gx, gy, z of the BFS parent
	// Island is the nav path's island admission (Params.IslandAdmit):
	// reachable ONLY through the undirected closure — a drop-only island.
	// IslandEdge is [own nav area ID, admitting area ID] — the two ends
	// of the one-way DROP edge whose reversal admitted it (nil unless
	// Island; the flag is provenance, never part of a zone shape).
	Island     bool    `json:"island,omitempty"`
	IslandEdge *[2]int `json:"island_edge,omitempty"`
	Patch      int     `json:"patch"`
	Mesh       int     `json:"mesh"`
	Tri        int     `json:"tri"`
}

// ProbeNode returns every surface at one lattice node (z descending) —
// false when the node holds no walkable floor.
func (a *Analysis) ProbeNode(gx, gy int) ([]SurfaceInfo, bool) {
	ni, ok := a.nodeAt[nodeKey{gx: int32(gx), gy: int32(gy)}]
	if !ok {
		return nil, false
	}
	nd := a.Nodes[ni]
	out := make([]SurfaceInfo, 0, nd.surfEnd-nd.surfStart)
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		s := &a.Surfaces[j]
		info := SurfaceInfo{
			GX: gx, GY: gy, Z: s.z, Occ: s.occ, Reason: s.reason,
			Reach: s.reach, Seed: int(s.seed), Depth: int(s.depth),
			Patch: int(s.patch), Mesh: int(s.mesh), Tri: int(s.tri),
			Island: s.island,
		}
		if s.island {
			edge := [2]int{int(s.islandArea), int(s.islandVia)}
			info.IslandEdge = &edge
		}
		if s.parent >= 0 {
			pn := a.Nodes[a.Surfaces[s.parent].node]
			pz := a.Surfaces[s.parent].z
			info.Parent = &[3]float64{float64(pn.gx), float64(pn.gy), pz}
		}
		out = append(out, info)
	}
	return out, true
}
