package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestMapPackStatusCarriesNoPromptState pins the launch-prompt contract on
// the Go side: MapPackStatus answers the gate from state computed on every
// read (found/path/manual/maps, and whether an extracted pack is stale) —
// NO promptState field. The gate is computed in the frontend (any missing
// asset family OR any stale pack re-opens the screen every launch), so a
// durable suppression value has nowhere to live: even a
// stale mappack_prompt_state pref left in a dev kvstore is simply
// ignored.
func TestMapPackStatusCarriesNoPromptState(t *testing.T) {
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

	status, err := s.GetMapPackStatus()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(status)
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
		t.Errorf("MapPackStatus must not carry promptState (the gate is computed on every read): %s", raw)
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
// its own stage name (promote) rather than "extract".
func TestAssetProgressStages(t *testing.T) {
	var seen []AssetProgressEvent
	emit := func(ev AssetProgressEvent) { seen = append(seen, ev) }

	// Window an hour: only the never-throttled calls can pass after the first.
	ext := throttledStage(time.Hour, emit, assetFamilyMapPacks, assetStageExtract)
	ext(0, 3) // start: emitted (the first call)
	ext(1, 3) // intermediate inside the window: dropped
	ext(0, 2) // a zero call inside the window: still emitted
	promote := throttledStage(time.Hour, emit, assetFamilyPromote, assetStagePromote)
	promote(0, 0) // announcement: a zero call, emitted

	want := []AssetProgressEvent{
		{Family: assetFamilyMapPacks, Stage: assetStageExtract, Done: 0, Total: 3},
		{Family: assetFamilyMapPacks, Stage: assetStageExtract, Done: 0, Total: 2},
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

	plain, err := (&MapPackService{kvs: kvstore.New()}).GetMapPackStatus()
	if err != nil {
		t.Fatal(err)
	}
	if plain.SkipFirstRunPrompt {
		t.Error("SkipFirstRunPrompt = true without the flag")
	}
	skipped, err := (&MapPackService{kvs: kvstore.New(), skipFirstRunPrompt: true}).GetMapPackStatus()
	if err != nil {
		t.Fatal(err)
	}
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

// TestExtractionAnnouncesZoneSetsOnlyOnAnAppliedRun pins the extraction's zone-set
// announcement gate (zoneAnnounceAfterExtraction, called by extractAll once
// runCS2Extraction has returned — so the emit is post-commit): a run that APPLIED its
// payload announces the rewrite, and every failure shape — a failed step, a promote
// error, a db error — announces nothing, because a run that wrote nothing must not
// claim a zone-set change.
func TestExtractionAnnouncesZoneSetsOnlyOnAnAppliedRun(t *testing.T) {
	applied := extractReport{Steps: []extractStep{{Name: "map packs", Count: 2}}}
	if !zoneAnnounceAfterExtraction(applied) {
		t.Error("an applied run does not announce — the frontend would keep serving the pre-run zone sets")
	}
	cases := []struct {
		name string
		rep  extractReport
	}{
		{"failed step", extractReport{Steps: []extractStep{{Name: "map packs", Errors: []string{cs2NotFound}}}}},
		{"promote error", extractReport{Steps: []extractStep{{Name: "map packs"}}, PromoteError: "staging failed"}},
		{"db error", extractReport{Steps: []extractStep{{Name: "map packs"}}, DBError: "apply failed"}},
	}
	for _, c := range cases {
		if zoneAnnounceAfterExtraction(c.rep) {
			t.Errorf("%s: announces — a run that wrote nothing must not claim a zone-set change", c.name)
		}
	}
}

// TestFailedExtractionAnnouncesNothing runs the real extractAll wiring with the zoneEmit
// seam standing in for the app handle: with no CS2 install every step fails, the run
// applies nothing, and the announcement never fires (the gate above decides; this pins
// that extractAll actually consults it).
func TestFailedExtractionAnnouncesNothing(t *testing.T) {
	var names []string
	s := &MapPackService{zoneEmit: func(name string, payload any) {
		names = append(names, name)
		if _, ok := payload.(ZoneSetsChangedEvent); !ok {
			t.Errorf("payload = %T, want ZoneSetsChangedEvent", payload)
		}
	}}
	s.extractAll("", nil)
	if len(names) != 0 {
		t.Fatalf("a run that applied nothing announced: %v", names)
	}
}

// fakeImports records the import-queue calls a CS2 read makes.
type fakeImports struct {
	calls  []string
	hold   func() bool
	onIdle func() // optional: runs inside WaitIdle
}

func (f *fakeImports) SetHold(hold func() bool) {
	f.hold = hold
	if hold == nil {
		f.calls = append(f.calls, "unhold")
	} else {
		f.calls = append(f.calls, "hold")
	}
}
func (f *fakeImports) WaitIdle() {
	f.calls = append(f.calls, "idle")
	if f.onIdle != nil {
		f.onIdle()
	}
}
func (f *fakeImports) Wake() { f.calls = append(f.calls, "wake") }

// TestCS2ReadHoldsTheImportQueueUntilItEnds pins the import gate: a read holds
// the queue, waits for the jobs already running, and wakes the queue when it
// ends, whatever the read's outcome. While the read runs the hold is up.
func TestCS2ReadHoldsTheImportQueueUntilItEnds(t *testing.T) {
	imp := &fakeImports{}
	var s *MapPackService
	s = &MapPackService{imports: imp, extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		if imp.hold == nil || !imp.hold() {
			t.Error("the hold is not up while the read runs")
		}
		if s.AssetRun() == nil {
			t.Error("no run while its step runs")
		}
		return extractReport{}
	}}
	s.extractAll("", nil)
	want := []string{"hold", "idle", "unhold", "wake"}
	if !slices.Equal(imp.calls, want) {
		t.Fatalf("import queue calls = %v, want %v", imp.calls, want)
	}
	if imp.hold != nil {
		t.Error("the hold is still up after the read")
	}
}

// TestPanickingExtractionStepUnlocksTheRun pins the unlock: a step that panics
// must still clear the run in progress and close it, so AssetRun reads nil and
// the dialog is no longer locked. The panic itself is passed on (the frontend's
// ExtractAll call rejects and shows the error).
func TestPanickingExtractionStepUnlocksTheRun(t *testing.T) {
	var s *MapPackService
	s = &MapPackService{extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		if s.AssetRun() == nil {
			t.Error("the run is not visible while its step runs")
		}
		panic("step seam")
	}}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("the panic was swallowed; the frontend would show no error")
			}
		}()
		s.extractAll("", nil)
	}()
	if got := s.AssetRun(); got != nil {
		t.Fatalf("AssetRun after a panicking step = %+v, want nil (the run must unlock)", got)
	}
	if s.run != nil {
		t.Fatal("the run pointer is still set after a panicking step")
	}
}

