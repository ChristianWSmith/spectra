package mappack

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/draw"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// Extraction: from a CS2 install dir, enumerate radar textures in
// pak01_dir.vpk, decode each to PNG, pair with its overview txt, and
// write a map pack (meta.json + radar.png) per map into the output
// directory — the same on-disk contract as frontend/public/maps/, so the
// frontend needs no per-source logic beyond lookup order.

const (
	radarPrefix  = "panorama/images/overheadmaps/"
	radarSuffix  = "_radar_psd.vtex_c"
	overviewPfx  = "resource/overviews/"
	packRadarPNG = "radar.png"
	packMetaJSON = "meta.json"
	// radarUpscale is the pixel multiplier every written radar/layer PNG
	// gets. The source vtex decodes to 1024×1024 with a single mip (see
	// vtex.go — there is no larger source), which reads grainy at high
	// zoom; the webview can only sample the pixels the file actually
	// holds. The resample is Lanczos-3 (lanczos3 below, golang.org/x/
	// image/draw) followed by a modest unsharp mask (unsharpMask) —
	// deterministic, offline, no AI model, so extraction stays portable.
	//
	// 2× (2048²), from the product owner's upscale comparison matrix
	// (reviewed 2026-11-09: {2,3,4}× × box/triangle/catmullrom/mitchell/
	// lanczos2/lanczos3 ± unsharp, plus ImageMagick filters): this recipe
	// won at factor 2, chosen over the previously shipped 3×, whose extra
	// detail only the deepest zooms
	// show was not worth its file/texture cost. Measured per-map total
	// written bytes (radar.png + layer PNGs) over the extracted packs on
	// a real CS2 install (2026-11-09): 2× → 16.66 MB total, largest map
	// ar_shoots 1.76 MB (the same pack set at 3× → 31.11 MB / ar_shoots
	// 3.29 MB; an earlier 4× run → 48.98 MB / 5.00 MB) — and decoded
	// texture memory grows quadratically (2048² RGBA ≈ 17 MB per layer
	// vs 3072² ≈ 37 MB). meta.json keeps the LOGICAL size (the decoded
	// source bounds): the frontend maps world→image in that space and
	// draws the file destination-size (mapxform.js makeTransform,
	// renderer.js drawRadar, HeatmapLayer), so the extra pixels only
	// improve sampling at every zoom without moving anything.
	radarUpscale = 2

	// Unsharp-mask parameters for the post-Lanczos sharpen (applied at
	// the UPSCALED resolution — see unsharpMask): a 1-px-radius box
	// blur (3×3 at every upscale factor) is the "blur" the detail is
	// measured against; amount 0.5 pushes RGB halfway from blur back
	// toward the pixel — crisp at zoom without visible halos. Kept
	// deliberately small: Lanczos-3 already rings slightly at hard
	// edges (crisper radar art), so the mask only tops it up.
	unsharpRadius = 1
	unsharpAmount = 0.5
)

// ExtractResult reports one extracted map pack.
type ExtractResult struct {
	Map  string `json:"map"`
	File string `json:"file"` // radar.png path
}

// packMeta is the meta.json written next to radar.png — THE current pack
// contract, documented in frontend/public/maps/README.md. Optional keys
// (layers, elevation_regions, …) degrade to their defaults when absent:
// a pack without `layers` is the single-layer layout, which is what the
// extractor writes when the overview declares no verticalsections.
type packMeta struct {
	Radar     *packRadar  `json:"radar,omitempty"`
	Transform *packXform  `json:"transform,omitempty"`
	Sites     packMarkers `json:"sites"`
	Spawns    packMarkers `json:"spawns"`
	Source    packSource  `json:"source"`
	// Layers: one entry per verticalsections radar floor (default first),
	// each with its own image + world-Z band. Absent for single-floor
	// maps.
	Layers []packLayer `json:"layers,omitempty"`
	// ElevationRegions are world-space boxes with their own thresholds —
	// the ONLY source of T/⊥ indicator thresholds (region-only design:
	// there are no per-floor `elevation` keys). The extractor writes
	// none — they are user-supplied in-game data whose canonical home is
	// the bundled frontend/public/maps copy, carried into the fresh
	// data-dir meta by preserveElevation (bundled > existing data-dir >
	// none), which also silently DROPS any stale elevation key on
	// refresh.
	ElevationRegions []packRegion `json:"elevation_regions,omitempty"`
	// Places are the map's named zones (env_cs_place entities), in lump
	// order. Name is the raw place_name key; Label is the display name from
	// the game's localisation (the raw name when none exists). Origin is the
	// world-space point in Hammer units, the same space as Transform.
	Places []packPlace `json:"places,omitempty"`
}

// packPlace is one named map zone (see packMeta.Places).
type packPlace struct {
	Name   string     `json:"name"`
	Label  string     `json:"label"`
	Origin [3]float64 `json:"origin"`
	// Planes is the zone's convex hull in world space: each [nx, ny, nz, d]
	// is an outward plane, a point is inside iff n·p <= d for all of them.
	// Absent when the zone's model has no physics hull; such a zone has no
	// volume and its centroid is its origin.
	Planes [][4]float64 `json:"planes,omitempty"`
	// Centroid is the zone's hull centre in world space, the point that
	// breaks ties between overlapping hulls. It is the origin when the zone
	// has no hull.
	Centroid [3]float64 `json:"centroid"`
	// Footprint is the zone's XY outline: the convex hull of its planes'
	// corners projected onto the radar plane (PlaneFootprint), counter-
	// clockwise. Absent when the zone has no volume or no area in XY.
	Footprint [][2]float64 `json:"footprint,omitempty"`
}

