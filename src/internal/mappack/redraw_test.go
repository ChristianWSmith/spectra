package mappack

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// uppLevel draws one tile and an index that names the units per px it was drawn at (the real index's Upp),
// so TileDetailDiffers can read the detail back. fail, when set, stops the section with that error.
type uppLevel struct {
	fail error
}

func (l uppLevel) WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error) {
	if l.fail != nil {
		return nil, l.fail
	}
	if err := os.MkdirAll(filepath.Join(dir, "0"), 0o755); err != nil {
		return nil, err
	}
	tile := []byte("tile at " + floatText(upp))
	if err := os.WriteFile(filepath.Join(dir, "0", "0_0.webp"), tile, 0o644); err != nil {
		return nil, err
	}
	idx := radartiles.Index{Tile: radartiles.TileSize, Upp: upp, Levels: 1}
	raw, err := json.Marshal(idx)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), raw, 0o644); err != nil {
		return nil, err
	}
	return &idx, nil
}

func floatText(f float64) string {
	raw, _ := json.Marshal(f)
	return string(raw)
}

// writeOldTiles puts a finished tile set at upp into mapDir: one section with its index and one tile.
func writeOldTiles(t *testing.T, mapDir string, upp float64) {
	t.Helper()
	sec := filepath.Join(mapDir, tilesDirName, "default")
	if err := os.MkdirAll(filepath.Join(sec, "0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sec, "0", "0_0.webp"), []byte("old tile"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(radartiles.Index{Tile: radartiles.TileSize, Upp: upp, Levels: 1})
	if err := os.WriteFile(filepath.Join(sec, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshotTree reads every file under dir into a map of relative path to content.
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTileDetailDiffersOnlyForAnotherDetail pins the check the dialog's Redraw offer reads: a map drawn
// at another units per px differs; one drawn at the chosen detail, or with no tiles, does not.
func TestTileDetailDiffersOnlyForAnotherDetail(t *testing.T) {
	mapDir := t.TempDir()
	if TileDetailDiffers(mapDir, 1.40) {
		t.Error("a map with no tiles counts as differing")
	}
	writeOldTiles(t, mapDir, 1.40)
	if TileDetailDiffers(mapDir, 1.40) {
		t.Error("a map at the chosen detail counts as differing")
	}
	if !TileDetailDiffers(mapDir, 0.35) {
		t.Error("a map at another detail does not count as differing")
	}
}

// TestRedrawMapTilesSwapsOnSuccess pins the success path: the new tiles replace the old ones, the
// staging folder is gone, and the pack's other files are untouched.
func TestRedrawMapTilesSwapsOnSuccess(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &recordingTiles{secs: []string{"default"}, level: uppLevel{}}, nil
	})
	mapDir := t.TempDir()
	writeOldTiles(t, mapDir, 1.40)
	if err := os.WriteFile(filepath.Join(mapDir, "radar.png"), []byte("pack"), 0o644); err != nil {
		t.Fatal(err)
	}
	if note := RedrawMapTiles(context.Background(), "unused", "de_test", mapDir, 0.35, nil); note != "" {
		t.Fatalf("note %q", note)
	}
	if !TileDetailDiffers(mapDir, 1.40) || TileDetailDiffers(mapDir, 0.35) {
		t.Error("the tiles are not drawn at the new detail")
	}
	files := snapshotTree(t, mapDir)
	if _, ok := files[filepath.Join(redrawStagingDir, "tiles", "default", "index.json")]; ok {
		t.Error("the staging folder is left behind")
	}
	if _, ok := files[filepath.Join(tilesOldDir)]; ok {
		t.Error("the old tiles are left behind")
	}
	if files["radar.png"] != "pack" {
		t.Errorf("the pack's radar.png changed: %q", files["radar.png"])
	}
}

// TestRedrawMapTilesFailureKeepsTheOldTiles pins the failure path: a section that fails leaves the old
// tiles byte for byte, writes no tiles.unavailable, and returns the note.
func TestRedrawMapTilesFailureKeepsTheOldTiles(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &recordingTiles{secs: []string{"default"}, level: uppLevel{fail: errors.New("boom")}}, nil
	})
	mapDir := t.TempDir()
	writeOldTiles(t, mapDir, 1.40)
	before := snapshotTree(t, mapDir)
	note := RedrawMapTiles(context.Background(), "unused", "de_test", mapDir, 0.35, nil)
	if note == "" {
		t.Fatal("a failed redraw returns no note")
	}
	if after := snapshotTree(t, mapDir); !reflect.DeepEqual(before, after) {
		t.Errorf("the old tiles changed on failure:\nbefore %v\nafter  %v", before, after)
	}
	if _, err := os.Stat(filepath.Join(mapDir, tilesUnavailableFile)); err == nil {
		t.Error("tiles.unavailable written over good tiles")
	}
}

// TestRedrawMapTilesCancelKeepsTheOldTiles pins the cancel path: a cancelled context leaves the old
// tiles as they were and says so in the note.
func TestRedrawMapTilesCancelKeepsTheOldTiles(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &recordingTiles{secs: []string{"default"}, level: uppLevel{}}, nil
	})
	mapDir := t.TempDir()
	writeOldTiles(t, mapDir, 1.40)
	before := snapshotTree(t, mapDir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	note := RedrawMapTiles(ctx, "unused", "de_test", mapDir, 0.35, nil)
	if note == "" {
		t.Fatal("a cancelled redraw returns no note")
	}
	if after := snapshotTree(t, mapDir); !reflect.DeepEqual(before, after) {
		t.Errorf("the old tiles changed on cancel:\nbefore %v\nafter  %v", before, after)
	}
}

