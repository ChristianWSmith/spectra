package elevzone

// The nav-backed path (owner ruling, 2026-12-05 — FULL ADOPT): stages 1–3
// from the shipped navigation mesh instead of geometry.
//
// AnalyzeNav rasterizes nav area polygons into the SAME 16u lattice the
// geometric path uses, then derives reachability from the AREA graph (the
// file's per-side edge connections ∪ the ladder table) instead of the
// walk/jump/fall flood. Everything downstream is untouched: stage 4
// (Ambiguity) reads only Nodes + Surfaces[].reach/.z, so the owner-ruled
// same-band rule, gap, thresholds and fusion consume nav-derived cells
// exactly as they consume geometric ones.
//
// What the nav path buys, per the adoption rationale:
//   - Occupancy ⊆ nav union BY CONSTRUCTION (cells exist only inside area
//     polygons) — the escape-flood class cannot occur.
//   - Connectivity is the game's own traversal graph: edge connections
//     plus the ladder table (bottom ↔ top areas), so ladder-climbed roofs
//     (Nuke mini/T-roof) are wired without the hand-rolled climb model.
//   - Per-cell standing z comes from the polygon plane at the cell centre;
//     stacked levels are distinct surfaces exactly as the file stores them.
//
// Fallback triad: a nil mesh (missing .nav, or a loader refusal — the
// unsupported-format ErrUnsupported maps to nil at the parse seam) or a
// frame mismatch (navmesh.CheckFrame) runs the geometric Analyze VERBATIM
// and reports NavDiag{Fallback} — byte-identical output, pinned by
// TestAnalyzeNavFallbackMatchesAnalyze. Anything else (a corrupt file the
// loader passed through) is a loud error: never silently evaluate
// geometry under a nav name.
//
// Island admission (owner ruling, 2026-12-06 — Params.IslandAdmit, OFF by
// default): after the directed BFS, a second pass floods the UNDIRECTED
// closure of the same area graph ∪ ladder links from every reachable area
// and marks what it newly reaches as ISLANDS — areas undirectedly connected
// to the seed component but blocked from it only by one-way edges (all 332
// one-way connections on de_nuke are stored downward, i.e. jump-downs, so
// the drop edge is itself the evidence that a player stands there). What
// the closure does not reach — seed-less components — stays unreachable.
// The admission is provenance only (NavDiag, the layers report, the tools'
// cell/probe layers): stage 4 sees admitted areas as ordinary reachable
// surfaces, and a zone shape never carries the flag.
//
// No map-specific parameters anywhere: every bound is shared with the
// geometric path (CellSize, SeedSnap, SurfaceDedupe). IslandAdmit is the
// one nav-only option — the geometric path has no area graph to close over
// (it reads it as false and is byte-identical without it).

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/navmesh"
)

// NavDiag reports which path ran and the nav-path provenance (dev-tool /
// validation report only — never part of the serialized zone shapes).
type NavDiag struct {
	// Fallback is true when the geometric Analyze ran instead (Reason says
	// why: no mesh, or a frame mismatch).
	Fallback bool   `json:"fallback"`
	Reason   string `json:"reason,omitempty"`
	// Nav-shape counters (zero on fallback).
	Areas            int `json:"areas,omitempty"`
	Ladders          int `json:"ladders,omitempty"`
	LadderLinks      int `json:"ladder_links,omitempty"`
	ConnectionEdges  int `json:"connection_edges,omitempty"`
	UnknownEdges     int `json:"unknown_edges,omitempty"` // targets absent from the mesh
	Cells            int `json:"cells,omitempty"`
	Surfaces         int `json:"surfaces,omitempty"`
	ReachableAreas   int `json:"reachable_areas,omitempty"`
	UnreachableAreas int `json:"unreachable_areas,omitempty"`
	LadderHops       int `json:"ladder_hops,omitempty"` // ladder links the BFS traversed
	// Island admission (Params.IslandAdmit): whether the post-processing
	// ran, how many drop-only ISLANDS it admitted (areas) and how many
	// surfaces those islands carry. Areas the undirected closure does
	// not reach (seed-less components) stay in UnreachableAreas.
	IslandAdmit    bool `json:"island_admit,omitempty"`
	IslandAreas    int  `json:"island_areas,omitempty"`
	IslandSurfaces int  `json:"island_surfaces,omitempty"`
	// SeededAreas records which nav area each (sorted-label) seed snapped to
	// (−1 = no snap).
	SeededAreas []int `json:"seeded_areas,omitempty"`
}