// packLayer is one radar layer (panel) in a multi-floor pack.
type packLayer struct {
	ID   string `json:"id"`   // the verticalsections name ("default", "lower")
	Name string `json:"name"` // display label ("Upper", "Lower")
	File string `json:"file"` // radar.png / radar_<section>.png
	// Width/Height: real pixel size of that layer's image.
	Width  int `json:"width"`
	Height int `json:"height"`
	// ZMin/ZMax: the section's AltitudeMin/AltitudeMax world-Z band —
	// REAL extracted values (CS2.md "verticalsections").
	ZMin float64 `json:"z_min"`
	ZMax float64 `json:"z_max"`
	// Transform: optional per-layer override of the pack's shared
	// transform (rare — both Nuke radars share one transform, verified).
	// The extractor never writes it; hand-authored packs may.
	Transform *packXform `json:"transform,omitempty"`
}

// packRegion is a world-space bounding box (X/Y, MIN-CORNER + size) with
// its own elevation thresholds — THE threshold source for entities
// inside the box (the layer they're drawn on carries none). Optional
// ZMin/ZMax scope the box to one floor (half-open [ZMin, ZMax), the
// band convention — e.g. Nuke's catwalk ring ends where the upper band
// begins); nil = unconstrained. User-supplied (never written by the
// extractor; carried into the fresh data-dir meta by preserveElevation —
// bundled frontend/public/maps copy first, the pack's previous meta.json
// as fallback).
type packRegion struct {
	X          float64  `json:"x"`
	Y          float64  `json:"y"`
	W          float64  `json:"w"`
	H          float64  `json:"h"`
	ReferenceZ float64  `json:"reference_z"`
	Above      float64  `json:"above"`
	Below      float64  `json:"below"`
	ZMin       *float64 `json:"z_min,omitempty"`
	ZMax       *float64 `json:"z_max,omitempty"`
}