// TestRedrawTilesDrawsOnlyTheDifferingMaps pins the run: a map already at the chosen detail is not
// queued or touched, a differing map is queued, drawn and finished, and the events come in order.
func TestRedrawTilesDrawsOnlyTheDifferingMaps(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &recordingTiles{secs: []string{"default"}, level: uppLevel{}}, nil
	})
	outDir := t.TempDir()
	atDetail := filepath.Join(outDir, "de_same")
	other := filepath.Join(outDir, "de_other")
	writeOldTiles(t, atDetail, 0.35)
	writeOldTiles(t, other, 1.40)
	before := snapshotTree(t, atDetail)

	var events []MapEvent
	failed := RedrawTiles("unused", outDir, []string{"de_same", "de_other"},
		WithTileDetail("uhd8k"), WithMapEvents(func(ev MapEvent) { events = append(events, ev) }))
	if len(failed) != 0 {
		t.Errorf("failed %v, want none", failed)
	}
	if after := snapshotTree(t, atDetail); !reflect.DeepEqual(before, after) {
		t.Error("a map already at the chosen detail was touched")
	}
	if TileDetailDiffers(other, 0.35) {
		t.Error("the differing map was not redrawn")
	}
	var kinds []string
	for _, ev := range events {
		if ev.Map != "de_other" {
			t.Errorf("event for %s, want only de_other: %+v", ev.Map, ev)
		}
		kinds = append(kinds, ev.Kind)
	}
	if len(kinds) < 3 || kinds[0] != MapEventQueued || kinds[len(kinds)-1] != MapEventFinished {
		t.Errorf("event kinds %v, want queued, steps, finished", kinds)
	}
}

// TestRecoverTileSwapAfterACrash pins the repair of a swap a crash interrupted: old tiles with no tiles
// go back; new tiles with the old set beside them drop the old set; the new tiles are left alone.
// TestRecoverTileSwapIfIdleWaitsForTheRun pins the lock: while a run holds extractMu a swap may be between
// its two renames, so the outside repair touches nothing; once the run ends it repairs.
func TestRecoverTileSwapIfIdleWaitsForTheRun(t *testing.T) {
	dir := t.TempDir()
	writeOldTiles(t, dir, 1.40)
	if err := os.Rename(filepath.Join(dir, tilesDirName), filepath.Join(dir, tilesOldDir)); err != nil {
		t.Fatal(err)
	}
	extractMu.Lock()
	if RecoverTileSwapIfIdle(dir) {
		t.Error("the repair ran while a run held the lock")
	}
	if _, err := os.Stat(filepath.Join(dir, tilesOldDir)); err != nil {
		t.Error("the run's old tiles moved while the lock was held")
	}
	if _, err := os.Stat(filepath.Join(dir, tilesDirName)); err == nil {
		t.Error("tiles came back while the lock was held")
	}
	extractMu.Unlock()
	if !RecoverTileSwapIfIdle(dir) {
		t.Fatal("the repair did not run once the lock was free")
	}
	if !TileDetailDiffers(dir, 0.35) {
		t.Error("the old tiles did not come back after the wait")
	}
}

