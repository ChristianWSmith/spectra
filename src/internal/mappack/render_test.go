package mappack

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// uppLevel draws one tile and an index that names the units per px it was drawn at, so RenderUpp can
// read the resolution back. fail, when set, stops the section with that error.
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
	if err := os.WriteFile(filepath.Join(dir, "0", "0_0.webp"), []byte("render tile"), 0o644); err != nil {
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

// uppSource is a tile source of the given sections; failAt names the section whose level fails.
type uppSource struct {
	secs   []string
	failAt string
	err    error // the error the failing section returns (default: a fake one)
}

func (s *uppSource) Sections() []string { return s.secs }
func (s *uppSource) Close()             {}
func (s *uppSource) Level(ctx context.Context, section string) (tileLevel, error) {
	if section == s.failAt {
		if s.err != nil {
			return uppLevel{fail: s.err}, nil
		}
		return uppLevel{fail: errors.New("fake: no nav mesh")}, nil
	}
	return uppLevel{}, nil
}

// snapshotTree reads every file under dir into a map of relative path to content ("" for a missing dir).
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(raw)
		return nil
	})
	return out
}

// writeRender puts a finished render at upp into root/<map>: one section with its index and one tile.
func writeRender(t *testing.T, root, mapName string, upp float64, content string) {
	t.Helper()
	sec := filepath.Join(root, mapName, "default")
	if err := os.MkdirAll(filepath.Join(sec, "0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sec, "0", "0_0.webp"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(radartiles.Index{Tile: radartiles.TileSize, Upp: upp, Levels: 1})
	if err := os.WriteFile(filepath.Join(sec, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestResolutionsAndTheReadsRadarWeight pins the resolution keys: a stored "radar", an unknown key and
// unset all read as fhd, the four keys are kept, and the read's radar tiles weigh the radar share.
func TestResolutionsAndTheReadsRadarWeight(t *testing.T) {
	for in, want := range map[string]string{"fhd": "fhd", "qhd": "qhd", "uhd4k": "uhd4k", "radar": "fhd", "": "fhd", "junk": "fhd"} {
		if got := NormalizeTileDetail(in); got != want {
			t.Errorf("NormalizeTileDetail(%q) = %q, want %q", in, got, want)
		}
	}
	if TileDetailUpp("uhd4k") != 0.70 || TileDetailUpp("radar") != 1.40 {
		t.Errorf("units per px: uhd4k %v, radar %v", TileDetailUpp("uhd4k"), TileDetailUpp("radar"))
	}
	if ValidTileDetail("nope") || ValidTileDetail("radar") || !ValidTileDetail("uhd4k") {
		t.Error("ValidTileDetail accepts a cut or unknown resolution")
	}
	if got := TileWeight(0); got != radarTileWeight {
		t.Errorf("read's radar tiles weigh %d, want %d", got, radarTileWeight)
	}
	// the pinned shares of the kept resolutions: the drawing at uhd4k is the anchor, the others scale from it
	for upp, want := range map[float64]int{1.40: 17, 1.05: 30, 0.70: 68} {
		if plan, draw := TileWeights(upp); plan != 45 || draw != want {
			t.Errorf("TileWeights(%v) = %d+%d, want 45+%d", upp, plan, draw, want)
		}
	}
	if got := TileWeight(0.70); got != 113 {
		t.Errorf("uhd4k render weighs %d, want 113", got)
	}
}

// TestRenderSwapsOnSuccess: a render is drawn beside the old one and swapped in whole; nothing is left
// beside it.
func TestRenderSwapsOnSuccess(t *testing.T) {
	root := t.TempDir()
	writeRender(t, root, "de_x", 1.40, "old")
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default", "upper"}}, nil
	})
	if err := RenderMapTiles(context.Background(), "", "de_x", root, 0.70, nil); err != nil {
		t.Fatalf("render: %v", err)
	}
	if upp, ok := RenderUpp(root, "de_x"); !ok || upp != 0.70 {
		t.Fatalf("RenderUpp = %v, %v; want 0.70, true", upp, ok)
	}
	if key, _ := TileDetailKeyOf(0.70); key != "uhd4k" {
		t.Errorf("key of 0.70 = %q", key)
	}
	for _, name := range listDirNames(t, root) {
		if name != "de_x" {
			t.Errorf("stray entry %q beside the render", name)
		}
	}
}

// TestRenderFailureKeepsTheOldRender: a section that fails leaves the old render byte-identical, and no
// staging folder behind.
func TestRenderFailureKeepsTheOldRender(t *testing.T) {
	root := t.TempDir()
	writeRender(t, root, "de_x", 1.40, "old")
	before := snapshotTree(t, root)
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default", "upper"}, failAt: "upper"}, nil
	})
	if err := RenderMapTiles(context.Background(), "", "de_x", root, 0.70, nil); err == nil {
		t.Fatal("a failing section made a render")
	}
	after := snapshotTree(t, root)
	if len(before) != len(after) {
		t.Fatalf("render tree changed: %v -> %v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("file %s changed", k)
		}
	}
	for _, name := range listDirNames(t, root) {
		if name != "de_x" {
			t.Errorf("stray entry %q after a failed render", name)
		}
	}
}

// TestRenderCancelKeepsTheOldRender: a cancelled render says so and keeps the old render.
func TestRenderCancelKeepsTheOldRender(t *testing.T) {
	root := t.TempDir()
	writeRender(t, root, "de_x", 1.05, "old")
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default"}}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RenderMapTiles(ctx, "", "de_x", root, 0.70, nil); err == nil {
		t.Fatal("a cancelled render reported success")
	}
	if upp, ok := RenderUpp(root, "de_x"); !ok || upp != 1.05 {
		t.Fatalf("old render lost: %v, %v", upp, ok)
	}
}

