package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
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
	// extracted, or a built-in map the install does not have (skipped).
	Notes []string `json:"notes,omitempty"`
}

// extractReport is the outcome of runCS2Extraction, one entry per step in
// cs2ExtractOrder.
type extractReport struct {
	CS2Dir string
	Steps  []extractStep
	// PromoteError is set when every step succeeded but promoting the staged
	// run into the live data root failed (the live data is rolled back to the
	// previous good state, see stagingRun.promote).
	PromoteError string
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

// runCS2Extraction runs every CS2 extraction step in cs2ExtractOrder against
// the install at cs2Dir and reports each one. cs2Dir must already be resolved
// by the caller (FindCS2 or the saved path); an empty cs2Dir is not detected
// here, every step reports cs2NotFound and nothing is written. progress, when
// non-nil, receives (family, stage, done, total) from every step that emits
// progress: map packs (extract and geometry stages), icons, sounds, weapons,
// and the promote announcement. b is the shared work-token budget; nil runs
// unbudgeted (the CLI passes nil).
//
// The run is staged (staging.go): every step writes into a staging root, and
// the live data is replaced only when every step succeeded. A run with any
// failed step leaves the previous data untouched.
func runCS2Extraction(cs2Dir string, progress func(family, stage string, done, total int), b *budget.Budget) extractReport {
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
	packs, render := stepMapPacks(cs2Dir, run.staged, rememberedMaps(data.MapsDir(), data.RenderGeometryDir()),
		sink(assetFamilyMapPacks, assetStageExtract),
		sink(assetFamilyMapPacks, assetStageGeometry), b)
	rep.Steps = append(rep.Steps,
		packs,
		render,
		stepIcons(cs2Dir, run.staged.Icons, sink(assetFamilyIcons, assetStageExtract), mappack.WithBudget(b)),
		stepSounds(cs2Dir, run.staged.Sounds, sink(assetFamilySounds, assetStageExtract), mappack.WithBudget(b)),
		stepWeapons(cs2Dir, run.staged.Weapons, sink(assetFamilyWeapons, assetStageExtract), b),
	)
	if rep.anyFailed() {
		return rep
	}
	// The promote announcement: the run is now applying the staged data (and
	// its cleanup follows in run.end), which the frontend shows as "Finishing".
	if fn := sink(assetFamilyPromote, assetStagePromote); fn != nil {
		fn(0, 0)
	}
	if err := promoteStaged(run, sink(assetFamilyPromote, assetStagePromote)); err != nil {
		rep.PromoteError = fmt.Sprintf("extract: could not apply the new data (previous data kept): %v", err)
	}
	return rep
}

// promoteStaged applies every unit of the run to the live data root, then
// emits the promote family's closing payload (1 of 1). The closing payload is
// the frontend's "live data changed, re-read status" signal: it is emitted
// only after promote succeeds, so a status probe made on it sees the new data.
// A failed promote emits no closing payload (the previous data is kept).
// sink is nil when no progress is wanted.
func promoteStaged(run *stagingRun, sink func(done, total int)) error {
	// Remembered maps and their render geometry survive a run that no longer
	// lists them: their live entries are carried into the staged units first.
	if err := run.carryOver(unitMaps, unitRender); err != nil {
		return err
	}
	if err := run.promote(allUnits...); err != nil {
		return err
	}
	if sink != nil {
		sink(1, 1)
	}
	return nil
}

func notFoundStep(name string) extractStep {
	return extractStep{Name: name, Errors: []string{cs2NotFound}}
}

// stepMapPacks extracts the radar map packs into d.Maps and, in the same run,
// each supported map's render geometry (.render) into d.Render, which runs
// inside that map's job under its budget token (mappack.WithRenderGeometry).
// progress is the map-packs extract stage; geoProgress is its geometry stage.
// It returns the two report rows: map packs, then render geometry (the
// geometry row's Errors are the per-map geometry failures). The bundled meta
// rides along so the hand-authored elevation_regions land in the pack.
func stepMapPacks(cs2Dir string, d extractDirs, remembered []string, progress, geoProgress func(done, total int), b *budget.Budget) (packs, render extractStep) {
	if cs2Dir == "" {
		return notFoundStep(stepNameMapPacks), notFoundStep(stepNameRender)
	}
	maps, geo, errs, err := extractMapPacks(cs2Dir, d.Maps,
		mappack.WithProgress(progress),
		mappack.WithGeometryProgress(geoProgress),
		mappack.WithBundledMeta(bundledMapMeta),
		mappack.WithBudget(b),
		mappack.WithRenderGeometry(d.Render),
		mappack.WithRememberedMaps(remembered))
	var notes []string
	dropPartialPoolOutput(d, append(append([]string{}, errs...), geo.Errors...))
	if err != nil {
		errs = append(errs, err.Error())
	} else {
		var skipped []string
		errs, notes = splitPoolFailures(errs, remembered)
		var missing []string
		missing, skipped = missingPackErrors(maps, errs, geo.Skipped)
		errs = append(errs, missing...)
		notes = append(notes, skipped...)
		writeAbsentRecord(d.Maps, geo.Skipped)
	}
	packs = extractStep{Name: stepNameMapPacks, Count: len(maps), Errors: errs, Notes: notes}
	for _, m := range maps {
		packs.Items = append(packs.Items, m.Map)
	}
	geoErrs, geoNotes := splitPoolFailures(geo.Errors, remembered)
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

// absentRecordName is the file, in the maps directory, that lists the built-in
// maps the last extraction found absent from the install (one name per line).
const absentRecordName = "absent.txt"

// minInstallMaps is how many of the built-in ten a real install must have. An
// install with fewer (an empty or partial pak) fails the run rather than
// succeeding with almost nothing.
const minInstallMaps = 5

// splitPoolFailures separates per-map failures of maps outside the built-in
// ten into notes: a pool-only map that could not be extracted (it may be new
// to the install's format), and a remembered non-built-in map whose re-extract
// failed (its previous files are kept). A failure among the built-in ten always
// stays an error, so a broken built-in map never passes silently. Fatal errors
// that name no map stay errors too.
func splitPoolFailures(errs []string, remembered []string) (failed, notes []string) {
	kept := map[string]bool{}
	for _, m := range remembered {
		kept[m] = true
	}
	for _, e := range errs {
		name, detail, ok := strings.Cut(e, ": ")
		switch {
		case ok && !mappack.IsSupportedMap(name) && mappack.IsMapName(name) && kept[name]:
			notes = append(notes, fmt.Sprintf("%s (re-extract failed; previous data kept): %s", name, detail))
		case ok && !mappack.IsSupportedMap(name) && mappack.IsMapName(name):
			notes = append(notes, fmt.Sprintf("%s (pool map, not extracted; the other maps are unaffected): %s", name, detail))
		default:
			failed = append(failed, e)
		}
	}
	return failed, notes
}

// dropPartialPoolOutput removes the staged output of every non-built-in map
// that failed in this run, its pack directory and its render file together, so
// the staged run holds either the whole new map or nothing for it. A remembered
// map then carries its previous pack and geometry as a pair, never a mix.
func dropPartialPoolOutput(d extractDirs, errs []string) {
	for _, e := range errs {
		name, _, ok := strings.Cut(e, ": ")
		if !ok || mappack.IsSupportedMap(name) || !mappack.IsMapName(name) {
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

// writeAbsentRecord records, in the staged maps directory, which built-in maps
// the last extraction found absent from the install. The import gate requires
// the built-in ten minus this record. A nil list writes an empty record. Failing
// to write it is not fatal: the gate then keeps requiring every built-in map.
func writeAbsentRecord(mapsDir string, absent []string) {
	var buf strings.Builder
	for _, m := range absent {
		if mappack.IsSupportedMap(m) {
			buf.WriteString(m + "\n")
		}
	}
	_ = os.WriteFile(filepath.Join(mapsDir, absentRecordName), []byte(buf.String()), 0o644)
}

// extractMapPacks is the map-pack entry the step calls. A variable so a test
// can hand the step an install with a supported map's radar pack missing,
// which needs no real VPK fixture.
var extractMapPacks = mappack.ExtractMapPacksAndGeometry

// missingPackErrors reports every supported map that has no radar pack in the
// install: one "<map>: ..." error per map that the pack step neither wrote nor
// already reported as a failure. A supported map with no pack is a failed
// step (the run is not promoted), never a silent skip. The caller passes the
// step's written maps and its per-map errors.
func missingPackErrors(maps []mappack.ExtractResult, errs []string, skipped []string) (missing, skippedNotes []string) {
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
	present := 0
	for _, m := range mappack.BuiltinMaps() {
		switch {
		case have[m]:
			present++
		case skip[m]:
			skippedNotes = append(skippedNotes, fmt.Sprintf("%s: not in the CS2 install (skipped)", m))
		default:
			missing = append(missing, fmt.Sprintf("%s: no radar pack in the CS2 install", m))
		}
	}
	if present < minInstallMaps && len(missing)+len(skippedNotes) > 0 {
		missing = append([]string{fmt.Sprintf("the CS2 install has only %d of the %d built-in maps; it looks partial or empty", present, len(mappack.BuiltinMaps()))}, missing...)
	}
	return missing, skippedNotes
}

// stepIcons extracts the equipment and map icons into outDir. opts carry the
// budget (and any test seam); progress is forwarded to mappack.WithProgress.
func stepIcons(cs2Dir, outDir string, progress func(done, total int), opts ...mappack.ExtractOption) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameIcons)
	}
	names, errs, err := mappack.ExtractIcons(cs2Dir, outDir,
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
	names, errs, err := mappack.ExtractSounds(cs2Dir, outDir,
		append([]mappack.ExtractOption{mappack.WithProgress(progress)}, opts...)...)
	if err != nil {
		errs = append([]string{err.Error()}, errs...)
	}
	return extractStep{Name: stepNameSounds, Count: len(names), Items: names, Errors: errs}
}

// stepWeapons writes weapons.json to outPath from the CS2 install. It takes
// the shared "weapons" budget token like icons and sounds do. The step is one
// unit (weapons.json): progress announces it with (0, 1) before the read and
// closes it with (1, 1) once the file is written. A failed step reports no
// closing call.
func stepWeapons(cs2Dir, outPath string, progress func(done, total int), b *budget.Budget) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameWeapons)
	}
	if progress != nil {
		progress(0, 1)
	}
	n, err := mappack.ExtractWeaponData(cs2Dir, outPath, mappack.WithBudget(b))
	if err != nil {
		return extractStep{Name: stepNameWeapons, Errors: []string{err.Error()}}
	}
	if progress != nil {
		progress(1, 1)
	}
	return extractStep{Name: stepNameWeapons, Count: n}
}
