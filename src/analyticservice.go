package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// AnalyticsService is the M3 control plane: analysis config/rules, the
// per-match derived views (economy, classifications, KAST rounds, clutches,
// kill tags, utility, heatmaps), and saved filter presets. Heavy rows are
// computed by internal/analytics after import (worker stage "analyze") and
// read back through here.
//
// Row vocabulary: every derived view is served AS a models type
// (models.AnalysisConfig, EconomyRow, RoundClassification, PlayerRoundStat,
// Kill tag, SavedFilterRow) — their JSON tags are the
// frontend contract and the store returns them directly, so there is no
// copy loop to drift. Two twins are deliberately kept below, each for a
// shape the models type does not have.

// ClutchRow is one 1vN clutch (alive-count situation, computed in SQL).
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
	HPLeft       int    `json:"hpLeft"`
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
	// budget is the machine-wide work-token pool (internal/budget): each
	// background run takes ONE token BEFORE the compute slot (token →
	// lock order, never reversed), so a bulk recompute shares the
	// machine with imports and asset extraction instead of stacking on
	// them. Nil in package tests (the no-op every construction site
	// without wiring gets); main hands ONE shared budget in beside
	// computeLock (useBudget, before any submit).
	budget *budget.Budget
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
	TradeWindowS     float64            `json:"tradeWindowS"`
	TradeOppDistance int                `json:"tradeOppDistance"`
	RuleVersion      int                `json:"ruleVersion"`
	Loadouts         models.BuyLoadouts `json:"loadouts"`
	Values           *models.BuyValues  `json:"values"`
	PricesAvailable  bool               `json:"pricesAvailable"`
}

// AnalysisConfigInput is the SetAnalysisConfig request. Loadouts is the
// rule the save is about; the trade-rule fields are OPTIONAL (absent =
// keep the stored value), so a loadout-only save never has to restate
// them.
type AnalysisConfigInput struct {
	TradeWindowS     *float64            `json:"tradeWindowS"`
	TradeOppDistance *int                `json:"tradeOppDistance"`
	Loadouts         *models.BuyLoadouts `json:"loadouts"`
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
		TradeWindowS:     in.Config.TradeWindowS,
		TradeOppDistance: in.Config.TradeOppDistance,
		RuleVersion:      in.Config.RuleVersion,
		Loadouts:         in.Loadouts,
		PricesAvailable:  len(prices) > 0,
	}
	if values, ok := models.DeriveBuyValues(in.Loadouts, prices); ok {
		v := values
		view.Values = &v
	}
	return view, nil
}

// SetAnalysisConfig stores the rules and bumps rule_version ONLY when
// something actually changed: an identical save is a NO-OP — no store
// write, no bump, the current view returned untouched (a Save that changes
// nothing must leave every match's behind-state alone). The input's
// ruleVersion is ignored; the stored one is authoritative.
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
		TradeWindowS:     cur.TradeWindowS,
		TradeOppDistance: cur.TradeOppDistance,
		RuleVersion:      cur.RuleVersion,
	}
	if in.TradeWindowS != nil {
		next.TradeWindowS = *in.TradeWindowS
	}
	if in.TradeOppDistance != nil {
		next.TradeOppDistance = *in.TradeOppDistance
	}
	loadouts := cur.Loadouts
	if in.Loadouts != nil {
		loadouts = *in.Loadouts
	}
	if next.TradeWindowS <= 0 {
		return AnalysisConfigView{}, errors.New("trade window must be at least 1 second")
	}
	if next.TradeOppDistance < 0 {
		return AnalysisConfigView{}, errors.New("trade-opportunity distance can't be negative")
	}
	prices, err := s.st.EquipmentPrices()
	if err != nil {
		return AnalysisConfigView{}, err
	}
	if err := validateLoadoutThresholds(loadouts, prices); err != nil {
		return AnalysisConfigView{}, err
	}
	// Identical rules → return the stored view as-is: no write, no bump.
	if next.TradeWindowS == cur.TradeWindowS &&
		next.TradeOppDistance == cur.TradeOppDistance &&
		next.RuleVersion == cur.RuleVersion &&
		sameLoadouts(loadouts, cur.Loadouts) {
		return cur, nil
	}
	next.RuleVersion = cur.RuleVersion + 1 // input ruleVersion ignored — bump on CHANGE
	if _, _, err := s.st.SetConfig(next, loadouts); err != nil {
		return AnalysisConfigView{}, err
	}
	return s.analysisView()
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

