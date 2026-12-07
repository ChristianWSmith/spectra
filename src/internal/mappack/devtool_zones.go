package mappack

// `cs2find zones` — the elevation-zone prototype runner (dev tool only).
// It feeds a map's world-collision cache through internal/elevzone's four
// stages and writes, per map, into -o (default <tmp>/cs2find/):
//
//	zones_<map>.json   generated elevation_regions (exact meta.json field
//	                   shape — Phase 3 lifts it unchanged)
//	layers_<map>.json  intermediate layers WITH per-element reason codes
//	                   (per triangle: walkable/patch; per surface: occupancy
//	                   rejection + why, reachability + seed path provenance;
//	                   jump edges with d/Δz/envelope; ambiguity cells with
//	                   their cluster z's)
//	zones_<map>.svg    layered overlay in world→pixel space (transform from
//	                   the bundled meta) — walkable / rejected / reachable vs
//	                   unreachable / jumps / ambiguity / generated vs hand
//	eval_<map>.json    exact symmetric-difference evaluation, every gap
//	                   candidate + the Nuke threshold-sample replay
//
// and prints the per-map + aggregate evaluation table. The bundled meta
// (reference regions, transform, sites/spawns seeds) is resolved by walking
// up from the working directory — no absolute paths.
//
// Outputs are prototype artifacts derived from the local install: NEVER
// commit them (the Valve-IP notice below says so too).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// zonesEvalMap is one map's evaluation: every gap candidate's symmetric
// difference plus the Nuke sample replay.
type zonesEvalMap struct {
	Map    string                  `json:"map"`
	A2     elevzone.HullSpaceCheck `json:"a2_hull_space"`
	Seeds  []elevzone.SeedOutcome  `json:"seeds"`
	Counts map[string]int          `json:"counts"`
	// Bands records the level-band structure stage 4 partitioned clusters
	// by — the pack's layers[] when it declares panels, else the install
	// overview's verticalsections, else one band covering everything.
	Bands zonesBandReport          `json:"bands"`
	ByGap map[string]*zonesGapEval `json:"by_gap"`
	// RegionIDs are the zone IDs (elevzone.ContentID) of the regions
	// written to zones_<map>.json at the write gap, in file order — the
	// eval table's names for the same boxes (owner ruling, 2026-12-07).
	RegionIDs []string `json:"region_ids,omitempty"`
	// HasReference is false for the four maps with no hand zones — they
	// exercise the algorithm but contribute no symmetric difference.
	HasReference bool `json:"has_reference"`
}

// zonesBandReport is one map's band structure (key report: which maps are
// single-band, and the exact z-ranges of the multi-band ones).
type zonesBandReport struct {
	Source string           `json:"source"` // pack-layers | overview-sections | single
	Bands  []zonesBandEntry `json:"bands"`
}

type zonesBandEntry struct {
	Name string  `json:"name"`
	ZMin float64 `json:"z_min"`
	ZMax float64 `json:"z_max"`
}

type zonesGapEval struct {
	Gap     int                 `json:"gap"`
	Boxes   int                 `json:"boxes"`
	Sym     elevzone.SymResult  `json:"sym"`
	Samples *zonesSampleResults `json:"nuke_samples,omitempty"`
}

type zonesSampleResults struct {
	Total   int      `json:"total"`
	Correct int      `json:"correct"`
	Missing int      `json:"no_box_xy"` // sample XY fell in no generated box
	Wrong   []string `json:"wrong,omitempty"`
}

type zonesEvalSummary struct {
	GeneratedAt string                        `json:"generated_at"`
	Gaps        []int                         `json:"gaps"`
	PerMap      map[string]*zonesEvalMap      `json:"per_map"`
	Aggregate   map[string]elevzone.SymResult `json:"aggregate"` // keyed by gap
}

