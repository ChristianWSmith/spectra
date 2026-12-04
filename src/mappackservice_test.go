package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// TestShippedPacksCarryNoElevationRegions pins the extraction-owned
// contract on the repo side: a shipped map pack (frontend/public/maps)
// is numeric metadata only and carries NO elevation_regions. Regions are
// derived for every supported map during extraction and written into the
// data-dir pack (mappack's elevation derivation) — never authored by
// hand, never committed, never carried into a fresh meta from a bundle.
func TestShippedPacksCarryNoElevationRegions(t *testing.T) {
	dir := filepath.Join("frontend", "public", "maps")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	shipped := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "meta.json"))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		shipped++
		var meta map[string]json.RawMessage
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Errorf("%s: meta.json: %v", e.Name(), err)
			continue
		}
		if regions, ok := meta["elevation_regions"]; ok {
			t.Errorf("%s: shipped meta.json carries elevation_regions (%d bytes) — regions are derived at extraction, never shipped",
				e.Name(), len(regions))
		}
	}
	if shipped == 0 {
		t.Fatal("no shipped map packs found — the fixture moved?")
	}
}

// TestMapPackStatusIsPresenceOnly pins the launch-prompt contract on the
// Go side: MapPackStatus carries only presence signals (found/path/
// manual/maps) — NO promptState field. The gate is presence-driven in
// the frontend (any missing asset family re-opens the prompt every
// launch), so a durable suppression value has nowhere to live: even a
// stale mappack_prompt_state pref left in a dev kvstore is simply
// ignored.
func TestMapPackStatusIsPresenceOnly(t *testing.T) {
	kvs := kvstore.New()
	if err := kvs.Set("mappack_prompt_state", "declined"); err != nil {
		t.Fatal(err)
	}
	s := &MapPackService{kvs: kvs}

	// Point the data dir at a temp dir so MapsDir() lists that instead
	// of the developer's real extraction output.
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })

	raw, err := json.Marshal(s.GetMapPackStatus())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"found", "path", "manual", "maps"} {
		if _, ok := got[key]; !ok {
			t.Errorf("MapPackStatus JSON missing %q: %s", key, raw)
		}
	}
	if _, ok := got["promptState"]; ok {
		t.Errorf("MapPackStatus must not carry promptState (presence-driven gate): %s", raw)
	}
}

