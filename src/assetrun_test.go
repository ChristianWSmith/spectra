package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// recorder collects every emitted snapshot of a run.
type recorder struct {
	mu    sync.Mutex
	snaps []assetRunSnapshot
}

func (r *recorder) emit(s assetRunSnapshot) {
	r.mu.Lock()
	r.snaps = append(r.snaps, s)
	r.mu.Unlock()
}

func rowOf(t *testing.T, s assetRunSnapshot, id string) assetRunItem {
	t.Helper()
	for _, it := range s.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("no row %q in %+v", id, s.Items)
	return assetRunItem{}
}

func queueMap(r *assetRun, name string, parts ...string) {
	r.mapEvent(mappack.MapEvent{Map: name, Kind: mappack.MapEventQueued, Parts: parts})
}

func TestAssetRunStartsWithTheInstallRowsQueued(t *testing.T) {
	r := newAssetRunKind(nil, false)
	s := *r.snapshot()
	if !s.Active {
		t.Fatal("a new run is active")
	}
	for _, id := range []string{runKindIcons, runKindSounds, runKindWeapons, runKindPromote} {
		if it := rowOf(t, s, id); it.State != runQueued {
			t.Errorf("%s starts %q, want queued", id, it.State)
		}
	}
	if s.Fraction != 0 {
		t.Errorf("overall fraction before any work = %v, want 0", s.Fraction)
	}
}

func TestAssetRunMapStepsAndTileNote(t *testing.T) {
	r := newAssetRunKind(nil, false)
	queueMap(r, "de_dust2", mappack.MapPartPack, mappack.MapPartTiles)
	r.mapEvent(mappack.MapEvent{Map: "de_dust2", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	if it := rowOf(t, *r.snapshot(), "map:de_dust2"); it.State != runRunning || it.Step != mappack.MapStepPack {
		t.Fatalf("pack step row = %+v", it)
	}
	r.mapEvent(mappack.MapEvent{Map: "de_dust2", Kind: mappack.MapEventStep, Step: mappack.MapStepPlanning, Fraction: 0.5})
	r.mapEvent(mappack.MapEvent{Map: "de_dust2", Kind: mappack.MapEventStep, Step: mappack.MapStepDrawing, Fraction: 0.5, Done: 12, Total: 43})
	it := rowOf(t, *r.snapshot(), "map:de_dust2")
	if it.Step != mappack.MapStepDrawing || it.Done != 12 || it.Total != 43 {
		t.Fatalf("drawing row = %+v, want drawing 12 of 43", it)
	}
	// A tile note is a done map WITH its note, not a failure.
	r.mapEvent(mappack.MapEvent{Map: "de_dust2", Kind: mappack.MapEventFinished, Note: "de_dust2: radar tiles not made"})
	it = rowOf(t, *r.snapshot(), "map:de_dust2")
	if it.State != runDone || it.Note == "" || it.Error != "" {
		t.Fatalf("a map with a tile note = %+v, want done with the note", it)
	}
}

func TestAssetRunFailedMapIsFirstAndVisibleAtOnce(t *testing.T) {
	r := newAssetRunKind(nil, false)
	for i := 0; i < 13; i++ {
		queueMap(r, fmt.Sprintf("de_map%02d", i), mappack.MapPartPack, mappack.MapPartTiles)
	}
	r.mapEvent(mappack.MapEvent{Map: "de_map07", Kind: mappack.MapEventFinished, Err: "pack: bad vpk"})
	s := *r.snapshot()
	if len(s.Items) != 17 {
		t.Fatalf("rows = %d, want 4 install rows and 13 maps", len(s.Items))
	}
	if first := s.Items[0]; first.ID != "map:de_map07" || first.State != runFailed || first.Error == "" {
		t.Fatalf("the failed map is not the first row: %+v", first)
	}
}

func TestAssetRunOrdersDoneThenRunningThenQueued(t *testing.T) {
	r := newAssetRunKind(nil, false)
	queueMap(r, "a", mappack.MapPartPack)
	queueMap(r, "b", mappack.MapPartPack)
	r.mapEvent(mappack.MapEvent{Map: "b", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventFinished})
	s := *r.snapshot()
	var order []string
	for _, it := range s.Items {
		order = append(order, it.State)
	}
	// Done a first (finished rows come before the running ones), then running b, then the queued rows.
	if order[0] != runDone || order[1] != runRunning || order[2] != runQueued {
		t.Fatalf("row states in order = %v", order)
	}
}

func TestAssetRunOverallNeverFalls(t *testing.T) {
	r := newAssetRunKind(nil, false)
	r.family(assetFamilyMapPacks, assetStagePart, 0, 100)
	last := 0.0
	check := func(where string) {
		t.Helper()
		f := r.snapshot().Fraction
		if f < last {
			t.Fatalf("overall fell at %s: %v after %v", where, f, last)
		}
		last = f
	}
	for i := 1; i <= 100; i += 7 {
		r.family(assetFamilyMapPacks, assetStagePart, i, 100)
		check("maps")
	}
	// A late, lower map payload must not pull the overall back.
	r.family(assetFamilyMapPacks, assetStagePart, 10, 100)
	check("late map payload")
	r.family(assetFamilyMapPacks, assetStagePart, 100, 100)
	check("maps done")
	r.family(assetFamilyIcons, assetStageExtract, 0, 0)
	check("icons announce")
	r.family(assetFamilyIcons, assetStageExtract, 1, 1)
	check("icons done")
	r.family(assetFamilyPromote, assetStagePromote, 0, 0)
	r.family(assetFamilyPromote, assetStagePromote, 1, 1)
	check("promote")
	if last != 1 {
		t.Fatalf("a run that promoted ends at %v, want 1", last)
	}
}

func TestAssetRunFinishSkipsWhatNeverStarted(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, false)
	queueMap(r, "a", mappack.MapPartPack)
	r.settle(map[string]extractStep{stepNameIcons: {Name: stepNameIcons, Errors: []string{"icons: boom"}}}, "")
	r.finish()
	if r.snapshot() != nil {
		t.Fatal("a finished run must read as no run")
	}
	last := rec.snaps[len(rec.snaps)-1]
	if last.Active {
		t.Fatal("the closing snapshot still reads active")
	}
	if rowOf(t, last, "map:a").State != runSkipped || rowOf(t, last, runKindSounds).State != runSkipped {
		t.Fatalf("rows that never started must read skipped: %+v", last.Items)
	}
	if rowOf(t, last, runKindIcons).State != runFailed {
		t.Fatal("the failed icons row lost its failure")
	}
}

func TestAssetRunNilRunReadsAsNoRun(t *testing.T) {
	var r *assetRun
	if r.snapshot() != nil {
		t.Fatal("a nil run is no run")
	}
}

func TestAssetRunThrottlesProgressButNeverStateChanges(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, false)
	before := len(rec.snaps)
	// Many progress ticks inside one window: at most one emits.
	for i := 0; i < 500; i++ {
		r.family(assetFamilyMapPacks, assetStagePart, i, 500)
	}
	if got := len(rec.snaps) - before; got > 2 {
		t.Fatalf("500 progress ticks in one window emitted %d snapshots", got)
	}
	// A state change always emits, whatever the window.
	before = len(rec.snaps)
	queueMap(r, "a", mappack.MapPartPack)
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventFinished, Err: "x"})
	if got := len(rec.snaps) - before; got < 2 {
		t.Fatalf("state changes emitted %d snapshots, want each one", got)
	}
}

