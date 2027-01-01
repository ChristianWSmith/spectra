package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// TestHeatmapProgressEmitter pins THE spectra:heatmap-progress emitter
// GetHeatmap's presence path shares (heatmapProgress / heatmapProgressFor /
// throttledHeatmapProgress): the wire payload shape the frontend reads,
// the throttle drop rule with its two never-throttled exemptions (closing
// determinate call, stage change), and the nil seams — a service
// constructed without an app handle has no emitter and must never panic.
// The window is injected so the test can never race the real clock (the
// mirror of TestAssetProgressEmitter in mappackservice_test.go).
func TestHeatmapProgressEmitter(t *testing.T) {
	// The wire contract: the three JSON keys the renderer parses.
	raw, err := json.Marshal(HeatmapProgressEvent{Stage: heatmapStageLoad, Done: 7, Total: 120})
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"stage", "done", "total"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("HeatmapProgressEvent JSON missing %q: %s", key, raw)
		}
	}
	if wire["stage"] != "load" {
		t.Errorf("payload = %s, want stage=load", raw)
	}

	// The drop rule, on a window far larger than the test's own runtime:
	// the FIRST call always emits (nothing seen yet), an intermediate call
	// inside the window on the SAME stage is dropped, the closing call
	// (done == total) is never throttled, and a STAGE change is never
	// throttled — the chip must switch phases immediately.
	var seen []HeatmapProgressEvent
	cb := throttledHeatmapProgress(time.Hour, func(ev HeatmapProgressEvent) { seen = append(seen, ev) })
	cb(heatmapStageLoad, 0, 3)
	cb(heatmapStageLoad, 1, 3)   // dropped: intermediate, same stage
	cb(heatmapStageLoad, 3, 3)   // closing determinate call — always
	cb(heatmapStageRaster, 0, 0) // stage change — always
	cb(heatmapStageRaster, 0, 0) // dropped: intermediate, same (indeterminate) stage
	want := []HeatmapProgressEvent{
		{Stage: heatmapStageLoad, Done: 0, Total: 3},
		{Stage: heatmapStageLoad, Done: 3, Total: 3},
		{Stage: heatmapStageRaster, Done: 0, Total: 0},
	}
	if !slices.Equal(seen, want) {
		t.Errorf("emitted %+v, want %+v", seen, want)
	}

	// An open window (0) drops nothing — the rule is the window itself,
	// not a cap on how many events a run may send.
	var all []HeatmapProgressEvent
	open := throttledHeatmapProgress(0, func(ev HeatmapProgressEvent) { all = append(all, ev) })
	for i := 0; i <= 3; i++ {
		open(heatmapStageLoad, i, 3)
	}
	if len(all) != 4 {
		t.Errorf("window=0 emitted %d calls, want 4: %+v", len(all), all)
	}

	// Nil seams: no emitter, no panic (the package's service tests build
	// AnalyticsService without an app handle).
	if got := heatmapProgress(nil); got != nil {
		t.Error("heatmapProgress(nil emit, …) = non-nil, want nil")
	}
	if got := heatmapProgressFor(nil); got != nil {
		t.Error("heatmapProgressFor(nil app, …) = non-nil, want nil (a handle-less service never emits)")
	}
}

// TestHeatmapPresenceProgressDenominators pins the presence path's progress
// figure end to end: one monotone done/total over load and raster (2 units
// per source), starting at 0, never going back, ending exactly on the total,
// with the stage moving load → raster once and the figure carried across it.
func TestHeatmapPresenceProgressDenominators(t *testing.T) {
	useTempXDG(t)
	st, id := seedHeatmapMatch(t, nil)

	// 100 frames @ tick = frame index (mirrors
	// TestHeatmapPresenceBandFilter's sidecar seeding): a single zstd
	// block, so the load phase reports 0 → 100 in two honest steps.
	dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(id, 10))
	w := asidecar.NewWriter(dir)
	for i := 0; i < 100; i++ {
		players := []extract.PositionPlayer{
			{SteamID: 100, X: 0, Y: 0, Z: 0},
			{SteamID: 200, X: 100, Y: 0, Z: 200},
		}
		if err := w.AddFrame(int32(i), players); err != nil {
			t.Fatalf("AddFrame %d: %v", i, err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close sidecar: %v", err)
	}

	// The rounds projection + side resolver GetHeatmap would build (the
	// test drives presenceRaster directly, the one-source case, so progress
	// lands in a recorder instead of an app handle).
	roundInfos, err := st.GetRoundInfos(id)
	if err != nil {
		t.Fatalf("GetRoundInfos: %v", err)
	}
	roundSpans := make([]models.Round, len(roundInfos))
	for i, r := range roundInfos {
		roundSpans[i] = models.Round{Number: r.Number, StartTick: r.StartTick, WinTick: r.WinTick}
	}
	sideAt := func(string, int) string { return "" }

	var seen []HeatmapProgressEvent
	progress := func(stage string, done, total int) {
		seen = append(seen, HeatmapProgressEvent{Stage: stage, Done: done, Total: total})
	}
	g, err := presenceRaster([]presenceSource{{matchID: id, rounds: roundSpans, sideAt: sideAt}}, HeatmapFilter{RoundFrom: -1, RoundTo: -1}, progress, false)
	if err != nil {
		t.Fatalf("presenceRaster: %v", err)
	}
	if g.Samples != 200 {
		t.Errorf("presence samples = %d, want 200 (2 players × 100 frames) — progress must not disturb the raster", g.Samples)
	}

	// One figure over load and raster: 2 units for the one source, in
	// thousandths. It starts at 0, never goes back, reaches the total exactly
	// at the end, and the stage moves load → raster only once, with the
	// figure carried across the change (no restart, no indeterminate 0/0).
	const total = 2 * heatmapUnitScale
	if len(seen) == 0 {
		t.Fatal("no progress events")
	}
	last := -1
	stageSeen := heatmapStageLoad
	for _, ev := range seen {
		if ev.Total != total {
			t.Errorf("event total = %d, want the whole generate's %d (2 units × %d)", ev.Total, total, heatmapUnitScale)
		}
		if ev.Done < last {
			t.Errorf("figure went backward: %d after %d (%+v)", ev.Done, last, seen)
		}
		last = ev.Done
		if ev.Stage == heatmapStageLoad && stageSeen == heatmapStageRaster {
			t.Errorf("stage went back to load after raster: %+v", seen)
		}
		stageSeen = ev.Stage
	}
	if seen[0].Done != 0 || seen[0].Stage != heatmapStageLoad {
		t.Errorf("first event = %+v, want load at 0", seen[0])
	}
	if end := seen[len(seen)-1]; end.Done != total || end.Stage != heatmapStageRaster {
		t.Errorf("last event = %+v, want raster at %d", end, total)
	}
	// The load unit completes before the raster stage begins.
	for _, ev := range seen {
		if ev.Stage == heatmapStageRaster {
			if ev.Done < heatmapUnitScale {
				t.Errorf("raster began at %d, before the load unit (%d) completed", ev.Done, heatmapUnitScale)
			}
			break
		}
	}
}

// TestRecomputeRunnerLifecycle pins the background-recompute state
// machine: submit returns without running anything (the compute is on a
// goroutine), a duplicate submit for an in-flight match is refused, a
// second match queues BEHIND the single compute slot (serialization —
// RebuildCareer must never interleave two Computes), states report
// running/queued while in flight and drain afterwards, and each run
// announces analysis-progress (stage analyze, indeterminate 0/0) before
// analysis-done carries the outcome — "" on success, the failure text
// otherwise.
func TestRecomputeRunnerLifecycle(t *testing.T) {
	type recEv struct {
		name    string
		payload any
	}
	var mu sync.Mutex
	var seen []recEv
	emit := func(name string, payload any) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, recEv{name, payload})
	}
	events := func() []recEv {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
	rc := &recomputeRunner{}

	started := make(chan struct{})
	release := make(chan struct{})
	ranSecond := make(chan bool, 1)

	if sub, _ := rc.submitBatch([]int64{7}, nil, emit, func(int64) error { close(started); <-release; return nil }, nil); sub != 1 {
		t.Fatal("first submit was deduped")
	}
	<-started // run 7 holds the slot and is inside compute()

	// Dedupe: a second submit for the in-flight match never starts a run.
	if sub, _ := rc.submitBatch([]int64{7}, nil, emit, func(int64) error { t.Error("duplicate run started"); return nil }, nil); sub != 0 {
		t.Error("submit accepted while match 7 is already running")
	}

	// A different match queues behind the slot: it is announced as queued at
	// once, and its compute does not start while the slot is held.
	if sub, _ := rc.submitBatch([]int64{8}, nil, emit, func(int64) error { ranSecond <- true; return errors.New("boom") }, nil); sub != 1 {
		t.Fatal("second submit was deduped")
	}
	if got := events(); len(got) != 3 || got[2].payload != (AnalysisProgressEvent{MatchID: 8, Stage: models.StageQueued}) {
		t.Fatalf("events while run 2 waits for the slot = %+v, want match 7 analyzing and match 8 queued", got)
	}

	close(release)
	waitUntil(t, "6 events (both runs done)", func() bool { return len(events()) == 6 })
	<-ranSecond // draining implies match 8's compute ran (and only once — see the deduped submit)

	got := events()
	want := []recEv{
		{name: eventAnalysisProgress, payload: AnalysisProgressEvent{MatchID: 7, Stage: models.StageQueued, Done: 0, Total: 0}},
		{name: eventAnalysisProgress, payload: AnalysisProgressEvent{MatchID: 7, Stage: models.StageAnalyze, Done: 0, Total: 0}},
		{name: eventAnalysisProgress, payload: AnalysisProgressEvent{MatchID: 8, Stage: models.StageQueued, Done: 0, Total: 0}},
		{name: eventAnalysisDone, payload: AnalysisDoneEvent{MatchID: 7, Error: ""}},
		{name: eventAnalysisProgress, payload: AnalysisProgressEvent{MatchID: 8, Stage: models.StageAnalyze, Done: 0, Total: 0}},
		{name: eventAnalysisDone, payload: AnalysisDoneEvent{MatchID: 8, Error: "boom"}},
	}
	if !slices.EqualFunc(got, want, func(a, b recEv) bool {
		return a.name == b.name && a.payload == b.payload
	}) {
		t.Errorf("events =\n%+v\nwant\n%+v", got, want)
	}
}