// SeedOutsideError reports a reachability seed whose anchor sits outside
// the nav union within SeedSnap — the mesh cannot answer reachability from
// that spawn, so AnalyzeNav falls back (reported, never a partial-BFS lie).
type SeedOutsideError struct {
	Label string
}

func (e *SeedOutsideError) Error() string {
	return "seed " + e.Label + " is not within SeedSnap of the nav union"
}

// AnalyzeNav runs stages 1–3 from nav when it is usable, else the geometric
// Analyze verbatim (see the fallback triad above). Stage durations and the
// path's counters land in Stages / the returned NavDiag (diagnostics —
// never part of any serialized output).
func AnalyzeNav(in Input, nav *navmesh.File) (*Analysis, NavDiag, error) {
	if nav == nil {
		a, err := Analyze(in)
		return a, NavDiag{Fallback: true, Reason: "no nav mesh (missing or unsupported)"}, err
	}
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls),
		Stages: map[string]float64{}, p: resolveParams(in.Params)}
	a.buildHullSpaceCheck() // geo bounds + A2 (Layers parity on both paths)
	geo := frameFromMeshBounds(a.HullSpace.MeshBounds)
	if err := navmesh.CheckFrame(nav.Bounds, geo); err != nil {
		// Frame mismatch: never rasterize cells at the wrong coordinates.
		a2, aerr := Analyze(in)
		return a2, NavDiag{Fallback: true, Reason: err.Error()}, aerr
	}

	diag := NavDiag{Areas: len(nav.Areas), Ladders: len(nav.Ladders),
		IslandAdmit: a.p.IslandAdmit}
	a.navBacked = true // stages 1–3 are nav-derived (RerunReach refuses)
	t := time.Now()
	if err := a.buildNavOccupancy(nav, &diag); err != nil {
		return nil, NavDiag{}, err
	}
	a.Stages["nav_occupancy"] = time.Since(t).Seconds()
	t = time.Now()
	if err := a.navReach(in.Seeds, nav, &diag); err != nil {
		var so *SeedOutsideError
		if errors.As(err, &so) {
			a2, aerr := Analyze(in)
			return a2, NavDiag{Fallback: true,
				Reason: "seed outside the nav union (" + so.Label + ")"}, aerr
		}
		return nil, NavDiag{}, err
	}
	a.Stages["nav_reach"] = time.Since(t).Seconds()
	a.Patches = int32(len(nav.Areas)) // stage-1's patch count, nav edition
	return a, diag, nil
}

// frameFromMeshBounds wraps the (min,max) mesh AABB the A2 check computed.
func frameFromMeshBounds(mb [6]float64) navmesh.Bounds {
	return navmesh.Bounds{
		Min: navmesh.Vec3{X: float32(mb[0]), Y: float32(mb[1]), Z: float32(mb[2])},
		Max: navmesh.Vec3{X: float32(mb[3]), Y: float32(mb[4]), Z: float32(mb[5])},
	}
}

