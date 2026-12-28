package mappack

// Pins for the radar tile step (tileinput.go) with a fake renderer behind the
// openTileSource seam: the folders per section, the replacement of an older set,
// the failure that leaves a usable pack, completeness for installs from before the
// tiles, the progress stream, and the work token (one token, no second one).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// fakeTiles is a tile source with the given sections. failAt names the section whose
// level cannot be decided (the failing renderer). seen records the sections in the
// order they were decided.
type fakeTiles struct {
	secs   []string
	failAt string
	seen   *[]string
	mu     *sync.Mutex
}

func (f *fakeTiles) Sections() []string { return f.secs }

func (f *fakeTiles) Close() {}

func (f *fakeTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	reportTileStage(ctx, MapStepPlanning, 0.5, 0, 0) // as the real loader does
	if f.mu != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
	}
	if f.seen != nil {
		*f.seen = append(*f.seen, section)
	}
	if section == f.failAt {
		return nil, errors.New("fake: no nav mesh")
	}
	return fakeLevel{}, nil
}

// fakeLevel writes one tile and the index of its section, reporting three blocks.
type fakeLevel struct{}

func (fakeLevel) WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error) {
	if err := os.MkdirAll(filepath.Join(dir, "0"), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "0", "0_0.webp"), []byte("tile"), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{}"), 0o644); err != nil {
		return nil, err
	}
	for i := 1; i <= 3; i++ {
		if progress != nil {
			progress(i, 3)
		}
	}
	return &radartiles.Index{Tile: radartiles.TileSize, Levels: 1}, nil
}

// TestMain gives every test of the package a tile source that draws one section without an install, so
// the extraction tests that run the whole map job do not read the game. The tests that need another
// source swap it themselves (withTileSource).
// testTileUpp is the detail the tile tests draw at: the finest one, as the app default was before the setting.
const testTileUpp = 0.35

func TestMain(m *testing.M) {
	openTileSource = func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &fakeTiles{secs: []string{"default"}}, nil
	}
	os.Exit(m.Run())
}

// withTileSource swaps the openTileSource seam for the test.
func withTileSource(t *testing.T, open func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error)) {
	t.Helper()
	orig := openTileSource
	openTileSource = open
	t.Cleanup(func() { openTileSource = orig })
}

func listDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestWriteMapTilesFoldersPerSection(t *testing.T) {
	mapDir := t.TempDir()
	var seen []string
	src := &fakeTiles{secs: []string{"default", "lower"}, seen: &seen}
	if err := writeMapTiles(context.Background(), src, mapDir, testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"default", "lower"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("sections decided = %v, want %v", seen, want)
	}
	for _, sec := range []string{"default", "lower"} {
		for _, f := range []string{"0/0_0.webp", "index.json"} {
			p := filepath.Join(mapDir, "tiles", sec, filepath.FromSlash(f))
			if _, err := os.Stat(p); err != nil {
				t.Errorf("missing %s: %v", p, err)
			}
		}
	}
	if got := listDirNames(t, filepath.Join(mapDir, "tiles")); !reflect.DeepEqual(got, []string{"default", "lower"}) {
		t.Errorf("tile folders = %v, want default and lower", got)
	}
}

