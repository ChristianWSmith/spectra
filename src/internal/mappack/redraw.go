package mappack

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// redrawStagingDir is the folder a redraw draws a map's tiles into before the swap; it lives beside the
// tiles of the pack and is removed on every path. tilesOldDir holds the replaced tiles during the swap.
const (
	redrawStagingDir = "tiles.redraw"
	tilesOldDir      = "tiles.old"
)

// TileDetailDiffers reports whether a map's tiles are not the detail upp: a drawn detail (upp > 0) that
// some section's index.json names another units per px, or the radar image (upp 0, TileDetailRadar) when a
// section is drawn, and the other way round. The kind is read from the index's source (radartiles.RadarSource),
// never from the units per px alone. A map with no tile index (no tiles yet, or tiles.unavailable) is not
// counted, since nothing of it is drawn in another detail.
func TileDetailDiffers(mapDir string, upp float64) bool {
	entries, err := os.ReadDir(filepath.Join(mapDir, tilesDirName))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(mapDir, tilesDirName, e.Name(), "index.json"))
		if err != nil {
			continue
		}
		var idx radartiles.Index
		if json.Unmarshal(raw, &idx) != nil {
			continue
		}
		if setDiffers(idx, upp) {
			return true
		}
	}
	return false
}

// setDiffers reports whether a set of tiles is not the detail upp (see TileDetailDiffers).
func setDiffers(idx radartiles.Index, upp float64) bool {
	radar := idx.Source == radartiles.RadarSource
	if upp <= 0 {
		return !radar
	}
	return radar || math.Abs(idx.Upp-upp) > 1e-9
}

// RedrawMapTiles redraws one map's radar tiles at upp in its pack folder mapDir. The tiles are drawn into
// a staging folder and swapped in only when every section is drawn; a failure or a cancel leaves the old
// tiles as they were (and writes no tiles.unavailable over them). The returned note (empty on success)
// names the map and the reason for the run's notes.
func RedrawMapTiles(ctx context.Context, cs2Dir, mapName, mapDir string, upp float64, progress func(frac float64)) string {
	RecoverTileSwap(mapDir)
	staged := filepath.Join(mapDir, redrawStagingDir)
	_ = os.RemoveAll(staged)
	defer func() { _ = os.RemoveAll(staged) }()
	err := renderMapTiles(ctx, cs2Dir, mapName, staged, upp, progress)
	if err == nil {
		if err = swapTiles(staged, mapDir); err == nil {
			_ = os.Remove(filepath.Join(mapDir, tilesUnavailableFile))
			return ""
		}
	}
	if ctx.Err() != nil {
		return fmt.Sprintf("%s: redraw cancelled, its tiles stay as they were: %v", mapName, err)
	}
	return fmt.Sprintf("%s: redraw not made, its tiles stay as they were: %v", mapName, err)
}

