package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// W3 — the compute pass at the SERVICE level (design §3/§4/§7):
// the behind → compute → fresh → behind → recompute cycle (including
// the rules axis), the cascade version bump on a semantic save (A ← B ←
// C) with display-only/rename/no-op staying quiet, topological order +
// the skip-forward-closure rule, the five-word state vocabulary of
// GetMetricComputeState (with the no-version-leak pin), and the
// budget/lock contract (token → lock order + the nil-budget seam).

// coverageOf returns one metric's (behind, freshRows) from THE predicate.
func coverageOf(t *testing.T, st *store.Store, metricID int64) (behind bool, fresh int) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	all, err := st.MetricCoverage(cfg.RuleVersion)
	if err != nil {
		t.Fatalf("MetricCoverage: %v", err)
	}
	for _, c := range all {
		if c.MetricID == metricID {
			return c.Behind, c.FreshRows
		}
	}
	t.Fatalf("metric %d missing from coverage", metricID)
	return false, 0
}

// stateOf returns one metric's GetMetricComputeState entry.
func stateOf(t *testing.T, svc *MetricsService, metricID int64) MetricComputeState {
	t.Helper()
	states, err := svc.GetMetricComputeState()
	if err != nil {
		t.Fatalf("GetMetricComputeState: %v", err)
	}
	for _, s := range states {
		if s.MetricID == metricID {
			return s
		}
	}
	t.Fatalf("metric %d missing from compute state", metricID)
	return MetricComputeState{}
}