func TestWriteMapTilesReplacesOlderSet(t *testing.T) {
	mapDir := t.TempDir()
	stale := filepath.Join(mapDir, "tiles", "old", "0")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "9_9.webp"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeMapTiles(context.Background(), &fakeTiles{secs: []string{"default"}}, mapDir, testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	if got := listDirNames(t, filepath.Join(mapDir, "tiles")); !reflect.DeepEqual(got, []string{"default"}) {
		t.Errorf("tile folders after a new set = %v, want only default", got)
	}
}

func TestWriteMapTilesProgressMonotoneAndComplete(t *testing.T) {
	mapDir := t.TempDir()
	var fracs []float64
	src := &fakeTiles{secs: []string{"default", "lower", "upper2"}}
	err := writeMapTiles(context.Background(), src, mapDir, testTileUpp, func(f float64) { fracs = append(fracs, f) })
	if err != nil {
		t.Fatal(err)
	}
	if len(fracs) < 4 {
		t.Fatalf("progress reports = %v, want one per block and section", fracs)
	}
	for i := 1; i < len(fracs); i++ {
		if fracs[i] < fracs[i-1] {
			t.Fatalf("progress fell at %d: %v", i, fracs)
		}
	}
	if last := fracs[len(fracs)-1]; last != 1 {
		t.Errorf("last progress = %v, want 1", last)
	}
}

func TestExtractMapTilesFailureLeavesUsablePack(t *testing.T) {
	mapDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mapDir, packRadarPNG), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &fakeTiles{secs: []string{"default", "lower"}, failAt: "lower"}, nil
	})
	note := extractMapTiles(context.Background(), "unused", "de_test", mapDir, testTileUpp, nil)
	if note == "" {
		t.Fatal("a failed level gave no note")
	}
	if _, err := os.Stat(filepath.Join(mapDir, tilesDirName)); !os.IsNotExist(err) {
		t.Errorf("a failed run left the tile folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mapDir, packRadarPNG)); err != nil {
		t.Errorf("radar.png gone after a failed tile step: %v", err)
	}
	if !TilesComplete(mapDir, []string{"default", "lower"}) {
		t.Error("a map marked without tiles is not complete: it would be asked for again on every start")
	}
	// A later run that succeeds replaces the mark with the set.
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &fakeTiles{secs: []string{"default", "lower"}}, nil
	})
	if note := extractMapTiles(context.Background(), "unused", "de_test", mapDir, testTileUpp, nil); note != "" {
		t.Fatalf("successful run note = %q", note)
	}
	if _, err := os.Stat(filepath.Join(mapDir, tilesUnavailableFile)); !os.IsNotExist(err) {
		t.Errorf("the unavailable mark survived a successful run: %v", err)
	}
	if !TilesComplete(mapDir, []string{"default", "lower"}) {
		t.Error("a successful run is not complete")
	}
}

