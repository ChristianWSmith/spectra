package mappack

// `cs2find meshlab` — the owner's visual tuning lab for Spectra's OWN nav
// mesh and the elevation zones it feeds. A local HTTP server renders one
// map's derived mesh as a layered canvas over the radar: walkable cells
// colored by reachability state (reachable-from-spawn vs unreachable —
// the key signal), graph edges by class, spawn markers, ladder
// candidates, the resulting stage-4 zones, the hand-box reference and
// the shipped Valve-nav union as a comparison outline. Every bound in
// internal/elevzone.Params is a control; changing one debounces a
// recompute and the fresh geometry comes back as layer geometry (layer
// TOGGLES are client-side — no recompute).
//
// Self-contained: the page is embedded (meshlab.html), no npm/build step.
// Outputs are prototype artifacts derived from the local install: the
// radar/worldcol/render inputs are read in place, and the --out dir
// holds the static bundle (params JSON + SVG + full layer JSON) plus the
// preset directory — NEVER commit them (the Valve-IP notice says so).
//
// Posture: READ-ONLY over the install; the server binds 127.0.0.1 only.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/navmesh"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// meshlabPage is the self-contained lab page (no npm/build step).
//
//go:embed meshlab.html
var meshlabPage []byte

// meshlabUsageLine is `cs2find meshlab` help.
const meshlabUsageLine = "usage: cs2find meshlab --map <map> [--port 8899] [--params <file>] [--out dir] [--worldcol dir]   (interactive reachability-tuning lab; serves http://127.0.0.1:<port> until Ctrl-C)"

// meshlabDefaultPort is the lab's default port (a fixed, well-away port —
// the tool must never race the dev Vite server or the app).
const meshlabDefaultPort = 8899

// toolDefaultParams is the LAB's default preset: production bounds with
// the owner's spawn-gating rule ON ("if you can't reach a spot from
// spawn, you can't reach it at all" — the lab explores it, production
// stays unchanged until the owner ratifies; a preset or the control can
// turn it off).
func toolDefaultParams() elevzone.Params {
	p := elevzone.DefaultParams()
	p.SpawnGate = true
	// Island admission defaults ON in the lab (the owner ruling, 2026-12-06
	// — shipped nav IS the substrate): the checkbox A/Bs it live, and the
	// OFF side is byte-identical to the pre-repair run.
	p.IslandAdmit = true
	return p
}

// meshlabEdgeCap is the largest number of jump/fall edge lines returned;
// beyond it the edges are evenly subsampled (the SVG overlay's rule).
const meshlabEdgeCap = 20000

