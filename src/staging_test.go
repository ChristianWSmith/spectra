package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// writeStagingTestFile writes content to path, creating parent directories.
func writeStagingTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readStagingTestFile returns the content of path, or "<absent>".
func readStagingTestFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "<absent>"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// seedLiveFamilies writes one old file into every unit of the live root.
func seedLiveFamilies(t *testing.T, live extractDirs, tag string) {
	t.Helper()
	writeStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json"), "maps "+tag)
	writeStagingTestFile(t, filepath.Join(live.Render, "de_dust2.render"), "render "+tag)
	writeStagingTestFile(t, filepath.Join(live.Icons, "ak47.svg"), "icons "+tag)
	writeStagingTestFile(t, filepath.Join(live.Sounds, "ak47_01.wav"), "sounds "+tag)
	writeStagingTestFile(t, live.Weapons, "weapons "+tag)
}

// TestFailedRunLeavesLiveDataUntouched pins the all-or-nothing rule: a run
// with a failed step never promotes, so the previous live data stays exactly
// as it was and the staging root is discarded.
func TestFailedRunLeavesLiveDataUntouched(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedLiveFamilies(t, live, "old")

	// No install: every step reports the not-found error, so the run fails.
	rep := runCS2Extraction("", nil, nil)
	if !rep.anyFailed() {
		t.Fatal("run with no install reported no failed step")
	}
	if rep.PromoteError != "" {
		t.Errorf("PromoteError = %q, want none (promote must not run)", rep.PromoteError)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live map pack = %q after a failed run, want the previous data", got)
	}
	if got := readStagingTestFile(t, live.Weapons); got != "weapons old" {
		t.Errorf("live weapons.json = %q after a failed run, want the previous data", got)
	}
	if left := stagingRoots(t, data.RootDir()); len(left) != 0 {
		t.Errorf("staging roots left after a failed run: %v", left)
	}
}

// TestStagedRunPromotesEveryFamilyOnSuccess pins the promote half: when the
// run succeeded, every family is replaced by its staged copy, the old copies
// are gone, and the staging root is removed.
func TestStagedRunPromotesEveryFamilyOnSuccess(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedLiveFamilies(t, live, "old")

	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	writeStagingTestFile(t, filepath.Join(run.staged.Maps, "de_mirage", "meta.json"), "maps new")
	writeStagingTestFile(t, filepath.Join(run.staged.Render, "de_mirage.render"), "render new")
	writeStagingTestFile(t, filepath.Join(run.staged.Icons, "ak47.svg"), "icons new")
	writeStagingTestFile(t, filepath.Join(run.staged.Sounds, "ak47_01.wav"), "sounds new")
	writeStagingTestFile(t, run.staged.Weapons, "weapons new")

	if err := run.promote(allUnits...); err != nil {
		t.Fatalf("promote: %v", err)
	}
	run.end()

	checks := map[string][2]string{
		filepath.Join(live.Maps, "de_mirage", "meta.json"): {"maps new", ""},
		filepath.Join(live.Maps, "de_dust2", "meta.json"):  {"<absent>", ""},
		filepath.Join(live.Render, "de_mirage.render"):     {"render new", ""},
		filepath.Join(live.Render, "de_dust2.render"):      {"<absent>", ""},
		filepath.Join(live.Icons, "ak47.svg"):              {"icons new", ""},
		filepath.Join(live.Sounds, "ak47_01.wav"):          {"sounds new", ""},
		live.Weapons: {"weapons new", ""},
	}
	for path, want := range checks {
		if got := readStagingTestFile(t, path); got != want[0] {
			t.Errorf("%s = %q, want %q", path, got, want[0])
		}
	}
	if _, err := os.Stat(run.root); !os.IsNotExist(err) {
		t.Errorf("staging root %s still exists after end", run.root)
	}
}

// TestPromoteRollsBackWhenAUnitFails pins the rollback: when a later unit
// cannot be placed, the units already swapped go back to their previous data.
func TestPromoteRollsBackWhenAUnitFails(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedLiveFamilies(t, live, "old")

	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	writeStagingTestFile(t, filepath.Join(run.staged.Maps, "de_mirage", "meta.json"), "maps new")
	// The staged weapons.json is deliberately absent, so its unit fails.

	if err := run.promote(unitMaps, unitWeapons); err == nil {
		t.Fatal("promote succeeded with the staged weapons.json missing")
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live maps after a failed promote = %q, want the rolled-back previous data", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_mirage", "meta.json")); got != "<absent>" {
		t.Errorf("new map pack leaked into live after a failed promote: %q", got)
	}
}

// TestCompletenessRequiresWholeIconTable pins the completeness predicate: some
// icons on disk are not enough, the icon family is complete only with the whole
// table present.
func TestCompletenessRequiresWholeIconTable(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	table := mappack.IconTableFiles()
	var first string
	for _, f := range table {
		if first == "" || f < first {
			first = f
		}
	}
	writeStagingTestFile(t, filepath.Join(data.IconsDir(), first), "<svg/>")

	c := checkAssets()
	if c.Icons {
		t.Fatalf("Icons complete with one of %d table icons on disk", len(table))
	}
	if c.complete() {
		t.Error("complete() true with a partial icon table")
	}
	if ok, missing := assetsReady(); ok || !strings.Contains(strings.Join(missing, ","), "icons") {
		t.Errorf("assetsReady = %v, missing %v; want not ready, listing icons", ok, missing)
	}

	for _, f := range table {
		writeStagingTestFile(t, filepath.Join(data.IconsDir(), f), "<svg/>")
	}
	if c := checkAssets(); !c.Icons {
		t.Error("Icons incomplete with the whole icon table on disk")
	}
}

// TestRunStartRemovesLeftoverTmpAndStaleStaging pins the start-of-run cleanup:
// leftover *.tmp files from interrupted atomic writes and staging roots from
// killed runs are removed before the new run begins.
func TestRunStartRemovesLeftoverTmpAndStaleStaging(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	base := data.RootDir()
	tmps := []string{
		filepath.Join(base, "weapons.json.tmp"),
		filepath.Join(data.MapsDir(), "de_dust2", "radar.png.tmp"),
		filepath.Join(data.IconsDir(), "ak47.svg.tmp"),
	}
	for _, p := range tmps {
		writeStagingTestFile(t, p, "partial")
	}
	stale := filepath.Join(base, "staging-dead-1")
	writeStagingTestFile(t, filepath.Join(stale, "maps", "de_nuke", "meta.json"), "half")

	run, err := beginStagingRun()
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()

	for _, p := range tmps {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("leftover %s still present at run start", p)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale staging root %s still present at run start", stale)
	}
	if _, err := os.Stat(run.root); err != nil {
		t.Errorf("the new run's staging root is missing: %v", err)
	}
}

// stagingRoots lists the staging-* entries under base.
func stagingRoots(t *testing.T, base string) []string {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), stagingPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}