type packRadar struct {
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type packXform struct {
	PosX  float64 `json:"pos_x"`
	PosY  float64 `json:"pos_y"`
	Scale float64 `json:"scale"`
}

// packMarkers holds optional fractional (0..1) radar-space anchors.
type packMarkers struct {
	A  *fracPoint `json:"a,omitempty"`
	B  *fracPoint `json:"b,omitempty"`
	CT *fracPoint `json:"ct,omitempty"`
	T  *fracPoint `json:"t,omitempty"`
}

type fracPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type packSource struct {
	Note string `json:"note"`
}

// ExtractOption customizes one extraction run of the three extractors —
// ExtractMapPacks, ExtractIcons and ExtractSounds. A caller that passes
// no options gets today's behaviour exactly (zero extractConfig).
type ExtractOption func(*extractConfig)

// extractConfig is the per-run extraction wiring. Its zero value is the
// pre-existing behavior: no progress reporting and no bundled meta
// source, so a data-dir pack only ever learns elevation_regions from its
// own previous meta.json.
type extractConfig struct {
	// cs2Dir is the CS2 csgo directory, read for each map's zones
	// (env_cs_place entities live in the map's own VPK). placeNames is the
	// localisation map resolved once per run (nil when unavailable).
	cs2Dir     string
	placeNames map[string]string
	// progress, if non-nil, is called with (itemsDone, itemsTotal) once
	// per COMPLETED item — a failed item counts as completed, so done
	// reaches itemsTotal on every run — where itemsTotal is the run's
	// whole item count (packs / canonical icons / canonical sounds)
	// known before the first item. Same shape as
	// extract.ParseOptions.Progress (the demo-parse precedent).
	progress func(done, total int)
	// bundledMeta returns the repo-committed meta.json bytes for a map
	// name (the bundled frontend/public/maps copy), or nil when the map
	// ships no bundled pack. Optional by design: a missing bundle (a
	// stub dist on a fresh clone, a map extracted but never bundled) →
	// nil → the data-dir copy is the only source — never an error.
	bundledMeta func(mapName string) []byte
	// budget is the machine-wide work-token pool (internal/budget): each
	// pool worker takes ONE token around its extractOne (a sustained
	// heavy unit), so map decoding shares the machine with imports and
	// recomputes instead of stacking on them. nil ⇒ unbudgeted (the
	// no-op every construction site without the option gets — tests
	// included); production wires ONE shared budget from main through
	// WithBudget.
	budget *budget.Budget
	// geometryDir, when non-empty, is where each supported map's render
	// geometry (<map>.render) is written by ExtractRenderGeometry, under
	// the map's own job and token (WithRenderGeometry). Empty = no geometry.
	geometryDir string
	// remembered are the maps the user already has on disk (read from the live
	// data before the run stages anything). Each is re-extracted from the
	// install when the install has it, and otherwise kept by the caller.
	remembered []string
	// geometryProgress, when non-nil, is called once per COMPLETED geometry
	// job (WithGeometryProgress): the "geometry" stage, its own total — one
	// job per supported map, counted whether or not its geometry was written.
	geometryProgress func(done, total int)
}

// WithRememberedMaps names the maps the user already has extracted. They join
// the run's supported set, so each is re-extracted from the install.
func WithRememberedMaps(names []string) ExtractOption {
	return func(c *extractConfig) { c.remembered = names }
}

// WithRenderGeometry makes every supported map's render geometry part of its
// map job: ExtractRenderGeometry writes outDir/<map>.render under the same
// work token as the map's pack (see ExtractMapPacksAndGeometry).
func WithRenderGeometry(outDir string) ExtractOption {
	return func(c *extractConfig) { c.geometryDir = outDir }
}

// WithProgress supplies the per-item progress callback
// (extractConfig.progress).
func WithProgress(fn func(done, total int)) ExtractOption {
	return func(c *extractConfig) { c.progress = fn }
}

// WithGeometryProgress supplies the render-geometry progress callback
// (extractConfig.geometryProgress). It needs WithRenderGeometry: without a
// geometry directory no geometry job runs and it is never called.
func WithGeometryProgress(fn func(done, total int)) ExtractOption {
	return func(c *extractConfig) { c.geometryProgress = fn }
}

// WithBundledMeta supplies the reader for the bundled, hand-authored
// meta.json copies (frontend/public/maps, embedded at build time —
// wired from bundledMapMeta in mappackservice.go). The bundled copy is
// THE canonical home of elevation_regions; without this option
// extraction only knows the data-dir pack's own previous meta.json.
func WithBundledMeta(fn func(mapName string) []byte) ExtractOption {
	return func(c *extractConfig) { c.bundledMeta = fn }
}

// WithBudget supplies the machine-wide work-token pool (extractConfig.
// budget): every per-map pool worker takes ONE token around its
// extractOne and hands it back after — the map job's share of the
// machine (wired from main.go through MapPackService; nil keeps the
// unbudgeted behavior).
func WithBudget(b *budget.Budget) ExtractOption {
	return func(c *extractConfig) { c.budget = b }
}

// metaFor returns the bundled meta.json bytes for mapName, or nil when
// no source was wired or the map has no bundled pack.
func (c *extractConfig) metaFor(mapName string) []byte {
	if c == nil || c.bundledMeta == nil {
		return nil
	}
	return c.bundledMeta(mapName)
}

// extractMu serializes the THREE public extractors — ExtractMapPacks,
// ExtractIcons and ExtractSounds. They all write into the shared app
// data dir, and the app has three concurrent triggers: the launch
// prompt's accept, Settings' "Extract all CS2 assets", and Replay's
// background icon auto-extract. Interleaved runs would race on the
// output directories (a pack dir half-written while another run's
// manifest reads it); a blocking wait is fine — every run is idempotent,
// so a queued run simply rewrites the same files. Locks are taken at
// each public entry (the extractors never call each other, so the lock
// is never re-entered).
var extractMu sync.Mutex

// ExtractMapPacks extracts every official-map radar from the CS2 install
// at cs2Dir into outDir (created if needed), one subdirectory per map.
// Existing packs are overwritten (idempotent re-extract after game
// updates). Individual map failures are reported in errs but don't abort
// the rest; a failure to even open the VPK is fatal. The maps are
// independent, so the decode+upscale work runs on a per-map worker pool
// of poolSize() goroutines (budget.MachineTokens — the thread ladder)
// — outputs,
// result order and the progress contract are identical to the serial
// loop. Options tune the run: WithProgress fires once per map attempted
// (serialized — one call at a time), and WithBundledMeta makes the
// committed frontend/public/maps copies the source of the
// hand-authored elevation_regions that ride into every fresh meta.json.
// GeometryOutcome is the render-geometry half of ExtractMapPacksAndGeometry:
// the supported maps whose .render was written (Maps) and the per-map
// failures (Errors, "<map>: <err>"), both sorted. Skipped names the supported
// maps with no radar pack and no per-map VPK in the install: they are not
// attempted and not failed.
type GeometryOutcome struct {
	Maps    []string
	Errors  []string
	Skipped []string
}

// ExtractMapPacksAndGeometry runs ExtractMapPacks and, when WithRenderGeometry
// is set, each supported map's render geometry (ExtractRenderGeometry) under
// the SAME per-map job and work token: a map's job takes one token and does
// its pack and its geometry before releasing it. Geometry is keyed by map
// name (it reads maps/<map>.vpk and writes <dir>/<map>.render), so it needs
// no ordering against the other maps. A supported map with no radar pack in
// the install still gets a geometry-only job. Geometry failures are reported
// in the returned GeometryOutcome, not in errs, so callers can attribute them
// to the render-geometry step. Without WithRenderGeometry the geometry
// outcome is empty and the run is exactly the map-pack run.
func ExtractMapPacksAndGeometry(cs2Dir, outDir string, opts ...ExtractOption) (maps []ExtractResult, geo GeometryOutcome, errs []string, err error) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	// A missing or unreadable radar pak is fatal for the PACKS only: the
	// geometry jobs below read the per-map VPKs and still run, as they
	// always have. openErr is returned once the jobs have drained.
	var v *vpk
	var openErr error
	if pak := resolvePak(cs2Dir); pak == "" {
		openErr = fmt.Errorf("couldn't read the radar files in that CS2 folder (%s)", cs2Dir)
	} else {
		v, openErr = openVPK(pak)
	}
	if v != nil {
		defer v.close()
		// Zone labels are optional: a failed read leaves the raw names in place.
		if names, nerr := PlaceNames(cs2Dir); nerr == nil {
			cfg.placeNames = names
		}
	}
	cfg.cs2Dir = cs2Dir

	// The pack candidates are collected first: progress reports against
	// the number of maps this run will ATTEMPT, and non-map stems or
	// section radars (never packs — see sectionRadar) must not inflate
	// that total into a bar that jumps.
	type mapJob struct {
		radarPath, mapName string
		geometry           bool
	}
	// The run's map set is read once: the built-in ten, the install's
	// active-duty pool, and every map already extracted under outDir.
	want := runMapSet(v, cfg.remembered)
	var jobs []mapJob
	if v != nil {
		for _, radarPath := range v.names(radarPrefix, radarSuffix) {
			base := radarBase(radarPath)
			if base == "" || !want[base] {
				// Only the supported maps of this run are extracted.
				continue
			}
			// Section radars (<map>_<section>_radar) are LAYERS of another
			// map's pack, extracted by extractOne from that map's
			// verticalsections — never packs of their own. The check is
			// data-driven (the overview declares which suffixes are
			// sections), so a section name is never hardcoded here.
			if _, _, isSection := sectionRadar(v, base); isSection {
				continue
			}
			jobs = append(jobs, mapJob{radarPath: radarPath, mapName: base})
		}
	}
	packTotal := len(jobs)
	geoMaps := sortedSet(want)
	// absent: a supported map with neither a radar pack nor a per-map VPK in
	// the install. It is skipped, not failed (see GeometryOutcome.Skipped).
	havePack := make(map[string]bool, len(jobs))
	for i := range jobs {
		havePack[jobs[i].mapName] = true
	}
	var absent []string
	for _, m := range geoMaps {
		if havePack[m] {
			continue
		}
		if !mapVPKPresent(cs2Dir, m) {
			absent = append(absent, m)
			continue
		}
		if cfg.geometryDir != "" {
			jobs = append(jobs, mapJob{mapName: m, geometry: true})
		}
	}
	if cfg.geometryDir != "" {
		for i := range jobs {
			if jobs[i].radarPath != "" {
				jobs[i].geometry = true
			}
		}
	}
	geo.Skipped = absent
	geoTotal := 0
	for _, job := range jobs {
		if job.geometry {
			geoTotal++
		}
	}
	// Early count: the job list is final here, so the bar starts at (0,
	// packTotal) instead of silent until the first map finishes. A zero
	// call only announces the step; it is not a completed item, and the
	// closing done == packTotal call still comes from the last map.
	if cfg.progress != nil && packTotal > 0 {
		cfg.progress(0, packTotal)
	}

	// Per-map worker pool (the owner's parallelization direction,
	// 2026-11-12): the maps are independent — independent output dirs
	// (outDir/<map>/, one dir per job; map names are unique because
	// radarBase strips one fixed prefix+suffix off one unique VPK path),
	// independent VPK reads (vpk is concurrency-safe — see its struct
	// comment), no shared per-run artifact — so the CPU-bound
	// decode+upscale+PNG work runs on poolSize() goroutines. The three
	// asset FAMILIES stay sequential and extractMu stays at every entry
	// (it is the cross-run serializer); this pool only parallelizes
	// WITHIN one ExtractMapPacks run.
	//
	// Results are collected per job INDEX and merged in job order after
	// the pool drains, so maps/errs land in exactly the serial order
	// (jobs is v.names' sorted order) — deterministic run to run.
	packErr := make([]error, len(jobs)) // nil = the map extracted
	geoErr := make([]error, len(jobs))  // nil = the geometry was written
	//
	// Progress: one call per COMPLETED map (a failed map counts), done
	// strictly increasing 1..packTotal, total known before the first map,
	// preceded by the zero call announced once the job list is built (see
	// above). Geometry-only jobs are not map packs and report no pack
	// progress; each completed geometry job reports on its own stage
	// (geometryProgress, total = geoTotal). progMu does two
	// jobs: it serializes the counter increment and it HOLDS across the
	// cfg.progress call, so callbacks never overlap — the consumer sees
	// the same one-at-a-time stream the serial loop had (this is also
	// what keeps TestConcurrentExtractions' maxActive ≤ 1 honest when
	// the pool fires several completions back to back).
	var progMu sync.Mutex
	done := 0
	geoDone := 0
	runJobs(poolSize(), len(jobs), func(i int) {
		job := jobs[i]
		// Machine-wide work token BEFORE the CPU-bound work (internal/budget):
		// one token per map job, held for the whole decode+upscale+write AND
		// the map's render geometry. Plain blocking Acquire — asset
		// extraction has no cancellation, so a map job parked while a
		// full import batch holds every token waits for the next job
		// boundary (the accepted tradeoff: an honest, unquantifiable
		// wait). nil budget (no WithBudget) = no-op, unchanged.
		cfg.budget.Acquire()
		if job.radarPath != "" {
			if extractJobHook != nil {
				extractJobHook(job.mapName) // test seam: observe in-flight maps (inside the token)
			}
			packErr[i] = extractOne(v, job.mapName, job.radarPath, outDir, &cfg)
		}
		if job.geometry {
			_, _, geoErr[i] = ExtractRenderGeometry(cs2Dir, job.mapName, cfg.geometryDir)
		}
		cfg.budget.Release()
		if job.radarPath != "" {
			progMu.Lock()
			done++
			if cfg.progress != nil {
				cfg.progress(done, packTotal)
			}
			progMu.Unlock()
		}
		// Geometry stage: one tick per completed geometry job (a failed one
		// counts, as a failed pack does), with its own total.
		if job.geometry && cfg.geometryProgress != nil {
			progMu.Lock()
			geoDone++
			cfg.geometryProgress(geoDone, geoTotal)
			progMu.Unlock()
		}
	})
	for i, job := range jobs {
		if job.radarPath == "" {
			continue
		}
		if err := packErr[i]; err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", job.mapName, err))
		} else {
			maps = append(maps, ExtractResult{
				Map:  job.mapName,
				File: filepath.Join(outDir, job.mapName, packRadarPNG),
			})
		}
	}
	if cfg.geometryDir != "" {
		failed := make(map[string]error, len(jobs))
		for i, job := range jobs {
			if job.geometry && geoErr[i] != nil {
				failed[job.mapName] = geoErr[i]
			}
		}
		for _, m := range geoMaps {
			if slices.Contains(absent, m) {
				continue
			}
			if e, bad := failed[m]; bad {
				geo.Errors = append(geo.Errors, fmt.Sprintf("%s: %v", m, e))
			} else {
				geo.Maps = append(geo.Maps, m)
			}
		}
	}
	if openErr != nil {
		return nil, geo, nil, openErr
	}
	if len(maps) == 0 && len(errs) > 0 {
		return nil, geo, errs, fmt.Errorf("couldn't read the radar files in that CS2 folder (%d errors)", len(errs))
	}
	return maps, geo, errs, nil
}