// cmdMeshlab runs the lab (blocking — the server is the command).
func (dt *devTool) cmdMeshlab(args []string) int {
	if devToolHelpRequested(args) {
		dt.printf("%s\n", meshlabUsageLine)
		return 0
	}
	var want, out, wcDir, paramsFile string
	port := meshlabDefaultPort
	for i := 0; i < len(args); i++ {
		a := args[i]
		need := func(flag string) (string, bool) {
			if i+1 >= len(args) {
				dt.errorf("meshlab: %s needs a value\n", flag)
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "--map":
			v, ok := need("--map")
			if !ok {
				return 2
			}
			want = v
		case "--port":
			v, ok := need("--port")
			if !ok {
				return 2
			}
			p, err := strconv.Atoi(v)
			if err != nil || p < 1024 || p > 65535 {
				dt.errorf("meshlab: --port must be a TCP port number (got %q)\n", v)
				return 2
			}
			port = p
		case "--params":
			v, ok := need("--params")
			if !ok {
				return 2
			}
			paramsFile = v
		case "-o", "--out":
			v, ok := need(a)
			if !ok {
				return 2
			}
			out = v
		case "--worldcol":
			v, ok := need("--worldcol")
			if !ok {
				return 2
			}
			wcDir = v
		default:
			dt.errorf("meshlab: unexpected argument %q\n", a)
			return 2
		}
	}
	if want == "" {
		dt.errorf("%s\n", meshlabUsageLine)
		return 2
	}
	if !supportedMaps[want] {
		dt.errorf("meshlab: %q is not a supported map (have: %s)\n",
			want, strings.Join(SupportedWorldCollisionMaps(), " "))
		return 1
	}
	if out == "" {
		out = filepath.Join(os.TempDir(), "cs2find", "meshlab")
	}
	if wcDir == "" {
		wcDir = out
	}
	lab, code := dt.loadMeshlabLab(want, out, wcDir, paramsFile)
	if code != 0 {
		return code
	}
	return dt.serveMeshlab(lab, port)
}

// meshlabLab is one map's loaded world for the lab: inputs read once,
// every request recomputed from them under params.
type meshlabLab struct {
	dt      *devTool
	mapName string
	outDir  string

	xf     packXform
	seeds  []elevzone.Seed
	ref    []elevzone.Rect
	bands  []elevzone.Band
	width  int
	height int
	radar  []byte

	meshes  []source2.Mesh
	hulls   []source2.Hull
	ladders []elevzone.LadderSpan

	// Best-effort reference layers (failure is reported in the response,
	// never fatal): ladder material spans and the shipped nav polygons.
	// navFile keeps the parsed .nav so the lab can COMPUTE on it (the
	// nav substrate) as well as outline it; nil with navErr set.
	ladderErr string
	navErr    string
	radarErr  string
	navFile   *navmesh.File
	navPolys  [][][2]float64

	initial elevzone.Params // the --params preset, or defaults
	gap     int
	fusion  bool

	mu  sync.Mutex
	cur *meshlabRun
}

// meshlabRun is one computed state (kept for /probe and the bundle).
type meshlabRun struct {
	analysis *elevzone.Analysis
	cells    []elevzone.AmbCell
	boxes    []elevzone.Region
	params   elevzone.Params
	gap      int
	fusion   bool
	// substrate is which pipeline produced the analysis ("nav" or
	// "geo") — the cache must never reuse one under the other — and
	// diag the nav path's provenance (island counts; zero on geometry).
	substrate string
	diag      elevzone.NavDiag
}

// loadMeshlabLab reads every input for one map: bundled meta (transform,
// spawns, hand zones), the worldcol (extracting it on demand through the
// product's own extractor when missing), the radar image, and the
// best-effort ladder/nav reference layers.
func (dt *devTool) loadMeshlabLab(name, out, wcDir, paramsFile string) (*meshlabLab, int) {
	lab := &meshlabLab{dt: dt, mapName: name, outDir: out,
		gap: elevzone.DefaultGap, fusion: true,
		initial: toolDefaultParams()}
	if paramsFile != "" {
		raw, err := os.ReadFile(paramsFile)
		if err != nil {
			dt.errorf("meshlab: --params: %v\n", err)
			return nil, 1
		}
		var p elevzone.Params
		if err := json.Unmarshal(raw, &p); err != nil {
			dt.errorf("meshlab: --params: %v\n", err)
			return nil, 1
		}
		lab.initial = p.Normalized()
	}
	metaDir, err := findBundledMetaDir()
	if err != nil {
		dt.errorf("meshlab: %v\n", err)
		return nil, 1
	}
	meta, err := readBundledMeta(filepath.Join(metaDir, name, "meta.json"))
	if err != nil {
		dt.errorf("meshlab: %s: %v\n", name, err)
		return nil, 1
	}
	if meta == nil || meta.Transform == nil {
		dt.errorf("meshlab: %s: bundled meta (or its transform) is required for the lab\n", name)
		return nil, 1
	}
	lab.xf = *meta.Transform
	lab.seeds = metaSeedWorldPoints(meta)
	lab.ref = packRegionsToRects(meta.ElevationRegions)
	lab.width, lab.height = radarWidth(meta), radarHeight(meta)
	if lab.width == 0 {
		lab.width = 1024
	}
	if lab.height == 0 {
		lab.height = 1024
	}
	bands, _ := resolveBands(meta, nil)
	lab.bands = bands

	// Worldcol: read the cache, else extract it (product's own extractor,
	// same path `cs2find worldcol` uses).
	wcPath := filepath.Join(wcDir, name+".worldcol")
	if _, err := os.Stat(wcPath); err != nil {
		cs2, cerr := devToolCS2Dir(dt.manual)
		if cerr != nil {
			dt.errorf("meshlab: %s (run `cs2find worldcol --map %s -o %s` first)\n", cerr, name, wcDir)
			return nil, 1
		}
		if err := os.MkdirAll(wcDir, 0o755); err != nil {
			dt.errorf("meshlab: %v\n", err)
			return nil, 1
		}
		dt.printf("meshlab: extracting %s.worldcol (first run)…\n", name)
		if _, _, err := ExtractWorldCollision(cs2, name, wcDir); err != nil {
			dt.errorf("meshlab: worldcol: %v\n", err)
			return nil, 1
		}
	}
	f, err := os.Open(wcPath)
	if err != nil {
		dt.errorf("meshlab: %s\n", err)
		return nil, 1
	}
	meshes, hulls, rerr := source2.ReadShapes(f)
	_ = f.Close()
	if rerr != nil {
		dt.errorf("meshlab: read worldcol: %v\n", rerr)
		return nil, 1
	}
	lab.meshes, lab.hulls = meshes, hulls

	// Radar base image (the data dir's own — read in place). Best-effort
	// like the other reference layers: a re-running asset extraction may
	// not have written it yet, and the lab still computes without a
	// background (the page draws its layers over an empty canvas).
	radar, rerr := os.ReadFile(filepath.Join(data.MapsDir(), name, "radar.png"))
	if rerr != nil {
		lab.radarErr = rerr.Error()
	} else {
		lab.radar = radar
	}

	// Best-effort reference layers — a missing one degrades to a reported
	// error string in the response, never a failed load.
	lab.loadLadderSpans()
	lab.loadNavPolys()
	if err := os.MkdirAll(filepath.Join(out, "presets"), 0o755); err != nil {
		dt.errorf("meshlab: %v\n", err)
		return nil, 1
	}
	return lab, 0
}

// --- compute -----------------------------------------------------------------

// meshlabXform is the world→radar-pixel transform the page projects with
// (the README formula: px=(x−pos_x)/scale, py=(pos_y−y)/scale).
type meshlabXform struct {
	PosX  float64 `json:"pos_x"`
	PosY  float64 `json:"pos_y"`
	Scale float64 `json:"scale"`
}

// meshlabSeed is one spawn/site marker in pixel space.
type meshlabSeed struct {
	Label   string  `json:"label"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Snapped bool    `json:"snapped"`
	Gated   bool    `json:"gated"`
	Z       float64 `json:"z"`
	GX      int     `json:"gx"`
	GY      int     `json:"gy"`
}

// meshlabResponse is one compute result: layer geometry in radar pixel
// space (the client draws; toggles never recompute).
type meshlabResponse struct {
	Map       string             `json:"map"`
	Width     int                `json:"width"`
	Height    int                `json:"height"`
	Transform meshlabXform       `json:"transform"`
	Params    elevzone.Params    `json:"params"`
	Gap       int                `json:"gap"`
	Fusion    bool               `json:"fusion"`
	Counts    map[string]int     `json:"counts"`
	Stages    map[string]float64 `json:"stages"`
	// StateRuns / BandRuns: RLE rects [x0, y0, x1, y1, value] in pixel
	// space (value = NodeState, or the band index / -1 for bandRuns).
	StateRuns [][]float64 `json:"state_runs"`
	BandRuns  [][]float64 `json:"band_runs"`
	// Edges: [x0, y0, x1, y1] pixel lines, subsampled over the cap.
	Jumps [][]float64 `json:"jumps"`
	Falls [][]float64 `json:"falls"`
	// LadderEdges are the mode-2 climbs; Ladders the candidate spans
	// [x0, y0, x1, y1, z_bottom, z_top] (pixel rect, world z).
	LadderEdges [][]float64 `json:"ladder_edges"`
	Ladders     [][]float64 `json:"ladders"`
	// Zones the generated stage-4 boxes; Hand the meta's hand reference.
	Zones [][]float64 `json:"zones"`
	Hand  [][]float64 `json:"hand"`
	// Substrate is the pipeline that produced this run ("nav" = the
	// shipped .nav + island admission, "geo" = the own-mesh geometry);
	// NavFallback reports a fallback triad hit (geometry ran under a nav
	// request, with the reason) — never silent.
	Substrate   string `json:"substrate"`
	NavFallback string `json:"nav_fallback,omitempty"`
	// Nav is the shipped Valve-nav union (area outlines) — the reference
	// overlay whose LACK of structure motivates this tool.
	Nav       [][][]float64   `json:"nav"`
	Seeds     []meshlabSeed   `json:"seeds"`
	Bands     []elevzone.Band `json:"bands"`
	LadderErr string          `json:"ladder_err,omitempty"`
	NavErr    string          `json:"nav_err,omitempty"`
	ComputeMs int64           `json:"compute_ms"`
}

// Substrates the lab can compute on: "geo" (the own-mesh geometry
// pipeline) and "nav" (the shipped .nav — occupancy, reach and the
// drop-only-island admission of Params.IslandAdmit).
const (
	substrateGeo = "geo"
	substrateNav = "nav"
)

// compute runs the full pipeline for one params set and returns the
// response (also keeping the analysis for /probe and writing the static
// bundle when an out dir is set). Stages 1–2 are cached across computes:
// a reach-bound change re-runs only the BFS (RerunReach), a stage-4-only
// change re-runs only stage 4 — the interactive loop never pays the
// full lattice twice. The nav substrate has no partial re-run: a params
// change rebuilds through AnalyzeNav (its raster ignores the geometry
// bounds, and RerunReach refuses a nav-backed analysis by contract).
func (lab *meshlabLab) compute(p elevzone.Params, gap int, fusion bool, substrate string) (*meshlabResponse, error) {
	start := time.Now()
	if gap <= 0 {
		gap = elevzone.DefaultGap
	}
	p = p.Normalized()
	if substrate == "" {
		substrate = substrateGeo
	}
	if substrate != substrateGeo && substrate != substrateNav {
		return nil, fmt.Errorf("unknown substrate %q (want %q or %q)",
			substrate, substrateNav, substrateGeo)
	}

	lab.mu.Lock()
	defer lab.mu.Unlock()

	var analysis *elevzone.Analysis
	var diag elevzone.NavDiag
	navFallback := ""
	reachReused := false
	cached := lab.cur
	if cached != nil && cached.substrate == substrate &&
		stage12Key(cached.params) == stage12Key(p) {
		if reachKey(cached.params) == reachKey(p) {
			analysis = cached.analysis // stages 1–3 all reusable
			diag = cached.diag
			reachReused = true
		} else if substrate == substrateGeo {
			if err := cached.analysis.RerunReach(p, lab.seeds, lab.ladders); err != nil {
				return nil, err
			}
			analysis = cached.analysis
		} // nav + reach change: fall through to a full AnalyzeNav
	}
	if analysis == nil {
		in := elevzone.Input{
			Meshes:  lab.meshes,
			Hulls:   lab.hulls,
			Seeds:   lab.seeds,
			Params:  &p,
			Ladders: lab.ladders,
		}
		var err error
		if substrate == substrateNav {
			if lab.navFile == nil {
				reason := lab.navErr
				if reason == "" {
					reason = "no shipped .nav entry"
				}
				return nil, fmt.Errorf("nav substrate unavailable for %s: %s",
					lab.mapName, reason)
			}
			var d elevzone.NavDiag
			analysis, d, err = elevzone.AnalyzeNav(in, lab.navFile)
			diag = d
			if err == nil && d.Fallback {
				// The fallback triad ran geometry under a nav request —
				// reported in the response, never silent.
				navFallback = d.Reason
			}
		} else {
			analysis, err = elevzone.Analyze(in)
		}
		if err != nil {
			return nil, err
		}
	}
	opts := elevzone.Stage4Opts{FusionOff: !fusion}
	var cells []elevzone.AmbCell
	var boxes []elevzone.Region
	if cached != nil && reachReused && cached.gap == gap && cached.fusion == fusion {
		cells, boxes = cached.cells, cached.boxes // stage 4 reusable too
	} else {
		cells, boxes = analysis.AmbiguityWith(gap, lab.bands, opts)
	}

	tf := meshlabXform{PosX: lab.xf.PosX, PosY: lab.xf.PosY, Scale: lab.xf.Scale}
	px := func(wx, wy float64) (float64, float64) {
		return round1px((wx - tf.PosX) / tf.Scale), round1px((tf.PosY - wy) / tf.Scale)
	}
	resp := &meshlabResponse{
		Map: lab.mapName, Width: lab.width, Height: lab.height,
		Transform: tf, Params: p, Gap: gap, Fusion: fusion,
		Bands: lab.bands, LadderErr: lab.ladderErr, NavErr: lab.navErr,
		Substrate: substrate, NavFallback: navFallback,
	}
	occupied, reachable := analysis.ReachStats()
	resp.Counts = map[string]int{
		"nodes": len(analysis.Nodes), "surfaces": len(analysis.Surfaces),
		"occupied": occupied, "reachable": reachable,
		"jump_edges": len(analysis.Jumps), "fall_edges": len(analysis.Falls),
		"ambiguous_cells": len(cells), "boxes": len(boxes),
		"ladder_spans": len(lab.ladders), "nav_areas": len(lab.navPolys),
	}
	if substrate == substrateNav {
		// The nav path's provenance in the stats bar: how many areas the
		// directed reach got, how many the island admission added, how
		// many stayed out (seed-less components), and whether the
		// fallback triad ran instead.
		resp.Counts["nav_reachable_areas"] = diag.ReachableAreas
		resp.Counts["nav_unreachable_areas"] = diag.UnreachableAreas
		resp.Counts["island_admit"] = b2i(diag.IslandAdmit)
		resp.Counts["island_areas"] = diag.IslandAreas
		resp.Counts["island_surfaces"] = diag.IslandSurfaces
		resp.Counts["nav_fallback"] = b2i(diag.Fallback)
	}
	resp.Stages = analysis.Stages

	// Cell layers: RLE over the (gy, gx)-sorted lattice.
	codes := analysis.NodeStateCodes()
	refs := analysis.NodeRefs()
	noderect := func(i, j int) []float64 {
		nd := refs[i]
		x0, y0 := px(float64(nd.GX)*elevzone.CellSize, float64(nd.GY+1)*elevzone.CellSize)
		x1, _ := px(float64(refs[j-1].GX+1)*elevzone.CellSize, 0)
		_, y1 := px(0, float64(nd.GY)*elevzone.CellSize)
		return []float64{x0, y0, x1, y1}
	}
	for i := 0; i < len(refs); {
		nd := refs[i]
		j := i + 1
		for j < len(refs) && refs[j].GY == nd.GY &&
			refs[j].GX == nd.GX+(j-i) && codes[j] == codes[i] {
			j++
		}
		r := noderect(i, j)
		resp.StateRuns = append(resp.StateRuns,
			[]float64{r[0], r[1], r[2], r[3], float64(codes[i])})
		i = j
	}
	// Band runs: the band of each node's TOP OCCUPIED surface (-1 none).
	topZs := analysis.NodeTopOccupiedZ()
	nodeBand := make([]int32, len(refs))
	for i := range nodeBand {
		if topZs[i] > -1e29 {
			nodeBand[i] = int32(bandIndexForTool(topZs[i], lab.bands))
		} else {
			nodeBand[i] = -1
		}
	}
	for i := 0; i < len(refs); {
		nd := refs[i]
		j := i + 1
		for j < len(refs) && refs[j].GY == nd.GY &&
			refs[j].GX == nd.GX+(j-i) && nodeBand[j] == nodeBand[i] {
			j++
		}
		r := noderect(i, j)
		resp.BandRuns = append(resp.BandRuns,
			[]float64{r[0], r[1], r[2], r[3], float64(nodeBand[i])})
		i = j
	}

	// Edges (subsampled over the cap — the SVG rule).
	resp.Jumps = edgeLines(analysis.JumpEdges(), analysis, px)
	resp.Falls = edgeLines(analysis.FallEdges(), analysis, px)
	resp.LadderEdges = edgeLines(analysis.LadderEdges(), analysis, px)

	// Ladder candidate spans: pixel rect + world z.
	for _, sp := range lab.ladders {
		x0, y0 := px(sp.MinX, sp.MaxY)
		x1, y1 := px(sp.MaxX, sp.MinY)
		resp.Ladders = append(resp.Ladders,
			[]float64{x0, y0, x1, y1, sp.ZBottom, sp.ZTop})
	}
	// Generated zones and the hand reference.
	for _, b := range boxes {
		x0, y0 := px(b.X, b.Y+b.H)
		x1, y1 := px(b.X+b.W, b.Y)
		resp.Zones = append(resp.Zones, []float64{x0, y0, x1, y1})
	}
	for _, r := range lab.ref {
		x0, y0 := px(r.X, r.Y+r.H)
		x1, y1 := px(r.X+r.W, r.Y)
		resp.Hand = append(resp.Hand, []float64{x0, y0, x1, y1})
	}
	// Valve-nav reference polygons.
	for _, poly := range lab.navPolys {
		out := make([][]float64, 0, len(poly))
		for _, pt := range poly {
			x, y := px(pt[0], pt[1])
			out = append(out, []float64{x, y})
		}
		resp.Nav = append(resp.Nav, out)
	}
	// Seeds.
	for _, so := range analysis.Seeds {
		x, y := px(so.X, so.Y)
		z := so.Z
		if z != z { // NaN = never snapped
			z = 0
		}
		resp.Seeds = append(resp.Seeds, meshlabSeed{
			Label: so.Label, X: x, Y: y, Snapped: so.Snapped,
			Gated: so.Gated, Z: z, GX: so.GX, GY: so.GY,
		})
	}
	resp.ComputeMs = time.Since(start).Milliseconds()

	// Never null: an absent layer is an EMPTY array — the page iterates
	// every layer unconditionally (a nil slice would marshal to null).
	resp.StateRuns = nn(resp.StateRuns)
	resp.BandRuns = nn(resp.BandRuns)
	resp.Jumps = nn(resp.Jumps)
	resp.Falls = nn(resp.Falls)
	resp.LadderEdges = nn(resp.LadderEdges)
	resp.Ladders = nn(resp.Ladders)
	resp.Zones = nn(resp.Zones)
	resp.Hand = nn(resp.Hand)
	resp.Nav = nn(resp.Nav)
	resp.Seeds = nn(resp.Seeds)
	resp.Bands = nn(resp.Bands)

	lab.cur = &meshlabRun{analysis: analysis, cells: cells, boxes: boxes,
		params: p, gap: gap, fusion: fusion, substrate: substrate, diag: diag}

	lab.writeBundle(resp, p, gap, fusion, analysis, cells, boxes)
	return resp, nil
}

// nn coalesces a nil slice to an empty one — JSON null never reaches the
// page's layer loops.
func nn[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// stage12Key is the params fingerprint over the bounds stages 1–2 read
// (walkable normal + clearance box): equal keys mean the cached lattice
// is still valid.
func stage12Key(p elevzone.Params) [4]float64 {
	return [4]float64{p.WalkableNormalZ, p.PlayerWidth, p.CrouchHeight, p.StepHeight}
}

// reachKey is the params fingerprint over everything stage 3 reads on
// top of the lattice (the BFS re-runs when it changes). IslandAdmit is
// part of it: the island admission runs inside navReach, so toggling it
// must re-run reach (never reuse the other side's analysis).
func reachKey(p elevzone.Params) struct {
	WalkStep, JumpDist, JumpRise, NormalJumpRise  float64
	StationaryJumpHoriz, JumpSampleStep, SeedSnap float64
	FallMaxDepth                                  float64
	EnvelopeOff, SpawnGate, IslandAdmit           bool
	LadderMode                                    int
} {
	return struct {
		WalkStep, JumpDist, JumpRise, NormalJumpRise  float64
		StationaryJumpHoriz, JumpSampleStep, SeedSnap float64
		FallMaxDepth                                  float64
		EnvelopeOff, SpawnGate, IslandAdmit           bool
		LadderMode                                    int
	}{p.WalkStep, p.JumpDist, p.JumpRise, p.NormalJumpRise,
		p.StationaryJumpHoriz, p.JumpSampleStep, p.SeedSnap,
		p.FallMaxDepth, p.EnvelopeOff, p.SpawnGate, p.IslandAdmit,
		p.LadderMode}
}

// topZ helper removed — the band scan owns its arrays.

// bandIndexForTool is the band a standing z belongs to (the same half-
// open rule as elevzone's internal one — exported view for the tool).
func bandIndexForTool(z float64, bands []elevzone.Band) int {
	for i, b := range bands {
		if z >= b.ZMin && z < b.ZMax {
			return i
		}
	}
	return 0
}

// round1px rounds a pixel coordinate to a tenth — readable JSON without
// float noise.
func round1px(v float64) float64 {
	return math.Round(v*10) / 10
}

// edgeLines projects accepted edges to pixel segments, subsampled over
// meshlabEdgeCap (the SVG overlay's rule: evenly strided, never a
// truncation that favors early lattice order).
func edgeLines(edges []elevzone.Edge, a *elevzone.Analysis, px func(wx, wy float64) (float64, float64)) [][]float64 {
	if len(edges) == 0 {
		return nil
	}
	stride := 1
	if len(edges) > meshlabEdgeCap {
		stride = (len(edges) + meshlabEdgeCap - 1) / meshlabEdgeCap
	}
	out := make([][]float64, 0, len(edges)/stride+1)
	for i := 0; i < len(edges); i += stride {
		e := edges[i]
		x0, y0 := px(nodeCenter(e.FromGX), nodeCenter(e.FromGY))
		x1, y1 := px(nodeCenter(e.ToGX), nodeCenter(e.ToGY))
		out = append(out, []float64{x0, y0, x1, y1})
	}
	return out
}

// nodeCenter is a lattice node's world centre (gx → gx·CellSize+CellSize/2).
func nodeCenter(g int) float64 {
	return float64(g)*elevzone.CellSize + elevzone.CellSize/2
}

// --- static bundle -----------------------------------------------------------

// writeBundle persists the gallery artifacts beside the presets: the full
// layer response, the params that produced it, and the SVG overlay (the
// elevzone drawing itself) — one pair per compute, latest wins.
func (lab *meshlabLab) writeBundle(resp *meshlabResponse, p elevzone.Params, gap int, fusion bool,
	analysis *elevzone.Analysis, cells []elevzone.AmbCell, boxes []elevzone.Region) {
	if lab.outDir == "" {
		return
	}
	stem := filepath.Join(lab.outDir, "meshlab_"+lab.mapName)
	raw, err := json.MarshalIndent(resp, "", " ")
	if err == nil {
		_ = os.WriteFile(stem+".bundle.json", raw, 0o644)
	}
	praw, err := json.MarshalIndent(p, "", " ")
	if err == nil {
		_ = os.WriteFile(stem+".params.json", praw, 0o644)
	}
	svg := analysis.SVG(elevzone.SVGInput{
		PosX: lab.xf.PosX, PosY: lab.xf.PosY, Scale: lab.xf.Scale,
		Width: lab.width, Height: lab.height, Title: lab.mapName,
	}, cells, boxes, lab.ref, gap)
	_ = os.WriteFile(stem+".svg", svg, 0o644)
}

// --- presets -----------------------------------------------------------------

// presetName validates a preset file name (one path element — a preset
// never escapes the lab dir).
func presetName(n string) (string, bool) {
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\\") {
		return "", false
	}
	if !strings.HasSuffix(n, ".json") {
		n += ".json"
	}
	return n, true
}

func (lab *meshlabLab) listPresets() []string {
	entries, err := os.ReadDir(filepath.Join(lab.outDir, "presets"))
	if err != nil {
		return []string{} // never null — the page maps this list at boot
	}
	out := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(out)
	return out
}

// --- HTTP --------------------------------------------------------------------

// meshlabMeta is the page's bootstrap: defaults, presets, seeds, bands.
type meshlabMeta struct {
	Map           string          `json:"map"`
	Width         int             `json:"width"`
	Height        int             `json:"height"`
	Transform     meshlabXform    `json:"transform"`
	DefaultParams elevzone.Params `json:"default_params"`
	Gap           int             `json:"gap"`
	Fusion        bool            `json:"fusion"`
	// DefaultSubstrate is the pipeline the page boots on: "nav" when
	// the shipped .nav parsed (the owner ruling — shipped nav IS the
	// substrate), else "geo" (no .nav → the nav substrate would refuse).
	DefaultSubstrate string          `json:"default_substrate"`
	Presets          []string        `json:"presets"`
	Bands            []elevzone.Band `json:"bands"`
	Seeds            []meshlabSeed   `json:"seeds"`
	Counts           map[string]int  `json:"counts"`
	LadderErr        string          `json:"ladder_err,omitempty"`
	NavErr           string          `json:"nav_err,omitempty"`
	RadarErr         string          `json:"radar_err,omitempty"`
}

func (lab *meshlabLab) handleMeta() meshlabMeta {
	tf := meshlabXform{PosX: lab.xf.PosX, PosY: lab.xf.PosY, Scale: lab.xf.Scale}
	seeds := make([]meshlabSeed, 0, len(lab.seeds))
	for _, s := range lab.seeds {
		x := (s.X - tf.PosX) / tf.Scale
		y := (tf.PosY - s.Y) / tf.Scale
		seeds = append(seeds, meshlabSeed{Label: s.Label, X: round1px(x), Y: round1px(y)})
	}
	substrate := substrateGeo
	if lab.navFile != nil {
		substrate = substrateNav // the owner ruling: shipped nav first
	}
	return meshlabMeta{
		Map: lab.mapName, Width: lab.width, Height: lab.height,
		Transform: tf, DefaultParams: lab.initial,
		Gap: lab.gap, Fusion: lab.fusion, DefaultSubstrate: substrate,
		Presets: lab.listPresets(), Bands: lab.bands, Seeds: seeds,
		LadderErr: lab.ladderErr, NavErr: lab.navErr,
		RadarErr: lab.radarErr,
	}
}

// handler is the lab's HTTP surface — extracted from serveMeshlab so the
// API is testable headlessly (the HTML itself is verified by inspection,
// never driven).
func (lab *meshlabLab) handler() http.Handler {
	mux := http.NewServeMux()
	writeJSONHdr := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(meshlabPage)
	})
	mux.HandleFunc("/radar.png", func(w http.ResponseWriter, r *http.Request) {
		if len(lab.radar) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(lab.radar)
	})
	mux.HandleFunc("/meta", func(w http.ResponseWriter, r *http.Request) {
		writeJSONHdr(w, lab.handleMeta())
	})
	mux.HandleFunc("/compute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Params    elevzone.Params `json:"params"`
			Gap       int             `json:"gap"`
			Fusion    *bool           `json:"fusion"`
			Substrate string          `json:"substrate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fusion := true
		if req.Fusion != nil {
			fusion = *req.Fusion
		}
		resp, err := lab.compute(req.Params, req.Gap, fusion, req.Substrate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSONHdr(w, resp)
	})
	mux.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
		gx, _ := strconv.Atoi(r.URL.Query().Get("gx"))
		gy, _ := strconv.Atoi(r.URL.Query().Get("gy"))
		lab.mu.Lock()
		run := lab.cur
		lab.mu.Unlock()
		if run == nil {
			http.Error(w, "no compute yet", http.StatusConflict)
			return
		}
		surfaces, ok := run.analysis.ProbeNode(gx, gy)
		if !ok {
			writeJSONHdr(w, map[string]any{"found": false})
			return
		}
		writeJSONHdr(w, map[string]any{"found": true, "surfaces": surfaces})
	})
	mux.HandleFunc("/presets", func(w http.ResponseWriter, r *http.Request) {
		writeJSONHdr(w, lab.listPresets())
	})
	mux.HandleFunc("/preset", func(w http.ResponseWriter, r *http.Request) {
		name, ok := presetName(r.URL.Query().Get("name"))
		if !ok {
			http.Error(w, "bad preset name", http.StatusBadRequest)
			return
		}
		path := filepath.Join(lab.outDir, "presets", name)
		switch r.Method {
		case http.MethodGet:
			raw, err := os.ReadFile(path)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(raw)
		case http.MethodPost:
			var p elevzone.Params
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			dir := filepath.Join(lab.outDir, "presets")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			raw, _ := json.MarshalIndent(p.Normalized(), "", " ")
			if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSONHdr(w, map[string]bool{"saved": true})
		default:
			http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		}
	})
	return mux
}

