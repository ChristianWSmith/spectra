package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// AnalyticsService is the M3 control plane: analysis config/rules, the
// per-match derived views (economy, classifications, KAST rounds, clutches,
// kill tags, utility, heatmaps), and saved filter presets. Heavy rows are
// computed by internal/analytics after import (worker stage "analyze") and
// read back through here.
//
// Row vocabulary: every derived view is served AS a models type
// (models.AnalysisConfig, EconomyRow, RoundClassification, PlayerRoundStat,
// Kill tag) — their JSON tags are the
// frontend contract and the store returns them directly, so there is no
// copy loop to drift. Two twins are deliberately kept below, each for a
// shape the models type does not have.

// ClutchRow is one 1vN clutch (a stored clutches row, derived by analyze).
// ReplayAnchorTick = start_tick for deep
// link. KEPT (not models.Clutch): the synthetic per-row ID the frontend
// keys its list on (models.Clutch has no id — rows are stored, not
// identified) and the replayAnchorTick tag the UI reads (models tags it
// replayAnchor).
type ClutchRow struct {
	ID           int64  `json:"id"`
	Round        int    `json:"round"`
	Size         int    `json:"size"` // 1vN → N
	SteamID      string `json:"steamId"`
	Name         string `json:"name"`
	StartTick    int    `json:"startTick"`
	EndTick      int    `json:"endTick"`
	BombState    string `json:"bombState"` // planted|carried|dropped|none
	Equip        int    `json:"equip"`
	Won          bool   `json:"won"`
	KillTicks    string `json:"killTicks"` // JSON array of int
	ReplayAnchor int    `json:"replayAnchorTick"`
}

// UtilityRow is one grenade with position/impact detail (utility_events).
// KEPT (not models.UtilityEvent): DetX/DetY/ThrowX/ThrowY are value floats
// — a missing position reads 0, which the utility grid's coordinate
// carve-out renders as the dash, while models.UtilityEvent carries
// *float64 + omitempty, which would drop the key and render NaN in the
// utility grid. Tick is the detonation tick; ThrowTick is the paired
// throw's own tick (0 = unpaired — the view falls back to Tick, never an
// interpolated throw time).
type UtilityRow struct {
	Tick        int     `json:"tick"`      // detonation tick
	ThrowTick   int     `json:"throwTick"` // paired throw's tick; 0 = unpaired
	Round       int     `json:"round"`
	Thrower     string  `json:"thrower"`
	ThrowerName string  `json:"throwerName"`
	Kind        string  `json:"kind"` // he|flash|smoke|molotov|incendiary|decoy
	DetX        float64 `json:"detX"`
	DetY        float64 `json:"detY"`
	ThrowX      float64 `json:"throwX"` // throw origin (0 = unknown → dash)
	ThrowY      float64 `json:"throwY"`
	Damage      int     `json:"damage"`
	FlashMs     int     `json:"flashMsTotal"`
	Affected    string  `json:"affected"` // JSON array of steamIDs
	Site        string  `json:"site"`
}

// HeatmapFilter selects the sample population for a heatmap.
//
// ZMin/ZMax restrict the population to ONE map-pack layer's world-Z band
// (the frontend sends the band of the floor its selector is on), so a
// multi-floor raster never paints another floor's samples on this floor's
// radar — one raster cannot be split per floor, hence no "all floors"
// band. The band is HALF-OPEN [ZMin, ZMax): inclusive low bound,
// exclusive high bound, the shared boundary claimed by the band whose
// zMin it is. That convention is canonical in
// frontend/src/lib/replay/layers.js layerIndexForZ ("Band convention" —
// THE rule for z→layer assignment) and is spelled out for pack authors in
// frontend/public/maps/README.md (`layers` z_min/z_max); this Go twin
// exists only because the sample pass runs server-side and must agree
// with that rule cell for cell. A nil bound is open on that side; both
// nil = no band = every sample counts (what a single-floor pack sends —
// today's behavior, unchanged).
//
// IncludeUnknownZ admits samples with no usable Z (missing or
// non-finite — they cannot be placed in any band): the frontend sets it
// for layer 0 only, mirroring layerIndexForZ's "missing Z → the default
// layer (index 0)" rule. A finite Z outside the band is dropped whether
// or not the flag is set.
type HeatmapFilter struct {
	RoundFrom int    `json:"roundFrom"` // <0 = all
	RoundTo   int    `json:"roundTo"`   // <0 = all
	SteamID   string `json:"steamId"`   // "" = all players
	Team      string `json:"team"`      // "" | ct | t
	// SteamIDs restricts the population to a list of players (nil = no
	// list; an empty non-nil list admits nobody). The team filter sends the
	// roster of one FINAL side here: a team is keyed by its final side, so
	// the team means the same players whatever side they played at a round.
	SteamIDs        []string `json:"steamIds"`
	ZMin            *float64 `json:"zMin"`            // band low bound, inclusive (nil = open)
	ZMax            *float64 `json:"zMax"`            // band high bound, exclusive (nil = open)
	IncludeUnknownZ bool     `json:"includeUnknownZ"` // count samples with a missing/non-finite Z
}

// admitsPlayer reports whether a sample of steamID belongs to the player
// list (SteamID is the single-player selector, SteamIDs the team list).
func (f HeatmapFilter) admitsPlayer(steamID string) bool {
	if f.SteamID != "" && steamID != f.SteamID {
		return false
	}
	return f.SteamIDs == nil || slices.Contains(f.SteamIDs, steamID)
}

// zInBand reports whether a sample with world Z z belongs to the
// selected layer's band (hasZ = false when the sample carries no Z at
// all). The half-open test and the missing-Z→default fallback are
// layerIndexForZ's rules (frontend/src/lib/replay/layers.js, cited on
// HeatmapFilter) restated for the server-side sample pass; with no band
// (both bounds nil) every sample counts, exactly as before layers
// existed.
func (f HeatmapFilter) zInBand(z float64, hasZ bool) bool {
	if f.ZMin == nil && f.ZMax == nil {
		return true
	}
	if !hasZ || math.IsNaN(z) || math.IsInf(z, 0) {
		return f.IncludeUnknownZ
	}
	if f.ZMin != nil && z < *f.ZMin {
		return false
	}
	if f.ZMax != nil && z >= *f.ZMax {
		return false
	}
	return true
}

// HeatmapGrid is a server-computed raster over the map-pack bounds
// (world units → grid cells; streamed from the sidecar, never fully loaded
// client-side).
type HeatmapGrid struct {
	Kind    string  `json:"kind"` // presence|kills|deaths|damage|<util>_<thrown|det>|kd (kd: the signed combine, GetHeatmapKD)
	W       int     `json:"w"`
	H       int     `json:"h"`
	MinX    float64 `json:"minX"`
	MinY    float64 `json:"minY"`
	MaxX    float64 `json:"maxX"`
	MaxY    float64 `json:"maxY"`
	Max     float64 `json:"max"`
	Samples int     `json:"samples"`
	// Pad is the world-unit reach of the splat kernel the raster was
	// rendered with (= heatmapPad in heatmap.go — the 3σ reach every
	// extent is padded by). The wire carries it so the region drill can
	// expand the CLICKED CELL by it: a cell's value is the
	// Gaussian-smeared sum of everything within pad, so the events whose
	// splat can reach the cell live in cell ± pad — the raw ~30×36u cell
	// edges hold almost no event endpoints (the drill that handed those
	// edges over queried a region nothing had painted). Every grid carries
	// it, empty rasters included (one contract, no zero special case).
	Pad   float64   `json:"pad"`
	Cells []float64 `json:"cells"` // row-major w*h, time-weighted (seconds) or counts
}

// heatmapGridSide/heatmapPad and the raster arithmetic live in heatmap.go
// (shared by the presence and event kinds).

// AnalyticsService — see doc comment above. Background recompute state
// (in-flight runs) lives in rc; progress/completion is announced on the
// app's event bus (event consts below).
type AnalyticsService struct {
	st  *store.Store
	app *application.App
	rc  recomputeRunner
	// computeLock is the shared ONE-COMPUTE-AT-A-TIME lock: main creates
	// one and hands it to AnalyticsService and the import pipeline
	// (library.Options.ComputeLock) alike, so a background recompute can
	// never overlap an import's analyze pass. Nil in package tests — the
	// runner then keeps its private slot (still serialized, just not
	// across services). Adopted before the first submit (useComputeLock).
	computeLock *sync.Mutex
	// budget is the machine-wide work-token pool (internal/budget). ONE
	// owner exception (owner, 2026-12-14): VISIBILITY analysis — a run
	// whose EncounterBuild stamp is stale, i.e. the encounter build that
	// leases render geometry — takes ONE token before the compute slot;
	// every other analysis run takes none. Nil in package tests (the
	// no-op every construction site without wiring gets); main hands ONE
	// shared budget in beside computeLock (useBudget, before any submit).
	budget *budget.Budget
	// encounters is where the EncounterBuild step reads its sidecar and geometry.
	encounters encbuild.EncounterSource
}

// eventEncounterBuild is spectra:encounter-build: one steady "analysing
// visibility" state for a recompute batch that rebuilds stale encounter
// windows (true at the batch's start, false when its last member finishes).
const eventEncounterBuild = "spectra:encounter-build"

// EncounterBuildEvent is the payload of spectra:encounter-build.
type EncounterBuildEvent struct {
	Active bool `json:"active"`
	Total  int  `json:"total"`
}

// Event names emitted by AnalyticsService. Deliberately NOT
// spectra:job-progress / spectra:job-done: those payloads key a jobId in
// the Library's job store (services.js jobProgress map), and neither a
// heatmap generate nor a re-run analysis is a library job — no jobs-table
// row, no job event (mappackservice.go eventAssetProgress carries the same
// rule for asset extraction).
//
//	heatmap-progress — progress ONLY (it changes no row, so it never
//	  enters services.js's read-cache flush list; only Heatmaps' chip
//	  subscribes).
//	analysis-progress — progress ONLY, same rule (queued run started).
//	analysis-done     — the DATA change: the recompute replaced the match's
//	  derived rows, so services.js flushes the read cache on this one.
const (
	eventHeatmapProgress  = "spectra:heatmap-progress"
	eventAnalysisProgress = "spectra:analysis-progress"
	eventAnalysisDone     = "spectra:analysis-done"
)

