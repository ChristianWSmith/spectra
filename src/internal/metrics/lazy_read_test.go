package metrics

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// lazyMatch returns the first ready match of the seeded corpus.
func lazyMatch(t *testing.T, st *store.Store) int64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil || len(res.Rows) == 0 {
		t.Fatalf("list matches: %v (%d rows)", err, len(res.Rows))
	}
	return res.Rows[0][0].(int64)
}

// lazyCount runs one SELECT on the write handle (test assertions only) and
// returns its single scalar as text.
func lazyCount(t *testing.T, st *store.Store, q string, args ...any) string {
	t.Helper()
	res, err := st.QueryWrite(context.Background(), q, args, 10)
	if err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("query %q: %d rows, want 1", q, len(res.Rows))
	}
	return fmt.Sprint(res.Rows[0][0])
}

// countRuns wraps the gate's compute so a test can count RunRaw calls.
func countRuns(g *ReadGate) *atomic.Int64 {
	var n atomic.Int64
	inner := g.run
	g.run = func(ctx context.Context, st *store.Store, id int64, v, r int, expr string, sc store.RawScope) error {
		n.Add(1)
		return inner(ctx, st, id, v, r, expr, sc)
	}
	return &n
}

// lazyMetricID resolves a builtin metric's id by name.
func lazyMetricID(t *testing.T, st *store.Store, name string) int64 {
	t.Helper()
	m, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	return m.ID
}

// TestLazyReadComputesMissingUnit: a fresh store with no sweep run serves a
// match read by computing the unit and storing its rows and run record.
func TestLazyReadComputesMissingUnit(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)
	m1 := lazyMatch(t, st)
	id := lazyMetricID(t, st, "match_kills")

	rows, err := st.GetMetricValuesForMatch(m1, []int64{id})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch: %v", err)
	}
	if len(rows) == 0 {
		t.Fatalf("lazy read returned no rows for match_kills")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("RunRaw calls = %d, want 1", got)
	}
	stored := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND match_id = ?`, id, m1)
	if stored != fmt.Sprint(len(rows)) {
		t.Errorf("stored rows = %s, want %d (the rows served)", stored, len(rows))
	}
	if runs := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id = ? AND match_id = ?`, id, m1); runs != "1" {
		t.Errorf("metric_runs rows = %s, want 1", runs)
	}
}

// TestLazyReadServesFreshWithoutRecompute: the second read serves the same
// rows and computes nothing; the run record's computed_at is unchanged.
func TestLazyReadServesFreshWithoutRecompute(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)
	m1 := lazyMatch(t, st)
	id := lazyMetricID(t, st, "match_kills")

	first, err := st.GetMetricValuesForMatch(m1, []int64{id})
	if err != nil || len(first) == 0 {
		t.Fatalf("first read: rows=%d err=%v", len(first), err)
	}
	stamp := lazyCount(t, st, `SELECT computed_at FROM metric_runs WHERE metric_id = ? AND match_id = ?`, id, m1)
	before := calls.Load()

	second, err := st.GetMetricValuesForMatch(m1, []int64{id})
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if calls.Load() != before {
		t.Errorf("second read recomputed: RunRaw calls %d -> %d", before, calls.Load())
	}
	if after := lazyCount(t, st, `SELECT computed_at FROM metric_runs WHERE metric_id = ? AND match_id = ?`, id, m1); after != stamp {
		t.Errorf("computed_at changed on a fresh read: %s -> %s", stamp, after)
	}
	if fmt.Sprint(lazyRowKeys(second)) != fmt.Sprint(lazyRowKeys(first)) {
		t.Errorf("second read rows differ from the first")
	}
}

// lazyUserCopy saves a user metric with the builtin's statement: a builtins
// cannot be bumped, so the behind test bumps this copy.
func lazyUserCopy(t *testing.T, st *store.Store, builtin, name string) int64 {
	t.Helper()
	src, err := st.GetMetricByName(builtin)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", builtin, err)
	}
	g, perr, err := CheckRawSave(st, src.Expr)
	if err != nil || perr != nil {
		t.Fatalf("CheckRawSave(%s): perr=%v err=%v", builtin, perr, err)
	}
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Expr: src.Expr, Origin: "user", Touched: g.Touched,
	}, nil, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m.ID
}

// TestLazyReadRecomputesBehind: a semantic bump marks the unit behind; the
// next read recomputes it and stores it under the current version.
func TestLazyReadRecomputesBehind(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)
	m1 := lazyMatch(t, st)
	id := lazyUserCopy(t, st, "match_kills", "lazy_kills_copy")
	if _, err := st.GetMetricValuesForMatch(m1, []int64{id}); err != nil {
		t.Fatalf("first read: %v", err)
	}
	before := calls.Load()

	row, err := st.GetMetric(id)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if _, err := st.SaveMetricWithDeps(row, nil, nil, true); err != nil {
		t.Fatalf("SaveMetricWithDeps (semantic bump): %v", err)
	}
	bumped, err := st.GetMetric(id)
	if err != nil {
		t.Fatalf("GetMetric after bump: %v", err)
	}
	rows, err := st.GetMetricValuesForMatch(m1, []int64{id})
	if err != nil {
		t.Fatalf("read behind: %v", err)
	}
	if calls.Load() != before+1 {
		t.Fatalf("behind read RunRaw calls = %d, want %d", calls.Load()-before, 1)
	}
	if len(rows) == 0 {
		t.Fatalf("behind read served no rows")
	}
	if v := lazyCount(t, st, `SELECT MIN(metric_version) FROM metric_runs WHERE metric_id = ? AND match_id = ?`, id, m1); v != fmt.Sprint(bumped.Version) {
		t.Errorf("run metric_version = %s, want the current %d", v, bumped.Version)
	}
	if v := lazyCount(t, st, `SELECT MIN(metric_version) FROM metric_values WHERE metric_id = ? AND match_id = ?`, id, m1); v != fmt.Sprint(bumped.Version) {
		t.Errorf("row metric_version = %s, want the current %d", v, bumped.Version)
	}
}

