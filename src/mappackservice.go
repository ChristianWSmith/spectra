package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/store"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// Event name emitted while an extractor runs. Deliberately NOT
// spectra:job-progress: that payload keys a jobId in the Library's job
// store (services.js jobProgress map), and a colliding id there would
// corrupt it — asset extraction is not a library job.
const eventAssetProgress = "spectra:asset-progress"

// assetProgressMinInterval throttles asset-progress events to at most one
// per 100 ms — the same cadence as library.go's progressMinInterval. The
// closing call (done == total) is never throttled, so the bar always
// lands on the end instead of stalling short of it.
const assetProgressMinInterval = 100 * time.Millisecond

// The payload's family per extractor — all THREE families emit
// spectra:asset-progress through the one emitter below (map packs via
// MapPackService, icons via IconService, sounds via SoundService), so
// every step of a run renders a determinate bar.
const (
	assetFamilyMapPacks = "map-packs"
	assetFamilyIcons    = "icons"
	assetFamilySounds   = "sounds"
	assetFamilyWeapons  = "weapons"
	// assetFamilyPromote is not an extractor family: its one payload is the
	// announcement that the staged run is being applied (the frontend shows
	// "Finishing" for it). It carries no items.
	assetFamilyPromote = "promote"
)

// The stage within a family. "extract" is an extractor's item progress (its
// zero call, done 0, is the step's start announcement); "part" is map data's
// weighted sub-job stream (the parts of every map, see mappack's mapPart*
// shares) that moves the step's value; "promote" is the promote announcement.
const (
	assetStageExtract = "extract"
	assetStagePart    = "part"
	assetStagePromote = "promote"
)

