package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// testSelection is a small fixed selection for the tests: three Active Duty
// maps, all selected. The names are fixtures, not the install's list.
var testSelection = mapSelection{
	Pool:     []string{"de_ancient", "de_dust2", "de_mirage"},
	Selected: []string{"de_ancient", "de_dust2", "de_mirage"},
}

// TestNonPoolFailureIsANoteNotAnError pins the failure rule: a selected map
// outside the Active Duty pool that fails to extract is a note, and the run's
// errors stay empty.
func TestNonPoolFailureIsANoteNotAnError(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_nuke: unknown format"}, testSelection.Pool, nil)
	if len(failed) != 0 {
		t.Errorf("non-pool failure became an error: %v", failed)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "de_nuke") {
		t.Errorf("notes = %v, want one note naming de_nuke", notes)
	}
}

// TestActiveDutyFailureStaysAnError pins that a failed Active Duty map, and a
// fatal error that names no map, still fail the run.
func TestActiveDutyFailureStaysAnError(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_dust2: broken radar", "couldn't read the radar files"}, testSelection.Pool, nil)
	if len(failed) != 2 || len(notes) != 0 {
		t.Errorf("failed = %v notes = %v, want both errors kept", failed, notes)
	}
}

// TestActiveDutyFailureStaysAnErrorWhenRemembered pins the stale-data fix: an
// Active Duty map the user already has still fails the run when its re-extract
// fails, because the run is not promoted.
func TestActiveDutyFailureStaysAnErrorWhenRemembered(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_mirage: geometry broke"}, testSelection.Pool, []string{"de_mirage"})
	if len(failed) != 1 || len(notes) != 0 {
		t.Errorf("failed = %v notes = %v, want the Active Duty failure kept as an error", failed, notes)
	}
}

// TestRememberedMapFailureIsANote pins the fallback: a map the user already has
// outside Active Duty, whose re-extract fails, keeps its previous data.
func TestRememberedMapFailureIsANote(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_overpass: parse error"}, testSelection.Pool, []string{"de_overpass"})
	if len(failed) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "previous data kept") {
		t.Errorf("failed = %v notes = %v, want a previous-data note only", failed, notes)
	}
}

// TestMissingActiveDutyMapIsASkipWithNote pins that an Active Duty map the
// install does not have (no map VPK) is a skip with a note, not a failure.
func TestMissingActiveDutyMapIsASkipWithNote(t *testing.T) {
	maps := []mappack.ExtractResult{{Map: "de_ancient"}, {Map: "de_dust2"}}
	missing, notes := missingPackErrors(maps, nil, []string{"de_mirage"}, testSelection)
	if len(missing) != 0 {
		t.Fatalf("skipped map failed the run: %v", missing)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "de_mirage") {
		t.Errorf("notes = %v, want one note naming de_mirage", notes)
	}
}

// TestActiveDutyMapWithoutPackFails pins that an Active Duty map the install has
// a VPK for, but that wrote no pack and reported no failure, fails the run.
func TestActiveDutyMapWithoutPackFails(t *testing.T) {
	missing, _ := missingPackErrors([]mappack.ExtractResult{{Map: "de_ancient"}}, nil, nil, testSelection)
	if len(missing) != 2 || !strings.Contains(missing[0], "de_dust2: no map overview") {
		t.Errorf("missing = %v, want the two Active Duty maps without packs", missing)
	}
}

// TestNoReadableMapIsAnErrorInPlainWords pins the rule that a run in which no
// selected map can be read fails, with the reason in plain words.
func TestNoReadableMapIsAnErrorInPlainWords(t *testing.T) {
	prev := extractMapPacks
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		return nil, mappack.GeometryOutcome{}, nil, nil
	}
	t.Cleanup(func() { extractMapPacks = prev })
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	sel := mapSelection{Pool: nil, Selected: []string{"de_nuke"}}
	rep := runCS2Extraction(context.Background(), t.TempDir(), sel, nil, nil, nil, nil, nil)
	if !rep.Failed(stepNameMapPacks) {
		t.Fatalf("no readable map passed: %+v", rep.Steps)
	}
	if got := rep.Steps[0].Errors; len(got) == 0 || !strings.Contains(got[len(got)-1], "none of the selected maps could be read") {
		t.Errorf("errors = %v, want the plain-words none-readable message", got)
	}
}