// queueOne queues ONE match through the batch recompute path
// (submitBehindBatch with a single id) — the service's recompute entry
// since the single-match RecomputeAnalysis was removed (owner,
// 2026-12-14). It carries every batch rule to that one id: one config
// read, the per-match stale probe, the runner's per-match dedupe, the
// deferred career rebuild and markAnalysisFailed on a data-shaped
// failure. The caller waits for the run with waitStamp / waitUntil.
func queueOne(t *testing.T, as *AnalyticsService, id int64) {
	t.Helper()
	if res, err := as.submitBehindBatch([]int64{id}); err != nil {
		t.Fatalf("submitBehindBatch(%d): %v", id, err)
	} else if res.Submitted != 1 {
		t.Fatalf("submitBehindBatch(%d) = %+v, want 1 submitted", id, res)
	}
}

// TestSubmitBehindBatchSubmitsInBackground pins the service-level
// contract: the submission returns as soon as the run is QUEUED (only the
// stale probe and the config read are synchronous), nothing is stored
// while the slot is held, a duplicate submit while it is in flight is a
// no-op, and the run stamps the match once the slot frees.
func TestSubmitBehindBatchSubmitsInBackground(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "submitsinbackground.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	id := seedReadyMatch(t, st, 1)
	stampEncounterBuildLive(t, st, id)

	// Hold the compute slot so the queued state is observable
	// deterministically (the background goroutine blocks on it). gate()
	// resolves the runner's lock on first use (shared or private).
	slot := as.rc.gate()
	slot.Lock()
	res, err := as.submitBehindBatch([]int64{id})
	if err != nil {
		slot.Unlock()
		t.Fatalf("submission: %v (only a probe or config read may fail here)", err)
	}
	if res.Submitted != 1 {
		slot.Unlock()
		t.Fatalf("submission = %+v, want 1 submitted", res)
	}
	// Duplicate submit while in flight: no error, and no second run.
	dup, err := as.submitBehindBatch([]int64{id})
	if err != nil {
		slot.Unlock()
		t.Fatalf("duplicate submission: %v", err)
	}
	if dup.Submitted != 0 {
		slot.Unlock()
		t.Fatalf("duplicate submission = %+v, want nothing submitted (match already in flight)", dup)
	}
	if stampsCurrent(t, st, id) {
		slot.Unlock()
		t.Fatal("match current while the run waits for the slot (nothing has run)")
	}
	slot.Unlock()

	// The background run stamps the match at the seeded defaults.
	waitStamp(t, st, id)
}

// servicePrices is the extracted price set these tests seed (the m_nPrice
// values read from scripts/weapons.vdata_c on 2026-12-06): the eight items
// the default loadouts are built from, so the derived thresholds are T
// 11250/19500 and CT 10500/18750 per team of five (the spawn pistol rides
// at its $200 list price — models.DefaultBuyLoadouts).
var servicePrices = map[string]int{
	"Glock-18":        200,
	"USP-S":           200,
	"Kevlar + Helmet": 1000,
	"Kevlar Vest":     650,
	"MAC-10":          1050,
	"MP9":             1250,
	"AK-47":           2700,
	"M4A1":            2900,
}

