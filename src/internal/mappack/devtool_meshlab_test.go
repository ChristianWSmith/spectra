package mappack

// The meshlab lab's HTTP API, tested headlessly: the page itself is
// verified by inspection (it is a dev tool — no GUI driving), but every
// endpoint's shape, the compute cache, the probe readout and the preset
// round-trip are pinned here against a synthetic lab, plus one
// real-worldcol end-to-end run when the local cache exists.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// meshlabFloor returns an up-facing quad spanning [x0,x1]×[y0,y1] at z —
// the synthetic lab's walkable surface.
func meshlabFloor(x0, y0, x1, y1, z float32) source2.Mesh {
	v := []source2.Vec3{
		{x0, y0, z}, {x1, y0, z}, {x1, y1, z}, {x0, y1, z},
	}
	return source2.Mesh{
		Min: source2.Vec3{x0, y0, z}, Max: source2.Vec3{x1, y1, z},
		Vertices: v,
		Triangles: []source2.Triangle{
			{0, 1, 2}, {0, 2, 3}, // CCW from above → up-facing
		},
	}
}

// meshlabSyntheticLab builds a lab without touching disk inputs: two
// disjoint ground floors (spawn root + site root, gap 256 > JumpDist) and
// a roof 200u above the spawn floor — reachable only through the ladder
// span (rise 200 > JumpRise 65), which is exactly the ladder-edge mode's
// fixture.
func meshlabSyntheticLab(t *testing.T) *meshlabLab {
	t.Helper()
	lab := &meshlabLab{
		mapName: "synthetic",
		outDir:  t.TempDir(),
		xf:      packXform{PosX: 0, PosY: 1024, Scale: 1},
		seeds: []elevzone.Seed{
			{Label: "spawn-ct", X: 8, Y: 8},
			{Label: "site-a", X: 520, Y: 520},
		},
		width: 1024, height: 1024,
		gap: elevzone.DefaultGap, fusion: true,
		initial: elevzone.DefaultParams(),
		meshes: []source2.Mesh{
			meshlabFloor(0, 0, 256, 256, 0),
			meshlabFloor(512, 512, 768, 768, 0),
			meshlabFloor(0, 0, 256, 256, 200),
		},
		ladders: []elevzone.LadderSpan{
			{MinX: 0, MinY: 0, MaxX: 256, MaxY: 256, ZBottom: 0, ZTop: 200},
		},
	}
	return lab
}