// buildNavOccupancy rasterizes every area polygon into the lattice: a cell
// whose centre falls inside a polygon takes that polygon's plane z at the
// centre (fan triangulation, barycentric), one surface candidate per
// (cell, area). Assembly is the GEOMETRIC path's own (assembleNodes):
// nodes sorted (gy, gx), surfaces z-descending, same-plane dedupe.
func (a *Analysis) buildNavOccupancy(nav *navmesh.File, diag *NavDiag) error {
	byNode := make(map[nodeKey][]surfCand)
	for ai := range nav.Areas {
		ar := &nav.Areas[ai]
		corners := make([]vec3nav, 0, len(ar.Corners))
		for _, c := range ar.Corners {
			corners = append(corners, vec3nav{float64(c.X), float64(c.Y), float64(c.Z)})
		}
		if len(corners) < 3 {
			return fmt.Errorf("elevzone: nav area %d has %d corners", ar.ID, len(corners))
		}
		// Bounding cells (superset; the inside test filters).
		minx, maxx := corners[0].x, corners[0].x
		miny, maxy := corners[0].y, corners[0].y
		for _, c := range corners[1:] {
			minx, maxx = min(minx, c.x), max(maxx, c.x)
			miny, maxy = min(miny, c.y), max(maxy, c.y)
		}
		gx0 := int32(math.Floor(minx/CellSize - 0.5))
		gx1 := int32(math.Floor(maxx/CellSize - 0.5))
		gy0 := int32(math.Floor(miny/CellSize - 0.5))
		gy1 := int32(math.Floor(maxy/CellSize - 0.5))
		for gy := gy0; gy <= gy1; gy++ {
			for gx := gx0; gx <= gx1; gx++ {
				x := (float64(gx) + 0.5) * CellSize
				y := (float64(gy) + 0.5) * CellSize
				z, ok := navPolyZ(corners, x, y)
				if !ok {
					continue
				}
				k := nodeKey{gx: gx, gy: gy}
				byNode[k] = append(byNode[k], surfCand{z: z, patch: int32(ai), mesh: -1, tri: -1})
			}
		}
	}
	if len(byNode) == 0 {
		return fmt.Errorf("elevzone: nav raster produced no cells")
	}
	a.assembleNodes(byNode) // the one canonical assembly
	for i := range a.Surfaces {
		a.Surfaces[i].occ = true // nav says bots stand here — no re-probing
	}
	diag.Cells = len(a.Nodes)
	diag.Surfaces = len(a.Surfaces)
	return nil
}

// vec3nav is a float64 world point (rasterization math only).
type vec3nav struct{ x, y, z float64 }

// navPolyZ is the plane z of the polygon at (x, y): the fan triangle
// containing the point, barycentric (exact for planar polys, per-triangle
// plane for non-planar quads). A point inside no fan triangle is OUTSIDE
// the polygon — no plane fallback, never a cell outside the union.
func navPolyZ(corners []vec3nav, x, y float64) (float64, bool) {
	// signed cross of edge a→b against p
	cross := func(ax, ay, bx, by float64) float64 {
		return (bx-ax)*(y-ay) - (by-ay)*(x-ax)
	}
	v0 := corners[0]
	for i := 1; i+1 < len(corners); i++ {
		v1, v2 := corners[i], corners[i+1]
		d0 := cross(v0.x, v0.y, v1.x, v1.y)
		d1 := cross(v1.x, v1.y, v2.x, v2.y)
		d2 := cross(v2.x, v2.y, v0.x, v0.y)
		neg, pos := d0 < 0 || d1 < 0 || d2 < 0, d0 > 0 || d1 > 0 || d2 > 0
		if neg && pos {
			continue // outside this fan triangle (mixed signs)
		}
		a0, a1, a2 := math.Abs(d1), math.Abs(d2), math.Abs(d0) // vertex barycentric
		sum := a0 + a1 + a2
		if sum == 0 {
			continue // degenerate (collinear) fan triangle
		}
		return (a0*v0.z + a1*v1.z + a2*v2.z) / sum, true
	}
	return 0, false // inside no fan triangle: outside the polygon
}

// navAreaLink is one adjacency of the area graph.
type navAreaLink struct {
	to     int32 // area index
	ladder bool  // traversed via the ladder table (provenance)
}

