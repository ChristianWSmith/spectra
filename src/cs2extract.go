package main

import (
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
}

// extractReport is the outcome of runCS2Extraction, one entry per step in
// cs2ExtractOrder.
type extractReport struct {
	CS2Dir string
	Steps  []extractStep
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
// non-nil, receives (family, done, total) from the steps that emit per-item
// progress (map packs, icons, sounds). b is the shared work-token budget; nil
// runs unbudgeted (the CLI passes nil).
func runCS2Extraction(cs2Dir string, progress func(family string, done, total int), b *budget.Budget) extractReport {
	family := func(f string) func(done, total int) {
		if progress == nil {
			return nil
		}
		return func(done, total int) { progress(f, done, total) }
	}
	rep := extractReport{CS2Dir: cs2Dir}
	packs, render := stepMapPacks(cs2Dir, family(assetFamilyMapPacks), b)
	rep.Steps = append(rep.Steps,
		packs,
		render,
		stepIcons(cs2Dir, data.IconsDir(), family(assetFamilyIcons), mappack.WithBudget(b)),
		stepSounds(cs2Dir, data.SoundsDir(), family(assetFamilySounds), mappack.WithBudget(b)),
		stepWeapons(cs2Dir, b),
	)
	return rep
}

func notFoundStep(name string) extractStep {
	return extractStep{Name: name, Errors: []string{cs2NotFound}}
}

// stepMapPacks extracts the radar map packs into the data dir and, in the
// same run, each supported map's render geometry (.render), which runs
// inside that map's job under its budget token (mappack.WithRenderGeometry).
// It returns the two report rows: map packs, then render geometry (the
// geometry row's Errors are the per-map geometry failures). The bundled meta
// rides along so the hand-authored elevation_regions land in the pack.
func stepMapPacks(cs2Dir string, progress func(done, total int), b *budget.Budget) (packs, render extractStep) {
	if cs2Dir == "" {
		return notFoundStep(stepNameMapPacks), notFoundStep(stepNameRender)
	}
	maps, geo, errs, err := mappack.ExtractMapPacksAndGeometry(cs2Dir, data.MapsDir(),
		mappack.WithProgress(progress),
		mappack.WithBundledMeta(bundledMapMeta),
		mappack.WithBudget(b),
		mappack.WithRenderGeometry(data.RenderGeometryDir()))
	if err != nil {
		errs = append(errs, err.Error())
	}
	packs = extractStep{Name: stepNameMapPacks, Count: len(maps), Errors: errs}
	for _, m := range maps {
		packs.Items = append(packs.Items, m.Map)
	}
	render = extractStep{Name: stepNameRender, Count: len(geo.Maps), Items: geo.Maps, Errors: geo.Errors}
	return packs, render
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

// stepWeapons writes weapons.json (data.WeaponDataPath) from the CS2 install.
// It takes the shared "weapons" budget token like icons and sounds do.
func stepWeapons(cs2Dir string, b *budget.Budget) extractStep {
	if cs2Dir == "" {
		return notFoundStep(stepNameWeapons)
	}
	n, err := mappack.ExtractWeaponData(cs2Dir, data.WeaponDataPath(), mappack.WithBudget(b))
	if err != nil {
		return extractStep{Name: stepNameWeapons, Errors: []string{err.Error()}}
	}
	return extractStep{Name: stepNameWeapons, Count: n}
}
