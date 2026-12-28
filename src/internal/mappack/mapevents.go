package mappack

import "context"

// MapEvent is one map job's progress, reported through WithMapEvents. A run
// emits, per job: "queued" once the job list is final (before any work, so
// every map of the run has a row from the start), then "step" each time the
// job takes its work token and enters a step, then exactly one "finished".
//
// Steps are the job's parts in order: "pack" (the radar pack), "geometry"
// (ExtractRenderGeometry), "floors" (writeFloorArtifact), "planning" (the
// tile plan: overview, collision, walks, geometry, one NewMap per section)
// and "drawing" (the tile blocks). Fraction is the progress inside planning
// and drawing (0..1, the whole map's, never falls); Done and Total are the
// drawing blocks of the section being drawn (0 when unknown).
//
// On "finished", Err is the job's failure (the pack's or the geometry's;
// a failed job is a failed map) and Note its non-failing findings: a
// map whose tiles could not be made is finished WITHOUT Err, its tile
// note here.
type MapEvent struct {
	Map      string
	Kind     string   // MapEventQueued, MapEventStep or MapEventFinished
	Parts    []string // MapEventQueued: the parts the job will run (MapPart*)
	TileUpp  float64  // MapEventQueued: the tiles' detail in game units per px (the weights of the parts)
	Step     string   // the MapStep* name, for MapEventStep
	Fraction float64
	Done     int
	Total    int
	Err      string
	Note     string
}

// MapEvent kinds and step names (see MapEvent).
const (
	MapEventQueued   = "queued"
	MapEventStep     = "step"
	MapEventFinished = "finished"

	MapStepPack     = "pack"
	MapStepGeometry = "geometry"
	MapStepFloors   = "floors"
	MapStepPlanning = "planning"
	MapStepDrawing  = "drawing"
)

// WithMapEvents supplies the per-map job event callback (extractConfig.
// mapEvent). Calls are serialized: the callback never runs concurrently
// with another event of the same run.
func WithMapEvents(fn func(MapEvent)) ExtractOption {
	return func(c *extractConfig) { c.mapEvent = fn }
}

// tileStageFunc receives a tile plan's or drawing's stage: stage is
// MapStepPlanning or MapStepDrawing, frac the whole map's fraction of that
// stage (0..1), done and total the drawing blocks of the section in progress.
type tileStageFunc func(stage string, frac float64, done, total int)

type tileStageKey struct{}

// withTileStages returns ctx carrying the tile stage callback. The tile code
// reports its planning and drawing through it; a context without one reports
// nothing.
func withTileStages(ctx context.Context, fn tileStageFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, tileStageKey{}, fn)
}

// withDrawingPlan returns the context a later section is planned in. Its planning happens inside the
// drawing step, so its reports stay the drawing step (the name does not jump back to planning) and move the
// bar through the first tenth of the section's share (base, step): the loader's planning reports, 0 to 1,
// map onto base to base + step/10. The fraction never falls below base, so the bar moves monotone.
func withDrawingPlan(ctx context.Context, base, step float64) context.Context {
	return withTileStages(ctx, func(stage string, frac float64, done, total int) {
		if stage == MapStepPlanning {
			reportTileStage(ctx, MapStepDrawing, base+step*0.1*frac, 0, 0)
		}
	})
}

type lastGrownKey struct{}

// withLastGrown returns ctx carrying fn, called once the job has reached its
// largest memory: at the first drawn block of the LAST tile section.
func withLastGrown(ctx context.Context, fn func()) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, lastGrownKey{}, fn)
}

// reportLastGrown calls the callback ctx carries, if any.
func reportLastGrown(ctx context.Context) {
	if fn, ok := ctx.Value(lastGrownKey{}).(func()); ok && fn != nil {
		fn()
	}
}

// reportTileStage forwards one tile stage to the callback ctx carries, if any.
func reportTileStage(ctx context.Context, stage string, frac float64, done, total int) {
	if fn, ok := ctx.Value(tileStageKey{}).(tileStageFunc); ok && fn != nil {
		fn(stage, frac, done, total)
	}
}

// The parts of a map job, the unit of its progress weight: the radar pack,
// the render geometry, the floor map and the tiles (planning and drawing).
const (
	MapPartPack     = "pack"
	MapPartGeometry = "geometry"
	MapPartFloors   = "floors"
	MapPartTiles    = "tiles"
)

// MapPartOf returns the part a MapStep* name belongs to.
func MapPartOf(step string) string {
	switch step {
	case MapStepPack:
		return MapPartPack
	case MapStepGeometry:
		return MapPartGeometry
	case MapStepFloors:
		return MapPartFloors
	case MapStepPlanning, MapStepDrawing:
		return MapPartTiles
	}
	return ""
}

// MapPartWeight is a part's share of a map job's weight at the default detail: the same weights
// the map part stream (WithPartProgress) ticks with.
func MapPartWeight(part string) int {
	return MapPartWeightAt(part, TileDetailUpp(TileDetailDefault))
}

// MapPartWeightAt is MapPartWeight with the tiles at the detail upp (game units per px), the weight
// the run ticks with when it draws at that detail (WithTileDetail).
func MapPartWeightAt(part string, upp float64) int {
	switch part {
	case MapPartPack:
		return mapPartPack
	case MapPartGeometry:
		return mapPartGeometry
	case MapPartFloors:
		return mapPartFloors
	case MapPartTiles:
		return TileWeight(upp)
	}
	return 0
}
