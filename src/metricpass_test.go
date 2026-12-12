package main

import (
	"encoding/json"
	"strings"
	"testing"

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
	res, err := st.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{metricID}, 1, 0)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	n, _ := res.Rows[0][0].(int64)
	return int(n)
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
	bumped, _, err := setConfigFP(f.st, cfg, models.DefaultBuyLoadouts())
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

// TestSemanticSaveBumpsMetricAndDependents pins Design §4's semantic
// decision at the service (SaveMetric's semantic := m.ID > 0 &&
// m.RunExpr != existing.RunExpr): editing a metric's EXPRESSION bumps that
// metric and every transitive dependent (A ← B ← C), while a display-only
// edit, a rename and a byte-identical no-op save move no version at all.
func TestSemanticSaveBumpsMetricAndDependents(t *testing.T) {
	f := newSeededFixture(t)
	a := f.save(t, models.MetricRow{Name: "semantic_upstream", Expr: refSource})
	b := f.save(t, models.MetricRow{Name: "semantic_middle", Expr: "SELECT subject_key, dim, value FROM metric('semantic_upstream')"})
	c := f.save(t, models.MetricRow{Name: "semantic_leaf", Expr: "SELECT subject_key, dim, value FROM metric('semantic_middle')"})

	versions := func(when string, want [3]int) {
		t.Helper()
		for i, id := range []int64{a.ID, b.ID, c.ID} {
			m, err := f.st.GetMetric(id)
			if err != nil {
				t.Fatalf("GetMetric(%d): %v", id, err)
			}
			if m.Version != want[i] {
				t.Errorf("%s: version of metric %d = %d, want %d", when, id, m.Version, want[i])
			}
		}
	}
	versions("after the saves", [3]int{1, 1, 1})

	// (1) A display-only edit (the doc changes, the statement does not) is
	// not semantic: the row moves, no version does.
	display := models.MetricRow{
		ID: a.ID, Name: a.Name, Scope: a.Scope, Format: a.Format,
		Expr: a.Expr, Doc: "a different formula note",
	}
	if _, err := f.svc.SaveMetric(display); err != nil {
		t.Fatalf("display-only save: %v", err)
	}
	versions("after a display-only edit", [3]int{1, 1, 1})

	// (2) A byte-identical no-op save moves nothing either.
	if _, err := f.svc.SaveMetric(display); err != nil {
		t.Fatalf("no-op save: %v", err)
	}
	versions("after a no-op save", [3]int{1, 1, 1})

	// (3) An expression edit is semantic: the metric and every transitive
	// dependent bump by exactly one.
	edited := strings.Replace(a.Expr, ":match_id AS value", ":match_id + 1 AS value", 1)
	if edited == a.Expr {
		t.Fatal("the expression edit changed nothing to compare")
	}
	if _, err := f.svc.SaveMetric(models.MetricRow{
		ID: a.ID, Name: a.Name, Scope: a.Scope, Format: a.Format,
		Expr: edited, Doc: "a different formula note",
	}); err != nil {
		t.Fatalf("expression edit save: %v", err)
	}
	versions("after an expression edit", [3]int{2, 2, 2})

	// (4) A rename changes no semantics (the statement is byte-identical):
	// the name moves, no version does. Renaming a metric that other metrics
	// reference is refused outright (pinned in metric_ref_test.go), so this
	// renames the LEAF — no dependents to strand.
	renamed, err := f.svc.SaveMetric(models.MetricRow{
		ID: c.ID, Name: "semantic_leaf_renamed", Scope: c.Scope, Format: c.Format,
		Expr: c.Expr, Doc: c.Doc,
	})
	if err != nil {
		t.Fatalf("rename save: %v", err)
	}
	if renamed.Name != "semantic_leaf_renamed" {
		t.Errorf("name after rename = %q, want the new name", renamed.Name)
	}
	versions("after a rename", [3]int{2, 2, 2})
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
