package mappack

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// redrawStagingDir is the folder a redraw draws a map's tiles into before the swap; it lives beside the
// tiles of the pack and is removed on every path. tilesOldDir holds the replaced tiles during the swap.
const (
	redrawStagingDir = "tiles.redraw"
	tilesOldDir      = "tiles.old"
)

// TileDetailDiffers reports whether a map's tiles are drawn at a detail other than upp: some section's
// index.json names another units per px. A map with no tile index (no tiles yet, or tiles.unavailable)
// is not counted, since nothing of it is drawn in another detail.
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
		if math.Abs(idx.Upp-upp) > 1e-9 {
			return true
		}
	}
	return false
}

// RedrawMapTiles redraws one map's radar tiles at upp in its pack folder mapDir. The tiles are drawn into
// a staging folder and swapped in only when every section is drawn; a failure or a cancel leaves the old
// tiles as they were (and writes no tiles.unavailable over them). The returned note (empty on success)
// names the map and the reason for the run's notes.
func RedrawMapTiles(ctx context.Context, cs2Dir, mapName, mapDir string, upp float64, progress func(frac float64)) string {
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
// that detail are not touched. The maps are drawn one after the other, each under ONE heavy token
// (budget.AcquireHeavy, its growth reported at the first drawn block of its last section, as an
// extraction does). The events go to WithMapEvents and the tile part's progress to WithPartProgress.
// It returns the notes of the maps not redrawn (their old tiles stay). extractMu is held, so no
// extractor runs beside it.
func RedrawTiles(cs2Dir, outDir string, maps []string, opts ...ExtractOption) []string {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.tileUpp <= 0 {
		cfg.tileUpp = TileDetailUpp(TileDetailDefault)
	}
	var jobs []string
	for _, m := range maps {
		if TileDetailDiffers(filepath.Join(outDir, m), cfg.tileUpp) {
			jobs = append(jobs, m)
		}
	}
	emit := func(ev MapEvent) {
		if cfg.mapEvent != nil {
			cfg.mapEvent(ev)
		}
	}
	tilesW := TileWeight(cfg.tileUpp)
	total := tilesW * len(jobs)
	done := 0
	partProgress := func() {
		if cfg.partProgress != nil {
			cfg.partProgress(done, total)
		}
	}
	for _, m := range jobs {
		emit(MapEvent{Map: m, Kind: MapEventQueued, Parts: []string{MapPartTiles}, TileUpp: cfg.tileUpp})
	}
	partProgress()
	var notes []string
	for _, m := range jobs {
		heavy := cfg.budget.AcquireHeavy(HeavyKindMapDrawing)
		emit(MapEvent{Map: m, Kind: MapEventStep, Step: MapStepPlanning})
		ticked := 0
		progress := func(frac float64) {
			if t := int(float64(tilesW) * frac); t > ticked {
				done += t - ticked
				ticked = t
				partProgress()
			}
		}
		ctx := withTileStages(context.Background(), func(stage string, frac float64, d, n int) {
			emit(MapEvent{Map: m, Kind: MapEventStep, Step: stage, Fraction: frac, Done: d, Total: n})
		})
		ctx = withLastGrown(ctx, func() { doneGrowing(heavy) })
		note := RedrawMapTiles(ctx, cs2Dir, m, filepath.Join(outDir, m), cfg.tileUpp, progress)
		doneGrowing(heavy)
		heavy.Release()
		done += tilesW - ticked
		partProgress()
		emit(MapEvent{Map: m, Kind: MapEventFinished, Note: note})
		if note != "" {
			notes = append(notes, note)
		}
	}
	return notes
}

// TilesUpp reads the detail a map's tiles are drawn at: the Upp of its first readable section index. ok is
// false when the map has no tile index.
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
		if json.Unmarshal(raw, &idx) == nil && idx.Upp > 0 {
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