func TestTilesCompleteForInstallsWithoutTiles(t *testing.T) {
	mapDir := t.TempDir()
	if TilesComplete(mapDir, []string{"default"}) {
		t.Error("a pack without tiles counts as complete")
	}
	if err := os.MkdirAll(filepath.Join(mapDir, "tiles", "default"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mapDir, "tiles", "default", "index.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if TilesComplete(mapDir, []string{"default", "lower"}) {
		t.Error("a second section without its index counts as complete")
	}
	if !TilesComplete(mapDir, []string{"default"}) {
		t.Error("a single section with its index is not complete")
	}
	if TilesComplete(t.TempDir(), nil) {
		t.Error("a pack with no sections is complete")
	}
}

func TestTileSectionsFromLayers(t *testing.T) {
	cases := map[string][]string{
		"":                                   {"default"},
		"null":                               {"default"},
		`[{"id":"default"},{"id":"lower"}]`:  {"default", "lower"},
		`[{"id":"Bad Name"},{"id":"lower"}]`: {"lower"},
	}
	for in, want := range cases {
		if got := TileSections(in); !reflect.DeepEqual(got, want) {
			t.Errorf("TileSections(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPackSectionNamesKeepsOverviewOrder(t *testing.T) {
	if got := packSectionNames(nil); !reflect.DeepEqual(got, []string{"default"}) {
		t.Errorf("one floor = %v", got)
	}
	got := packSectionNames([]Section{{Name: "default"}, {Name: "lower"}})
	if !reflect.DeepEqual(got, []string{"default", "lower"}) {
		t.Errorf("two floors = %v", got)
	}
}

// TestTileStepUnderOneTokenWithPackJobs runs two map jobs through the pack pass on a
// budget of ONE token, with a fake renderer: the tile step must not take a second
// token (the run would hang, so it is bounded), both maps get their tiles, the map
// whose renderer fails keeps its radar.png and its mark, and the part progress is
// monotone and ends complete.
func TestTileStepUnderOneTokenWithPackJobs(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	overview := func(name string) []byte {
		return []byte(`"` + name + `"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
}
`)
	}
	buildVPK(t, csgo, map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c":  radar,
		"panorama/images/overheadmaps/de_mirage_radar_psd.vtex_c": radar,
		"resource/overviews/de_dust2.txt":                         overview("de_dust2"),
		"resource/overviews/de_mirage.txt":                        overview("de_mirage"),
	})

	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		if mapName == "de_mirage" {
			return &fakeTiles{secs: []string{"default"}, failAt: "default"}, nil
		}
		return &fakeTiles{secs: []string{"default"}}, nil
	})

	out := t.TempDir()
	b := budget.New(1)
	var mu sync.Mutex
	var fracs []int
	total := 0
	partProgress := func(done, tot int) {
		mu.Lock()
		defer mu.Unlock()
		fracs = append(fracs, done)
		total = tot
	}
	type result struct {
		maps []ExtractResult
		errs []string
		err  error
	}
	res := make(chan result, 1)
	go func() {
		maps, _, errs, err := ExtractMapPacksAndGeometry(install, out,
			WithMapSet([]string{"de_dust2", "de_mirage"}), WithBudget(b), WithPartProgress(partProgress))
		res <- result{maps, errs, err}
	}()
	var r result
	select {
	case r = <-res:
	case <-time.After(60 * time.Second):
		t.Fatal("the pack pass did not finish on one token: the tile step takes a second token")
	}
	if r.err != nil || len(r.errs) > 0 {
		t.Fatalf("run failed: err=%v errs=%v", r.err, r.errs)
	}
	if len(r.maps) != 2 {
		t.Fatalf("maps = %d, want 2", len(r.maps))
	}
	if _, err := os.Stat(filepath.Join(out, "de_dust2", "tiles", "default", "index.json")); err != nil {
		t.Errorf("de_dust2 has no tiles: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "de_mirage", packRadarPNG)); err != nil {
		t.Errorf("de_mirage lost its radar.png: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "de_mirage", tilesUnavailableFile)); err != nil {
		t.Errorf("de_mirage has no unavailable mark: %v", err)
	}
	if !tokenFree(t, b) {
		t.Error("the run did not give its token back")
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i < len(fracs); i++ {
		if fracs[i] < fracs[i-1] {
			t.Fatalf("part progress fell: %v", fracs)
		}
	}
	if len(fracs) == 0 || fracs[len(fracs)-1] != total || total == 0 {
		t.Errorf("part progress ends at %v of %d, want complete", fracs, total)
	}
}

// A cancel in the middle of the tiles leaves no tile folder and no unavailable mark: the cancelled map is
// not complete, so the next run draws it, and the staged pack (never promoted on a cancel) keeps nothing
// half-drawn.
func TestExtractMapTilesCancelLeavesNoMark(t *testing.T) {
	mapDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []string
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &cancellingTiles{fakeTiles: fakeTiles{secs: []string{"default", "lower"}, seen: &seen}, cancel: cancel, after: "default"}, nil
	})
	note := extractMapTiles(ctx, "unused", "de_test", mapDir, testTileUpp, nil)
	if note == "" {
		t.Fatal("a cancelled step gave no note")
	}
	if _, err := os.Stat(filepath.Join(mapDir, tilesDirName)); !os.IsNotExist(err) {
		t.Errorf("a cancelled run left the tile folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mapDir, tilesUnavailableFile)); !os.IsNotExist(err) {
		t.Errorf("a cancelled run marked the map as having no tiles: %v", err)
	}
	if TilesComplete(mapDir, []string{"default", "lower"}) {
		t.Error("a cancelled map reads as complete")
	}
	if want := []string{"default"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("sections decided = %v, want %v (the cancel stops before the next)", seen, want)
	}
}

// cancellingTiles cancels the run once the section after is decided.
type cancellingTiles struct {
	fakeTiles
	cancel context.CancelFunc
	after  string
}

func (c *cancellingTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	lv, err := c.fakeTiles.Level(ctx, section)
	if section == c.after {
		c.cancel()
	}
	return lv, err
}