// TestSetAnalysisConfigReportsChangedOnlyOnChange pins the no-op-save
// contract: a save whose rules equal the stored ones returns the stored
// view untouched with Changed FALSE (the observable of "no write, no
// fingerprint publish" — the service's one "did anything move?" signal),
// while each single change (trade window, trade-opportunity distance, one
// loadout) returns Changed TRUE and stores the value; immediately
// re-saving those stored values reports Changed false again. Validation
// runs first, so a rejected save stores nothing. The loadout definitions
// are read back with their live-derived values as soon as prices exist,
// and the FIRST price set counts as a rule-input change (it moves the
// published fingerprints) — that is how a re-extraction's new prices
// reach stored classifications.
func TestSetAnalysisConfigReportsChangedOnlyOnChange(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	// Seeds the config row AND the default loadout definitions.
	cur, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig: %v", err)
	}
	if cur.Changed {
		t.Fatal("a read reports Changed, want false (only a save that moved something reports it)")
	}
	if len(cur.Loadouts.Force.T) != 3 || cur.Loadouts.Full.CT[2].ID != "M4A1" {
		t.Fatalf("seeded loadouts = %+v, want the four default item lists (spawn pistol first)", cur.Loadouts)
	}
	// The spawn pistols ride in the defaults (owner brief 2026-12-07): a
	// player is issued their sidearm, so both tiers of the side list it.
	if cur.Loadouts.Force.T[0].ID != "Glock-18" || cur.Loadouts.Full.CT[0].ID != "USP-S" {
		t.Errorf("seeded sidearms = %q / %q, want Glock-18 (T) and USP-S (CT)",
			cur.Loadouts.Force.T[0].ID, cur.Loadouts.Full.CT[0].ID)
	}
	if cur.PricesAvailable || cur.Values != nil {
		t.Fatalf("prices reported available with nothing extracted: %+v", cur)
	}

	// The first extracted price set lands: the view now derives every value
	// from it (never persisted).
	if err := storetest.SetEquipmentPrices(t, st, servicePrices); err != nil {
		t.Fatalf("SetEquipmentPrices: %v", err)
	}
	cur, err = as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (after prices): %v", err)
	}
	if !cur.PricesAvailable || cur.Values == nil {
		t.Fatalf("pricesAvailable=%v values=%+v, want live values", cur.PricesAvailable, cur.Values)
	}
	if v := cur.Values; v.TeamForce.T != 11250 || v.TeamForce.CT != 10500 ||
		v.TeamFull.T != 19500 || v.TeamFull.CT != 18750 {
		t.Fatalf("derived team thresholds = %+v, want T 11250/19500 and CT 10500/18750", v)
	}

	// Identical save → the stored view back, Changed false.
	saved, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &cur.Loadouts})
	if err != nil {
		t.Fatalf("identical save: %v", err)
	}
	if saved.Changed {
		t.Error("identical save reports Changed, want false (no write, nothing published)")
	}

	// One change at a time: each reports Changed and stores the value;
	// immediately re-saving those stored values reports nothing moved.
	changes := []struct {
		name string
		in   func(AnalysisConfigView) AnalysisConfigInput
	}{
		{"tradeWindowS", func(v AnalysisConfigView) AnalysisConfigInput {
			next := v.TradeWindowS + 1.5
			return AnalysisConfigInput{TradeWindowS: &next}
		}},
		{"tradeOppDistance", func(v AnalysisConfigView) AnalysisConfigInput {
			next := v.TradeOppDistance + 250
			return AnalysisConfigInput{TradeOppDistance: &next}
		}},
		{"loadouts", func(v AnalysisConfigView) AnalysisConfigInput {
			l := v.Loadouts
			l.Force.CT = append(append([]models.LoadoutItem{}, l.Force.CT...), models.LoadoutItem{ID: "Defuse Kit", Qty: 1})
			return AnalysisConfigInput{Loadouts: &l}
		}},
	}
	for _, ch := range changes {
		next, err := as.SetAnalysisConfig(ch.in(cur))
		if err != nil {
			t.Fatalf("%s change: %v", ch.name, err)
		}
		if !next.Changed {
			t.Errorf("%s change reports Changed false, want true (the values differ)", ch.name)
		}
		again, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &next.Loadouts})
		if err != nil {
			t.Fatalf("%s identical re-save: %v", ch.name, err)
		}
		if again.Changed {
			t.Errorf("%s identical re-save reports Changed, want false", ch.name)
		}
		cur = next
	}

	// Validation precedes the compare: a rejected save stores nothing.
	zero := 0.0
	if _, err := as.SetAnalysisConfig(AnalysisConfigInput{TradeWindowS: &zero}); err == nil {
		t.Fatal("invalid trade window accepted")
	}
	// The UI bounds, enforced at the service: the trade window is 1..30 s, the distance
	// is 0 or more, the blind floor is 0..5000 ms.
	for _, bad := range []float64{0.5, 30.5, 90} {
		if _, err := as.SetAnalysisConfig(AnalysisConfigInput{TradeWindowS: &bad}); err == nil {
			t.Fatalf("trade window %v accepted, want the 1..30 s bound", bad)
		}
	}
	dist := -1
	if _, err := as.SetAnalysisConfig(AnalysisConfigInput{TradeOppDistance: &dist}); err == nil {
		t.Fatal("negative trade distance accepted")
	}
	for _, bad := range []float64{-1, 5001} {
		if _, err := as.SetAnalysisConfig(AnalysisConfigInput{BlindFloorMS: &bad}); err == nil {
			t.Fatalf("blind floor %v accepted, want 0..5000 ms", bad)
		}
	}
	got, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig after a rejected save: %v", err)
	}
	if got.TradeWindowS != cur.TradeWindowS || got.TradeOppDistance != cur.TradeOppDistance ||
		!store.SameLoadouts(got.Loadouts, cur.Loadouts) {
		t.Errorf("stored rules after a rejected save = (%v, %v, %+v), want unchanged (%v, %v, %+v)",
			got.TradeWindowS, got.TradeOppDistance, got.Loadouts,
			cur.TradeWindowS, cur.TradeOppDistance, cur.Loadouts)
	}
}

// TestSetAnalysisConfigValidatesFullAgainstForcePerSide pins the
// persistence-boundary validation (owner brief 2026-12-06): full ≥ force
// is enforced per side ON THE CALCULATED MONEY, side-independently (a CT
// violation says nothing about T and vice versa), in BOTH editing
// directions (raising Force can invalidate an existing Full, and
// trimming Full can invalidate an existing Force), and a rejected save
// stores nothing.
// TestSetAnalysisConfigBoundsTheAimSettings pins the persistence-boundary bounds of the five aim
// settings (the same numbers the Analysis Primitives inputs carry): an out-of-range value is
// refused and nothing is stored; the bounds' edges are accepted.
func TestSetAnalysisConfigBoundsTheAimSettings(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	if _, err := as.GetAnalysisConfig(); err != nil {
		t.Fatalf("seed: %v", err)
	}
	f := func(v float64) *float64 { return &v }
	bad := []AnalysisConfigInput{
		{AimEngageWindowMS: f(-1)}, {AimEngageWindowMS: f(5001)},
		{AimShotConeDeg: f(91)}, {AimShotConeDeg: f(-0.5)},
		{AimTTKGraceMS: f(2001)}, {BurstGapMS: f(2001)},
		{BurstMinShots: f(0)}, {BurstMinShots: f(31)},
	}
	for _, in := range bad {
		if _, err := as.SetAnalysisConfig(in); err == nil {
			t.Errorf("save %+v accepted, want the aim bound refused", in)
		}
	}
	edges := AnalysisConfigInput{
		AimEngageWindowMS: f(5000), AimShotConeDeg: f(0), AimTTKGraceMS: f(2000),
		BurstGapMS: f(0), BurstMinShots: f(1),
	}
	if _, err := as.SetAnalysisConfig(edges); err != nil {
		t.Fatalf("edge values refused: %v", err)
	}
	got, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig: %v", err)
	}
	if got.AimEngageWindowMS != 5000 || got.AimShotConeDeg != 0 || got.AimTTKGraceMS != 2000 ||
		got.BurstGapMS != 0 || got.BurstMinShots != 1 {
		t.Errorf("stored aim settings = %+v, want the accepted edges", got)
	}
}

// TestSetAnalysisConfigBoundsTheVisibilitySettings: the visibility grid is 2..5
// points per edge, points required is at least 1, and the timeline rules (minimum
// ticks, gap ticks, maximum distance) are never negative; the edges are stored.
func TestSetAnalysisConfigBoundsTheVisibilitySettings(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	if _, err := as.GetAnalysisConfig(); err != nil {
		t.Fatalf("seed: %v", err)
	}
	i := func(v int) *int { return &v }
	bad := []AnalysisConfigInput{
		{VisGridN: i(1)}, {VisGridN: i(6)},
		{VisRequired: i(0)},
		{VisMaxDistance: i(-1)},
	}
	for _, in := range bad {
		if _, err := as.SetAnalysisConfig(in); err == nil {
			t.Errorf("save %+v accepted, want the visibility bound refused", in)
		}
	}
	edges := AnalysisConfigInput{VisGridN: i(5), VisRequired: i(3), VisMaxDistance: i(0)}
	if _, err := as.SetAnalysisConfig(edges); err != nil {
		t.Fatalf("edge values refused: %v", err)
	}
	got, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig: %v", err)
	}
	if got.VisGridN != 5 || got.VisRequired != 3 || got.VisMaxDistance != 0 {
		t.Errorf("stored visibility settings = %+v, want the accepted edges", got)
	}
}

