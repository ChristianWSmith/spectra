package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The owner ruling on a recovery-path analysis failure: analysis is
// deterministic, so a pass that fails on a match's stored data fails the
// same way on every retry — the match must flip to FAILED (the terminal
// state a failed import produces) instead of staying ready with an old
// stamp. Staying ready keeps it in the behind set forever, so every
// follow-up round, every RecomputeAll and every launch re-attempts it,
// and AnalysisPending refuses its pools (library-scope units, that map's
// units, the careers of players in it) until someone reprocesses by hand.
//
// The fixture fails deterministically: this match's stored rounds carry a
// non-numeric number, so the analysis pass's round read fails identically
// on every attempt — nothing about a retry changes it.
func TestRecoveryAnalysisFailureMarksMatchFailed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "recoveryanalysisfailure.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	id := seedReadyMatch(t, st, 1)
	stampEncounterBuildLive(t, st, id)
	// The startup publish the live fingerprints come from (the match can only
	// read current against published rows).
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}

	// Corrupt THIS match's stored rounds through a second connection — a
	// permanent, data-shaped failure of the analysis pass.
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := raw.Exec(`UPDATE rounds SET number = 'garbage' WHERE match_id = ?`, id); err != nil {
		t.Fatalf("corrupt the stored rounds: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close the raw connection: %v", err)
	}

	if _, err := as.RecomputeAll(); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	// Wait for the batch AND the follow-up coordinator to settle — the
	// coordinator re-resolves the behind set after the drain, which is the
	// re-attempt loop this ruling closes.
	waitUntil(t, "the recovery batch to drain", func() bool {
		return as.rc.inFlight() == 0
	})
	waitFollowUpIdle(t, as)

	// THE PIN: the match flipped to failed. Before the ruling it stayed
	// ready with its old stamp.
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.Status != models.StatusFailed {
		t.Errorf("match status after a failed recovery analysis = %q, want %q", m.Status, models.StatusFailed)
	}

	// It left the behind set: nothing for a later batch or launch to
	// re-attempt.
	n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("CountMatches(Behind): %v", err)
	}
	if n != 0 {
		t.Errorf("behind matches after the flip = %d, want 0", n)
	}

	// Its pools stopped refusing: the career, map and library probes all
	// read false (while the match was ready with an old stamp, every one
	// of them was pending).
	for _, sc := range []store.RawScope{{SteamID: "100"}, {Map: "de_test"}, {}} {
		pending, err := st.AnalysisPending([]string{"player_stats"}, sc)
		if err != nil {
			t.Fatalf("AnalysisPending(%+v): %v", sc, err)
		}
		if pending {
			t.Errorf("AnalysisPending(%+v) after the flip = true, want false (pools stop refusing)", sc)
		}
	}

	// No later re-attempt: the next batch resolves an empty set, and the
	// startup reconciler finds nothing to dispatch.
	again, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll after the flip: %v", err)
	}
	if again.Total != 0 {
		t.Errorf("second RecomputeAll total = %d, want 0 (the failed match is not re-attempted)", again.Total)
	}
	as.reconcileBehindAtStartup()
	time.Sleep(50 * time.Millisecond)
	if as.rc.inFlight() != 0 {
		t.Errorf("startup reconciliation dispatched %d run(s), want 0", as.rc.inFlight())
	}
}