// TestMeshlabAPIEndToEnd drives the full API over httptest: meta, compute
// (default params), the ladder-edge mode's effect on reachability and
// zones, a warm-cache recompute (byte-equal), probe, and the preset
// save/list/load round-trip.
func TestMeshlabAPIEndToEnd(t *testing.T) {
	lab := meshlabSyntheticLab(t)
	srv := httptest.NewServer(lab.handler())
	defer srv.Close()

	// The page is served at / (self-contained HTML).
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "meshlab") {
		t.Fatalf("GET /: status %d, %d bytes without the page title", res.StatusCode, len(page))
	}

	// /meta: defaults + seeds.
	res, err = http.Get(srv.URL + "/meta")
	if err != nil {
		t.Fatalf("GET /meta: %v", err)
	}
	var meta meshlabMeta
	if err := json.NewDecoder(res.Body).Decode(&meta); err != nil {
		t.Fatalf("GET /meta: %v", err)
	}
	_ = res.Body.Close()
	if meta.Map != "synthetic" || meta.DefaultParams.WalkStep != elevzone.WalkStep {
		t.Fatalf("meta: %+v", meta)
	}
	if len(meta.Seeds) != 2 {
		t.Fatalf("meta seeds: %d, want 2", len(meta.Seeds))
	}

	// POST /compute with the ladder mode on: the roof becomes reachable
	// through the vertical edge, and stage 4 emits its boxes.
	compute := func(body string) *meshlabResponse {
		t.Helper()
		res, err := http.Post(srv.URL+"/compute", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST /compute: %v", err)
		}
		defer res.Body.Close() //nolint:errcheck // test reads are best-effort
		if res.StatusCode != 200 {
			raw, _ := io.ReadAll(res.Body)
			t.Fatalf("POST /compute: %d: %s", res.StatusCode, raw)
		}
		var resp meshlabResponse
		if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
			t.Fatalf("POST /compute decode: %v", err)
		}
		return &resp
	}
	first := compute(`{"params":{"ladder_mode":2},"gap":65,"fusion":true}`)
	if first.Counts["nodes"] == 0 || len(first.StateRuns) == 0 {
		t.Fatalf("compute: empty cell layer (nodes=%d runs=%d)",
			first.Counts["nodes"], len(first.StateRuns))
	}
	if first.Counts["reachable"] != first.Counts["occupied"] {
		t.Fatalf("ladder mode 2 left ground unreachable: occ=%d reach=%d",
			first.Counts["occupied"], first.Counts["reachable"])
	}
	if len(first.LadderEdges) == 0 {
		t.Fatal("ladder mode 2 recorded no ladder edge")
	}
	if len(first.Zones) == 0 {
		t.Fatal("stacked reachable floors produced no stage-4 boxes")
	}
	if len(first.Ladders) != 1 || len(first.Hand) != 0 {
		t.Fatalf("reference layers: ladders=%d hand=%d", len(first.Ladders), len(first.Hand))
	}
	if len(first.BandRuns) == 0 {
		t.Fatalf("band layer missing (bands=%d)", len(first.BandRuns))
	}

	// Warm cache: the same request must be byte-equal (all stages reused).
	warm := compute(`{"params":{"ladder_mode":2},"gap":65,"fusion":true}`)
	first.ComputeMs, warm.ComputeMs = 0, 0 // wall time, not geometry
	f1, _ := json.Marshal(first)
	f2, _ := json.Marshal(warm)
	if string(f1) != string(f2) {
		t.Fatalf("warm recompute diverged (%d vs %d bytes)", len(f1), len(f2))
	}

	// Stage-4-only change re-runs stage 4, not the lattice.
	gap72 := compute(`{"params":{"ladder_mode":2},"gap":72,"fusion":true}`)
	if len(gap72.Zones) == 0 {
		t.Fatal("gap 72 produced no boxes")
	}

	// Absent layers must be EMPTY arrays, never null: the page iterates
	// every layer unconditionally (a ladder-off compute has no ladder
	// edges, a hand-less synthetic lab has no hand boxes).
	off := compute(`{"params":{},"gap":65,"fusion":true}`)
	offJSON, _ := json.Marshal(off)
	if bytes.Contains(offJSON, []byte(":null")) {
		t.Fatalf("compute response carries null layer arrays: %s", offJSON)
	}

	// /probe on the spawn node (gx=0, gy=0 → centre (8, 8)).
	res, err = http.Get(srv.URL + "/probe?gx=0&gy=0")
	if err != nil {
		t.Fatalf("GET /probe: %v", err)
	}
	var probe struct {
		Found    bool                   `json:"found"`
		Surfaces []elevzone.SurfaceInfo `json:"surfaces"`
	}
	if err := json.NewDecoder(res.Body).Decode(&probe); err != nil {
		t.Fatalf("probe decode: %v", err)
	}
	_ = res.Body.Close()
	// The cell stacks ground (z0, spawn-rooted → reachable) under the
	// roof (z200, ladder-only → unreachable under the last compute's
	// ladder-off params); surfaces come back z-descending: roof first
	// (unreachable), ground second (reachable).
	if !probe.Found || len(probe.Surfaces) != 2 ||
		probe.Surfaces[0].Reach || !probe.Surfaces[1].Reach {
		t.Fatalf("probe: %+v", probe)
	}

	// Preset save → list → load round-trip.
	p := elevzone.DefaultParams()
	p.WalkStep = 24
	raw, _ := json.Marshal(p)
	res, err = http.Post(srv.URL+"/preset?name=tune-a", "application/json", strings.NewReader(string(raw)))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("save preset: %v %d", err, res.StatusCode)
	}
	_ = res.Body.Close()
	res, err = http.Get(srv.URL + "/presets")
	if err != nil {
		t.Fatalf("list presets: %v", err)
	}
	var names []string
	_ = json.NewDecoder(res.Body).Decode(&names)
	_ = res.Body.Close()
	if len(names) != 1 || names[0] != "tune-a" {
		t.Fatalf("presets: %v", names)
	}
	res, err = http.Get(srv.URL + "/preset?name=tune-a")
	if err != nil {
		t.Fatalf("load preset: %v", err)
	}
	var back elevzone.Params
	if err := json.NewDecoder(res.Body).Decode(&back); err != nil {
		t.Fatalf("load preset decode: %v", err)
	}
	_ = res.Body.Close()
	if back.WalkStep != 24 {
		t.Fatalf("preset round trip: walk_step %v, want 24", back.WalkStep)
	}
}

// TestMeshlabLabLoadsLocalWorldcol is the real-input end-to-end: the
// bundled meta + the local worldcol cache + the radar go through
// loadMeshlabLab and one full compute (the geometry pipeline on real
// data), then a warm recompute must be byte-equal — the cache must never
// change what the lab reports. Skipped without the local cache (CI) and
// under -short (the compute is minutes of geometry).
func TestMeshlabLabLoadsLocalWorldcol(t *testing.T) {
	if testing.Short() {
		t.Skip("real-worldcol compute is not short")
	}
	wc := filepath.Join(os.TempDir(), "cs2find")
	if _, err := os.Stat(filepath.Join(wc, "de_nuke.worldcol")); err != nil {
		t.Skip("no local de_nuke.worldcol (run `cs2find worldcol --map de_nuke` first)")
	}
	dt := &devTool{stdout: io.Discard, stderr: io.Discard}
	lab, code := dt.loadMeshlabLab("de_nuke", t.TempDir(), wc, "")
	if code != 0 {
		t.Fatalf("loadMeshlabLab: exit %d", code)
	}
	resp, err := lab.compute(elevzone.DefaultParams(), elevzone.DefaultGap, true)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if resp.Counts["nodes"] == 0 || len(resp.StateRuns) == 0 || len(resp.Nav) == 0 {
		t.Fatalf("real compute: nodes=%d runs=%d nav=%d",
			resp.Counts["nodes"], len(resp.StateRuns), len(resp.Nav))
	}
	if len(resp.Seeds) != 4 {
		t.Fatalf("real compute seeds: %d, want 4", len(resp.Seeds))
	}
	warm, err := lab.compute(elevzone.DefaultParams(), elevzone.DefaultGap, true)
	if err != nil {
		t.Fatalf("warm compute: %v", err)
	}
	resp.ComputeMs, warm.ComputeMs = 0, 0 // wall time, not geometry
	w1, _ := json.Marshal(resp)
	w2, _ := json.Marshal(warm)
	if string(w1) != string(w2) {
		t.Fatalf("warm real recompute diverged (%d vs %d bytes)", len(w1), len(w2))
	}
}