// TestEmptySelectionIsAValidRun pins that a run with no selected maps is a
// valid extraction: the map pack and render steps run with an empty set and
// report no error. Only a non-empty selection that yields nothing fails.
func TestEmptySelectionIsAValidRun(t *testing.T) {
	prev := extractMapPacks
	var called bool
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		called = true
		return nil, mappack.GeometryOutcome{}, nil, nil
	}
	t.Cleanup(func() { extractMapPacks = prev })
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	// SelectMaps returns a non-nil empty slice for an empty selection; a nil
	// Selected would mean the default set, so the test passes the empty slice.
	rep := runCS2Extraction(context.Background(), t.TempDir(), mapSelection{Selected: []string{}}, nil, nil, nil, nil, nil)
	if !called {
		t.Fatal("the map pack step did not run for an empty selection")
	}
	if rep.Failed(stepNameMapPacks) || rep.Failed(stepNameRender) {
		t.Errorf("empty selection failed the map steps: %+v", rep.Steps)
	}
	for _, step := range rep.Steps {
		if step.Name == stepNameMapPacks || step.Name == stepNameRender {
			if len(step.Errors) != 0 {
				t.Errorf("%s errors = %v, want none", step.Name, step.Errors)
			}
			if !step.Skipped {
				t.Errorf("%s Skipped = false for an empty selection, want true", step.Name)
			}
		}
	}
}

// TestAnyCompleteMapIsReady pins the import gate: map data is ready when at
// least one map has its pack, render geometry and tiles, and a map Valve adds or
// removes never blocks anyone.
func TestAnyCompleteMapIsReady(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openGateStore(t)
	if got := completeMaps(st); len(got) != 0 {
		t.Fatalf("empty data: complete = %v, want none", got)
	}
	live := dirsUnder(data.RootDir())
	seedMapPack(t, st, models.MapPack{Map: "de_dust2", Radar: `{"width":1024,"height":1024}`, Sites: "{}", Spawns: "{}", Source: "{}"})
	// The start-up gate (completeMaps) and the import gate (library.MapComplete)
	// are one predicate: they must agree at every step of the build-up.
	agree := func(step string, want bool) {
		t.Helper()
		got := completeMaps(st)
		if (len(got) == 1 && got[0] == "de_dust2") != want || len(got) > 1 {
			t.Errorf("%s: complete = %v, want de_dust2 complete = %v", step, got, want)
		}
		if imp := library.MapComplete(st, "de_dust2"); imp != want {
			t.Errorf("%s: import gate MapComplete = %v, start-up gate = %v: the gates disagree", step, imp, want)
		}
	}
	agree("pack row only", false)
	writeStagingTestFile(t, filepath.Join(live.Render, "de_dust2.render"), "x")
	agree("pack without tiles", false)
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "tiles", "default", "index.json"), "{}")
	agree("pack with its tiles", true)
	if c := checkAssets(st); !c.Packs || !c.Shapes {
		t.Errorf("one complete map: Packs=%v Shapes=%v, want both true", c.Packs, c.Shapes)
	}
}

// TestRememberedMapsReadsLiveData pins that a partial map (tiles or render only)
// counts as had.
func TestRememberedMapsReadsLiveData(t *testing.T) {
	dir := t.TempDir()
	mapsDir, renderDir := filepath.Join(dir, "maps"), filepath.Join(dir, "render")
	writeStagingTestFile(t, filepath.Join(mapsDir, "de_tilesonly", "tiles", "default", "index.json"), "{}")
	writeStagingTestFile(t, filepath.Join(renderDir, "de_renderonly.render"), "x")
	writeStagingTestFile(t, filepath.Join(renderDir, "not_a_map.render"), "x")
	got := rememberedMaps(mapsDir, renderDir)
	if len(got) != 2 || got[0] != "de_renderonly" || got[1] != "de_tilesonly" {
		t.Errorf("remembered = %v, want the two partial maps", got)
	}
}
