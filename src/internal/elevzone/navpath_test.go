package elevzone

// The nav-backed path's pins: fallback is the geometric Analyze VERBATIM
// (byte-identical), the raster+BFS pipeline produces the expected cells /
// reachability / stage-4 boxes from a synthetic nav file, and the whole
// path is deterministic. Real-corpus behavior is pinned by the navzones
// dev-tool re-eval, not here.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/navmesh"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// navSynth builds the nav-backed fixture:
//
//	A1: square (0..64)² at z=0   — seeded area (conn → A2)
//	A2: square (0..64)² at z=120  — stacked above A1 (ambiguity pair)
//	A3: square (128..192)×(0..64) at z=0 — reachable ONLY via the ladder
//	A4: square (196..244)×(0..64) at z=0 — isolated (unreachable)
//
// The geometry's bounds enclose the nav union (frame check passes) but its
// own surfaces play no part in the nav path.
func navSynth() (Input, *navmesh.File) {
	quad := func(x0, y0, z0, x1, y1, z1 float32) []navmesh.Vec3 {
		return []navmesh.Vec3{
			{X: x0, Y: y0, Z: z0}, {X: x1, Y: y0, Z: z0},
			{X: x1, Y: y1, Z: z0}, {X: x0, Y: y1, Z: z0},
		}
	}
	nav := &navmesh.File{
		Areas: []navmesh.Area{
			{ID: 1, Corners: quad(0, 0, 0, 64, 64, 0),
				Connections: [][]navmesh.Connection{{{Area: 2, Edge: 0}}, {}, {}, {}}},
			{ID: 2, Corners: quad(0, 0, 120, 64, 64, 120),
				Connections: [][]navmesh.Connection{{{Area: 1, Edge: 0}}, {}, {}, {}}},
			{ID: 3, Corners: quad(128, 0, 0, 192, 64, 0),
				Connections: [][]navmesh.Connection{{}, {}, {}, {}}},
			{ID: 4, Corners: quad(196, 0, 0, 244, 64, 0),
				Connections: [][]navmesh.Connection{{}, {}, {}, {}}},
		},
		AreaByID: map[uint32]int{1: 0, 2: 1, 3: 2, 4: 3},
		Ladders: []navmesh.Ladder{{
			ID: 1, Width: 24,
			Top:    navmesh.Vec3{X: 160, Y: 32, Z: 0},
			Bottom: navmesh.Vec3{X: 32, Y: 32, Z: 0},
			Length: 128, Direction: 0,
			TopForward: 3, BottomArea: 1,
		}},
		Bounds: navmesh.Bounds{
			Min: navmesh.Vec3{X: 0, Y: 0, Z: 0},
			Max: navmesh.Vec3{X: 244, Y: 64, Z: 120},
		},
	}
	in := Input{
		Meshes: []source2.Mesh{boxMesh(0, -80, -80, 256, 144, 144)},
		Seeds:  []Seed{{Label: "s", X: 32, Y: 32}},
	}
	return in, nav
}

