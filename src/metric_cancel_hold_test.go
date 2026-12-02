package main

import (
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// The user's cancel, end to end through the service: a cancelled swept
// metric is failed with "cancelled", writes no rows, is HELD (later sweeps
// leave it and its dependents alone), and only saving it computes it again.

// TestListRunningMetricsShowsAndCancels: the running-metrics popup's data —
// a saved metric with a statement in flight is listed by id and name, a
// draft (id 0) is not, and the list empties once the run is released.
func TestListRunningMetricsShowsAndCancels(t *testing.T) {
	f := newSeededFixture(t)
	m := f.save(t, models.MetricRow{Name: "running_probe", Title: "Running probe", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})

	if got, err := f.svc.ListRunningMetrics(); err != nil || len(got) != 0 {
		t.Fatalf("idle list = %v, %v; want empty", got, err)
	}

	ctx, release := f.svc.startRun(t.Context(), m.ID)
	_, draftRelease := f.svc.startRun(t.Context(), 0)
	defer draftRelease()

	got, err := f.svc.ListRunningMetrics()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].MetricID != m.ID || got[0].Name != "Running probe" {
		t.Fatalf("running list = %+v, want only the saved metric by its title", got)
	}

	if ok, err := f.svc.CancelMetric(m.ID); err != nil || !ok {
		t.Fatalf("CancelMetric = %v, %v; want it to find the listed metric running", ok, err)
	}
	if ctx.Err() == nil {
		t.Error("cancelling a listed metric did not cancel its run context")
	}
	release()

	got, err = f.svc.ListRunningMetrics()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("running list after release = %+v, want empty", got)
	}
}

// runForeverExpr is a user-authored metric that never finishes on its own:
// the statement the cancel exists to stop. It is still read-only and carries
// the match bind, so the read gate runs it per match.
const runForeverExpr = "WITH RECURSIVE run(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM run) " +
	"SELECT '' AS subject_key, '' AS dim, n AS value FROM run WHERE :match_id >= 0"

// countExpr is the finite statement the later save uses.
const countExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"

// TestCancelMetricInterruptsRunningStatement: a read computing a
// run-forever metric is listed while it runs, CancelMetric interrupts it,
// the read returns the cancelled reason, nothing is stored, the metric
// reads as failed with that reason, and the running list empties.
func TestCancelMetricInterruptsRunningStatement(t *testing.T) {
	f := newSeededFixture(t)
	m := f.save(t, models.MetricRow{Name: "runs_forever", Title: "Runs forever", Expr: runForeverExpr})
	metrics.InstallReadGate(f.st).SetRunScope(f.svc.startRun)
	matchID := readyMatchIDs(t, f.st)[0]

	readErr := make(chan error, 1)
	go func() {
		_, err := f.st.GetMetricValuesForMatch(matchID, []int64{m.ID})
		readErr <- err
	}()

	deadline := time.Now().Add(20 * time.Second)
	for {
		got, err := f.svc.ListRunningMetrics()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].MetricID == m.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the running statement was never listed")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if ok, err := f.svc.CancelMetric(m.ID); err != nil || !ok {
		t.Fatalf("CancelMetric = %v, %v; want the running statement cancelled", ok, err)
	}
	select {
	case err := <-readErr:
		if err == nil || !strings.Contains(err.Error(), metrics.CancelledReason) {
			t.Fatalf("cancelled read error = %v, want the cancelled reason", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the cancelled statement did not return")
	}

	if n := storedRows(t, f.st, m.ID); n != 0 {
		t.Errorf("stored rows after cancel = %d, want 0 (a cancelled run writes nothing)", n)
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFailed || s.Error != metrics.CancelledReason {
		t.Errorf("state after cancel = %+v, want failed with the cancelled reason", s)
	}
	if got, err := f.svc.ListRunningMetrics(); err != nil || len(got) != 0 {
		t.Errorf("running list after the cancelled run = %+v, %v; want empty", got, err)
	}
}

// TestCancelMetricWithNothingRunningHoldsNothing: cancelling an idle saved
// metric reports nothing was running and sets no hold, so it is not failed.
func TestCancelMetricWithNothingRunningHoldsNothing(t *testing.T) {
	f := newSeededFixture(t)
	idle := f.save(t, models.MetricRow{Name: "idle_probe", Expr: countExpr})

	if ok, err := f.svc.CancelMetric(idle.ID); err != nil || ok {
		t.Fatalf("CancelMetric on an idle metric = %v, %v; want false, nil", ok, err)
	}
	held, err := f.st.HeldMetricIDs()
	if err != nil {
		t.Fatal(err)
	}
	if held[idle.ID] {
		t.Error("an idle metric's cancel set the hold, want none")
	}
	if s := stateOf(t, f.svc, idle.ID); s.State != MetricStateBehind {
		t.Errorf("state after an idle cancel = %q, want %q", s.State, MetricStateBehind)
	}
}

// TestSaveAfterCancelClearsFailedState: a later successful save clears the
// cancel hold, and a read of the saved metric makes it fresh again.
func TestSaveAfterCancelClearsFailedState(t *testing.T) {
	f := newSeededFixture(t)
	m := f.save(t, models.MetricRow{Name: "recovers", Expr: countExpr})
	if err := f.st.HoldMetric(m.ID); err != nil {
		t.Fatalf("HoldMetric: %v", err)
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFailed {
		t.Fatalf("held state = %+v, want failed", s)
	}

	saved := f.save(t, models.MetricRow{ID: m.ID, Name: m.Name, Expr: countExpr})
	if saved.ID != m.ID {
		t.Fatalf("re-save id = %d, want the same metric %d", saved.ID, m.ID)
	}
	if s := stateOf(t, f.svc, m.ID); s.State == MetricStateFailed {
		t.Fatalf("state after the save = %+v, want the hold cleared", s)
	}

	metrics.InstallReadGate(f.st)
	for _, id := range readyMatchIDs(t, f.st) {
		if _, err := f.st.GetMetricValuesForMatch(id, []int64{m.ID}); err != nil {
			t.Fatalf("read of match %d: %v", id, err)
		}
	}
	if s := stateOf(t, f.svc, m.ID); s.State != MetricStateFresh || s.Error != "" {
		t.Errorf("state after the later run = %+v, want fresh with no error", s)
	}
}
