package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// errRenderNoInstall is the outcome error of a render when no CS2 install is found: the renders are drawn
// from the game's files, so nothing can be drawn without it.
const errRenderNoInstall = "Counter-Strike 2 was not found, so the high-res renders cannot be made."

// ExtractedMap is one map the user has extracted (its radar is in the data dir) and whether a high-res
// render of it is there. Render is the resolution key of the complete render (sd, hd, fhd, qhd, uhd4k), or
// "" when the map has no render.
//
// SourceUpp is the detail of the map's game radar image (the finest of its sections, mappack.RadarSourceUpp):
// a render is only offered at a resolution finer than it (renderRefusal). 0 when unknown.
type ExtractedMap struct {
	Name      string  `json:"name"`
	Render    string  `json:"render"`
	SourceUpp float64 `json:"sourceUpp"`
}

// ExtractedMaps lists the maps the user has extracted, sorted by name: the maps rememberedMaps names, each
// with the resolution of its render. It only reads the data dir.
func (s *MapPackService) ExtractedMaps() []ExtractedMap {
	root := data.MapRendersDir()
	names := rememberedMaps(data.MapsDir(), data.RenderGeometryDir())
	sort.Strings(names)
	out := make([]ExtractedMap, 0, len(names))
	for _, m := range names {
		em := ExtractedMap{Name: m}
		em.SourceUpp, _ = mappack.RadarSourceUpp(filepath.Join(data.MapsDir(), m))
		if upp, ok := mappack.RenderUpp(root, m); ok {
			if key, ok := mappack.TileDetailKeyOf(upp); ok {
				em.Render = key
			}
		}
		out = append(out, em)
	}
	return out
}

// renderRefusal is the one check of a render request, for the app's Render action and the CLI's -render:
// at the resolution detail, each named map's render must be strictly finer than its game radar image
// (mappack.RenderAllowed). It returns the refusal text naming the maps that would not be finer, or "" when
// every map may be rendered. A map with no radar detail on record is allowed.
func renderRefusal(detail string, maps []string) string {
	var refused []string
	for _, m := range maps {
		upp, _ := mappack.RadarSourceUpp(filepath.Join(data.MapsDir(), m))
		if !mappack.RenderAllowed(detail, upp) {
			refused = append(refused, m)
		}
	}
	if len(refused) == 0 {
		return ""
	}
	return fmt.Sprintf("%s: the game's radar image is already as fine as %s, so a %s render would add no detail. Nothing was rendered; choose a finer resolution.",
		strings.Join(refused, ", "), detail, detail)
}

// RenderMaps draws the high-res renders of the named maps (the CS2 data dialog's Render action), one run
// like a read: refused while a read or a video export runs, the import queue holds while it goes, and its
// rows and events are the read's, for these maps only. Each map's old render stays where its render fails
// or is cancelled (mappack.RenderTiles). Names that are not valid pack names or not extracted maps refuse
// the whole call before anything starts. cs2Dir is the install the render is drawn from (empty = the saved
// or detected install).
func (s *MapPackService) RenderMaps(cs2Dir string, names []string) ExtractAllOutcome {
	extracted := map[string]bool{}
	for _, em := range s.ExtractedMaps() {
		extracted[em.Name] = true
	}
	var maps []string
	seen := map[string]bool{}
	for _, n := range names {
		if !validPackName(n) {
			return ExtractAllOutcome{Error: fmt.Sprintf("%q is not a map name, so nothing was rendered.", n)}
		}
		if !extracted[n] {
			return ExtractAllOutcome{Error: fmt.Sprintf("%s has not been read yet, so nothing was rendered. Read the CS2 data first.", n)}
		}
		if !seen[n] {
			seen[n] = true
			maps = append(maps, n)
		}
	}
	if len(maps) == 0 {
		return ExtractAllOutcome{Error: "No map was chosen, so nothing was rendered."}
	}
	if msg := renderRefusal(s.TileDetail(), maps); msg != "" {
		return ExtractAllOutcome{Error: msg}
	}
	if cs2Dir == "" {
		manual, _ := s.kvs.Get(prefsMapPackCS2PathKey).(string)
		cs2Dir = mappack.FindCS2(manual)
	}
	if cs2Dir == "" {
		return ExtractAllOutcome{Error: errRenderNoInstall}
	}
	sort.Strings(maps)
	run, refusal := s.beginRunKind(s.app, assetKindRender)
	if run == nil {
		return ExtractAllOutcome{CS2Dir: cs2Dir, Error: refusal}
	}
	var failed []mappack.RenderFailure
	cancels := mappack.NewMapCancels()
	s.runMu.Lock()
	s.renderCancels = cancels
	s.runMu.Unlock()
	func() {
		defer s.endRun(run)
		defer func() {
			s.runMu.Lock()
			s.renderCancels = nil
			s.runMu.Unlock()
		}()
		s.holdImports(run)
		run.endWait()
		n := len(maps)
		run.family(assetFamilyMapPacks, assetStageExtract, 0, n)
		// The whole run is never cancelled (no cancel button); a map still waiting for its token can be taken
		// out one at a time (CancelRenderMap), and its context is the run's.
		failed = runMapRenders(context.Background(), cs2Dir, maps, s.TileDetail(), s.budget,
			mappack.WithMapCancels(cancels),
			mappack.WithMapEvents(run.mapEvent),
			mappack.WithPartProgress(func(done, total int) {
				run.family(assetFamilyMapPacks, assetStagePart, done, total)
			}))
		run.family(assetFamilyMapPacks, assetStageExtract, n, n)
	}()
	out := ExtractAllOutcome{CS2Dir: cs2Dir, Run: run.finalSnapshot()}
	if len(failed) > 0 {
		out.Error = renderFailureText(failed)
	}
	return out
}

