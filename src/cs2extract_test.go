package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestCS2ExtractStepOrderIncludesWeapons pins the shared extraction's step
// list: the weapon step is part of the one path the app and the CLI run, in
// last place. With no install (cs2Dir "") nothing is detected or written, so
// every step reports the not-found error.
func TestCS2ExtractStepOrderIncludesWeapons(t *testing.T) {
	rep := runCS2Extraction("", testSelection, nil, nil)
	var names []string
	for _, st := range rep.Steps {
		names = append(names, st.Name)
		if len(st.Errors) != 1 || st.Errors[0] != cs2NotFound || st.Count != 0 {
			t.Errorf("step %q = %+v, want only the not-found error", st.Name, st)
		}
	}
	if !slices.Equal(names, cs2ExtractOrder) {
		t.Errorf("step order = %v, want %v", names, cs2ExtractOrder)
	}
	if names[len(names)-1] != stepNameWeapons || !slices.Contains(names, stepNameWeapons) {
		t.Errorf("weapons is not the final step: %v", names)
	}
	if !rep.Failed(stepNameWeapons) {
		t.Error("Failed(weapons) = false for a run with no install")
	}
}

// TestAssetsReadyWantsWeaponData pins the readiness gate: an empty weapons table
// keeps the assets not ready, and delivering the weapon data clears the entry.
func TestAssetsReadyWantsWeaponData(t *testing.T) {
	useTempXDG(t)
	st := openGateStore(t)
	ok, missing := assetsReady(st)
	if ok {
		t.Fatal("assetsReady = true with no extracted assets")
	}
	if !slices.Contains(missing, "weapon data") {
		t.Errorf("missing = %v, want it to list weapon data", missing)
	}
	if weaponDataReady(st) {
		t.Error("weaponDataReady = true with an empty weapons table")
	}

	if err := st.ReplaceWeaponFacts([]store.WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.17}}); err != nil {
		t.Fatal(err)
	}
	_, missing = assetsReady(st)
	if slices.ContainsFunc(missing, func(m string) bool { return strings.Contains(m, "weapon") }) {
		t.Errorf("missing = %v after delivering the weapon data, want no weapon entry", missing)
	}
	if !weaponDataReady(st) {
		t.Error("weaponDataReady = false after delivering the weapon data")
	}
}

// TestExtractAllReportShape pins the ExtractAll DTO the frontend reads: one
// step per cs2ExtractOrder entry, in order, each carrying its name, count,
// items and errors under the wire keys assets.js relies on. With no install
// (cs2Dir "") every step reports the not-found error and nothing is written.
func TestExtractAllReportShape(t *testing.T) {
	out := (&MapPackService{}).extractAll("", nil)
	if out.CS2Dir != "" {
		t.Errorf("CS2Dir = %q, want empty", out.CS2Dir)
	}
	if len(out.Steps) != len(cs2ExtractOrder) {
		t.Fatalf("got %d steps, want %d", len(out.Steps), len(cs2ExtractOrder))
	}
	for i, st := range out.Steps {
		if st.Name != cs2ExtractOrder[i] {
			t.Errorf("step %d name = %q, want %q", i, st.Name, cs2ExtractOrder[i])
		}
		if st.Count != 0 || len(st.Items) != 0 || len(st.Errors) != 1 || st.Errors[0] != cs2NotFound {
			t.Errorf("step %q = %+v, want only the not-found error", st.Name, st)
		}
	}

	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Steps []struct {
			Name   string   `json:"name"`
			Count  int      `json:"count"`
			Items  []string `json:"items"`
			Errors []string `json:"errors"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Steps) != len(cs2ExtractOrder) || wire.Steps[len(wire.Steps)-1].Name != stepNameWeapons {
		t.Errorf("wire steps = %+v, want %d steps ending in weapons", wire.Steps, len(cs2ExtractOrder))
	}
}

// TestMissingRadarPackFailsTheRun pins ruling 1: a supported map with no radar
// pack in the install is an error in the pack step's report, the run is not
// promoted, and the live data is left exactly as it was. The map-pack entry is
// replaced by a stub that writes every supported map except de_mirage, which is
// the install gap under test (no real VPK fixture needed).
func TestMissingRadarPackFailsTheRun(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedLiveFamilies(t, live, "old")

	const gap = "de_mirage"
	prev := extractMapPacks
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		var maps []mappack.ExtractResult
		for _, m := range testSelection.Selected {
			if m != gap {
				maps = append(maps, mappack.ExtractResult{Map: m})
			}
		}
		return maps, mappack.GeometryOutcome{}, nil, nil
	}
	t.Cleanup(func() { extractMapPacks = prev })

	rep := runCS2Extraction(t.TempDir(), testSelection, nil, nil)
	if !rep.Failed(stepNameMapPacks) {
		t.Fatalf("map packs step did not fail with %s missing: %+v", gap, rep.Steps)
	}
	var packs extractStep
	for _, st := range rep.Steps {
		if st.Name == stepNameMapPacks {
			packs = st
		}
	}
	want := gap + ": no radar pack in the CS2 install"
	if !slices.Contains(packs.Errors, want) {
		t.Errorf("map packs errors = %v, want %q", packs.Errors, want)
	}
	if rep.PromoteError != "" {
		t.Errorf("PromoteError = %q, want none (the run must not promote)", rep.PromoteError)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live map pack = %q after a run with a missing pack, want the previous data", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Render, "de_dust2.render")); got != "render old" {
		t.Errorf("live render geometry = %q after a run with a missing pack, want the previous data", got)
	}
	if left := stagingRoots(t, data.RootDir()); len(left) != 0 {
		t.Errorf("staging roots left after a run with a missing pack: %v", left)
	}
}

// TestPromoteEmitsClosingPayloadAfterPromote pins the post-promote closing
// payload: promoteStaged emits exactly one (1, 1) for the promote family, and
// the live data already holds the new run when that call lands (a status probe
// on the closing payload must see the promoted data, not the previous data).
func TestPromoteEmitsClosingPayloadAfterPromote(t *testing.T) {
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
	writeStagingTestFile(t, filepath.Join(run.staged.Render, "de_mirage.render"), "render new")
	writeStagingTestFile(t, filepath.Join(run.staged.Icons, "ak47.svg"), "icons new")
	writeStagingTestFile(t, filepath.Join(run.staged.Sounds, "ak47_01.wav"), "sounds new")

	var calls [][2]int
	var liveAtClose string
	sink := func(done, total int) {
		calls = append(calls, [2]int{done, total})
		liveAtClose = readStagingTestFile(t, filepath.Join(live.Maps, "de_mirage", "meta.json"))
	}
	if err := promoteStaged(run, sink); err != nil {
		t.Fatalf("promoteStaged: %v", err)
	}
	if want := [][2]int{{1, 1}}; !slices.Equal(calls, want) {
		t.Errorf("closing calls = %v, want %v", calls, want)
	}
	if liveAtClose != "maps new" {
		t.Errorf("live map pack at the closing payload = %q, want the promoted data", liveAtClose)
	}
}