func TestSetAnalysisConfigValidatesFullAgainstForcePerSide(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	if err := storetest.SetEquipmentPrices(t, st, servicePrices); err != nil {
		t.Fatalf("SetEquipmentPrices: %v", err)
	}
	cur, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig: %v", err)
	}

	// Direction 1: CT full worth LESS than CT force (Kevlar Vest alone,
	// $650 per player, against force $2100). T stays valid — the error
	// must name CT's full-buy threshold first and nothing about T.
	ctInvalid := models.DefaultBuyLoadouts()
	ctInvalid.Full.CT = []models.LoadoutItem{{ID: "Kevlar Vest", Qty: 1}}
	_, err = as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &ctInvalid})
	if err == nil {
		t.Fatal("CT full < CT force accepted")
	}
	if want := "CT full-buy threshold ($650)"; !strings.Contains(err.Error(), want) {
		t.Errorf("validation error %q does not name %q", err, want)
	}
	if !strings.HasPrefix(err.Error(), "the CT ") {
		t.Errorf("validation error %q must name the offending SIDE first", err)
	}

	// Direction 2: T force RAISED above the existing T full (Kevlar +
	// Helmet + AK-47 + MAC-10, $4750 per player against full $3900). CT
	// stays valid — the error must name T's force-buy threshold.
	tInvalid := models.DefaultBuyLoadouts()
	tInvalid.Force.T = []models.LoadoutItem{
		{ID: "Kevlar + Helmet", Qty: 1}, {ID: "AK-47", Qty: 1}, {ID: "MAC-10", Qty: 1},
	}
	_, err = as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &tInvalid})
	if err == nil {
		t.Fatal("T force > T full accepted")
	}
	if want := "T force-buy threshold ($4750)"; !strings.Contains(err.Error(), want) {
		t.Errorf("validation error %q does not name %q", err, want)
	}

	// Neither rejected save may have stored anything.
	after, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig: %v", err)
	}
	if after.TradeWindowS != cur.TradeWindowS || after.TradeOppDistance != cur.TradeOppDistance ||
		!store.SameLoadouts(after.Loadouts, cur.Loadouts) {
		t.Errorf("stored rules after two rejected saves = (%v, %v), want unchanged (%v, %v)",
			after.TradeWindowS, after.TradeOppDistance, cur.TradeWindowS, cur.TradeOppDistance)
	}

	// A valid save on BOTH sides lands with one bump (a real change:
	// the CT full loadout gains a Defuse Kit — still ≥ the CT force line).
	ok := models.DefaultBuyLoadouts()
	ok.Full.CT = append(append([]models.LoadoutItem{}, ok.Full.CT...), models.LoadoutItem{ID: "Defuse Kit", Qty: 1})
	saved, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &ok})
	if err != nil {
		t.Fatalf("valid save: %v", err)
	}
	if !saved.Changed {
		t.Errorf("valid save reports Changed false, want true")
	}
}

// TestTradeOppDistanceChangeRecomputesStoredCounts pins the owner ruling
// (2026-11-12 — AGENTS.md "Analysis-rule derived values"): the trade-opp
// distance changes the STORED match_trade_opps counts (analytics gates
// on it at analyze time), so saving a new radius moves the published
// fingerprints —
// the analyzed match goes behind — and the re-run rewrites the counts
// under the new radius, while the reads themselves never threshold.
// Full loop: run under the seeded 1000u default → save 200u (bump
// v1→v2, match behind) → re-run → the 500u death leaves the count.
func TestTradeOppDistanceChangeRecomputesStoredCounts(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testtradeoppdistancechangerecomputesstoredcounts.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/dist-loop.dem", SHA256: "sha-dist-loop", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 1,
			ScoreCT: 1, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "bob", Side: "t", FinalStatePresent: true},
			{SteamID: "300", Name: "carl", Side: "ct", FinalStatePresent: true},
			{SteamID: "400", Name: "dave", Side: "ct", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "alice"},
			{SteamID: "200", Side: "t", Name: "bob"},
			{SteamID: "300", Side: "ct", Name: "carl"},
			{SteamID: "400", Side: "ct", Name: "dave"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 64, WinTick: 7200, FreezeEndTick: 64},
		},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
			{Round: 1, SteamID: "300", Side: "ct"},
			{Round: 1, SteamID: "400", Side: "ct"},
		},
		Events: []models.Event{
			// carl dies with alice 150u away and dave 500u away — inside
			// the 1000u default, alice alone inside a 200u save. dave dies
			// with alice 500u away (outside a 200u save).
			{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "300",
				DetailJSON: `{"nearDist":150}`},
			{Tick: 200, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "400",
				DetailJSON: `{"nearDist":500}`},
		},
		DeathPositions: []models.DeathPosition{
			// Tick 100: carl dies at the origin; alice 150u, dave 500u.
			dtDP(100, "300", 0, false),
			dtDP(100, "100", 150, true),
			dtDP(100, "400", 500, true),
			dtDP(100, "200", 0, true),
			// Tick 200: dave dies at 500u from alice; carl is dead (no row).
			dtDP(200, "400", 500, false),
			dtDP(200, "100", 0, true),
			dtDP(200, "200", 0, true),
		},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	stampEncounterBuildLive(t, st, id)

	// The stored "trade opportunities missed" count the Combat column
	// read through GetCombatStats until W2b (the column now reads the
	// missed_trades builtin metric): one index seek over the rows
	// analytics.ComputeContextDeferCareer stores, never a threshold. RunReadOnly (the
	// read-only path; the fixture is file-backed); COALESCE so an absent row reads 0 exactly
	// like the retired reader did.
	missedRow := func(t *testing.T, sid string) int {
		t.Helper()
		res, err := st.RunReadOnly(`SELECT COALESCE(SUM(v), 0) FROM (SELECT MAX(COALESCE(mto.opps, 0) - (SELECT COUNT(*) FROM trade_kill_tags tk WHERE tk.match_id = ps.match_id AND tk.a_steam = ps.steam_id), 0) AS v FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = ? AND ps.steam_id = ?)`, []any{id, sid}, 1, 0)
		if err != nil {
			t.Fatalf("stored missed(%s): %v", sid, err)
		}
		if len(res.Rows) != 1 {
			t.Fatalf("stored missed(%s): %d rows, want 1", sid, len(res.Rows))
		}
		switch v := res.Rows[0][0].(type) {
		case int64:
			return int(v)
		case float64:
			return int(v)
		case int:
			return v
		default:
			t.Fatalf("stored missed(%s): unexpected value %T (%v)", sid, v, v)
			return 0
		}
	}
	// The library-wide trade-opportunity SUM the store's
	// CountPlayerTradeOpportunities used to serve — spelled inline here: one index seek
	// over the rows analytics.ComputeContextDeferCareer stores, never a threshold.
	// RunReadOnly (the read-only path; the fixture is file-backed).
	opps := func(t *testing.T, sid string) int {
		t.Helper()
		res, err := st.RunReadOnly(`SELECT COALESCE(SUM(opps), 0) FROM match_trade_opps WHERE steam_id = ?`, []any{sid}, 1, 0)
		if err != nil {
			t.Fatalf("stored opps(%s): %v", sid, err)
		}
		if len(res.Rows) != 1 {
			t.Fatalf("stored opps(%s): %d rows, want 1", sid, len(res.Rows))
		}
		switch v := res.Rows[0][0].(type) {
		case int64:
			return int(v)
		case float64:
			return int(v)
		case int:
			return v
		default:
			t.Fatalf("stored opps(%s): unexpected value %T (%v)", sid, v, v)
			return 0
		}
	}

	// Run under the seeded default (1000u): both deaths in range.
	queueOne(t, as, id)
	waitStamp(t, st, id)
	// missed_trades = opps − trade_kills (floored 0); no trade kills in
	// this fixture, so missed = opps: alice saw both deaths, dave saw
	// carl's (500u is inside 1000u), carl saw none (dave died after him).
	if missedRow(t, "100") != 2 || missedRow(t, "300") != 0 || missedRow(t, "400") != 1 {
		t.Fatalf("missed @1000 = alice %d / carl %d / dave %d, want 2/0/1",
			missedRow(t, "100"), missedRow(t, "300"), missedRow(t, "400"))
	}
	if n := opps(t, "100"); n != 2 {
		t.Fatalf("alice opps @1000 = %d, want 2 (both teammate deaths)", n)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match not current after the first run (seeded default rules)")
	}

	// Save a narrower radius: the published fingerprints move and the match
	// goes behind.
	dist := 200
	saved, err := as.SetAnalysisConfig(AnalysisConfigInput{TradeOppDistance: &dist})
	if err != nil {
		t.Fatalf("SetAnalysisConfig(200): %v", err)
	}
	if !saved.Changed {
		t.Fatal("distance change reports Changed false, want true")
	}
	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind): %v", err)
	}
	found := false
	for _, m := range behind {
		found = found || m.ID == id
	}
	if !found {
		t.Fatal("match not behind after the distance change")
	}

	// Re-run: the stored counts follow the new radius (the 500u death
	// drops out) and the match is current again.
	queueOne(t, as, id)
	waitStamp(t, st, id)
	// alice alone sees carl's 150u death; dave's only opportunity (carl's
	// death, 500u away) leaves the count at 200u.
	if missedRow(t, "100") != 1 || missedRow(t, "300") != 0 || missedRow(t, "400") != 0 {
		t.Errorf("missed @200 = alice %d / carl %d / dave %d, want 1/0/0",
			missedRow(t, "100"), missedRow(t, "300"), missedRow(t, "400"))
	}
	if n := opps(t, "100"); n != 1 {
		t.Errorf("alice opps @200 = %d, want 1 (only the 150u death)", n)
	}
	if !stampsCurrent(t, st, id) {
		t.Error("match not current after the re-run")
	}
	behind, err = st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind after): %v", err)
	}
	for _, m := range behind {
		if m.ID == id {
			t.Error("match still behind after the re-run")
		}
	}
}