// TestRecoverRenderRootAfterACrash: an interrupted swap is finished or undone at start-up.
func TestRecoverRenderRootAfterACrash(t *testing.T) {
	root := t.TempDir()
	// the old render moved aside, the new one never came in: the old one goes back
	writeRender(t, root, "a", 1.40, "old-a")
	if err := os.Rename(filepath.Join(root, "a"), filepath.Join(root, "a.old")); err != nil {
		t.Fatal(err)
	}
	// the new one came in and the old one still waits: the old one is removed
	writeRender(t, root, "b", 0.70, "new-b")
	writeRender(t, root, "b.old", 1.40, "old-b")
	// a render never swapped in is removed
	writeRender(t, root, "c.new", 0.70, "staged-c")
	RecoverRenderRoot(root)
	if upp, ok := RenderUpp(root, "a"); !ok || upp != 1.40 {
		t.Errorf("a not restored: %v, %v", upp, ok)
	}
	if upp, ok := RenderUpp(root, "b"); !ok || upp != 0.70 {
		t.Errorf("b not kept: %v, %v", upp, ok)
	}
	for _, name := range []string{"a.old", "b.old", "c.new"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			t.Errorf("%s left after recovery", name)
		}
	}
}

// TestRenderUppNeedsEverySection: a folder with a section lacking its index is not a complete render.
func TestRenderUppNeedsEverySection(t *testing.T) {
	root := t.TempDir()
	writeRender(t, root, "de_x", 0.70, "r")
	if err := os.MkdirAll(filepath.Join(root, "de_x", "upper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := RenderUpp(root, "de_x"); ok {
		t.Fatal("an incomplete render reads as complete")
	}
	if _, ok := RenderUpp(root, "missing"); ok {
		t.Fatal("a map with no render reads as complete")
	}
}

// TestReadLeavesTheRenderAlone: the read's radar tiles are staged and written inside the pack folder only;
// a render in the render root is byte-identical afterwards.
func TestReadLeavesTheRenderAlone(t *testing.T) {
	base := t.TempDir()
	packs := filepath.Join(base, "maps")
	renders := filepath.Join(base, "map-renders")
	writeRender(t, renders, "de_x", 0.70, "render")
	before := snapshotTree(t, renders)
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default"}}, nil
	})
	mapDir := filepath.Join(packs, "de_x")
	if note := extractMapTiles(context.Background(), "", "de_x", mapDir, nil); note != "" {
		t.Fatalf("radar tiles note = %q", note)
	}
	after := snapshotTree(t, renders)
	if len(before) != len(after) {
		t.Fatalf("render root changed: %v -> %v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("render file %s changed", k)
		}
	}
	if _, ok := RenderUpp(renders, "de_x"); !ok {
		t.Fatal("the render is no longer complete")
	}
}

