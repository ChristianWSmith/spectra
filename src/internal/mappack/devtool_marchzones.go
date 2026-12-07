package mappack

// `cs2find marchzones` — the radar-masked, from-above zone march (dev
// tool only; owner spec, 2026-12-06). The replacement prototype after
// BOTH prior substrates were shelved ("I'm categorically axing
// nav-based zone detection AND reachability-seeded zone detection"):
//
//	take the collision mesh, cull the non-playable area based on the
//	alpha in the radar, march the remainder in 16x16 from-above squares
//	per-layer, flag spots with multiple walkable surfaces, merge the
//	flagged cells.
//
// Pipeline per map (no BFS, no nav parse, no texture work — the march
// is O(cells × rasterized surfaces)):
//
//  1. Radar alpha mask: the extracted pack's own radar.png (canonical
//     source, $XDG_DATA_HOME/spectra/maps/<map>/), falling back to the
//     durable zone-review copy. Alpha ≥ 128 = playable paint; cull where
//     the radar is (near-)transparent — polarity verified empirically
//     (bomb-site centres alpha 255, void corners alpha 0–30 on every
//     radar sampled; see the report). One mask per map: v1 uses the
//     primary radar for every layer — for the one sectioned map (nuke)
//     the Lower section's painted footprint is 98% inside the primary
//     radar's, so the primary mask never culls lower-floor playable XY
//     (measured; the mapping is layers[] → file → one mask).
//  2. Collision mesh: <map>.worldcol via source2.ReadShapes (the same
//     cache `cs2find worldcol` writes) → elevzone.March: stage 1 only —
//     walkable faces (normal z ≥ WalkableNormalZ), rasterized onto the
//     16-unit lattice at each cell centre. No occupancy, no reach.
//  2.5. Island cull (elevzone.CullIslands, stage 3.5): the scoped
//     jump+ladder island graph — per layer (the pack's bands), from each
//     cell's ground island upward through the canonical jump envelope and
//     the render-material ladder spans — removes every island no seed
//     reaches (the map-wide roofs/shells,644–1750u up, fall out; the
//     owner's rule, 2026-12-06). Only Surfaces[].reach changes, so a map
//     with nothing to cull is byte-identical.
//  3. Flag: stage 4 over the kept cells (elevzone.Ambiguity per gap
//     candidate): level clustering at the gap (DefaultGap 65 in
//     production — one canonical constant set with ZQuantum/Headroom),
//     same-band pairs only, and the pack format's exact region semantics
//     (x/y/w/h from the merged cells, reference_z = midpoint, above/below
//     = half the gap − Headroom, z_min/z_max = the pair's span ± Headroom).
//  4. Merge: elevzone.ClusterRegions (radius 2·CellSize, same bands) —
//     one region per place, exactly `cs2find navzones`' stage 4c.
//  5. Output: the SAME files as `zones`/`navzones` — zones_<map>.json,
//     eval_<map>.json, eval_summary.json — so the symmetric-difference
//     instrument and eval_report.py apply unchanged.
//
// Outputs are prototype artifacts derived from the local install: NEVER
// commit them (the Valve-IP notice prints at the end).

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// marchPlayableAlpha is the alpha threshold separating playable radar
// paint from non-playable transparency. The alpha histogram is bimodal
// (mass at <8 and >250, ~1–4% anti-aliased edge in between); 128 sits in
// the gap and keeps semi-transparent playable paint (measured: an
// inferno site-centre sample at alpha 152) while culling the faint haze
// over void (measured: nuke image corners at alpha 18–30). One threshold
// for every map — never tuned per map.
const marchPlayableAlpha = 128