// cmdZones runs the prototype pipeline per map.
func (dt *devTool) cmdZones(args []string) int {
	var want, out, wcDir string
	gapOverride := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		need := func(flag string) (string, bool) {
			if i+1 >= len(args) {
				dt.errorf("zones: %s needs a value\n", flag)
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
		case "--all":
			// explicit default — accepted for the usage line's shape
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
		case "--gap":
			v, ok := need("--gap")
			if !ok {
				return 2
			}
			g, err := atoiPos(v)
			if err != nil {
				dt.errorf("zones: --gap: %v\n", err)
				return 2
			}
			gapOverride = g
		default:
			dt.errorf("zones: unexpected argument %q\n", a)
			return 2
		}
	}
	maps := SupportedWorldCollisionMaps()
	if want != "" {
		if !supportedMaps[want] {
			dt.errorf("zones: %q is not a supported map (have: %s)\n",
				want, strings.Join(maps, " "))
			return 1
		}
		maps = []string{want}
	}
	dir := out
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "cs2find")
	}
	if wcDir == "" {
		wcDir = dir
	}
	writeGap := elevzone.DefaultGap
	if gapOverride > 0 {
		writeGap = gapOverride
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		dt.errorf("zones: %v\n", err)
		return 1
	}
	metaDir, err := findBundledMetaDir()
	if err != nil {
		dt.errorf("zones: %v\n", err)
		return 1
	}
	summary := zonesEvalSummary{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Gaps:        elevzone.GapCandidates,
		PerMap:      map[string]*zonesEvalMap{},
		Aggregate:   map[string]elevzone.SymResult{},
	}
	failed := 0
	for _, m := range maps {
		ev, code := dt.runZonesMap(m, metaDir, dir, wcDir, writeGap)
		if code != 0 {
			failed++
			continue
		}
		summary.PerMap[m] = ev
		// Aggregate symmetric difference over reference maps, per gap.
		if ev.HasReference {
			for gk, ge := range ev.ByGap {
				agg := summary.Aggregate[gk]
				agg.GenArea += ge.Sym.GenArea
				agg.RefArea += ge.Sym.RefArea
				agg.FP += ge.Sym.FP
				agg.FN += ge.Sym.FN
				agg.SymDiff += ge.Sym.SymDiff
				summary.Aggregate[gk] = agg
			}
		}
	}
	// Finalize aggregate ratios, print the gap-selection table.
	for gk, agg := range summary.Aggregate {
		if agg.RefArea > 0 {
			agg.Ratio = agg.SymDiff / agg.RefArea
			summary.Aggregate[gk] = agg
		}
	}
	dt.printEvalTable(summary)
	if err := writeJSON(filepath.Join(dir, "eval_summary.json"), summary); err != nil {
		dt.errorf("zones: eval_summary.json: %v\n", err)
		failed++
	}
	if failed > 0 {
		dt.errorf("zones: %d of %d maps failed\n", failed, len(maps))
		return 1
	}
	dt.printf("wrote zones/layers/svg/eval for %d map(s) to %s\n", len(maps), dir)
	dt.printf("%s\n", devToolValveIP(dir))
	return 0
}