// sameLoadouts reports whether two definitions hold the same items.
func sameLoadouts(a, b models.BuyLoadouts) bool {
	return sameItems(a.Force.T, b.Force.T) && sameItems(a.Force.CT, b.Force.CT) &&
		sameItems(a.Full.T, b.Full.T) && sameItems(a.Full.CT, b.Full.CT)
}

// sameItems reports whether two item lists hold the same sequence.
func sameItems(a, b []models.LoadoutItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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
	return models.EquipmentCatalog(prices), nil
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
// no-op whose events keep driving the UI) and SERIALIZED on one slot:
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
	// budget is the machine-wide work-token pool each run draws ONE
	// token from BEFORE the slot (token → lock order — every
	// compute-lock holder already owns a token, so the two can never
	// cycle). nil ⇒ unbudgeted no-op (package tests). Adopted before
	// the first submit (useBudget), beside useComputeLock.
	budget *budget.Budget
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

// useBudget points the runner at the machine-wide work-token pool
// (wired by main beside the compute lock — see AnalyticsService.budget)
// before the first run is submitted: from then on every run takes ONE
// token before its slot. Set-once under mu (mirrors useComputeLock's
// first-resolution-wins), so a later call never writes a field a
// spawned run reads. No-op when nothing is wired.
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

// careerBatch is one submitBatch's deferred career rebuild: remaining is
// how many of its members have not finished their compute yet. It is
// seeded with the ACCEPTED count before any member is spawned, and the
// member that drives it to zero runs rebuild while still holding the
// compute slot — so a bulk run rebuilds career exactly once, never
// interleaved with another run.
type careerBatch struct {
	remaining int
	rebuild   func() error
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

// spawn runs one already-queued match on a new goroutine: wait for the
// slot, flip queued → running (emitting analysis-progress), run compute,
// then flip running → gone and emit analysis-done. batch is nil for a
// single run; a batch member decrements its shared remaining count after
// its compute and the one reaching zero runs the batch's deferred career
// rebuild — still inside this run's slot hold, before its analysis-done
// leaves (so the UI's last done of the batch implies the rebuild ran).
func (r *recomputeRunner) spawn(matchID int64, emit func(name string, payload any), compute func() error, batch *careerBatch) {
	// The queued state is announced here, before the goroutine waits for a
	// token or the slot, so the match shows as queued at the click. It is
	// emitted synchronously (not from the goroutine), so a waiting run is
	// visible at once even while the slot is held.
	emit(eventAnalysisProgress, AnalysisProgressEvent{
		MatchID: matchID, Stage: models.StageQueued, Done: 0, Total: 0,
	})
	go func() {
		// Machine-wide work token BEFORE the compute slot (token →
		// lock order, never reversed — see recomputeRunner.budget). No
		// cancel signal exists for a queued run, so this is a plain
		// blocking Acquire; a run waiting for a token stays in
		// the queued map (it hasn't started). The budget
		// is read under mu (written only by set-once useBudget); nil
		// budget (package tests) = no-op.
		r.mu.Lock()
		b := r.budget
		r.mu.Unlock()
		b.Acquire()
		defer b.Release() // runs after slot.Unlock below (LIFO)
		slot := r.gate()  // one run at a time — see the serialization rationale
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
		}
		r.mu.Lock()
		delete(r.running, matchID)
		r.mu.Unlock()
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		emit(eventAnalysisDone, AnalysisDoneEvent{MatchID: matchID, Error: msg})
	}()
}

// submit queues compute on a new goroutine for matchID and returns false
// when that match is already queued or running (dedupe — no second run).
// It returns as soon as the run is queued: the goroutine first waits for
// the slot, then flips queued → running (emitting analysis-progress) and
// runs compute, then flips running → gone and emits analysis-done.
func (r *recomputeRunner) submit(matchID int64, emit func(name string, payload any), compute func() error) bool {
	if !r.markQueued(matchID) {
		return false
	}
	r.spawn(matchID, emit, compute, nil)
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
func (r *recomputeRunner) submitBatch(ids []int64, emit func(name string, payload any), compute func(id int64) error, rebuild func() error) (submitted, skipped int) {
	r.mu.Lock()
	if r.queued == nil {
		r.queued = map[int64]bool{}
	}
	if r.running == nil {
		r.running = map[int64]bool{}
	}
	accepted := make([]int64, 0, len(ids))
	for _, id := range ids {
		if r.queued[id] || r.running[id] {
			skipped++
			continue
		}
		r.queued[id] = true // also dedupes a repeated id inside ids
		accepted = append(accepted, id)
	}
	r.mu.Unlock()
	if len(accepted) == 0 {
		return 0, skipped
	}
	batch := &careerBatch{remaining: len(accepted), rebuild: rebuild}
	for _, id := range accepted {
		id := id
		r.spawn(id, emit, func() error { return compute(id) }, batch)
	}
	return len(accepted), skipped
}

// RecomputeAnalysis re-runs classification + analytics for one match under
// the current rules and refreshes career rollups — IN THE BACKGROUND: it
// returns as soon as the run is queued (only the config read is
// synchronous), and the outcome arrives as spectra:analysis-done. A match
// already queued or running is a no-op. See the background-recompute
// block above for the events and the serialization rule.
func (s *AnalyticsService) RecomputeAnalysis(matchID int64) error {
	in, err := s.st.GetAnalysisInput()
	if err != nil {
		return err
	}
	cfg := analytics.ConfigFrom(in.Config, in.Buy, 0)
	st := s.st
	s.rc.useComputeLock(s.computeLock) // share the ONE lock with the importer
	s.rc.useBudget(s.budget)           // + ONE machine work token per run (beside the lock)
	s.rc.submit(matchID, s.emitEvent, func() error {
		return analytics.Compute(st, matchID, cfg)
	})
	return nil
}

// RecomputeAllResult is RecomputeAll's answer — honest k/N for the
// "re-run everything behind" button: Submitted runs were queued, Skipped
// were already queued or running (the runner's per-match dedupe), Total
// is the behind set resolved at submission (Submitted + Skipped == Total;
// Total 0 = nothing is behind).
type RecomputeAllResult struct {
	Submitted int `json:"submitted"`
	Skipped   int `json:"skipped"`
	Total     int `json:"total"`
}

// RecomputeAll SUBMITS a background re-run of every match behind the
// current rules (store.MatchListFilter.Behind: ready AND an older
// analyzed_rule_version — 0/never counts as behind). The set is resolved
// SERVER-SIDE at submission, so the button can never act on a stale
// client list; every id goes through the same runner as
// RecomputeAnalysis — per-match dedupe, the single compute slot, and the
// per-match spectra:analysis-progress / spectra:analysis-done events the
// UI counts its N dones from (nothing about the per-match event contract
// changes).
//
// Config capture: the rules are read ONCE, before the first submit, and
// the SAME analytics.Config rides every run of the batch — so every member
// computes AND stamps one rule_version (a save-rules change mid-batch
// therefore lands on the next batch, never half of this one).
//
// Career: the members run analytics.ComputeForBatch (no per-match
// RebuildCareer) and the runner rebuilds career ONCE after the last
// member, inside the compute slot — see the background-recompute block
// above for the crash tradeoff (mid-batch death leaves player_career
// stale until the next compute/rebuild; deliberate, no recovery
// machinery). Returns the counts as soon as the runs are queued.
func (s *AnalyticsService) RecomputeAll() (RecomputeAllResult, error) {
	behind, err := s.st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		return RecomputeAllResult{}, err
	}
	ids := make([]int64, len(behind))
	for i, m := range behind {
		ids[i] = m.ID
	}
	// ONE config read for the whole batch (see the doc above).
	in, err := s.st.GetAnalysisInput()
	if err != nil {
		return RecomputeAllResult{}, err
	}
	cfg := analytics.ConfigFrom(in.Config, in.Buy, 0)
	st := s.st
	rebuild := func() error {
		return st.RebuildCareerForMatches(ids)
	}
	s.rc.useComputeLock(s.computeLock) // share the ONE lock with the importer
	s.rc.useBudget(s.budget)           // + ONE machine work token per run (beside the lock)
	submitted, skipped := s.rc.submitBatch(ids, s.emitEvent,
		func(id int64) error { return analytics.ComputeForBatch(st, id, cfg) },
		rebuild,
	)
	return RecomputeAllResult{Submitted: submitted, Skipped: skipped, Total: len(ids)}, nil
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
// rules change bumps rule_version → behind → RecomputeAll — never a mix
// of new-threshold side chips against old-threshold round chips (AGENTS.md
// "Analysis-rule derived values"). Loss bonus stays a read-time
// reconstruction (hardcoded CS2 loss-count rules — not a config rule) and
// the inferred flags label it.
func (s *AnalyticsService) GetEconomy(matchID int64) ([]models.EconomyRow, error) {
	return s.st.GetEconomy(matchID)
}

// GetRoundClasses returns stored classifications.
func (s *AnalyticsService) GetRoundClasses(matchID int64) ([]models.RoundClassification, error) {
	return s.st.GetRoundClasses(matchID)
}

// GetClutches returns a match's 1vN clutches, computed from player_ticks over
// every counted round (store.ClutchRows; no stored table).
func (s *AnalyticsService) GetClutches(matchID int64) ([]ClutchRow, error) {
	rows, err := s.st.ClutchRows(matchID)
	if err != nil {
		return nil, err
	}
	out := make([]ClutchRow, len(rows))
	for i, r := range rows {
		out[i] = ClutchRow{
			ID: int64(i + 1), Round: r.Round, Size: r.Size, SteamID: r.SteamID, Name: r.Name,
			StartTick: r.StartTick, EndTick: r.EndTick, BombState: r.BombState, HPLeft: r.HPLeft,
			Equip: r.Equip, Won: r.Won, KillTicks: r.KillTicks, ReplayAnchor: r.ReplayAnchor,
		}
	}
	return out, nil
}

// GetKillTags returns detected kill tags; kind "" = all.
func (s *AnalyticsService) GetKillTags(matchID int64, kind string) ([]models.KillTag, error) {
	return s.st.GetKillTags(matchID, kind)
}

// GetUtility returns per-grenade rows.
func (s *AnalyticsService) GetUtility(matchID int64) ([]UtilityRow, error) {
	rows, err := s.st.GetUtility(matchID)
	if err != nil {
		return nil, err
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
	return out, nil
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
	// Whole sidecar stream, decoded with honest per-block progress
	// (sidecar.LoadProgress = Open → block walk → DecodeFrames per block).
	load := func(src presenceSource, cb func(done, total int)) (sidecar.Stream, bool, error) {
		dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(src.matchID, 10))
		stream, err := sidecar.LoadProgress(dir, 0, 0, cb)
		if err != nil {
			if skipNoSidecar && errors.Is(err, sidecar.ErrNoSidecar) {
				return sidecar.Stream{}, false, nil
			}
			return sidecar.Stream{}, false, fmt.Errorf("couldn't load the heatmap: %w", err)
		}
		return stream, true, nil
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
	streams := make([]*sidecar.Stream, len(srcs))
	present := make([]bool, len(srcs))
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for i, src := range srcs {
		stream, ok, err := load(src, func(done, total int) {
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
			streams[i] = &stream
		}
		n := float64(len(stream.Frames))
		for j, fr := range stream.Frames {
			if j&63 == 0 && n > 0 {
				frac[2*i+1] = 0.5 * float64(j) / n
				report()
			}
			if j%8 != 0 {
				continue
			}
			rn, found := store.RoundForTick(src.rounds, fr.Tick)
			if !found || !inRoundRange(rn) {
				continue
			}
			// Freeze frames are not live play: they set no extent (inFreezeTime
			// — the same skip the add pass applies, or the bounds would
			// describe samples the dwell pass drops).
			if inFreezeTime(src.rounds, fr.Tick) {
				continue
			}
			for _, p := range fr.Players {
				sid := strconv.FormatUint(p.SteamID, 10)
				if !keep(src, sid, rn) || !f.zInBand(p.Z, true) {
					continue
				}
				minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
				maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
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
		stream := streams[i]
		if stream == nil {
			reloaded, _, err := load(src, func(done, total int) {
				if total > 0 {
					frac[2*i+1] = 0.5 + 0.25*float64(done)/float64(total)
					report()
				}
			})
			if err != nil {
				return HeatmapGrid{}, err
			}
			stream = &reloaded
		}
		sampleRate := stream.Meta.SampleRate
		if sampleRate <= 0 {
			sampleRate = sidecar.SampleRate
		}
		dt := 1.0 / float64(sampleRate)
		n := float64(len(stream.Frames))
		for j, fr := range stream.Frames {
			if j&63 == 0 && n > 0 {
				frac[2*i+1] = addBase + addWidth*float64(j)/n
				report()
			}
			rn, found := store.RoundForTick(src.rounds, fr.Tick)
			if !found || !inRoundRange(rn) {
				continue
			}
			// Freeze frames deposit no dwell (the buy phase is not live play —
			// inFreezeTime): skipping the whole frame keeps the per-player dt
			// honest for the frames that DO count.
			if inFreezeTime(src.rounds, fr.Tick) {
				continue
			}
			for _, p := range fr.Players {
				sid := strconv.FormatUint(p.SteamID, 10)
				if !keep(src, sid, rn) || !f.zInBand(p.Z, true) {
					continue
				}
				if g.add(p.X, p.Y, dt) {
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
	rows, err := s.st.GetEvents(models.EventFilter{MatchID: matchID, Kind: eventKind, Limit: store.DefaultEventLimit})
	if err != nil {
		return HeatmapGrid{}, err
	}
	tagged := make([]store.MatchEventRow, len(rows))
	for i, r := range rows {
		tagged[i] = store.MatchEventRow{MatchID: matchID, Row: r}
	}
	return rasterEventRows(tagged, kind, f, func(_ int64, steamID string, round int) string {
		return sideAt(steamID, round)
	}), nil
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

// rasterEventRows is the event-kind sample loop plus ONE shared raster,
// shared by the match heatmap (heatmapEvents) and the career heatmap
// (GetCareerHeatmap). rows are already read by the caller; sideAt resolves
// a party's side in the row's own match (a team filter drops a party with
// no stored side, so sides are never guessed).
func rasterEventRows(rows []store.MatchEventRow, kind string, f HeatmapFilter, sideAt func(matchID int64, steamID string, round int) string) HeatmapGrid {
	_, utilKind := eventHeatmapKind(kind)
	type sample struct{ x, y float64 }
	var samples []sample
	for _, mr := range rows {
		e := mr.Row
		if f.RoundFrom >= 0 && e.Round < f.RoundFrom {
			continue
		}
		if f.RoundTo >= 0 && e.Round > f.RoundTo {
			continue
		}
		// Grenade kinds: the weapon must normalize to this heatmap's
		// stored utility kind — through models.UtilityWeaponKind, the
		// canonical Molotov ≡ Incendiary projection (models.weapons.go),
		// never a second weapon-name table here.
		if utilKind != "" && models.UtilityWeaponKind(e.Weapon) != utilKind {
			continue
		}
		party := e.Victim // deaths/damage: victim; kills: attacker position, filter on attacker
		if kind == "kills" || utilKind != "" {
			party = e.Attacker // grenades: both flavors filter on the thrower
		}
		if !f.admitsPlayer(party) {
			continue
		}
		if f.Team != "" && sideAt(mr.MatchID, party, e.Round) != f.Team {
			continue
		}
		x, y := e.PosX, e.PosY
		z := e.PosZ
		if kind == "kills" && e.AttackerPosX != nil && e.AttackerPosY != nil {
			x, y, z = e.AttackerPosX, e.AttackerPosY, e.AttackerPosZ
		}
		if x == nil || y == nil {
			continue
		}
		var zv float64
		hasZ := z != nil
		if hasZ {
			zv = *z
		}
		if !f.zInBand(zv, hasZ) {
			continue
		}
		samples = append(samples, sample{x: *x, y: *y})
	}
	if len(samples) == 0 {
		return HeatmapGrid{Kind: kind, W: heatmapGridSide, H: heatmapGridSide,
			Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, sm := range samples {
		minX, minY = math.Min(minX, sm.x), math.Min(minY, sm.y)
		maxX, maxY = math.Max(maxX, sm.x), math.Max(maxY, sm.y)
	}
	// Shared raster (bounds → pad → cells; see heatmap.go): each event
	// counts 1, Samples stays the pre-raster sample count.
	g := newHeatmapRaster(minX, minY, maxX, maxY)
	for _, sm := range samples {
		g.add(sm.x, sm.y, 1)
	}
	return g.grid(kind, len(samples))
}

// Saved filters.
func (s *AnalyticsService) ListSavedFilters() ([]models.SavedFilterRow, error) {
	return s.st.ListSavedFilters()
}

func (s *AnalyticsService) SaveFilter(name, scope, filterJSON string) (models.SavedFilterRow, error) {
	if name == "" {
		return models.SavedFilterRow{}, errors.New("give the filter a name")
	}
	return s.st.CreateSavedFilter(name, scope, filterJSON)
}

func (s *AnalyticsService) DeleteSavedFilter(id int64) error { return s.st.DeleteSavedFilter(id) }