// serveMeshlab binds 127.0.0.1 and serves until the process is stopped.
func (dt *devTool) serveMeshlab(lab *meshlabLab, port int) int {
	mux := lab.handler()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		dt.errorf("meshlab: %v\n", err)
		return 1
	}
	dt.printf("meshlab: %s — %s\n", lab.mapName, "http://"+addr)
	dt.printf("meshlab: worldcol/radar read from disk; presets + bundle in %s\n", lab.outDir)
	dt.printf("%s\n", devToolValveIP(lab.outDir))
	if lab.ladderErr != "" {
		dt.printf("meshlab: ladder reference: %s\n", lab.ladderErr)
	}
	if lab.navErr != "" {
		dt.printf("meshlab: nav reference: %s\n", lab.navErr)
	}
	srv := &http.Server{Handler: mux}
	if err := srv.Serve(ln); err != nil {
		dt.errorf("meshlab: %v\n", err)
		return 1
	}
	return 0
}

// --- reference layers -------------------------------------------------------

// loadNavPolys loads the shipped .nav's area outlines as world-XY
// polygons — the Valve-nav reference overlay (the mesh whose missing
// structure motivated this tool). Best-effort: any failure is reported in
// the response, never fatal.
func (lab *meshlabLab) loadNavPolys() {
	pak, err := devToolPak(lab.dt.manual)
	if err != nil {
		lab.navErr = err.Error()
		return
	}
	raw, found, err := readMapNavBytes(pak, lab.mapName)
	if err != nil {
		lab.navErr = err.Error()
		return
	}
	if !found {
		lab.navErr = "no shipped .nav entry for " + lab.mapName
		return
	}
	nf, err := navmesh.Parse(raw)
	if err != nil {
		lab.navErr = err.Error()
		return
	}
	lab.navFile = nf // the nav SUBSTRATE: compute runs on this file too
	polys := make([][][2]float64, 0, len(nf.Areas))
	for i := range nf.Areas {
		c := nf.Areas[i].Corners
		if len(c) < 3 {
			continue
		}
		p := make([][2]float64, len(c))
		for j, v := range c {
			p[j] = [2]float64{float64(v.X), float64(v.Y)}
		}
		polys = append(polys, p)
	}
	lab.navPolys = polys
}

