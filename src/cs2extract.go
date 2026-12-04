package main

import (
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/budget"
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
	packs, render := stepMapPacks(cs2Dir, run.staged,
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
// geometry row's Errors are the per-map geometry failures). Elevation
// regions are derived inside each map's job from that run's collision
// geometry (mappack.elevation.go) — nothing rides in from a bundle.
func stepMapPacks(cs2Dir string, d extractDirs, progress, geoProgress func(done, total int), b *budget.Budget) (packs, render extractStep) {
	if cs2Dir == "" {
		return notFoundStep(stepNameMapPacks), notFoundStep(stepNameRender)
	}
	maps, geo, errs, err := extractMapPacks(cs2Dir, d.Maps,
		mappack.WithProgress(progress),
		mappack.WithGeometryProgress(geoProgress),
		mappack.WithBudget(b),
		mappack.WithRenderGeometry(d.Render))
	if err != nil {
		errs = append(errs, err.Error())
	} else {
		errs = append(errs, missingPackErrors(maps, errs)...)
	}
	packs = extractStep{Name: stepNameMapPacks, Count: len(maps), Errors: errs}
	for _, m := range maps {
		packs.Items = append(packs.Items, m.Map)
	}
	render = extractStep{Name: stepNameRender, Count: len(geo.Maps), Items: geo.Maps, Errors: geo.Errors}
	return packs, render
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
func missingPackErrors(maps []mappack.ExtractResult, errs []string) []string {
	have := make(map[string]bool, len(maps)+len(errs))
	for _, m := range maps {
		have[m.Map] = true
	}
	for _, e := range errs {
		if name, _, ok := strings.Cut(e, ": "); ok {
			have[name] = true
		}
	}
	var out []string
	for _, m := range mappack.SupportedRenderMaps() {
		if !have[m] {
			out = append(out, fmt.Sprintf("%s: no radar pack in the CS2 install", m))
		}
	}
	return out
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