// marchExtentShareMax is the largest share of the map's MARCHED PLAYABLE
// FOOTPRINT (the mask-kept cells × CellSize² — the pipeline's own bound
// on "the map", owner spec: cull on the radar alpha) that one region's
// bounding rectangle may claim.
//
// WHY this is the artifact rule (the "global bounding box", owner review
// 2026-12-06): stage 4 emits only small per-signature rectangles (largest
// measured 464×432 on de_nuke, 480×480 on de_overpass), but stage 4c's
// single-linkage links any two same-band boxes whose CENTRES fall within
// ClusterRadius, and thousands of them chain into one component whose
// bounding rectangle spans the map — de_overpass's largest claims 94% of
// the whole playable footprint, de_nuke's 31%. No extent-derived box
// exists at any earlier stage: the artifact IS the cluster's bbox, so it
// can only be excluded once the cluster exists and before the regions are
// matched against the hand reference (the eval) or rendered.
//
// One dimensionless share for every map — never a per-map constant, and
// never tuned to a map's size: a single region claiming a quarter of the
// entire playable footprint is the extent, not a place. Measured margin:
// the two regions this drops claim 0.306 (de_nuke) and 0.943
// (de_overpass) of their footprint; the largest region anywhere else on
// any supported map claims 0.221.
const marchExtentShareMax = 0.25

// dropExtentRegions removes the extent-spanning regions (see
// marchExtentShareMax) from the region list the eval and the renderer
// consume. keptCells is the march's kept-cell count — the footprint the
// share is measured against. Order is preserved, so the first-match
// contract and byte-determinism are untouched; the dropped count is for
// the run's audit line.
func dropExtentRegions(boxes []elevzone.Region, keptCells int) ([]elevzone.Region, int) {
	footprint := float64(keptCells) * float64(elevzone.CellSize) * float64(elevzone.CellSize)
	if footprint <= 0 || len(boxes) == 0 {
		return boxes, 0
	}
	limit := marchExtentShareMax * footprint
	out := make([]elevzone.Region, 0, len(boxes))
	dropped := 0
	for _, r := range boxes {
		if r.W*r.H > limit {
			dropped++
			continue
		}
		out = append(out, r)
	}
	return out, dropped
}

// marchMask is one map's radar alpha mask: the alpha plane at PNG pixel
// resolution plus the world→pixel transform (README convention:
// px = (x − pos_x)/scale, py = (pos_y − y)/scale, over the logical radar
// raster — the PNG may be a 2× upscale of it, so the ratio px/logical is
// applied).
type marchMask struct {
	alpha  []uint8 // row-major, pw*ph
	pw, ph int
	lw, lh int     // logical radar dims (the transform's raster)
	posx   float64 // packXform
	posy   float64
	scale  float64
	path   string // the file it was read from (reported)
}

// kept reports whether a cell centre at world (x, y) is inside the
// playable mask. Outside the radar image = non-playable (cull).
func (m *marchMask) kept(x, y float64) bool {
	if m == nil {
		return true // no mask available — warned once by the caller
	}
	px := (x - m.posx) / m.scale * float64(m.pw) / float64(m.lw)
	py := (m.posy - y) / m.scale * float64(m.ph) / float64(m.lh)
	if px < 0 || py < 0 || px >= float64(m.pw) || py >= float64(m.ph) {
		return false
	}
	return m.alpha[int(py)*m.pw+int(px)] >= marchPlayableAlpha
}

// loadMarchMask reads <map>/radar.png's alpha. Sources, in order: the
// extracted pack (canonical), the durable zone-review copy, then an
// explicit extraDir (--radar). "" = no mask (kept() keeps everything and
// the run says so).
func loadMarchMask(name string, xf packXform, lw, lh int, extraDir string) *marchMask {
	if xf.Scale == 0 || lw <= 0 || lh <= 0 {
		return nil
	}
	var path string
	for _, dir := range []string{extraDir, data.MapsDir(),
		filepath.Join(os.Getenv("HOME"), "Desktop", "zone-review", "_assets", "radar")} {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name, "radar.png")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			path = p
			break
		}
	}
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	pw, ph := b.Dx(), b.Dy()
	alpha := make([]uint8, pw*ph)
	if na, ok := img.(*image.NRGBA); ok {
		for y := 0; y < ph; y++ {
			row := y * na.Stride
			for x := 0; x < pw; x++ {
				alpha[y*pw+x] = na.Pix[row+x*4+3]
			}
		}
	} else {
		for y := 0; y < ph; y++ {
			for x := 0; x < pw; x++ {
				_, _, _, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				alpha[y*pw+x] = uint8(a >> 8)
			}
		}
	}
	return &marchMask{alpha: alpha, pw: pw, ph: ph, lw: lw, lh: lh,
		posx: xf.PosX, posy: xf.PosY, scale: xf.Scale, path: path}
}