// loadLadderSpans derives the ladder candidates from the render
// geometry's ladder-material triangles (CS2.md "Ladder identification via
// RENDER materials"): the .render/.render.mats sidecar pair says which
// material each render triangle carries, and the material's own compiled
// declaration (PhysicsSurfaceProperties=ladder) — never a name guess —
// says it is climbable. Triangles cluster into spans (shared XY cells)
// whose footprint + z range feed Params.LadderMode 2's vertical edges.
// Best-effort: a missing install or sidecar degrades to ladderErr.
func (lab *meshlabLab) loadLadderSpans() {
	renderDir := data.RenderGeometryDir()
	renderPath := filepath.Join(renderDir, lab.mapName+".render")
	table, mats, _, err := readMaterials(renderPath + ".mats")
	if err != nil {
		lab.ladderErr = "material sidecar: " + err.Error()
		return
	}
	f, err := os.Open(renderPath)
	if err != nil {
		lab.ladderErr = "render geometry: " + err.Error()
		return
	}
	// The render cache is MESH-ONLY (WriteMeshes, no hull section) — the
	// mesh-only reader is its reader (source2 worldcol.go contract).
	meshes, err := source2.ReadMeshes(f)
	_ = f.Close()
	if err != nil {
		lab.ladderErr = "render geometry: " + err.Error()
		return
	}
	// Which materials declare PhysicsSurfaceProperties=ladder (via the
	// pak01 session — the declarations live in the shared materials).
	v, code := lab.dt.openSession()
	if code != 0 {
		lab.ladderErr = "no CS2 install (material declarations unreadable)"
		return
	}
	defer v.close()
	ladderMat := make(map[uint16]bool)
	for i, name := range table {
		d := readMaterialDecl(v, name)
		if d != nil && d.surfaceProp == "ladder" {
			ladderMat[uint16(i)] = true
		}
	}
	if len(ladderMat) == 0 {
		lab.ladderErr = "no ladder-material triangles in the render sidecar"
		return
	}
	// Collect ladder triangles, then cluster them into spans: triangles
	// sharing a 128-unit XY bucket union (transitively) — one climbable
	// structure per cluster (the two Nuke clusters the CS2.md census
	// records fall out exactly).
	type tri struct{ x0, y0, x1, y1, z float64 }
	var tris []tri
	for mi := range meshes {
		if mi >= len(mats) {
			break
		}
		ids := mats[mi]
		m := &meshes[mi]
		for ti, t := range m.Triangles {
			if ti >= len(ids) || !ladderMat[ids[ti]] {
				continue
			}
			v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
			x0 := math.Min(float64(v0[0]), math.Min(float64(v1[0]), float64(v2[0])))
			x1 := math.Max(float64(v0[0]), math.Max(float64(v1[0]), float64(v2[0])))
			y0 := math.Min(float64(v0[1]), math.Min(float64(v1[1]), float64(v2[1])))
			y1 := math.Max(float64(v0[1]), math.Max(float64(v1[1]), float64(v2[1])))
			z := (float64(v0[2]) + float64(v1[2]) + float64(v2[2])) / 3
			tris = append(tris, tri{x0, y0, x1, y1, z})
		}
	}
	if len(tris) == 0 {
		lab.ladderErr = "ladder materials declared but no triangles carry them"
		return
	}
	const bucket = 128.0
	type cellKey struct{ cx, cy int32 }
	parent := make([]int32, len(tris))
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(x int32) int32 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int32) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	owner := map[cellKey]int32{}
	for i, t := range tris {
		cx0 := int32(math.Floor(t.x0 / bucket))
		cx1 := int32(math.Floor(t.x1 / bucket))
		cy0 := int32(math.Floor(t.y0 / bucket))
		cy1 := int32(math.Floor(t.y1 / bucket))
		for cx := cx0; cx <= cx1; cx++ {
			for cy := cy0; cy <= cy1; cy++ {
				k := cellKey{cx, cy}
				if prev, ok := owner[k]; ok {
					union(prev, int32(i))
				} else {
					owner[k] = int32(i)
				}
			}
		}
	}
	type acc struct {
		x0, y0, x1, y1, zlo, zhi float64
		n                        int
	}
	groups := map[int32]*acc{}
	var order []int32
	for i, t := range tris {
		r := find(int32(i))
		a, ok := groups[r]
		if !ok {
			a = &acc{x0: t.x0, y0: t.y0, x1: t.x1, y1: t.y1,
				zlo: t.z, zhi: t.z}
			groups[r] = a
			order = append(order, r)
		}
		a.x0 = math.Min(a.x0, t.x0)
		a.y0 = math.Min(a.y0, t.y0)
		a.x1 = math.Max(a.x1, t.x1)
		a.y1 = math.Max(a.y1, t.y1)
		a.zlo = math.Min(a.zlo, t.z)
		a.zhi = math.Max(a.zhi, t.z)
		a.n++
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if a.x0 != b.x0 {
			return a.x0 < b.x0
		}
		return a.y0 < b.y0
	})
	for _, r := range order {
		a := groups[r]
		lab.ladders = append(lab.ladders, elevzone.LadderSpan{
			MinX: a.x0, MinY: a.y0, MaxX: a.x1, MaxY: a.y1,
			ZBottom: a.zlo, ZTop: a.zhi,
		})
	}
}
