package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The CS2 extraction is ONE code path: the in-app services (MapPackService,
// IconService, SoundService) and the headless CLI (cli_extract.go) both call
// the step functions below. runCS2Extraction runs them all in order; each
// in-app family runs its own step(s). No caller keeps its own step logic.

// Step names, in run order (cs2ExtractOrder). They are also the labels the
// CLI prints.
const (
	stepNameMapPacks = "map packs"
	stepNameRender   = "render geometry"
	stepNameIcons    = "icons"
	stepNameSounds   = "sounds"
	stepNameWeapons  = "weapons"
)

// cs2ExtractOrder is the order runCS2Extraction runs the steps in.
var cs2ExtractOrder = []string{
	stepNameMapPacks,
	stepNameRender,
	stepNameIcons,
	stepNameSounds,
	stepNameWeapons,
}

// cs2NotFound is the error every step reports when no CS2 install was
// resolved. A missing install is a reported failure, never a silent skip.
const cs2NotFound = "Counter-Strike 2 not found"

// extractStep is the outcome of one step. Count is what the step wrote
// (maps, models, icons, sounds, weapons); Items names them where that is
// useful (map names, icon names, sound names). Errors holds the per-item
// and fatal problems; a non-empty Errors means the step did not fully succeed.
type extractStep struct {
	Name   string   `json:"name"`
	Count  int      `json:"count"`
	Items  []string `json:"items"`
	Errors []string `json:"errors"`
	// Notes are non-failing findings: a pool-only map that could not be
	// extracted, or an Active Duty map the install does not have (skipped).
	Notes []string `json:"notes,omitempty"`
	// Skipped marks a step that had nothing to do by choice, not by failure: the
	// map steps of a run with no maps selected. It is never set with Errors.
	Skipped bool `json:"skipped,omitempty"`
}

// extractReport is the outcome of runCS2Extraction, one entry per step in
// cs2ExtractOrder.
type extractReport struct {
	CS2Dir string
	Steps  []extractStep
	// PromoteError is set when every step succeeded but promoting the staged
	// run into the live data root failed (the live data is rolled back to the
	// previous good state, see stagingRun.promote). Nothing was written to the
	// database in that case.
	PromoteError string
	// DBError is set when the run was promoted but its database payload could
	// not be applied. The new files are in place and the database still holds
	// the previous rows: the run is recorded as pending (store.MarkExtractionPending)
	// and the asset check reports the data incomplete until a run applies.
	DBError string
	// RulesChanged is set when the applied payload MOVED the published
	// analysis fingerprints (a changed equipment-price set): analyzed
	// matches now read behind the new rules, and the frontend's extractAll
	// wrapper kicks exactly one background recompute for them. A
	// weapons-only change never sets it — it marks metrics behind without
	// publishing anything (see store.ApplyExtraction), and a failed apply
	// reports false.
	RulesChanged bool
	// GeometryChanged is set when the run rewrote at least one map's
	// render and door geometry (the geometry step wrote maps and the run
	// promoted): the published map geometry hashes moved
	// (publishGeometryHashes), so those maps' matches now read behind and
	// the frontend's extractAll wrapper kicks the same one background
	// recompute for them. An icons/sounds/weapons-only run, a geometry
	// step that wrote nothing, and a run that never promoted all report
	// false.
	GeometryChanged bool
	// Cancelled is set when the run's context was cancelled before the promote: nothing was promoted, the live
	// files and the database are as they were, and the staging root is removed. The steps may carry the cancel as
	// step errors; a caller reports Cancelled first.
	Cancelled bool
}

// anyFailed reports whether any step has errors. A run with any failed step
// is not promoted.
func (r extractReport) anyFailed() bool {
	for _, s := range r.Steps {
		if len(s.Errors) > 0 {
			return true
		}
	}
	return false
}

// Failed reports whether the named step has any errors. An unknown name is
// not failed.
func (r extractReport) Failed(name string) bool {
	for _, s := range r.Steps {
		if s.Name == name {
			return len(s.Errors) > 0
		}
	}
	return false
}

// runCS2Extraction runs every CS2 extraction step (ctx: see runCS2ExtractionEnding) in cs2ExtractOrder against
// the install at cs2Dir and reports each one. cs2Dir must already be resolved
// by the caller (FindCS2 or the saved path); an empty cs2Dir is not detected
// here, every step reports cs2NotFound and nothing is written. progress, when
// non-nil, receives (family, stage, done, total) from every step that emits
// progress: map packs (extract and geometry stages), icons, sounds, weapons,
// and the promote announcement. b is the shared work-token budget; nil runs
// unbudgeted (the CLI passes nil). st is the store the run's database payload
// is applied to; nil is allowed only when the run delivers no database data.
//
// The run is staged (staging.go): every step writes files into a staging root
// and collects its database payload (extractBatch) without writing it. The
// live files are replaced only when every step succeeded; then the payload is
// applied to the database in one transaction. A run with any failed step, or
// a failed promote, writes nothing to the database and leaves the previous
// data untouched.
func runCS2Extraction(ctx context.Context, cs2Dir string, sel mapSelection, progress func(family, stage string, done, total int), b *budget.Budget, st *store.Store, swap sync.Locker, events func(mappack.MapEvent), opts ...mappack.ExtractOption) extractReport {
	return runCS2ExtractionEnding(ctx, cs2Dir, sel, progress, b, st, swap, events, nil, opts...)
}

// runCS2ExtractionEnding is runCS2Extraction with ended: called with each icons, sounds and weapons step
// as that step returns (its error in Errors), so the run's row ends at the moment the step really ends.
//
// ctx is the run's cancel signal. A cancel is honoured only before the promote: the steps stop at their next
// check (a token wait gives up, a map not yet started is not started), and when ctx is done at the point the
// commit would begin, the run promotes nothing, writes nothing to the database and reports Cancelled. A cancel
// that arrives once commitStagedRun has started is not honoured: the commit runs to its end. The app passes a
// context that is never cancelled.
func runCS2ExtractionEnding(ctx context.Context, cs2Dir string, sel mapSelection, progress func(family, stage string, done, total int), b *budget.Budget, st *store.Store, swap sync.Locker, events func(mappack.MapEvent), ended func(extractStep), opts ...mappack.ExtractOption) extractReport {
	defer tuneExtractionGC()()
	stepEnded := func(s extractStep) {
		if ended != nil {
			ended(s)
		}
	}
	sink := func(family, stage string) func(done, total int) {
		if progress == nil {
			return nil
		}
		return func(done, total int) { progress(family, stage, done, total) }
	}
	rep := extractReport{CS2Dir: cs2Dir}
	run, err := beginStagingRun()
	if err != nil {
		for _, name := range cs2ExtractOrder {
			rep.Steps = append(rep.Steps, extractStep{Name: name, Errors: []string{err.Error()}})
		}
		return rep
	}
	defer run.end()
	batch := &extractBatch{assetVersion: mappack.ExtractorVersion}
	opts = append(opts, mappack.WithContext(ctx))
	// Each map's geometry hash is taken in its own job, right after its geometry is written (the
	// map's Finished event, inside the job's token), from the staged files the promote will move
	// live. The promote then publishes these; the hashing is not left to the end of the read.
	hashes := newGeometryHashes()
	events = withGeometryHashes(hashes, run.staged.Render, events)
	packs, render := stepMapPacks(cs2Dir, run.staged, sel, rememberedMaps(data.MapsDir(), data.RenderGeometryDir()),
		sink(assetFamilyMapPacks, assetStageExtract), sink(assetFamilyMapPacks, assetStagePart), b, batch, events, opts...)
	rep.Steps = append(rep.Steps, packs, render)
	icons := stepIcons(cs2Dir, run.staged.Icons, sink(assetFamilyIcons, assetStageExtract), mappack.WithBudget(b), mappack.WithContext(ctx))
	stepEnded(icons)
	rep.Steps = append(rep.Steps, icons)
	sounds := stepSounds(cs2Dir, run.staged.Sounds, sink(assetFamilySounds, assetStageExtract), mappack.WithBudget(b), mappack.WithContext(ctx))
	stepEnded(sounds)
	rep.Steps = append(rep.Steps, sounds)
	weapons := stepWeapons(ctx, cs2Dir, sink(assetFamilyWeapons, assetStageExtract), b, batch)
	stepEnded(weapons)
	rep.Steps = append(rep.Steps, weapons)
	// The last point a cancel is honoured: nothing is promoted and the database is not touched.
	// run.end removes the staging root.
	if ctx.Err() != nil {
		rep.Cancelled = true
		return rep
	}
	if rep.anyFailed() {
		return rep
	}
	c := commitStagedRun(run, batch, render.Items, hashes, st, swap, sink(assetFamilyPromote, assetStagePromote), nil)
	rep.PromoteError, rep.DBError = prefixed("extract: ", c.PromoteError), prefixed("extract: ", c.DBError)
	rep.RulesChanged, rep.GeometryChanged = c.RulesChanged, c.GeometryChanged
	return rep
}

// commitOutcome is what commitStagedRun reports: the same fields the extraction report carries.
type commitOutcome struct {
	PromoteError    string
	DBError         string
	RulesChanged    bool
	GeometryChanged bool
}

// commitStagedRun is the one tail every staged write runs: the read (runCS2Extraction) and the CS2 data
// import (importCS2Data). It announces the promote, then under swap (the compute lock) promotes the run's
// units, runs afterPromote (the import's high-res renders; nil for a read), republishes the geometry hash of
// every map in geometryMaps, and applies the database payload. hashes holds the hashes taken from the
// staged files as each map was written (the read); a map without one is hashed from the live files here
// (the import). A failed promote writes nothing to the database and reports PromoteError. A failed
// afterPromote or database apply is recorded as the pending run, so the asset check reports the data
// incomplete until a run completes. announce, when non-nil, gets the install's stages (see promoteStages):
// (0, promoteStages) before the promote and (promoteStages, promoteStages) after the database apply (not
// after a failed promote), so the install row moves with its real work.
func commitStagedRun(run *stagingRun, batch *extractBatch, geometryMaps []string, hashes *geometryHashes, st *store.Store, swap sync.Locker, announce func(done, total int), afterPromote func() error) commitOutcome {
	var out commitOutcome
	// The promote announcement: the run is now applying the staged data (and
	// its cleanup follows in run.end), which the frontend shows as "Finishing".
	if announce != nil {
		announce(0, promoteStages)
	}
	// The swap (promote, the geometry hash republish and the database update)
	// runs under swap, the compute lock analysis shares, so no analysis pass
	// reads the files or the rows half-replaced. Lock order: this holds no
	// work token, and nothing under the lock takes one, so it cannot cycle
	// with an import (a token before the compute lock, see internal/budget).
	// The lock is released on every path out of the swap.
	unlockSwap := lockSwap(swap)
	defer unlockSwap() // idempotent: a panic in the swap still releases it
	if err := promoteStaged(run); err != nil {
		unlockSwap()
		out.PromoteError = fmt.Sprintf("could not apply the new data (previous data kept): %v", err)
		return out
	}
	if announce != nil {
		announce(promoteStageSwapped, promoteStages)
	}
	// The files are live: republish the geometry content hash of every map this
	// run rewrote, so the freshness predicates that compare an EncounterBuild stamp
	// with map_geometry_hashes see the new geometry at once (see publishGeometryHashes).
	// Logged, never fatal: the export itself succeeded, and the next analysis run
	// republishes the hash anyway (encbuild.mapHashOf).
	out.GeometryChanged = len(geometryMaps) > 0
	if afterPromote != nil {
		if err := afterPromote(); err != nil {
			unlockSwap()
			out.DBError = fmt.Sprintf("the new files are in place but the renders were not all updated; the asset check reports the data incomplete until a run completes: %v", err)
			if st != nil {
				if merr := st.MarkExtractionPending(err.Error()); merr != nil {
					out.DBError += fmt.Sprintf(" (could not record the pending run: %v)", merr)
				}
			}
			return out
		}
	}
	if st != nil && len(geometryMaps) > 0 {
		if err := publishGeometryHashes(st, data.RenderGeometryDir(), geometryMaps, hashes); err != nil {
			log.Printf("extract: republishing the map geometry hashes: %v", err)
		}
	}
	if announce != nil {
		announce(promoteStageHashed, promoteStages)
	}
	// The database payload follows in one transaction; on
	// failure the run is recorded as pending so the asset check reports it.
	// The transaction's answer carries the fingerprints-moved flag (rulesChanged).
	//
	// File side-effect audit (write-back plan §4.7, case 2's shape — file
	// state first, then the acknowledged write): promote swapped the live
	// files in BEFORE this write, exactly as the import writes its sidecar
	// before SaveExtracted, so the file actions never wait on a commit and
	// no fence is taken. What settles a crash in between is this write's
	// durability (Durable, §4.5 — the journal replays it); a write that
	// fails in-process is reported instead (the pending run is recorded
	// above), and publishGeometryHashes reads the promoted files the same
	// file-first way before republishing their hashes.
	rulesChanged, err := applyExtraction(st, batch)
	unlockSwap()
	if announce != nil {
		announce(promoteStageRecorded, promoteStages)
	}
	if err != nil {
		out.DBError = fmt.Sprintf("the new files are in place but the database was not updated; the asset check reports the data incomplete until a run completes: %v", err)
		if st != nil {
			if merr := st.MarkExtractionPending(err.Error()); merr != nil {
				out.DBError += fmt.Sprintf(" (could not record the pending run: %v)", merr)
			}
		}
	} else {
		out.RulesChanged = rulesChanged
	}
	// The closing payload is the frontend's "live data changed, re-read status"
	// signal. It follows the database apply, so a status probe made on it sees
	// the new data (or the pending run after a failed apply).
	if announce != nil {
		announce(promoteStages, promoteStages)
	}
	return out
}

// The install's stages (the promote family's progress): the carry-over and swap of the staged files, the
// geometry hashes, and the database payload, then the close. The stage count is the row's total.
const (
	promoteStages        = 4
	promoteStageSwapped  = 1
	promoteStageHashed   = 2
	promoteStageRecorded = 3
)

// geometryHashes holds the content hash of each map's render geometry, taken from the staged files
// in the map's own job (withGeometryHashes). A map absent from it is hashed from the live files at publish.
type geometryHashes struct {
	mu sync.Mutex
	m  map[string]string
}

func newGeometryHashes() *geometryHashes {
	return &geometryHashes{m: map[string]string{}}
}

// get returns the staged hash of a map, when one was taken. A nil set has none.
func (g *geometryHashes) get(name string) (string, bool) {
	if g == nil {
		return "", false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	h, ok := g.m[name]
	return h, ok
}

// withGeometryHashes wraps a map-event callback: a map whose job finished without error gets its staged
// geometry hash taken right there (the map's own job, under its token). A map that wrote no geometry has
// no staged files to hash, and its failure is not an error here: the publish hashes it live if it needs it.
func withGeometryHashes(g *geometryHashes, renderDir string, events func(mappack.MapEvent)) func(mappack.MapEvent) {
	return func(ev mappack.MapEvent) {
		if events != nil {
			events(ev)
		}
		if ev.Kind != mappack.MapEventFinished || ev.Err != "" {
			return
		}
		h, err := encounter.GeometryContentHash(renderDir, ev.Map)
		if err != nil {
			return
		}
		g.mu.Lock()
		g.m[ev.Map] = h
		g.mu.Unlock()
	}
}

// prefixed returns s with prefix in front, or "" for "" (a report field that is unset stays unset).
func prefixed(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

// lockSwap takes swap for the swap and returns its release. A nil swap (the
// CLI, tests) takes nothing.
func lockSwap(swap sync.Locker) func() {
	if swap == nil {
		return func() {}
	}
	swap.Lock()
	return sync.OnceFunc(swap.Unlock)
}

// promoteStaged applies every unit of the run to the live data root: the
// remembered maps are carried over first, then each unit is swapped in
// (stagingRun.promote). A failed promote leaves the live data as it was.
func promoteStaged(run *stagingRun) error {
	// Remembered maps and their render geometry survive a run that no longer
	// lists them: their live entries are carried into the staged units first.
	if err := run.carryOver(unitMaps, unitRender); err != nil {
		return err
	}
	return run.promote(allUnits...)
}

// publishGeometryHashes republishes the content hash of each named map's
// render and door geometry (store.PublishMapGeometryHash — the row
// stampCurrentSQL joins an EncounterBuild stamp against) after an export has
// written the files. A re-export rewrites <map>.render and <map>.doors, and
// without this publish nothing moves the hash: the only other writer is
// encbuild.mapHashOf, which runs DURING an analysis pass, so the map's
// matches would keep reading fresh on windows built from the old geometry.
// One content hash per map (encounter.GeometryContentHash reads the two
// files), and a map whose files did not change publishes the same value
// again — a no-op upsert. A map that cannot be hashed is reported and the
// rest are still published.
func publishGeometryHashes(st *store.Store, renderDir string, maps []string, staged *geometryHashes) error {
	var errs []error
	for _, name := range maps {
		h, ok := staged.get(name)
		if !ok {
			var err error
			h, err = encounter.GeometryContentHash(renderDir, name)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
		}
		if err := st.PublishMapGeometryHash(name, h); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

func notFoundStep(name string) extractStep {
	return extractStep{Name: name, Errors: []string{cs2NotFound}}
}

// mapSelection is the map set of one extraction run. Pool is the install's
// active-duty pool (nil when it could not be read); a failed Pool map is a
// failed run. Selected is what the run extracts (mappack.SelectMaps).
type mapSelection struct {
	Pool     []string
	Selected []string
}

// stepMapPacks extracts the radar map packs into d.Maps and, in the same run,
// each selected map's render geometry (.render) into d.Render, which runs
// inside that map's job under its budget token (mappack.WithRenderGeometry).
// progress is the map-packs stage: one stream per completed map. part is its
// sub-job stream, weighted and ticked once per finished part of each map.
// Each extracted map's record is collected into batch (applied to the database
// only after promote). It returns the two report rows: map packs, then render
// geometry (the geometry row's Errors are the per-map geometry failures).
func stepMapPacks(cs2Dir string, d extractDirs, sel mapSelection, remembered []string, progress, part func(done, total int), b *budget.Budget, batch *extractBatch, events func(mappack.MapEvent), opts ...mappack.ExtractOption) (packs, render extractStep) {
	if cs2Dir == "" {
		return notFoundStep(stepNameMapPacks), notFoundStep(stepNameRender)
	}
	options := append([]mappack.ExtractOption{
		mappack.WithProgress(progress),
		mappack.WithPartProgress(part),
		mappack.WithBudget(b),
		mappack.WithRenderGeometry(d.Render),
		mappack.WithRememberedMaps(remembered),
		mappack.WithMapSet(sel.Selected),
		mappack.WithMapEvents(events),
	}, opts...)
	maps, geo, errs, err := extractMapPacks(cs2Dir, d.Maps, options...)
	var notes []string
	dropPartialPoolOutput(d, append(append([]string{}, errs...), geo.Errors...), sel.Pool)
	if err != nil {
		errs = append(errs, err.Error())
	} else {
		var skipped []string
		errs, notes = splitPoolFailures(errs, sel.Pool, remembered)
		var missing []string
		missing, skipped = missingPackErrors(maps, errs, geo.Skipped, sel)
		errs = append(errs, missing...)
		notes = append(notes, skipped...)
		// An empty selection is a valid run: it extracts no maps and says nothing
		// about them. A non-empty selection that yields nothing is a failure.
		if len(sel.Selected) > 0 && len(maps) == 0 && len(geo.Maps) == 0 && len(errs) == 0 {
			errs = append(errs, "none of the selected maps could be read from the CS2 install")
		}
	}
	packs = extractStep{Name: stepNameMapPacks, Count: len(maps), Errors: errs, Notes: notes}
	for _, m := range maps {
		packs.Items = append(packs.Items, m.Map)
		// The pack pass's own non-failing findings (the tile background).
		packs.Notes = append(packs.Notes, m.Notes...)
		if skipped := m.Record.Skipped; skipped > 0 {
			packs.Notes = append(packs.Notes, fmt.Sprintf("%s: %d zone(s) without an outline skipped", m.Map, skipped))
		}
		// The record is saved to the database after promote (applyExtraction), with
		// the rest of the run's payload.
		batch.packs = append(batch.packs, m.Record)
	}
	geoErrs, geoNotes := splitPoolFailures(geo.Errors, sel.Pool, remembered)
	geoNotes = append(geoNotes, geo.Notes...)
	render = extractStep{Name: stepNameRender, Count: len(geo.Maps), Items: geo.Maps, Errors: geoErrs, Notes: geoNotes}
	// A remembered map this run did not re-extract keeps its previous files
	// (carried over at promote); say so, so the user can see it.
	fresh := map[string]bool{}
	for _, m := range packs.Items {
		fresh[m] = true
	}
	for _, m := range geo.Maps {
		fresh[m] = true
	}
	for _, m := range remembered {
		if !fresh[m] {
			packs.Notes = append(packs.Notes, fmt.Sprintf("%s: not re-extracted from the install; previous data kept", m))
		}
	}
	// No maps selected is a choice, not a gap: both map steps are skipped, so the
	// run's other steps (icons, sounds, weapons) decide its outcome.
	if len(sel.Selected) == 0 && len(packs.Errors) == 0 && len(render.Errors) == 0 {
		packs.Skipped, render.Skipped = true, true
	}
	return packs, render
}

// rememberedMaps lists the maps the user already has in the live data: a map
// dir under mapsDir with any file in it, or a <map>.render under renderDir.
// Partial data counts (radar without geometry, and so on). It is read before
// the run stages anything, so it describes what the user has now.
func rememberedMaps(mapsDir, renderDir string) []string {
	set := map[string]bool{}
	if entries, err := os.ReadDir(mapsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && mappack.IsMapName(e.Name()) {
				if files, err := os.ReadDir(filepath.Join(mapsDir, e.Name())); err == nil && len(files) > 0 {
					set[e.Name()] = true
				}
			}
		}
	}
	if entries, err := os.ReadDir(renderDir); err == nil {
		for _, e := range entries {
			if name, ok := mapGroupKey(unitRender)(e.Name()); ok && !e.IsDir() {
				set[name] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// splitPoolFailures separates per-map failures into errors and notes. An
// Active Duty map (in pool) that fails is an error: the run is not applied.
// Any other map's failure is a note: a remembered map keeps its previous files
// ("re-extract failed; previous data kept"), a map the user turned on and that
// failed is "not extracted; the other maps are unaffected". Fatal errors that
// name no map stay errors. A nil pool (unreadable install pool) makes every
// failed map a note, because none is known to be Active Duty.
func splitPoolFailures(errs []string, pool []string, remembered []string) (failed, notes []string) {
	kept := map[string]bool{}
	for _, m := range remembered {
		kept[m] = true
	}
	activeDuty := nameSet(pool)
	for _, e := range errs {
		name, detail, ok := strings.Cut(e, ": ")
		switch {
		case ok && mappack.IsMapName(name) && activeDuty[name]:
			failed = append(failed, e)
		case ok && mappack.IsMapName(name) && kept[name]:
			notes = append(notes, fmt.Sprintf("%s (re-extract failed; previous data kept): %s", name, detail))
		case ok && mappack.IsMapName(name):
			notes = append(notes, fmt.Sprintf("%s (not extracted; the other maps are unaffected): %s", name, detail))
		default:
			failed = append(failed, e)
		}
	}
	return failed, notes
}

// dropPartialPoolOutput removes the staged output of every map that failed in
// this run and is not Active Duty, its pack directory and its render file
// together, so the staged run holds either the whole new map or nothing for
// it. A remembered map then carries its previous pack and geometry as a pair,
// never a mix. Active Duty failures stop the run, so their output is moot.
//
// File side-effect audit (write-back plan §4.7): no store write happens in
// this call — the removals are staged-output cleanup before promote, and
// the run's database payload is applied only afterwards (applyExtraction,
// extractdb.go), so there is no DB/file pairing to fence here.
func dropPartialPoolOutput(d extractDirs, errs []string, pool []string) {
	activeDuty := nameSet(pool)
	for _, e := range errs {
		name, _, ok := strings.Cut(e, ": ")
		if !ok || activeDuty[name] || !mappack.IsMapName(name) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(d.Maps, name))
		key := mapGroupKey(unitRender)
		if entries, err := os.ReadDir(d.Render); err == nil {
			for _, e := range entries {
				if k, ok := key(e.Name()); ok && k == name {
					_ = os.Remove(filepath.Join(d.Render, e.Name()))
				}
			}
		}
	}
}

// extractMapPacks is the map-pack entry the step calls. A variable so a test
// can hand the step an install with a selected map's radar pack missing,
// which needs no real VPK fixture.
var extractMapPacks = mappack.ExtractMapPacksAndGeometry

// missingPackErrors reports every selected map that has no pack in the install
// and was neither written nor already reported as a failure. A map gets a pack
// when its overview is in the pak and its map VPK is in the install, so the
// error says the overview is missing. An Active Duty map with no pack is an
// error. A map the install does not have (no map VPK: skipped) is a note, and
// so is a selected non-pool map with no pack.
func missingPackErrors(maps []mappack.ExtractResult, errs []string, skipped []string, sel mapSelection) (missing, skippedNotes []string) {
	have := make(map[string]bool, len(maps)+len(errs))
	for _, m := range maps {
		have[m.Map] = true
	}
	for _, e := range errs {
		if name, _, ok := strings.Cut(e, ": "); ok {
			have[name] = true
		}
	}
	skip := make(map[string]bool, len(skipped))
	for _, m := range skipped {
		skip[m] = true
	}
	activeDuty := nameSet(sel.Pool)
	for _, m := range sel.Selected {
		switch {
		case have[m]:
		case skip[m]:
			skippedNotes = append(skippedNotes, fmt.Sprintf("%s: not in the CS2 install (skipped)", m))
		case activeDuty[m]:
			missing = append(missing, fmt.Sprintf("%s: no map overview in the CS2 install", m))
		default:
			skippedNotes = append(skippedNotes, fmt.Sprintf("%s: no map overview in the CS2 install (not extracted)", m))
		}
	}
	return missing, skippedNotes
}

// extractIcons and extractSounds are the install reads the icon and sound steps call. Variables
// so a test can hand a step a fixed result without a real install.
var (
	extractIcons  = mappack.ExtractIcons
	extractSounds = mappack.ExtractSounds
)

// stepIcons extracts the equipment and death-notice icons into outDir (map
// logos are pack content — stepMapPacks). opts carry the
// budget (and any test seam); progress is forwarded to mappack.WithProgress.
func stepIcons(cs2Dir, outDir string, progress func(done, total int), opts ...mappack.ExtractOption) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameIcons)
	}
	names, errs, err := extractIcons(cs2Dir, outDir,
		append([]mappack.ExtractOption{mappack.WithProgress(progress)}, opts...)...)
	if err != nil {
		errs = append([]string{err.Error()}, errs...)
	}
	return extractStep{Name: stepNameIcons, Count: len(names), Items: names, Errors: errs}
}

// stepSounds extracts the weapon and utility sounds into outDir.
func stepSounds(cs2Dir, outDir string, progress func(done, total int), opts ...mappack.ExtractOption) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameSounds)
	}
	names, errs, err := extractSounds(cs2Dir, outDir,
		append([]mappack.ExtractOption{mappack.WithProgress(progress)}, opts...)...)
	if err != nil {
		errs = append([]string{err.Error()}, errs...)
	}
	return extractStep{Name: stepNameSounds, Count: len(names), Items: names, Errors: errs}
}

// extractWeaponData is the weapon read the step calls. A variable so a test can
// hand the step a payload without a real install.
var extractWeaponData = mappack.ExtractWeaponData

// stepWeapons reads the CS2 weapon data (the weapon stats and the equipment
// prices) from the CS2 install into batch; the database write happens after
// promote. It takes the shared "weapons" budget token like icons and sounds do.
// The step is one unit: progress announces it with (0, 1) before the read and
// closes it with (1, 1) once the data is read. A failed step reports no closing
// call and leaves batch without weapon data.
func stepWeapons(ctx context.Context, cs2Dir string, progress func(done, total int), b *budget.Budget, batch *extractBatch) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameWeapons)
	}
	if progress != nil {
		progress(0, 1)
	}
	wd, err := extractWeaponData(cs2Dir, mappack.WithBudget(b), mappack.WithContext(ctx))
	if err != nil {
		return extractStep{Name: stepNameWeapons, Errors: []string{err.Error()}}
	}
	batch.weapons = &wd
	if progress != nil {
		progress(1, 1)
	}
	return extractStep{Name: stepNameWeapons, Count: len(wd.Stats), Notes: wd.Notes}
}
