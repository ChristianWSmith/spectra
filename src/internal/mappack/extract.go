package mappack

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// Extraction: from a CS2 install dir, read each map's overview txt in
// pak01_dir.vpk (its transform, anchors and floors), its zones and render
// geometry from the map's own VPK, and write a map pack (the pack record
// delivered to the store, the loading slide and logo, and the tiles drawn
// from the geometry) per map into the output directory. Spectra does not
// read the game's radar images: the map picture is drawn from above.
const overviewPfx = "resource/overviews/"

// ExtractResult reports one extracted map pack.
type ExtractResult struct {
	Map string `json:"map"`
	// Notes are non-failing per-map findings of the pack pass: the
	// loading-screen background (a slide the install lacks is a note) and
	// the map's square logo (skipped silently when the install has none;
	// a logo it has but cannot decode or write is a note). Never an
	// error. The caller folds them into the run's "map packs" step notes.
	Notes []string `json:"notes,omitempty"`
	// Record is the map's pack record (the manifest and its zones): the caller
	// the caller writes it to the store after promote (extractBatch, extractdb.go). Not part of the JSON.
	Record PackRecord `json:"-"`
}

// packMeta is the map pack manifest (stored as the map_packs row and served as
// meta.json) — THE current pack
// contract, documented in frontend/public/maps/README.md. Optional keys
// (layers, places, …) degrade to their defaults when absent:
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
	// Width/Height: the layer's logical frame (mapFrame).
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

// packRadar is the map frame: the overview's square of logical pixels
// (mapFrame on both sides). Spectra ships no radar picture, so there is no file.
type packRadar struct {
	Width  int `json:"width"`
	Height int `json:"height"`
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

// ExtractOption customizes one extraction run of the four extractors —
// ExtractMapPacksAndGeometry, ExtractIcons, ExtractSounds and ExtractWeaponData. A caller that passes
// no options gets today's behaviour exactly (zero extractConfig).
type ExtractOption func(*extractConfig)

// extractConfig is the per-run extraction wiring. Its zero value is the
// pre-existing behavior: no progress reporting and no budget.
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
	// partProgress, when non-nil, is the sub-job stream of the map data step
	// (WithPartProgress): one weighted tick per finished part of a map job, so
	// the step moves several times per map. Weights are the mapPart* consts.
	partProgress func(done, total int)
	// budget is the machine-wide work-token pool (internal/budget): each
	// pool worker takes ONE token around its extractOne (a sustained
	// heavy unit), so map decoding shares the machine with imports
	// instead of stacking on them. nil ⇒ unbudgeted (the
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
	// mapSet is the run's selected maps (WithMapSet). nil = the default
	// selection: the active-duty pool plus remembered.
	mapSet []string
	// mapEvent, when non-nil, receives each map job's events (WithMapEvents).
	mapEvent func(MapEvent)
	// tileUpp is the detail the tiles are drawn at, in game units per px (WithTileDetail); 0 is the
	// game's radar image (TileDetailRadar), which is also the default.
	tileUpp float64
}

// WithTileDetail makes every map's tiles at the detail key: a drawn detail (one of the tileDetails keys)
// draws the map, TileDetailRadar copies the game's radar image upscaled. An unknown key reads as
// TileDetailDefault. The detail moves the tiles' weight in the progress too.
func WithTileDetail(key string) ExtractOption {
	return func(c *extractConfig) { c.tileUpp = TileDetailUpp(key) }
}

// WithRememberedMaps names the maps the user already has extracted. They join
// the run's supported set, so each is re-extracted from the install.
func WithRememberedMaps(names []string) ExtractOption {
	return func(c *extractConfig) { c.remembered = names }
}