// poolSize is the per-map worker count for ExtractMapPacks' pool —
// budget.MachineTokens, THE thread ladder (documented there once: rung
// 1 is Go's execution parallelism GOMAXPROCS(0), container-quota
// aware; rung 3, the single-threaded floor, is that helper's n < 1
// guard). One-line delegate on purpose: the ladder lives in
// internal/budget, never restated here. It stays the machine-parallelism
// CEILING, never the knob: how many map jobs actually run at once is
// gated by the shared work-token budget each worker draws a token from
// (extractConfig.budget — sized by the machine-level "parallel work"
// setting), so the pool needs no knob of its own.
func poolSize() int {
	return budget.MachineTokens()
}

// runJobs runs fn over every index 0..n-1 with at most workers
// goroutines in flight — the pool ExtractMapPacks dispatches its map
// jobs through. Workers pull the next index from one atomic counter
// (work handed out on demand, no static split), fn runs concurrently
// and must be safe for that, and every index runs exactly once. The
// semaphore is the worker count itself: at most `workers` calls are
// ever active. workers < 1 is clamped to 1 (the ladder's last rung).
// fn panics propagate (an unrecovered panic kills the process, exactly
// like the serial loop's).
func runJobs(workers, n int, fn func(i int)) {
	if n <= 0 {
		return
	}
	if workers < 1 {
		workers = 1
	}
	if workers > n {
		workers = n
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

// extractJobHook, nil outside tests, is called by the pool with a
// map's name BEFORE its extraction starts — inside the worker's
// machine-work-token hold (see the pool closure) — the seam the pool
// tests use to observe genuinely in-flight maps (a barrier through the
// REAL ExtractMapPacks entry point, not a sleep). Set it before a run
// and restore it after the run returns (the pool has drained by then),
// so concurrent test goroutines never race on the variable.
var extractJobHook func(mapName string)

// acquireSharedToken takes the machine-wide SHARED work token that the
// icon and sound jobs (and, once it lands, the weapon data job) each
// hold for their whole run (plan Part 5.3): one token from the same
// internal/budget pool the map-pack and import jobs draw from, so the
// side-workstream extractors never stack on top of heavy work. It is
// taken AFTER extractMu (the cross-run serializer, same order as
// ExtractMapPacks) and never while a compute lock is held. The returned
// func hands the token back; callers defer it. A nil budget (no
// WithBudget) is a no-op, and the returned func is too.
func (c *extractConfig) acquireSharedToken(job string) (release func()) {
	c.budget.Acquire()
	if sharedJobHook != nil {
		sharedJobHook(job) // test seam: observe the job while it holds the token
	}
	return c.budget.Release
}

// sharedJobHook, nil outside tests, is called with the job name ("icons"
// or "sounds") right after the shared token is taken, inside the hold.
// Same discipline as extractJobHook: set before a run, restore after.
var sharedJobHook func(job string)

// radarBase derives a map/section name from a radar path:
// panorama/images/overheadmaps/de_mirage_radar_psd.vtex_c → de_mirage.
// Returns "" for a path that does not sit directly under radarPrefix or
// whose stem is empty (defensive — a VPK path with extra directories
// would otherwise smuggle separators into the pack dir name).
func radarBase(path string) string {
	base := strings.TrimPrefix(path, radarPrefix)
	if base == path {
		return ""
	}
	name := strings.TrimSuffix(base, radarSuffix)
	if name == "" || name == base || strings.ContainsAny(name, "/\\") {
		return ""
	}
	return name
}

// readOverview loads and parses resource/overviews/<map>.txt. A read
// error comes back as err (the caller decides whether that is fatal); a
// MISSING or UNPARSABLE overview is (nil, nil) — both degrade to "no
// overview" (the transform is optional in the pack contract).
func readOverview(v *vpk, mapName string) (*Overview, error) {
	data, found, err := v.read(overviewPfx + mapName + ".txt")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	ov, err := parseOverview(data)
	if err != nil {
		return nil, nil // malformed → degrade, never fatal
	}
	return ov, nil
}

// sectionRadar reports whether base ("<map>_<section>") names a section
// radar of an existing overview: some prefix of base must be a map whose
// verticalsections declares the remaining suffix. Longest prefix first
// ("de_ancient_night" checks de_ancient/night before de/ancient_night),
// so a real map name wins over an accidental split. Data-driven — no
// section name is ever hardcoded (CS2.md "verticalsections": the overview
// is the authority for which suffixes are floors).
func sectionRadar(v *vpk, base string) (mapName, section string, ok bool) {
	for i := strings.LastIndex(base, "_"); i > 0; i = strings.LastIndex(base[:i], "_") {
		m, sec := base[:i], base[i+1:]
		ov, err := readOverview(v, m)
		if err != nil || ov == nil {
			continue
		}
		for _, s := range ov.Sections {
			if s.Name == sec {
				return m, sec, true
			}
		}
	}
	return "", "", false
}

// extractOne decodes one map's radar + overview into outDir/<map>/.
// When the overview declares verticalsections, each section's radar
// texture is decoded as an extra layer image (radar.png for the default
// section, radar_<section>.png for the rest) and recorded in meta.Layers.
// cfg carries the optional bundled-meta source (extractConfig).
func extractOne(v *vpk, mapName, radarPath, outDir string, cfg *extractConfig) error {
	raw, found, err := v.read(radarPath)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("radar vanished from tree")
	}
	img, err := decodeVTex(raw)
	if err != nil {
		return err
	}

	meta := packMeta{
		Radar: &packRadar{
			File:   packRadarPNG,
			Width:  img.Bounds().Dx(),
			Height: img.Bounds().Dy(),
		},
		Source: packSource{
			Note: "extracted from local CS2 install (pak01_dir.vpk)",
		},
	}

	// Overview txt supplies the transform + icon anchors + the
	// verticalsections layers; optional (some community/workshop maps
	// lack one) — without it the pack still ships radar pixels, and the
	// frontend falls back to a world grid.
	ov, err := readOverview(v, mapName)
	if err != nil {
		return fmt.Errorf("overview: %w", err)
	}
	var layerImgs []layerImage
	if ov != nil {
		meta.Transform = &packXform{PosX: ov.PosX, PosY: ov.PosY, Scale: ov.Scale}
		if ov.HasSites {
			meta.Sites.A = &fracPoint{X: ov.BombA[0], Y: ov.BombA[1]}
			meta.Sites.B = &fracPoint{X: ov.BombB[0], Y: ov.BombB[1]}
		}
		if ov.HasSpawns {
			meta.Spawns.CT = &fracPoint{X: ov.CTSpawn[0], Y: ov.CTSpawn[1]}
			meta.Spawns.T = &fracPoint{X: ov.TSpawn[0], Y: ov.TSpawn[1]}
		}
		if len(ov.Sections) > 0 {
			meta.Layers, layerImgs = extractLayers(v, mapName, ov, img)
		}
	}

	dir := filepath.Join(outDir, mapName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writePNGAtomic(filepath.Join(dir, packRadarPNG), img); err != nil {
		return err
	}
	for _, li := range layerImgs {
		if err := writePNGAtomic(filepath.Join(dir, li.file), li.img); err != nil {
			return err
		}
	}
	// elevation_regions is the ONE hand-authored key: everything else in
	// this fresh meta (radar, transform, layers + Z bands, sites,
	// spawns, source.note) is extractor-derived and stays fresh, while
	// the regions must never be wiped by a refresh (stale per-floor
	// `elevation` keys ARE dropped by the unmarshal/rewrite). Their
	// canonical home is the bundled frontend/public/maps copy — the
	// data-dir meta.json is regenerated on every extract — so carry them
	// from there first, falling back to this pack's previous meta.json
	// only when no bundled pack exists for the map.
	// Zones are optional: a map whose entity lump cannot be read ships
	// without them, and the zone metrics show no data for it.
	zones, zerr := EntityPlaces(cfg.cs2Dir, mapName)
	if zerr != nil {
		fmt.Fprintf(os.Stderr, "mappack: %s: zones not read, pack ships without them: %v\n", mapName, zerr)
	} else if len(zones) == 0 {
		fmt.Fprintf(os.Stderr, "mappack: %s: entity lump read, no env_cs_place entities found\n", mapName)
	}
	if zerr == nil {
		hulls := PlaceHulls(cfg.cs2Dir, mapName, zones)
		for i, z := range zones {
			meta.Places = append(meta.Places, packPlace{
				Name:      z.PlaceName,
				Label:     DisplayPlaceName(z.PlaceName, cfg.placeNames),
				Origin:    z.Origin,
				Planes:    hulls[i].Planes,
				Centroid:  hulls[i].Centroid,
				Footprint: PlaneFootprint(hulls[i].Planes),
			})
		}
	}
	preserveElevation(dir, &meta, cfg.metaFor(mapName))
	metaJSON, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, packMetaJSON), append(metaJSON, '\n'), 0o644)
}