func TestAssetRunParallelMapJobs(t *testing.T) {
	r := newAssetRunKind(nil, false)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		name := fmt.Sprintf("de_p%02d", i)
		queueMap(r, name, mappack.MapPartPack, mappack.MapPartTiles)
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			r.mapEvent(mappack.MapEvent{Map: name, Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
			r.family(assetFamilyMapPacks, assetStagePart, 1, 2)
			r.mapEvent(mappack.MapEvent{Map: name, Kind: mappack.MapEventFinished})
		}(name)
	}
	wg.Wait()
	s := *r.snapshot()
	for _, it := range s.Items {
		if it.Kind == runKindMap && it.State != runDone {
			t.Fatalf("%s ended %q", it.ID, it.State)
		}
	}
}

func TestAssetRunGetterReadsTheRunInProgress(t *testing.T) {
	s := &MapPackService{}
	if s.AssetRun() != nil {
		t.Fatal("no run: the getter returns nil")
	}
	r, _ := s.beginRun(nil)
	if r == nil {
		t.Fatal("a read must start on an idle service")
	}
	queueMap(r, "de_mirage", mappack.MapPartPack)
	got := s.AssetRun()
	if got == nil || len(got.Items) == 0 {
		t.Fatalf("a view opened mid-run reads the list, got %+v", got)
	}
	s.endRun(r)
	if s.AssetRun() != nil {
		t.Fatal("cleared run: the getter returns nil")
	}
}