// layersJSON renders the stage-4 result + layer report — the byte
// comparison the fallback pin uses.
func layersJSON(t *testing.T, a *Analysis) string {
	t.Helper()
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	b, err := json.Marshal(a.Layers("synthetic", DefaultGap, cells, boxes))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// TestAnalyzeNavFallbackMatchesAnalyze pins the fail-soft contract: both
// fallback triggers (nil mesh = missing/unsupported; frame mismatch) run
// the geometric Analyze VERBATIM — byte-identical layer reports.
func TestAnalyzeNavFallbackMatchesAnalyze(t *testing.T) {
	in, _ := navSynth()

	geo, err := Analyze(in)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	want := layersJSON(t, geo)

	// Trigger 1: no mesh (missing .nav, or the loader mapping
	// ErrUnsupported at the parse seam).
	got, diag, err := AnalyzeNav(in, nil)
	if err != nil {
		t.Fatalf("AnalyzeNav(nil): %v", err)
	}
	if !diag.Fallback || diag.Reason == "" {
		t.Errorf("diag = %+v, want Fallback with Reason", diag)
	}
	if s := layersJSON(t, got); s != want {
		t.Errorf("nil-mesh fallback output differs from Analyze (%d vs %d bytes)",
			len(s), len(want))
	}

	// Trigger 2: frame mismatch (nav union outside the geometry's bounds).
	_, nav := navSynth()
	nav.Bounds = navmesh.Bounds{
		Min: navmesh.Vec3{X: 10000, Y: 10000, Z: 10000},
		Max: navmesh.Vec3{X: 11000, Y: 11000, Z: 11000},
	}
	got, diag, err = AnalyzeNav(in, nav)
	if err != nil {
		t.Fatalf("AnalyzeNav(shifted): %v", err)
	}
	if !diag.Fallback || !strings.Contains(diag.Reason, "frame") {
		t.Errorf("diag = %+v, want frame-mismatch Fallback", diag)
	}
	if s := layersJSON(t, got); s != want {
		t.Error("frame-mismatch fallback output differs from Analyze")
	}
}

// TestAnalyzeNavRasterAndBFS runs the nav path end to end on the fixture:
// cells rasterized per area with plane z, seeds snapped (lower z wins the
// stacked node), reachability through the connection AND the ladder-only
// link, isolation respected, and stage 4 producing the stacked pair's box.
func TestAnalyzeNavRasterAndBFS(t *testing.T) {
	in, nav := navSynth()
	a, diag, err := AnalyzeNav(in, nav)
	if err != nil {
		t.Fatalf("AnalyzeNav: %v", err)
	}
	if diag.Fallback {
		t.Fatalf("unexpected fallback: %s", diag.Reason)
	}
	if diag.Areas != 4 || diag.Ladders != 1 || diag.LadderLinks != 1 ||
		diag.ConnectionEdges != 2 || diag.UnknownEdges != 0 {
		t.Errorf("diag shape = %+v", diag)
	}
	// Cells: A1/A2 share 16, A3 16, A4 12 → 44 nodes; surfaces 16·2+16+12 = 60.
	if diag.Cells != 44 || len(a.Nodes) != 44 {
		t.Errorf("cells = %d (nodes %d), want 44", diag.Cells, len(a.Nodes))
	}
	if diag.Surfaces != 60 || len(a.Surfaces) != 60 {
		t.Errorf("surfaces = %d, want 60", diag.Surfaces)
	}
	occupied, reachable := a.ReachStats()
	if occupied != 60 || reachable != 48 {
		t.Errorf("occ/reach = %d/%d, want 60/48", occupied, reachable)
	}
	if diag.ReachableAreas != 3 || diag.UnreachableAreas != 1 {
		t.Errorf("areas reach = %d/%d, want 3/1", diag.ReachableAreas, diag.UnreachableAreas)
	}
	if diag.LadderHops != 1 {
		t.Errorf("ladder hops = %d, want 1 (A3 is ladder-only)", diag.LadderHops)
	}
	// Seed snapped to the stacked node's LOWER surface (area index 0).
	if len(a.Seeds) != 1 || !a.Seeds[0].Snapped || a.Seeds[0].Z != 0 ||
		diag.SeededAreas[0] != 0 {
		t.Errorf("seed = %+v seeded=%v", a.Seeds, diag.SeededAreas)
	}
	// Isolated area's surfaces are occupied but unreached.
	for i := range a.Surfaces {
		s := &a.Surfaces[i]
		if s.patch == 3 && s.reach {
			t.Errorf("surface %d (isolated area) reached", i)
		}
	}
	// Stage 4 sees the stacked pair: 16 ambiguous cells → one 64×64 box.
	cells, boxes := a.Ambiguity(DefaultGap, nil)
	if len(cells) != 16 {
		t.Errorf("ambiguous cells = %d, want 16", len(cells))
	}
	if len(boxes) != 1 {
		t.Fatalf("boxes = %d, want 1", len(boxes))
	}
	bx := boxes[0]
	if bx.X != 0 || bx.Y != 0 || bx.W != 64 || bx.H != 64 || bx.ReferenceZ != 60 {
		t.Errorf("box = %+v, want 64×64 at (0,0) ref z 60", bx)
	}
	if *bx.ZMin != -8 || *bx.ZMax != 128 { // cluster z ± Headroom
		t.Errorf("box z scope = [%.0f,%.0f), want [-8,128)", *bx.ZMin, *bx.ZMax)
	}
}

// navIslandSynth extends navSynth with A5 — a DROP-ONLY ISLAND. A5 is the
// roof stacked directly above A3 (the ladder-reachable floor, same XY) and
// its ONLY mesh contact is the one-way connection A5 → A3: a jump-down OUT
// of the island (the de_nuke one-way shape — every stored one-way edge on
// that map points downward). Directed reach never enters A5; the
// undirected closure does. A4 stays the seed-less control: no edge at all,
// so no post-processing may admit it.
func navIslandSynth() (Input, *navmesh.File) {
	quad := func(x0, y0, z0, x1, y1, z1 float32) []navmesh.Vec3 {
		return []navmesh.Vec3{
			{X: x0, Y: y0, Z: z0}, {X: x1, Y: y0, Z: z0},
			{X: x1, Y: y1, Z: z0}, {X: x0, Y: y1, Z: z0},
		}
	}
	in, nav := navSynth()
	nav.Areas = append(nav.Areas, navmesh.Area{
		ID: 5, Corners: quad(128, 0, 120, 192, 64, 120),
		Connections: [][]navmesh.Connection{{{Area: 3, Edge: 0}}, {}, {}, {}},
	})
	nav.AreaByID[5] = 4
	return in, nav
}

// TestNavIslandAdmission pins the island post-processing (owner ruling,
// 2026-12-06 — "take nav and do our own post-processing on it to find
// those drop-only islands"):
//
//   - OFF (the default, Params.IslandAdmit false) is the pre-admission
//     behavior byte-for-byte: the roof stays unreachable, no island
//     counter fires, stage 4 sees only the original stack.
//   - ON admits exactly the undirectedly-connected island, records the
//     admitting drop edge as provenance, and keeps the seed-less
//     component OUT (no edge ties it to a seed — no evidence a player
//     ever stands there).
//   - Stage 4 machinery is untouched: the admitted roof stacks over its
//     floor and the ambiguity pass emits the island's zone.
func TestNavIslandAdmission(t *testing.T) {
	run := func(admit bool) (*Analysis, NavDiag) {
		t.Helper()
		in, nav := navIslandSynth()
		p := DefaultParams()
		p.IslandAdmit = admit
		in.Params = &p
		a, diag, err := AnalyzeNav(in, nav)
		if err != nil {
			t.Fatalf("AnalyzeNav(admit=%v): %v", admit, err)
		}
		if diag.Fallback {
			t.Fatalf("unexpected fallback: %s", diag.Reason)
		}
		return a, diag
	}

	// --- OFF: the pre-admission baseline --------------------------------
	off, offDiag := run(false)
	if offDiag.IslandAdmit || offDiag.IslandAreas != 0 || offDiag.IslandSurfaces != 0 {
		t.Errorf("off diag = %+v, want no island admission", offDiag)
	}
	if occ, reach := off.ReachStats(); occ != 76 || reach != 48 {
		t.Errorf("off occ/reach = %d/%d, want 76/48 (A1+A2+A3 only)", occ, reach)
	}
	for i := range off.Surfaces {
		if off.Surfaces[i].island {
			t.Fatalf("off: surface %d flagged island with admission disabled", i)
		}
	}
	if offCells, offBoxes := off.Ambiguity(DefaultGap, nil); len(offCells) != 16 || len(offBoxes) != 1 {
		t.Errorf("off stage 4 = %d cells / %d boxes, want 16/1 (A1/A2 stack only)",
			len(offCells), len(offBoxes))
	}

	// --- ON: the island is admitted, the seed-less component is not ----
	on, onDiag := run(true)
	if !onDiag.IslandAdmit || onDiag.IslandAreas != 1 || onDiag.IslandSurfaces != 16 {
		t.Errorf("on diag = %+v, want island_admit with 1 area / 16 surfaces", onDiag)
	}
	if onDiag.ReachableAreas != 4 || onDiag.UnreachableAreas != 1 {
		t.Errorf("on areas reach = %d/%d, want 4 reachable / 1 seed-less",
			onDiag.ReachableAreas, onDiag.UnreachableAreas)
	}
	if occ, reach := on.ReachStats(); occ != 76 || reach != 64 {
		t.Errorf("on occ/reach = %d/%d, want 76/64 (the island adds its 16)", occ, reach)
	}
	// The seed-less component (A4, patch 3) is untouched in every mode.
	for i := range on.Surfaces {
		s := &on.Surfaces[i]
		if s.patch == 3 && (s.reach || s.island) {
			t.Errorf("surface %d: seed-less area admitted (reach=%v island=%v)",
				i, s.reach, s.island)
		}
	}
	// The island's surfaces are reachable ONLY through the closure, with
	// the drop edge (own area 5 → admitting area 3) as provenance.
	island := 0
	for i := range on.Surfaces {
		s := &on.Surfaces[i]
		if !s.island {
			continue
		}
		island++
		if !s.reach || s.patch != 4 {
			t.Errorf("surface %d: island=%v reach=%v patch=%d, want admitted roof",
				i, s.island, s.reach, s.patch)
		}
		if s.islandArea != 5 || s.islandVia != 3 {
			t.Errorf("surface %d: island edge %d→%d, want 5→3",
				i, s.islandArea, s.islandVia)
		}
	}
	if island != 16 {
		t.Errorf("island surfaces = %d, want 16", island)
	}
	// The probe readout carries the same provenance (the meshlab lab's
	// island-admitted cell).
	probes, ok := on.ProbeNode(8, 0) // centre (136, 8) — inside A3/A5
	if !ok || len(probes) != 2 {
		t.Fatalf("probe(8,0) = %v (%d surfaces), want the A3/A5 stack", ok, len(probes))
	}
	roof, floor := probes[0], probes[1] // z descending
	if roof.Z != 120 || !roof.Island || roof.IslandEdge == nil ||
		(*roof.IslandEdge)[0] != 5 || (*roof.IslandEdge)[1] != 3 {
		t.Errorf("roof probe = %+v edge %v, want island-admitted 5→3", roof, roof.IslandEdge)
	}
	if floor.Z != 0 || floor.Island || floor.IslandEdge != nil {
		t.Errorf("floor probe = %+v, want directed-reachable without island provenance", floor)
	}

	// Stage 4 is unchanged machinery: the admitted roof stacks over its
	// floor (120u > gap 65 → two clusters) and emits the island's zone
	// beside the original A1/A2 one.
	cells, boxes := on.Ambiguity(DefaultGap, nil)
	if len(cells) != 32 || len(boxes) != 2 {
		t.Fatalf("on stage 4 = %d cells / %d boxes, want 32/2 (both stacks)", len(cells), len(boxes))
	}
	var islandBox *Region
	for i := range boxes {
		b := &boxes[i]
		if b.X == 128 && b.Y == 0 {
			islandBox = b
		}
	}
	if islandBox == nil {
		t.Fatalf("no zone over the admitted island (boxes = %+v)", boxes)
	}
	if islandBox.W != 64 || islandBox.H != 64 || islandBox.ReferenceZ != 60 {
		t.Errorf("island box = %+v, want 64×64 at (128,0) ref z 60", islandBox)
	}
	if *islandBox.ZMin != -8 || *islandBox.ZMax != 128 {
		t.Errorf("island box z scope = [%.0f,%.0f), want [-8,128)", *islandBox.ZMin, *islandBox.ZMax)
	}

	// The layer report carries the counts and the per-cell flag.
	l := on.Layers("synthetic", DefaultGap, cells, boxes)
	if l.Counts["island_areas"] != 1 || l.Counts["island_surfaces"] != 16 {
		t.Errorf("layers island counts = %d/%d, want 1/16",
			l.Counts["island_areas"], l.Counts["island_surfaces"])
	}
	flagged := 0
	for _, row := range l.Surfaces {
		if row[11] == true {
			flagged++
		}
	}
	if flagged != 16 {
		t.Errorf("layers per-cell island flag = %d rows, want 16", flagged)
	}
	// And the SVG cell layer classifies the island distinctly (its own
	// NodeState, so the tools can color it apart from directed reach).
	if got := on.NodeStateCodes(); !containsState(got, StateIsland) {
		t.Error("node state layer never reports StateIsland")
	}

	// Determinism under admission: two ON runs are byte-identical.
	again, _ := run(true)
	if s1, s2 := layersJSON(t, on), layersJSON(t, again); s1 != s2 {
		t.Errorf("island admission is not deterministic (%d vs %d bytes)", len(s1), len(s2))
	}
}

// containsState reports whether a state list holds at least one entry.
func containsState(codes []NodeState, want NodeState) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

// TestAnalyzeNavDeterministic: two runs of the same nav input produce
// byte-identical stage-4 output and layer reports.
func TestAnalyzeNavDeterministic(t *testing.T) {
	run := func() string {
		in, nav := navSynth()
		a, _, err := AnalyzeNav(in, nav)
		if err != nil {
			t.Fatalf("AnalyzeNav: %v", err)
		}
		return layersJSON(t, a)
	}
	first, second := run(), run()
	if first != second {
		t.Error("two nav runs differ — output is not deterministic")
	}
}