// lazyRowKeys renders a read's rows as sorted comparable keys.
func lazyRowKeys(rows []models.MetricValue) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		v := "NULL"
		if r.Value != nil {
			v = fmt.Sprint(*r.Value)
		}
		out = append(out, fmt.Sprintf("%d|%s|%s|%s|%s", r.MetricID, r.SubjectKey, r.Dim, v, r.ValueKey))
	}
	sort.Strings(out)
	return out
}

// TestLazyReadEqualsSweepRow: for one unit, the lazy read serves the same
// value and dim set the sweep stores for that unit.
func TestLazyReadEqualsSweepRow(t *testing.T) {
	lazy := seededStore(t)
	InstallReadGate(lazy)
	m1 := lazyMatch(t, lazy)
	idLazy := lazyMetricID(t, lazy, "match_kills")
	got, err := lazy.GetMetricValuesForMatch(m1, []int64{idLazy})
	if err != nil {
		t.Fatalf("lazy read: %v", err)
	}

	swept := seededStore(t)
	if err := eagerAll(context.Background(), swept); err != nil {
		t.Fatalf("eagerAll: %v", err)
	}
	idSwept := lazyMetricID(t, swept, "match_kills")
	want, err := swept.GetMetricValuesForMatch(m1, []int64{idSwept})
	if err != nil {
		t.Fatalf("swept read: %v", err)
	}
	if len(want) == 0 {
		t.Fatalf("the sweep stored no match_kills rows for match %d", m1)
	}
	g, w := lazyRowKeys(got), lazyRowKeys(want)
	// Metric ids are per store; compare on the metric-free key.
	strip := func(ks []string) []string {
		out := make([]string, len(ks))
		for i, k := range ks {
			out[i] = k[strings.Index(k, "|")+1:]
		}
		sort.Strings(out)
		return out
	}
	if fmt.Sprint(strip(g)) != fmt.Sprint(strip(w)) {
		t.Errorf("lazy rows != sweep rows\nlazy:  %v\nsweep: %v", strip(g), strip(w))
	}
}

// TestLazyReadSingleFlight: concurrent reads of one missing unit compute it
// once.
func TestLazyReadSingleFlight(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	m1 := lazyMatch(t, st)
	id := lazyMetricID(t, st, "match_kills")
	var calls atomic.Int64
	inner := g.run
	g.run = func(ctx context.Context, s *store.Store, mid int64, v, r int, expr string, sc store.RawScope) error {
		calls.Add(1)
		time.Sleep(100 * time.Millisecond) // hold the flight open so the readers overlap
		return inner(ctx, s, mid, v, r, expr, sc)
	}

	const readers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, readers)
	sizes := make([]int, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			rows, err := st.GetMetricValuesForMatch(m1, []int64{id})
			errs[i], sizes[i] = err, len(rows)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("reader %d: %v", i, errs[i])
		}
		if sizes[i] != sizes[0] || sizes[0] == 0 {
			t.Fatalf("reader %d served %d rows, reader 0 served %d", i, sizes[i], sizes[0])
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent reads ran %d computes, want 1", got)
	}
}

// TestLazyReadHeldMetricDoesNotCompute: a held metric is not computed on
// read; the read serves no rows and stores nothing, as the sweep leaves it.
func TestLazyReadHeldMetricDoesNotCompute(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)
	m1 := lazyMatch(t, st)
	id := lazyMetricID(t, st, "match_kills")
	if err := st.HoldMetric(id); err != nil {
		t.Fatalf("HoldMetric: %v", err)
	}
	rows, err := st.GetMetricValuesForMatch(m1, []int64{id})
	if err != nil {
		t.Fatalf("read of a held metric: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("held metric served %d rows, want none", len(rows))
	}
	if calls.Load() != 0 {
		t.Errorf("held metric computed on read: RunRaw calls = %d", calls.Load())
	}
	if runs := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id = ?`, id); runs != "0" {
		t.Errorf("held metric stored %s run records", runs)
	}
}

// TestLazyReadErrorNamesMetric: a metric whose compute fails returns an
// error that names the metric; no silent NULL is served.
func TestLazyReadErrorNamesMetric(t *testing.T) {
	st := seededStore(t)
	InstallReadGate(st)
	m1 := lazyMatch(t, st)
	// The statement passes the gate but has no value column, so RunRaw fails.
	broken, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "lazy_broken", Title: "lazy_broken",
		Expr:    "SELECT '' AS subject_key, '' AS dim, 1 AS not_value FROM matches WHERE id = :match_id",
		Origin:  "user",
		Touched: []string{"matches"},
	}, nil, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	_, err = st.GetMetricValuesForMatch(m1, []int64{broken.ID})
	if err == nil {
		t.Fatalf("read of a failing metric returned no error")
	}
	if !strings.Contains(err.Error(), "lazy_broken") {
		t.Errorf("error does not name the metric: %v", err)
	}
}
