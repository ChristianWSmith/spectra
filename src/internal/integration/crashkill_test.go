package integration_test

// The kill-based scenario tests of write-back plan 5.9, in a file of
// their own: crash_test.go (the 3.7 harness's parent/child protocol)
// belongs to the crash-replay wave, so these scenarios share its
// helpers — the child protocol env vars, the manifest and journal
// readers, the marker/death deadlines — from this side only.
//
//	1. killed before the flush (point: after-journal): the unit's store
//	   op is pending in the writer when the process dies, so the rows
//	   never reach the database — on reopen the unit reads behind and
//	   recomputes to the same rows.
//	3. killed during commit (point: inside-commit, the hook this wave
//	   added in writeback): SIGKILL while a batch's COMMIT runs — on
//	   reopen either the WHOLE batch is in or NONE of it is (SQLite's
//	   own atomicity settles the torn case), and every metric whose rows
//	   are not in reads behind.
//
// Both children re-execute this binary (the 3.7 shape): the parent
// hands them a temp dir, waits for writeback's marker line and the
// child's death, then reopens the store and asserts.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

const (
	// The two scenarios' names (the child switches on them; the parent
	// expects the marker of the injection point each one arms).
	crashKillBeforeFlush  = "before-flush"
	crashKillDuringCommit = "during-commit"
)

// crashKillTouched is the fixture metric's touched set: players is a
// metric-READABLE fact table no analysis derivation produces (the
// gate's resolver refuses a denied table, and a table with no
// producer leaves the derivations set empty) — so the fixture match
// needs no derivation stamps: the stamp axis and the analysis-pending
// refusal are both vacuous, and the unit is judged by its run record
// alone.
var crashKillTouched = []string{"players"}

// crashKillSubject keys the fixture metric's rows.
const crashKillSubject = "76561198000000043"

// crashKillValue is the fixture compute's value: a constant, so the
// child's recorded rows and the parent's post-crash recompute are
// comparable byte for byte.
const crashKillValue = 7

// The batch scenario's sizing: four metric units, each with enough rows
// that the batch's COMMIT writes several megabytes to the WAL — the
// window the inside-commit stop aims into. An unsized batch commits
// faster than commitCrashDelay and the stop lands just after it, which
// is the all-in outcome the same assertions accept.
const (
	crashKillBatchMetrics  = 4
	crashKillRowsPerMetric = 500
	crashKillRowJSONBytes  = 8000
)

// TestCrashKillRecovery is the parent: one subtest per scenario, each
// spawning a kill child and reopening its store afterwards.
func TestCrashKillRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("the kill scenarios spawn and kill child processes; skipped in -short")
	}
	for _, scenario := range []string{crashKillBeforeFlush, crashKillDuringCommit} {
		t.Run(scenario, func(t *testing.T) {
			runCrashKillScenario(t, scenario)
		})
	}
}

// TestCrashKillChild is the child half: it does nothing (skips) unless
// TestCrashKillRecovery re-executed this binary with the protocol env
// set, so a plain `go test` never runs it standalone.
func TestCrashKillChild(t *testing.T) {
	if os.Getenv(crashChildEnv) == "" {
		t.Skip("the kill child runs only when TestCrashKillRecovery re-executes it")
	}
	scenario := os.Getenv(crashScenarioEnv)
	dir := os.Getenv(crashDirEnv)
	if dir == "" {
		t.Fatalf("%s is not set", crashDirEnv)
	}
	// Never inherit an armed point (the parent strips it too): arming
	// happens only at the scenario's designated moment, after Open.
	t.Setenv(writeback.CrashPointEnv, "")
	// Every write waits for its own apply — which is what keeps the
	// before-flush store op pending structurally instead of racing the
	// writer goroutine.
	storetestManual(t)

	switch scenario {
	case crashKillBeforeFlush:
		childBeforeFlush(t, dir)
	case crashKillDuringCommit:
		childDuringCommit(t, dir)
	default:
		t.Fatalf("unknown kill scenario %q", scenario)
	}
}

// storetestManual arms Manual mode through the same env key the
// storetest helper sets (spelled here so this file does not import the
// helper for one call — the storetest pattern for SPECTRA_* keys).
func storetestManual(t *testing.T) {
	t.Helper()
	t.Setenv("SPECTRA_TEST_WRITEBACK", "manual")
}