// runZonesMap runs stages 1–4 + evaluation for one map and writes its files.
func (dt *devTool) runZonesMap(name, metaDir, dir, wcDir string, writeGap int) (*zonesEvalMap, int) {
	start := time.Now()
	meta, err := readBundledMeta(filepath.Join(metaDir, name, "meta.json"))
	if err != nil {
		dt.errorf("zones: %s: %v\n", name, err)
		return nil, 1
	}
	var xf packXform
	var seeds []elevzone.Seed
	var ref []packRegion
	dims := 0
	if meta != nil {
		if meta.Transform == nil {
			dt.errorf("zones: %s: bundled meta has no transform\n", name)
			return nil, 1
		}
		xf = *meta.Transform
		seeds = metaSeedWorldPoints(meta)
		ref = meta.ElevationRegions
		dims = radarWidth(meta)
	}
	// Fallbacks: a map without a bundled pack (or without marker anchors in
	// it) takes its transform + spawn/site fractions from the install's own
	// resource/overviews/<map>.txt — the same source the extractor reads.
	// The overview is also fetched when the pack declares no `layers`: its
	// verticalsections are the level bands stage 4 partitions clusters by
	// (resolveBands below). Reference regions exist only for the six
	// bundled maps.
	var ov *Overview
	if meta == nil || len(seeds) < 4 || len(meta.Layers) == 0 {
		o, err := dt.overviewFallback(name)
		if err != nil {
			dt.errorf("zones: %s: overview fallback: %v\n", name, err)
			if meta == nil {
				return nil, 1
			}
		} else {
			ov = o
		}
	}
	if ov != nil {
		if meta == nil {
			xf = packXform{PosX: ov.PosX, PosY: ov.PosY, Scale: ov.Scale}
		}
		// Merge: the overview carries every anchor the map ships; a
		// label already present in the meta keeps the meta's value.
		have := make(map[string]bool, len(seeds))
		for _, s := range seeds {
			have[s.Label] = true
		}
		for _, s := range overviewSeedWorldPoints(ov) {
			if !have[s.Label] {
				seeds = append(seeds, s)
				have[s.Label] = true
			}
		}
	}
	bands, bandRep := resolveBands(meta, ov)
	if len(seeds) == 0 {
		dt.errorf("zones: %s: no seed anchors — reachability would be empty\n", name)
		return nil, 1
	}
	wcPath := filepath.Join(wcDir, name+".worldcol")
	f, err := os.Open(wcPath)
	if err != nil {
		dt.errorf("zones: %s: %v (run `cs2find worldcol --map %s -o %s` first)\n",
			name, err, name, wcDir)
		return nil, 1
	}
	meshes, hulls, err := source2.ReadShapes(f)
	_ = f.Close()
	if err != nil {
		dt.errorf("zones: %s: read worldcol: %v\n", name, err)
		return nil, 1
	}
	analysis, err := elevzone.Analyze(elevzone.Input{Meshes: meshes, Hulls: hulls, Seeds: seeds})
	if err != nil {
		dt.errorf("zones: %s: %v\n", name, err)
		return nil, 1
	}
	occupied, reachable := analysis.ReachStats()
	ev := &zonesEvalMap{
		Map:          name,
		A2:           analysis.HullSpace,
		Seeds:        analysis.Seeds,
		HasReference: len(ref) > 0,
		Bands:        bandRep,
		Counts: map[string]int{
			"meshes": len(meshes), "hulls": len(hulls),
			"walkable_triangles": len(analysis.Walkable), "patches": int(analysis.Patches),
			"nodes": len(analysis.Nodes), "surfaces": len(analysis.Surfaces),
			"occupied": occupied, "reachable": reachable,
			"jump_edges": len(analysis.Jumps), "fall_edges": len(analysis.Falls),
			"probes": analysis.Probes, "occ_probes": analysis.OccProbes,
			"occ_shifted": analysis.OccShifted,
		},
		ByGap: map[string]*zonesGapEval{},
	}
	refRects := packRegionsToRects(ref)
	for _, gap := range elevzone.GapCandidates {
		cells, boxes := analysis.Ambiguity(gap, bands)
		gk := fmt.Sprintf("%d", gap)
		ge := &zonesGapEval{Gap: gap, Boxes: len(boxes)}
		if ev.HasReference {
			ge.Sym = elevzone.SymDiff(regionsToRects(boxes), refRects)
		}
		if name == "de_nuke" {
			ge.Samples = replayNukeSamples(boxes)
		}
		ev.ByGap[gk] = ge
		if gap == writeGap {
			// Files are written for the frozen gap only.
			if err := writeJSON(filepath.Join(dir, "zones_"+name+".json"), boxes); err != nil {
				dt.errorf("zones: %s: %v\n", name, err)
				return nil, 1
			}
			if err := writeJSON(filepath.Join(dir, "layers_"+name+".json"),
				analysis.Layers(name, gap, cells, boxes)); err != nil {
				dt.errorf("zones: %s: %v\n", name, err)
				return nil, 1
			}
			w, h := dims, 0
			if meta != nil {
				h = radarHeight(meta)
			}
			if w == 0 {
				w = 1024
			}
			if h == 0 {
				h = 1024
			}
			svg := analysis.SVG(elevzone.SVGInput{
				PosX: xf.PosX, PosY: xf.PosY, Scale: xf.Scale,
				Width: w, Height: h, Title: name,
			}, cells, boxes, refRects, gap)
			svgPath := filepath.Join(dir, "zones_"+name+".svg")
			if err := os.WriteFile(svgPath, svg, 0o644); err != nil {
				dt.errorf("zones: %s: %v\n", name, err)
				return nil, 1
			}
		}
	}
	evPath := filepath.Join(dir, "eval_"+name+".json")
	if err := writeJSON(evPath, ev); err != nil {
		dt.errorf("zones: %s: %v\n", name, err)
		return nil, 1
	}
	dt.printf("%s bands(%s): %s\n", name, bandRep.Source, describeBands(bandRep))
	dt.printf("%s\ttris=%d patches=%d nodes=%d surfaces=%d occ=%d reach=%d jumps=%d falls=%d hulls=%d hull_outside=%d seeds_ok=%d/%d probes=%d time=%s stages(walkable=%.1fs occ=%.1fs reach=%.1fs [walk %.1fs jump %.1fs])\n",
		name, len(analysis.Walkable), analysis.Patches, len(analysis.Nodes),
		len(analysis.Surfaces), occupied, reachable, len(analysis.Jumps),
		len(analysis.Falls),
		ev.A2.Hulls, ev.A2.Outside, countSnapped(analysis.Seeds), len(analysis.Seeds),
		analysis.Probes, time.Since(start).Round(time.Millisecond),
		analysis.Stages["walkable"], analysis.Stages["occupancy"], analysis.Stages["reach"],
		analysis.Stages["reach_walk"], analysis.Stages["reach_jump"])
	return ev, 0
}