// marchMaskAudit is the mask-quality report for one map: the IoU of the
// alpha-kept cell area against the worldcol walkable footprint (cells
// with ≥1 walkable surface), plus its parts — kept∩footprint,
// alpha-kept only (painted but no walkable floor — skybox paint, roofs),
// footprint only (walkable but culled — section mismatch, faint paint,
// map edges).
type marchMaskAudit struct {
	KeptCells    int     `json:"kept_cells"`   // |A| alpha-kept cells in radar extent
	Footprint    int     `json:"footprint"`    // |B| cells with a walkable surface
	Intersection int     `json:"intersection"` // |A ∩ B|
	IoU          float64 `json:"iou"`          // |A ∩ B| / |A ∪ B|
}

// auditMarchMask sweeps the radar's world extent on the cell lattice
// and returns |A|; the caller combines it with MarchStats for the IoU
// (|A ∪ B| = |A| + |B| − |A ∩ B|).
func auditMarchMask(m *marchMask) int {
	if m == nil || m.scale == 0 {
		return 0
	}
	x0 := m.posx
	x1 := m.posx + float64(m.lw)*m.scale
	y0 := m.posy - float64(m.lh)*m.scale
	y1 := m.posy
	gx0, gx1 := int(math.Floor(x0/elevzone.CellSize)), int(math.Floor((x1-1e-9)/elevzone.CellSize))
	gy0, gy1 := int(math.Floor(y0/elevzone.CellSize)), int(math.Floor((y1-1e-9)/elevzone.CellSize))
	n := 0
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			if m.kept((float64(gx)+0.5)*elevzone.CellSize, (float64(gy)+0.5)*elevzone.CellSize) {
				n++
			}
		}
	}
	return n
}

// sideViewCell is one flagged cell in the --sideviews dump: its raw
// walkable stack (stage-1 rasterization, z descending), the stage-4 cluster
// levels/pairs the boxes threshold on, and per-level standability (stage 2's
// clearance placement rule — can a player actually stand on that level).
// Report-only output: it exists so an external plot can project the flagged
// above/below surfaces onto x–z / y–z side views.
type sideViewCell struct {
	GX     int       `json:"gx"`
	GY     int       `json:"gy"`
	X      float64   `json:"x"` // cell centre, world units
	Y      float64   `json:"y"`
	Z      []float64 `json:"z"`      // raw walkable surfaces, z descending
	Hull   []bool    `json:"hull"`   // per surface: true = hull (brush) face
	Levels []int     `json:"levels"` // cluster means (ascending), box threshold z's
	Pairs  [][2]int  `json:"pairs"`  // same-band level pairs this cell flags
	Stand  []bool    `json:"stand"`  // per level: clearance-clear (true = standable)
}

// sideViewDump is sideviews_<map>.json — everything the side-view plots
// need, plus run provenance. Byte-deterministic for identical inputs (fixed
// cell order from Ambiguity, fixed placement order in the clearance probe).
// Cells is the POST-cull flag state (what the eval scored); CellsPre is
// the same projection of the PRE-cull state, present only under
// --sideviews, so a plot can render the before/after pair — Cull carries
// the island cull's audit counts either way.
type sideViewDump struct {
	Map      string               `json:"map"`
	Gap      int                  `json:"gap"`
	CellSize float64              `json:"cell_size"`
	Marched  int                  `json:"marched_cells"`
	Kept     int                  `json:"kept_cells"`
	Hand     []packRegion         `json:"hand"` // the hand reference boxes (z extents)
	Cull     *elevzone.CullStats  `json:"cull,omitempty"`
	ZHist    *elevzone.ZHistStats `json:"zhist,omitempty"`
	Cells    []sideViewCell       `json:"cells"`
	CellsPre []sideViewCell       `json:"cells_pre,omitempty"`
}

// buildSideViewDump projects the flagged cells into the dump: raw surface
// stack per cell, cluster levels/pairs verbatim from Ambiguity, and a
// clearance probe per level (the standability role split).
func buildSideViewDump(name string, gap, marched, kept int, hand []packRegion,
	analysis *elevzone.Analysis, cells []elevzone.AmbCell) sideViewDump {
	d := sideViewDump{
		Map: name, Gap: gap, CellSize: elevzone.CellSize,
		Marched: marched, Kept: kept, Hand: hand,
		Cells: buildSideViewCells(analysis, cells),
	}
	return d
}

