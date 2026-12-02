package main

import (
	"context"
	"fmt"
	"slices"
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
// ListRunningMetrics serve. The sweep, its scheduler and its progress events
// are gone.

// The state vocabulary (owner-ruled — state only, never a version
// number; surfaced at metric granularity by GetMetricComputeState):
//
//	failed    the user cancelled this metric's run and it has not been
//	          saved since (its hold is set), and no fresh row exists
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

// MetricComputeState is ONE metric's answer from GetMetricComputeState.
// State ∈ {failed, fresh, no-data, behind, disabled}; Error is set for
// failed only and is the failure text — never a version.
type MetricComputeState struct {
	MetricID int64  `json:"metricId"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
}

// startRun registers one running metric statement under metricID and
// returns the context it runs with (derived from parent) plus its
// release. Every registered run is reachable from CancelMetric until
// released. Nothing registers a run today (no sweep runs statements
// ahead of a read); the registry stays for the bound CancelMetric and
// ListRunningMetrics calls.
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

// CancelMetric stops every running statement of one metric — its sweep
// run and any preview of it (id 0 = an unsaved draft's preview). The
// statement is interrupted and nothing is written: a swept metric is
// marked failed with the reason "cancelled" (its old rows were already
// removed, so it reads as failed until a later run succeeds), its
// dependents are skipped this sweep, and the sweep moves on to the rest;
// a preview returns the cancellation as its error. Returns whether
// anything was running.
func (s *MetricsService) CancelMetric(id int64) bool {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	runs := s.runs[id]
	for _, cancel := range runs {
		cancel()
	}
	return len(runs) > 0
}

// GetMetricComputeState returns EVERY metric's state (the mount-time
// read design §4 asks for — deliberately uncached, like
// RecomputeStates): failed comes from a cancel hold, fresh/no-data/behind
// from the ONE behind predicate (store.MetricCoverage). Ordered like
// ListMetrics (the coverage read's canonical order). No field ever carries
// a version number.
func (s *MetricsService) GetMetricComputeState() ([]MetricComputeState, error) {
	cfg, err := s.st.GetConfig()
	if err != nil {
		return nil, err
	}
	coverage, err := s.st.MetricCoverage(cfg.RuleVersion)
	if err != nil {
		return nil, err
	}
	held, err := s.st.HeldMetricIDs()
	if err != nil {
		return nil, err
	}
	out := make([]MetricComputeState, 0, len(coverage))
	for _, c := range coverage {
		out = append(out, computeState(c.MetricID, c.Behind, c.HasFresh, held[c.MetricID], c.Enabled))
	}
	return out, nil
}

// GetMetricStates is the SCOPED state read: EVERY metric's state for ONE unit,
// where scope is "match" (id is a match id) or "player" (id is a steam id).
// A metric is behind for that unit only when that unit is behind, so another
// match or player being behind never marks it. A metric with no per-unit
// breakdown (library-wide or round units) keeps the library answer.
// GetMetricComputeState stays the library-wide word the Builder labels "any
// match behind".
func (s *MetricsService) GetMetricStates(scope, id string) ([]MetricComputeState, error) {
	cfg, err := s.st.GetConfig()
	if err != nil {
		return nil, err
	}
	coverage, err := s.st.MetricCoverage(cfg.RuleVersion)
	if err != nil {
		return nil, err
	}
	held, err := s.st.HeldMetricIDs()
	if err != nil {
		return nil, err
	}
	return s.unitMetricStates(scope, id, cfg.RuleVersion, coverage, held)
}

// MetricStateUnit names one unit for GetMetricStatesBatch: scope is "match"
// (ID is a match id) or "player" (ID is a steam id), as GetMetricStates.
type MetricStateUnit struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
}

// MetricUnitStates is one requested unit's states, in the unit's request
// position: the same rows GetMetricStates returns for that unit.
type MetricUnitStates struct {
	Scope  string               `json:"scope"`
	ID     string               `json:"id"`
	States []MetricComputeState `json:"states"`
}

// GetMetricStatesBatch is GetMetricStates for several units in ONE call:
// one entry per requested unit, in request order. The library-wide coverage
// scan (store.MetricCoverage), the config and the held set are read ONCE for
// the whole batch; each unit then derives its own states from them with the
// same per-unit answer GetMetricStates gives. Any unit that is invalid fails
// the batch, as the single read does.
func (s *MetricsService) GetMetricStatesBatch(units []MetricStateUnit) ([]MetricUnitStates, error) {
	if len(units) == 0 {
		return nil, fmt.Errorf("a metric state unit is required")
	}
	cfg, err := s.st.GetConfig()
	if err != nil {
		return nil, err
	}
	coverage, err := s.st.MetricCoverage(cfg.RuleVersion)
	if err != nil {
		return nil, err
	}
	held, err := s.st.HeldMetricIDs()
	if err != nil {
		return nil, err
	}
	out := make([]MetricUnitStates, 0, len(units))
	for _, u := range units {
		states, err := s.unitMetricStates(u.Scope, u.ID, cfg.RuleVersion, coverage, held)
		if err != nil {
			return nil, err
		}
		out = append(out, MetricUnitStates{Scope: u.Scope, ID: u.ID, States: states})
	}
	return out, nil
}

// unitMetricStates derives EVERY metric's state for ONE unit from a coverage
// scan and held set the caller already read: only the unit's own fresh
// counts are read here. The per-unit behind answer and the precedence are
// the ones GetMetricStates always used.
func (s *MetricsService) unitMetricStates(scope, id string, rule int, coverage []store.MetricCoverage, held map[int64]bool) ([]MetricComputeState, error) {
	var fresh map[int64]int
	var behindOf func(c store.MetricCoverage) bool
	var err error
	switch scope {
	case "match":
		matchID, perr := strconv.ParseInt(id, 10, 64)
		if perr != nil {
			return nil, fmt.Errorf("match id %q is not a number", id)
		}
		if fresh, err = s.st.MetricFreshForMatch(matchID, rule); err != nil {
			return nil, err
		}
		behindOf = func(c store.MetricCoverage) bool {
			if len(c.BehindMatches) > 0 {
				return slices.Contains(c.BehindMatches, matchID)
			}
			return c.Behind
		}
	case "player":
		if id == "" {
			return nil, fmt.Errorf("player id is empty")
		}
		if fresh, err = s.st.MetricFreshForPlayer(id, rule); err != nil {
			return nil, err
		}
		behindOf = func(c store.MetricCoverage) bool {
			if len(c.BehindSteams) > 0 {
				return slices.Contains(c.BehindSteams, id)
			}
			return c.Behind
		}
	default:
		return nil, fmt.Errorf("unknown metric state scope %q", scope)
	}
	out := make([]MetricComputeState, 0, len(coverage))
	for _, c := range coverage {
		out = append(out, computeState(c.MetricID, behindOf(c), fresh[c.MetricID] > 0, held[c.MetricID], c.Enabled))
	}
	return out, nil
}

// computeState is the precedence both reads share: disabled, then failed (a
// cancel hold with no fresh row), then behind, then fresh or no-data by
// whether any fresh row exists. behind and hasFresh are the read's own scope.
func computeState(metricID int64, behind, hasFresh, held, enabled bool) MetricComputeState {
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