// resolveBands derives the level bands stage 4 partitions clusters by:
// the pack's `layers[]` when it declares panels (the display's own
// bands — the ruling's evidence basis), else the install overview's
// verticalsections (the same source the extractor derives layers from),
// else one band covering everything — a map with no sections stays
// single-band and every multi-cluster cell remains eligible (elevzone.Band
// documents why that is correct: on one panel the indicator is the only
// disambiguation).
func resolveBands(meta *packMeta, ov *Overview) ([]elevzone.Band, zonesBandReport) {
	if meta != nil && len(meta.Layers) > 0 {
		rep := zonesBandReport{Source: "pack-layers",
			Bands: make([]zonesBandEntry, 0, len(meta.Layers))}
		out := make([]elevzone.Band, 0, len(meta.Layers))
		for _, l := range meta.Layers {
			out = append(out, elevzone.Band{ZMin: l.ZMin, ZMax: l.ZMax})
			rep.Bands = append(rep.Bands, zonesBandEntry{Name: l.Name, ZMin: l.ZMin, ZMax: l.ZMax})
		}
		return out, rep
	}
	if ov != nil && len(ov.Sections) > 0 {
		rep := zonesBandReport{Source: "overview-sections",
			Bands: make([]zonesBandEntry, 0, len(ov.Sections))}
		out := make([]elevzone.Band, 0, len(ov.Sections))
		for _, s := range ov.Sections {
			out = append(out, elevzone.Band{ZMin: s.ZMin, ZMax: s.ZMax})
			rep.Bands = append(rep.Bands, zonesBandEntry(s))
		}
		return out, rep
	}
	return nil, zonesBandReport{Source: "single"}
}

// describeBands renders a band report for the run log (the key per-map
// band-structure report).
func describeBands(r zonesBandReport) string {
	if len(r.Bands) == 0 {
		return "one band covering everything (no sections declared)"
	}
	parts := make([]string, 0, len(r.Bands))
	for _, b := range r.Bands {
		parts = append(parts, fmt.Sprintf("%s [%g, %g)", b.Name, b.ZMin, b.ZMax))
	}
	return strings.Join(parts, "; ")
}

// overviewFallback reads the install's own resource/overviews/<map>.txt
// (the same source the pack extractor uses) for maps that need transform/
// seed anchors beyond their bundled meta.
func (dt *devTool) overviewFallback(name string) (*Overview, error) {
	v, code := dt.openSession()
	if code != 0 {
		return nil, fmt.Errorf("no CS2 install")
	}
	defer v.close()
	return readOverview(v, name)
}