// TestSecondExtractionIsRefusedWhileARunGoes pins the guarded start: a second
// read during a run returns at once with an error, and the active run, its
// import hold and the queue calls stay exactly as the first run left them.
func TestSecondExtractionIsRefusedWhileARunGoes(t *testing.T) {
	imp := &fakeImports{}
	var s *MapPackService
	s = &MapPackService{imports: imp, extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		first := s.AssetRun()
		out := s.extractAll("", nil)
		if out.Error == "" {
			t.Fatal("a second read during a run was not refused")
		}
		if out.Steps != nil || out.PromoteError != "" || out.DBError != "" {
			t.Errorf("a refused read reports work: %+v", out)
		}
		if got := s.AssetRun(); got == nil || got.Fraction != first.Fraction {
			t.Errorf("the active run changed: before %+v, after %+v", first, got)
		}
		if imp.hold == nil || !imp.hold() {
			t.Error("the refused read dropped the import hold")
		}
		return extractReport{}
	}}
	s.extractAll("", nil)
	want := []string{"hold", "idle", "unhold", "wake"}
	if !slices.Equal(imp.calls, want) {
		t.Fatalf("import queue calls = %v, want %v (a refused read must not touch the queue)", imp.calls, want)
	}
	if s.AssetRun() != nil || s.run != nil {
		t.Fatal("the run is still set after the first read ended")
	}
}

// TestImportWaitIsNamedAndNotCountedInTheClock pins the wait state: while the
// running imports finish the run says it waits for imports and its work clock
// has not started; once the wait ends the clock starts and the wait is gone.
func TestImportWaitIsNamedAndNotCountedInTheClock(t *testing.T) {
	imp := &fakeImports{}
	var s *MapPackService
	imp.onIdle = func() {
		snap := s.AssetRun()
		if snap == nil || snap.Waiting != assetWaitImports {
			t.Errorf("while waiting the run says %+v, want waiting %q", snap, assetWaitImports)
		}
		if snap != nil && snap.WorkStarted != 0 {
			t.Errorf("the work clock started during the wait: %d", snap.WorkStarted)
		}
	}
	s = &MapPackService{imports: imp, extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		snap := s.AssetRun()
		if snap == nil || snap.Waiting != "" || snap.WorkStarted == 0 {
			t.Errorf("after the wait the run says %+v, want no wait and a started clock", snap)
		}
		return extractReport{}
	}}
	s.extractAll("", nil)
}