// layerImage is one decoded non-default layer radar awaiting its write.
type layerImage struct {
	file string
	img  *image.NRGBA
}

// packLayerFile is the on-disk image name for a section: the default
// section IS the pack's radar.png, every other section gets
// radar_<section>.png. ok=false for a section name that cannot be a
// valid pack file (the /api/mappack whitelist is [a-z0-9_] only — a name
// outside it would produce an unservable file, so the section is skipped
// rather than written into a dead path).
func packLayerFile(section string) (file string, ok bool) {
	if section == "default" {
		return packRadarPNG, true
	}
	if section == "" || len(section) > 32 {
		return "", false
	}
	for _, c := range section {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return "", false
		}
	}
	return "radar_" + section + ".png", true
}

// extractLayers turns the overview's verticalsections into meta.Layers
// (default first — parseOverview's sortSections order) plus the decoded
// images of every non-default section. A section whose radar texture is
// absent from the VPK — or fails to decode — is skipped, not fatal: the
// pack still extracts with the remaining layers.
func extractLayers(v *vpk, mapName string, ov *Overview, defaultImg *image.NRGBA) ([]packLayer, []layerImage) {
	var layers []packLayer
	var imgs []layerImage
	for _, sec := range ov.Sections {
		file, ok := packLayerFile(sec.Name)
		if !ok {
			continue
		}
		layerImg := defaultImg
		if file != packRadarPNG {
			raw, found, rerr := v.read(radarPrefix + mapName + "_" + sec.Name + radarSuffix)
			if rerr != nil || !found {
				continue // texture absent → skip this layer, keep the pack
			}
			decoded, derr := decodeVTex(raw)
			if derr != nil {
				continue // undecodable texture treated as absent
			}
			layerImg = decoded
			imgs = append(imgs, layerImage{file: file, img: decoded})
		}
		layers = append(layers, packLayer{
			ID:     sec.Name,
			Name:   sectionLabel(sec, ov.Sections),
			File:   file,
			Width:  layerImg.Bounds().Dx(),
			Height: layerImg.Bounds().Dy(),
			ZMin:   sec.ZMin,
			ZMax:   sec.ZMax,
		})
	}
	return layers, imgs
}

