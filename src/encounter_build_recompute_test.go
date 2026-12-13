package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// stampEncounterBuildLive writes the match's EncounterBuild stamp under the
// live build fingerprint, as the import does beside the encounter rows.
func stampEncounterBuildLive(t *testing.T, st *store.Store, matchID int64) {
	t.Helper()
	fp, err := analytics.EncounterBuildFingerprint()
	if err != nil {
		t.Fatalf("EncounterBuildFingerprint: %v", err)
	}
	if err := st.WriteDerivation(matchID, store.EncounterBuildDerivation, fp, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("stamp the encounter build: %v", err)
	}
}

// A match whose EncounterBuild stamp is stale is routed to Reprocess, never to
// Compute (Compute cannot rebuild its encounter rows). A match behind only for
// the Compute derivations still computes.
func TestRecomputeAllRoutesStaleEncounterBuildToReprocess(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testrecomputeallroutesencounterbuild.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var reprocessed []int64
	as := &AnalyticsService{st: st, reprocess: func(id int64) (int64, error) {
		reprocessed = append(reprocessed, id)
		return id, nil
	}}

	stale := seedReadyMatch(t, st, 1)   // never built under the encounter rule
	compute := seedReadyMatch(t, st, 2) // encounter build current, analysis behind
	current := seedReadyMatch(t, st, 3) // everything current
	if err := stampMatchLive(st, current); err != nil {
		t.Fatalf("stamp current: %v", err)
	}
	stampEncounterBuildLive(t, st, compute)

	res, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	want := RecomputeAllResult{Submitted: 1, Reprocessed: 1, Total: 2}
	if res != want {
		t.Fatalf("RecomputeAll = %+v, want %+v (stale encounter build → reprocess; analysis-behind → compute)", res, want)
	}
	if !slices.Equal(reprocessed, []int64{stale}) {
		t.Errorf("reprocess calls = %v, want [%d]", reprocessed, stale)
	}
	waitStamp(t, st, compute)
}

// A refused re-parse (the demo file is missing, say) is counted as skipped and
// the match stays behind for the next run.
func TestRecomputeAllCountsRefusedReprocessAsSkipped(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testrecomputeallrefusedreprocess.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := &AnalyticsService{st: st, reprocess: func(int64) (int64, error) {
		return 0, errors.New("demo file missing")
	}}
	id := seedReadyMatch(t, st, 1)
	res, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	if want := (RecomputeAllResult{Skipped: 1, Total: 1}); res != want {
		t.Fatalf("RecomputeAll = %+v, want %+v", res, want)
	}
	if stale, err := st.EncounterBuildStale(id); err != nil || !stale {
		t.Errorf("refused match EncounterBuildStale = %v, %v; want still stale", stale, err)
	}
}