// TestEcoThresholdChangeRecomputesStoredClasses pins the owner ruling
// (2026-11-12 — AGENTS.md "Analysis-rule derived values", the eco half of
// "all-stored"): the eco thresholds change the STORED round_classifications
// labels AND the stored per-side round_side_classes (analytics.Classify
// applies them at analyze time), so saving a new full-buy line bumps
// fingerprints — the analyzed match goes behind — and the re-run rewrites
// the stored classes under the new rules. Between the save and the re-run
// the read returns the OLD stored classes (uniformly stale, honestly so)
// — never the new thresholds: that disagreement between the Economy tab's
// side chips and the round chips is the visible bug this closes.
// Full loop: run under the seeded 20000/10000 defaults → save a 12000
// full line (bump v1→v2, match behind) → the read still says force →
// re-run → the read says full and the match is current again.
func TestEcoThresholdChangeRecomputesStoredClasses(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testecothresholdchangerecomputesstoredclasses.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	// The thresholds derive from these prices (rule-input change: the first
	// set moves the published fingerprints, before the first run below).
	if err := storetest.SetEquipmentPrices(t, st, servicePrices); err != nil {
		t.Fatalf("SetEquipmentPrices: %v", err)
	}

	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/eco-loop.dem", SHA256: "sha-eco-loop", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 2,
			ScoreCT: 2, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "bob", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "alice"},
			{SteamID: "200", Side: "t", Name: "bob"},
		},
		Rounds: []models.Round{
			// Round 1: the index-0 pistol round (equip irrelevant).
			{Number: 1, Winner: "ct", StartTick: 64, WinTick: 3600, FreezeEndTick: 96,
				EquipCT: 4000, EquipT: 3600},
			// Round 2: CT 12000 → FORCE under the default loadouts (CT
			// force 10500, CT full 18750), FULL once the CT full loadout
			// narrows to 10500; T 8000 stays eco (below T force 11250 in
			// both configs).
			{Number: 2, Winner: "ct", StartTick: 3600, WinTick: 7200, FreezeEndTick: 3632,
				EquipCT: 12000, EquipT: 8000},
		},
		RoundEconomy: []models.RoundEconomy{
			{Round: 1, Side: "ct", EquipValue: 4000, MoneySamples: 5},
			{Round: 1, Side: "t", EquipValue: 3600, MoneySamples: 5},
			{Round: 2, Side: "ct", EquipValue: 12000, MoneySamples: 5},
			{Round: 2, Side: "t", EquipValue: 8000, MoneySamples: 5},
		},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	stampEncounterBuildLive(t, st, id)

	// The four reads' staleness flags: each answers
	// behind from ITS OWN analysis tables, so the flags move with the rule
	// that touched them — never a library-wide word. want maps each read to
	// the flag the current stamps must give it. GetEconomy and GetUtility
	// are read straight from the store: their AnalyticsService bindings had
	// no frontend caller and were deleted (owner, 2026-12-14), and the
	// flag is the same store predicate either way.
	assertFlags := func(t *testing.T, want map[string]bool, when string) {
		t.Helper()
		for _, tc := range []struct {
			name string
			run  func() (bool, error)
		}{
			{"GetEconomy", func() (bool, error) { _, b, err := st.GetEconomy(id); return b, err }},
			{"GetRoundClasses", func() (bool, error) { _, b, err := as.GetRoundClasses(id); return b, err }},
			{"GetKillTags", func() (bool, error) { _, b, err := as.GetKillTags(id, ""); return b, err }},
			{"GetUtility", func() (bool, error) { _, b, err := st.GetUtility(id); return b, err }},
		} {
			got, err := tc.run()
			if err != nil {
				t.Fatalf("%s (%s): %v", tc.name, when, err)
			}
			if got != want[tc.name] {
				t.Errorf("%s behind = %v %s, want %v", tc.name, got, when, want[tc.name])
			}
		}
	}
	current := map[string]bool{"GetEconomy": false, "GetRoundClasses": false, "GetKillTags": false, "GetUtility": false}

	// round 2's stored classes + round label + pistol flag, read straight
	// from the store (store.GetEconomy is this read verbatim).
	round2 := func(t *testing.T) (ct, tCls, label string, pistol bool) {
		t.Helper()
		rows, _, err := st.GetEconomy(id)
		if err != nil {
			t.Fatalf("GetEconomy: %v", err)
		}
		for _, r := range rows {
			if r.Round == 2 {
				return r.ClassCT, r.ClassT, r.Label, r.PistolRound
			}
		}
		t.Fatal("round 2 missing from the economy view")
		return "", "", "", false
	}

	// Run under the seeded defaults (20000/10000).
	queueOne(t, as, id)
	waitStamp(t, st, id)
	if ct, tc, _, _ := round2(t); ct != "force" || tc != "eco" {
		t.Fatalf("round 2 @ default loadouts = %q/%q, want force/eco (CT 12000: 10500 ≤ x < 18750)", ct, tc)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match not current after the first run (seeded rules + the first price set)")
	}
	if rows, _, err := st.GetRoundClasses(id); err != nil || len(rows) != 2 {
		t.Fatalf("round classes = %d, %v, want 2", len(rows), err)
	}
	assertFlags(t, current, "on a current match")

	// Save a NARROWER CT full-buy loadout (USP-S + Kevlar Vest + MP9,
	// $2100 → team $10500, exactly the CT force line): CT 12000 becomes a
	// full buy. The published fingerprints move and the match goes behind.
	loadouts := models.DefaultBuyLoadouts()
	loadouts.Full.CT = []models.LoadoutItem{
		{ID: "USP-S", Qty: 1}, {ID: "Kevlar Vest", Qty: 1}, {ID: "MP9", Qty: 1},
	}
	saved, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &loadouts})
	if err != nil {
		t.Fatalf("SetAnalysisConfig(CT full): %v", err)
	}
	if !saved.Changed {
		t.Fatal("loadout change reports Changed false, want true")
	}
	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind): %v", err)
	}
	found := false
	for _, m := range behind {
		found = found || m.ID == id
	}
	if !found {
		t.Fatal("match not behind after the eco threshold change")
	}

	// The eco rule's tables moved, so the reads that carry them flag
	// behind; the kill-tag and utility tables' producers did not move, so
	// those two flags stay current (each read's OWN touched set).
	assertFlags(t, map[string]bool{
		"GetEconomy": true, "GetRoundClasses": true, "GetKillTags": false, "GetUtility": false,
	}, "after the eco rule save")

	// BEFORE the re-run the stored classes are the OLD ones — the read
	// never re-classifies, so the Economy tab cannot disagree with the
	// round chips (the bug this test pins away).
	if ct, tc, _, _ := round2(t); ct != "force" || tc != "eco" {
		t.Errorf("round 2 after save, before re-run = %q/%q, want the STORED force/eco (uniformly stale)", ct, tc)
	}

	// Re-run: the stored classes follow the new thresholds and the match
	// is current again.
	queueOne(t, as, id)
	waitStamp(t, st, id)
	if ct, tc, _, _ := round2(t); ct != "full" || tc != "eco" {
		t.Errorf("round 2 @ CT full 10500 = %q/%q, want full/eco (stored rows must follow the thresholds)", ct, tc)
	}
	if !stampsCurrent(t, st, id) {
		t.Error("match not current after the re-run")
	}
	assertFlags(t, current, "after the re-run")
	behind, err = st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind after): %v", err)
	}
	for _, m := range behind {
		if m.ID == id {
			t.Error("match still behind after the re-run")
		}
	}
}

