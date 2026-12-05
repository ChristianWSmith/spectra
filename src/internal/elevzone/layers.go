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
	l := &Layers{
		Map: name,
		Gap: gap,
		Columns: map[string][]string{
			"triangles": {"mesh", "tri", "patch"},
			"surfaces":  {"gx", "gy", "z", "occupied", "reject_reason", "reachable", "seed_index", "depth", "parent_gx", "parent_gy", "parent_z"},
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
			int(s.seed), s.depth, nil, nil, nil}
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