// WithMapSet names the maps this run extracts: the selection the service
// resolved (SelectMaps). Without it the run uses DefaultMapSet (the pool read
// from pak01 plus the remembered maps).
func WithMapSet(names []string) ExtractOption {
	return func(c *extractConfig) { c.mapSet = names }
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

// WithPartProgress supplies the map-data sub-job progress callback
// (extractConfig.partProgress). Its done and total are weighted units of the
// mapPart* shares, not job counts; it is called with (0, total) once the job
// list is built, then once per finished part.
func WithPartProgress(fn func(done, total int)) ExtractOption {
	return func(c *extractConfig) { c.partProgress = fn }
}

// The weighted shares of a map job's parts, in wall seconds of one de_dust2 job
// at full detail (tileUnitsPerPx 0.35), measured by a headless run (the CLI's
// part ticks): the pack 0.8 s, the render geometry 4.2 s, the floor build 1.1 s,
// the tiles 315 s (about 50 s of planning, which reports no progress, then the
// drawing of the blocks, ~265 s). The tiles are most of the job, so their share
// is most of the bar. They are relative weights, not a promise; the progress
// stays monotone under any of them.
const (
	mapPartPack     = 1   // the radar pack (extractOne)
	mapPartGeometry = 4   // the render geometry, world, models and props (ExtractRenderGeometry)
	mapPartFloors   = 1   // the floor map built from the geometry (writeFloorArtifact)
	mapPartTiles    = 315 // the radar tiles of every section at the finest detail (0.35), planning and drawing
)

// tilePlanWeight is the planning of a map's tiles in wall seconds: it takes about the same time whatever
// the detail, so it is not scaled.
const tilePlanWeight = 45

// TileWeights are a map's tile shares at upp game units per px: the planning (tilePlanWeight) and the
// drawing. The drawing grows with the pixels, the square of 1/upp, from the finest detail's drawing
// (mapPartTiles minus the planning). An unknown upp (<= 0) reads as the default detail.
func TileWeights(upp float64) (plan, draw int) {
	if upp <= 0 {
		// the game's radar image: no planning, the upscaling is the whole of the tiles
		return 0, radarTileWeight
	}
	scale := tileUppFinest / upp
	return tilePlanWeight, int(math.Round(float64(mapPartTiles-tilePlanWeight) * scale * scale))
}

// TileWeight is a map's whole tile share at upp: its planning plus its drawing (TileWeights).
func TileWeight(upp float64) int {
	plan, draw := TileWeights(upp)
	return plan + draw
}

// radarTileWeight is the tiles' share of a map drawn from the game's radar image (TileDetailRadar): the
// upscaling and the writing, which take a few seconds a map.
const radarTileWeight = 40

// tileUppFinest is the finest detail's game units per px (the 8K key), the reference of TileWeights.
const tileUppFinest = 0.35

// WithBudget supplies the machine-wide work-token pool (extractConfig.
// budget): every per-map pool worker takes ONE token around its
// extractOne and hands it back after — the map job's share of the
// machine (wired from main.go through MapPackService; nil keeps the
// unbudgeted behavior).
func WithBudget(b *budget.Budget) ExtractOption {
	return func(c *extractConfig) { c.budget = b }
}

// extractMu serializes the FOUR public extractors — ExtractMapPacksAndGeometry,
// ExtractIcons, ExtractSounds and ExtractWeaponData. They all write into the
// shared app data dir, and the app has three concurrent triggers: the launch
// prompt's accept, Settings' "Extract all CS2 assets", and Replay's
// background icon auto-extract. Interleaved runs would race on the
// output directories (a pack dir half-written while another run's
// manifest reads it); a blocking wait is fine — every run is idempotent,
// so a queued run simply rewrites the same files. Locks are taken at
// each public entry (the extractors never call each other, so the lock
// is never re-entered).
var extractMu sync.Mutex

// The map-pack pass (the pack half of ExtractMapPacksAndGeometry)
// extracts every official-map radar from the CS2 install
// at cs2Dir into outDir (created if needed), one subdirectory per map.
// Existing packs are overwritten (idempotent re-extract after game
// updates). Individual map failures are reported in errs but don't abort
// the rest; a failure to even open the VPK is fatal. The maps are
// independent, so the per-map work runs on a per-map worker pool
// of poolSize() goroutines (budget.MachineTokens — the thread ladder)
// — outputs,
// result order and the progress contract are identical to the serial
// loop. Options tune the run: WithProgress fires once per map attempted
// (serialized — one call at a time).
// GeometryOutcome is the render-geometry half of ExtractMapPacksAndGeometry:
// the supported maps whose .render was written (Maps) and the per-map
// failures (Errors, "<map>: <err>"), both sorted. Skipped names the supported
// maps with no radar pack and no per-map VPK in the install: they are not
// attempted and not failed. Notes are the non-failing per-map findings of the
// geometry pass (a floor map that dropped walkable faces it could not
// rasterize), in the same map order.
type GeometryOutcome struct {
	Maps    []string
	Errors  []string
	Skipped []string
	Notes   []string
}

// ExtractMapPacksAndGeometry runs the map-pack pass and, when WithRenderGeometry
// is set, each supported map's render geometry (ExtractRenderGeometry) under
// the SAME per-map job and work token: a map's job takes one token and does
// its pack and its geometry before releasing it. The pack job also writes the
// map tile's background (loading.png, extractLoadingScreen) — best-effort: a
// slide the install lacks or cannot decode is a note on ExtractResult, never
// an error. Geometry is keyed by map name (it reads maps/<map>.vpk and writes
// <dir>/<map>.render), so it needs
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
	// Announce the step before any file is opened: a zero call with no
	// denominator yet (the job list needs the open). The second zero call,
	// with the real total, follows once the job list is built.
	if cfg.progress != nil {
		cfg.progress(0, 0)
	}
	var v *vpk
	var openErr error
	if pak := resolvePak(cs2Dir); pak == "" {
		openErr = fmt.Errorf("couldn't read the map files in that CS2 folder (%s)", cs2Dir)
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
	// layer sections (never packs of their own) must not inflate
	// that total into a bar that jumps.
	type mapJob struct {
		mapName  string
		pack     bool // the pack, the loading slide, the logo and the tiles
		geometry bool // the map's render geometry and floors
	}
	// The run's map set is the selection the caller resolved (WithMapSet), or
	// the default: the install's active-duty pool and the maps already extracted.
	want := runMapSet(v, cfg.mapSet, cfg.remembered)
	// Each supported map of the run is one job. A map with its overview in the
	// pak and its per-map VPK in the install is a pack job (the VPK is what the
	// tiles and the geometry are drawn from). A map with only the VPK is a
	// geometry-only job, as before; a map with neither is absent: skipped, not
	// failed (see GeometryOutcome.Skipped).
	var packJobs, geoJobs []mapJob
	var absent []string
	geoMaps := sortedSet(want)
	for _, m := range geoMaps {
		hasVPK := mapVPKPresent(cs2Dir, m)
		switch {
		case hasVPK && v != nil && overviewInPak(v, m):
			packJobs = append(packJobs, mapJob{mapName: m, pack: true})
		case hasVPK:
			if cfg.geometryDir != "" {
				geoJobs = append(geoJobs, mapJob{mapName: m, geometry: true})
			}
		default:
			absent = append(absent, m)
		}
	}
	// Pack jobs keep the map-name order, and the geometry-only jobs follow them
	// in map-name order, as before.
	jobs := append(packJobs, geoJobs...)
	if cfg.geometryDir != "" {
		for i := range jobs {
			if jobs[i].pack {
				jobs[i].geometry = true
			}
		}
	}
	geo.Skipped = absent
	// Early count: the job list is final here, so the bar's denominator is
	// known before the first map finishes. A zero call only restates the
	// total; the closing done == len(jobs) call still comes from the last map.
	if cfg.progress != nil && len(jobs) > 0 {
		cfg.progress(0, len(jobs))
	}
	// The part stream's total is the weighted sum of every job's parts: a
	// radar job has the pack, a geometry job has the geometry and the floors
	// (a failed geometry still ticks its floors, so the total is exact).
	partTotal := 0
	for _, job := range jobs {
		if job.pack {
			partTotal += mapPartPack + TileWeight(cfg.tileUpp)
		}
		if job.geometry {
			partTotal += mapPartGeometry + mapPartFloors
		}
	}
	// Every map of the run is queued before any work starts: its row exists
	// from the first moment, and the job list is final here.
	mapEv := cfg.mapEvent
	// emitMap serializes the events: the tile stages report from the job
	// goroutines, so their calls can overlap; mapMu makes them one at a time.
	var mapMu sync.Mutex
	emitMap := func(ev MapEvent) {
		if mapEv != nil {
			mapMu.Lock()
			mapEv(ev)
			mapMu.Unlock()
		}
	}
	for _, job := range jobs {
		var parts []string
		if job.pack {
			parts = append(parts, MapPartPack)
		}
		if job.geometry {
			parts = append(parts, MapPartGeometry, MapPartFloors)
		}
		if job.pack {
			parts = append(parts, MapPartTiles)
		}
		emitMap(MapEvent{Map: job.mapName, Kind: MapEventQueued, Parts: parts, TileUpp: cfg.tileUpp})
	}
	partDone := 0
	var tickPart func(weight int)
	if cfg.partProgress != nil && partTotal > 0 {
		cfg.partProgress(0, partTotal)
	}

	// Per-map worker pool (the owner's parallelization direction,
	// 2026-11-12): the maps are independent — independent output dirs
	// (outDir/<map>/, one dir per job; map names are unique because
	// radarBase strips one fixed prefix+suffix off one unique VPK path),
	// independent VPK reads (vpk is concurrency-safe — see its struct
	// comment), no shared per-run artifact — so the CPU-bound
	// drawing work runs on poolSize() goroutines. The three
	// asset FAMILIES stay sequential and extractMu stays at every entry
	// (it is the cross-run serializer); this pool only parallelizes
	// WITHIN one pack-extraction run.
	//
	// Results are collected per job INDEX and merged in job order after
	// the pool drains, so maps/errs land in exactly the serial order
	// (jobs is v.names' sorted order) — deterministic run to run.
	packErr := make([]error, len(jobs)) // nil = the map extracted
	packRec := make([]PackRecord, len(jobs))
	// packNotes holds each map's non-failing pack-pass findings (the
	// loading-screen background, the map's square logo): folded into
	// ExtractResult.Notes and from there into the run's "map packs" step
	// notes. Never an error.
	packNotes := make([][]string, len(jobs))
	geoErr := make([]error, len(jobs)) // nil = the geometry was written
	// geoNote holds each geometry job's non-failing findings (the floor
	// map's skipped walkable faces), folded into GeometryOutcome.Notes and
	// from there into the run's render step notes. Never an error.
	geoNote := make([]string, len(jobs))
	//
	// Progress: ONE stream for the whole step. A job is a map's unit of work
	// (its radar pack and its render geometry, under one token), so one call
	// is made per COMPLETED job (a failed one counts), done strictly
	// increasing 1..len(jobs), total fixed once the job list is built. Pack
	// and geometry work never report on a second counter: that split made
	// the bar reach 100% and restart. progMu serializes the counter and HOLDS
	// across the cfg.progress call, so callbacks never overlap (this keeps
	// TestConcurrentExtractions' maxActive <= 1 honest when the pool fires
	// several completions back to back).
	var progMu sync.Mutex
	done := 0
	// tickPart reports one finished part. It shares progMu with the job
	// counter, so the part stream is serialized the same way.
	tickPart = func(weight int) {
		// A zero step (a tile fraction that did not move a whole unit) is no part: the stream
		// reports strictly increasing values only.
		if cfg.partProgress == nil || partTotal == 0 || weight <= 0 {
			return
		}
		progMu.Lock()
		partDone += weight
		cfg.partProgress(partDone, partTotal)
		progMu.Unlock()
	}
	runJobs(poolSize(), len(jobs), func(i int) {
		job := jobs[i]
		// Machine-wide work token BEFORE the CPU-bound work (internal/budget):
		// one HEAVY token per map job (budget.AcquireHeavy), held for the
		// whole pack write AND the map's render geometry and tiles.
		// Its memory growth is serialized (one job growing at a time, reported
		// by doneGrowing); the release is deferred so a panic gives both back.
		// Plain blocking acquire: extraction has no cancellation. nil budget
		// (no WithBudget) = no-op, unchanged.
		heavy, release := cfg.takeMapToken(job.mapName)
		func() {
			defer release()
			if job.pack {
				emitMap(MapEvent{Map: job.mapName, Kind: MapEventStep, Step: MapStepPack})
				if extractJobHook != nil {
					extractJobHook(job.mapName) // test seam: observe in-flight maps (inside the token)
				}
				packRec[i], packErr[i] = extractOne(v, job.mapName, outDir, &cfg)
				if packErr[i] == nil {
					// The tile background (loading.png) and the map's square
					// logo (logo.svg) ride the same job and token, right beside
					// the pack write: both best-effort, never an error — a
					// missing slide is noted, a logo the install has no copy of
					// is skipped silently, and either file failing to decode or
					// write is noted (extractLoadingScreen, extractMapLogo).
					dir := filepath.Join(outDir, job.mapName)
					if note := extractLoadingScreen(v, job.mapName, dir); note != "" {
						packNotes[i] = append(packNotes[i], note)
					}
					if note := extractMapLogo(v, job.mapName, dir); note != "" {
						packNotes[i] = append(packNotes[i], note)
					}
				}
				tickPart(mapPartPack)
			}
			if job.geometry {
				emitMap(MapEvent{Map: job.mapName, Kind: MapEventStep, Step: MapStepGeometry})
				_, _, geoErr[i] = ExtractRenderGeometry(cs2Dir, job.mapName, cfg.geometryDir)
				tickPart(mapPartGeometry)
				if geoErr[i] == nil {
					// The floor map rides the same job and token; its failure is a
					// geometry error for this map, like the other artifacts. A
					// walkable face the build could not rasterize is a NOTE for
					// the run (never an error).
					emitMap(MapEvent{Map: job.mapName, Kind: MapEventStep, Step: MapStepFloors})
					geoNote[i], geoErr[i] = writeFloorArtifact(cs2Dir, job.mapName, cfg.geometryDir)
				}
				tickPart(mapPartFloors)
			}
			// A job with no tiles to draw reports its growth here, after its geometry and floors.
			if !job.pack || packErr[i] != nil {
				doneGrowing(heavy)
			}
			if job.pack {
				// The tiles come last: the geometry and the floor build above have released their
				// memory by now. They are drawn under this job's token into the staged pack, and a
				// failure there only leaves the pack without tiles (its note).
				// context.Background: the job list has no context and an extraction cannot be cancelled today.
				ticked := 0
				tilesW := TileWeight(cfg.tileUpp)
				progress := func(frac float64) {
					if t := int(float64(tilesW) * frac); t > ticked {
						tickPart(t - ticked)
						ticked = t
					}
				}
				if packErr[i] == nil {
					ctx := withTileStages(context.Background(), func(stage string, frac float64, done, total int) {
						emitMap(MapEvent{Map: job.mapName, Kind: MapEventStep, Step: stage, Fraction: frac, Done: done, Total: total})
					})
					// The last section's first drawn block ends the job's growth (see writeMapTiles).
					ctx = withLastGrown(ctx, func() { doneGrowing(heavy) })
					if cfg.drawsTiles() {
						emitMap(MapEvent{Map: job.mapName, Kind: MapEventStep, Step: MapStepPlanning})
					}
					if note := extractMapTiles(ctx, cs2Dir, job.mapName, filepath.Join(outDir, job.mapName), cfg.tileUpp, progress); note != "" {
						packNotes[i] = append(packNotes[i], note)
					}
				}
				tickPart(tilesW - ticked)
			}
			// The job's end: a failed pack or geometry is the map's failure; the
			// tile note and the other findings are its note.
			if mapEv != nil {
				ev := MapEvent{Map: job.mapName, Kind: MapEventFinished}
				if e := packErr[i]; e != nil {
					ev.Err = e.Error()
				} else if e := geoErr[i]; e != nil {
					ev.Err = e.Error()
				}
				notes := append([]string{}, packNotes[i]...)
				if geoNote[i] != "" {
					notes = append(notes, geoNote[i])
				}
				ev.Note = strings.Join(notes, "; ")
				emitMap(ev)
			}
		}()
		progMu.Lock()
		done++
		if cfg.progress != nil {
			cfg.progress(done, len(jobs))
		}
		progMu.Unlock()
	})
	for i, job := range jobs {
		if !job.pack {
			continue
		}
		if err := packErr[i]; err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", job.mapName, err))
		} else {
			maps = append(maps, ExtractResult{
				Map:    job.mapName,
				Notes:  packNotes[i],
				Record: packRec[i],
			})
		}
	}
	if cfg.geometryDir != "" {
		failed := make(map[string]error, len(jobs))
		noted := make(map[string]string, len(jobs))
		for i, job := range jobs {
			if !job.geometry {
				continue
			}
			if geoErr[i] != nil {
				failed[job.mapName] = geoErr[i]
			}
			if geoNote[i] != "" {
				noted[job.mapName] = geoNote[i]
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
				if n := noted[m]; n != "" {
					geo.Notes = append(geo.Notes, n)
				}
			}
		}
	}
	if openErr != nil {
		return nil, geo, nil, openErr
	}
	if len(maps) == 0 && len(errs) > 0 {
		return nil, geo, errs, fmt.Errorf("couldn't read the map files in that CS2 folder (%d errors)", len(errs))
	}
	return maps, geo, errs, nil
}