// TestRenderTilesReturnsTheFailedMaps: RenderTiles draws every named map and returns the ones not made, in
// the order given; the others are swapped in.
func TestRenderTilesReturnsTheFailedMaps(t *testing.T) {
	root := t.TempDir()
	writeRender(t, root, "de_bad", 1.40, "old")
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		if mapName == "de_bad" {
			return &uppSource{secs: []string{"default"}, failAt: "default"}, nil
		}
		return &uppSource{secs: []string{"default"}}, nil
	})
	failed := RenderTiles("", root, []string{"de_bad", "de_ok"}, 0.70)
	if len(failed) != 1 || failed[0].Map != "de_bad" || failed[0].Cause != "fake: no nav mesh" {
		t.Fatalf("failed = %+v, want de_bad with its cause", failed)
	}
	if upp, ok := RenderUpp(root, "de_ok"); !ok || upp != 0.70 {
		t.Errorf("de_ok not rendered: %v, %v", upp, ok)
	}
	if upp, ok := RenderUpp(root, "de_bad"); !ok || upp != 1.40 {
		t.Errorf("de_bad's old render changed: %v, %v", upp, ok)
	}
}

// TestRenderEventsCoverOnlyItsMaps: the render's queued rows are the named maps, and each ends finished.
func TestRenderEventsCoverOnlyItsMaps(t *testing.T) {
	root := t.TempDir()
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default"}}, nil
	})
	var queued, finished []string
	RenderTiles("", root, []string{"de_a"}, 0.70, WithMapEvents(func(ev MapEvent) {
		switch ev.Kind {
		case MapEventQueued:
			queued = append(queued, ev.Map)
		case MapEventFinished:
			finished = append(finished, ev.Map)
		}
	}))
	if len(queued) != 1 || queued[0] != "de_a" || len(finished) != 1 || finished[0] != "de_a" {
		t.Fatalf("queued %v, finished %v", queued, finished)
	}
}

// TestRenderFailureCarriesTheInnermostCause pins the cause a user reads: a full disk is named by the
// system's own message, not by the prefixes the drawing wraps it in, and the map keeps its radar.
func TestRenderFailureCarriesTheInnermostCause(t *testing.T) {
	enospc := &os.PathError{Op: "write", Path: "/x/0_0.webp", Err: syscall.ENOSPC}
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &uppSource{secs: []string{"default", "upper"}, failAt: "upper", err: enospc}, nil
	})
	for _, withOld := range []bool{false, true} {
		root := t.TempDir()
		if withOld {
			writeRender(t, root, "de_x", 1.40, "old")
		}
		failed := RenderTiles("", root, []string{"de_x"}, 0.70)
		if len(failed) != 1 {
			t.Fatalf("withOld=%v: failed = %+v", withOld, failed)
		}
		f := failed[0]
		if f.Cause != "no space left on device" || f.Cancelled {
			t.Errorf("withOld=%v: cause %q, cancelled %v", withOld, f.Cause, f.Cancelled)
		}
		want := "The render could not be made: no space left on device. The map keeps the radar it had."
		if f.Text() != want {
			t.Errorf("withOld=%v: text = %q", withOld, f.Text())
		}
		if withOld {
			if upp, ok := RenderUpp(root, "de_x"); !ok || upp != 1.40 {
				t.Errorf("the old render was not kept: %v, %v", upp, ok)
			}
		}
	}
}

// TestRenderFailureWordingForACancel pins the cancelled wording.
func TestRenderFailureWordingForACancel(t *testing.T) {
	f := RenderFailure{Map: "de_x", Cause: "context canceled", Cancelled: true}
	if got := f.Text(); got != "The render was cancelled. The map keeps the radar it had." {
		t.Errorf("text = %q", got)
	}
}

