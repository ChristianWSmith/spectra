package main

import (
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// errRedrawNoInstall is the outcome error of a redraw when no CS2 install is found: the tiles are read
// from the game, so nothing can be drawn.
const errRedrawNoInstall = "Counter-Strike 2 was not found, so the maps cannot be redrawn."

// MapsToRedraw lists the maps whose radar tiles are drawn in another detail than the chosen one (the
// stored map_tile_detail), in the maps folder's order. It only reads the folder: an empty list when every
// map is at the chosen detail or none has tiles. Choosing a detail never calls it.
func (s *MapPackService) MapsToRedraw() []string {
	upp := mappack.TileDetailUpp(s.TileDetail())
	var out []string
	for _, m := range rememberedMaps(data.MapsDir(), data.RenderGeometryDir()) {
		if mappack.TileDetailDiffers(filepath.Join(data.MapsDir(), m), upp) {
			out = append(out, m)
		}
	}
	return out
}

// RedrawMaps redraws the radar tiles of the maps drawn in another detail than the chosen one (the
// dialog's Redraw maps action). It is a run like a read: refused while a read or a video export runs,
// the import queue holds while it goes, and its rows, lock and events are the read's. Each map's old
// tiles stay where its redraw fails or is cancelled (mappack.RedrawTiles). cs2Dir is the install the
// tiles are drawn from (empty = the saved or detected install).
func (s *MapPackService) RedrawMaps(cs2Dir string) ExtractAllOutcome {
	if cs2Dir == "" {
		manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
		cs2Dir = mappack.FindCS2(manual)
	}
	if cs2Dir == "" {
		return ExtractAllOutcome{Error: errRedrawNoInstall}
	}
	maps := s.MapsToRedraw()
	run, refusal := s.beginRun(s.app)
	if run == nil {
		return ExtractAllOutcome{CS2Dir: cs2Dir, Error: refusal}
	}
	func() {
		defer s.endRun(run)
		s.holdImports(run)
		run.endWait()
		defer tuneExtractionGC()()
		n := len(maps)
		run.family(assetFamilyMapPacks, assetStageExtract, 0, n)
		mappack.RedrawTiles(cs2Dir, data.MapsDir(), maps,
			mappack.WithTileDetail(s.TileDetail()),
			mappack.WithBudget(s.budget),
			mappack.WithMapEvents(run.mapEvent),
			mappack.WithPartProgress(func(done, total int) {
				run.family(assetFamilyMapPacks, assetStagePart, done, total)
			}))
		run.family(assetFamilyMapPacks, assetStageExtract, n, n)
	}()
	return ExtractAllOutcome{CS2Dir: cs2Dir}
}

// TileDetailNote is the detail a map's loaded tiles are drawn in, when the export resolution (a key of
// the export dialog) is finer than it: the export then looks soft when zoomed in, and the dialog says so.
// Empty when the tiles are not finer than the export or the map has no tiles.
func (s *MapPackService) TileDetailNote(mapName, resolution string) string {
	upp, ok := mappack.TilesUpp(filepath.Join(data.MapsDir(), mapName))
	if !ok || !mappack.TileDetailFiner(resolution, upp) {
		return ""
	}
	key, _ := mappack.TileDetailKeyOf(upp)
	return key
}