// killFixture is what both children seed: one ready match and one
// metric per name, match-grain, judged by its run record alone (see
// crashKillTouched).
type killFixture struct {
	matchID   int64
	metricIDs []int64
}

func seedKillFixture(t *testing.T, st *store.Store, names ...string) killFixture {
	t.Helper()
	matchID, err := st.CreateMatchRow("/d/kill-fixture.dem", "kill-fixture-"+strings.Join(names, "-"), 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SetMatchStatus(matchID, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	var ids []int64
	for _, name := range names {
		m, err := st.SaveMetricWithDeps(models.MetricRow{
			Name: name, Title: name, Origin: "user",
			Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE match_id = :match_id",
		}, nil, false)
		if err != nil {
			t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
		}
		if err := st.SetMetricTouched(m.ID, crashKillTouched); err != nil {
			t.Fatalf("SetMetricTouched(%s): %v", name, err)
		}
		ids = append(ids, m.ID)
	}
	return killFixture{matchID: matchID, metricIDs: ids}
}

// killRows is the fixture compute's result: the one row both the
// child's record and the parent's recompute must agree on.
func killRows() []store.RawMetricRow {
	return []store.RawMetricRow{{SubjectKey: crashKillSubject, Value: ptrFloat(crashKillValue)}}
}

func ptrFloat(v float64) *float64 { return &v }

// killComputed is the file the before-flush child leaves for the
// parent: the unit it stored (and lost) plus the durable op it died in
// the middle of.
type killComputed struct {
	MatchID  int64           `json:"matchId"`
	MetricID int64           `json:"metricId"`
	Subject  string          `json:"subject"`
	Value    float64         `json:"value"`
	Ops      []crashOp       `json:"ops"`
	Rows     []killRowRecord `json:"rows"`
}

type killRowRecord struct {
	Subject string  `json:"subject"`
	Value   float64 `json:"value"`
}

func writeKillComputed(t *testing.T, dir string, c killComputed) {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal kill computed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kill-computed.json"), b, 0o644); err != nil {
		t.Fatalf("write kill computed: %v", err)
	}
}

func readKillComputed(t *testing.T, dir string) killComputed {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "kill-computed.json"))
	if err != nil {
		t.Fatalf("read kill computed: %v", err)
	}
	var c killComputed
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("parse kill computed: %v", err)
	}
	return c
}

// killBatch is the file the during-commit child leaves: the metrics the
// one batch carries and the rows each must have (all of them) or none.
type killBatch struct {
	MatchID int64          `json:"matchId"`
	Metrics []killBatchOne `json:"metrics"`
}

type killBatchOne struct {
	MetricID int64 `json:"metricId"`
	Rows     int   `json:"rows"`
}

func writeKillBatch(t *testing.T, dir string, b killBatch) {
	t.Helper()
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal kill batch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kill-batch.json"), data, 0o644); err != nil {
		t.Fatalf("write kill batch: %v", err)
	}
}

func readKillBatch(t *testing.T, dir string) killBatch {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "kill-batch.json"))
	if err != nil {
		t.Fatalf("read kill batch: %v", err)
	}
	var b killBatch
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatalf("parse kill batch: %v", err)
	}
	return b
}