// overviewSeedWorldPoints converts overview.txt spawn/site fractions (0..1
// of the 1024x1024 radar raster) to world coordinates through the transform.
func overviewSeedWorldPoints(o *Overview) []elevzone.Seed {
	const raster = 1024
	mk := func(label string, f [2]float64) elevzone.Seed {
		return elevzone.Seed{Label: label,
			X: o.PosX + f[0]*raster*o.Scale,
			Y: o.PosY - f[1]*raster*o.Scale}
	}
	var out []elevzone.Seed
	if o.HasSites {
		out = append(out, mk("site-a", o.BombA), mk("site-b", o.BombB))
	}
	if o.HasSpawns {
		out = append(out, mk("spawn-ct", o.CTSpawn), mk("spawn-t", o.TSpawn))
	}
	return out
}

// radarWidth/radarHeight are the logical pixel size the transform maps
// world coordinates into: the top-level radar, else the first layer band's
// image (multi-floor packs ship layers when no shared radar is declared).
func radarWidth(m *packMeta) int {
	if m.Radar != nil {
		return m.Radar.Width
	}
	if len(m.Layers) > 0 {
		return m.Layers[0].Width
	}
	return 0
}

func radarHeight(m *packMeta) int {
	if m.Radar != nil {
		return m.Radar.Height
	}
	if len(m.Layers) > 0 {
		return m.Layers[0].Height
	}
	return 0
}

func countSnapped(s []elevzone.SeedOutcome) int {
	n := 0
	for _, o := range s {
		if o.Snapped {
			n++
		}
	}
	return n
}

// printEvalTable prints the gap-selection table: one row per gap over the
// reference maps (sums + ratio of sums), then the per-map ratios at the
// frozen gap, then the Nuke sample replay.
func (dt *devTool) printEvalTable(s zonesEvalSummary) {
	dt.printf("\nsymmetric difference vs hand reference (exact, rectangle-set)\n")
	dt.printf("gap\tgen_area\tref_area\tfp\tfn\tsym_diff\tsym/ref\n")
	gaps := append([]int(nil), s.Gaps...)
	sort.Ints(gaps)
	for _, g := range gaps {
		a, ok := s.Aggregate[fmt.Sprintf("%d", g)]
		if !ok {
			continue
		}
		dt.printf("%d\t%.0f\t%.0f\t%.0f\t%.0f\t%.0f\t%.4f\n",
			g, a.GenArea, a.RefArea, a.FP, a.FN, a.SymDiff, a.Ratio)
	}
	dt.printf("\nper map at gap %d (sym/ref; nuke samples correct/total)\n", elevzone.DefaultGap)
	names := make([]string, 0, len(s.PerMap))
	for m := range s.PerMap {
		names = append(names, m)
	}
	sort.Strings(names)
	for _, m := range names {
		ev := s.PerMap[m]
		gk := fmt.Sprintf("%d", elevzone.DefaultGap)
		ge := ev.ByGap[gk]
		if ge == nil {
			continue
		}
		if !ev.HasReference {
			dt.printf("%s\t(no hand reference — %d boxes generated)\n", m, ge.Boxes)
			continue
		}
		sample := ""
		if ge.Samples != nil {
			sample = fmt.Sprintf("\t%s", formatSamples(ge.Samples))
		}
		dt.printf("%s\t%.4f (boxes=%d gen=%.0f ref=%.0f fp=%.0f fn=%.0f)%s\n",
			m, ge.Sym.Ratio, ge.Boxes, ge.Sym.GenArea, ge.Sym.RefArea, ge.Sym.FP, ge.Sym.FN, sample)
	}
	// Per-gap Nuke sample replay (the threshold oracle, XY-independent of
	// the symmetric difference).
	for _, m := range names {
		ev := s.PerMap[m]
		for _, g := range gaps {
			gk := fmt.Sprintf("%d", g)
			if ge := ev.ByGap[gk]; ge != nil && ge.Samples != nil {
				dt.printf("nuke samples gap=%d: %s\n", g, formatSamples(ge.Samples))
			}
		}
	}
}

func formatSamples(r *zonesSampleResults) string {
	s := fmt.Sprintf("samples %d/%d correct", r.Correct, r.Total)
	if r.Missing > 0 {
		s += fmt.Sprintf(", %d outside every generated box", r.Missing)
	}
	if len(r.Wrong) > 0 {
		s += "; first misses: " + strings.Join(firstN(r.Wrong, 5), " | ")
	}
	return s
}