func TestAssetRunSettleMarksStepsFromTheReport(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, false)
	r.settle(map[string]extractStep{
		stepNameIcons:   {Name: stepNameIcons, Count: 80},
		stepNameSounds:  {Name: stepNameSounds, Errors: []string{"VPK unreadable"}},
		stepNameWeapons: {Name: stepNameWeapons, Count: 62},
	}, "")
	r.finish()
	last := rec.snaps[len(rec.snaps)-1]
	if rowOf(t, last, runKindIcons).State != runDone || rowOf(t, last, runKindWeapons).State != runDone {
		t.Fatalf("clean steps must read done: %+v", last.Items)
	}
	sounds := rowOf(t, last, runKindSounds)
	if sounds.State != runFailed || sounds.Error != "VPK unreadable" {
		t.Fatalf("a failed step must read failed with its error: %+v", sounds)
	}
	if rowOf(t, last, runKindPromote).State != runSkipped {
		t.Fatal("a run that never promoted leaves the install row skipped")
	}
}

func TestAssetRunSettleFailsTheInstallRow(t *testing.T) {
	r := newAssetRunKind(nil, false)
	r.settle(nil, "extract: could not apply the new data (previous data kept)")
	it := rowOf(t, *r.snapshot(), runKindPromote)
	if it.State != runFailed || it.Error == "" {
		t.Fatalf("a failed promote must fail the install row: %+v", it)
	}
}

// TestRedrawRunHasOnlyMapRows pins that a map redraw's run lists the maps and nothing else: no icons,
// sounds, weapons or install row, and the overall fraction is the map part stream alone.
func TestRedrawRunHasOnlyMapRows(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, true)
	s := *r.snapshot()
	if len(s.Items) != 0 {
		t.Fatalf("a redraw run starts with no rows, got %+v", s.Items)
	}
	queueMap(r, "de_dust2", mappack.MapPartPack, mappack.MapPartTiles)
	r.family(assetFamilyMapPacks, assetStagePart, 1, 2)
	if got := r.snapshot().Fraction; got != 0.5 {
		t.Fatalf("half of the map part stream reads %v, want 0.5: no step weight dilutes it", got)
	}
	r.family(assetFamilyMapPacks, assetStagePart, 2, 2)
	r.finish()
	last := rec.snaps[len(rec.snaps)-1]
	if len(last.Items) != 1 || last.Items[0].ID != "map:de_dust2" {
		t.Fatalf("the closing snapshot lists %+v, want the one map row", last.Items)
	}
	if last.Items[0].State != runSkipped {
		t.Errorf("a map that never started reads %q, want skipped", last.Items[0].State)
	}
	if last.Fraction != 1 {
		t.Errorf("the overall fraction of the map part stream at its end = %v, want 1", last.Fraction)
	}
}

// TestAssetRunSnapshotsCarryOrder pins the order the frontend keeps: every snapshot of a run carries
// the run's id and a sequence number that rises with each change, and a later run has a larger id.
func TestAssetRunSnapshotsCarryOrder(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, false)
	queueMap(r, "de_dust2", mappack.MapPartPack)
	r.mapEvent(mappack.MapEvent{Map: "de_dust2", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	r.finish()
	r2 := newAssetRunKind(nil, false)
	if r2.id <= r.id {
		t.Fatal("a later run must have a larger id")
	}
	var prev int64
	for i, s := range rec.snaps {
		if s.Run != rec.snaps[0].Run {
			t.Fatalf("snapshot %d has run %d, want %d", i, s.Run, rec.snaps[0].Run)
		}
		if s.Seq <= prev {
			t.Fatalf("snapshot %d has seq %d, not above %d", i, s.Seq, prev)
		}
		prev = s.Seq
	}
}

// rowIDs is the run's rows in the list's order.
func rowIDs(t *testing.T, r *assetRun) []string {
	t.Helper()
	s := r.snapshot()
	if s == nil {
		t.Fatal("the run reads as no run")
	}
	ids := make([]string, 0, len(s.Items))
	for _, it := range s.Items {
		ids = append(ids, it.ID)
	}
	return ids
}

func wantRowIDs(t *testing.T, step string, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: row order = %v, want %v", step, got, want)
	}
}

