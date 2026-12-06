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