// TestSetCS2DirPersistsOnlyThePath pins the repurposed folder-persist
// method: SetCS2Dir validates and stores the manual CS2 dir — and never
// writes the retired prompt-suppression key (the old SetMapPackPromptState
// wrote "declined"/"done" under it; nothing may bring that back).
func TestSetCS2DirPersistsOnlyThePath(t *testing.T) {
	kvs := kvstore.New()
	s := &MapPackService{kvs: kvs}

	// Cancelled pick (empty path): a no-op, nothing written.
	if err := s.SetCS2Dir(""); err != nil {
		t.Fatalf("SetCS2Dir(\"\") = %v, want nil", err)
	}
	if v := kvs.Get(prefsMapPackCS2PathKey); v != nil {
		t.Errorf("empty path wrote %s = %v", prefsMapPackCS2PathKey, v)
	}

	// A folder without a pak is rejected and stores nothing.
	if err := s.SetCS2Dir(t.TempDir()); err == nil {
		t.Fatal("SetCS2Dir(non-install) = nil, want a validation error")
	}
	if v := kvs.Get(prefsMapPackCS2PathKey); v != nil {
		t.Errorf("invalid path wrote %s = %v", prefsMapPackCS2PathKey, v)
	}

	// A valid install persists under the CS2-path key only.
	install := t.TempDir()
	if err := os.WriteFile(filepath.Join(install, "pak01_dir.vpk"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCS2Dir(install); err != nil {
		t.Fatalf("SetCS2Dir(valid) = %v", err)
	}
	if got := kvs.Get(prefsMapPackCS2PathKey); got != install {
		t.Errorf("%s = %v, want %q", prefsMapPackCS2PathKey, got, install)
	}
	if got := kvs.Get("mappack_prompt_state"); got != nil {
		t.Errorf("retired prompt-suppression pref was written: %v", got)
	}
}

// TestAssetProgressEmitter pins THE spectra:asset-progress emitter all
// THREE extractor families share (assetProgressFor / throttledStage):
// the wire payload shape the frontend reads,
// the throttle drop rule (intermediate calls inside the window dropped,
// the closing call never throttled), the per-family label with stage
// "extract", and the nil seams — a service constructed without an app
// handle has no emitter and must never panic.
func TestAssetProgressEmitter(t *testing.T) {
	// The wire contract: the four JSON keys the renderers parse.
	raw, err := json.Marshal(AssetProgressEvent{
		Family: assetFamilyIcons, Stage: "extract", Done: 7, Total: 120,
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"family", "stage", "done", "total"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("AssetProgressEvent JSON missing %q: %s", key, raw)
		}
	}
	if wire["family"] != "icons" || wire["stage"] != "extract" {
		t.Errorf("payload = %s, want family=icons stage=extract", raw)
	}

	// The drop rule, on a window far larger than the test's own runtime
	// so the clock can never race it: the FIRST call always emits
	// (nothing seen yet), an intermediate call inside the window is
	// dropped, the closing call (done == total) is never throttled.
	for _, family := range []string{assetFamilyMapPacks, assetFamilyIcons, assetFamilySounds} {
		var seen []AssetProgressEvent
		cb := throttledStage(time.Hour, func(ev AssetProgressEvent) { seen = append(seen, ev) }, family, assetStageExtract)
		cb(1, 3)
		cb(2, 3)
		cb(3, 3)
		want := []AssetProgressEvent{
			{Family: family, Stage: "extract", Done: 1, Total: 3},
			{Family: family, Stage: "extract", Done: 3, Total: 3},
		}
		if !slices.Equal(seen, want) {
			t.Errorf("%s: emitted %+v, want %+v", family, seen, want)
		}
	}

	// An open window (0) drops nothing — the rule is the window itself,
	// not a cap on how many events a run may send.
	var all []AssetProgressEvent
	cb := throttledStage(0, func(ev AssetProgressEvent) { all = append(all, ev) }, assetFamilySounds, assetStageExtract)
	for i := 1; i <= 3; i++ {
		cb(i, 3)
	}
	if len(all) != 3 {
		t.Errorf("window=0 emitted %d calls, want 3: %+v", len(all), all)
	}

	// Nil seams: no emitter, no panic (the package's service tests build
	// IconService/SoundService/MapPackService without an app handle).
	if got := throttledStage(time.Hour, nil, assetFamilyIcons, assetStageExtract); got != nil {
		t.Error("throttledStage(nil emit, …) = non-nil, want nil")
	}
	if got := assetProgressFor(nil, assetFamilyMapPacks); got != nil {
		t.Error("assetProgressFor(nil app, …) = non-nil, want nil (a handle-less service never emits)")
	}
}

// TestAssetProgressStages pins the stage rules the extraction steps rely on:
// a zero call (the step's start announcement) is never dropped by the throttle
// window, even right after another emission, and each stage's payload carries
// its own stage name (geometry, promote) rather than "extract".
func TestAssetProgressStages(t *testing.T) {
	var seen []AssetProgressEvent
	emit := func(ev AssetProgressEvent) { seen = append(seen, ev) }

	// Window an hour: only the never-throttled calls can pass after the first.
	ext := throttledStage(time.Hour, emit, assetFamilyMapPacks, assetStageExtract)
	ext(0, 3) // start: emitted (the first call)
	ext(1, 3) // intermediate inside the window: dropped
	ext(0, 2) // a zero call inside the window: still emitted
	geo := throttledStage(time.Hour, emit, assetFamilyMapPacks, assetStageGeometry)
	geo(1, 10)  // first geometry tick: emitted under its own stage
	geo(2, 10)  // inside the window: dropped
	geo(10, 10) // closing: never throttled
	promote := throttledStage(time.Hour, emit, assetFamilyPromote, assetStagePromote)
	promote(0, 0) // announcement: a zero call, emitted

	want := []AssetProgressEvent{
		{Family: assetFamilyMapPacks, Stage: assetStageExtract, Done: 0, Total: 3},
		{Family: assetFamilyMapPacks, Stage: assetStageExtract, Done: 0, Total: 2},
		{Family: assetFamilyMapPacks, Stage: assetStageGeometry, Done: 1, Total: 10},
		{Family: assetFamilyMapPacks, Stage: assetStageGeometry, Done: 10, Total: 10},
		{Family: assetFamilyPromote, Stage: assetStagePromote, Done: 0, Total: 0},
	}
	if !slices.Equal(seen, want) {
		t.Errorf("emitted %+v\nwant    %+v", seen, want)
	}
}

// TestSkipFirstRunPromptLeavesGateUnchanged pins the developer-only flag's
// reach: with -skip-first-run-prompt the status reports SkipFirstRunPrompt
// and nothing else changes. Completeness stays honest (Complete and every
// family flag match the flag-less status), so Settings and the import gate
// read the same answer either way. Without the flag the field is false.
func TestSkipFirstRunPromptLeavesGateUnchanged(t *testing.T) {
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })

	plain := (&MapPackService{kvs: kvstore.New()}).GetMapPackStatus()
	if plain.SkipFirstRunPrompt {
		t.Error("SkipFirstRunPrompt = true without the flag")
	}
	skipped := (&MapPackService{kvs: kvstore.New(), skipFirstRunPrompt: true}).GetMapPackStatus()
	if !skipped.SkipFirstRunPrompt {
		t.Error("SkipFirstRunPrompt = false with the flag set")
	}
	if skipped.Complete {
		t.Error("the flag made Complete true; the completeness answer must stay honest")
	}
	skipped.SkipFirstRunPrompt = false
	if !reflect.DeepEqual(plain, skipped) {
		t.Errorf("the flag changed more than SkipFirstRunPrompt:\nplain   %+v\nskipped %+v", plain, skipped)
	}
}