// The list is: failed rows in the order they failed, done rows in the order they finished, running rows
// the one that started last first, waiting rows in their order with the install row last, then the rows
// a failed run never started. Two rows that finish out of their start order keep the finish order.
func TestAssetRunRowOrderFollowsStartAndFinish(t *testing.T) {
	r := newAssetRunKind(nil, false)
	queueMap(r, "a", mappack.MapPartPack)
	queueMap(r, "b", mappack.MapPartPack)
	queueMap(r, "c", mappack.MapPartPack)
	wantRowIDs(t, "queued", rowIDs(t, r), []string{"icons", "sounds", "weapons", "map:a", "map:b", "map:c", "promote"})

	// a starts, then b: b started last, so it is on top of the running rows.
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	r.mapEvent(mappack.MapEvent{Map: "b", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	wantRowIDs(t, "two running", rowIDs(t, r), []string{"map:b", "map:a", "icons", "sounds", "weapons", "map:c", "promote"})

	// b finishes first, then a: the done rows keep their finish order, not their start order.
	r.mapEvent(mappack.MapEvent{Map: "b", Kind: mappack.MapEventFinished})
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventFinished})
	wantRowIDs(t, "b then a finished", rowIDs(t, r), []string{"map:b", "map:a", "icons", "sounds", "weapons", "map:c", "promote"})

	// c fails: failed rows stay on top, ahead of the done ones.
	r.mapEvent(mappack.MapEvent{Map: "c", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	r.mapEvent(mappack.MapEvent{Map: "c", Kind: mappack.MapEventFinished, Err: "boom"})
	wantRowIDs(t, "c failed", rowIDs(t, r), []string{"map:c", "map:b", "map:a", "icons", "sounds", "weapons", "promote"})

	// The install row starts and the steps finish; the install row finishes last and stays last.
	r.family(assetFamilyPromote, "", 0, 1)
	wantRowIDs(t, "install running", rowIDs(t, r), []string{"map:c", "map:b", "map:a", "promote", "icons", "sounds", "weapons"})
	r.finishRow(runKindIcons, "")
	r.finishRow(runKindSounds, "")
	r.finishRow(runKindWeapons, "")
	r.family(assetFamilyPromote, "", 1, 1)
	wantRowIDs(t, "all done", rowIDs(t, r), []string{"map:c", "map:b", "map:a", "icons", "sounds", "weapons", "promote"})
}

// A row that never started because the run ended sits after the waiting rows, and install stays last of
// the waiting rows even when it was queued first.
func TestAssetRunNotStartedRowsFollowWaitingRows(t *testing.T) {
	rec := &recorder{}
	r := newAssetRunKind(rec.emit, false)
	queueMap(r, "a", mappack.MapPartPack)
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventStep, Step: mappack.MapStepPack})
	r.mapEvent(mappack.MapEvent{Map: "a", Kind: mappack.MapEventFinished, Err: "boom"})
	queueMap(r, "b", mappack.MapPartPack)
	r.finish()
	last := rec.snaps[len(rec.snaps)-1]
	var got []string
	for _, it := range last.Items {
		got = append(got, it.ID)
	}
	wantRowIDs(t, "run ended", got, []string{"map:a", "icons", "sounds", "weapons", "promote", "map:b"})
	if rowOf(t, last, "map:b").State != runSkipped || rowOf(t, last, runKindPromote).State != runSkipped {
		t.Fatalf("the rows that never started read skipped: %+v", last.Items)
	}
}

// The snapshot names the run's kind, so the page decides what a run shows from Go, not by guessing: a
// read is the default, and the render, import and export runs carry their own kind.
func TestAssetRunSnapshotCarriesItsKind(t *testing.T) {
	if got := newAssetRunKind(nil, false).snapshot().Kind; got != assetKindRead {
		t.Fatalf("a read's snapshot kind = %q", got)
	}
	for _, kind := range []string{assetKindRender, assetKindImport, assetKindExport} {
		r := newAssetRunKind(nil, true)
		r.kind = kind
		if got := r.snapshot().Kind; got != kind {
			t.Fatalf("snapshot kind = %q, want %q", got, kind)
		}
	}
}

// The overall bar stays under full while the install row runs: 0.99 at most, however many map rows are
// done. The install's stages move its row, and the bar reads 100 only when the install row is done.
func TestOverallBarStaysShortOfFullUntilTheInstallEnds(t *testing.T) {
	r := newAssetRunKind(nil, false)
	r.family(assetFamilyMapPacks, assetStagePart, 1000, 1000)
	r.family(assetFamilyIcons, assetStageExtract, 1, 1)
	r.family(assetFamilySounds, assetStageExtract, 1, 1)
	r.family(assetFamilyWeapons, assetStageExtract, 1, 1)
	r.family(assetFamilyPromote, assetStagePromote, 0, 4)
	if last := r.snapshot(); last.Fraction > overallInstallCap {
		t.Fatalf("bar = %v while the install runs, want at most %v", last.Fraction, overallInstallCap)
	}
	r.family(assetFamilyPromote, assetStagePromote, 2, 4)
	if last := r.snapshot(); last.Fraction > overallInstallCap {
		t.Fatalf("bar = %v mid-install, want at most %v", last.Fraction, overallInstallCap)
	}
	for _, it := range r.snapshot().Items {
		if it.ID == runKindPromote && (it.State != runRunning || it.Fraction != 0.5) {
			t.Fatalf("install row = %+v, want running at half", it)
		}
	}
	r.family(assetFamilyPromote, assetStagePromote, 4, 4)
	if last := r.snapshot(); last.Fraction != 1 {
		t.Fatalf("bar = %v after the install, want 1", last.Fraction)
	}
}