// sectionLabel is a layer's display name. Only ever VISIBLE on packs
// with more than one layer (the renderer labels multi-panel layouts
// only), and there the bands say which is which: highest ZMin → "Upper",
// lowest → "Lower" (the default section is the upper radar in every
// verified multi-section map — CS2.md "verticalsections"), anything else
// title-cases the section name. Never hardcoded per map.
func sectionLabel(s Section, all []Section) string {
	if len(all) < 2 {
		return s.Name // single section — no label is ever drawn
	}
	hi, lo := all[0], all[0]
	for _, o := range all {
		if o.ZMin > hi.ZMin {
			hi = o
		}
		if o.ZMin < lo.ZMin {
			lo = o
		}
	}
	switch {
	case s.Name == hi.Name && hi.ZMin != lo.ZMin:
		return "Upper"
	case s.Name == lo.Name && hi.ZMin != lo.ZMin:
		return "Lower"
	}
	r := []rune(s.Name)
	if len(r) > 0 && r[0] >= 'a' && r[0] <= 'z' {
		r[0] = r[0] - 'a' + 'A'
	}
	return string(r)
}

// preserveElevation carries the hand-authored elevation_regions (the
// in-game getpos_exact measurements: ambiguous-XY boxes with their
// thresholds) into the fresh meta — the ONE carry rule, with its
// sources in priority order:
//
//  1. the bundled frontend/public/maps copy — version-controlled truth
//     and the canonical home of the key (the drift test in
//     frontend/src/lib/nuke-elevation.test.js pins the data-dir copy to
//     it), read through ExtractMapPacks' WithBundledMeta option;
//  2. the pack's existing data-dir meta.json — consulted only when the
//     map has no bundled pack (extracted but never bundled), so those
//     packs keep their previously-observed behavior.
//
// Neither source (or an unparseable bundled file) → nothing to carry
// (first extract). ONLY elevation_regions flow across: radar, transform,
// layers + Z bands, sites, spawns and source.note in the fresh meta are
// extractor-derived and must stay fresh. Per-floor `elevation` keys are
// NOT carried — the unmarshal/rewrite drops any stale ones (nothing
// reads them).
//
// Concurrency: this runs inside the pool job for ONE map and touches
// only that map's own dir/meta.json (jobs are per-map disjoint), so
// within a run there is nothing to serialize; two overlapping RUNS are
// excluded by extractMu at the entry point.
func preserveElevation(dir string, meta *packMeta, bundled []byte) {
	if len(bundled) > 0 {
		var b packMeta
		if err := json.Unmarshal(bundled, &b); err == nil && len(b.ElevationRegions) > 0 {
			meta.ElevationRegions = b.ElevationRegions
			return
		}
	}
	oldRaw, err := os.ReadFile(filepath.Join(dir, packMetaJSON))
	if err != nil {
		return
	}
	var old packMeta
	if err := json.Unmarshal(oldRaw, &old); err != nil {
		return
	}
	if len(old.ElevationRegions) > 0 {
		meta.ElevationRegions = old.ElevationRegions
	}
}

