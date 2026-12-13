package main

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// runSeen is what one run's compute saw: whether the compute slot was held and
// whether the budget token was held (against a budget of one, a held token
// makes AcquireWait on a closed channel fail).
type runSeen struct {
	slotHeld  bool
	tokenHeld bool
}

// stampEncounterBuildLive writes the match's EncounterBuild stamp under the
// live build fingerprint, as a completed build does beside its rows. The live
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
	if err := st.WriteDerivation(matchID, store.EncounterBuildDerivation, fp, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("stamp the encounter build: %v", err)
	}
}

// The encounter build is heavy: a stale match takes ONE budget token before the
// compute slot, and a current match takes none. Inside the compute the slot is
// held and, for a heavy run, the token is held too (the token-before-slot order).
func TestRecomputeRunnerTakesTokenOnlyForStaleEncounterBuilds(t *testing.T) {
	b := budget.New(1)
	var r recomputeRunner
	r.useBudget(b)
	r.useComputeLock(&sync.Mutex{})
	seen := map[int64]runSeen{}
	var mu sync.Mutex
	done := make(chan struct{}, 2)
	emit := func(name string, payload any) {
		if name == eventAnalysisDone {
			done <- struct{}{}
		}
	}
	closed := make(chan struct{})
	close(closed)
	probe := func(id int64) func() error {
		return func() error {
			// The run holds the slot, so a probe TryLock fails; one that
			// acquires it was not held and must give it back.
			acquired := r.gate().TryLock()
			slotHeld := !acquired
			if acquired {
				r.gate().Unlock()
			}
			// With one token: a free token grants at once, a held one fails on the closed channel.
			tokenHeld := !b.AcquireWait(closed)
			if !tokenHeld {
				b.Release()
			}
			mu.Lock()
			seen[id] = runSeen{slotHeld: slotHeld, tokenHeld: tokenHeld}
			mu.Unlock()
			return nil
		}
	}
	r.submit(1, true, emit, probe(1))
	<-done
	r.submit(2, false, emit, probe(2))
	<-done
	if got := seen[1]; !got.slotHeld || !got.tokenHeld {
		t.Errorf("stale run saw slot=%v token=%v, want both held", got.slotHeld, got.tokenHeld)
	}
	if got := seen[2]; !got.slotHeld || got.tokenHeld {
		t.Errorf("current run saw slot=%v token=%v, want slot held and no token", got.slotHeld, got.tokenHeld)
	}
}

// A stale EncounterBuild stamp is no longer a re-parse: the match is queued for
// analysis (heavy), and a missing analysis sidecar fails that match's run
// honestly instead of routing it anywhere else.
func TestRecomputeAllStaleEncounterBuildIsAnalysedNotReprocessed(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testrecomputeallstaleencounter.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := &AnalyticsService{st: st, budget: budget.New(1)}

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