// seedReadyMatch stores a minimal READY match (SaveExtracted sets the
// status) whose stamp stays 0 = never analyzed.
func seedReadyMatch(t *testing.T, st *store.Store, n int) int64 {
	t.Helper()
	return seedReadyMatchOnMap(t, st, n, "de_test")
}

// seedReadyMatchOnMap is seedReadyMatch with its own map name. The geometry
// probe (encbuild.Stale, and the run's build) runs per match's map, so a
// fixture that needs one match whose map has no render geometry seeds it
// here.
func seedReadyMatchOnMap(t *testing.T, st *store.Store, n int, mapName string) int64 {
	t.Helper()
	path := fmt.Sprintf("/d/bulk/%d.dem", n)
	sha := fmt.Sprintf("sha-bulk-%03d", n)
	id, err := st.CreateMatchRow(path, sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow(%d): %v", n, err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: mapName, TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1,
		},
		Voice: models.VoiceProvenance{Status: models.VoiceAbsent},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
		},
		Rounds: []models.Round{{Number: 1, Winner: "ct", StartTick: 0, WinTick: 1000}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
		},
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted(%d): %v", n, err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

// dtDP is one death_positions row at the origin-line: x units from the
// victim at tick (the victim's own row is alive = false).
func dtDP(tick int, sid string, x float64, alive bool) models.DeathPosition {
	return models.DeathPosition{
		Round: 1, Tick: tick, SteamID: sid,
		X: tradePtrF(x), Y: tradePtrF(0), Z: tradePtrF(0), Alive: alive,
	}
}

func tradePtrF(v float64) *float64 { return &v }

// waitUntil polls cond until it holds (5 s cap) — the observable is a
// stored result or an emitted event, never the runner's internals.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	// The bound only caps a hang; under -race and a loaded machine a
	// batch's computes plus career rebuild can exceed a few seconds.
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// matchCurrent is the recompute-completion signal: the behind facet's answer
// for ONE match — ready AND carrying no stamp that is stale against the
// published analysis fingerprints (store.MatchListFilter.Behind, the same
// predicate the library list counts with). A match nothing has analyzed yet
// reads false, so "still false" also means "never ran".
func matchCurrent(st *store.Store, matchID int64) (bool, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return false, err
	}
	if m.Status != models.StatusReady {
		return false, nil
	}
	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		return false, err
	}
	for _, row := range behind {
		if row.ID == matchID {
			return false, nil
		}
	}
	return true, nil
}

// waitStamp waits until matchID's derivations are all current — the
// recompute's last store write, so the match's counts are final. The live
// fingerprints are published first: a test that never saved rules has no
// published rows to compare against, and the app publishes them at startup
// and on every rule save (the match can only read current against them).
func waitStamp(t *testing.T, st *store.Store, matchID int64) {
	t.Helper()
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	waitUntil(t, fmt.Sprintf("match %d's analysis stamps to catch up", matchID), func() bool {
		cur, err := matchCurrent(st, matchID)
		return err == nil && cur
	})
}

// stampsCurrent runs the matchCurrent check and fails the test on a read
// error.
func stampsCurrent(t *testing.T, st *store.Store, matchID int64) bool {
	t.Helper()
	cur, err := matchCurrent(st, matchID)
	if err != nil {
		t.Fatalf("matchCurrent(%d): %v", matchID, err)
	}
	return cur
}

// waitFollowUpIdle waits for the follow-up coordinator to release (it
// resolves the drained behind set and stops), so a test never closes its
// store under a live coordinator.
func waitFollowUpIdle(t *testing.T, as *AnalyticsService) {
	t.Helper()
	waitUntil(t, "the follow-up coordinator to stop", func() bool {
		as.rc.mu.Lock()
		defer as.rc.mu.Unlock()
		return !as.rc.followUpRunning
	})
}

// TestRecomputeAllResolvesBehindSet pins the bulk entry: the behind set
// is resolved SERVER-SIDE (ready + a stamp-checked derivation not current
// — the queued and the already-current rows are not in it), an id already
// in flight is skipped rather than double-run, every member runs and ends
// current against the fingerprints published at submission, a second
// call therefore reports nothing behind — and a rules save that lands
// WHILE a batch runs is picked up by the bounded follow-up: the batch's
// members finish against the captured fingerprints, the follow-up
// re-resolves the behind set and re-runs them, so every match ends at the
// LIVE fingerprints without another explicit call.
func TestRecomputeAllResolvesBehindSet(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testrecomputeallresolvesbehindset.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	id1 := seedReadyMatch(t, st, 1)
	id2 := seedReadyMatch(t, st, 2)
	id3 := seedReadyMatch(t, st, 3)
	// Non-ready: cannot be re-run → never behind.
	idQueued, err := st.CreateMatchRow("/d/bulk/queued.dem", "sha-bulk-queued", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow(queued): %v", err)
	}
	// Current: stamped with the live fingerprints (stamping stale ones would
	// make this match behind and grow the set).
	idCurrent := seedReadyMatch(t, st, 4)
	if err := stampMatchLive(st, idCurrent); err != nil {
		t.Fatalf("stamp current: %v", err)
	}
	// The import stamps the encounter build; these fixtures are behind for
	// the ComputeContextDeferCareer derivations only (a stale encounter build is rebuilt
	// under the compute slot, not routed anywhere else).
	for _, id := range []int64{id1, id2, id3} {
		stampEncounterBuildLive(t, st, id)
	}

	// Phase 1: one run already in flight — the batch skips it.
	slot := as.rc.gate()
	slot.Lock()
	if res, err := as.submitBehindBatch([]int64{id1}); err != nil {
		slot.Unlock()
		t.Fatalf("queueing id1: %v", err)
	} else if res.Submitted != 1 {
		slot.Unlock()
		t.Fatalf("queueing id1 = %+v, want 1 submitted", res)
	}
	res, err := as.RecomputeAll()
	if err != nil {
		slot.Unlock()
		t.Fatalf("RecomputeAll: %v", err)
	}
	if res != (RecomputeAllResult{Submitted: 2, Skipped: 1, Total: 3}) {
		slot.Unlock()
		t.Fatalf("RecomputeAll = %+v, want {submitted:2 skipped:1 total:3} (id1 in flight → skipped; queued/current not in the set)", res)
	}
	for _, id := range []int64{id2, id3} {
		if stampsCurrent(t, st, id) {
			slot.Unlock()
			t.Fatalf("match %d current during submission (queued, not run)", id)
		}
	}
	slot.Unlock()

	for _, id := range []int64{id1, id2, id3} {
		waitStamp(t, st, id)
	}

	// Every member is current against the fingerprints published at
	// submission; the rows outside the set are untouched.
	for _, id := range []int64{id1, id2, id3} {
		if !stampsCurrent(t, st, id) {
			t.Errorf("match %d not current after the batch", id)
		}
	}
	if stampsCurrent(t, st, idQueued) {
		t.Error("queued match is current; want behind (excluded from the behind set)")
	}
	if !stampsCurrent(t, st, idCurrent) {
		t.Error("already-current match went behind; want unchanged")
	}

	// Phase 1's RecomputeAll armed the follow-up coordinator, which
	// polls the runner and re-resolves the behind set on its own. Its
	// last round must finish before phase 2 or the rules bump below:
	// otherwise it can observe the bumped rules and submit these very
	// matches first, so the phase-3 RecomputeAll reports them skipped.
	waitFollowUpIdle(t, as)

	// Phase 2: nothing is behind anymore.
	again, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll after drain: %v", err)
	}
	if again != (RecomputeAllResult{}) {
		t.Errorf("second RecomputeAll = %+v, want the empty result (everyone is current)", again)
	}

	// Phase 3: a rules save lands while a batch is in flight. The batch's
	// members finish stamped at the CAPTURED version and are therefore
	// behind the live one; the bounded follow-up must re-resolve the set
	// and re-run them so every match ends at the LIVE version — with no
	// further call from anyone.
	bumpRules := func(window float64) {
		t.Helper()
		cfg, err := st.GetConfig()
		if err != nil {
			t.Fatalf("GetConfig: %v", err)
		}
		// The trade window moves, so every derivation the matches were
		// stamped under is stale against the newly published fingerprints.
		cfg.TradeWindowS = window
		if _, _, err := setConfigFP(st, cfg, models.DefaultBuyLoadouts()); err != nil {
			t.Fatalf("SetConfig (trade window %v): %v", window, err)
		}
	}
	bumpRules(6) // the published row moves → every ready match stamped at the old window is behind
	slot = as.rc.gate()
	slot.Lock()
	res3, err := as.RecomputeAll()
	if err != nil {
		slot.Unlock()
		t.Fatalf("RecomputeAll (mid-batch save): %v", err)
	}
	if res3 != (RecomputeAllResult{Submitted: 4, Skipped: 0, Total: 4}) {
		slot.Unlock()
		t.Fatalf("RecomputeAll (mid-batch save) = %+v, want {submitted:4 skipped:0 total:4} (id1, id2, id3, idCurrent behind; idQueued not ready)", res3)
	}
	bumpRules(7) // the SECOND save lands while the batch is held in flight
	slot.Unlock()

	// Without the follow-up these would stop at the first window and
	// waitStamp would time out; the follow-up re-runs them at the second.
	for _, id := range []int64{id1, id2, id3, idCurrent} {
		waitStamp(t, st, id)
	}
	waitUntil(t, "the behind set to drain after the follow-up", func() bool {
		n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
		return err == nil && n == 0
	})
	if stampsCurrent(t, st, idQueued) {
		t.Error("queued match is current; want behind (never re-runnable)")
	}
	waitFollowUpIdle(t, as)
}