// lanczos3 is the Lanczos-3 kernel (a = 3): L(t) = sinc(t)·sinc(t/3),
// 1 at t = 0, zero crossings at every nonzero integer t (the a=3 lobe
// of sinc(t/3) crosses at t = 3, which is the support edge). Drawn
// from the closed form rather than a table so the weights are exact;
// golang.org/x/image/draw v0.45.0 ships no ready-made Lanczos scaler
// and no NewKernel helper — a *draw.Kernel with exported Support/At
// fields is the package's extension point. Negative t is handled
// (mathematically the kernel is even) even though the scaler only
// calls At with t ∈ [0, Support).
var lanczos3 = &draw.Kernel{
	Support: 3,
	At: func(t float64) float64 {
		if t < 0 {
			t = -t
		}
		if t == 0 {
			return 1
		}
		if t >= 3 {
			return 0
		}
		return sinc(t) * sinc(t/3)
	},
}

// sinc is the normalized cardinal sine sin(πx)/(πx), with the
// removable singularity at 0 filled in (sinc(0) = 1).
func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	px := math.Pi * x
	return math.Sin(px) / px
}

// upscaleRadar resamples a decoded radar/layer image to radarUpscale ×
// its logical size with Lanczos-3 (lanczos3 above), then applies a
// modest unsharp mask (unsharpMask) — deterministic, offline, no model
// to ship, so extraction stays portable. See radarUpscale for why the
// extra pixels exist and why meta.json must NOT see them.
func upscaleRadar(img *image.NRGBA) *image.NRGBA {
	src := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, src.Dx()*radarUpscale, src.Dy()*radarUpscale))
	lanczos3.Scale(dst, dst.Bounds(), img, src, draw.Src, nil)
	unsharpMask(dst, unsharpRadius, unsharpAmount)
	return dst
}