// poolSize is the per-map worker count for the map-pack pass's pool —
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
// goroutines in flight — the pool ExtractMapPacksAndGeometry dispatches its map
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
// REAL ExtractMapPacksAndGeometry entry point, not a sleep). Set it before a run
// and restore it after the run returns (the pool has drained by then),
// so concurrent test goroutines never race on the variable.
var extractJobHook func(mapName string)

// HeavyKindMapDrawing is the kind of a map job's memory growth: the map's
// planning and drawing of radar tiles (budget.Heavy, measured per kind).
const HeavyKindMapDrawing = "map-drawing"

// drawsTiles reports whether the run draws the maps' tiles from their geometry (a drawn detail) rather
// than copying the game's radar image (TileDetailRadar).
func (c *extractConfig) drawsTiles() bool {
	return c.tileUpp > 0
}

// takeMapToken takes the work token of a map job and returns the heavy token of the job (nil when the
// job does not draw) and the func that gives the token back. A drawing job takes the heavy token: its
// memory growth is serialized (budget.Heavy). A radar job takes an ordinary token, like the other jobs,
// so the maps run side by side. A nil budget takes nothing.
func (c *extractConfig) takeMapToken(name string) (*budget.Heavy, func()) {
	if c.drawsTiles() {
		h := c.budget.AcquireHeavyNamed(HeavyKindMapDrawing, name)
		return h, h.Release
	}
	if c.budget == nil {
		return nil, func() {}
	}
	c.budget.Acquire()
	return nil, c.budget.Release
}

