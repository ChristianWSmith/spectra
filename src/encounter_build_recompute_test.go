package main

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// stampEncounterBuildLive writes the match's EncounterBuild stamp under the
// live build fingerprint and the map's geometry hash, as a completed build does
// beside its rows. The live
// fingerprints are published first (the app does this at startup and on every
// rule save): a stamp is current only against a published fingerprint, so
// without it the match reads stale and the run would build its windows.
func stampEncounterBuildLive(t *testing.T, st *store.Store, matchID int64) {
	t.Helper()
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	fp, err := analytics.EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil {
		t.Fatalf("EncounterBuildFingerprint: %v", err)
	}
	m, err := st.GetMatch(matchID)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	// The stamp names the map's geometry hash too (encbuild.EncounterBuildRun).
	if err := st.PublishMapGeometryHash(m.Map, testMapGeometryHash); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}
	if err := st.WriteDerivation(matchID, store.EncounterBuildDerivation, fp+":"+testMapGeometryHash, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("stamp the encounter build: %v", err)
	}
}

// A stale encounter build is analysis like any other: its run takes only the
// compute slot (no machine work token), and the batch shows ONE steady
// spectra:encounter-build state for its stale members.
func TestRecomputeStaleEncounterBuildTakesNoBudgetToken(t *testing.T) {
	var r recomputeRunner
	r.useComputeLock(&sync.Mutex{})
	var mu sync.Mutex
	var events []EncounterBuildEvent
	slotHeld := map[int64]bool{}
	done := make(chan struct{}, 2)
	emit := func(name string, payload any) {
		switch name {
		case eventEncounterBuild:
			mu.Lock()
			events = append(events, payload.(EncounterBuildEvent))
			mu.Unlock()
		case eventAnalysisDone:
			done <- struct{}{}
		}
	}
	probe := func(id int64) error {
		// The run holds the slot, so a probe TryLock fails.
		acquired := r.gate().TryLock()
		if acquired {
			r.gate().Unlock()
		}
		mu.Lock()
		slotHeld[id] = !acquired
		mu.Unlock()
		return nil
	}
	submitted, _ := r.submitBatch([]int64{1, 2}, map[int64]bool{1: true}, emit, probe, nil)
	if submitted != 2 {
		t.Fatalf("submitted = %d, want 2", submitted)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("the stale batch did not finish")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !slotHeld[1] || !slotHeld[2] {
		t.Errorf("slot held = %v, want both runs under the compute slot", slotHeld)
	}
	want := []EncounterBuildEvent{{Active: true, Total: 1}, {Active: false}}
	if len(events) != len(want) || events[0] != want[0] || events[1] != want[1] {
		t.Errorf("encounter-build events = %+v, want %+v (one steady state per batch)", events, want)
	}
}

// A stale EncounterBuild stamp is no longer a re-parse: the match is queued for
// analysis (stale), and a missing analysis sidecar fails that match's run
// honestly instead of routing it anywhere else.
func TestRecomputeAllStaleEncounterBuildIsAnalysedNotReprocessed(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testrecomputeallstaleencounter.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	stale := seedReadyMatch(t, st, 1)
	res, err := as.RecomputeAll()
	if err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	if want := (RecomputeAllResult{Submitted: 1, Total: 1}); res != want {
		t.Fatalf("RecomputeAll = %+v, want %+v (a stale encounter build is analysed, never reprocessed)", res, want)
	}
	deadline := time.Now().Add(10 * time.Second)
	for as.rc.inFlight() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if as.rc.inFlight() != 0 {
		t.Fatal("the stale match's analysis did not finish")
	}
	if still, err := st.EncounterBuildStale(stale); err != nil || !still {
		t.Errorf("EncounterBuildStale after a failed build = %v, %v; want still stale", still, err)
	}
}