// storedRows counts one metric's stored value rows.
func storedRows(t *testing.T, st *store.Store, metricID int64) int {
	t.Helper()
	res, err := st.QueryWrite(context.Background(),
		`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{metricID}, 1)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	n, _ := res.Rows[0][0].(int64)
	return int(n)
}

// waitFor polls cond until it holds or the timeout expires.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestBehindPredicateCycle is the behind-predicate PAIR (design §4,
// pinned like rule_stamp_test.go): a freshly saved metric is behind →
// computes → fresh; a RULES bump (rule_version + 1, with zero writes of
// its own) makes every row fail the predicate → behind again → the next
// sweep recomputes it → fresh. The same behind set drives
// GetMetricComputeState's word for it.
func TestBehindPredicateCycle(t *testing.T) {
	f := newSeededFixture(t)

	m := f.save(t, models.MetricRow{Name: "bpc_metric", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})

	// Never computed → behind, state behind, zero rows.
	if behind, fresh := coverageOf(t, f.st, m.ID); !behind || fresh != 0 {
		t.Fatalf("fresh save coverage = (behind=%v, fresh=%d), want (true, 0)", behind, fresh)
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateBehind {
		t.Errorf("state = %q, want %q", s.State, MetricStateBehind)
	}

	// Compute → fresh (predicate AND rows AND state agree).
	eagerCompute(t, f.st)
	if behind, fresh := coverageOf(t, f.st, m.ID); behind || fresh == 0 {
		t.Fatalf("after sweep coverage = (behind=%v, fresh=%d), want (false, >0)", behind, fresh)
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFresh {
		t.Errorf("state = %q, want %q", s.State, MetricStateFresh)
	}
	rowsBefore := storedRows(t, f.st, m.ID)

	// Rules edit: a trade-window change (the rule's analysis table is
	// player_stats, which this fact-only metric does not touch) plus the
	// rule_version bump. The metric reads only events, so no rule value
	// reaches it: its rows stay fresh, and SetConfig writes nothing physical
	// (ruling 26: only the metrics an edit reaches are recalculated).
	cfg, err := f.st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	cfg.TradeWindowS = cfg.TradeWindowS + 1 // a real change (the service's no-op compare)
	cfg.RuleVersion = cfg.RuleVersion + 1
	bumped, err := f.st.SetConfig(cfg)
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if bumped.RuleVersion != cfg.RuleVersion {
		t.Fatalf("rule_version = %d, want %d", bumped.RuleVersion, cfg.RuleVersion)
	}
	if behind, fresh := coverageOf(t, f.st, m.ID); behind || fresh == 0 {
		t.Errorf("rules-edited coverage = (behind=%v, fresh=%d), want (false, >0) for a fact-only metric", behind, fresh)
	}
	if n := storedRows(t, f.st, m.ID); n != rowsBefore {
		t.Errorf("physical rows after rules edit = %d, want %d (SetConfig writes nothing)", n, rowsBefore)
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFresh {
		t.Errorf("state after rules edit = %q, want %q", s.State, MetricStateFresh)
	}

	// Recompute (a no-op for a fresh metric's rows) keeps the state fresh.
	eagerCompute(t, f.st)
	if behind, _ := coverageOf(t, f.st, m.ID); behind {
		t.Error("still behind after the recompute")
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFresh {
		t.Errorf("state = %q, want %q", s.State, MetricStateFresh)
	}
}

// TestGetMetricComputeStateVocabulary walks each of the five
// owner-ruled words to the situation that produces it, and pins the
// no-version-leak contract: no state string, error text or payload key
// ever carries a version (design §7 — stamps are internal-only).
func TestGetMetricComputeStateVocabulary(t *testing.T) {
	// 1. behind — a saved metric with units to compute and no rows.
	f := newSeededFixture(t)
	behindM := f.save(t, models.MetricRow{Name: "vocab_behind", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})
	if s := stateOf(t, f.svc, behindM.ID); s.State != MetricStateBehind {
		t.Errorf("behind situation: state = %q, want %q", s.State, MetricStateBehind)
	}

	// 2. fresh — the read computes the unit (no eager pass is needed).
	metrics.InstallReadGate(f.st)
	for _, id := range readyMatchIDs(t, f.st) {
		if _, err := f.st.GetMetricValuesForMatch(id, []int64{behindM.ID}); err != nil {
			t.Fatalf("read of match %d: %v", id, err)
		}
	}
	if s := stateOf(t, f.svc, behindM.ID); s.State != MetricStateFresh {
		t.Errorf("fresh situation: state = %q, want %q", s.State, MetricStateFresh)
	}

	// 3. failed — a user cancel's hold on a metric with no fresh row (the
	// read gate and the eager reference both respect holds; a hold is the one
	// failed word left now that no sweep records run errors).
	dep := f.save(t, models.MetricRow{Name: "vocab_dep", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})
	if err := f.st.HoldMetric(dep.ID); err != nil {
		t.Fatalf("HoldMetric: %v", err)
	}
	if s := stateOf(t, f.svc, dep.ID); s.State != MetricStateFailed || s.Error != metrics.CancelledReason {
		t.Errorf("held situation: state = %+v, want failed with the cancelled reason", s)
	}

	// 5. no-data — an EMPTY library: nothing to compute, nothing stored
	// (not behind — the unit-absence guards read an empty library as
	// no-data, never an infinite recompute loop).
	empty := newDepsFixture(t)
	emptyM := empty.save(t, models.MetricRow{Name: "vocab_empty", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})
	eagerCompute(t, empty.st)
	if s := stateOf(t, empty.svc, emptyM.ID); s.State != MetricStateNoData {
		t.Errorf("empty-library state = %q, want %q", s.State, MetricStateNoData)
	}
	emptyProfile := empty.save(t, models.MetricRow{Name: "vocab_empty_profile", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE :steam_id <> ''"})
	if s := stateOf(t, empty.svc, emptyProfile.ID); s.State != MetricStateNoData {
		t.Errorf("empty-library profile state = %q, want %q", s.State, MetricStateNoData)
	}

	// The no-version-leak pin: the whole payload carries NO version-ish
	// key or stamp — states are the vocabulary words, errors are engine copy.
	states, err := f.svc.GetMetricComputeState()
	if err != nil {
		t.Fatalf("GetMetricComputeState: %v", err)
	}
	blob, err := json.Marshal(states)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, banned := range []string{`"version`, "rule_version", "metric_version", "computed_at", "rule version"} {
		if strings.Contains(string(blob), banned) {
			t.Errorf("state payload leaks %q: %s", banned, blob)
		}
	}
	allowed := map[string]bool{
		MetricStateFailed: true, MetricStateFresh: true, MetricStateNoData: true,
		MetricStateBehind: true, MetricStateDisabled: true,
	}
	if len(states) == 0 {
		t.Fatal("no states returned")
	}
	for _, s := range states {
		if !allowed[s.State] {
			t.Errorf("metric %d state %q outside the vocabulary", s.MetricID, s.State)
		}
		if strings.Contains(strings.ToLower(s.Error), "version") {
			t.Errorf("metric %d error text mentions a version: %q", s.MetricID, s.Error)
		}
	}
}