// doneGrowing is the ONE place a map job reports that its growth is done.
// The memory the job freed is returned to the OS first, so it shows as
// free to the next start check. A nil heavy (unbudgeted) reports nothing.
func doneGrowing(h *budget.Heavy) {
	if h == nil {
		return
	}
	debug.FreeOSMemory()
	h.DoneGrowing()
}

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

// overviewInPak reports whether the pak has a map's overview txt (the
// transform, anchors and floors of the map). The lookup is by map name.
func overviewInPak(v *vpk, mapName string) bool {
	if mapName == "" || strings.ContainsAny(mapName, "/\\") {
		return false
	}
	_, ok := v.entries[strings.ToLower(overviewPfx+mapName+".txt")]
	return ok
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

// extractOne reads one map's overview and writes its pack into outDir/<map>/
// (the loading slide and logo are written by the caller, the tiles after it).
// It returns the map's pack record (its manifest and zones, which the caller
// delivers to the store). The map frame is the overview's square (mapFrame),
// so no picture is decoded: Spectra does not read the game's radar images.
// cfg carries the per-run wiring (extractConfig).
func extractOne(v *vpk, mapName, outDir string, cfg *extractConfig) (PackRecord, error) {
	meta := packMeta{
		Radar: &packRadar{
			Width:  mapFrame,
			Height: mapFrame,
		},
		Source: packSource{
			Note: "extracted from local CS2 install (pak01_dir.vpk)",
		},
	}

	// The overview txt supplies the transform + icon anchors + the
	// verticalsections layers. It is required: a map without one has no
	// frame in the game's own coordinates, so it gets no pack.
	ov, err := readOverview(v, mapName)
	if err != nil {
		return PackRecord{}, fmt.Errorf("overview: %w", err)
	}
	if ov == nil {
		return PackRecord{}, fmt.Errorf("overview txt missing or unreadable")
	}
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
		meta.Layers = extractLayers(ov)
	}

	dir := filepath.Join(outDir, mapName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return PackRecord{}, err
	}
	// Zones are optional: a map whose entity lump cannot be read ships
	// without them, and the zone metrics show no data for it.
	zones, zerr := EntityPlaces(cfg.cs2Dir, mapName)
	if zerr != nil {
		fmt.Fprintf(os.Stderr, "mappack: %s: zones not read, pack ships without them: %v\n", mapName, zerr)
	} else if len(zones) == 0 {
		fmt.Fprintf(os.Stderr, "mappack: %s: entity lump read, no env_cs_place entities found\n", mapName)
	}
	if zerr == nil {
		// Zone hulls are part of the pack: a model that cannot be read fails
		// this map's pack (the per-map error the pack pass reports) rather
		// than shipping zones with empty hulls.
		hulls, herr := PlaceHulls(cfg.cs2Dir, mapName, zones)
		if herr != nil {
			return PackRecord{}, herr
		}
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
	return recordFromMeta(mapName, meta, time.Now())
}

// validSectionName reports whether a verticalsections name can be a pack
// layer id. The /api/mappack whitelist and the tile folder names are
// [a-z0-9_] only, so a name outside that set is skipped rather than written
// into a dead path.
func validSectionName(section string) bool {
	if section == "" || len(section) > 32 {
		return false
	}
	for _, c := range section {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// extractLayers turns the overview's verticalsections into meta.Layers
// (default first — parseOverview's sortSections order). Every section with a
// valid name is a layer; each one is a frame of mapFrame, and its tiles are
// drawn from the map's own VPK.
func extractLayers(ov *Overview) []packLayer {
	var layers []packLayer
	for _, sec := range ov.Sections {
		if !validSectionName(sec.Name) {
			continue
		}
		layers = append(layers, packLayer{
			ID:     sec.Name,
			Name:   sectionLabel(sec, ov.Sections),
			Width:  mapFrame,
			Height: mapFrame,
			ZMin:   sec.ZMin,
			ZMax:   sec.ZMax,
		})
	}
	return layers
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