// AssetProgressEvent is the payload of spectra:asset-progress: one
// extractor family's per-item progress. family is the consts above, stage
// the phase within it (assetStage*), done the items completed out of the
// run's total.
type AssetProgressEvent struct {
	Family string `json:"family"`
	Stage  string `json:"stage"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
}

// assetProgressFor returns the spectra:asset-progress callback for an
// extractor run on a service that holds an app handle — the production
// adapter over throttledStage (the throttled emitter every family
// shares). A nil app (services constructed without a handle, as the
// package tests do) means no emitter: a nil callback the extractor
// simply skips.
func assetProgressFor(app *application.App, family string) func(done, total int) {
	return assetProgressForStage(app, family, assetStageExtract)
}

// assetProgressForStage is assetProgressFor for one named stage of a family.
func assetProgressForStage(app *application.App, family, stage string) func(done, total int) {
	if app == nil {
		return nil
	}
	return throttledStage(assetProgressMinInterval, func(ev AssetProgressEvent) {
		app.Event.Emit(eventAssetProgress, ev)
	}, family, stage)
}

// throttledStage is the per-item throttled emitter for one named stage. The zero
// call (done 0) is the step's start announcement and is never dropped by the
// window: a family's first call in a run always emits, and a start is the
// only zero call a run makes.
func throttledStage(window time.Duration, emit func(AssetProgressEvent), family, stage string) func(done, total int) {
	if emit == nil {
		return nil
	}
	// mu guards last and the emit itself: the map-pack extraction's per-map pool
	// completes maps on several goroutines, so callbacks may arrive
	// concurrently. Serializing here keeps `last` race-free (clean
	// under -race) and guarantees one emission at a time — the callback
	// can never overlap itself, which is also what keeps the
	// concurrent-extraction probe's maxActive ≤ 1 honest.
	var mu sync.Mutex
	var last time.Time
	return func(done, total int) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if done > 0 && done < total && now.Sub(last) < window {
			return
		}
		last = now
		emit(AssetProgressEvent{
			Family: family,
			Stage:  stage,
			Done:   done,
			Total:  total,
		})
	}
}

// MapPackService is the frontend-facing radar map-pack surface: detect a
// local CS2 install, extract official radar images + transforms from the
// user's own pak01_dir.vpk into the app data dir, and report the signals
// the launch prompt keys on (which packs are already extracted, and
// whether one of them is stale). Valve IP never ships in releases —
// extraction runs locally on demand (frontend/public/maps/README.md
// acquisition posture).
type MapPackService struct {
	app *application.App
	kvs *kvstore.KVStoreService
	// st is the store the extracted pack rows and weapon data are read from
	// (the completeness gate). Main wires it in.
	st *store.Store
	// budget is the machine-wide work-token pool (internal/budget) each
	// per-map pool job draws ONE token from (mappack.WithBudget). Main
	// wires ONE shared budget in — hand-wired like every other service
	// dependency; nil (package tests) = unbudgeted no-op.
	budget *budget.Budget
	// skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag
	// (main.go). It is reported through GetMapPackStatus so the frontend can
	// hide the first-run prompt; it changes no data and no other field.
	skipFirstRunPrompt bool
	// onCS2Read, when set, runs after each CS2 data read (the floor scan
	// rescans against any new floor files). nil = nothing.
	onCS2Read func()
	// libraryMaps lists the map names the library has matches on (the map
	// list offers them, so a map a match needs can be turned on). nil = none.
	libraryMaps func() []string
	// zoneEmit is the spectra:zone-sets-changed emitter (see appEmit); main
	// wires it in like every other service dependency. nil (package tests,
	// the CLI) = no announcement, the same handle-less rule ZoneService has.
	zoneEmit func(name string, payload any)
	// run is the CS2 extraction run in progress (assetrun.go), nil when none
	// runs. runMu guards it: the getter reads it from the frontend's calls.
	runMu sync.Mutex
	run   *assetRun
	// extractSteps runs the staged extraction (runCS2Extraction); nil = the
	// real one. The test seam for a step that panics or returns early.
	extractSteps func(cs2Dir string, sel mapSelection, progress func(family, stage string, done, total int), b *budget.Budget, st *store.Store, swap sync.Locker, events func(mappack.MapEvent)) extractReport
	// swap is the compute lock analysis shares (main.go): the read holds it
	// around its promote and database update only. nil = no lock (tests).
	swap sync.Locker
	// exportBusy reports whether a video export runs (its window is open).
	// The export reads the map pack through the asset routes, so a read does
	// not start while one runs. nil = no export surface (tests).
	exportBusy func() bool
	// emitRun, when set, receives the run snapshots in place of the app's spectra:asset-run emitter (tests
	// observe the run events through it; nil = the app's emitter, or none without an app).
	emitRun func(assetRunSnapshot)
	// imports holds the import queue while a read runs (main.go wires
	// Importer.SetHold, WaitIdle and Wake). nil = no import queue (tests).
	imports importGate
	// renderCancels is the map cancel registry of the render run in progress (guarded by runMu), nil when no
	// render runs.
	renderCancels *mappack.MapCancels
}

// CancelRenderMap takes a map of the render run in progress out of it, when the map is still waiting for its
// turn to draw (the CS2 data dialog's cancel of a queued row). It reports whether the map was taken out: false
// when no render runs, the map is not in it, or it has started drawing.
func (s *MapPackService) CancelRenderMap(name string) bool {
	s.runMu.Lock()
	c := s.renderCancels
	s.runMu.Unlock()
	return c.Cancel(name)
}

// importGate is the part of the import queue a CS2 read needs: hold it while
// the read runs, wait for the jobs already running, and wake it when the run
// has ended.
type importGate interface {
	SetHold(hold func() bool)
	WaitIdle()
	Wake()
}

// errRunBusy is the outcome error of a second read started while one runs.
const errRunBusy = "Counter-Strike 2 data is already being read. Wait until it is done."

// errExportBusy is the outcome error of a read started while a video export
// runs: the export reads the map files the read is about to replace.
const errExportBusy = "A video export is running. Wait until it is done before you read Counter-Strike 2 data."

// beginRun makes a new run the run in progress, unless one already is or a
// video export runs. The check and the set are one step under runMu, so two
// reads cannot both win. The run claims first and checks the export second;
// the export registers its window first and checks the read second, so at
// least one of the two always sees the other. A refused start returns a nil
// run and the reason, and touches nothing: not the active run, its hold or its
// rows. The emitter is attached after the export check, so a refused start
// never shows a run.
func (s *MapPackService) beginRun(app *application.App) (*assetRun, string) {
	return s.beginRunKind(app, assetKindRead)
}

// beginRunKind starts a run of kind (assetKindRead, assetKindRender, assetKindImport or assetKindExport) and
// stamps it on every snapshot. A read has the step rows (icons, sounds, weapons, install) and its map rows.
// The other kinds are map-only runs: they carry map rows, or none, and no step rows (newAssetRunKind).
func (s *MapPackService) beginRunKind(app *application.App, kind string) (*assetRun, string) {
	s.runMu.Lock()
	if s.run != nil {
		s.runMu.Unlock()
		return nil, errRunBusy
	}
	r := newAssetRunKind(nil, kind != assetKindRead)
	r.kind = kind
	s.run = r
	s.runMu.Unlock()
	if s.exportBusy != nil && s.exportBusy() {
		s.runMu.Lock()
		if s.run == r {
			s.run = nil
		}
		s.runMu.Unlock()
		return nil, errExportBusy
	}
	emit := assetRunEmitter(app)
	if s.emitRun != nil {
		emit = s.emitRun
	}
	r.attach(emit)
	return r, ""
}

// endRun clears the run in progress and closes it. extractAll defers it, so
// the dialog unlocks however the run ends, a panic included.
func (s *MapPackService) endRun(r *assetRun) {
	s.runMu.Lock()
	s.run = nil
	s.runMu.Unlock()
	r.finish()
	if s.imports != nil {
		s.imports.SetHold(nil)
		s.imports.Wake()
	}
}

// AssetRun returns the extraction run in progress as a snapshot (the rows
// and the overall fraction), or nil when no run is going. A view opened
// mid-run reads it once and then follows spectra:asset-run.
func (s *MapPackService) AssetRun() *assetRunSnapshot {
	s.runMu.Lock()
	r := s.run
	s.runMu.Unlock()
	return r.snapshot()
}

// assetRunEmitter is the spectra:asset-run emitter: the snapshot as the
// event payload, nil (no emitter) without an app handle.
func assetRunEmitter(app *application.App) func(assetRunSnapshot) {
	if app == nil {
		return nil
	}
	return func(snap assetRunSnapshot) { app.Event.Emit(eventAssetRun, snap) }
}

// MapPackStatus reports what the frontend needs to decide whether to
// prompt: whether CS2 was found, where, which packs are already
// extracted, and whether an extracted pack is stale. The prompt gate
// reads presence (it opens whenever any asset family is missing — icons
// and sounds ride GetIconManifest / GetSoundManifest) AND staleness
// (StalePacks, computed from the same pack state the content notices
// read). Both answers are computed on every read, so there is
// deliberately no prompt-state field to store a decision in.
type MapPackStatus struct {
	Found  bool     `json:"found"`
	Path   string   `json:"path"`   // detected or manually chosen CS2 dir
	Manual bool     `json:"manual"` // path came from the folder picker
	Maps   []string `json:"maps"`   // extracted map names
	// Shapes is true when the map shapes (sight-line geometry) exist for
	// every supported map. "Map data" is complete only with both Maps and
	// Shapes present.
	Shapes bool `json:"shapes"`
	// Weapons is true when the weapons table (the weapon stats the analytics
	// read) holds the CS2 weapon data. It is written by the weapons step
	// of the extraction, so it gates the same required screen as the other kinds.
	Weapons bool `json:"weapons"`
	// Packs is true when every supported map has its complete map pack
	// (its map_packs row and its tiles). Icons and Sounds are true when the full
	// icon and sound tables are on disk. Each is the same predicate
	// assetgate.go uses for the one completeness answer.
	Packs  bool `json:"packs"`
	Icons  bool `json:"icons"`
	Sounds bool `json:"sounds"`
	// StalePacks is true when at least one map's pack was written by an OLDER
	// pack extractor (mappack.ExtractorVersion): the data is present —
	// Complete may well be true — but out of date, so the required setup
	// screen reopens for a re-read (stalePacks, over the same map state the
	// content notices read). Never stored: a read computes it.
	StalePacks bool `json:"stalePacks"`
	// Complete is the one answer the launch gate and Settings key on: every
	// family above is complete (assetsComplete). The frontend reads this
	// field and does not recompute completeness from the file listing.
	Complete bool `json:"complete"`
	// SkipFirstRunPrompt is true when the developer-only
	// -skip-first-run-prompt flag was given. The frontend hides the
	// first-run prompt for it; Complete and every other field stay honest.
	SkipFirstRunPrompt bool `json:"skipFirstRunPrompt"`
}

// GetMapPackStatus detects the CS2 install (manual path wins over
// auto-detect) and lists already-extracted packs. Detection failures are
// not errors — Found=false simply means the frontend shows the
// "Counter-Strike 2 not found" prompt variant instead. A failed read of the
// extracted-pack list is an error.
func (s *MapPackService) GetMapPackStatus() (MapPackStatus, error) {
	manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
	path := mappack.FindCS2(manual)
	maps, err := extractedMaps(s.st)
	if err != nil {
		return MapPackStatus{}, err
	}
	c := checkAssets(s.st)
	// Staleness is a per-read answer over the map state the content notices
	// read (stalePacks): the maps whose pack an extraction run refreshes.
	_, off := savedMapDeltas(s.kvs)
	return MapPackStatus{
		Found:              path != "",
		Path:               path,
		Manual:             manual != "" && path != "",
		Maps:               maps,
		Shapes:             c.Shapes,
		Weapons:            c.Weapons,
		Packs:              c.Packs,
		Icons:              c.Icons,
		Sounds:             c.Sounds,
		StalePacks:         len(stalePacks(s.st, off)) > 0 || len(c.StaleAssets) > 0,
		Complete:           c.complete(),
		SkipFirstRunPrompt: s.skipFirstRunPrompt,
	}, nil
}

// ExtractAllOutcome is returned by ExtractAll: the one in-app CS2 extraction
// (the same runCS2Extraction the CLI calls), one entry per step in run order.
type ExtractAllOutcome struct {
	CS2Dir string               `json:"cs2Dir"`
	Steps  []ExtractStepOutcome `json:"steps"`
	// Run is the run's final snapshot, taken after the run ended (every row
	// ended, Active false). Nil when the read was refused at the start. The
	// page settles its list from it when the call returns, so a lost event
	// cannot leave stale rows.
	Run *assetRunSnapshot `json:"run,omitempty"`
	// Status is the CS2 data's status after the run (GetMapPackStatus), taken in the same call so the
	// page moves to its finished view from this answer, with no second probe. Nil when it could not be read.
	Status *MapPackStatus `json:"status,omitempty"`
	// PromoteError is set when every step succeeded but the staged data could
	// not be applied; the previous data is kept.
	PromoteError string `json:"promoteError,omitempty"`
	// Error is set when the read did not start at all (another read is
	// running): no step ran and nothing was changed.
	Error string `json:"error,omitempty"`
	// DBError is set when the files were promoted but the database update failed:
	// the asset check reports the data incomplete until a run completes.
	DBError string `json:"dbError,omitempty"`
	// RulesChanged is set when the applied payload moved the published
	// analysis fingerprints (a changed equipment-price set): analyzed
	// matches read behind the new rules, and the frontend's extractAll
	// wrapper kicks exactly one background recompute for them. A
	// weapons-only change never sets it (it marks metrics behind; the run's
	// carried fingerprints may still publish — AimFacts reads the weapon
	// speeds — without this flag).
	RulesChanged bool `json:"rulesChanged"`
	// GeometryChanged is set when the run rewrote at least one map's
	// render and door geometry: those maps' published geometry hashes
	// moved, so their matches read behind, and the frontend's extractAll
	// wrapper kicks the SAME one background recompute the rulesChanged
	// flag does. A run with no geometry step (icons/sounds/weapons only,
	// a geometry step that wrote nothing, or a run that never promoted)
	// never sets it.
	GeometryChanged bool `json:"geometryChanged"`
}

// ExtractStepOutcome is one step of ExtractAll: its run-order name (the
// CLI's labels: "map packs", "render geometry", "icons", "sounds",
// "weapons"), what it wrote, and its errors (a non-empty Errors means the
// step did not fully succeed).
type ExtractStepOutcome struct {
	Name   string   `json:"name"`
	Count  int      `json:"count"`
	Items  []string `json:"items"`
	Errors []string `json:"errors"`
	Notes  []string `json:"notes,omitempty"`
	// Skipped marks a map step of a run with no maps selected (not a failure).
	Skipped bool `json:"skipped,omitempty"`
}

// ExtractAll runs the whole CS2 extraction in one call: the app's single
// entry point, the same steps and budget the CLI runs (runCS2Extraction).
// cs2Dir empty = auto-detect / manual pref. Per-item progress rides the
// shared spectra:asset-progress emitter, one throttled callback per family.
func (s *MapPackService) ExtractAll(cs2Dir string) ExtractAllOutcome {
	if cs2Dir == "" {
		manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
		cs2Dir = mappack.FindCS2(manual)
	}
	out := s.extractAll(cs2Dir, s.app)
	if s.kvs != nil {
		if st, err := s.GetMapPackStatus(); err == nil {
			out.Status = &st
		}
	}
	return out
}

// LowMemoryWarning answers whether a high-res render should ask first: a render is heavy work, and a
// render job would be held by free memory right now (the budget's own start rule, budget.MemoryShort).
// The dialog asks only when this is true, before the render starts. A read draws nothing and never asks.
func (s *MapPackService) LowMemoryWarning(cs2Dir string) bool {
	if cs2Dir == "" {
		manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
		cs2Dir = mappack.FindCS2(manual)
	}
	if cs2Dir == "" {
		return false // no install, no render to ask about
	}
	return s.budget.MemoryShort(budget.KindMapDrawing)
}

// holdImports starts the hold of a run: the import queue holds from here, so no new import,
// reprocess or re-run starts while the run goes, and the run waits for the jobs already running (the
// dialog says so while it waits; the time left starts after it). The caller ends the wait.
func (s *MapPackService) holdImports(run *assetRun) {
	if s.imports == nil {
		return
	}
	s.imports.SetHold(func() bool { return s.AssetRun() != nil })
	run.beginWait(assetWaitImports)
	s.imports.WaitIdle()
}

// extractAll is the testable core of ExtractAll: the caller has resolved
// cs2Dir; app (nil in tests = no emission) feeds the progress emitters.
func (s *MapPackService) extractAll(cs2Dir string, app *application.App) ExtractAllOutcome {
	// One emitter per (family, stage): each has its own throttle window.
	type key struct{ family, stage string }
	emit := map[key]func(done, total int){
		{assetFamilyMapPacks, assetStageExtract}: assetProgressFor(app, assetFamilyMapPacks),
		{assetFamilyMapPacks, assetStagePart}:    assetProgressForStage(app, assetFamilyMapPacks, assetStagePart),
		{assetFamilyIcons, assetStageExtract}:    assetProgressFor(app, assetFamilyIcons),
		{assetFamilySounds, assetStageExtract}:   assetProgressFor(app, assetFamilySounds),
		{assetFamilyWeapons, assetStageExtract}:  assetProgressFor(app, assetFamilyWeapons),
		{assetFamilyPromote, assetStagePromote}:  assetProgressForStage(app, assetFamilyPromote, assetStagePromote),
	}
	progress := func(family, stage string, done, total int) {
		if fn := emit[key{family, stage}]; fn != nil {
			fn(done, total)
		}
	}
	// The run state: the rows and the overall fraction, fed by the same family
	// payloads and the map events, emitted as spectra:asset-run and read by
	// AssetRun for a view opened mid-run.
	on, off := savedMapDeltas(s.kvs)
	// A read already running (or an export window open) refuses this one at
	// once: the active run, its hold and its rows stay as they are.
	run, refusal := s.beginRun(app)
	if run == nil {
		return ExtractAllOutcome{CS2Dir: cs2Dir, Error: refusal}
	}
	progressWithRun := func(family, stage string, done, total int) {
		run.family(family, stage, done, total)
		progress(family, stage, done, total)
	}
	var rep extractReport
	// The defer is armed straight after the run is set, so nothing between
	// the two can leave the run or the import hold up. It closes the run
	// however the read ends (a panic included), and the panic is passed on:
	// the frontend's ExtractAll call rejects and shows the error.
	func() {
		defer s.endRun(run)
		s.holdImports(run)
		run.endWait()
		sel := mapSelectionFor(cs2Dir, on, off)
		if steps := s.extractSteps; steps != nil {
			rep = steps(cs2Dir, sel, progressWithRun, s.budget, s.st, s.swap, run.mapEvent)
		} else {
			// The app's read is never cancelled (no cancel button): its context is Background.
			rep = runCS2ExtractionEnding(context.Background(), cs2Dir, sel, progressWithRun, s.budget, s.st, s.swap, run.mapEvent, run.stepEnded)
		}
		// The report settles the rows the progress payloads cannot: a step that
		// failed, a step that ran clean, and a failed install.
		stepByName := make(map[string]extractStep, len(rep.Steps))
		for _, st := range rep.Steps {
			stepByName[st.Name] = st
		}
		promoteErr := rep.PromoteError
		if promoteErr == "" {
			promoteErr = rep.DBError
		}
		run.settle(stepByName, promoteErr)
	}()
	if s.onCS2Read != nil {
		s.onCS2Read()
	}
	out := ExtractAllOutcome{CS2Dir: rep.CS2Dir, PromoteError: rep.PromoteError, DBError: rep.DBError, RulesChanged: rep.RulesChanged, GeometryChanged: rep.GeometryChanged, Run: run.finalSnapshot()}
	for _, st := range rep.Steps {
		out.Steps = append(out.Steps, ExtractStepOutcome(st))
	}
	// A run that applied its payload rewrote every map's extracted zone set
	// (store.ApplyExtraction, committed inside runCS2Extraction), so the frontend's
	// active-zone meta and read caches are now behind: announce the change — the run
	// is back from the transaction, so the emit is post-commit (the gate and its
	// failure cases are pinned by TestExtractionAnnouncesZoneSetsOnlyOnAnAppliedRun,
	// the wiring by TestFailedExtractionAnnouncesNothing).
	if zoneAnnounceAfterExtraction(rep) {
		announceZoneSetsChanged(s.zoneEmit)
	}
	return out
}

// zoneAnnounceAfterExtraction reports whether a FINISHED extraction run announces its
// zone rewrite: only a run that APPLIED its payload (no failed step, no promote error,
// no db error) — runCS2Extraction has already returned when this runs, so the
// announcement is post-commit. A run that failed a step or its promote wrote nothing,
// and a run whose apply failed rolled back: neither announces. A run with nothing to
// apply announces a change that did not happen, which costs the listeners one re-read
// and never a wrong value.
func zoneAnnounceAfterExtraction(rep extractReport) bool {
	return !rep.anyFailed() && rep.PromoteError == "" && rep.DBError == ""
}

// resolveCS2Dir is cs2Dir when given, else the saved install (the manual pref
// wins) or auto-detection: the same resolution ExtractAll uses.
func (s *MapPackService) resolveCS2Dir(cs2Dir string) string {
	if cs2Dir != "" {
		return cs2Dir
	}
	manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
	return mappack.FindCS2(manual)
}

// GetMapChoices probes the install (cs2Dir, or the saved one when empty) for
// the map list: the active-duty pool, every offered map, and what is selected
// now. It reads the install on every call (about a fifth of a second), so the
// list follows a changed install folder and a Valve pool change.
func (s *MapPackService) GetMapChoices(cs2Dir string) MapChoices {
	var known []string
	if s.libraryMaps != nil {
		known = s.libraryMaps()
	}
	return probeMapChoices(s.resolveCS2Dir(cs2Dir), known, s.kvs)
}

// TileDetail is the resolution of the next render (a key of the export resolutions: sd, hd, fhd, qhd, uhd4k),
// the stored choice read with mapTileDetailPref. Unset, unknown and "radar" read as fhd.
func (s *MapPackService) TileDetail() string {
	return mapTileDetailPref(s.kvs)
}

// SetTileDetail stores the resolution of the next render. It starts no work and deletes no render.
// An unknown key is stored as the default.
func (s *MapPackService) SetTileDetail(key string) error {
	return s.kvs.Set(prefsMapTileDetailKey, mappack.NormalizeTileDetail(key))
}

// HighResRadar reports whether the app shows a map's high-res render when one is there (the setting
// "use high-res radar when available"). Unset is on.
func (s *MapPackService) HighResRadar() bool {
	return highResRadarPref(s.kvs)
}

// SetHighResRadar stores the setting "use high-res radar when available". It deletes nothing and starts
// no work: the app picks the radar or the render when a map's tiles are asked for.
func (s *MapPackService) SetHighResRadar(on bool) error {
	return s.kvs.Set(prefsHighResRadarKey, on)
}

// SetMapsSelected records whether each named map is selected for future reads.
// It saves at once and changes no data: the next read (ExtractAll or the CLI)
// applies it. Turning a map off keeps its extracted data.
func (s *MapPackService) SetMapsSelected(cs2Dir string, names []string, selected bool) error {
	return setMapsSelected(s.resolveCS2Dir(cs2Dir), names, selected, s.kvs)
}

// SetCS2Dir validates a manually chosen CS2 folder (path) and persists
// it for future detection (prefsMapPackCS2PathKey). It is the second
// half of ChooseCS2Dir: the picker opens the dialog, the caller persists
// the choice. An empty path is a no-op (picker cancel).
func (s *MapPackService) SetCS2Dir(path string) error {
	if path == "" {
		return nil
	}
	if err := mappack.ValidateInstall(path); err != nil {
		return err
	}
	return s.kvs.Set(prefsMapPackCS2PathKey, path)
}

// ChooseCS2Dir opens the native folder picker for non-Steam or custom
// installs; an empty string means cancel. The choice is validated and
// persisted via SetCS2Dir by the caller. The picker itself
// lives in dialogs.go (chooseDirectory — one implementation for every
// folder the user picks).
func (s *MapPackService) ChooseCS2Dir() string {
	dir, err := chooseDirectory(s.app, "Choose your Counter-Strike 2 folder")
	if err != nil || dir == "" {
		return ""
	}
	return dir
}

// extractedMaps lists the maps that have an extracted pack row, sorted by name.
// A failed read is an error: an empty list would read as "no packs extracted".
func extractedMaps(st *store.Store) ([]string, error) {
	if st == nil {
		return nil, nil
	}
	names, err := st.MapPackNames()
	if err != nil {
		return nil, fmt.Errorf("couldn't read the extracted maps: %w", err)
	}
	return names, nil
}
