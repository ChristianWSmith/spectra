package mappack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// The render root holds one folder per map (the render of that map): <root>/<map>/<section>/ with the
// same layout as a pack's tiles/. A render is drawn into <root>/<map>.new and swapped in only when every
// section is drawn; the replaced folder waits as <root>/<map>.old during the swap. A crash between the
// renames is finished or undone by RecoverRenderRoot at start-up (and before a map's next render).
const (
	renderStagingSuffix = ".new"
	renderOldSuffix     = ".old"
)

// renderHook, nil outside tests, is called with a map's name once its render job holds its budget job,
// before its planning starts: the seam that lets a test observe two renders at once.
var renderHook func(mapName string)

// RenderFailure is a map whose render was not made: its name, the plain cause, and whether a cancel
// (not a fault) stopped it. The map keeps the radar it had.
type RenderFailure struct {
	Map       string
	Cause     string
	Cancelled bool
}

// Text is the one-map wording of a failure: the row's error and the outcome of a single map.
func (f RenderFailure) Text() string {
	if f.Cancelled {
		return "The render was cancelled. The map keeps the radar it had."
	}
	return "The render could not be made: " + f.Cause + ". The map keeps the radar it had."
}

// RenderTiles draws the renders of the maps in root (each <root>/<map>, the render folder of the map) at
// upp game units per px. Each map is drawn under ONE budget job named for it (budget.Acquire, kind
// budget.KindMapDrawing), and the job is given back on every path: a panic in a map's own work is that map's failure, and the run goes on. The events go to
// WithMapEvents (serialized) and the progress to WithPartProgress (serialized, monotone). It returns the
// maps not rendered, in the order of maps, each with its cause; their old render stays, and each one's
// Finished event carries Err (the row's wording, RenderFailure.Text). The read's radar tiles and the pack
// are never touched: the root is its own folder. extractMu is held, so no extractor runs beside it.
func RenderTiles(cs2Dir, root string, maps []string, upp float64, opts ...ExtractOption) (failed []RenderFailure) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	jobs := maps
	// mu serializes the events and the progress: the map jobs report from their own goroutines.
	var mu sync.Mutex
	done := 0
	total := TileWeight(upp) * len(jobs)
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
		emit(MapEvent{Map: m, Kind: MapEventQueued, Parts: []string{MapPartTiles}, TileUpp: upp})
	}
	tick(0)
	failures := make([]*RenderFailure, len(jobs))
	// Each map gets its own context under the run's, so a map waiting for its token can be cancelled alone.
	mapCtx := make([]context.Context, len(jobs))
	stops := make([]context.CancelFunc, len(jobs))
	for i, m := range jobs {
		mapCtx[i], stops[i] = context.WithCancel(cfg.context())
		cfg.mapCancels.add(m, stops[i])
	}
	defer func() {
		for i := range jobs {
			cfg.mapCancels.remove(jobs[i])
			stops[i]()
		}
	}()
	runJobs(poolSize(), len(jobs), func(i int) {
		failures[i] = renderOne(cfg, mapCtx[i], cs2Dir, root, jobs[i], upp, emit, tick)
	})
	for _, f := range failures {
		if f != nil {
			failed = append(failed, *f)
		}
	}
	return failed
}

// renderOne draws one map's render under its own budget job and reports its events. It returns the map's
// failure (nil on success). The job is given back by a deferred release inside the work's own func, so
// a panic in the work gives it back too, and the panic is this map's failure.
func renderOne(cfg extractConfig, mctx context.Context, cs2Dir, root, m string, upp float64, emit func(MapEvent), tick func(int)) (fail *RenderFailure) {
	tilesW := TileWeight(upp)
	ticked := 0
	func() {
		// A cancelled run (or a cancelled map) gives the wait up: the map is not drawn and its old render stays.
		job, ok := cfg.budget.Acquire(mctx.Done(), budget.KindMapDrawing, m)
		if !ok || mctx.Err() != nil {
			job.Release()
			fail = &RenderFailure{Map: m, Cause: "cancelled", Cancelled: true}
			return
		}
		cfg.mapCancels.started(m)
		defer job.Release()
		defer func() {
			if r := recover(); r != nil {
				fail = &RenderFailure{Map: m, Cause: fmt.Sprint(r)}
			}
		}()
		if renderHook != nil {
			renderHook(m)
		}
		emit(MapEvent{Map: m, Kind: MapEventStep, Step: MapStepPlanning})
		progress := func(frac float64) {
			if t := int(float64(tilesW) * frac); t > ticked {
				tick(t - ticked)
				ticked = t
			}
		}
		ctx := withSpare(withTileStages(cfg.context(), func(stage string, frac float64, d, n int) {
			emit(MapEvent{Map: m, Kind: MapEventStep, Step: stage, Fraction: frac, Done: d, Total: n})
		}), cfg.budget)
		if err := RenderMapTiles(ctx, cs2Dir, m, root, upp, progress); err != nil {
			fail = &RenderFailure{Map: m, Cause: plainCause(err), Cancelled: ctx.Err() != nil}
		}
	}()
	tick(tilesW - ticked)
	ev := MapEvent{Map: m, Kind: MapEventFinished}
	if fail != nil {
		ev.Err = fail.Text()
		ev.Note = fail.Map + ": " + fail.Cause
	}
	emit(ev)
	return fail
}