// runMapRenders draws the high-res renders of maps into the render root (mappack.RenderTiles) at the
// resolution detail (a key of the export dialog). It is the one path both the app's Render action
// (MapPackService.RenderMaps) and the command line's -render (assetKindRender) take, so their settings cannot
// drift apart: the extraction garbage collector setting (tuneExtractionGC) and the render root are set
// here and nowhere else. b is the work-token budget (nil = unbudgeted); opts are the caller's own
// reporting (events, progress). ctx is the cancel signal: a cancelled render keeps the maps finished before it
// and reports the rest as Cancelled. The caller owns its run, lock, printing and exit codes.
func runMapRenders(ctx context.Context, cs2Dir string, maps []string, detail string, b *budget.Budget, opts ...mappack.ExtractOption) []mappack.RenderFailure {
	defer tuneExtractionGC()()
	all := append([]mappack.ExtractOption{mappack.WithBudget(b), mappack.WithContext(ctx)}, opts...)
	return mappack.RenderTiles(cs2Dir, data.MapRendersDir(), maps, mappack.TileDetailUpp(detail), all...)
}

// renderFailureText is the outcome a user reads after a render in which maps failed: one map is its own
// wording (RenderFailure.Text); several name each map with its cause, then that they keep their radars.
func renderFailureText(fails []mappack.RenderFailure) string {
	if len(fails) == 1 {
		return fails[0].Text()
	}
	parts := make([]string, 0, len(fails))
	for _, f := range fails {
		cause := f.Cause
		if f.Cancelled {
			cause = "cancelled"
		}
		parts = append(parts, f.Map+": "+cause)
	}
	return "The renders could not be made: " + strings.Join(parts, "; ") + ". They keep the radars they had."
}

// recoverRenders finishes or undoes the render swaps a crash interrupted (start-up). A render run that
// holds the lock is skipped: its swap may be in progress.
func recoverRenders() {
	mappack.RecoverRenderRootIfIdle(data.MapRendersDir())
}

// TileDetailNote is the resolution a map's render is drawn in, when the export resolution (a key of the
// export dialog) is finer than it: the export then looks soft when zoomed in, and the dialog says so.
// Empty when the high-res setting is off, the map has no render, or the render is not finer than the export.
func (s *MapPackService) TileDetailNote(mapName, resolution string) string {
	if !s.HighResRadar() {
		return ""
	}
	upp, ok := mappack.RenderUpp(data.MapRendersDir(), mapName)
	if !ok || !mappack.TileDetailFiner(resolution, upp) {
		return ""
	}
	key, _ := mappack.TileDetailKeyOf(upp)
	return key
}

// renderTilePath is the file of a render's tile under the render root: the same section and level layout
// as the radar tiles (rel is the request path under <map>/, validPackTile's "tiles/..." form).
func renderTilePath(mapName, rel string) string {
	return filepath.Join(data.MapRendersDir(), mapName, filepath.FromSlash(strings.TrimPrefix(rel, "tiles/")))
}