func TestRecoverTileSwapAfterACrash(t *testing.T) {
	onlyOld := t.TempDir()
	writeOldTiles(t, onlyOld, 1.40)
	if err := os.Rename(filepath.Join(onlyOld, tilesDirName), filepath.Join(onlyOld, tilesOldDir)); err != nil {
		t.Fatal(err)
	}
	RecoverTileSwap(onlyOld)
	if !TileDetailDiffers(onlyOld, 0.35) {
		t.Error("the old tiles did not come back after the crash")
	}
	if _, err := os.Stat(filepath.Join(onlyOld, tilesOldDir)); err == nil {
		t.Error("tiles.old left behind after the restore")
	}

	both := t.TempDir()
	writeOldTiles(t, both, 1.40)
	if err := os.Rename(filepath.Join(both, tilesDirName), filepath.Join(both, tilesOldDir)); err != nil {
		t.Fatal(err)
	}
	writeOldTiles(t, both, 0.35)
	RecoverTileSwap(both)
	if _, err := os.Stat(filepath.Join(both, tilesOldDir)); err == nil {
		t.Error("tiles.old kept beside the new tiles")
	}
	if TileDetailDiffers(both, 0.35) {
		t.Error("the new tiles were touched by the repair")
	}
}

// TestRedrawPanicGivesTheTokenBack pins the heavy token on a panic: a map whose work panics (here its
// event sink) is that map's failure, its token is given back, and the next acquire goes through.
func TestRedrawPanicGivesTheTokenBack(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &recordingTiles{secs: []string{"default"}, level: uppLevel{}}, nil
	})
	outDir := t.TempDir()
	writeOldTiles(t, filepath.Join(outDir, "de_boom"), 1.40)
	b := budget.New(1)
	b.SetHeadroom(0)
	failed := RedrawTiles("unused", outDir, []string{"de_boom"}, WithTileDetail("uhd8k"), WithBudget(b), WithMapEvents(func(ev MapEvent) {
		if ev.Kind == MapEventStep && ev.Step == MapStepPlanning {
			panic("sink failed")
		}
	}))
	if len(failed) != 1 || failed[0] != "de_boom" {
		t.Errorf("failed = %v, want [de_boom]", failed)
	}
	got := make(chan struct{})
	go func() {
		h := b.AcquireHeavyNamed(HeavyKindMapDrawing, "next")
		h.Release()
		close(got)
	}()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the token of the panicking map was not given back")
	}
}

// gateLevel draws one block (reporting the growth at its first block) and then waits for release before it
// returns; started is closed when its drawing begins.
type gateLevel struct {
	started, grown chan struct{}
	release        chan struct{}
}

func (g gateLevel) WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error) {
	close(g.started)
	progress(1, 3) // the first drawn block: the growth is reported
	close(g.grown)
	<-g.release
	return nil, errors.New("gate closed")
}

// TestRedrawMapsRunInParallelAfterGrowth pins the parallel run: the second map starts once the first one
// has reported its growth, while the first still draws; the heavy growth is one at a time.
func TestRedrawMapsRunInParallelAfterGrowth(t *testing.T) {
	first := gateLevel{started: make(chan struct{}), grown: make(chan struct{}), release: make(chan struct{})}
	second := gateLevel{started: make(chan struct{}), grown: make(chan struct{}), release: make(chan struct{})}
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		lv := second
		if mapName == "de_a" {
			lv = first
		}
		return &recordingTiles{secs: []string{"default"}, level: lv}, nil
	})
	outDir := t.TempDir()
	writeOldTiles(t, filepath.Join(outDir, "de_a"), 1.40)
	writeOldTiles(t, filepath.Join(outDir, "de_b"), 1.40)
	b := budget.New(2)
	b.SetHeadroom(0)
	done := make(chan []string)
	go func() {
		done <- RedrawTiles("unused", outDir, []string{"de_a", "de_b"}, WithTileDetail("uhd8k"), WithBudget(b))
	}()
	select {
	case <-first.grown:
	case <-time.After(5 * time.Second):
		t.Fatal("the first map never reported its growth")
	}
	select {
	case <-second.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the second map did not start after the first reported its growth")
	}
	close(first.release)
	close(second.release)
	if failed := <-done; len(failed) != 2 {
		t.Errorf("failed = %v, want both gated maps to end failed", failed)
	}
}