// plainCause is the innermost message of err: the chain of wrapping prefixes is dropped, and a closing
// full stop is left to the wording that follows it.
func plainCause(err error) string {
	for {
		u := errors.Unwrap(err)
		if u == nil {
			break
		}
		err = u
	}
	return strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
}

// RenderMapTiles draws one map's render at upp into the render root (root/<map>). The sections are drawn
// into root/<map>.new and swapped in only when every section is drawn; a failure or a cancel leaves the
// old render as it was (if any). It returns nil on success, else the error that stopped it.
func RenderMapTiles(ctx context.Context, cs2Dir, mapName, root string, upp float64, progress func(frac float64)) error {
	live := filepath.Join(root, mapName)
	staged := live + renderStagingSuffix
	recoverRenderMap(root, mapName)
	_ = os.RemoveAll(staged)
	defer func() { _ = os.RemoveAll(staged) }()
	err := renderMapTiles(ctx, cs2Dir, mapName, staged, upp, progress)
	if err == nil {
		err = swapRender(staged, live)
	}
	return err
}

// swapRender puts the staged render in place of live. The old render moves aside first and comes back
// when the new one cannot be moved in, so a failed swap leaves the map as it was.
func swapRender(staged, live string) error {
	old := live + renderOldSuffix
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	hadOld := false
	if _, err := os.Stat(live); err == nil {
		if err := atomicfile.Rename(live, old); err != nil {
			return err
		}
		hadOld = true
	}
	if err := atomicfile.Rename(staged, live); err != nil {
		if hadOld {
			_ = atomicfile.Rename(old, live)
		}
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

// RecoverRenderRoot finishes or undoes the swaps a crash interrupted, for every map in the render root: a
// <map>.old with no <map> goes back, one with <map> is removed, and every <map>.new is removed (a render
// not swapped in is not a render). A missing root is nothing to do.
func RecoverRenderRoot(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasSuffix(name, renderStagingSuffix):
			_ = os.RemoveAll(filepath.Join(root, name))
		case strings.HasSuffix(name, renderOldSuffix):
			recoverRenderMap(root, strings.TrimSuffix(name, renderOldSuffix))
		}
	}
}

// recoverRenderMap is RecoverRenderRoot for one map: the old render goes back when the live one is gone,
// and is removed otherwise.
func recoverRenderMap(root, mapName string) {
	live := filepath.Join(root, mapName)
	old := live + renderOldSuffix
	if _, err := os.Stat(old); err != nil {
		return
	}
	if _, err := os.Stat(live); err != nil {
		_ = atomicfile.Rename(old, live)
		return
	}
	_ = os.RemoveAll(old)
}

// RecoverRenderRootIfIdle is RecoverRenderRoot for callers outside a run (the start-up check). It takes
// extractMu without waiting: while a run holds it, a swap may be between its two renames, so nothing is
// touched and it reports false.
func RecoverRenderRootIfIdle(root string) bool {
	if !extractMu.TryLock() {
		return false
	}
	defer extractMu.Unlock()
	RecoverRenderRoot(root)
	return true
}

// RenderUpp reads the detail a map's render is drawn at: the Upp of its section indexes. ok is false when
// the map has no complete render (a folder whose every section has its index.json, at least one section).
func RenderUpp(root, mapName string) (upp float64, ok bool) {
	dir := filepath.Join(root, mapName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	sections := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "index.json"))
		if err != nil {
			return 0, false
		}
		// An unusable set (another index version) means the map has no complete render.
		if radartiles.CheckIndexVersion(raw) != nil {
			return 0, false
		}
		var idx radartiles.Index
		if json.Unmarshal(raw, &idx) != nil || idx.Upp <= 0 {
			return 0, false
		}
		if upp == 0 {
			upp = idx.Upp
		}
		sections++
	}
	return upp, sections > 0
}

// TileDetailKeyOf is the resolution key of a units per px value (ok false when no resolution has it).
func TileDetailKeyOf(upp float64) (string, bool) {
	for key, v := range tileDetails {
		if math.Abs(v-upp) < 1e-9 {
			return key, true
		}
	}
	return "", false
}

// TileDetailFiner reports whether key names a resolution finer than upp (a render drawn at upp looks soft
// at key's zoom). A key that is not a resolution is never finer.
func TileDetailFiner(key string, upp float64) bool {
	v, ok := tileDetails[key]
	return ok && v < upp-1e-9
}

// SwapRender puts the staged render folder in place of live (the render swap of a redraw), for the CS2 data
// import, which unpacks an archive's renders into a staging root and swaps each map in with this same swap.
func SwapRender(staged, live string) error { return swapRender(staged, live) }