// TestStartupReconciliationRecomputesBehindMatches pins the app-close case:
// reconcileBehindAtStartup returns immediately (its count query and the
// recompute run in the goroutine — the boot path pays nothing) and the
// matches it finds behind end stamped at the live rule version through the
// same batch RecomputeAll submits, with no button pressed. A library with
// nothing behind arms nothing.
func TestStartupReconciliationRecomputesBehindMatches(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "teststartupreconciliation.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	// Nothing behind yet: the goroutine's count query finds an empty set
	// and returns without arming anything.
	as.reconcileBehindAtStartup()
	time.Sleep(50 * time.Millisecond)
	if as.rc.inFlight() != 0 {
		t.Fatalf("in-flight runs with nothing behind = %d, want 0", as.rc.inFlight())
	}

	// The startup publish (main) the live fingerprints come from.
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	// A ready match never analyzed (no stamps) is behind the seeded rules.
	id, err := st.CreateMatchRow("/d/startup-1.dem", "sha-startup-1", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	stampEncounterBuildLive(t, st, id)
	as.reconcileBehindAtStartup()
	waitStamp(t, st, id)
	waitUntil(t, "the behind set to drain after startup reconciliation", func() bool {
		n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
		return err == nil && n == 0
	})
	waitFollowUpIdle(t, as)
}

// recRecorder is the emit sink the runner tests drive: an ordered,
// mutex-guarded event log.
type recRecorder struct {
	mu   sync.Mutex
	seen []recEvent
}

type recEvent struct {
	name    string
	payload any
}

func (r *recRecorder) emit(name string, payload any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, recEvent{name: name, payload: payload})
}

func (r *recRecorder) events() []recEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

// TestRecomputeRunnerBatchLifecycle is the bulk twin of
// TestRecomputeRunnerLifecycle: a batch queues behind an in-flight run,
// each member runs EXACTLY once and serialized on the one slot, one
// progress + one done leaves per member (99's pair first — the gate
// drains before any batch run), a repeated id inside the batch is
// deduped, and career is rebuilt EXACTLY ONCE — inside the last member's
// slot hold, immediately before that member's analysis-done (the last
// event of the run).
func TestRecomputeRunnerBatchLifecycle(t *testing.T) {
	rec := &recRecorder{}
	rc := &recomputeRunner{}

	var mu sync.Mutex
	runs := map[int64]int{}
	inFlight, maxInFlight := 0, 0
	var rebuilds, rebuildIdx int

	// The gate: an in-flight run holds the slot while the batch
	// queues behind it.
	started, release := make(chan struct{}), make(chan struct{})
	if sub, _ := rc.submitBatch([]int64{99}, nil, rec.emit, func(int64) error {
		mu.Lock()
		runs[99]++
		mu.Unlock()
		close(started)
		<-release
		return nil
	}, nil); sub != 1 {
		t.Fatal("gate submit was deduped")
	}
	<-started // 99 is running, inside compute()

	submitted, skipped := rc.submitBatch([]int64{1, 2, 3, 2}, nil, rec.emit,
		func(id int64) error {
			mu.Lock()
			runs[id]++
			inFlight++
			if inFlight > maxInFlight {
				maxInFlight = inFlight
			}
			mu.Unlock()
			time.Sleep(2 * time.Millisecond) // a window overlap would show in maxInFlight
			mu.Lock()
			inFlight--
			mu.Unlock()
			return nil
		},
		func() error {
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rebuilds++
			rebuildIdx = len(rec.seen) // the index the NEXT event (the last done) lands on
			return nil
		})
	if submitted != 3 || skipped != 1 {
		t.Fatalf("submitBatch = (%d, %d), want (3, 1) — id 2 repeated inside the batch is deduped", submitted, skipped)
	}

	// Gated: 99 is inside compute and holds the slot, so the members have
	// not started. Each accepted member is already announced as queued:
	// 99 queued and analyzing, then 1, 2 and 3 queued.
	if n := len(rec.events()); n != 5 {
		t.Fatalf("%d events while gated, want 5 (99 queued+analyzing, members 1-3 queued)", n)
	}

	close(release)
	// 13 events: 99 queued, analyzing, done (3); members 1-3 queued (3, already
	// counted above, so 10 more); the one career stage (1).
	waitUntil(t, "13 events (4 runs done, career rebuilt)", func() bool { return len(rec.events()) == 13 })

	mu.Lock()
	for _, id := range []int64{1, 2, 3, 99} {
		if runs[id] != 1 {
			t.Errorf("match %d ran %d times, want exactly 1", id, runs[id])
		}
	}
	if maxInFlight != 1 {
		t.Errorf("max concurrent batch computes = %d, want 1 (the slot serializes)", maxInFlight)
	}
	mu.Unlock()

	rec.mu.Lock()
	defer rec.mu.Unlock()
	got := rec.seen
	if len(got) != 13 {
		t.Fatalf("%d events, want 13: %+v", len(got), got)
	}
	if got[0].payload != (AnalysisProgressEvent{MatchID: 99, Stage: models.StageQueued, Done: 0, Total: 0}) {
		t.Errorf("first event = %+v, want 99 queued", got[0])
	}
	doneIdx := slices.IndexFunc(got, func(ev recEvent) bool { return ev.name == eventAnalysisDone })
	if doneIdx < 0 || got[doneIdx].payload != (AnalysisDoneEvent{MatchID: 99, Error: ""}) {
		t.Errorf("first done = %+v, want 99's done (the gate drains before any batch run)", got[doneIdx])
	}
	progresses, dones := map[int64]int{}, map[int64]int{}
	for _, ev := range got {
		switch p := ev.payload.(type) {
		case AnalysisProgressEvent:
			if ev.name == eventAnalysisProgress && p.Stage == models.StageAnalyze {
				progresses[p.MatchID]++
			}
		case AnalysisDoneEvent:
			if ev.name == eventAnalysisDone && p.Error != "" {
				t.Errorf("done event carries an error: %+v", ev)
			}
			dones[p.MatchID]++
		}
	}
	for _, id := range []int64{1, 2, 3} {
		if progresses[id] != 1 || dones[id] != 1 {
			t.Errorf("member %d: %d progress / %d done, want 1/1", id, progresses[id], dones[id])
		}
	}
	if rebuilds != 1 {
		t.Errorf("career rebuilds = %d, want exactly 1 for the batch", rebuilds)
	}
	if rebuildIdx != len(got)-1 {
		t.Fatalf("rebuild landed before %d trailing events, want 0 (it must run in the last member's slot hold)", len(got)-1-rebuildIdx)
	}
	if got[rebuildIdx].name != eventAnalysisDone {
		t.Errorf("event after the rebuild = %+v, want the last member's analysis-done", got[rebuildIdx])
	}
}