// TestSDAndHDSteps pins the two steps added for the small renders: their units per px follow the export
// widths (1.40*1920 over 720 and over 1280), their drawing shares scale from the uhd4k anchor, and the old
// shares (17, 30, 68) are unchanged. The keys are valid, and a radar image's own detail is compared with them.
func TestSDAndHDSteps(t *testing.T) {
	if got := TileDetailUpp("sd"); math.Abs(got-1.40*1920/720) > 1e-12 {
		t.Errorf("sd units per px %v, want 1.40*1920/720", got)
	}
	if got := TileDetailUpp("hd"); math.Abs(got-2.10) > 1e-12 {
		t.Errorf("hd units per px %v, want 2.10", got)
	}
	if !ValidTileDetail("sd") || !ValidTileDetail("hd") || NormalizeTileDetail("hd") != "hd" {
		t.Error("sd and hd are not valid render resolutions")
	}
	if key, ok := TileDetailKeyOf(1.40 * 1920 / 720); !ok || key != "sd" {
		t.Errorf("TileDetailKeyOf(sd) = %q %v", key, ok)
	}
	if TileDetailUpp("fhd") != 1.40 || fhdUpp != 1.40 {
		t.Error("fhd is no longer 1.40 game units per px")
	}
	for upp, want := range map[float64]int{1.40: 17, 1.05: 30, 0.70: 68, 2.10: 8, 1.40 * 1920 / 720: 2} {
		if plan, draw := TileWeights(upp); plan != 45 || draw != want {
			t.Errorf("TileWeights(%v) = %d+%d, want 45+%d", upp, plan, draw, want)
		}
	}
	if TileDetailFiner("sd", 4.0) != true || TileDetailFiner("fhd", 3.7) != true || TileDetailFiner("sd", 1.40) {
		t.Error("TileDetailFiner ignores the sd and hd steps")
	}
	if TileDetailFiner("sd", TileDetailUpp("sd")) {
		t.Error("a render is never finer than itself")
	}
}

// TestRenderAllowedOnlyWhenFinerThanTheRadar pins the one rule of a high-res render: the render must be
// strictly finer than the game's radar image. Equal and coarser are refused; an unknown radar detail (0)
// is allowed, the reading of a read made before the detail was written.
func TestRenderAllowedOnlyWhenFinerThanTheRadar(t *testing.T) {
	sd := TileDetailUpp("sd")
	for _, tc := range []struct {
		name   string
		key    string
		source float64
		want   bool
	}{
		{"finer (Vertigo radar 4.00)", "sd", 4.00, true},
		{"finer (Nuke radar 7.00)", "sd", 7.00, true},
		{"equal", "sd", sd, false},
		{"coarser", "sd", 3.0, false},
		{"hd against a 2.0 radar", "hd", 2.0, false},
		{"hd against a 4.0 radar", "hd", 4.0, true},
		{"fhd against 1.4 (equal)", "fhd", 1.40, false},
		{"unknown radar detail", "sd", 0, true},
	} {
		if got := RenderAllowed(tc.key, tc.source); got != tc.want {
			t.Errorf("%s: RenderAllowed(%s, %v) = %v, want %v", tc.name, tc.key, tc.source, got, tc.want)
		}
	}
}

// TestRadarSourceUppIsTheFinestSection pins that a map's radar detail is the finest of its sections
// (a section with no detail, an empty set, does not count), and that a map with none reads as unknown.
func TestRadarSourceUppIsTheFinestSection(t *testing.T) {
	dir := t.TempDir()
	write := func(section, body string) {
		p := filepath.Join(dir, "tiles", section)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "index.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := RadarSourceUpp(dir); ok {
		t.Fatal("a map with no tiles has a radar detail")
	}
	write("default", `{"upp":1.2,"sourceUpp":4.5}`)
	write("upper", `{"upp":1.5,"sourceUpp":6.0}`)
	write("empty", `{"upp":3.0}`)
	if upp, ok := RadarSourceUpp(dir); !ok || upp != 4.5 {
		t.Errorf("RadarSourceUpp = %v %v, want 4.5 (the finest section)", upp, ok)
	}
	legacy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(legacy, "tiles", "default"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "tiles", "default", "index.json"), []byte(`{"upp":1.2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := RadarSourceUpp(legacy); ok {
		t.Error("an index without sourceUpp (read before the field) reads as known")
	}
}
