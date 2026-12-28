package mappack

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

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
	notes := RedrawTiles("unused", outDir, []string{"de_same", "de_other"},
		WithTileDetail("uhd8k"), WithMapEvents(func(ev MapEvent) { events = append(events, ev) }))
	if len(notes) != 0 {
		t.Errorf("notes %v, want none", notes)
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