// navReach snaps seeds to surfaces (the geometric snap rule, minus the
// void-floor exclusion — the nav union has no death planes) and BFSes the
// area graph from them, then stamps every surface of every reached area.
func (a *Analysis) navReach(seeds []Seed, nav *navmesh.File, diag *NavDiag) error {
	ordered := append([]Seed(nil), seeds...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Label < ordered[j].Label })

	// Adjacency: file edge connections (per side, as stored) + ladder links
	// (bottom ↔ each top area, bottom ↔ bottom left/right — the ladder is
	// climbable both ways).
	adj := make([][]navAreaLink, len(nav.Areas))
	adjSeen := make([]map[int32]bool, len(nav.Areas))
	for i := range adjSeen {
		adjSeen[i] = map[int32]bool{}
	}
	addLink := func(from, to int32, ladder bool) {
		if from == to || adjSeen[from][to] {
			return
		}
		adjSeen[from][to] = true
		adj[from] = append(adj[from], navAreaLink{to: to, ladder: ladder})
	}
	for ai := range nav.Areas {
		for _, side := range nav.Areas[ai].Connections {
			for _, c := range side {
				tgt, ok := nav.AreaByID[c.Area]
				if !ok {
					diag.UnknownEdges++
					continue
				}
				diag.ConnectionEdges++
				addLink(int32(ai), int32(tgt), false)
			}
		}
	}
	type ladderEnds struct{ base, tops, sides []int32 }
	var ladderList []ladderEnds
	for li := range nav.Ladders {
		l := &nav.Ladders[li]
		idx := func(id uint32) (int32, bool) {
			if id == 0 {
				return 0, false
			}
			v, ok := nav.AreaByID[id]
			return int32(v), ok
		}
		le := ladderEnds{}
		if v, ok := idx(l.BottomArea); ok {
			le.base = append(le.base, v)
		}
		for _, id := range l.TopAreas() {
			if v, ok := idx(id); ok {
				le.tops = append(le.tops, v)
			}
		}
		for _, id := range []uint32{l.BottomLeft, l.BottomRight} {
			if v, ok := idx(id); ok {
				le.sides = append(le.sides, v)
			}
		}
		ladderList = append(ladderList, le)
		if len(le.base) > 0 {
			for _, t := range le.tops {
				diag.LadderLinks++
				addLink(le.base[0], t, true)
				addLink(t, le.base[0], true)
			}
			for _, s := range le.sides {
				diag.LadderLinks++
				addLink(le.base[0], s, true)
				addLink(s, le.base[0], true)
			}
		}
	}
	_ = ladderList

	// Snap each seed to its nearest occupied surface within SeedSnap
	// (same rule as the geometric path: nearest XY, ties by lower z then
	// lower index; no void-floor exclusion — the nav union contains no
	// death planes).
	type snap struct {
		ok     bool
		surf   int32
		z      float64
		gx, gy int32
	}
	snaps := make([]snap, len(ordered))
	diag.SeededAreas = make([]int, len(ordered))
	for si, sd := range ordered {
		snaps[si] = snap{}
		diag.SeededAreas[si] = -1
		out := SeedOutcome{Label: sd.Label, X: sd.X, Y: sd.Y, Z: math.NaN()}
		if a.p.SpawnGate && !strings.HasPrefix(sd.Label, "spawn") {
			// Spawn gate (Params.SpawnGate): not a BFS root on the nav
			// path either — the same owner rule, both paths.
			out.Gated = true
			a.Seeds = append(a.Seeds, out)
			continue
		}
		best, bestD := int32(-1), math.MaxFloat64
		for i := range a.Surfaces {
			if !a.Surfaces[i].occ {
				continue
			}
			n := a.Nodes[a.Surfaces[i].node]
			dx, dy := n.x-sd.X, n.y-sd.Y
			d2 := dx*dx + dy*dy
			if d2 > a.p.SeedSnap*a.p.SeedSnap {
				continue
			}
			s := &a.Surfaces[i]
			if best < 0 || d2 < bestD || (d2 == bestD &&
				(s.z < a.Surfaces[best].z || (s.z == a.Surfaces[best].z && i < int(best)))) {
				best, bestD = int32(i), d2
			}
		}
		if best < 0 {
			// No occupied nav cell within SeedSnap of a spawn/site anchor:
			// the mesh cannot answer reachability from here (measured:
			// train's T-spawn marker sits in a ~80u+ nav-coverage gap).
			return &SeedOutsideError{Label: sd.Label}
		}
		{
			nd := a.Nodes[a.Surfaces[best].node]
			out.Snapped = true
			out.GX = int(nd.gx)
			out.GY = int(nd.gy)
			out.Z = a.Surfaces[best].z
			snaps[si] = snap{ok: true, surf: best, z: a.Surfaces[best].z,
				gx: nd.gx, gy: nd.gy}
		}
		a.Seeds = append(a.Seeds, out)
	}

	// BFS over the area graph from the seeds' areas (seeds in label order;
	// FIFO queue → shortest hop depth; first seeder owns an area).
	type areaState struct {
		reached bool
		seed    int32
		depth   int32
		// island = admitted by the post-processing below (never by
		// directed traversal); via = the nav AREA ID of the reached area
		// whose edge admitted it (the drop edge's far end, 0 = none).
		island bool
		via    int32
	}
	states := make([]areaState, len(nav.Areas))
	type qItem struct{ area, seed, depth int32 }
	var queue []qItem
	for si, s := range snaps {
		if !s.ok {
			continue
		}
		ai := a.Surfaces[s.surf].patch
		diag.SeededAreas[si] = int(ai)
		if states[ai].reached {
			continue
		}
		states[ai] = areaState{reached: true, seed: int32(si), depth: 0}
		queue = append(queue, qItem{area: ai, seed: int32(si), depth: 0})
	}
	for head := 0; head < len(queue); head++ {
		it := queue[head]
		for _, link := range adj[it.area] {
			if states[link.to].reached {
				continue
			}
			if link.ladder {
				diag.LadderHops++
			}
			states[link.to] = areaState{reached: true, seed: it.seed, depth: it.depth + 1}
			queue = append(queue, qItem{area: link.to, seed: it.seed, depth: it.depth + 1})
		}
	}
	// Island admission (Params.IslandAdmit — the owner ruling, 2026-12-06:
	// "why don't we just take nav and do our own post-processing on it to
	// find those drop-only islands?"). A SECOND pass floods the UNDIRECTED
	// closure of the very same graph — every stored connection read both
	// ways, ladder links included — seeded from the whole directed-
	// reachable set, in ascending area order. What it newly reaches is
	// drop-only: undirectedly connected to the seed component, but every
	// stored path into them runs against a one-way edge. All 332 one-way
	// connections on de_nuke are stored DOWNWARD (measured, CS2.md "Nuke
	// Mini's roof"), i.e. jump-downs — so a reversed traversal is a climb
	// a player demonstrably made to be standing there, and the drop edge
	// itself is the evidence for admission. Areas the closure does NOT
	// reach (seed-less components — 8 on de_nuke) stay unreachable: no
	// edge, direct or reversed, ties them to a seed, and nothing
	// evidences a player ever standing on them.
	//
	// The admitted set is provenance only: it marks surfaces reachable
	// (with island = true) so stage 4 — which reads reach/z and nothing
	// else — forms zones over them exactly as over any other reachable
	// surface. The zone shapes themselves never carry the flag.
	if a.p.IslandAdmit {
		undir := make([][]int32, len(nav.Areas))
		for from, links := range adj {
			for _, l := range links {
				undir[from] = append(undir[from], l.to)
				undir[l.to] = append(undir[l.to], int32(from))
			}
		}
		var iqueue []int32
		for ai := range states { // every directed-reachable area, in index order
			if states[ai].reached {
				iqueue = append(iqueue, int32(ai))
			}
		}
		for head := 0; head < len(iqueue); head++ {
			u := iqueue[head]
			for _, v := range undir[u] {
				if states[v].reached {
					continue
				}
				states[v] = areaState{reached: true, seed: states[u].seed,
					depth: states[u].depth + 1, island: true,
					via: int32(nav.Areas[u].ID)}
				iqueue = append(iqueue, v)
				diag.IslandAreas++
			}
		}
	}

	// Area counts, AFTER admission: an admitted island counts as
	// reachable, a seed-less component as unreachable (with the option
	// off this is exactly the directed BFS's own tally).
	for ai, st := range states {
		if st.reached {
			diag.ReachableAreas++
		} else {
			diag.UnreachableAreas++
		}
		_ = ai
	}

	// Stamp surfaces: an area's reachability is its surfaces' provenance.
	// Island-admitted surfaces keep the same reach stamp (stage 4 reads
	// reach only) plus the island flag the tools report.
	for i := range a.Surfaces {
		st := states[a.Surfaces[i].patch]
		if st.reached {
			a.Surfaces[i].reach = true
			a.Surfaces[i].seed = st.seed
			a.Surfaces[i].depth = st.depth
			a.Surfaces[i].parent = -1
			if st.island {
				a.Surfaces[i].island = true
				a.Surfaces[i].islandArea = int32(nav.Areas[a.Surfaces[i].patch].ID)
				a.Surfaces[i].islandVia = st.via
				diag.IslandSurfaces++
			}
		}
	}
	a.islandAreas = diag.IslandAreas
	return nil
}
