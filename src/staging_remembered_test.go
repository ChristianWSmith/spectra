package main

import (
	"os"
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

// TestCarryOverCarriesWholeMapsOnly pins the whole-entry rule: a remembered
// map is carried as a whole directory only when this run staged nothing for
// it; a re-extracted map is never merged with its old files; and a live entry
// whose name is not a map (absent.txt) is not carried.
func TestCarryOverCarriesWholeMapsOnly(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_zeta", "meta.json"), "old")
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_zeta", "extra.bin"), "old-only")
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_yankee", "meta.json"), "yankee")
	writeStagingTestFile(t, filepath.Join(live.Maps, "absent.txt"), "de_x\n")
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
		t.Errorf("re-extracted meta.json = %q, want new", got)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "extra.bin")); got != "<absent>" {
		t.Errorf("stale extra.bin = %q, want it not merged into the re-extracted map", got)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_yankee", "meta.json")); got != "yankee" {
		t.Errorf("remembered de_yankee = %q, want carried whole", got)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "absent.txt")); got != "<absent>" {
		t.Errorf("absent.txt carried = %q, want not carried", got)
	}
}

// TestCarryOverDropsRadarPictures pins that a remembered map from an earlier
// install does not take its radar pictures along: they are dropped from the
// carried copy, its tiles and other files are carried whole, and the live
// files are left as they were.
func TestCarryOverDropsRadarPictures(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_old", "radar.png"), "pic")
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_old", "radar_lower.png"), "pic")
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_old", "tiles", "default", "index.json"), "{}")
	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	if err := run.carryOver(unitMaps); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"radar.png", "radar_lower.png"} {
		if _, err := os.Stat(filepath.Join(run.staged.Maps, "de_old", f)); !os.IsNotExist(err) {
			t.Errorf("carried %s (stat err %v), want it dropped", f, err)
		}
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_old", "tiles", "default", "index.json")); got != "{}" {
		t.Errorf("carried tile index = %q, want it kept", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_old", "radar.png")); got != "pic" {
		t.Errorf("live radar.png = %q, want it untouched", got)
	}
}

// TestPartialPoolMapKeepsOldPairTogether pins requirement 2's consistency: a
// remembered non-built-in map whose geometry failed partway keeps its previous
// pack and geometry together, never a new pack with an old render.
func TestPartialPoolMapKeepsOldPairTogether(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_zeta", "meta.json"), "v2")
	writeStagingTestFile(t, filepath.Join(live.Render, "de_zeta.render"), "v2")
	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	// This run wrote a new pack, then the geometry failed partway.
	writeStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "meta.json"), "v3")
	writeStagingTestFile(t, filepath.Join(run.staged.Render, "de_zeta.mats"), "half")
	dropPartialPoolOutput(run.staged, []string{"de_zeta: geometry: broke"}, nil)
	if err := run.carryOver(unitMaps, unitRender); err != nil {
		t.Fatal(err)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Maps, "de_zeta", "meta.json")); got != "v2" {
		t.Errorf("pack = %q, want the previous v2 (pair kept whole)", got)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Render, "de_zeta.render")); got != "v2" {
		t.Errorf("render = %q, want the previous v2 (pair kept whole)", got)
	}
}

// TestCopyFileFallbackCopiesContent pins the fallback for filesystems that
// refuse hard links: the copy carries the same bytes.
func TestCopyFileFallbackCopiesContent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a")
	writeStagingTestFile(t, src, "bytes")
	dst := filepath.Join(dir, "b")
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := readStagingTestFile(t, dst); got != "bytes" {
		t.Errorf("copy = %q, want bytes", got)
	}
}

// TestRenderGroupCarriedWholeOrNotAtAll pins the per-map group rule: every file
// named <map>.<anything> in the render directory moves as one group. A map this
// run staged any render file for keeps none of its old files; a map it did not
// stage carries all of them (.render, .mats, .doors).
func TestRenderGroupCarriedWholeOrNotAtAll(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	for _, f := range []string{"de_zeta.render", "de_zeta.mats", "de_zeta.doors", "de_yankee.render", "de_yankee.mats"} {
		writeStagingTestFile(t, filepath.Join(live.Render, f), "old "+f)
	}
	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	// This run re-extracted de_zeta's render only (no mats, no doors).
	writeStagingTestFile(t, filepath.Join(run.staged.Render, "de_zeta.render"), "new")
	if err := run.carryOver(unitRender); err != nil {
		t.Fatal(err)
	}
	if got := readStagingTestFile(t, filepath.Join(run.staged.Render, "de_zeta.render")); got != "new" {
		t.Errorf("de_zeta.render = %q, want the fresh one", got)
	}
	for _, f := range []string{"de_zeta.mats", "de_zeta.doors"} {
		if got := readStagingTestFile(t, filepath.Join(run.staged.Render, f)); got != "<absent>" {
			t.Errorf("%s = %q, want no old file mixed into the fresh map", f, got)
		}
	}
	for _, f := range []string{"de_yankee.render", "de_yankee.mats"} {
		if got := readStagingTestFile(t, filepath.Join(run.staged.Render, f)); got != "old "+f {
			t.Errorf("%s = %q, want the whole old group carried", f, got)
		}
	}
}
