package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The metric state and run machinery (LAZY-METRICS-PLAN.md). Nothing is
// computed ahead of time: a value is computed when a read asks for it (the
// read gate, internal/metrics read_gate.go), and a write only marks values
// behind. This file keeps the per-metric state the Builder reads, the
// cancel-hold words, and the run registry CancelMetric and
// ListRunningMetrics serve. The sweep and its scheduler are gone. Progress
// is the read's own: the gate reports settled/planned units per metric
// through its ProgressSink, and metricprogress.go emits them as
// spectra:metric-progress, closing each read with spectra:metric-done.

// The state vocabulary (owner-ruled — state only, never a version
// number; surfaced at metric granularity by GetMetricComputeState and per
// unit by GetMetricStatesBatch):
//
//	failed    the user cancelled this metric's run and it has not been
//	          saved since (its hold is set), and no fresh row exists —
//	          or a match-bound unit of a match whose ANALYSIS FAILED:
//	          the read gate refuses that unit until the match is
//	          reprocessed, so it says so instead of pending (its
//	          Error names which of the two)
//	fresh     the canonical predicate passes AND rows exist
//	no-data   nothing pending and nothing stored — the library has no
//	          units to compute over (an empty library), never a
//	          fabricated 0
//	behind    not computed yet, or outdated for some unit: the next read
//	          that needs it computes it
//	disabled  stored, never computed
const (
	MetricStateFailed   = "failed"
	MetricStateFresh    = "fresh"
	MetricStateNoData   = "no-data"
	MetricStateBehind   = "behind"
	MetricStateDisabled = "disabled"
)

// AnalysisFailedReason is the Error a failed word carries when the failure is
// a match's failed ANALYSIS (computeState below), not a cancelled run: the
// unit's rows will never arrive until the match is reprocessed, so the reason
// says what to do. It rides the state entry's error field like
// metrics.CancelledReason does — user-facing copy, domain wording, no
// implementation noun, tier-1 length.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
const AnalysisFailedReason = "analysis failed — reprocess this match"

