package metrics

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// lazyDoubleExpr reads match_kills for the bound match and doubles each value.
const lazyDoubleExpr = "SELECT k.subject_key AS subject_key, k.dim AS dim, k.value * 2 AS value" +
	" FROM metric('match_kills') k WHERE k.match_id = :match_id"

// lazyDependentMetric saves a user metric with the given statement and
// dependency edges (the names it reads through metric()).
func lazyDependentMetric(t *testing.T, st *store.Store, name, expr string, deps []string) int64 {
	t.Helper()
	m, err := st.SaveMetricWithDeps(models.MetricRow{Name: name, Title: name, Expr: expr, Origin: "user"}, nil, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	if _, err := st.SaveMetricWithDeps(m, deps, nil, false); err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m.ID
}

// lazyUnitKeys renders a read's rows as sorted keys without the metric id,
// so rows from two stores compare.
func lazyUnitKeys(rows []models.MetricValue) []string {
	ks := lazyRowKeys(rows)
	for i, k := range ks {
		ks[i] = k[strings.Index(k, "|")+1:]
	}
	sort.Strings(ks)
	return ks
}

// lazyRunLog records the order and scope of each RunRaw call the gate makes.
type lazyRunLog struct {
	ids    []int64
	scopes []store.RawScope
}

// recordRuns wraps the gate's compute so a test can see which metric and unit
// each call computed, in order.
func recordRuns(g *ReadGate) *lazyRunLog {
	log := &lazyRunLog{}
	inner := g.run
	g.run = func(ctx context.Context, st *store.Store, id int64, v, r int, expr string, sc store.RawScope) error {
		log.ids = append(log.ids, id)
		log.scopes = append(log.scopes, sc)
		return inner(ctx, st, id, v, r, expr, sc)
	}
	return log
}

// TestLazyDependentComputesUpstreamFirst: the first read of a dependent over
// a missing upstream unit computes the upstream unit, then the dependent, and
// the dependent's rows equal what the sweep stores for the same unit.
func TestLazyDependentComputesUpstreamFirst(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	log := recordRuns(g)
	m1 := lazyMatch(t, st)
	kills := lazyMetricID(t, st, "match_kills")
	dep := lazyDependentMetric(t, st, "lazy_dep_double", lazyDoubleExpr, []string{"match_kills"})

	got, err := st.GetMetricValuesForMatch(m1, []int64{dep})
	if err != nil {
		t.Fatalf("dependent read: %v", err)
	}
	if len(got) == 0 {
		t.Fatalf("dependent read served no rows")
	}
	if len(log.ids) != 2 || log.ids[0] != kills || log.ids[1] != dep {
		t.Fatalf("compute order = %v, want [match_kills(%d), dependent(%d)]", log.ids, kills, dep)
	}

	swept := seededStore(t)
	sweptDep := lazyDependentMetric(t, swept, "lazy_dep_double", lazyDoubleExpr, []string{"match_kills"})
	if err := eagerAll(context.Background(), swept); err != nil {
		t.Fatalf("eagerAll: %v", err)
	}
	want, err := swept.GetMetricValuesForMatch(m1, []int64{sweptDep})
	if err != nil {
		t.Fatalf("swept read: %v", err)
	}
	if len(want) == 0 {
		t.Fatalf("the sweep stored no rows for the dependent on match %d", m1)
	}
	if g, w := lazyUnitKeys(got), lazyUnitKeys(want); strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Errorf("dependent rows != sweep rows\nlazy:  %v\nsweep: %v", g, w)
	}
}