// unsharpMask sharpens img IN PLACE: out = clamp(p + amount·(p − blur))
// per RGB channel, alpha untouched, where blur is a separable box blur
// of the given radius (2·radius+1 taps per axis, edge samples clamped
// — no wraparound). Pure integer/float Go, deterministic, no
// dependencies; the radius is in pixels of the ALREADY-UPSCALED image
// (see radarUpscale), so 1 stays a 3×3 neighbourhood at any factor.
// Returns img for call-chaining.
func unsharpMask(img *image.NRGBA, radius int, amount float64) *image.NRGBA {
	if radius < 1 || amount == 0 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	tmp := make([]uint8, w*h*3)  // horizontal pass (RGB only)
	blur := make([]uint8, w*h*3) // vertical pass result
	n := 2*radius + 1

	// Horizontal pass: for each row, average n clamped samples per channel.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum [3]int
			for k := -radius; k <= radius; k++ {
				sx := x + k
				if sx < 0 {
					sx = 0
				} else if sx >= w {
					sx = w - 1
				}
				o := img.PixOffset(b.Min.X+sx, b.Min.Y+y)
				sum[0] += int(img.Pix[o])
				sum[1] += int(img.Pix[o+1])
				sum[2] += int(img.Pix[o+2])
			}
			o := (y*w + x) * 3
			tmp[o] = uint8(sum[0] / n)
			tmp[o+1] = uint8(sum[1] / n)
			tmp[o+2] = uint8(sum[2] / n)
		}
	}

	// Vertical pass: average the horizontal result down each column.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum [3]int
			for k := -radius; k <= radius; k++ {
				sy := y + k
				if sy < 0 {
					sy = 0
				} else if sy >= h {
					sy = h - 1
				}
				o := (sy*w + x) * 3
				sum[0] += int(tmp[o])
				sum[1] += int(tmp[o+1])
				sum[2] += int(tmp[o+2])
			}
			o := (y*w + x) * 3
			blur[o] = uint8(sum[0] / n)
			blur[o+1] = uint8(sum[1] / n)
			blur[o+2] = uint8(sum[2] / n)
		}
	}

	// Combine: p + amount·(p − blur), clamped to [0,255]; alpha copied
	// through untouched (radar PNGs are fully opaque, but a transparent
	// pixel must never gain/lose coverage from sharpening).
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			po := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			bo := (y*w + x) * 3
			for c := 0; c < 3; c++ {
				p := float64(img.Pix[po+c])
				v := p + amount*(p-float64(blur[bo+c]))
				switch {
				case v < 0:
					img.Pix[po+c] = 0
				case v > 255:
					img.Pix[po+c] = 255
				default:
					img.Pix[po+c] = uint8(v + 0.5)
				}
			}
			// img.Pix[po+3] (alpha) deliberately untouched.
		}
	}
	return img
}

// writePNGAtomic writes a radar/layer image at radarUpscale × its
// logical (decoded) size, via temp file + rename so a crash mid-write
// can't leave a truncated PNG that the frontend would happily decode.
// Its only callers are pack radar pixels (radar.png + section layers),
// so the upscale lives HERE — one choke point no radar file can escape
// — while meta.json capture in extractOne/extractLayers keeps reading
// the decoded bounds before the write and therefore stays logical.
//
// The fixed `path + ".tmp"` name is safe under the per-map pool: every
// path is inside one job's own outDir/<map>/ directory and map dirs are
// disjoint within a run (no shared manifest/index is written per map),
// while extractMu keeps two runs from ever writing the same path at
// once — so two live writers can never meet on one temp file.
func writePNGAtomic(path string, img *image.NRGBA) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := png.Encode(f, upscaleRadar(img)); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// PackPlace is one named zone read back from a map pack's meta.json (see
// packMeta.Places). Name is the raw place_name; Label is the display name.
type PackPlace struct {
	Name      string
	Label     string
	Origin    [3]float64
	Planes    [][4]float64
	Centroid  [3]float64
	Footprint [][2]float64
}

// ReadPackPlaces returns the zones of one extracted map pack under mapsDir
// (the data directory's maps root). A pack with no zones, or no pack at all,
// yields an error the caller treats as "no zones".
func ReadPackPlaces(mapsDir, mapName string) ([]PackPlace, error) {
	raw, err := os.ReadFile(filepath.Join(mapsDir, mapName, packMetaJSON))
	if err != nil {
		return nil, err
	}
	var meta packMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	out := make([]PackPlace, 0, len(meta.Places))
	for _, p := range meta.Places {
		out = append(out, PackPlace(p))
	}
	return out, nil
}