// buildSideViewCells is buildSideViewDump's per-cell projection alone, so
// the same projection renders both flag states (pre-cull and post-cull)
// through one code path.
func buildSideViewCells(analysis *elevzone.Analysis, cells []elevzone.AmbCell) []sideViewCell {
	out := make([]sideViewCell, 0, len(cells))
	for _, c := range cells {
		sv := sideViewCell{
			GX: c.GX, GY: c.GY,
			X:      (float64(c.GX) + 0.5) * elevzone.CellSize,
			Y:      (float64(c.GY) + 0.5) * elevzone.CellSize,
			Levels: c.Z,
			Pairs:  c.Pairs,
			Stand:  make([]bool, len(c.Z)),
		}
		sv.Z, sv.Hull = mustSurfaces(analysis, c)
		for i, lz := range c.Z {
			sv.Stand[i] = analysis.DiagStandable(sv.X, sv.Y, float64(lz))
		}
		out = append(out, sv)
	}
	return out
}

// mustSurfaces reads the cell's raw surface stack (never fails: a flagged
// cell exists by construction — false returns empty slices, reported as
// such rather than omitted).
func mustSurfaces(analysis *elevzone.Analysis, c elevzone.AmbCell) ([]float64, []bool) {
	zs, hull, ok := analysis.DiagCellSurfaces(c.GX, c.GY)
	if !ok {
		return []float64{}, []bool{}
	}
	return zs, hull
}

// spawnRoots resolves a map's CT/T spawn points into island-graph roots
// (elevzone.Root — the dependency-chain model's only genuine roots, owner
// 2026-12-06: "the base case for known valid islands is CT/T spawns").
//
// Two sources, in order, and the caller always reports which one won:
//
//  1. The map's own entity lumps — info_player_counterterrorist /
//     info_player_terrorist origins. These are the real spawn points with
//     full world positions (x, y AND the foot height z), read from the
//     same `maps/<map>/entities/*.vents_c` lumps the places pipeline
//     decodes (entities.go). Every spawn entity counts: they are all
//     places a player appears.
//  2. The pack meta's spawns {ct, t} radar fractions (metaSeedWorldPoints'
//     transform) — the meta's canonical field, but x/y ONLY: packMeta's
//     fracPoint carries no z, so these roots arrive ZKnown=false and the
//     cull maps them with the cell-floor rule (elevzone.rootIsland).
//
// "" is returned as the reason only when neither source yields a root.
// Order inside a source is fixed (lump order, then sorted), so identical
// input yields identical roots.
func spawnRoots(dt *devTool, mapName string, metas ...*packMeta) (roots []elevzone.Root, source, reason string) {
	if cs2, err := devToolCS2Dir(dt.manual); err == nil {
		if lumps, err := entityValues(cs2, mapName); err == nil {
			for _, lump := range lumps {
				for _, vals := range lump {
					class, _ := vals["classname"].(string)
					if class != "info_player_counterterrorist" && class != "info_player_terrorist" {
						continue
					}
					o, ok := vec3Value(vals["origin"])
					if !ok {
						continue
					}
					roots = append(roots, elevzone.Root{X: o[0], Y: o[1], Z: o[2], ZKnown: true})
				}
			}
			if len(roots) > 0 {
				sort.Slice(roots, func(i, j int) bool {
					if roots[i].X != roots[j].X {
						return roots[i].X < roots[j].X
					}
					if roots[i].Y != roots[j].Y {
						return roots[i].Y < roots[j].Y
					}
					return roots[i].Z < roots[j].Z
				})
				// Exact duplicates (a lump overlap) are the same spawn.
				out := roots[:0]
				for i := range roots {
					if i > 0 && roots[i].X == roots[i-1].X && roots[i].Y == roots[i-1].Y &&
						roots[i].Z == roots[i-1].Z {
						continue
					}
					out = append(out, roots[i])
				}
				return out, fmt.Sprintf("entity lumps (%d spawn points)", len(out)), ""
			}
		}
	}
	for _, m := range metas {
		if m == nil {
			continue
		}
		var spawns []elevzone.Seed
		for _, p := range metaSeedWorldPoints(m) {
			if p.Label == "spawn-ct" || p.Label == "spawn-t" {
				spawns = append(spawns, p)
			}
		}
		if len(spawns) == 0 {
			continue
		}
		for _, p := range spawns {
			roots = append(roots, elevzone.Root{X: p.X, Y: p.Y}) // no z: cell-floor rule
		}
		return roots, fmt.Sprintf("pack meta spawns (%d fractions, no z)", len(roots)), ""
	}
	return nil, "", "no spawn entities readable and no pack spawns"
}