func firstN(in []string, n int) []string {
	if len(in) <= n {
		return in
	}
	return in[:n]
}

// --- bundled meta ------------------------------------------------------------

// findBundledMetaDir walks up from the working directory to the checkout
// holding the bundled map packs (frontend/public/maps — at the repo root or
// under src/). No absolute paths: the tool must work from any worktree.
func findBundledMetaDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		for _, rel := range []string{
			filepath.Join("frontend", "public", "maps"),
			filepath.Join("src", "frontend", "public", "maps"),
		} {
			p := filepath.Join(dir, rel)
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				return p, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("bundled maps directory not found above %s", dir)
		}
		dir = parent
	}
}

func readBundledMeta(path string) (*packMeta, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // no bundled pack for this map — fall back
		}
		return nil, err
	}
	var m packMeta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if m.Transform == nil {
		return nil, fmt.Errorf("%s: no transform", path)
	}
	return &m, nil
}

// metaSeedWorldPoints converts the pack's radar-fraction sites/spawns to
// world coordinates: px = fx·width, py = fy·height, then the world→pixel
// transform inverted (README: px=(x−pos_x)/scale, py=(pos_y−y)/scale).
func metaSeedWorldPoints(m *packMeta) []elevzone.Seed {
	if m == nil || m.Transform == nil {
		return nil
	}
	w := float64(radarWidth(m))
	h := float64(radarHeight(m))
	if w == 0 || h == 0 {
		// Single-floor packs may declare neither `radar` nor `layers`; the
		// overview fractions are relative to the radar raster, which is
		// 1024x1024 for every CS2 overview image (the extractor's 2x-upscale
		// source) — same value here.
		w, h = 1024, 1024
	}
	t := m.Transform
	mk := func(label string, p *fracPoint) *elevzone.Seed {
		if p == nil {
			return nil
		}
		return &elevzone.Seed{
			Label: label,
			X:     t.PosX + p.X*w*t.Scale,
			Y:     t.PosY - p.Y*h*t.Scale,
		}
	}
	var out []elevzone.Seed
	for _, s := range []struct {
		label string
		p     *fracPoint
	}{
		{"site-a", m.Sites.A}, {"site-b", m.Sites.B},
		{"spawn-ct", m.Spawns.CT}, {"spawn-t", m.Spawns.T},
	} {
		if sd := mk(s.label, s.p); sd != nil {
			out = append(out, *sd)
		}
	}
	return out
}

// --- conversions -------------------------------------------------------------

func regionsToRects(rs []elevzone.Region) []elevzone.Rect {
	out := make([]elevzone.Rect, len(rs))
	for i, r := range rs {
		out[i] = elevzone.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	}
	return out
}