// The owner ruling on what a metric cell SAYS of a FAILED match: the read
// gate's refusal of that match's units is fail-closed and stays (the pins
// above), but a perpetual pending/behind promises a compute that will never
// come. A match-bound, analysis-dependent unit of a FAILED match now reports
// state `failed` with the reprocess reason; every OTHER refusal keeps its
// word (a ready match waiting on its analysis, a fact-only metric, the
// library-wide answer).
func TestFailedMatchMetricUnitsReportFailedState(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "failedmatchstate.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)
	svc := &MetricsService{st: st}

	// Two match-bound metrics over the same library: one reads an analysis
	// table (its units the gate refuses), the other only import facts (no
	// stamp gates it, so a failed match does not stop it computing).
	save := func(name, expr string) int64 {
		t.Helper()
		m, err := svc.SaveMetric(models.MetricRow{
			Name: name, Scope: "match", Format: "int",
			Doc: "Formula: " + expr, Expr: expr,
		})
		if err != nil {
			t.Fatalf("SaveMetric(%q): %v", name, err)
		}
		return m.ID
	}
	depID := save("failedmatch_analysis_unit",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM player_stats WHERE match_id = :match_id")
	factID := save("failedmatch_fact_unit",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE match_id = :match_id")

	// The recovery fixture's recipe: one match whose stored rounds carry a
	// non-numeric number, so its analysis pass fails deterministically and
	// flips it to FAILED (TestRecoveryAnalysisFailureMarksMatchFailed).
	failedID := seedReadyMatch(t, st, 1)
	stampEncounterBuildLive(t, st, failedID)
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := raw.Exec(`UPDATE rounds SET number = 'garbage' WHERE match_id = ?`, failedID); err != nil {
		t.Fatalf("corrupt the stored rounds: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close the raw connection: %v", err)
	}
	if _, err := as.RecomputeAll(); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	waitUntil(t, "the recovery batch to drain", func() bool { return as.rc.inFlight() == 0 })
	waitFollowUpIdle(t, as)
	if m, err := st.GetMatch(failedID); err != nil || m.Status != models.StatusFailed {
		t.Fatalf("fixture match status = (%v, %v), want failed", m, err)
	}

	// A second match that is ready and never analyzed: its refusal is the
	// ordinary pending one, and it must keep the pending word.
	readyID := seedReadyMatch(t, st, 2)

	// The refusal itself is UNCHANGED (non-vacuity's other half): the gate
	// still refuses the failed match's analysis-dependent unit.
	pending, err := st.AnalysisPending([]string{"player_stats"}, store.RawScope{MatchID: failedID})
	if err != nil {
		t.Fatalf("AnalysisPending: %v", err)
	}
	if !pending {
		t.Fatal("AnalysisPending of the failed match = false, want true (the refusal is kept)")
	}

	statesOf := func(matchID int64) map[int64]MetricComputeState {
		t.Helper()
		units, err := svc.GetMetricStatesBatch([]MetricStateUnit{{Scope: "match", ID: strconv.FormatInt(matchID, 10)}})
		if err != nil {
			t.Fatalf("GetMetricStatesBatch(%d): %v", matchID, err)
		}
		if len(units) != 1 {
			t.Fatalf("GetMetricStatesBatch(%d) returned %d units, want 1", matchID, len(units))
		}
		out := map[int64]MetricComputeState{}
		for _, s := range units[0].States {
			out[s.MetricID] = s
		}
		return out
	}

	// THE PIN: the failed match's analysis-dependent, match-bound unit reports
	// `failed` with the reprocess reason — not pending, not behind, not
	// no-data.
	dep := statesOf(failedID)[depID]
	if dep.State != MetricStateFailed || dep.Error != AnalysisFailedReason {
		t.Errorf("failed match's analysis unit = %+v, want failed with %q", dep, AnalysisFailedReason)
	}
	if dep.Error == metrics.CancelledReason {
		t.Errorf("failed match's analysis unit carries the cancel reason %q", dep.Error)
	}

	// The fact-only metric of the SAME failed match is not refused by
	// analysis, so it keeps its own word (nothing to compute yet: no-data).
	if fact := statesOf(failedID)[factID]; fact.State != MetricStateNoData {
		t.Errorf("failed match's fact unit = %+v, want no-data (only the refusal flips)", fact)
	}

	// Every other refusal keeps its word: the ready match's analysis-dependent
	// unit is still `behind` (its analysis is owed, not failed), and so is its
	// fact-only unit.
	ready := statesOf(readyID)
	if dep := ready[depID]; dep.State != MetricStateBehind || dep.Error != "" {
		t.Errorf("ready match's analysis unit = %+v, want behind with no reason", dep)
	}
	if fact := ready[factID]; fact.State != MetricStateBehind {
		t.Errorf("ready match's fact unit = %+v, want behind", fact)
	}

	// The library-wide word names no match, so it never flips: no metric reads
	// `failed` there.
	all, err := svc.GetMetricComputeState()
	if err != nil {
		t.Fatalf("GetMetricComputeState: %v", err)
	}
	for _, s := range all {
		if s.State == MetricStateFailed {
			t.Errorf("library-wide state of metric %d = failed with %q, want no failed word (a unit answer only)", s.MetricID, s.Error)
		}
	}
}

// The boundary of the ruling: an infrastructure failure is NOT a verdict
// on the match, so it must not flip — marking a match failed because the
// app was shutting down or the database was unavailable would be wrong
// data loss (the match would leave the pools while its analysis is fine).
// Both error values here are REAL: the cancellation error is what
// analytics.ComputeContext actually returns under a canceled context,
// and the closed-database error is what a closed store actually returns.
func TestRecoveryAnalysisInfrastructureFailureKeepsMatchReady(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "recoveryinfra.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	id := seedReadyMatch(t, st, 1)

	// Cancellation: the pass stopped, not judged.
	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cerr := analytics.ComputeContext(ctx, st, id, analytics.ConfigFrom(in.Config, in.Buy, 0))
	if !errors.Is(cerr, context.Canceled) {
		t.Fatalf("ComputeContext under a canceled context = %v, want context.Canceled", cerr)
	}
	if !analysisFailureIsInfrastructure(cerr) {
		t.Errorf("analysisFailureIsInfrastructure(%v) = false, want true (a canceled pass is not a verdict)", cerr)
	}
	// The handler must leave the match alone — non-vacuous here: the
	// store is OPEN, so a wrong classification would land the flip.
	as.markAnalysisFailed(id, cerr)
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.Status != models.StatusReady {
		t.Errorf("match status after a canceled pass = %q, want %q (infrastructure, not a verdict)", m.Status, models.StatusReady)
	}

	// Closed database: a real error from a closed store.
	closed, err := store.Open(filepath.Join(t.TempDir(), "recoveryclosed.db"))
	if err != nil {
		t.Fatalf("store.Open(closed): %v", err)
	}
	if err := closed.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, gerr := closed.GetMatch(1)
	if gerr == nil {
		t.Fatal("GetMatch on a closed store returned no error")
	}
	if !analysisFailureIsInfrastructure(gerr) {
		t.Errorf("analysisFailureIsInfrastructure(%v) = false, want true (a closed database is not a verdict)", gerr)
	}
}

// The single-match path (RecomputeAnalysis) carries the SAME ruling as the
// batch (TestRecoveryAnalysisFailureMarksMatchFailed): a pass that fails on
// the match's stored data flips it to FAILED, so it leaves the behind set and
// is never re-attempted. The single path used to return the bare error and
// leave the match ready with its old stamp — the deterministic-failure loop
// this ruling closes.
func TestSingleRecomputeAnalysisFailureMarksMatchFailed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "singlerecoveryanalysisfailure.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	id := seedReadyMatch(t, st, 1)
	stampEncounterBuildLive(t, st, id)

	// Corrupt THIS match's stored rounds through a second connection — a
	// permanent, data-shaped failure of the analysis pass (the batch
	// fixture's own corruption).
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := raw.Exec(`UPDATE rounds SET number = 'garbage' WHERE match_id = ?`, id); err != nil {
		t.Fatalf("corrupt the stored rounds: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close the raw connection: %v", err)
	}

	if err := as.RecomputeAnalysis(id); err != nil {
		t.Fatalf("RecomputeAnalysis: %v", err)
	}
	waitUntil(t, "the single recompute to drain", func() bool { return as.rc.inFlight() == 0 })

	// THE PIN: the match flipped to failed instead of staying ready with
	// its old stamp.
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.Status != models.StatusFailed {
		t.Errorf("match status after a failed single recompute = %q, want %q", m.Status, models.StatusFailed)
	}
	n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("CountMatches(Behind): %v", err)
	}
	if n != 0 {
		t.Errorf("behind matches after the flip = %d, want 0", n)
	}
	// No re-attempt: the bulk path resolves an empty set.
	again, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll after the flip: %v", err)
	}
	if again.Total != 0 {
		t.Errorf("RecomputeAll after the flip total = %d, want 0 (the failed match is not re-attempted)", again.Total)
	}
	waitFollowUpIdle(t, as)
}