// TestRecomputeRunnerBatchSkipsInFlight: an id already running when the
// batch resolves is SKIPPED — never double-run — and it does not join
// the batch, so the batch's deferred rebuild still fires exactly once for
// the members it accepted.
func TestRecomputeRunnerBatchSkipsInFlight(t *testing.T) {
	rec := &recRecorder{}
	rc := &recomputeRunner{}

	var mu sync.Mutex
	runs := map[int64]int{}
	rebuilds := 0

	started, release := make(chan struct{}), make(chan struct{})
	if sub, _ := rc.submitBatch([]int64{7}, nil, rec.emit, func(int64) error {
		mu.Lock()
		runs[7]++
		mu.Unlock()
		close(started)
		<-release
		return nil
	}, nil); sub != 1 {
		t.Fatal("gate submit was deduped")
	}
	<-started

	submitted, skipped := rc.submitBatch([]int64{7, 8}, nil, rec.emit,
		func(id int64) error {
			mu.Lock()
			runs[id]++
			mu.Unlock()
			return nil
		},
		func() error {
			mu.Lock()
			rebuilds++
			mu.Unlock()
			return nil
		})
	if submitted != 1 || skipped != 1 {
		t.Fatalf("submitBatch = (%d, %d), want (1, 1) — the in-flight id 7 is skipped", submitted, skipped)
	}

	close(release)
	// 7: queued, analyzing, done (3). 8: queued, analyzing, the career stage
	// of its batch rebuild, done (4).
	waitUntil(t, "7 events (7 and 8 done)", func() bool { return len(rec.events()) == 7 })

	mu.Lock()
	defer mu.Unlock()
	if runs[7] != 1 || runs[8] != 1 {
		t.Errorf("runs = %v, want {7:1 8:1} (no double run for the skipped id)", runs)
	}
	if rebuilds != 1 {
		t.Errorf("career rebuilds = %d, want 1 (only the accepted member's own — the in-flight run carries no rebuild)", rebuilds)
	}
}

// TestQueuedBatchAnnouncesEachMatchOnce pins the queued state of a large
// batch: while the slot is held every accepted match is announced as queued
// exactly once (no repeats), and each one ends with exactly one done, even
// when its compute fails, so no queued state outlives its run.
func TestQueuedBatchAnnouncesEachMatchOnce(t *testing.T) {
	rec := &recRecorder{}
	rc := &recomputeRunner{}
	started, release := make(chan struct{}), make(chan struct{})
	if sub, _ := rc.submitBatch([]int64{1000}, nil, rec.emit, func(int64) error { close(started); <-release; return nil }, nil); sub != 1 {
		t.Fatal("gate submit was deduped")
	}
	<-started

	const n = 50
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	submitted, skipped := rc.submitBatch(ids, nil, rec.emit,
		func(id int64) error {
			if id%2 == 0 {
				return errors.New("compute failed")
			}
			return nil
		},
		func() error { return nil })
	if submitted != n || skipped != 0 {
		t.Fatalf("submitBatch = (%d, %d), want (%d, 0)", submitted, skipped, n)
	}
	queued := map[int64]int{}
	for _, ev := range rec.events() {
		if p, ok := ev.payload.(AnalysisProgressEvent); ok && p.Stage == models.StageQueued && p.MatchID != 1000 {
			queued[p.MatchID]++
		}
	}
	if len(queued) != n {
		t.Fatalf("%d matches announced queued while gated, want %d", len(queued), n)
	}
	for id, c := range queued {
		if c != 1 {
			t.Errorf("match %d announced queued %d times, want 1", id, c)
		}
	}

	close(release)
	waitUntil(t, "every batch member done", func() bool {
		done := 0
		for _, ev := range rec.events() {
			if _, ok := ev.payload.(AnalysisDoneEvent); ok {
				done++
			}
		}
		return done == n+1
	})
	doneCount := map[int64]int{}
	failed := 0
	for _, ev := range rec.events() {
		if d, ok := ev.payload.(AnalysisDoneEvent); ok && d.MatchID != 1000 {
			doneCount[d.MatchID]++
			if d.Error != "" {
				failed++
			}
		}
	}
	for id := int64(1); id <= n; id++ {
		if doneCount[id] != 1 {
			t.Errorf("match %d has %d done events, want exactly 1", id, doneCount[id])
		}
	}
	if failed != n/2 {
		t.Errorf("%d done events carry an error, want %d (the failed computes)", failed, n/2)
	}
}

// TestSetAnalysisConfigRejectsASideRestrictedItem pins the server's purchase-side check: a loadout
// that holds an item only the other side may buy is refused with the rule named, nothing is
// stored, and a legal item on the same side still saves. The sides are the extracted ones
// (ApplyExtraction with the prices already stored moves no fingerprint).
func TestSetAnalysisConfigRejectsASideRestrictedItem(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	if err := storetest.SetEquipmentPrices(t, st, servicePrices); err != nil {
		t.Fatalf("SetEquipmentPrices: %v", err)
	}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{
		PricesSet:    true,
		Prices:       servicePrices,
		GameSettings: storetest.CompetitiveGameSettings,
		Sides:        map[string]string{"Glock-18": "t", "USP-S": "ct", "Defuse Kit": "ct"},
	}); err != nil {
		t.Fatalf("ApplyExtraction(sides): %v", err)
	}

	// The CT full loadout names a T-only item (Glock-18): refused, the CT full side named.
	bad := models.DefaultBuyLoadouts()
	bad.Full.CT = append(append([]models.LoadoutItem{}, bad.Full.CT...), models.LoadoutItem{ID: "Glock-18", Qty: 1})
	if _, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &bad}); err == nil {
		t.Fatal("a T-only item on the CT full loadout was accepted")
	} else if !strings.Contains(err.Error(), "CT full") || !strings.Contains(err.Error(), "Glock-18") {
		t.Errorf("error %q does not name the CT full loadout and Glock-18", err)
	}

	// The same side keeps its legal item: a CT-only Defuse Kit on CT full saves.
	ok := models.DefaultBuyLoadouts()
	ok.Full.CT = append(append([]models.LoadoutItem{}, ok.Full.CT...), models.LoadoutItem{ID: "Defuse Kit", Qty: 1})
	if _, err := as.SetAnalysisConfig(AnalysisConfigInput{Loadouts: &ok}); err != nil {
		t.Fatalf("legal CT-only item rejected: %v", err)
	}
}

// TestVisibilityRunWaitGivesUpAtShutdown: a visibility run queued behind a held budget token gives its wait up
// when the machinery stops. It is not computed, and the token it waited for is left to its holder.
func TestVisibilityRunWaitGivesUpAtShutdown(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "")
	rc := &recomputeRunner{}
	rc.useBudget(b)
	ran := make(chan struct{}, 1)
	rc.spawnJob(1, func(string, any) {}, func() error { ran <- struct{}{}; return nil }, nil, true)
	time.Sleep(50 * time.Millisecond) // the run is parked behind the token
	rc.stopBackground()
	select {
	case <-ran:
		t.Fatal("a visibility run computed while its budget token was still held at shutdown")
	case <-time.After(200 * time.Millisecond):
	}
	hold.Release()
}
