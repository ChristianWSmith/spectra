package mappack

// `cs2find navzones` — the NAV-BACKED elevation-zone runner (dev tool
// only; owner adoption ruling, 2026-12-05). It mirrors `zones`
// (devtool_zones.go) exactly, except stages 1–3 run through
// elevzone.AnalyzeNav over the map's SHIPPED maps/<map>.nav instead of
// the geometric pipeline: occupancy is the nav union, connectivity is the
// area graph ∪ ladder table, and stage 4 + evaluation are the same code.
// Per map into -o (default <tmp>/cs2find/):
//
//	zones_<map>.json   generated elevation_regions (same shape as zones)
//	layers_<map>.json  layer report (nav counts in `counts`)
//	zones_<map>.svg    overlay (same renderer)
//	eval_<map>.json    symmetric difference + Nuke sample replay
//	eval_summary.json  aggregate table (printed by the same printer)
//
// Fallbacks are reported, never silent: a missing .nav, an unsupported
// format (ErrUnsupported at the parse seam) or a world-frame mismatch
// runs the GEOMETRIC Analyze and sets nav_fallback=1 with the reason on
// the console line — the eval file's counts carry nav_fallback too, so a
// compare script can tell which maps actually exercised the nav path.
//
// Island admission (owner ruling, 2026-12-06 — "take nav and do our own
// post-processing on it to find those drop-only islands") is ON by
// default: after the directed area-graph reach, elevzone's undirected-
// closure pass admits the drop-only islands, and their provenance lands
// in the counts (nav_island_admit / nav_island_areas /
// nav_island_surfaces) and the layers report. --no-islands runs the
// pre-repair directed reach — the characterization baseline, whose
// zones/layers/svg/eval files are byte-identical to the pre-repair run.
//
// Outputs are prototype artifacts derived from the local install: NEVER
// commit them (the Valve-IP notice prints at the end).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/navmesh"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// cmdNavZones is cmdZones with the nav-backed analysis call.
func (dt *devTool) cmdNavZones(args []string) int {
	var want, out, wcDir string
	gapOverride := 0
	// Island admission defaults ON (the owner ruling, 2026-12-06 — the
	// nav path's drop-only-island post-processing); --no-islands is the
	// characterization baseline (byte-identical to the pre-repair run).
	islands := true
	// Stage-4 levers (both default to today's behavior except pairing,
	// the nav path's rafter fix): --no-fusion skips stage 4b, --pair n
	// sets the pairing radius (0 = the per-cell baseline;1 = today's
	// default, a cell may take a partner from its 8-neighbourhood —
	// elevzone.Stage4Opts).
	stage4 := elevzone.Stage4Opts{PairRadius: 1}
	// Clustering (stage 4c) defaults ON like island admission —
	// elevzone.ClusterRegions merges the per-signature boxes into one
	// region per place. --no-cluster restores the raw stage-4 list.
	cluster, clusterRadius := true, float64(elevzone.ClusterRadius)
	for i := 0; i < len(args); i++ {
		a := args[i]
		need := func(flag string) (string, bool) {
			if i+1 >= len(args) {
				dt.errorf("navzones: %s needs a value\n", flag)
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
		case "--islands":
			islands = true
		case "--no-islands":
			islands = false
		case "--no-fusion":
			stage4.FusionOff = true
		case "--pair":
			v, ok := need("--pair")
			if !ok {
				return 2
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				dt.errorf("navzones: --pair: %q is not a non-negative integer\n", v)
				return 2
			}
			stage4.PairRadius = n
		case "--no-cluster":
			cluster = false
		case "--cluster-radius":
			v, ok := need("--cluster-radius")
			if !ok {
				return 2
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f < 0 {
				dt.errorf("navzones: --cluster-radius: %q is not a non-negative number\n", v)
				return 2
			}
			clusterRadius = f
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
				dt.errorf("navzones: --gap: %v\n", err)
				return 2
			}
			gapOverride = g
		default:
			dt.errorf("navzones: unexpected argument %q\n", a)
			return 2
		}
	}
	maps := SupportedWorldCollisionMaps()
	if want != "" {
		if !supportedMaps[want] {
			dt.errorf("navzones: %q is not a supported map (have: %s)\n",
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
		dt.errorf("navzones: %v\n", err)
		return 1
	}
	metaDir, err := findBundledMetaDir()
	if err != nil {
		dt.errorf("navzones: %v\n", err)
		return 1
	}
	pak01, err := devToolPak(dt.manual)
	if err != nil {
		dt.errorf("navzones: %v\n", err)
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
		ev, code := dt.runNavZonesMap(m, metaDir, dir, wcDir, pak01, writeGap, islands, stage4, cluster, clusterRadius)
		if code != 0 {
			failed++
			continue
		}
		summary.PerMap[m] = ev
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
	for gk, agg := range summary.Aggregate {
		if agg.RefArea > 0 {
			agg.Ratio = agg.SymDiff / agg.RefArea
			summary.Aggregate[gk] = agg
		}
	}
	dt.printEvalTable(summary)
	if err := writeJSON(filepath.Join(dir, "eval_summary.json"), summary); err != nil {
		dt.errorf("navzones: eval_summary.json: %v\n", err)
		failed++
	}
	if failed > 0 {
		dt.errorf("navzones: %d of %d maps failed\n", failed, len(maps))
		return 1
	}
	dt.printf("wrote nav-backed zones/layers/svg/eval for %d map(s) to %s\n", len(maps), dir)
	dt.printf("%s\n", devToolValveIP(dir))
	return 0
}

// readMapNavBytes returns maps/<map>.nav from the map's OWN VPK (never
// pak01). found=false when the VPK or the entry is absent.
func readMapNavBytes(pak01, mapName string) (data []byte, found bool, err error) {
	v, err := openVPK(filepath.Join(filepath.Dir(pak01), "maps", mapName+".vpk"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer v.close()
	data, found, err = v.read("maps/" + mapName + ".nav")
	return data, found, err
}

// runNavZonesMap runs stages 1–4 + evaluation for one map with the
// nav-backed analysis (see runZonesMap for the shared shape).
func (dt *devTool) runNavZonesMap(name, metaDir, dir, wcDir, pak01 string, writeGap int, islands bool, stage4 elevzone.Stage4Opts, cluster bool, clusterRadius float64) (*zonesEvalMap, int) {
	start := time.Now()
	meta, err := readBundledMeta(filepath.Join(metaDir, name, "meta.json"))
	if err != nil {
		dt.errorf("navzones: %s: %v", name, err)
		return nil, 1
	}
	var xf packXform
	var seeds []elevzone.Seed
	var ref []packRegion
	dims := 0
	if meta != nil {
		if meta.Transform == nil {
			dt.errorf("navzones: %s: bundled meta has no transform\n", name)
			return nil, 1
		}
		xf = *meta.Transform
		seeds = metaSeedWorldPoints(meta)
		ref = meta.ElevationRegions
		dims = radarWidth(meta)
	}
	var ov *Overview
	if meta == nil || len(seeds) < 4 || len(meta.Layers) == 0 {
		o, err := dt.overviewFallback(name)
		if err != nil {
			dt.errorf("navzones: %s: overview fallback: %v\n", name, err)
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
		dt.errorf("navzones: %s: no seed anchors — reachability would be empty\n", name)
		return nil, 1
	}
	// Geometry (frame reference + A2 + Layers parity) from the worldcol cache.
	wcPath := filepath.Join(wcDir, name+".worldcol")
	f, err := os.Open(wcPath)
	if err != nil {
		dt.errorf("navzones: %s: %v (run `cs2find worldcol --map %s -o %s` first)\n",
			name, err, name, wcDir)
		return nil, 1
	}
	meshes, hulls, err := source2.ReadShapes(f)
	_ = f.Close()
	if err != nil {
		dt.errorf("navzones: %s: read worldcol: %v\n", name, err)
		return nil, 1
	}
	// The shipped nav mesh: missing / unsupported → nil (fallback triad),
	// corrupt-inside-the-format → loud (never silently geometry).
	var navFile *navmesh.File
	navRefusal := ""
	navData, navFound, navErr := readMapNavBytes(pak01, name)
	switch {
	case navErr != nil:
		dt.errorf("navzones: %s: read .nav: %v\n", name, navErr)
		return nil, 1
	case !navFound:
		navRefusal = "no .nav in the map VPK"
	default:
		nf, perr := navmesh.Parse(navData)
		switch {
		case perr == nil:
			navFile = nf
		case errors.Is(perr, navmesh.ErrUnsupported):
			navRefusal = perr.Error() // unsupported → fallback triad
		default:
			dt.errorf("navzones: %s: parse .nav: %v\n", name, perr)
			return nil, 1
		}
	}
	params := elevzone.DefaultParams()
	params.IslandAdmit = islands // the drop-only-island post-processing
	analysis, navDiag, aerr := elevzone.AnalyzeNav(
		elevzone.Input{Meshes: meshes, Hulls: hulls, Seeds: seeds, Params: &params},
		navFile)
	if aerr != nil {
		dt.errorf("navzones: %s: %v\n", name, aerr)
		return nil, 1
	}
	if navDiag.Fallback && navRefusal != "" && navDiag.Reason ==
		"no nav mesh (missing or unsupported)" {
		navDiag.Reason = navRefusal // name the actual cause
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
			// nav-path provenance (0 on geometric fallback).
			"nav_areas":             navDiag.Areas,
			"nav_ladders":           navDiag.Ladders,
			"nav_ladder_links":      navDiag.LadderLinks,
			"nav_ladder_hops":       navDiag.LadderHops,
			"nav_connection_edges":  navDiag.ConnectionEdges,
			"nav_unknown_edges":     navDiag.UnknownEdges,
			"nav_cells":             navDiag.Cells,
			"nav_reachable_areas":   navDiag.ReachableAreas,
			"nav_unreachable_areas": navDiag.UnreachableAreas,
			"nav_island_admit":      b2i(navDiag.IslandAdmit),
			"nav_island_areas":      navDiag.IslandAreas,
			"nav_island_surfaces":   navDiag.IslandSurfaces,
			"nav_fallback":          b2i(navDiag.Fallback),
		},
		ByGap: map[string]*zonesGapEval{},
	}
	refRects := packRegionsToRects(ref)
	for _, gap := range elevzone.GapCandidates {
		cells, boxes := analysis.AmbiguityWith(gap, bands, stage4)
		if cluster {
			// Stage 4c (nav-path post-step): one region per place.
			boxes = elevzone.ClusterRegions(boxes, bands, clusterRadius)
		}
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
			if err := writeJSON(filepath.Join(dir, "zones_"+name+".json"), boxes); err != nil {
				dt.errorf("navzones: %s: %v\n", name, err)
				return nil, 1
			}
			if err := writeJSON(filepath.Join(dir, "layers_"+name+".json"),
				analysis.Layers(name, gap, cells, boxes)); err != nil {
				dt.errorf("navzones: %s: %v\n", name, err)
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
				Width: w, Height: h, Title: name + " (nav)",
			}, cells, boxes, refRects, gap)
			svgPath := filepath.Join(dir, "zones_"+name+".svg")
			if err := os.WriteFile(svgPath, svg, 0o644); err != nil {
				dt.errorf("navzones: %s: %v\n", name, err)
				return nil, 1
			}
		}
	}
	evPath := filepath.Join(dir, "eval_"+name+".json")
	if err := writeJSON(evPath, ev); err != nil {
		dt.errorf("navzones: %s: %v\n", name, err)
		return nil, 1
	}
	dt.printf("%s bands(%s): %s\n", name, bandRep.Source, describeBands(bandRep))
	fallback := "no"
	if navDiag.Fallback {
		fallback = "YES (" + navDiag.Reason + ")"
	}
	dt.printf("%s\tNAV areas=%d ladders=%d hops=%d cells=%d surfaces=%d occ=%d reach=%d islands=%d fallback=%s seeds_ok=%d/%d time=%s\n",
		name, navDiag.Areas, navDiag.Ladders, navDiag.LadderHops, navDiag.Cells,
		len(analysis.Surfaces), occupied, reachable, navDiag.IslandAreas, fallback,
		countSnapped(analysis.Seeds), len(analysis.Seeds),
		time.Since(start).Round(time.Millisecond))
	return ev, 0
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