// TestLazyDependentNoNullFromMissingUpstream: a dependent read before its
// upstream is computed stores no NULL value and no run record that was
// computed from a missing upstream. Its stored rows equal the sweep's rows.
func TestLazyDependentNoNullFromMissingUpstream(t *testing.T) {
	st := seededStore(t)
	InstallReadGate(st)
	m1 := lazyMatch(t, st)
	dep := lazyDependentMetric(t, st, "lazy_dep_double", lazyDoubleExpr, []string{"match_kills"})

	rows, err := st.GetMetricValuesForMatch(m1, []int64{dep})
	if err != nil {
		t.Fatalf("dependent read: %v", err)
	}
	for _, r := range rows {
		if r.Value == nil {
			t.Fatalf("dependent served a NULL value for %q", r.SubjectKey)
		}
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND value IS NULL`, dep); n != "0" {
		t.Errorf("dependent stored %s NULL values", n)
	}
	stored := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND match_id = ?`, dep, m1)
	if stored != fmt.Sprint(len(rows)) {
		t.Errorf("dependent stored %s rows, served %d", stored, len(rows))
	}
	kills := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND match_id = ?`, lazyMetricID(t, st, "match_kills"), m1)
	if kills == "0" {
		t.Fatalf("the upstream stored no rows for match %d, so the dependent had nothing to read", m1)
	}
	// The dependent doubles each upstream row, so it has one row per upstream row.
	if fmt.Sprint(len(rows)) != kills {
		t.Errorf("dependent served %d rows, upstream stored %s for the same match", len(rows), kills)
	}
}

// TestLazyDependentFailedUpstreamErrors: an upstream whose SQL fails returns
// an error from the dependent's read that names the upstream, and nothing is
// stored for the dependent.
func TestLazyDependentFailedUpstreamErrors(t *testing.T) {
	st := seededStore(t)
	InstallReadGate(st)
	m1 := lazyMatch(t, st)
	// The statement passes the gate but has no value column, so RunRaw fails.
	lazyDependentMetric(t, st, "lazy_dep_broken_up",
		"SELECT '' AS subject_key, '' AS dim, 1 AS not_value FROM matches WHERE id = :match_id", nil)
	dep := lazyDependentMetric(t, st, "lazy_dep_over_broken",
		"SELECT k.subject_key AS subject_key, k.dim AS dim, k.value AS value"+
			" FROM metric('lazy_dep_broken_up') k WHERE k.match_id = :match_id",
		[]string{"lazy_dep_broken_up"})

	_, err := st.GetMetricValuesForMatch(m1, []int64{dep})
	if err == nil {
		t.Fatalf("dependent read over a failing upstream returned no error")
	}
	if !strings.Contains(err.Error(), "lazy_dep_broken_up") {
		t.Errorf("error does not name the upstream: %v", err)
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id = ?`, dep); n != "0" {
		t.Errorf("dependent stored %s run records after a failed upstream", n)
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, dep); n != "0" {
		t.Errorf("dependent stored %s rows after a failed upstream", n)
	}
}

// TestLazyDependentCycleGuard: a cycle in the dependency edges returns an
// error and terminates. The cycle is synthetic (a test seam names the reads);
// SaveMetric refuses real cycles.
func TestLazyDependentCycleGuard(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)
	m1 := lazyMatch(t, st)
	lazyUserCopy(t, st, "match_kills", "lazy_cyc_a")
	lazyUserCopy(t, st, "match_kills", "lazy_cyc_b")
	g.refNames = func(m models.MetricRow, gt Gate) []string {
		switch m.Name {
		case "lazy_cyc_a":
			return []string{"lazy_cyc_b"}
		case "lazy_cyc_b":
			return []string{"lazy_cyc_a"}
		}
		return RefNames(gt)
	}
	a := lazyMetricID(t, st, "lazy_cyc_a")

	type result struct {
		rows int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		rows, err := st.GetMetricValuesForMatch(m1, []int64{a})
		done <- result{len(rows), err}
	}()
	select {
	case r := <-done:
		if r.err == nil || !strings.Contains(r.err.Error(), "cycle") {
			t.Fatalf("cyclic read: err = %v, want a cycle error", r.err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("cyclic read did not terminate")
	}
	if calls.Load() != 0 {
		t.Errorf("cyclic read computed %d units, want none", calls.Load())
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id IN (?, ?)`, a, lazyMetricID(t, st, "lazy_cyc_b")); n != "0" {
		t.Errorf("cyclic read stored %s run records", n)
	}
}

// TestLazyDependentSharesUnits: a dependent read for one match computes the
// upstream for that match only, not for the whole library.
func TestLazyDependentSharesUnits(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	log := recordRuns(g)
	m1 := lazyMatch(t, st)
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM matches WHERE status = 'ready'`); n == "0" || n == "1" {
		t.Fatalf("the corpus has %s ready matches; the test needs more than one", n)
	}
	kills := lazyMetricID(t, st, "match_kills")
	dep := lazyDependentMetric(t, st, "lazy_dep_double", lazyDoubleExpr, []string{"match_kills"})

	if _, err := st.GetMetricValuesForMatch(m1, []int64{dep}); err != nil {
		t.Fatalf("dependent read: %v", err)
	}
	if len(log.scopes) != 2 {
		t.Fatalf("computes = %d, want 2 (the upstream unit and the dependent unit)", len(log.scopes))
	}
	for i, sc := range log.scopes {
		if sc.MatchID != m1 || sc.SteamID != "" || sc.Round != 0 {
			t.Errorf("compute %d (metric %d) scope = %+v, want match %d only", i, log.ids[i], sc, m1)
		}
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id = ?`, kills); n != "1" {
		t.Errorf("upstream run records = %s, want 1 (the one match)", n)
	}
}