// cmdMarchZones is the runner: flags mirror `zones` (--map/--all/-o/
// --worldcol/--gap) plus --radar (an extra mask-source directory) and
// --sideviews (the diagnostic projection dump).
func (dt *devTool) cmdMarchZones(args []string) int {
	var want, out, wcDir, radarDir string
	gapOverride := 0
	dumpPre := false
	dumpSV := false
	zhistOn := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		need := func(flag string) (string, bool) {
			if i+1 >= len(args) {
				dt.errorf("marchzones: %s needs a value\n", flag)
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "--dump-precluster":
			// Diagnostic: also write precluster_<map>.json — stage 4's boxes
			// exactly as ClusterRegions receives them (the report's
			// provenance trace for a fused region).
			dumpPre = true
		case "--sideviews":
			// Diagnostic: also write sideviews_<map>.json — the flagged
			// cells' raw surface stacks, cluster levels/pairs and per-level
			// standability, for the x–z / y–z side-view plots (report-only).
			dumpSV = true
		case "--zhist":
			// The area-weighted z-histogram (elevzone stage 3.4): build the
			// map-global band partition over the counted surfaces BEFORE the
			// island cull, so both the cull's islands and stage 4's clusters
			// cut at the histogram's valleys (zhist.go). Default off: the
			// run is byte-identical to the island-cull wave without it.
			zhistOn = true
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
		case "--radar":
			v, ok := need("--radar")
			if !ok {
				return 2
			}
			radarDir = v
		case "--gap":
			v, ok := need("--gap")
			if !ok {
				return 2
			}
			g, err := atoiPos(v)
			if err != nil {
				dt.errorf("marchzones: --gap: %v\n", err)
				return 2
			}
			gapOverride = g
		default:
			dt.errorf("marchzones: unexpected argument %q\n", a)
			return 2
		}
	}
	maps := SupportedWorldCollisionMaps()
	if want != "" {
		if !supportedMaps[want] {
			dt.errorf("marchzones: %q is not a supported map (have: %s)\n",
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
		dt.errorf("marchzones: %v\n", err)
		return 1
	}
	metaDir, err := findBundledMetaDir()
	if err != nil {
		dt.errorf("marchzones: %v\n", err)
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
		ev, code := dt.runMarchMap(m, metaDir, dir, wcDir, radarDir, writeGap, dumpPre, dumpSV, zhistOn)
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
		dt.errorf("marchzones: eval_summary.json: %v\n", err)
		failed++
	}
	if failed > 0 {
		dt.errorf("marchzones: %d of %d maps failed\n", failed, len(maps))
		return 1
	}
	dt.printf("wrote marched zones/eval for %d map(s) to %s\n", len(maps), dir)
	dt.printf("%s\n", devToolValveIP(dir))
	return 0
}

// runMarchMap runs the march for one map and writes its files.
func (dt *devTool) runMarchMap(name, metaDir, dir, wcDir, radarDir string, writeGap int, dumpPre, dumpSV, zhistOn bool) (*zonesEvalMap, int) {
	start := time.Now()
	// Bundled meta: the hand reference + transform (the eval's own
	// source). Extracted-pack meta: the radar file/dims (canonical mask
	// source) and a transform fallback for maps without a bundle.
	meta, err := readBundledMeta(filepath.Join(metaDir, name, "meta.json"))
	if err != nil {
		dt.errorf("marchzones: %s: %v\n", name, err)
		return nil, 1
	}
	extracted, xerr := readBundledMeta(filepath.Join(data.MapsDir(), name, "meta.json"))
	if xerr != nil {
		extracted = nil // absent or shapeless — the mask then falls back or is absent
	}
	var xf packXform
	switch {
	case meta != nil && meta.Transform != nil:
		xf = *meta.Transform
	case extracted != nil && extracted.Transform != nil:
		xf = *extracted.Transform
	}
	var ref []packRegion
	if meta != nil {
		ref = meta.ElevationRegions
	}
	bandsMeta := meta
	if (bandsMeta == nil || len(bandsMeta.Layers) == 0) && extracted != nil && len(extracted.Layers) > 0 {
		bandsMeta = extracted
	}
	// Overview fallback: transform when neither meta has one, and the
	// verticalsection bands when no pack declares layers (resolveBands
	// uses it exactly as `zones` does).
	var ov *Overview
	if xf.Scale == 0 || bandsMeta == nil || len(bandsMeta.Layers) == 0 {
		o, oerr := dt.overviewFallback(name)
		if oerr != nil {
			if xf.Scale == 0 {
				dt.errorf("marchzones: %s: overview fallback: %v\n", name, oerr)
				return nil, 1
			}
		} else {
			ov = o
			if xf.Scale == 0 {
				xf = packXform{PosX: ov.PosX, PosY: ov.PosY, Scale: ov.Scale}
			}
		}
	}
	bands, bandRep := resolveBands(bandsMeta, ov)
	// Radar mask: extracted pack first (canonical), then the durable
	// zone-review copy, then --radar. dims: the pack's own logical radar
	// raster (the PNG is a 2× upscale of it; the mask applies the ratio).
	lw, lh := 0, 0
	if extracted != nil {
		if extracted.Radar != nil {
			lw, lh = extracted.Radar.Width, extracted.Radar.Height
		} else if len(extracted.Layers) > 0 {
			lw, lh = extracted.Layers[0].Width, extracted.Layers[0].Height
		}
	}
	if meta != nil {
		if lw == 0 && meta.Radar != nil {
			lw, lh = meta.Radar.Width, meta.Radar.Height
		} else if lw == 0 && len(meta.Layers) > 0 {
			lw, lh = meta.Layers[0].Width, meta.Layers[0].Height
		}
	}
	if lw == 0 || lh == 0 {
		lw, lh = 1024, 1024 // the CS2 overview raster convention
	}
	mask := loadMarchMask(name, xf, lw, lh, radarDir)
	// The worldcol cache (`cs2find worldcol` writes it).
	wcPath := filepath.Join(wcDir, name+".worldcol")
	f, err := os.Open(wcPath)
	if err != nil {
		dt.errorf("marchzones: %s: %v (run `cs2find worldcol --map %s -o %s` first)\n",
			name, err, name, wcDir)
		return nil, 1
	}
	meshes, hulls, err := source2.ReadShapes(f)
	_ = f.Close()
	if err != nil {
		dt.errorf("marchzones: %s: read worldcol: %v\n", name, err)
		return nil, 1
	}
	// Stage 1 + mask cull (march.go) — no occupancy, no reach.
	tMarch := time.Now()
	analysis, stats, merr := elevzone.March(elevzone.Input{Meshes: meshes, Hulls: hulls}, mask.kept)
	marchDur := time.Since(tMarch)
	if merr != nil {
		dt.errorf("marchzones: %s: %v\n", name, merr)
		return nil, 1
	}
	// Mask quality: IoU of the alpha-kept cell area vs the walkable
	// footprint (keptCells ∩ footprint = stats.Kept; union = A + B − ∩).
	keptArea := auditMarchMask(mask)
	audit := marchMaskAudit{KeptCells: keptArea, Footprint: stats.Cells,
		Intersection: stats.Kept}
	if u := keptArea + stats.Cells - stats.Kept; u > 0 {
		audit.IoU = float64(stats.Kept) / float64(u)
	}
	ev := &zonesEvalMap{
		Map:          name,
		HasReference: len(ref) > 0,
		Bands:        bandRep,
		Counts: map[string]int{
			"meshes": len(meshes), "hulls": len(hulls),
			"walkable_triangles": len(analysis.Walkable), "patches": int(analysis.Patches),
			"nodes": len(analysis.Nodes), "surfaces": len(analysis.Surfaces),
			// march provenance (machine-readable audit):
			"march_cells":       stats.Cells,
			"march_kept":        stats.Kept,
			"march_culled":      stats.Cells - stats.Kept,
			"mask_kept_cells":   audit.KeptCells,
			"mask_intersection": audit.Intersection,
			"mask_iou_bp":       int(math.Round(audit.IoU * 10000)),
			"mask_present":      b2i(mask != nil),
		},
		ByGap: map[string]*zonesGapEval{},
	}
	refRects := packRegionsToRects(ref)
	// z-histogram (elevzone stage 3.4 — --zhist): the map-global band
	// partition over the COUNTED surfaces, built before the cull so the
	// island granularity and stage 4's clusters both cut at the same
	// valleys (one level rule — zhist.go). The counts enter the eval only
	// when the flag is on, so a run without it stays byte-identical to
	// the island-cull wave.
	var zhist elevzone.ZHistStats
	tZhist := time.Now()
	if zhistOn {
		zhist = analysis.BuildZBands()
		ev.Counts["zhist_surfaces"] = zhist.Surfaces
		ev.Counts["zhist_bins"] = zhist.Bins
		ev.Counts["zhist_full_bins"] = zhist.Full
		ev.Counts["zhist_bands"] = zhist.Bands
	}
	zhistDur := time.Since(tZhist)
	// Island cull (elevzone stage 3.5 — the owner's dependency-chain
	// island graph): only spawn roots, jump edges and ACTIVATED ladder
	// spans validate an island; every island no chain reaches loses its
	// surfaces before stage 4 sees it. Under --sideviews the PRE-cull flag
	// state is captured first so the dump carries the before/after pair;
	// without the flag nothing extra runs and the zone output is the
	// cull's own product alone.
	var preCells []elevzone.AmbCell
	if dumpSV {
		preCells, _ = analysis.Ambiguity(writeGap, bands)
	}
	tCull := time.Now()
	ladders, ladderReason := deriveLadderSpans(dt, name)
	roots, rootSource, rootReason := spawnRoots(dt, name, meta, extracted)
	var cull elevzone.CullStats
	if len(roots) == 0 {
		// A rootless graph would cull every island — never fake that
		// result: skip the cull (the pre-cull state stands) and say so.
		dt.printf("%s\tisland cull SKIPPED: no spawn roots (%s)\n", name, rootReason)
	} else {
		cull = analysis.CullIslands(bands, ladders, roots)
	}
	cullDur := time.Since(tCull)
	ev.Counts["island_islands"] = cull.Islands
	ev.Counts["island_seeds"] = cull.Seeds
	ev.Counts["island_unmapped_roots"] = cull.UnmappedRoots
	ev.Counts["island_ladder_seeds"] = cull.LadderSeeds
	ev.Counts["island_ladder_spans_active"] = cull.LadderSpans
	ev.Counts["island_culled"] = cull.Culled
	ev.Counts["island_culled_surfaces"] = cull.CulledSurfaces
	ev.Counts["ladder_spans"] = len(ladders)
	ev.Counts["spawn_roots"] = len(roots)
	tAmb := time.Now()
	for _, gap := range elevzone.GapCandidates {
		cells, boxes := analysis.Ambiguity(gap, bands)
		if dumpPre && gap == writeGap {
			if err := writeJSON(filepath.Join(dir, "precluster_"+name+".json"), boxes); err != nil {
				dt.errorf("marchzones: %s: %v\n", name, err)
				return nil, 1
			}
		}
		// Stage 4c: one region per place (the spec's "merge the flagged
		// cells" — ClusterRegions, radius 2·CellSize, same bands).
		boxes = elevzone.ClusterRegions(boxes, bands, elevzone.ClusterRadius)
		// Exclude the extent-spanning cluster (the "global bounding box")
		// before the regions are matched against the hand reference below
		// and before they are written for the gallery.
		var dropped int
		boxes, dropped = dropExtentRegions(boxes, stats.Kept)
		if gap == writeGap {
			ev.Counts["extent_regions_dropped"] = dropped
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
				dt.errorf("marchzones: %s: %v\n", name, err)
				return nil, 1
			}
			// The flagged cells (their level pairs) — the audit trail for
			// the junk review (multi-surface flags and what they sit on).
			if err := writeJSON(filepath.Join(dir, "march_cells_"+name+".json"), cells); err != nil {
				dt.errorf("marchzones: %s: %v\n", name, err)
				return nil, 1
			}
			// Diagnostic: the side-view projection dump (raw surface stack
			// per flagged cell + per-level standability + hand boxes).
			if dumpSV {
				sv := buildSideViewDump(name, gap, stats.Cells, stats.Kept, ref, analysis, cells)
				sv.Cull = &cull
				if zhistOn {
					sv.ZHist = &zhist
				}
				sv.CellsPre = buildSideViewCells(analysis, preCells)
				if err := writeJSON(filepath.Join(dir, "sideviews_"+name+".json"), sv); err != nil {
					dt.errorf("marchzones: %s: %v\n", name, err)
					return nil, 1
				}
			}
		}
	}
	ambDur := time.Since(tAmb)
	evPath := filepath.Join(dir, "eval_"+name+".json")
	if err := writeJSON(evPath, ev); err != nil {
		dt.errorf("marchzones: %s: %v\n", name, err)
		return nil, 1
	}
	maskDesc := "NONE (whole area marched — install the pack radar or pass --radar)"
	if mask != nil {
		maskDesc = mask.path
	}
	dt.printf("%s bands(%s): %s\n", name, bandRep.Source, describeBands(bandRep))
	dt.printf("%s\tmarch cells=%d kept=%d culled=%d surfaces=%d mask=%s iou=%.4f (kept=%d fp=%d ∩=%d) time=%s (march=%s flag+merge=%s)\n",
		name, stats.Cells, stats.Kept, stats.Cells-stats.Kept, len(analysis.Surfaces),
		maskDesc, audit.IoU, audit.KeptCells, audit.Footprint, audit.Intersection,
		time.Since(start).Round(time.Millisecond), marchDur.Round(time.Millisecond),
		ambDur.Round(time.Millisecond))
	dt.printf("%s\tisland cull: islands=%d roots=%d unmapped=%d ladder_seeds=%d ladders_active=%d culled=%d surfaces=%d time=%s\n",
		name, cull.Islands, cull.Seeds, cull.UnmappedRoots, cull.LadderSeeds, cull.LadderSpans,
		cull.Culled, cull.CulledSurfaces, cullDur.Round(time.Millisecond))
	if len(roots) > 0 {
		zlo, zhi := math.Inf(1), math.Inf(-1)
		for i := range roots {
			if roots[i].ZKnown {
				zlo, zhi = math.Min(zlo, roots[i].Z), math.Max(zhi, roots[i].Z)
			}
		}
		zs := "no z"
		if !math.IsInf(zlo, 1) {
			zs = fmt.Sprintf("z %.0f..%.0f", zlo, zhi)
		}
		audit := ""
		if n := len(cull.RootDzs); n > 0 {
			far := 0
			for _, dz := range cull.RootDzs {
				if math.Abs(dz) > elevzone.StepHeight {
					far++
				}
			}
			audit = fmt.Sprintf(", mapped dz %+.0f..%+.0f (%d beyond StepHeight)",
				cull.RootDzs[0], cull.RootDzs[n-1], far)
		}
		dt.printf("%s\tspawn roots: %s, %s%s\n", name, rootSource, zs, audit)
	}
	if zhistOn {
		dt.printf("%s\tz-histogram: surfaces=%d bins=%d full=%d bands=%d threshold=%.0f bounds=%v peaks=%v time=%s\n",
			name, zhist.Surfaces, zhist.Bins, zhist.Full, zhist.Bands,
			zhist.Threshold, zhist.Bounds, zhist.Peaks, zhistDur.Round(time.Millisecond))
	}
	if ladderReason != "" {
		dt.printf("%s\tladder spans unavailable (%s) — the island cull runs without ladder edges\n",
			name, ladderReason)
	}
	if len(ladders) > 0 {
		// Report-only: each span's climb top — the ladder-touch audit line
		// (which heights the cull's ladder seeds can vouch for; the
		// overpass shell's z≈1700 survival check reads this).
		tops := make([]float64, len(ladders))
		for i := range ladders {
			tops[i] = ladders[i].ZTop
		}
		dt.printf("%s\tladder spans: n=%d ztops=%v\n", name, len(ladders), tops)
	}
	if n := ev.Counts["extent_regions_dropped"]; n > 0 {
		dt.printf("%s\texcluded %d extent-spanning region(s) claiming >%.0f%% of the marched footprint before eval\n",
			name, n, marchExtentShareMax*100)
	}
	return ev, 0
}