// TestReadRefusedWhileAVideoExportRuns pins the export rule: a read does not
// start while a video export runs (its window is open), so the map files the
// export reads are not swapped under it. The refusal touches no queue and no run.
func TestReadRefusedWhileAVideoExportRuns(t *testing.T) {
	imp := &fakeImports{}
	ran := false
	s := &MapPackService{imports: imp, exportBusy: func() bool { return true }, extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		ran = true
		return extractReport{}
	}}
	out := s.extractAll("", nil)
	if out.Error != errExportBusy {
		t.Fatalf("outcome error = %q, want the export refusal", out.Error)
	}
	if ran || len(imp.calls) != 0 || s.AssetRun() != nil {
		t.Fatalf("a refused read ran=%v calls=%v run=%v", ran, imp.calls, s.AssetRun())
	}
}

// TestExportWindowBusyWhileAWindowIsOpen pins the export side of the rule: the
// host reports busy while a window is registered and idle when none is.
func TestExportWindowBusyWhileAWindowIsOpen(t *testing.T) {
	h := &exportWindowHost{windows: map[string]*exportWindowRec{}}
	if h.Busy() {
		t.Fatal("an empty host reports an export running")
	}
	h.windows["job"] = &exportWindowRec{}
	if !h.Busy() {
		t.Fatal("a host with an open window reports no export running")
	}
}

// TestReadAndExportNeverOverlapUnderSimultaneousStarts pins the handshake: a
// read and a video export that start at the same moment never both run. A read
// marks itself active while its steps run and checks that no export is active;
// an export marks itself active once its window is created and checks that no
// read is active. With the claim-then-check on both sides, at least one of two
// overlapping starts must see the other and refuse.
func TestReadAndExportNeverOverlapUnderSimultaneousStarts(t *testing.T) {
	var readActive, exportActive, overlaps atomic.Int32
	var s *MapPackService
	host := &exportWindowHost{windows: map[string]*exportWindowRec{}}
	s = &MapPackService{exportBusy: host.Busy, extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		readActive.Add(1)
		if exportActive.Load() != 0 {
			overlaps.Add(1)
		}
		time.Sleep(200 * time.Microsecond)
		readActive.Add(-1)
		return extractReport{}
	}}
	host.readBusy = func() bool { return s.AssetRun() != nil }
	host.create = func(_, _ string, _ *closeTrap, onClosed func()) (func(), error) {
		exportActive.Add(1)
		if readActive.Load() != 0 {
			overlaps.Add(1)
		}
		return func() { exportActive.Add(-1); onClosed() }, nil
	}
	var wg sync.WaitGroup
	var reads, exports atomic.Int32
	for i := 0; i < 300; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if out := s.extractAll("", nil); out.Error == "" {
				reads.Add(1)
			}
		}()
		go func(id int) {
			defer wg.Done()
			job := fmt.Sprint("job", id)
			if err := host.Open("#/replay/1?exportwin=1", job); err == nil {
				exports.Add(1)
				_ = host.Close(job)
			}
		}(i)
	}
	wg.Wait()
	if n := overlaps.Load(); n != 0 {
		t.Fatalf("%d read/export overlaps (both ran at once)", n)
	}
	if reads.Load()+exports.Load() == 0 {
		t.Fatalf("the test ran no work: reads=%d exports=%d", reads.Load(), exports.Load())
	}
}

// TestCallAnswerCarriesTheFinalRun pins the answer the page settles its rows from: a read's answer
// (ExtractAll, failed steps included) and a redraw's carry the run after it ended, inactive, with
// every row ended (done, failed or skipped, never queued or running).
func TestCallAnswerCarriesTheFinalRun(t *testing.T) {
	check := func(name string, run *assetRunSnapshot) {
		t.Helper()
		if run == nil {
			t.Fatalf("%s: the answer has no run", name)
		}
		if run.Active {
			t.Errorf("%s: the final run reads active", name)
		}
		for _, it := range run.Items {
			if it.State == runQueued || it.State == runRunning {
				t.Errorf("%s: row %s is still %s", name, it.ID, it.State)
			}
		}
	}
	s := &MapPackService{extractSteps: func(string, mapSelection, func(string, string, int, int), *budget.Budget, *store.Store, sync.Locker, func(mappack.MapEvent)) extractReport {
		return extractReport{Steps: []extractStep{{Name: stepNameIcons, Errors: []string{"icons: boom"}}}, PromoteError: "promote failed"}
	}}
	out := s.extractAll("", nil)
	check("extract", out.Run)

	r := newAssetRunKind(nil, true)
	queueMap(r, "de_dust2", mappack.MapPartTiles)
	r.finish()
	check("redraw", r.finalSnapshot())
}