// childBeforeFlush: compute the unit (the store op stays pending —
// Manual mode, nothing drives it), record what it stored, then die at
// after-journal inside a later Durable op's enqueue. The rows exist
// only in the overlay when the process dies: killed before the flush.
func childBeforeFlush(t *testing.T, dir string) {
	st, err := store.Open(filepath.Join(dir, "spectra.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	fx := seedKillFixture(t, st, "kill_before_flush")
	metricID := fx.metricIDs[0]

	// The stamp waits for its own op, which drives the fixture's
	// pending writes first — so from here the queue holds only what
	// this scenario enqueues.
	stamp, err := st.StampUnit(metricID, store.RawScope{MatchID: fx.matchID})
	if err != nil {
		t.Fatalf("StampUnit: %v", err)
	}
	ops := []crashOp{{Kind: "save-query", Key: "kill-before-flush-query"}}
	writeKillComputed(t, dir, killComputed{
		MatchID: fx.matchID, MetricID: metricID,
		Subject: crashKillSubject, Value: crashKillValue,
		Ops:  ops,
		Rows: []killRowRecord{{Subject: crashKillSubject, Value: crashKillValue}},
	})

	// The compute: rows in the overlay, their op pending in the queue.
	if err := st.StoreRawMetricValuesBack(metricID, metricVersion(t, st, metricID),
		store.RawScope{MatchID: fx.matchID}, killRows(), stamp); err != nil {
		t.Fatalf("StoreRawMetricValuesBack: %v", err)
	}

	// Die inside the next Durable op's enqueue, right after its journal
	// fsync: nothing has applied the store op, and nothing ever will.
	t.Setenv(writeback.CrashPointEnv, writeback.CrashAfterJournal)
	if _, err := st.SaveQuery(ops[0].Key, "SELECT 1", "kill before flush"); err != nil {
		t.Fatalf("the %s injection never fired: the query returned: %v", writeback.CrashAfterJournal, err)
	}
	t.Fatalf("the %s injection never fired: the query returned without dying", writeback.CrashAfterJournal)
}

// childDuringCommit: enqueue four metric units' stores (a batch sized
// in rows), then drive it with a fence — the process dies while that
// batch's COMMIT runs.
func childDuringCommit(t *testing.T, dir string) {
	st, err := store.Open(filepath.Join(dir, "spectra.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	names := make([]string, crashKillBatchMetrics)
	for i := range names {
		names[i] = fmt.Sprintf("kill_during_commit_%d", i)
	}
	fx := seedKillFixture(t, st, names...)

	// Settle the fixture FIRST: the batch the kill lands in then holds
	// exactly this scenario's four stores, so "all or none" is a
	// statement about one commit.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle: %v", err)
	}

	rowJSON := strings.Repeat("x", crashKillRowJSONBytes)
	batch := killBatch{MatchID: fx.matchID}
	scope := store.RawScope{MatchID: fx.matchID}
	// Every version read and every stamp BEFORE any store is enqueued:
	// a read fences on `metrics` (which a store op writes) and that
	// fence DRIVES the pending stores' applies, and StampUnit waits for
	// its own op — either between two stores would apply the earlier
	// one and the four would never share one batch (the batch the kill
	// lands in must be exactly these four).
	versions := make([]int, len(fx.metricIDs))
	stamps := make([]store.UnitStamp, len(fx.metricIDs))
	for i, metricID := range fx.metricIDs {
		versions[i] = metricVersion(t, st, metricID)
		stamp, err := st.StampUnit(metricID, scope)
		if err != nil {
			t.Fatalf("StampUnit(%d): %v", i, err)
		}
		stamps[i] = stamp
	}
	for i, metricID := range fx.metricIDs {
		// A real stamp (the fixture's own status write moved the mark
		// axis, so a zeroed stamp would make every store refuse at
		// apply and the batch would commit nothing to be all-or-none
		// about).
		stamp := stamps[i]
		rows := make([]store.RawMetricRow, crashKillRowsPerMetric)
		for r := range rows {
			rows[r] = store.RawMetricRow{
				SubjectKey: fmt.Sprintf("%s-%d", crashKillSubject, r),
				Value:      ptrFloat(float64(r)),
				RowJSON:    rowJSON,
			}
		}
		// Enqueue only: Manual mode keeps every one of them pending
		// until the fence below drives them as (one) batch.
		if err := st.StoreRawMetricValuesBack(metricID, versions[i], scope, rows, stamp); err != nil {
			t.Fatalf("StoreRawMetricValuesBack(%d): %v", i, err)
		}
		batch.Metrics = append(batch.Metrics, killBatchOne{MetricID: metricID, Rows: len(rows)})
	}
	writeKillBatch(t, dir, batch)

	t.Setenv(writeback.CrashPointEnv, writeback.CrashInsideCommit)
	// The fence drives the batch; its COMMIT is where the stop lands.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("the %s injection never fired: the fence returned: %v", writeback.CrashInsideCommit, err)
	}
	t.Fatalf("the %s injection never fired: the fence returned without dying", writeback.CrashInsideCommit)
}

// metricVersion reads the metric's live version (the store op's version
// axis), through the read-only surface.
func metricVersion(t *testing.T, st *store.Store, metricID int64) int {
	t.Helper()
	all, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	for _, m := range all {
		if m.ID == metricID {
			return m.Version
		}
	}
	t.Fatalf("metric %d missing from ListMetrics", metricID)
	return 0
}

// runCrashKillScenario spawns the child for one scenario, waits for its
// marker and death under deadlines, then reopens the store and asserts
// the scenario's half of plan 5.9.
func runCrashKillScenario(t *testing.T, scenario string) {
	t.Helper()
	point := writeback.CrashAfterJournal
	if scenario == crashKillDuringCommit {
		point = writeback.CrashInsideCommit
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	out := &lockedBuffer{}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashKillChild$", "-test.timeout="+crashChildTimeout.String())
	cmd.Env = buildCrashChildEnv(scenario, dir)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the kill child: %v", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	marker := crashMarkerPrefix + " " + point
	deadline := time.After(crashMarkerDeadline)
	var exited bool
	var exitErr error
	for !strings.Contains(out.String(), marker) {
		select {
		case exitErr = <-waitCh:
			exited = true
			if !strings.Contains(out.String(), marker) {
				t.Fatalf("the kill child exited before reaching %q:\n%s", point, out.String())
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
			t.Fatalf("the kill child never reached %q within %s (exit: %v):\n%s", point, crashMarkerDeadline, exitErr, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !exited {
		select {
		case exitErr = <-waitCh:
		case <-time.After(crashDeathDeadline):
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
		}
	}
	if exitErr == nil {
		t.Fatalf("the kill child exited cleanly after the %q marker; the injection did not stop it:\n%s", point, out.String())
	}
	t.Logf("kill child output:\n%s", out.String())

	switch scenario {
	case crashKillBeforeFlush:
		assertBeforeFlush(t, dir, dbPath, out)
	case crashKillDuringCommit:
		assertDuringCommit(t, dir, dbPath, out)
	}
}

// assertBeforeFlush: the durable op the child died inside replayed
// exactly once; the metric's rows never reached the database; the unit
// reads behind; and a fresh compute serves the rows the child
// recorded.
func assertBeforeFlush(t *testing.T, dir, dbPath string, out *lockedBuffer) {
	t.Helper()
	c := readKillComputed(t, dir)
	// The child's intended durable op reached the journal (its fsync is
	// what the child died after) — the 3.7 manifest cross-check.
	recs := readCrashJournal(t, filepath.Join(dir, "spectra.wbj"))
	seen := false
	for _, r := range recs {
		if r.Kind == "save-query" && crashPayloadKey(t, r) == c.Ops[0].Key {
			seen = true
		}
	}
	if !seen {
		t.Errorf("the journal holds no acknowledged save-query record for %q: the timing assumption broke", c.Ops[0].Key)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen after the crash (replay refused?): %v\nchild output:\n%s", err, out.String())
	}
	t.Cleanup(func() { _ = st.Close() })

	// The durable op replayed exactly once.
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the reopened database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM saved_queries WHERE name = ?`, c.Ops[0].Key).Scan(&n); err != nil {
		t.Fatalf("count the replayed query: %v", err)
	}
	if n != 1 {
		t.Errorf("%q is present %d time(s) after the reopen, want exactly 1", c.Ops[0].Key, n)
	}

	// The unit's rows never landed: nothing was flushed.
	if rows := storedKillRows(t, st, c.MetricID); rows != 0 {
		t.Errorf("the killed-before-flush unit holds %d stored row(s), want 0: its store op never applied", rows)
	}
	// And it reads behind — the honest state a crashed compute leaves.
	cov := coverageFor(t, st, c.MetricID)
	if !cov.Behind {
		t.Errorf("the killed-before-flush unit reads %+v, want behind", cov)
	}

	// Recompute: a fresh gate over the reopened store serves the rows
	// the child recorded (same subject, same value).
	got := recomputeKillUnit(t, st, c.MetricID, c.MatchID)
	if len(got) != 1 || got[0].SubjectKey != c.Subject || got[0].Value == nil || *got[0].Value != c.Value {
		t.Errorf("the recompute served %+v, want exactly the child's row {%s %v}", got, c.Subject, c.Value)
	}
	// And those rows persisted: after a fence the store holds them.
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence: %v", err)
	}
	if rows := storedKillRows(t, st, c.MetricID); rows != 1 {
		t.Errorf("after the recompute the unit holds %d stored row(s), want 1", rows)
	}
	if cov := coverageFor(t, st, c.MetricID); cov.Behind {
		t.Errorf("after the recompute the unit reads behind: %+v", cov)
	}
}

// assertDuringCommit: reopen must succeed, and the batch must be all
// in or all out — every metric's rows at full count or at zero — with
// every metric that is out reading behind.
func assertDuringCommit(t *testing.T, dir, dbPath string, out *lockedBuffer) {
	t.Helper()
	batch := readKillBatch(t, dir)

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen after the inside-commit kill (replay refused?): %v\nchild output:\n%s", err, out.String())
	}
	t.Cleanup(func() { _ = st.Close() })

	counts := make([]int, len(batch.Metrics))
	total := 0
	for i, m := range batch.Metrics {
		counts[i] = storedKillRows(t, st, m.MetricID)
		total += counts[i]
	}
	in := 0
	for _, c := range counts {
		if c > 0 {
			in++
		}
	}
	if in != 0 && in != len(counts) {
		t.Errorf("the batch committed PARTIALLY: %d of %d metrics hold rows (%v) — SQLite's commit is atomic, so it must be all or none",
			in, len(counts), counts)
	}
	for i, m := range batch.Metrics {
		cov := coverageFor(t, st, m.MetricID)
		switch {
		case counts[i] == 0 && !cov.Behind:
			// Not in: the unit must read behind (nothing persisted, so
			// the next read owes a recompute).
			t.Errorf("metric %d holds no rows but reads %+v, want behind", m.MetricID, cov)
		case counts[i] > 0 && counts[i] != m.Rows:
			t.Errorf("metric %d holds %d of %d rows: a torn unit", m.MetricID, counts[i], m.Rows)
		case counts[i] > 0 && cov.Behind:
			// In: the marker and the rows are one transaction, so a
			// unit that landed reads fresh.
			t.Errorf("metric %d holds all %d rows but reads behind: %+v", m.MetricID, m.Rows, cov)
		}
	}
	t.Logf("inside-commit outcome: %d of %d metrics in (row counts %v)", in, len(counts), counts)
}

// storedKillRows counts one metric's physical rows.
func storedKillRows(t *testing.T, st *store.Store, metricID int64) int {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{metricID}, 1, 0)
	if err != nil {
		t.Fatalf("count metric rows: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("count metric rows: %d rows", len(res.Rows))
	}
	n, _ := res.Rows[0][0].(int64)
	return int(n)
}

// coverageFor reads one metric's coverage state (the five-word behind
// predicate's answer).
func coverageFor(t *testing.T, st *store.Store, metricID int64) store.MetricCoverage {
	t.Helper()
	all, err := st.MetricCoverage()
	if err != nil {
		t.Fatalf("MetricCoverage: %v", err)
	}
	for _, c := range all {
		if c.MetricID == metricID {
			return c
		}
	}
	t.Fatalf("metric %d missing from coverage", metricID)
	return store.MetricCoverage{}
}

// recomputeKillUnit installs a gate shaped like the read gate's
// decision order (overlay hit, analysis refusal, persisted freshness,
// stamp, compute, put) over a fixture compute, then runs the canonical
// match read — which is what turns the behind unit fresh again.
func recomputeKillUnit(t *testing.T, st *store.Store, metricID, matchID int64) []models.MetricValue {
	t.Helper()
	st.SetValueReadGate(func(req store.ValueReadRequest) error {
		if req.Grain != store.GrainMatch || len(req.MetricIDs) != 1 || req.MetricIDs[0] != metricID {
			return nil
		}
		scope := store.RawScope{MatchID: req.MatchID}
		if e, ok := st.OverlayGet(metricID, scope); ok {
			fresh, err := st.OverlayFresh(e, crashKillTouched)
			if err != nil {
				return err
			}
			if fresh {
				return nil
			}
		}
		pending, err := st.AnalysisPending(crashKillTouched, scope)
		if err != nil {
			return err
		}
		if pending {
			return nil
		}
		ver := metricVersion(t, st, metricID)
		fresh, err := st.UnitFresh(metricID, ver, crashKillTouched, scope)
		if err != nil {
			return err
		}
		if fresh {
			return nil
		}
		stamp, err := st.StampUnit(metricID, scope)
		if err != nil {
			return err
		}
		if err := st.StoreRawMetricValuesBack(metricID, ver, scope, killRows(), stamp); err != nil {
			return err
		}
		return nil
	})
	rows, err := st.GetMetricValuesForMatch(matchID, []int64{metricID})
	if err != nil {
		t.Fatalf("value read after the crash: %v", err)
	}
	return rows
}