// MetricComputeState is ONE metric's answer from GetMetricComputeState (and
// one entry of a unit's answer in GetMetricStatesBatch). State ∈ {failed,
// fresh, no-data, behind, disabled}; Error is set for failed only and is the
// failure text — never a version.
type MetricComputeState struct {
	MetricID int64  `json:"metricId"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
}

// startRun registers one running metric statement under metricID and
// returns the context it runs with (derived from parent) plus its
// release. Every registered run is reachable from CancelMetric until
// released. The read gate (internal/metrics) registers each statement it
// computes through this, via ReadGate.SetRunScope, so the release is
// deferred around the statement itself.
func (s *MetricsService) startRun(parent context.Context, metricID int64) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	s.runsMu.Lock()
	if s.runs == nil {
		s.runs = map[int64]map[uint64]context.CancelFunc{}
	}
	s.runSeq++
	token := s.runSeq
	if s.runs[metricID] == nil {
		s.runs[metricID] = map[uint64]context.CancelFunc{}
	}
	s.runs[metricID][token] = cancel
	s.runsMu.Unlock()
	return ctx, func() {
		s.runsMu.Lock()
		delete(s.runs[metricID], token)
		if len(s.runs[metricID]) == 0 {
			delete(s.runs, metricID)
		}
		s.runsMu.Unlock()
		cancel()
	}
}

// RunningMetric is one saved metric with a statement running right now
// (a sweep's or a preview's) — the Builder's running-metrics popup row.
// Name is the metric's display title (its name when it has none); a
// draft preview (id 0) has no row here, it has nothing to cancel by id.
type RunningMetric struct {
	MetricID int64  `json:"metricId"`
	Name     string `json:"name"`
}

// ListRunningMetrics returns every saved metric that has a statement
// running right now, by id. A metric deleted while running drops out.
func (s *MetricsService) ListRunningMetrics() ([]RunningMetric, error) {
	s.runsMu.Lock()
	ids := make([]int64, 0, len(s.runs))
	for id := range s.runs {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	s.runsMu.Unlock()
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]RunningMetric, 0, len(ids))
	for _, id := range ids {
		m, err := s.st.GetMetric(id)
		if err != nil {
			continue
		}
		name := m.Title
		if name == "" {
			name = m.Name
		}
		out = append(out, RunningMetric{MetricID: id, Name: name})
	}
	return out, nil
}

// CancelMetric stops every running statement of one saved metric (id > 0).
// The cancel hold is set BEFORE the statements are interrupted, so the
// metric reads as failed with the reason "cancelled" from the moment its
// run returns: its statement writes nothing, and it stays held (not
// computed by reads or by its dependents) until a later save clears the
// hold. A draft (id 0) has no stored state to hold; its runs are only
// interrupted. Returns whether anything was running. Nothing is held when
// nothing was running, and a failed hold cancels nothing and returns the
// error.
func (s *MetricsService) CancelMetric(id int64) (bool, error) {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	runs := s.runs[id]
	if len(runs) == 0 {
		return false, nil
	}
	if id > 0 {
		if err := s.st.HoldMetric(id); err != nil {
			return false, err
		}
	}
	for _, cancel := range runs {
		cancel()
	}
	return true, nil
}

// CancelAllRuns interrupts every metric statement running right now —
// the quit gate's producer stop: the read gate registers each statement
// with the run registry, so cancelling here cancels the statements'
// contexts and the shutdown flush never races a compute. Unlike
// CancelMetric it sets no cancel hold: a shutdown interrupt is not the
// user cancelling a metric, so nothing is marked failed — the next
// launch simply reads those values as behind. Idempotent: a second call
// finds the registry empty (or cancels what a later read registered,
// which is harmless).
func (s *MetricsService) CancelAllRuns() {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	for _, runs := range s.runs {
		for _, cancel := range runs {
			cancel()
		}
	}
}

// anyRunsRunning reports whether any metric statement is running right
// now — the quit gate's busy predicate half for the run registry: its
// stop waits for nothing (it interrupts), so the fast path only needs to
// know a compute is live before it seals.
func (s *MetricsService) anyRunsRunning() bool {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	return len(s.runs) > 0
}

// GetMetricComputeState returns EVERY metric's state (the mount-time
// read design §4 asks for — deliberately uncached, like
// RecomputeStates): failed comes from a cancel hold, fresh/no-data/behind
// from the ONE behind predicate (store.MetricCoverage). Ordered like
// ListMetrics (the coverage read's canonical order). No field ever carries
// a version number.
func (s *MetricsService) GetMetricComputeState() ([]MetricComputeState, error) {
	coverage, err := s.st.MetricCoverage()
	if err != nil {
		return nil, err
	}
	held, err := s.st.HeldMetricIDs()
	if err != nil {
		return nil, err
	}
	out := make([]MetricComputeState, 0, len(coverage))
	for _, c := range coverage {
		// The library-wide word names no match, so a failed match's refusal
		// never reaches it: AnalysisFailed is a per-unit answer only.
		out = append(out, computeState(c.MetricID, c.Behind, c.HasFresh, held[c.MetricID], c.Enabled, false))
	}
	return out, nil
}

// MetricStateUnit names one unit for GetMetricStatesBatch: scope is "match"
// (ID is a match id), "player" (ID is a steam id) or "map" (ID is an official
// map name), as the single-unit read.
type MetricStateUnit struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
}

// MetricUnitStates is one requested unit's states, in the unit's request
// position: the same rows the single-unit state read returns for that unit.
type MetricUnitStates struct {
	Scope  string               `json:"scope"`
	ID     string               `json:"id"`
	States []MetricComputeState `json:"states"`
}

// GetMetricStatesBatch is the single-unit state read for several units in ONE call:
// one entry per requested unit, in request order. The config, the metric list
// with its classification and library-wide answers (store.LoadUnitCoverage),
// and the held set are read ONCE for the whole batch; each unit then runs only
// its own per-unit probes. Any unit that is invalid fails the batch, as the
// single read does.
func (s *MetricsService) GetMetricStatesBatch(units []MetricStateUnit) ([]MetricUnitStates, error) {
	if len(units) == 0 {
		return nil, fmt.Errorf("a metric state unit is required")
	}
	view, err := s.st.LoadUnitCoverage()
	if err != nil {
		return nil, err
	}
	held, err := s.st.HeldMetricIDs()
	if err != nil {
		return nil, err
	}
	out := make([]MetricUnitStates, 0, len(units))
	for _, u := range units {
		states, err := s.unitMetricStates(u.Scope, u.ID, view, held)
		if err != nil {
			return nil, err
		}
		out = append(out, MetricUnitStates{Scope: u.Scope, ID: u.ID, States: states})
	}
	return out, nil
}

// unitMetricStates derives EVERY metric's state for ONE unit from the unit
// coverage view and held set the caller already loaded: the unit's own
// behind answers (view.ForMatch / ForSteam) and its own fresh counts are the
// only per-unit reads. The precedence is computeState's.
func (s *MetricsService) unitMetricStates(scope, id string, view *store.UnitCoverageView, held map[int64]bool) ([]MetricComputeState, error) {
	var fresh map[int64]int
	var cover []store.UnitCoverage
	var err error
	switch scope {
	case "match":
		matchID, perr := strconv.ParseInt(id, 10, 64)
		if perr != nil {
			return nil, fmt.Errorf("match id %q is not a number", id)
		}
		if cover, err = view.ForMatch(matchID); err != nil {
			return nil, err
		}
		if fresh, err = s.st.MetricFreshForMatch(matchID); err != nil {
			return nil, err
		}
	case "player":
		if id == "" {
			return nil, fmt.Errorf("player id is empty")
		}
		if cover, err = view.ForSteam(id); err != nil {
			return nil, err
		}
		if fresh, err = s.st.MetricFreshForPlayer(id); err != nil {
			return nil, err
		}
	case "map":
		if id == "" {
			return nil, fmt.Errorf("map name is empty")
		}
		if cover, err = view.ForMap(id); err != nil {
			return nil, err
		}
		if fresh, err = s.st.MetricFreshForMap(id); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown metric state scope %q", scope)
	}
	out := make([]MetricComputeState, 0, len(cover))
	for _, c := range cover {
		out = append(out, computeState(c.MetricID, c.Behind, fresh[c.MetricID] > 0, held[c.MetricID], c.Enabled, c.AnalysisFailed))
	}
	return out, nil
}

// computeState is the precedence both reads share: disabled, then failed (a
// cancel hold with no fresh row, or a failed match's refused unit), then
// behind, then fresh or no-data by whether any fresh row exists. behind,
// hasFresh and analysisFailed are the read's own scope: analysisFailed is the
// unit's own match verdict (store.UnitCoverage.AnalysisFailed), never another
// unit's.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func computeState(metricID int64, behind, hasFresh, held, enabled, analysisFailed bool) MetricComputeState {
	state := MetricComputeState{MetricID: metricID}
	switch {
	case !enabled:
		// Disabled: stored, never computed, so there is no state to wait on.
		state.State = MetricStateDisabled
	case held && !hasFresh:
		// The user cancelled this metric's run and it has not been
		// saved since (the hold survives a restart).
		state.State = MetricStateFailed
		state.Error = metrics.CancelledReason
	case analysisFailed && !hasFresh:
		// This unit is keyed to a match whose analysis FAILED: the read
		// gate's refusal of it (store.AnalysisPending) never clears on its
		// own, so the pending word would promise a compute that will not
		// come — the owner ruling says it reports failed with the reason
		// instead. The refusal itself is unchanged; only its word moved.
		state.State = MetricStateFailed
		state.Error = AnalysisFailedReason
	case behind:
		state.State = MetricStateBehind
	case !hasFresh:
		// Not behind and nothing stored: nothing to compute (empty library)
		// — an honest "no data", never a 0.
		state.State = MetricStateNoData
	default:
		state.State = MetricStateFresh
	}
	return state
}
