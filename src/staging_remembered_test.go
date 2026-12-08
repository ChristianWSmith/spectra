package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// stagedMapRun simulates one extraction run for the map and render units. It
// stages mapsOut (map name -> pack content) and renderOut (map name -> render
// content), then carries and promotes when promote is true, or discards the
// run (a cancel or failure) when it is false.
func stagedMapRun(t *testing.T, mapsOut, renderOut map[string]string, promote bool) {
	t.Helper()
	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	for m, c := range mapsOut {
		writeStagingTestFile(t, filepath.Join(run.staged.Maps, m, "meta.json"), c)
	}
	for m, c := range renderOut {
		writeStagingTestFile(t, filepath.Join(run.staged.Render, m+".render"), c)
	}
	if !promote {
		return
	}
	if err := run.carryOver(unitMaps, unitRender); err != nil {
		t.Fatal(err)
	}
	if err := run.promote(unitMaps, unitRender); err != nil {
		t.Fatal(err)
	}
}

// TestRememberedMapSurvivesPoolChanges pins the owner's sequence: a map joins
// the pool and is extracted; it leaves the pool but is still in the install, so
// the next run re-extracts it and the new content replaces the old; it is then
// removed from the install, and its last files are kept. A cancelled run changes
// nothing.
func TestRememberedMapSurvivesPoolChanges(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	meta := filepath.Join(live.Maps, "de_zeta", "meta.json")
	render := filepath.Join(live.Render, "de_zeta.render")

	// Run 1: de_zeta joins the pool and is extracted.
	stagedMapRun(t, map[string]string{"de_zeta": "v1"}, map[string]string{"de_zeta": "v1"}, true)
	if got := readStagingTestFile(t, meta); got != "v1" {
		t.Fatalf("after joining the pool, pack = %q, want v1", got)
	}

	// Run 2: de_zeta left the pool and is in the install. Before staging, the
	// live data says the user has it; the run re-extracts it (v2).
	if got := rememberedMaps(live.Maps, live.Render); len(got) != 1 || got[0] != "de_zeta" {
		t.Fatalf("remembered maps = %v, want [de_zeta]", got)
	}
	stagedMapRun(t, map[string]string{"de_zeta": "v2"}, map[string]string{"de_zeta": "v2"}, true)
	if got := readStagingTestFile(t, meta); got != "v2" {
		t.Errorf("after leaving the pool, pack = %q, want the new v2", got)
	}
	if got := readStagingTestFile(t, render); got != "v2" {
		t.Errorf("after leaving the pool, render = %q, want the new v2", got)
	}

	// A cancelled run (staged, never promoted) leaves v2 in place.
	stagedMapRun(t, map[string]string{"de_zeta": "v3"}, map[string]string{"de_zeta": "v3"}, false)
	if got := readStagingTestFile(t, meta); got != "v2" {
		t.Errorf("after a cancelled run, pack = %q, want v2", got)
	}

	// Run 3: removed from the install. The run stages only another map, so the
	// old de_zeta files are carried over, and the render only partly re-extracted
	// (no render this time) is also kept.
	stagedMapRun(t, map[string]string{"de_dust2": "d1"}, nil, true)
	if got := readStagingTestFile(t, meta); got != "v2" {
		t.Errorf("after removal from the install, pack = %q, want v2 kept", got)
	}
	if got := readStagingTestFile(t, render); got != "v2" {
		t.Errorf("after removal from the install, render = %q, want v2 kept", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "d1" {
		t.Errorf("new map pack = %q, want d1", got)
	}
	if left := stagingRoots(t, data.RootDir()); len(left) != 0 {
		t.Errorf("staging roots left behind: %v", left)
	}
}

// TestCarryOverNeverOverwritesStagedData pins the rule that a staged entry
// always wins over the live copy: a re-extracted map replaces its old files.
func TestCarryOverNeverOverwritesStagedData(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_zeta", "meta.json"), "old")
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_zeta", "extra.bin"), "kept")
	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	writeStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "meta.json"), "new")
	if err := run.carryOver(unitMaps); err != nil {
		t.Fatal(err)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "meta.json")); got != "new" {
		t.Errorf("staged meta.json = %q, want new", got)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "extra.bin")); got != "kept" {
		t.Errorf("carried extra.bin = %q, want kept", got)
	}
}