// swapTiles puts the staged tiles (staged/tiles) in place of mapDir/tiles. The old tiles move aside first
// and come back when the new ones cannot be moved in, so a failed swap leaves the map as it was.
func swapTiles(staged, mapDir string) error {
	newTiles := filepath.Join(staged, tilesDirName)
	cur := filepath.Join(mapDir, tilesDirName)
	old := filepath.Join(mapDir, tilesOldDir)
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	hadOld := false
	if _, err := os.Stat(cur); err == nil {
		if err := os.Rename(cur, old); err != nil {
			return err
		}
		hadOld = true
	}
	if err := os.Rename(newTiles, cur); err != nil {
		if hadOld {
			_ = os.Rename(old, cur)
		}
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

// RedrawTiles redraws the radar tiles of the maps in outDir (each <outDir>/<map>, a pack folder) at the
// detail of opts (WithTileDetail), for the maps whose tiles are drawn at another detail. Maps already at
// that detail are not touched. The maps are drawn in parallel, as the extraction's map jobs are (poolSize
// workers), each under ONE heavy token named for its map (budget.AcquireHeavyNamed). Its memory growth is
// reported at the first drawn block of its last section, and the token is given back on every path: a
// panic in a map's own work is that map's failure, and the run goes on. The events go to WithMapEvents
// (serialized) and the tile part's progress to WithPartProgress (serialized, monotone). It returns the
// maps not redrawn, in the order of maps; their old tiles stay, and each one's Finished event carries
// Err (the row shows as failed) and the detail as Note. extractMu is held, so no extractor runs beside it.
func RedrawTiles(cs2Dir, outDir string, maps []string, opts ...ExtractOption) (failed []string) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	var jobs []string
	for _, m := range maps {
		if TileDetailDiffers(filepath.Join(outDir, m), cfg.tileUpp) {
			jobs = append(jobs, m)
		}
	}
	// mu serializes the events and the progress: the map jobs report from their own goroutines.
	var mu sync.Mutex
	done := 0
	total := TileWeight(cfg.tileUpp) * len(jobs)
	emit := func(ev MapEvent) {
		mu.Lock()
		defer mu.Unlock()
		if cfg.mapEvent != nil {
			cfg.mapEvent(ev)
		}
	}
	tick := func(weight int) {
		mu.Lock()
		defer mu.Unlock()
		done += weight
		if cfg.partProgress != nil {
			cfg.partProgress(done, total)
		}
	}
	for _, m := range jobs {
		emit(MapEvent{Map: m, Kind: MapEventQueued, Parts: []string{MapPartTiles}, TileUpp: cfg.tileUpp})
	}
	tick(0)
	notes := make([]string, len(jobs))
	runJobs(poolSize(), len(jobs), func(i int) {
		notes[i] = redrawOne(cfg, cs2Dir, outDir, jobs[i], emit, tick)
	})
	for i, m := range jobs {
		if notes[i] != "" {
			failed = append(failed, m)
		}
	}
	return failed
}

// redrawFailedText is the first line a user reads of a map that was not redrawn.
const redrawFailedText = "The tiles could not be redrawn. The old tiles stay."

// redrawOne draws one map of RedrawTiles under its own heavy token and reports its events. It returns the
// map's note (empty on success). The token is given back by a deferred release inside the work's own func, so
// a panic in the work gives it back too, and the panic is this map's failure.
func redrawOne(cfg extractConfig, cs2Dir, outDir, m string, emit func(MapEvent), tick func(int)) (note string) {
	tilesW := TileWeight(cfg.tileUpp)
	ticked := 0
	func() {
		heavy, release := cfg.takeMapToken(m)
		defer release()
		defer func() {
			doneGrowing(heavy) // the growth ends with the work, however it ends
			if r := recover(); r != nil {
				note = fmt.Sprintf("%s: redraw failed: %v", m, r)
			}
		}()
		if cfg.drawsTiles() {
			emit(MapEvent{Map: m, Kind: MapEventStep, Step: MapStepPlanning})
		}
		progress := func(frac float64) {
			if t := int(float64(tilesW) * frac); t > ticked {
				tick(t - ticked)
				ticked = t
			}
		}
		ctx := withTileStages(context.Background(), func(stage string, frac float64, d, n int) {
			emit(MapEvent{Map: m, Kind: MapEventStep, Step: stage, Fraction: frac, Done: d, Total: n})
		})
		ctx = withLastGrown(ctx, func() { doneGrowing(heavy) })
		note = RedrawMapTiles(ctx, cs2Dir, m, filepath.Join(outDir, m), cfg.tileUpp, progress)
	}()
	tick(tilesW - ticked)
	ev := MapEvent{Map: m, Kind: MapEventFinished, Note: note}
	if note != "" {
		ev.Err = redrawFailedText
	}
	emit(ev)
	return note
}

// TilesUpp reads the detail a map's tiles are drawn at: the Upp of its first readable section index, or 0
// for the game's radar image (TileDetailRadar, whose index has no drawn detail). ok is false when the map
// has no tile index.
func TilesUpp(mapDir string) (upp float64, ok bool) {
	entries, err := os.ReadDir(filepath.Join(mapDir, tilesDirName))
	if err != nil {
		return 0, false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(mapDir, tilesDirName, e.Name(), "index.json"))
		if err != nil {
			continue
		}
		var idx radartiles.Index
		if json.Unmarshal(raw, &idx) != nil {
			continue
		}
		if idx.Source == radartiles.RadarSource {
			return 0, true
		}
		if idx.Upp > 0 {
			return idx.Upp, true
		}
	}
	return 0, false
}

// TileDetailKeyOf is the detail key of a units per px value (ok false when no detail has it).
func TileDetailKeyOf(upp float64) (string, bool) {
	for key, v := range tileDetails {
		if math.Abs(v-upp) < 1e-9 {
			return key, true
		}
	}
	return "", false
}

// TileDetailFiner reports whether key names a detail finer than upp (the tiles drawn at upp look soft at
// key's zoom). A key that is not a detail (the export's SD and HD) is never finer.
func TileDetailFiner(key string, upp float64) bool {
	v, ok := tileDetails[key]
	return ok && v < upp-1e-9
}

// RecoverTileSwapIfIdle is RecoverTileSwap for callers outside a run (the dialog's offer, the start-up
// check). It takes extractMu without waiting: while a run holds it, a swap may be between its two renames,
// so nothing is touched and it reports false. A caller inside the package holds the lock and calls
// RecoverTileSwap directly.
func RecoverTileSwapIfIdle(mapDir string) bool {
	if !extractMu.TryLock() {
		return false
	}
	defer extractMu.Unlock()
	RecoverTileSwap(mapDir)
	return true
}

// RecoverTileSwap finishes or undoes a swap that a crash interrupted (swapTiles moves the old tiles aside
// before the new ones come in). With tiles.old and no tiles, the old tiles go back; with both, the new
// tiles are in and the old ones are removed. Nothing to do otherwise.
func RecoverTileSwap(mapDir string) {
	cur := filepath.Join(mapDir, tilesDirName)
	old := filepath.Join(mapDir, tilesOldDir)
	if _, err := os.Stat(old); err != nil {
		return
	}
	if _, err := os.Stat(cur); err != nil {
		_ = os.Rename(old, cur)
		return
	}
	_ = os.RemoveAll(old)
}
