package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// builtinFive is five of the built-in ten, enough for an install to count as
// real (see minInstallMaps).
func builtinFive() []mappack.ExtractResult {
	var out []mappack.ExtractResult
	for _, m := range mappack.BuiltinMaps()[:5] {
		out = append(out, mappack.ExtractResult{Map: m})
	}
	return out
}

// TestPoolOnlyFailureIsANoteNotAnError pins requirement 5: a pool-only map that
// fails to extract is reported as a note and the run's errors stay empty.
func TestPoolOnlyFailureIsANoteNotAnError(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_zeta: unknown format"}, nil)
	if len(failed) != 0 {
		t.Errorf("pool-only failure became an error: %v", failed)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "de_zeta") {
		t.Errorf("notes = %v, want one note naming de_zeta", notes)
	}
}

// TestBuiltinFailureStaysAnError pins that failures among the built-in ten, and
// fatal errors that name no map, still fail the run as before.
func TestBuiltinFailureStaysAnError(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_dust2: broken radar", "couldn't read the radar files"}, nil)
	if len(failed) != 2 || len(notes) != 0 {
		t.Errorf("failed = %v notes = %v, want both errors kept", failed, notes)
	}
}

// TestRememberedMapFailureIsANote pins the fallback: a map the user already has
// whose re-extract fails keeps its previous data and does not fail the run.
func TestRememberedMapFailureIsANote(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_zeta: parse error"}, []string{"de_zeta"})
	if len(failed) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "previous data kept") {
		t.Errorf("failed = %v notes = %v, want a previous-data note only", failed, notes)
	}
}

// TestMissingBuiltinMapIsASkip pins requirement 4: a built-in map the install
// does not have is a skip with a note, not a failure.
func TestMissingBuiltinMapIsASkip(t *testing.T) {
	built := mappack.BuiltinMaps()
	var maps []mappack.ExtractResult
	for _, m := range built[:6] {
		maps = append(maps, mappack.ExtractResult{Map: m})
	}
	skipped := built[6:]
	missing, notes := missingPackErrors(maps, nil, skipped)
	if len(missing) != 0 {
		t.Fatalf("skipped maps failed the run: %v", missing)
	}
	if len(notes) != len(skipped) {
		t.Errorf("notes = %d, want one per skipped map (%d)", len(notes), len(skipped))
	}
}

// TestEmptyOrPartialInstallFails pins that an install with too few built-in
// maps fails clearly instead of succeeding with nothing.
func TestEmptyOrPartialInstallFails(t *testing.T) {
	missing, _ := missingPackErrors(nil, nil, nil)
	if len(missing) == 0 || !strings.Contains(missing[0], "only 0 of the 10") {
		t.Errorf("empty install missing = %v, want a partial-install failure first", missing)
	}
	missing, _ = missingPackErrors(builtinFive()[:2], nil, nil)
	if len(missing) == 0 || !strings.Contains(missing[0], "only 2 of the 10") {
		t.Errorf("two-map install missing = %v, want a partial-install failure", missing)
	}
}

// TestRequiredMapsFollowsAbsentRecord pins requirement 3: the import gate
// requires the built-in ten minus what the last extraction recorded as absent,
// and never a pool-only map.
func TestRequiredMapsFollowsAbsentRecord(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if got := requiredMaps(); len(got) != 10 {
		t.Fatalf("no record: required = %v, want all ten", got)
	}
	writeAbsentRecord(data.MapsDir(), []string{"de_train", "de_zeta"})
	got := requiredMaps()
	if len(got) != 9 {
		t.Fatalf("with one absent record: required = %v, want nine", got)
	}
	for _, m := range got {
		if m == "de_train" || m == "de_zeta" {
			t.Errorf("required still includes %s", m)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(data.MapsDir(), absentRecordName)); err != nil || !strings.Contains(string(raw), "de_train") {
		t.Errorf("absent record not written: %v", err)
	}
}

// TestRememberedMapsReadsLiveData pins that a partial map (radar or render only)
// counts as had.
func TestRememberedMapsReadsLiveData(t *testing.T) {
	dir := t.TempDir()
	mapsDir, renderDir := filepath.Join(dir, "maps"), filepath.Join(dir, "render")
	writeStagingTestFile(t, filepath.Join(mapsDir, "de_radaronly", "radar.png"), "x")
	writeStagingTestFile(t, filepath.Join(renderDir, "de_renderonly.render"), "x")
	writeStagingTestFile(t, filepath.Join(renderDir, "not_a_map.render"), "x")
	got := rememberedMaps(mapsDir, renderDir)
	if len(got) != 2 || got[0] != "de_radaronly" || got[1] != "de_renderonly" {
		t.Errorf("remembered = %v, want the two partial maps", got)
	}
}

// TestBuiltinFailureStaysAnErrorWhenRemembered pins the fix for the silent
// stale-data bug: a built-in map the user already has still fails the run when
// its re-extract fails, because the run is not promoted.
func TestBuiltinFailureStaysAnErrorWhenRemembered(t *testing.T) {
	failed, notes := splitPoolFailures([]string{"de_nuke: geometry broke"}, []string{"de_nuke"})
	if len(failed) != 1 || len(notes) != 0 {
		t.Errorf("failed = %v notes = %v, want the built-in failure kept as an error", failed, notes)
	}
}