// runStepsThroughEnding drives the real read sequence (runCS2ExtractionEnding) into a run and returns it.
// failIcons makes the icons step return an error; inSounds runs inside the sounds step (after icons has
// returned, before sounds ends).
func runStepsThroughEnding(t *testing.T, f runFixture, failIcons bool, inSounds func(r *assetRun)) *assetRun {
	t.Helper()
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	installRunFixture(t, f)
	if failIcons {
		prevIcons := extractIcons
		extractIcons = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]string, []string, error) {
			return nil, nil, fmt.Errorf("icons: boom")
		}
		t.Cleanup(func() { extractIcons = prevIcons })
	}
	r := newAssetRunKind(nil, false)
	if inSounds != nil {
		prev := extractSounds
		extractSounds = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]string, []string, error) {
			inSounds(r)
			return prev(cs2Dir, outDir, opts...)
		}
		t.Cleanup(func() { extractSounds = prev })
	}
	st := openGateStore(t)
	progress := func(family, stage string, done, total int) { r.family(family, stage, done, total) }
	rep := runCS2ExtractionEnding(context.Background(), "/fake/cs2", runSelection, progress, nil, st, nil, r.mapEvent, r.stepEnded)
	steps := map[string]extractStep{}
	for _, s := range rep.Steps {
		steps[s.Name] = s
	}
	r.settle(steps, rep.PromoteError)
	return r
}

// doneRowIDs lists the ended rows in the order they ended (the snapshot's order for done rows).
func doneRowIDs(r *assetRun) []string {
	var ids []string
	for _, it := range r.snapshot().Items {
		if it.State == runDone || it.State == runFailed {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

// A finished read's rows end in the order the steps really ended: icons, sounds, weapons, and the install
// last. (The fixture emits no map events, so the map rows are not in this list.) Icons is done while the sounds step still runs.
func TestReadRowsEndInStepOrderWithInstallLast(t *testing.T) {
	var iconsWhileSounds string
	r := runStepsThroughEnding(t, runFixture{pack: runPack(runMap), weapons: runWeapons()}, false, func(r *assetRun) {
		if it := r.byID[runKindIcons]; it != nil {
			iconsWhileSounds = it.State
		}
	})
	if iconsWhileSounds != runDone {
		t.Errorf("icons while the sounds step runs = %q, want done", iconsWhileSounds)
	}
	want := []string{runKindIcons, runKindSounds, runKindWeapons, runKindPromote}
	if got := doneRowIDs(r); !slices.Equal(got, want) {
		t.Errorf("rows ended in order %v, want %v", got, want)
	}
}

// A failed step's row fails when the step returns, and the settle that follows keeps it failed (it is not
// moved or ended again). A failed read installs nothing.
func TestFailedStepRowFailsAtOnceAndSettleKeepsIt(t *testing.T) {
	var iconsWhileSounds string
	r := runStepsThroughEnding(t, runFixture{pack: runPack(runMap), weapons: runWeapons()}, true, func(r *assetRun) {
		if it := r.byID[runKindIcons]; it != nil {
			iconsWhileSounds = it.State
		}
	})
	if iconsWhileSounds != runFailed {
		t.Errorf("failed icons while sounds runs = %q, want failed at once", iconsWhileSounds)
	}
	it := r.byID[runKindIcons]
	if it.State != runFailed || it.Error == "" {
		t.Errorf("icons row = %+v, want failed with its error", it)
	}
	// The failed read does not install: the other steps still end in order, and the failed icons row
	// comes first (failed rows sort ahead of done ones) and stays failed after settle.
	if got, want := doneRowIDs(r), []string{runKindIcons, runKindSounds, runKindWeapons}; !slices.Equal(got, want) {
		t.Errorf("ended rows = %v, want %v", got, want)
	}
}