func packRegionsToRects(rs []packRegion) []elevzone.Rect {
	out := make([]elevzone.Rect, 0, len(rs))
	for _, r := range rs {
		out = append(out, elevzone.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
	}
	return out
}

// --- layers JSON -------------------------------------------------------------

// --- Nuke threshold-sample replay -------------------------------------------

// nukeSample is one transcribed setpos_exact sample from
// frontend/src/lib/nuke-elevation.test.js (the threshold oracle — the raw
// capture is not in the repo; the JS test holds the same constants).
type nukeSample struct {
	X, Y, Z float64
	Want    string // "above" / "below"
}

var nukeSamples = []nukeSample{
	// Rafter above (stand on the rafter, z ≈ −127.97).
	{305.03125, -292.03125, -127.96875, "above"},
	{974.96875, -280.062134, -127.96875, "above"},
	{974.908752, -318.750366, -127.96875, "above"},
	{305.03125, -315.444702, -127.96875, "above"},
	{974.962769, -280.03125, -127.96875, "above"},
	{991.954651, -945.927246, -127.96875, "above"},
	{957.220154, -950.458618, -127.96875, "above"},
	{960.447632, -280.03125, -127.96875, "above"},
	{305.039703, -292.03125, -127.96875, "above"},
	{288.02948, -947.970703, -127.96875, "above"},
	{319.834534, -949.710632, -127.96875, "above"},
	{317.417969, -292.050171, -127.96875, "above"},
	// Rafter below (stand under it).
	{917.312317, -334.028625, -401.594849, "below"},
	{352.033295, -331.067261, -413.96875, "below"},
	{956.072571, -432.054688, -415.96875, "below"},
	{959.927917, -977.904846, -415.96875, "below"},
	{328.044983, -352.03125, -415.96875, "below"},
	{336.552887, -824.686768, -391.96875, "below"},
	// Catwalk above.
	{943.968689, -1317.96875, -639.96875, "above"},
	{340.081451, -1317.944092, -639.96875, "above"},
	{340.06897, -1259.744629, -632.96875, "above"},
	{943.936035, -1267.994141, -639.96875, "above"},
	{937.192566, -265.287842, -639.96875, "above"},
	{884.037476, -260.088013, -639.96875, "above"},
	{882.390747, -1317.967529, -639.96875, "above"},
	{943.926331, -1317.9198, -639.96875, "above"},
	{396.050079, -553.06189, -585.96875, "above"},
	{340.03125, -557.389587, -632.96875, "above"},
	{340.03125, -1317.947876, -639.96875, "above"},
	{394.612305, -1316.102783, -639.96875, "above"},
	{883.546875, -332.046021, -597.96875, "above"},
	{800.648682, -330.916138, -639.96875, "above"},
	{800.057983, -259.451477, -639.96875, "above"},
	{883.836548, -259.813965, -639.96875, "above"},
	// Catwalk below.
	{943.968384, -1276.04187, -767.96875, "below"},
	{943.967163, -1359.96875, -767.96875, "below"},
	{337.112762, -1359.968628, -767.96875, "below"},
	{340.03125, -1260.016602, -767.96875, "below"},
	{881.845703, -272.03125, -767.96875, "below"},
	{943.937378, -272.049133, -767.96875, "below"},
	{943.96875, -1359.959106, -767.96875, "below"},
	{881.94043, -1359.945557, -767.96875, "below"},
	{401.506958, -1359.96875, -767.96875, "below"},
	{394.050354, -560.053162, -767.96875, "below"},
	{340.048187, -560.046265, -767.96875, "below"},
	{337.093109, -1359.96875, -767.96875, "below"},
	{882.169617, -272.03064, -767.96875, "below"},
	{816.040527, -272.03125, -767.96875, "below"},
	{816.102722, -337.398682, -767.96875, "below"},
	{884.168579, -337.922607, -767.96875, "below"},
}

// replayNukeSamples runs the transcribed setpos samples through the
// generated boxes with the runtime's exact matching rules — first box
// containing (x, y) whose [z_min, z_max) scope admits z (a skipped box is
// not terminal — layers.js regionAt), then the strict thresholds (z >
// ref+above → above, z < ref−below → below — layers.js thresholdAt).
func replayNukeSamples(boxes []elevzone.Region) *zonesSampleResults {
	res := &zonesSampleResults{Total: len(nukeSamples)}
	for _, s := range nukeSamples {
		got := ""
		for i := range boxes {
			r := &boxes[i]
			if s.X < r.X || s.X >= r.X+r.W || s.Y < r.Y || s.Y >= r.Y+r.H {
				continue
			}
			if r.ZMin != nil && s.Z < *r.ZMin {
				continue
			}
			if r.ZMax != nil && s.Z >= *r.ZMax {
				continue
			}
			if s.Z > r.ReferenceZ+r.Above {
				got = "above"
			} else if s.Z < r.ReferenceZ-r.Below {
				got = "below"
			} else {
				got = "none"
			}
			break // first matching box decides
		}
		switch got {
		case "":
			res.Missing++
		case s.Want:
			res.Correct++
		default:
			res.Wrong = append(res.Wrong, fmt.Sprintf("(%.1f,%.1f,%.2f) want %s got %s",
				s.X, s.Y, s.Z, s.Want, got))
		}
	}
	return res
}

// --- helpers -----------------------------------------------------------------

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func atoiPos(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, fmt.Errorf("empty number")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("not a positive integer: %q", s)
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return 0, fmt.Errorf("not a positive integer: %q", s)
	}
	return n, nil
}