// heatmapProgressMinInterval throttles spectra:heatmap-progress to at
// most one per 100 ms — the same cadence as library.go's
// progressMinInterval and mappackservice.go's assetProgressMinInterval.
const heatmapProgressMinInterval = 100 * time.Millisecond

// The presence heatmap's two phases (the payload's stage values). "load"
// reads + decodes the sidecar streams; "raster" builds extents and cells.
// The stage names the phase; the figure is one monotone value across both
// (see presenceRaster), so a stage change never restarts the figure.
const (
	heatmapStageLoad   = "load"
	heatmapStageRaster = "raster"
)

// heatmapUnitScale is the thousandths a presence unit is reported in: the
// figure is done/total with total = 2 units per source × this scale.
const heatmapUnitScale = 1000

// HeatmapProgressEvent is the payload of spectra:heatmap-progress: one
// generate's progress ({stage, done, total} — the shape AssetProgressEvent
// set for progress payloads, minus the family key: one emitter, one family,
// the heatmap). done/total is ONE monotone figure over load and raster
// (thousandths of the generate's 2-units-per-source total); stage only
// names the phase. A presence generate never sends total 0.
type HeatmapProgressEvent struct {
	Stage string `json:"stage"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// heatmapProgressFor returns the spectra:heatmap-progress callback for a
// generate on a service that holds an app handle — the production adapter
// over heatmapProgress (the throttled emitter). A nil app (services
// constructed without a handle, as the package tests do) means no
// emitter: presenceRaster turns a nil callback into a no-op.
func heatmapProgressFor(app *application.App) func(stage string, done, total int) {
	if app == nil {
		return nil
	}
	return heatmapProgress(func(ev HeatmapProgressEvent) {
		app.Event.Emit(eventHeatmapProgress, ev)
	})
}

// heatmapProgress builds the per-phase progress callback GetHeatmap wires
// into presenceRaster — THE one spectra:heatmap-progress emitter.
// Emission goes through emit (production: app.Event.Emit via
// heatmapProgressFor; tests: a recorder), throttled to
// heatmapProgressMinInterval with two never-throttled exemptions: a STAGE
// change (the chip must switch phases immediately, never render the old
// phase's numbers against the new stage) and the closing call
// (total > 0 && done >= total — the bar lands on the end instead of
// stalling short of it).
func heatmapProgress(emit func(HeatmapProgressEvent)) func(stage string, done, total int) {
	return throttledHeatmapProgress(heatmapProgressMinInterval, emit)
}

// throttledHeatmapProgress is heatmapProgress with the throttle window
// passed in — the seam the tests use to pin the drop rule without racing
// the real clock (production always passes heatmapProgressMinInterval via
// heatmapProgress).
func throttledHeatmapProgress(window time.Duration, emit func(HeatmapProgressEvent)) func(stage string, done, total int) {
	if emit == nil {
		return nil
	}
	var last time.Time
	lastStage := ""
	return func(stage string, done, total int) {
		now := time.Now()
		complete := total > 0 && done >= total
		if !last.IsZero() && stage == lastStage && !complete && now.Sub(last) < window {
			return
		}
		last, lastStage = now, stage
		emit(HeatmapProgressEvent{Stage: stage, Done: done, Total: total})
	}
}

// AnalysisConfigView is the ONE GetAnalysisConfig response (the API
// contract buyui builds against): the trade rules, the four loadout
// definitions, and the thresholds/values DERIVED from the current
// extracted prices at read time. Values is null when the loadouts cannot
// be priced (prices not extracted yet), and PricesAvailable says whether
// any equipment price has been extracted at all.
type AnalysisConfigView struct {
	TradeWindowS      float64            `json:"tradeWindowS"`
	TradeOppDistance  int                `json:"tradeOppDistance"`
	BlindFloorMS      float64            `json:"blindFloorMS"`
	AimEngageWindowMS float64            `json:"aimEngageWindowMS"`
	AimShotConeDeg    float64            `json:"aimShotConeDeg"`
	AimTTKGraceMS     float64            `json:"aimTTKGraceMS"`
	BurstGapMS        float64            `json:"burstGapMS"`
	BurstMinShots     float64            `json:"burstMinShots"`
	VisGridN          int                `json:"visGridN"`
	VisRequired       int                `json:"visRequired"`
	VisMinTicks       int                `json:"visMinTicks"`
	VisGapTicks       int                `json:"visGapTicks"`
	VisMaxDistance    int                `json:"visMaxDistance"`
	Loadouts          models.BuyLoadouts `json:"loadouts"`
	Values            *models.BuyValues  `json:"values"`
	PricesAvailable   bool               `json:"pricesAvailable"`
	// Changed reports whether THIS SetAnalysisConfig stored new values: a
	// save the store judged identical returns the stored view with Changed
	// false (no write, no fingerprint publish, nothing goes behind), so the
	// caller can say "no changes" instead of kicking a recompute. A read
	// (GetAnalysisConfig) always leaves it false.
	Changed bool `json:"changed"`
}

// AnalysisConfigInput is the SetAnalysisConfig request. Loadouts is the
// rule the save is about; the trade-rule fields are OPTIONAL (absent =
// keep the stored value), so a loadout-only save never has to restate
// them.
type AnalysisConfigInput struct {
	TradeWindowS      *float64            `json:"tradeWindowS"`
	TradeOppDistance  *int                `json:"tradeOppDistance"`
	BlindFloorMS      *float64            `json:"blindFloorMS"`
	AimEngageWindowMS *float64            `json:"aimEngageWindowMS"`
	AimShotConeDeg    *float64            `json:"aimShotConeDeg"`
	AimTTKGraceMS     *float64            `json:"aimTTKGraceMS"`
	BurstGapMS        *float64            `json:"burstGapMS"`
	BurstMinShots     *float64            `json:"burstMinShots"`
	VisGridN          *int                `json:"visGridN"`
	VisRequired       *int                `json:"visRequired"`
	VisMinTicks       *int                `json:"visMinTicks"`
	VisGapTicks       *int                `json:"visGapTicks"`
	VisMaxDistance    *int                `json:"visMaxDistance"`
	Loadouts          *models.BuyLoadouts `json:"loadouts"`
}

// GetAnalysisConfig returns the active analysis rules with the four
// loadout definitions and their live-derived values (defaults seeded on
// first use — the loadout miss path seeds models.DefaultBuyLoadouts).
// The dollar values are recomputed from the current extracted prices on
// EVERY read and never persisted (models/buyloadouts.go).
func (s *AnalyticsService) GetAnalysisConfig() (AnalysisConfigView, error) {
	return s.analysisView()
}

// analysisView composes the GetAnalysisConfig shape from the store.
func (s *AnalyticsService) analysisView() (AnalysisConfigView, error) {
	in, err := s.st.GetAnalysisInput()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	prices, err := s.st.EquipmentPrices()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	view := AnalysisConfigView{
		TradeWindowS:      in.Config.TradeWindowS,
		TradeOppDistance:  in.Config.TradeOppDistance,
		BlindFloorMS:      in.Config.BlindFloorMS,
		AimEngageWindowMS: in.Config.AimEngageWindowMS,
		AimShotConeDeg:    in.Config.AimShotConeDeg,
		AimTTKGraceMS:     in.Config.AimTTKGraceMS,
		BurstGapMS:        in.Config.BurstGapMS,
		BurstMinShots:     in.Config.BurstMinShots,
		VisGridN:          in.Config.VisGridN,
		VisRequired:       in.Config.VisRequired,
		VisMinTicks:       in.Config.VisMinTicks,
		VisGapTicks:       in.Config.VisGapTicks,
		VisMaxDistance:    in.Config.VisMaxDistance,
		Loadouts:          in.Loadouts,
		PricesAvailable:   len(prices) > 0,
	}
	if values, ok := models.DeriveBuyValues(in.Loadouts, prices); ok {
		v := values
		view.Values = &v
	}
	return view, nil
}

// SetAnalysisConfig stores the rules ONLY when
// something actually changed: an identical save is a NO-OP — no store
// write, no fingerprint publish, the current view returned untouched with
// Changed false (a Save that changes
// nothing must leave every match's behind-state alone). A save that DID
// change something returns the stored view with Changed true, which is the
// caller's signal to kick its one background recompute.
//
// VALIDATION (the persistence boundary — this gate, not only the UI):
//
//   - trade window ≥ 1s, trade-opportunity distance ≥ 0;
//   - per side, the full-buy loadout must be worth at least as much as the
//     force-buy loadout, compared on the CALCULATED money from the current
//     prices and SIDE-INDEPENDENTLY: T constrains T, CT constrains CT. Both
//     editing directions are caught (raising Force can invalidate an
//     existing Full, and lowering Full can invalidate an existing Force),
//     and the error names the side and which threshold to adjust.
//
// When the prices are unavailable the money comparison cannot be made, so
// it is skipped (the save still lands; Values stays null until extraction).
//
// Does NOT recompute — call RecomputeAnalysis per match (or RecomputeAll
// for the behind set) explicitly, as the Settings save flow does.
func (s *AnalyticsService) SetAnalysisConfig(in AnalysisConfigInput) (AnalysisConfigView, error) {
	cur, err := s.analysisView()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	next := models.AnalysisConfig{
		TradeWindowS:      cur.TradeWindowS,
		TradeOppDistance:  cur.TradeOppDistance,
		BlindFloorMS:      cur.BlindFloorMS,
		AimEngageWindowMS: cur.AimEngageWindowMS,
		AimShotConeDeg:    cur.AimShotConeDeg,
		AimTTKGraceMS:     cur.AimTTKGraceMS,
		BurstGapMS:        cur.BurstGapMS,
		BurstMinShots:     cur.BurstMinShots,
		VisGridN:          cur.VisGridN,
		VisRequired:       cur.VisRequired,
		VisMinTicks:       cur.VisMinTicks,
		VisGapTicks:       cur.VisGapTicks,
		VisMaxDistance:    cur.VisMaxDistance,
	}
	if in.TradeWindowS != nil {
		next.TradeWindowS = *in.TradeWindowS
	}
	if in.TradeOppDistance != nil {
		next.TradeOppDistance = *in.TradeOppDistance
	}
	if in.BlindFloorMS != nil {
		next.BlindFloorMS = *in.BlindFloorMS
	}
	if in.AimEngageWindowMS != nil {
		next.AimEngageWindowMS = *in.AimEngageWindowMS
	}
	if in.AimShotConeDeg != nil {
		next.AimShotConeDeg = *in.AimShotConeDeg
	}
	if in.AimTTKGraceMS != nil {
		next.AimTTKGraceMS = *in.AimTTKGraceMS
	}
	if in.BurstGapMS != nil {
		next.BurstGapMS = *in.BurstGapMS
	}
	if in.BurstMinShots != nil {
		next.BurstMinShots = *in.BurstMinShots
	}
	if in.VisGridN != nil {
		next.VisGridN = *in.VisGridN
	}
	if in.VisRequired != nil {
		next.VisRequired = *in.VisRequired
	}
	if in.VisMinTicks != nil {
		next.VisMinTicks = *in.VisMinTicks
	}
	if in.VisGapTicks != nil {
		next.VisGapTicks = *in.VisGapTicks
	}
	if in.VisMaxDistance != nil {
		next.VisMaxDistance = *in.VisMaxDistance
	}
	loadouts := cur.Loadouts
	if in.Loadouts != nil {
		loadouts = *in.Loadouts
	}
	// The same bounds the Analysis Primitives inputs carry (min/max on the trade
	// window, min 0 on the distance); the UI is a convenience, this is the gate.
	if !(next.TradeWindowS >= models.MinTradeWindowS && next.TradeWindowS <= models.MaxTradeWindowS) {
		return AnalysisConfigView{}, fmt.Errorf("trade window must be between %g and %g seconds", models.MinTradeWindowS, models.MaxTradeWindowS)
	}
	if next.TradeOppDistance < 0 {
		return AnalysisConfigView{}, errors.New("trade-opportunity distance can't be negative")
	}
	if !(next.BlindFloorMS >= 0 && next.BlindFloorMS <= thresholds.UtilBlindCapMS) {
		return AnalysisConfigView{}, fmt.Errorf("blind floor must be between 0 and %d ms (the game's blind cap)", thresholds.UtilBlindCapMS)
	}
	// The aim bounds (the same numbers the Analysis Primitives inputs carry).
	if err := checkAimBound("aim engagement window", "ms", next.AimEngageWindowMS, 0, thresholds.AimEngageWindowMaxMS); err != nil {
		return AnalysisConfigView{}, err
	}
	if err := checkAimBound("aim shot cone", "degrees", next.AimShotConeDeg, 0, thresholds.AimShotConeMaxDeg); err != nil {
		return AnalysisConfigView{}, err
	}
	if err := checkAimBound("aim kill grace", "ms", next.AimTTKGraceMS, 0, thresholds.AimTTKGraceMaxMS); err != nil {
		return AnalysisConfigView{}, err
	}
	if err := checkAimBound("burst gap", "ms", next.BurstGapMS, 0, thresholds.BurstGapMaxMS); err != nil {
		return AnalysisConfigView{}, err
	}
	if err := checkAimBound("burst minimum shots", "shots", next.BurstMinShots, thresholds.BurstMinShotsMin, thresholds.BurstMinShotsMax); err != nil {
		return AnalysisConfigView{}, err
	}
	// The visibility bounds: the grid's points per edge (the registry's
	// VIS_GRID_N_MIN..VIS_GRID_N_MAX, the same entries the sampler validates and
	// the Analysis Primitives inputs show), at least one point required (the cap
	// per view is the runtime's), and the timeline rules are counts that are never
	// negative (0 = off for min, gap and distance).
	if next.VisGridN < thresholds.VisGridNMin || next.VisGridN > thresholds.VisGridNMax {
		return AnalysisConfigView{}, fmt.Errorf("visibility grid density must be between %d and %d points per edge", thresholds.VisGridNMin, thresholds.VisGridNMax)
	}
	if next.VisRequired < 1 {
		return AnalysisConfigView{}, errors.New("visibility points required must be at least 1")
	}
	if next.VisMinTicks < 0 {
		return AnalysisConfigView{}, errors.New("minimum visible duration can't be negative (use 0 for no minimum)")
	}
	if next.VisGapTicks < 0 {
		return AnalysisConfigView{}, errors.New("gap tolerance can't be negative (use 0 for no tolerance)")
	}
	if next.VisMaxDistance < 0 {
		return AnalysisConfigView{}, errors.New("maximum distance can't be negative (use 0 for unlimited)")
	}
	prices, err := s.st.EquipmentPrices()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	if err := validateLoadoutThresholds(loadouts, prices); err != nil {
		return AnalysisConfigView{}, err
	}
	sides, err := s.st.EquipmentSides()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	if err := validateLoadoutSides(loadouts, sides); err != nil {
		return AnalysisConfigView{}, err
	}
	if err := validateCarryCaps(loadouts); err != nil {
		return AnalysisConfigView{}, err
	}
	// Identical rules → return the stored view as-is: no write, nothing
	// published, Changed false.
	if next.TradeWindowS == cur.TradeWindowS &&
		next.TradeOppDistance == cur.TradeOppDistance &&
		next.BlindFloorMS == cur.BlindFloorMS &&
		next.AimEngageWindowMS == cur.AimEngageWindowMS &&
		next.AimShotConeDeg == cur.AimShotConeDeg &&
		next.AimTTKGraceMS == cur.AimTTKGraceMS &&
		next.BurstGapMS == cur.BurstGapMS &&
		next.BurstMinShots == cur.BurstMinShots &&
		next.VisGridN == cur.VisGridN &&
		next.VisRequired == cur.VisRequired &&
		next.VisMinTicks == cur.VisMinTicks &&
		next.VisGapTicks == cur.VisGapTicks &&
		next.VisMaxDistance == cur.VisMaxDistance &&
		store.SameLoadouts(loadouts, cur.Loadouts) {
		return cur, nil
	}
	// One fingerprint map per tick rate the library needs: the rule save
	// must move the published row at EVERY rate, or a non-default-rate
	// match's stamp would keep matching the pre-save row.
	weapons, err := s.st.WeaponFacts()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	buy := models.DeriveBuyThresholds(loadouts, prices)
	buy.WeaponSpeeds = store.WeaponSpeedsOf(weapons)
	fps, err := analytics.LiveFingerprintsByRate(s.st, store.AnalysisInput{
		Config:   next,
		Loadouts: loadouts,
		Buy:      buy,
	})
	if err != nil {
		return AnalysisConfigView{}, err
	}
	if _, _, err := s.st.SetConfig(next, loadouts, fps); err != nil {
		return AnalysisConfigView{}, err
	}
	// The published fingerprints moved: every replay analysis stream built under
	// the old ones is pending now (SIDECAR-PLAN S5). A failure is logged; the
	// startup reconcile re-marks them.
	if err := library.ReconcileAnalysisStreams(s.st, s.computeLock); err != nil {
		log.Printf("replay analysis: reconcile after a rules save: %v", err)
	}
	saved, err := s.analysisView()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	saved.Changed = true
	return saved, nil
}

// validateLoadoutSides enforces the game's purchase restriction: a T loadout may not hold an item
// only CT may buy, and a CT loadout may not hold a T-only item (the extracted sides). An item with
// no extracted side is allowed (the side is unknown, never guessed as restricted).
func validateLoadoutSides(l models.BuyLoadouts, sides map[string]string) error {
	check := func(items []models.LoadoutItem, side, label string) error {
		for _, it := range items {
			if !models.ItemSideAllowed(sides[it.ID], side) {
				return fmt.Errorf("the %s loadout can't buy %s — only the other side can", label, it.ID)
			}
		}
		return nil
	}
	if err := check(l.Force.T, "t", "T force"); err != nil {
		return err
	}
	if err := check(l.Full.T, "t", "T full"); err != nil {
		return err
	}
	if err := check(l.Force.CT, "ct", "CT force"); err != nil {
		return err
	}
	return check(l.Full.CT, "ct", "CT full")
}

// validateCarryCaps enforces the grenade carry limits (CS2.md "Grenade purchase / carry
// limits"): one loadout holds at most thresholds.UtilCarryMax grenades in total and at most
// thresholds.UtilFlashCarryMax flashbangs, and every other grenade kind at most one. The
// loadout editor enforces the same caps per item; the save re-checks the stored shape.
func validateCarryCaps(l models.BuyLoadouts) error {
	check := func(items []models.LoadoutItem, label string) error {
		total := 0
		for _, it := range items {
			if !models.IsUtilityWeapon(it.ID) {
				continue
			}
			if strings.EqualFold(it.ID, "Flashbang") {
				if it.Qty > thresholds.UtilFlashCarryMax {
					return fmt.Errorf("the %s loadout holds %d flashbangs — a player carries at most %d", label, it.Qty, thresholds.UtilFlashCarryMax)
				}
			} else if it.Qty > 1 {
				return fmt.Errorf("the %s loadout holds %d %s — a player carries at most one of each grenade kind besides the flashbang", label, it.Qty, it.ID)
			}
			total += it.Qty
		}
		if total > thresholds.UtilCarryMax {
			return fmt.Errorf("the %s loadout holds %d grenades — a player carries at most %d", label, total, thresholds.UtilCarryMax)
		}
		return nil
	}
	for _, c := range []struct {
		items []models.LoadoutItem
		label string
	}{
		{l.Force.T, "T force"}, {l.Full.T, "T full"}, {l.Force.CT, "CT force"}, {l.Full.CT, "CT full"},
	} {
		if err := check(c.items, c.label); err != nil {
			return err
		}
	}
	return nil
}

// validateLoadoutThresholds enforces full ≥ force per side on the
// CALCULATED values, each side against its own numbers only. The message
// names the side and the loadout to adjust (tier-2 hint length).
func validateLoadoutThresholds(l models.BuyLoadouts, prices map[string]int) error {
	v, ok := models.DeriveBuyValues(l, prices)
	if !ok {
		return nil // prices unavailable: the money comparison can't be made (see SetAnalysisConfig)
	}
	if v.Force.T <= 0 || v.Force.CT <= 0 || v.Full.T <= 0 || v.Full.CT <= 0 {
		return errors.New("each loadout needs at least one priced item")
	}
	if v.Full.T < v.Force.T {
		return fmt.Errorf("the T full-buy threshold ($%d) must be at least the T force-buy threshold ($%d) — add to the T full loadout or trim the T force loadout",
			v.Full.T, v.Force.T)
	}
	if v.Full.CT < v.Force.CT {
		return fmt.Errorf("the CT full-buy threshold ($%d) must be at least the CT force-buy threshold ($%d) — add to the CT full loadout or trim the CT force loadout",
			v.Full.CT, v.Force.CT)
	}
	return nil
}

// GetEquipmentCatalog returns every loadout-able item with its CURRENT
// extracted price — the ids a loadout Item may name (the same canonical
// equipment name space as the icon manifest). An item the extraction has
// not priced is omitted, so an empty catalog means "prices not extracted
// yet" beside GetAnalysisConfig's pricesAvailable.
func (s *AnalyticsService) GetEquipmentCatalog() ([]models.CatalogItem, error) {
	prices, err := s.st.EquipmentPrices()
	if err != nil {
		return nil, err
	}
	sides, err := s.st.EquipmentSides()
	if err != nil {
		return nil, err
	}
	return models.EquipmentCatalog(prices, sides), nil
}

// --- Background recompute ----------------------------------------------------
//
// RecomputeAnalysis SUBMITS the compute: analytics.Compute runs on a
// goroutine, so the binding returns as soon as the run is queued — the
// Settings dialog can close and the user can navigate away while it
// continues. The outcome rides events instead of the call's return:
//
//	spectra:analysis-progress {matchId, stage, done, total} — a submitted
//	  run actually started. stage is models.StageAnalyze; done/total are
//	  0/0 (indeterminate): analytics.Compute exposes no cheap per-stage
//	  counters, so the indicator is an honest indeterminate bar with a
//	  truthful stage — never a fabricated percentage.
//	spectra:analysis-done {matchId, error} — the run REPLACED the match's
//	  derived rows (error "" on success, the failure text otherwise).
//	  This is the data-change signal: services.js's listener beside the
//	  recomputeAnalysis wrapper flushes the read cache HERE, at
//	  completion — invalidating at submission would let the next read
//	  re-cache pre-compute rows and serve them stale.
//
// Runs are deduped per match (a second submit while one is in flight is a
// no-op whose events keep driving the UI), queued FIFO, and drained by ONE
// runner goroutine (so a bulk batch never parks a goroutine per match).
// Analysis is LIGHT work: a run takes no machine work token — EXCEPT the
// owner exception (owner, 2026-12-14): VISIBILITY analysis, a run whose
// EncounterBuild stamp is stale (it leases render geometry), takes ONE
// budget token before the compute slot (see run). Every other run takes
// only the compute slot below. The runs are SERIALIZED on that slot:
// analytics.Compute ends in store.RebuildCareer, a read-modify-write over
// EVERY match's player_stats — two overlapping Computes could commit a
// career rollup built from a pre-recompute snapshot (the store is
// single-connection, but each Compute issues separate transactions). The
// slot is SHARED with the import pipeline: main wires the same mutex
// into library.Options.ComputeLock, so an import's analyze pass and a
// background recompute never overlap either (they both end in that same
// rollup).
//
// RecomputeAll is the BULK twin: it resolves the behind set server-side
// (store.MatchListFilter.Behind), reads the config ONCE, and queues one
// run per id through the same slot and the same per-match events (the UI
// counts the N analysis-done). Its runs use analytics.ComputeForBatch —
// no per-match career rebuild; the runner rebuilds career ONCE inside the
// last batch member's slot hold (see submitBatch). Tradeoff, deliberate:
// if the process dies mid-batch, that deferred rebuild never happens and
// player_career stays stale until the next Compute (an import or a single
// recompute) or a match delete rebuilds it — no crash-recovery machinery
// is added for it. A single RecomputeAnalysis interleaved with a batch
// keeps today's per-run rebuild (its own Compute owns it).
//
// AnalysisProgressEvent / AnalysisDoneEvent are the two payloads; the
// progress one is progress-only (never a cache flush), the done one is
// the data change.

// AnalysisProgressEvent is the payload of spectra:analysis-progress — a
// queued background recompute starting its compute.
type AnalysisProgressEvent struct {
	MatchID int64  `json:"matchId"`
	Stage   string `json:"stage"` // models.StageAnalyze
	Done    int    `json:"done"`  // 0 — indeterminate (see RecomputeAnalysis)
	Total   int    `json:"total"` // 0 — indeterminate
}

// AnalysisDoneEvent is the payload of spectra:analysis-done — one
// background recompute's outcome; Error is "" on success.
type AnalysisDoneEvent struct {
	MatchID int64  `json:"matchId"`
	Error   string `json:"error"`
}

// recomputeRunner tracks and serializes background recomputes. Zero value
// ready to use (maps are created under mu on first submit); emit/compute
// are passed per submit so the tests can drive it with a fake compute and
// a recorder while production uses AnalyticsService's app handle.
type recomputeRunner struct {
	mu      sync.Mutex
	queued  map[int64]bool
	running map[int64]bool
	// slot is the ONE compute lock (see the serialization rationale in
	// the background-recompute block above). nil until first use keeps
	// the zero value ready: gate() then creates a private one — or
	// adopts the shared lock main injects through
	// AnalyticsService.computeLock (useComputeLock, before any submit).
	slot *sync.Mutex
	// budget is the machine-wide work-token pool a VISIBILITY run (one
	// whose encounter windows are stale — see runJob.visibility) draws ONE
	// token from BEFORE the slot; every other run draws none (owner,
	// 2026-12-14). nil = unbudgeted no-op (package tests). Adopted before
	// the first submit (useBudget), beside useComputeLock.
	budget *budget.Budget
	// jobs is the FIFO of queued runs not yet started, drained by ONE
	// runner goroutine (drain) that is alive exactly while draining is
	// true. A bulk batch therefore holds one goroutine and a slice of
	// pending jobs, never one parked goroutine per match. Protected by mu.
	jobs     []runJob
	draining bool
	// followUpRunning/followUpPending coordinate the ONE follow-up
	// coordinator (the pattern the old sweep scheduler used): a kick
	// while one runs sets the pending flag instead, and the coordinator
	// takes one more round before it stops. Protected by mu.
	followUpRunning bool
	followUpPending bool
}

// gate returns the runner's compute lock, creating the private one on
// first use.
func (r *recomputeRunner) gate() *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slot == nil {
		r.slot = &sync.Mutex{}
	}
	return r.slot
}

// useComputeLock points the runner at the shared compute lock (wired by
// main beside the import pipeline — see AnalyticsService.computeLock)
// before the first run is submitted: from then on imports and background
// recomputes take turns on the ONE lock. No-op when nothing is wired or
// when the runner already resolved its slot.
func (r *recomputeRunner) useComputeLock(shared *sync.Mutex) {
	if shared == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slot == nil {
		r.slot = shared
	}
}

// useBudget points the runner at the shared work-token pool (main's
// budget, beside the compute lock) before the first run is submitted:
// from then on a VISIBILITY run takes ONE token before its slot (token →
// lock order, never reversed). Set-once under mu (mirrors
// useComputeLock's first-resolution-wins), so a later call never writes
// a field a running job reads. No-op when nothing is wired.
func (r *recomputeRunner) useBudget(b *budget.Budget) {
	if b == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.budget == nil {
		r.budget = b
	}
}

// inFlight is the number of queued or running runs — the follow-up
// coordinator's drain test (it waits for this to hit zero before it
// re-resolves the behind set).
func (r *recomputeRunner) inFlight() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queued) + len(r.running)
}

// startFollowUp arms the follow-up coordinator: it reports true when the
// caller must run it, false when one is already running (the kick is
// remembered as pending for that coordinator's next round, so no trigger
// is lost in the hand-off).
func (r *recomputeRunner) startFollowUp() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.followUpRunning {
		r.followUpPending = true
		return false
	}
	r.followUpRunning = true
	return true
}

// stopFollowUp releases the coordinator and reports whether a kick arrived
// while it ran (the caller then takes one more round). forced — the hard
// cap or an error — drops the pending kick too, so the bound always holds.
func (r *recomputeRunner) stopFollowUp(forced bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	again := r.followUpPending && !forced
	r.followUpRunning = false
	r.followUpPending = false
	return again
}

// careerBatch is one submitBatch's deferred career rebuild: remaining is
// how many of its members have not finished their compute yet. It is
// seeded with the ACCEPTED count before any member is spawned, and the
// member that drives it to zero runs rebuild while still holding the
// compute slot — so a bulk run rebuilds career exactly once, never
// interleaved with another run.
type careerBatch struct {
	remaining int
	rebuild   func() error
	// onDone runs once, after the last member finishes (nil = none). A batch
	// with stale encounter builds uses it to end its one visibility state.
	onDone func()
}

// markQueued records matchID as queued; false when it is already queued
// or running (the per-match dedupe — no second run).
func (r *recomputeRunner) markQueued(matchID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.queued == nil {
		r.queued = map[int64]bool{}
	}
	if r.running == nil {
		r.running = map[int64]bool{}
	}
	if r.queued[matchID] || r.running[matchID] {
		return false
	}
	r.queued[matchID] = true
	return true
}

// runJob is one queued run waiting for the drain goroutine: compute is the
// match's work, batch its shared careerBatch (nil for a single run).
type runJob struct {
	matchID int64
	emit    func(name string, payload any)
	compute func() error
	batch   *careerBatch
	// visibility marks a run that rebuilds the encounter windows (its
	// EncounterBuild stamp is stale): it loads render geometry, so it is
	// heavy work — it takes ONE budget token BEFORE the compute slot. Every
	// other run takes none (owner, 2026-12-14). The token-before-slot
	// order is the invariant either way.
	visibility bool
}

// spawn enqueues one already-queued match. The queued state is announced
// here, synchronously, so the match shows as queued at the click even
// while the drain goroutine is busy with earlier runs. The run itself is
// executed by drain: ONE goroutine works the FIFO, so a bulk batch of N
// matches costs one goroutine and N queue entries, not N goroutines parked
// on the compute slot. A visibility run waits for its budget token while
// still queued (before the slot — see run); every other run takes only
// the compute slot, shared with the importer's analyze pass (see
// recomputeRunner.slot).
func (r *recomputeRunner) spawnJob(matchID int64, emit func(name string, payload any), compute func() error, batch *careerBatch, visibility bool) {
	emit(eventAnalysisProgress, AnalysisProgressEvent{
		MatchID: matchID, Stage: models.StageQueued, Done: 0, Total: 0,
	})
	r.mu.Lock()
	r.jobs = append(r.jobs, runJob{matchID: matchID, emit: emit, compute: compute, batch: batch, visibility: visibility})
	start := !r.draining
	r.draining = true
	r.mu.Unlock()
	if start {
		go r.drain()
	}
}

// drain works the job queue until it is empty, then exits (clearing
// draining under mu, so the next spawn starts a fresh drainer). Jobs run
// strictly in enqueue order, one at a time.
func (r *recomputeRunner) drain() {
	for {
		r.mu.Lock()
		if len(r.jobs) == 0 {
			r.draining = false
			r.mu.Unlock()
			return
		}
		job := r.jobs[0]
		r.jobs[0] = runJob{}
		r.jobs = r.jobs[1:]
		r.mu.Unlock()
		r.run(job)
	}
}

// run executes one queued job: for a VISIBILITY job take ONE machine work
// token first (token → slot order, never reversed), then take the compute
// slot, flip queued → running (emitting analysis-progress), run compute,
// then flip running → gone and emit analysis-done. A batch member
// decrements its shared remaining count after its compute and the one
// reaching zero runs the batch's deferred career rebuild — still inside
// this run's slot hold, before its analysis-done leaves (so the UI's last
// done of the batch implies the rebuild ran).
func (r *recomputeRunner) run(job runJob) {
	matchID, emit, compute, batch := job.matchID, job.emit, job.compute, job.batch
	if job.visibility {
		// Owner exception (2026-12-14): the encounter build loads render
		// geometry, so visibility analysis is budgeted like any other
		// heavy unit — ONE token BEFORE the compute slot (imports take the
		// token then the slot; the reverse order would deadlock). The wait
		// happens while the run is still QUEUED (it holds no slot), so a
		// batch parks at most ONE waiter in the pool's FIFO (the drain is
		// single-goroutine). Nil budget = unbudgeted (package tests).
		r.mu.Lock()
		b := r.budget
		r.mu.Unlock()
		b.Acquire()
		defer b.Release() // runs after slot.Unlock below (LIFO)
	}
	slot := r.gate() // one run at a time — see the serialization rationale
	slot.Lock()
	defer slot.Unlock()
	r.mu.Lock()
	delete(r.queued, matchID)
	r.running[matchID] = true
	r.mu.Unlock()
	emit(eventAnalysisProgress, AnalysisProgressEvent{
		MatchID: matchID, Stage: models.StageAnalyze, Done: 0, Total: 0,
	})
	err := compute()
	if batch != nil {
		r.mu.Lock()
		batch.remaining--
		last := batch.remaining == 0 && batch.rebuild != nil
		finished := batch.remaining == 0
		r.mu.Unlock()
		if last {
			// Its own stage, so the dock does not show the last match as
			// still analyzing while the profiles are rebuilt.
			emit(eventAnalysisProgress, AnalysisProgressEvent{
				MatchID: matchID, Stage: models.StageCareer, Done: 0, Total: 0,
			})
			// The batch's ONE career rebuild (RebuildCareer is a
			// full-library rollup — 16-34 s per rebuild at 1,000
			// matches, so N per-match rebuilds would dominate a bulk
			// run). A failure rides THIS member's analysis-done: the
			// members' own passes succeeded and are stamped; the
			// rollup is what lagged (it self-heals on the next
			// Compute or match delete).
			if rbErr := batch.rebuild(); rbErr != nil && err == nil {
				err = fmt.Errorf("rebuild career: %w", rbErr)
			}
		}
		if finished && batch.onDone != nil {
			batch.onDone()
		}
	}
	r.mu.Lock()
	delete(r.running, matchID)
	r.mu.Unlock()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	emit(eventAnalysisDone, AnalysisDoneEvent{MatchID: matchID, Error: msg})
}

// submit queues one match's run and returns false when that match is already
// queued or running (dedupe — no second run). visibility marks a run that
// may rebuild encounter windows (its stamp is stale): it takes a budget
// token before the compute slot (owner exception, 2026-12-14). It returns
// as soon as the run is queued; the drain goroutine runs it in FIFO order.
func (r *recomputeRunner) submit(matchID int64, visibility bool, emit func(name string, payload any), compute func() error) bool {
	if !r.markQueued(matchID) {
		return false
	}
	r.spawnJob(matchID, emit, compute, nil, visibility)
	return true
}

// submitBatch queues every id that is not already in flight as ONE batch
// (the rest are skipped by the same per-match dedupe as submit) and
// returns (submitted, skipped) — RecomputeAll's honest k/N. The accepted
// members share a careerBatch: career is rebuilt exactly ONCE, after their
// last compute, inside that member's slot hold (see spawn). The whole id
// list is resolved under mu BEFORE any member spawns, so a fast member
// can never decrement the count while later ids are still being accepted.
// An empty accepted set rebuilds nothing — the runs it would have joined
// already own their own rebuild.
// submitBatch queues ids as ONE batch. stale names the members whose
// encounter windows are stale: they drive the one steady
// spectra:encounter-build state AND take a budget token before the slot
// (visibility — the owner exception, 2026-12-14); nil = none.
func (r *recomputeRunner) submitBatch(ids []int64, stale map[int64]bool, emit func(name string, payload any), compute func(id int64) error, rebuild func() error) (submitted, skipped int) {
	r.mu.Lock()
	if r.queued == nil {
		r.queued = map[int64]bool{}
	}
	if r.running == nil {
		r.running = map[int64]bool{}
	}
	accepted := make([]int64, 0, len(ids))
	nStale := 0
	for _, id := range ids {
		if r.queued[id] || r.running[id] {
			skipped++
			continue
		}
		r.queued[id] = true // also dedupes a repeated id inside ids
		accepted = append(accepted, id)
		if stale[id] {
			nStale++
		}
	}
	r.mu.Unlock()
	if len(accepted) == 0 {
		return 0, skipped
	}
	batch := &careerBatch{remaining: len(accepted), rebuild: rebuild}
	if nStale > 0 {
		// ONE steady visibility state for the whole batch (not one per match).
		batch.onDone = func() { emit(eventEncounterBuild, EncounterBuildEvent{Active: false}) }
		emit(eventEncounterBuild, EncounterBuildEvent{Active: true, Total: nStale})
	}
	for _, id := range accepted {
		id := id
		r.spawnJob(id, emit, func() error { return compute(id) }, batch, stale[id])
	}
	return len(accepted), skipped
}

// RecomputeAnalysis re-runs classification + analytics for one match under
// the current rules and refreshes career rollups — IN THE BACKGROUND: it
// returns as soon as the run is queued (only the config read is
// synchronous), and the outcome arrives as spectra:analysis-done. A match
// already queued or running is a no-op. A run that fails on the match's own
// data flips it to FAILED through markAnalysisFailed — the batch's rule, so
// a deterministic failure is never re-attempted for ever. See the
// background-recompute block above for the events and the serialization
// rule.
func (s *AnalyticsService) RecomputeAnalysis(matchID int64) error {
	in, err := s.st.GetAnalysisInput()
	if err != nil {
		return err
	}
	cfg := analytics.ConfigFrom(in.Config, in.Buy, 0)
	st := s.st
	src := s.encounters
	// Visibility: classify with the SAME call the batch uses (encbuild.Stale),
	// still BEFORE the slot is taken — token-before-slot is the invariant
	// either way (the owner exception, 2026-12-14). encbuild.Stale
	// republishes the map's current geometry hash before it compares
	// (encbuild.mapHashOf), so after a re-export it reports stale where the
	// SQL-only probe (store.EncounterBuildStale: stamp vs the PUBLISHED
	// hash) reads "current" and would run the heavy build with NO token. A
	// probe error is not "current" either: queue the run as visibility (it
	// may build inside the slot) and let it fail honestly into
	// markAnalysisFailed, exactly as a batch member does.
	stale := true
	if isStale, err := encbuild.Stale(st, matchID, src); err != nil {
		log.Printf("recompute: probing match %d's encounter build (%v); queueing it as stale", matchID, err)
	} else {
		stale = isStale
	}
	s.rc.useComputeLock(s.computeLock) // share the ONE lock with the importer
	s.rc.useBudget(s.budget)           // + ONE machine work token for a visibility run (beside the lock)
	s.rc.submit(matchID, stale, s.emitEvent, func() error {
		// The batch's rule, applied to the single run too: a pass that
		// fails on this match's stored data flips it to FAILED, so a
		// deterministic failure cannot be re-attempted for ever (the
		// recovery-path ruling; see markAnalysisFailed).
		err := analyseMatch(st, matchID, cfg, src)
		if err != nil {
			s.markAnalysisFailed(matchID, err)
		}
		return err
	})
	return nil
}

// analyseMatch is one match's analysis run under the compute slot: the
// EncounterBuild step first (when its stamp is stale), then the derivations.
func analyseMatch(st *store.Store, matchID int64, cfg analytics.Config, src encbuild.EncounterSource) error {
	if err := library.MarkAnalysisPending(matchID); err != nil {
		return err
	}
	if _, err := encbuild.EncounterBuildStep(st, matchID, src); err != nil {
		return err
	}
	if err := analytics.Compute(st, matchID, cfg); err != nil {
		return err
	}
	publishReplayAnalysis(st, matchID)
	return nil
}

// publishReplayAnalysis publishes the replay analysis stream after an analysis
// commit (SIDECAR-PLAN S5). A failure leaves the match pending and is logged: it
// never fails the analysis the DB already committed.
func publishReplayAnalysis(st *store.Store, matchID int64) {
	if err := library.PublishAnalysis(st, matchID); err != nil {
		log.Printf("analysis: replay analysis stream (match %d): %v", matchID, err)
	}
}

// RecomputeAllResult is RecomputeAll's answer — honest k/N for the
// "re-run everything behind" button: Submitted runs were queued, Skipped
// were already queued or running (the runner's per-match dedupe), Total
// is the behind set resolved at submission (Submitted + Skipped ==
// Total; Total 0 = nothing is behind).
type RecomputeAllResult struct {
	Submitted int `json:"submitted"`
	Skipped   int `json:"skipped"`
	Total     int `json:"total"`
}

// RecomputeAll SUBMITS a background re-run of every match behind the
// current rules (store.MatchListFilter.Behind: ready AND an older
// the match's derivation stamps — 0/never counts as behind). The set is resolved
// SERVER-SIDE at submission, so the button can never act on a stale
// client list; every id goes through the same runner as
// RecomputeAnalysis — per-match dedupe, the single compute slot, and the
// per-match spectra:analysis-progress / spectra:analysis-done events the
// UI counts its N dones from (nothing about the per-match event contract
// changes).
//
// Config capture: the rules are read ONCE, before the first submit, and
// the SAME analytics.Config rides every run of the batch — so every member
// computes against one fingerprint generation (a save-rules change
// mid-batch therefore lands on the next batch, never half of this one).
//
// Follow-up: the batch it just submitted arms the ONE bounded follow-up
// coordinator (followUpLoop): when the runner drains it re-resolves the
// behind set and submits it again under a freshly read config, so a
// mid-batch save actually lands on the NEXT batch automatically instead
// of waiting for the user to press the button again — bounded by
// recomputeFollowUpCap so a pathological loop cannot spin.
//
// Career: the members run analytics.ComputeForBatch (no per-match
// RebuildCareer) and the runner rebuilds career ONCE after the last
// member, inside the compute slot — see the background-recompute block
// above for the crash tradeoff (mid-batch death leaves player_career
// stale until the next compute/rebuild; deliberate, no recovery
// machinery). Returns the counts as soon as the runs are queued.
func (s *AnalyticsService) RecomputeAll() (RecomputeAllResult, error) {
	ids, err := s.behindIDs()
	if err != nil {
		return RecomputeAllResult{}, err
	}
	res, err := s.submitBehindBatch(ids)
	if err != nil {
		return RecomputeAllResult{}, err
	}
	// Arm the follow-up whenever there was a behind set — even when this
	// call submitted nothing (every id was already in flight): the runs
	// holding them may themselves leave matches behind (a mid-batch save),
	// and the coordinator waits for exactly that drain.
	if len(ids) > 0 && s.rc.startFollowUp() {
		go s.followUpLoop()
	}
	return res, nil
}

// behindIDs resolves the behind set SERVER-side (the ONE spelling
// RecomputeAll and the follow-up coordinator share): ready matches whose
// the match's derivation stamps is older than the live rule version.
func (s *AnalyticsService) behindIDs() ([]int64, error) {
	behind, err := s.st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(behind))
	for i, m := range behind {
		ids[i] = m.ID
	}
	return ids, nil
}

// submitBehindBatch queues ids as ONE batch under ONE config read (the
// rules are read here, before the first submit, and the same
// analytics.Config rides every member — see RecomputeAll's doc).
func (s *AnalyticsService) submitBehindBatch(behind []int64) (RecomputeAllResult, error) {
	// A stale EncounterBuild stamp is no longer a re-parse: the batch member
	// rebuilds its windows from the analysis sidecar under the compute slot.
	// The stale set drives BOTH the batch's one steady encounter-build state
	// and the members' budget token (visibility, the owner exception
	// 2026-12-14); current members take neither.
	//
	// The probe is PER MATCH and never aborts the batch: a map with no
	// render geometry (or an unreadable sidecar) is that MATCH's failure —
	// its run fails under the slot and markAnalysisFailed takes it out of
	// the behind set (AGENTS: "a map with no geometry FAILS that match's
	// analysis"). Returning here instead would drop the whole batch, so the
	// follow-up and the next launch would re-attempt the same one id for
	// ever. An unproable id is queued as stale: it may build, so it takes
	// the token, and token-before-slot holds either way.
	stale := make(map[int64]bool)
	for _, id := range behind {
		isStale, err := encbuild.Stale(s.st, id, s.encounters)
		if err != nil {
			log.Printf("recompute: probing match %d's encounter build (%v); queueing it as stale", id, err)
			stale[id] = true
			continue
		}
		stale[id] = isStale
	}
	in, err := s.st.GetAnalysisInput()
	if err != nil {
		return RecomputeAllResult{}, err
	}
	cfg := analytics.ConfigFrom(in.Config, in.Buy, 0)
	st := s.st
	src := s.encounters
	rebuild := func() error {
		return st.RebuildCareerForMatches(behind)
	}
	s.rc.useComputeLock(s.computeLock) // share the ONE lock with the importer
	s.rc.useBudget(s.budget)           // + ONE machine work token per visibility run (beside the lock)
	submitted, skipped := s.rc.submitBatch(behind, stale, s.emitEvent,
		func(id int64) error {
			err := analyseMatchBatch(st, id, cfg, src)
			if err != nil {
				s.markAnalysisFailed(id, err)
			}
			return err
		},
		rebuild,
	)
	return RecomputeAllResult{
		Submitted: submitted,
		Skipped:   skipped,
		Total:     len(behind),
	}, nil
}

// analyseMatchBatch is analyseMatch for a batch member (ComputeForBatch: the
// career rollup is the batch's deferred rebuild, not the member's).
func analyseMatchBatch(st *store.Store, matchID int64, cfg analytics.Config, src encbuild.EncounterSource) error {
	if err := library.MarkAnalysisPending(matchID); err != nil {
		return err
	}
	if _, err := encbuild.EncounterBuildStep(st, matchID, src); err != nil {
		return err
	}
	if err := analytics.ComputeForBatch(st, matchID, cfg); err != nil {
		return err
	}
	publishReplayAnalysis(st, matchID)
	return nil
}

func analysisFailureIsInfrastructure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if strings.Contains(err.Error(), "database is closed") {
		return true
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED, sqlite3.SQLITE_READONLY,
			sqlite3.SQLITE_IOERR, sqlite3.SQLITE_FULL, sqlite3.SQLITE_CANTOPEN,
			sqlite3.SQLITE_PROTOCOL:
			return true
		}
	}
	return false
}

// markAnalysisFailed applies the owner's ruling ("flip to failed on
// first failure" — analysis is deterministic) to one recovery-path
// analysis failure: a verdict on the match's data flips it to FAILED,
// the terminal state a failed import produces (library.failJob), so it
// leaves the behind set, AnalysisPending stops refusing its pools and no
// follow-up round, later batch or launch re-attempts it. An
// infrastructure failure is left alone: the match stays ready with its
// old stamp for the recovery paths to retry once the environment
// recovers. The message mirrors the import path's analysis-failure
// framing (playerJobError's StageAnalyze arm).
func (s *AnalyticsService) markAnalysisFailed(matchID int64, err error) {
	if analysisFailureIsInfrastructure(err) {
		return
	}
	msg := fmt.Sprintf("Analysis failed: %s", err.Error())
	if ferr := s.st.SetMatchStatus(matchID, models.StatusFailed, msg); ferr != nil {
		log.Printf("recompute: marking match %d failed: %v", matchID, ferr)
		return
	}
	// The status flip is a library-row change: match-list views refetch
	// on it, exactly as a failed import's flip does (library.failJob).
	s.emitEvent(library.EventLibraryChanged, library.LibraryChangedEvent{})
}

// The follow-up coordinator's bounds: one hard cap on the batches a single
// chain may submit, and how often it checks that the runner drained.
const (
	// recomputeFollowUpCap bounds the follow-up chain (followUpLoop): a
	// pathological situation — rules bumped faster than the library
	// re-runs — stops with a log line instead of re-submitting forever.
	// A later explicit RecomputeAll starts a fresh chain.
	recomputeFollowUpCap = 5
	// followUpPoll is the coordinator's drain-check interval. The wait is
	// a background sleep chain (no CPU work between checks), and the
	// coordinator's own submits are what it is waiting for.
	followUpPoll = 20 * time.Millisecond
)

// followUpLoop is the bounded follow-up coordinator (see RecomputeAll's
// doc): wait for every queued/running recompute to drain, re-resolve the
// behind set, submit it again under a fresh config read, and repeat until
// nothing is behind. At most one runs at a time (startFollowUp); a kick
// that arrives while it runs is taken as one more round; the hard cap
// bounds the chain and logs clearly when it is hit. This is what makes a
// rules save that lands mid-batch actually reach the matches the running
// batch will stamp at the old version.
func (s *AnalyticsService) followUpLoop() {
	rounds := 0
	for {
		// Drain first: the members stamped at a captured (now stale)
		// version are behind, but they must finish before they can be
		// re-submitted (the per-match dedupe would skip them anyway).
		for s.rc.inFlight() > 0 {
			time.Sleep(followUpPoll)
		}
		ids, err := s.behindIDs()
		if err != nil {
			log.Printf("recompute follow-up: resolving the behind set: %v", err)
			s.rc.stopFollowUp(true)
			return
		}
		if len(ids) == 0 {
			if s.rc.stopFollowUp(false) {
				continue // a new RecomputeAll landed while this round resolved: take it
			}
			return
		}
		if rounds >= recomputeFollowUpCap {
			// The chain stops — a pathological situation must not spin for
			// ever. A later rules save (or a zone-set write or an
			// extraction) that moves the fingerprints submits a fresh chain
			// of its own, and the honest last resort for whatever is left
			// is the next launch's reconciler (reconcileBehindAtStartup).
			log.Printf("recompute follow-up: %d match(es) still behind after %d batches; stopping here — a later rules save submits a fresh chain, and the next launch's reconciliation re-runs what is left", len(ids), rounds)
			s.rc.stopFollowUp(true)
			return
		}
		rounds++
		if _, err := s.submitBehindBatch(ids); err != nil {
			log.Printf("recompute follow-up: submitting %d match(es): %v", len(ids), err)
			s.rc.stopFollowUp(true)
			return
		}
	}
}

// reconcileBehindAtStartup is the app-close case: matches left behind the
// current rules when the previous process died (a rules save or an
// extraction whose batch never drained) get their re-run at boot, OFF the
// critical path — one CountMatches query inside a fresh goroutine (its
// cost is that one query; the app pays nothing on the boot path itself),
// and only when the set is non-empty does it kick the SAME background
// batch RecomputeAll submits (per-match dedupe, the shared compute slot),
// which then arms its own bounded follow-up. This
// is the ANALYSIS re-run for behind matches — nothing computes ahead of a
// read (the read gate owns metric values; a metric marked behind by this
// batch computes on its next read).
func (s *AnalyticsService) reconcileBehindAtStartup() {
	go func() {
		n, err := s.st.CountMatches("", store.MatchListFilter{Behind: true})
		if err != nil {
			log.Printf("startup rules reconciliation: count: %v", err)
			return
		}
		if n == 0 {
			return
		}
		log.Printf("startup rules reconciliation: %d match(es) behind the current rules, re-running them in the background", n)
		if _, err := s.RecomputeAll(); err != nil {
			log.Printf("startup rules reconciliation: %v", err)
		}
	}()
}

// emitEvent sends payload on the app's event bus; a service constructed
// without an app handle (the package tests) emits nothing.
func (s *AnalyticsService) emitEvent(name string, payload any) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit(name, payload)
}

// GetEconomy returns per-round economy + buy classes. EVERYTHING
// rule-shaped in the result is a STORED read: the
// per-side classes come from round_side_classes and the round label from
// round_classifications (both written by analytics.Compute at analyze
// time under the run's config), so the rows are uniformly stale until a
// rules change moves the published fingerprints → behind → RecomputeAll — never a mix
// of new-threshold side chips against old-threshold round chips (AGENTS.md
// "Analysis-rule derived values"). The loss bonus is stored as well
// (round_loss_bonus, the LossBonus derivation's CS2 loss-count walk over
// code constants — not a config rule) and the inferred flags label it.
//
// The second result is the read's behind flag (true = those analysis rows
// are not current for this match): INFORMATIONAL for callers — this read
// never refuses — rendered only where a consuming panel exists (none does
// for this read today).
func (s *AnalyticsService) GetEconomy(matchID int64) ([]models.EconomyRow, bool, error) {
	return s.st.GetEconomy(matchID)
}

// GetRoundClasses returns stored classifications, with the read's behind
// flag (see GetEconomy): informational, never a refusal.
func (s *AnalyticsService) GetRoundClasses(matchID int64) ([]models.RoundClassification, bool, error) {
	return s.st.GetRoundClasses(matchID)
}

// GetClutches returns a match's 1vN clutches, read from the stored clutches table
// (store.ClutchRows; analytics.Clutches derived them at analyze time).
func (s *AnalyticsService) GetClutches(matchID int64) ([]ClutchRow, error) {
	rows, err := s.st.ClutchRows(matchID)
	if err != nil {
		return nil, err
	}
	out := make([]ClutchRow, len(rows))
	for i, r := range rows {
		out[i] = ClutchRow{
			ID: int64(i + 1), Round: r.Round, Size: r.Size, SteamID: r.SteamID, Name: r.Name,
			StartTick: r.StartTick, EndTick: r.EndTick, BombState: r.BombState,
			Equip: r.Equip, Won: r.Won, KillTicks: r.KillTicks, ReplayAnchor: r.ReplayAnchor,
		}
	}
	return out, nil
}

// GetKillTags returns detected kill tags; kind "" = all, with the read's
// behind flag (see GetEconomy): informational, never a refusal. This is the
// ONE read of the four that a panel consumes (CombatKillTags), so its flag
// is the one that reaches a render — the blue pending dot beside the table.
func (s *AnalyticsService) GetKillTags(matchID int64, kind string) ([]models.KillTag, bool, error) {
	return s.st.GetKillTags(matchID, kind)
}

// GetUtility returns per-grenade rows, with the read's behind flag (see
// GetEconomy): informational, never a refusal.
func (s *AnalyticsService) GetUtility(matchID int64) ([]UtilityRow, bool, error) {
	rows, behind, err := s.st.GetUtility(matchID)
	if err != nil {
		return nil, false, err
	}
	out := make([]UtilityRow, len(rows))
	for i, r := range rows {
		u := UtilityRow{
			Tick: r.Tick, ThrowTick: r.ThrowTick, Round: r.Round, Thrower: r.Thrower,
			ThrowerName: r.ThrowerName, Kind: r.Kind, Damage: r.Damage, FlashMs: r.FlashMs,
			Affected: r.Affected, Site: r.Site,
		}
		if r.ThrowX != nil {
			u.ThrowX = *r.ThrowX
		}
		if r.ThrowY != nil {
			u.ThrowY = *r.ThrowY
		}
		if r.DetX != nil {
			u.DetX = *r.DetX
		}
		if r.DetY != nil {
			u.DetY = *r.DetY
		}
		out[i] = u
	}
	return out, behind, nil
}

// GetHeatmap computes a raster for kind presence|kills|deaths|damage or
// one of the per-grenade kinds "<util>_thrown" / "<util>_det"
// (grenadeHeatmapKinds in heatmap.go; the signed kills−deaths combine is
// GetHeatmapKD). presence streams the M2 sidecar; kills use the
// attacker's position (where the killer was), deaths/damage the victim's/
// hit position; the grenade kinds plot the throw origin (grenade_throw
// pos_*) or the blast position (grenade pos_*) of ONE utility kind
// (models.UtilityWeaponKind — Molotov ≡ Incendiary). Filters are
// applied server-side:
// presence by round range via the tick↔round spans — with every frame
// inside a round's freeze window skipped (inFreezeTime — freeze time is
// not live play, so the spawns never weigh the raster) — + steam/team via
// the slot table; events by round, attacker (kills, and both grenade flavors —
// the thrower) or victim (deaths/damage) and their side in that round
// (exact freeze-end samples —
// a round without them resolves no side, so a team filter drops it) and
// the layer z band (HeatmapFilter's half-open [ZMin,ZMax) — the pack's
// own layer band, cited there). Bounds
// come from the sampled extents ± heatmapPad — 450u, the 3σ reach of the
// Gaussian splat (sigma 150u), so an edge sample paints a whole blob
// instead of a clipped half; the grid is 128×128 with per-axis cell sizes;
// presence cells are dwell seconds (1/sample-rate per frame per player),
// event cells are counts. presence emits spectra:heatmap-progress while it
// works (throttled, honest denominators — heatmapProgress).
func (s *AnalyticsService) GetHeatmap(matchID int64, kind string, f HeatmapFilter) (HeatmapGrid, error) {
	switch kind {
	case "presence", "kills", "deaths", "damage":
	default:
		if _, ok := grenadeHeatmapKinds[kind]; !ok {
			return HeatmapGrid{}, fmt.Errorf("unknown heatmap type %q", kind)
		}
	}
	if kind == "presence" {
		// The one phase with real work (sidecar read + decode + two frame
		// passes) carries the honest progress emitter; the event kinds are
		// a single indexed query plus small in-memory loops and emit
		// nothing — the frontend chip stays indeterminate for them, which
		// is truthful.
		src, err := presenceSourceFor(s.st, matchID)
		if err != nil {
			return HeatmapGrid{}, err
		}
		return presenceRaster([]presenceSource{src}, f, heatmapProgressFor(s.app), false)
	}
	// Team filters resolve sides from the extractor's exact per-round
	// freeze-end samples: a round (or player) without a stored sample
	// resolves "" there, so a team filter excludes it — sides are never
	// guessed from final sides here.
	exact, err := s.st.GetRoundPlayerSides(matchID)
	if err != nil {
		return HeatmapGrid{}, err
	}
	sideAt := func(steamID string, round int) string { return exact[round][steamID] }
	return s.heatmapEvents(matchID, kind, f, sideAt)
}

// inFreezeTime is the Go twin of THE freeze-phase predicate,
// frontend/src/lib/rounds.js freezeWindowAt / inFreezeTime (that file is
// the canonical home of the rule — this side exists only because the
// presence raster runs server-side): true while tick sits inside a
// round's FREEZE time — round start ≤ tick < freezeEndTick, half-open,
// so the freeze-end frame itself is live play — and only when the row
// carries a USABLE window (freezeEnd > start: a corrupt or legacy row may
// ship fe ≤ start; neither may ever skip a frame it
// does not actually know about, so both read as "no freeze"). The window
// is the stored round clock, rounds.start_tick → rounds.freeze_end_tick
// (read through store.GetRoundInfos; CS2.md "Competitive round clock" —
// a round splits into FREEZE TIME then ROUND TIME, no assumed duration).
// Rounds are chronological and non-overlapping, so the row whose start
// reaches tick (last one wins, tie → first — the frontend's scan) is the
// round roundAt resolved for the same tick.
func inFreezeTime(rounds []models.Round, tick int) bool {
	best := -1
	for i, r := range rounds {
		if r.StartTick > tick {
			continue
		}
		if best < 0 || r.StartTick > rounds[best].StartTick {
			best = i
		}
	}
	if best < 0 {
		return false
	}
	r := rounds[best]
	return r.FreezeEndTick > r.StartTick && tick < r.FreezeEndTick
}

// presenceSource is one match's share of a presence raster: the match id
// (its sidecar lives at <MatchesDir>/<id>), its round spans (the tick→round
// mapping and each round's freeze clock), and the exact per-round side
// lookup a team filter resolves.
type presenceSource struct {
	matchID int64
	rounds  []models.Round
	sideAt  func(steamID string, round int) string
}

// presenceSourceFor reads one match's presence inputs from the store: the
// canonical round rows (store.GetRoundInfos — every stored round is
// counted; knife/warmup rounds are discarded at ingest) projected to the
// Number/StartTick/EndTick/FreezeEndTick shape the tick→round mapping and
// inFreezeTime read, and the exact freeze-end side samples. A round or
// player without a stored sample resolves "", so a team filter excludes it.
func presenceSourceFor(st *store.Store, matchID int64) (presenceSource, error) {
	roundInfos, err := st.GetRoundInfos(matchID)
	if err != nil {
		return presenceSource{}, err
	}
	roundSpans := make([]models.Round, len(roundInfos))
	for i, r := range roundInfos {
		// FreezeEndTick rides along so presence can skip each round's
		// freeze window (the stored round clock — inFreezeTime).
		roundSpans[i] = models.Round{Number: r.Number, StartTick: r.StartTick,
			EndTick: r.EndTick, FreezeEndTick: r.FreezeEndTick}
	}
	exact, err := st.GetRoundPlayerSides(matchID)
	if err != nil {
		return presenceSource{}, err
	}
	return presenceSource{matchID: matchID, rounds: roundSpans,
		sideAt: func(steamID string, round int) string { return exact[round][steamID] }}, nil
}

// heatmapFrameRate is the rate the presence dwell is weighted by: each
// counted player-frame deposits 1/heatmapFrameRate seconds. The analysis
// sidecar stores every demo frame, one per frame the parser emits (the
// cadence the replay sidecar always had: its frames were 1:1 with demo
// frames), so the sampling ticks are the demo's frames. The value is the
// heatmap's own: it does not import the replay sidecar's constant.
const heatmapFrameRate = 64

// presenceRaster accumulates time-weighted dwell per cell over one or more
// matches into ONE shared raster (the career heatmap's single-grid rule; the
// match heatmap is the one-source case).
//
// FREEZE TIME IS NOT COUNTED: every frame whose tick falls inside its
// match's round freeze window is skipped in BOTH passes (inFreezeTime — the
// stored start→freezeEnd interval), before either the extent or the add pass
// sees it. The round control (inRoundRange) governs which rounds count, and
// steam/team go through keep. The layer z band (f.zInBand) is applied in
// BOTH passes, so the raster's bounds describe only the kept samples and no
// dropped sample deposits dwell. dt is per match (its own sample rate).
//
// skipNoSidecar: a match with no sidecar (no replay positions) contributes
// nothing when true; when false its load error stands (the match heatmap's
// "couldn't load the heatmap").
//
// progress reports spectra:heatmap-progress as ONE figure over the whole
// generate, load and raster alike. Every source owns two units (its load
// and its raster), each a fraction in [0,1], so the total is 2·len(srcs)
// units whatever the sources hold: a multi-source generate counts sources,
// never frames, and the figure only grows. A source with no sidecar
// (skipped under skipNoSidecar) completes both units at once. A raster unit
// covers the extent pass (first half), a multi-source sidecar reload (to
// three quarters) and the add pass (to the end). The stage is "load" until
// every source's load unit is complete, then "raster"; the figure does not
// restart at the stage change. done/total arrive in thousandths of a unit
// (heatmapUnitScale).
//
// skipNoSidecar: a match with no sidecar (no replay positions) contributes
// nothing when true; when false its load error stands (the match heatmap's
// "couldn't load the heatmap").
//
// Memory: a one-source raster keeps its decoded stream between the passes
// (one decode). A multi-source raster decodes one match at a time and reloads
// each sidecar for the add pass, so no more than one match's frames are held.
func presenceRaster(srcs []presenceSource, f HeatmapFilter, progress func(stage string, done, total int), skipNoSidecar bool) (HeatmapGrid, error) {
	emit := progress
	if emit == nil {
		emit = func(string, int, int) {}
	}
	single := len(srcs) == 1
	// frac[2i] is source i's load unit, frac[2i+1] its raster unit (see the
	// doc above). report emits the one whole-generate figure.
	frac := make([]float64, 2*len(srcs))
	report := func() {
		sum, loaded := 0.0, true
		for i := range srcs {
			sum += frac[2*i] + frac[2*i+1]
			if frac[2*i] < 1 {
				loaded = false
			}
		}
		stage := heatmapStageRaster
		if !loaded {
			stage = heatmapStageLoad
		}
		emit(stage, int(math.Round(sum*heatmapUnitScale)), len(frac)*heatmapUnitScale)
	}
	report()
	// Whole analysis stream, read with honest per-block progress
	// (asidecar.Open → Frames, one callback per block).
	load := func(src presenceSource, cb func(done, total int)) ([]asidecar.Frame, bool, error) {
		dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(src.matchID, 10))
		r, err := asidecar.Open(dir)
		if err == nil {
			var frames []asidecar.Frame
			if frames, err = r.Frames(math.MinInt32, math.MaxInt32, cb); err == nil {
				return frames, true, nil
			}
		}
		if skipNoSidecar && errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("couldn't load the heatmap: %w", err)
	}
	keep := func(src presenceSource, steamID string, round int) bool {
		if !f.admitsPlayer(steamID) {
			return false
		}
		return f.Team == "" || src.sideAt(steamID, round) == f.Team
	}
	inRoundRange := func(round int) bool {
		if f.RoundFrom >= 0 && round < f.RoundFrom {
			return false
		}
		if f.RoundTo >= 0 && round > f.RoundTo {
			return false
		}
		return true
	}

	// Extent pass: sampled extents (every 8th frame) for the bounds. The
	// per-frame loop feeds the raster unit's first half.
	streams := make([][]asidecar.Frame, len(srcs))
	present := make([]bool, len(srcs))
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for i, src := range srcs {
		frames, ok, err := load(src, func(done, total int) {
			if total > 0 {
				frac[2*i] = float64(done) / float64(total)
				report()
			}
		})
		if err != nil {
			return HeatmapGrid{}, err
		}
		if !ok {
			frac[2*i], frac[2*i+1] = 1, 1
			report()
			continue
		}
		frac[2*i] = 1
		present[i] = true
		if single {
			streams[i] = frames
		}
		n := float64(len(frames))
		for j, fr := range frames {
			if j&63 == 0 && n > 0 {
				frac[2*i+1] = 0.5 * float64(j) / n
				report()
			}
			if j%8 != 0 {
				continue
			}
			rn, found := store.RoundForTick(src.rounds, int(fr.Tick))
			if !found || !inRoundRange(rn) {
				continue
			}
			// Freeze frames are not live play: they set no extent (inFreezeTime
			// — the same skip the add pass applies, or the bounds would
			// describe samples the dwell pass drops).
			if inFreezeTime(src.rounds, int(fr.Tick)) {
				continue
			}
			for _, p := range asidecar.FirstSightings(fr.Players) {
				sid := strconv.FormatUint(p.SteamID, 10)
				if !keep(src, sid, rn) || !f.zInBand(float64(p.Z), true) {
					continue
				}
				minX, minY = math.Min(minX, float64(p.X)), math.Min(minY, float64(p.Y))
				maxX, maxY = math.Max(maxX, float64(p.X)), math.Max(maxY, float64(p.Y))
			}
		}
		frac[2*i+1] = 0.5
		report()
	}
	if math.IsInf(minX, 1) {
		for i := range frac {
			frac[i] = 1
		}
		report()
		return HeatmapGrid{Kind: "presence", W: heatmapGridSide, H: heatmapGridSide,
			Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}, nil
	}

	// Add pass: the shared raster (bounds → pad → cells; see heatmap.go).
	// A multi-source add pass reloads each sidecar first; the reload fills
	// the raster unit's third quarter, so the add pass runs to the end.
	g := newHeatmapRaster(minX, minY, maxX, maxY)
	samples := 0
	addBase, addWidth := 0.5, 0.5
	if !single {
		addBase, addWidth = 0.75, 0.25
	}
	for i, src := range srcs {
		if !present[i] {
			continue
		}
		frames := streams[i]
		if !single {
			reloaded, _, err := load(src, func(done, total int) {
				if total > 0 {
					frac[2*i+1] = 0.5 + 0.25*float64(done)/float64(total)
					report()
				}
			})
			if err != nil {
				return HeatmapGrid{}, err
			}
			frames = reloaded
		}
		dt := 1.0 / heatmapFrameRate
		n := float64(len(frames))
		for j, fr := range frames {
			if j&63 == 0 && n > 0 {
				frac[2*i+1] = addBase + addWidth*float64(j)/n
				report()
			}
			rn, found := store.RoundForTick(src.rounds, int(fr.Tick))
			if !found || !inRoundRange(rn) {
				continue
			}
			// Freeze frames deposit no dwell (the buy phase is not live play —
			// inFreezeTime): skipping the whole frame keeps the per-player dt
			// honest for the frames that DO count.
			if inFreezeTime(src.rounds, int(fr.Tick)) {
				continue
			}
			for _, p := range asidecar.FirstSightings(fr.Players) {
				sid := strconv.FormatUint(p.SteamID, 10)
				if !keep(src, sid, rn) || !f.zInBand(float64(p.Z), true) {
					continue
				}
				if g.add(float64(p.X), float64(p.Y), dt) {
					samples++
				}
			}
		}
		frac[2*i+1] = 1
		report()
	}
	return g.grid("presence", samples), nil
}

// heatmapEvents rasterizes kill/death/damage and per-grenade event
// positions: kills plot the ATTACKER's position (where the killer was —
// events.apos_*), deaths and damage plot the VICTIM's position (where the
// player fell / the hitpoint — events.pos_*), and the grenade kinds plot
// events.pos_* for ONE utility kind — the throw origin for "<util>_thrown"
// (grenade_throw) or the blast position for "<util>_det" (grenade), see
// grenadeHeatmapKinds. The SteamID filter applies to the attacker on
// kills, to the victim on deaths/damage, and to the THROWER on both
// grenade flavors (a team filter likewise resolves the thrower's side);
// a kill with no stored attacker
// position falls back to the victim position (world kills have no killer
// entity and a vanished pawn reads {0,0,0} — both keep apos_* NULL even in
// current imports; see extract's posPtrs — the schema keeps events.apos_*
// nullable). Grenade rows carry no attacker position and never fall back:
// a throw/blast with a NULL pos_* is skipped.
//
// The layer z band (f.zInBand) is applied to the z of the SAME position
// source the sample plots: a kill that plots the attacker's x/y is tested
// against AttackerPosZ (only when the attacker x/y were taken), a victim
// position against PosZ — never victim z with attacker x/y, which would
// band-check a sample against a floor it was not sampled on. The band is
// applied before the sample is appended, so both the sample count and the
// bounds the raster is built from describe the kept population only.
func (s *AnalyticsService) heatmapEvents(matchID int64, kind string, f HeatmapFilter, sideAt func(string, int) string) (HeatmapGrid, error) {
	eventKind, _ := eventHeatmapKind(kind)
	stream := func(visit func([]store.MatchEventRow) error) error {
		return s.st.ForEachEventsForMatches(models.EventFilter{Kind: eventKind}, []int64{matchID}, visit)
	}
	grids, err := rasterEventStream(stream, []string{kind}, f, func(_ int64, steamID string, round int) string {
		return sideAt(steamID, round)
	})
	if err != nil {
		return HeatmapGrid{}, err
	}
	return grids[0], nil
}

// eventHeatmapKind maps an event heatmap kind to the store event kind it
// reads and, for the grenade kinds, the canonical utility kind its weapon
// must normalize to ("" for kills/deaths/damage).
func eventHeatmapKind(kind string) (eventKind, utilKind string) {
	eventKind = map[string]string{"kills": models.EventKill, "deaths": models.EventKill, "damage": models.EventDamage}[kind]
	if g, ok := grenadeHeatmapKinds[kind]; ok {
		eventKind, utilKind = g.eventKind, g.utilKind
	}
	return eventKind, utilKind
}

// checkAimBound is the persistence-boundary check of one aim setting: a finite value within
// [lo, hi] (NaN fails every comparison, so it is refused too).
func checkAimBound(name, unit string, v, lo, hi float64) error {
	if !(v >= lo && v <= hi) {
		return fmt.Errorf("%s must be between %g and %g %s", name, lo, hi, unit)
	}
	return nil
}
