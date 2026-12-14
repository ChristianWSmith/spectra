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

// Visibility analysis is budgeted (owner, 2026-12-14): a run whose
// encounter windows are stale takes ONE machine work token BEFORE the
// compute slot — it waits for the token while still QUEUED, holding no
// slot — and holds the token inside the compute. A current member of the
// same batch takes the slot and NO token, and the batch still shows ONE
// steady spectra:encounter-build state for its stale members.
func TestVisibilityRunTakesTokenBeforeComputeSlot(t *testing.T) {
	b := budget.New(1)
	b.SetHeadroom(0) // memory gate off — this pin is about the token, not the gate
	b.Acquire()      // a fake import holds the only token
	var r recomputeRunner
	r.useBudget(b)
	r.useComputeLock(&sync.Mutex{})

	var mu sync.Mutex
	var events []EncounterBuildEvent
	slotHeld := map[int64]bool{}
	tokenHeld := map[int64]bool{}
	started := 0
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
	closed := make(chan struct{})
	close(closed)
	probe := func(id int64) error {
		// The run holds the slot, so a probe TryLock fails; one that
		// acquires it was not held and must give it back.
		acquired := r.gate().TryLock()
		slot := !acquired
		if acquired {
			r.gate().Unlock()
		}
		// With one token: a free token grants at once (and must be handed
		// back), a held one fails on the closed channel.
		token := !b.AcquireWait(closed)
		if !token {
			b.Release()
		}
		mu.Lock()
		started++
		slotHeld[id] = slot
		tokenHeld[id] = token
		mu.Unlock()
		return nil
	}
	submitted, _ := r.submitBatch([]int64{1, 2}, map[int64]bool{1: true}, emit, probe, nil)
	if submitted != 2 {
		t.Fatalf("submitted = %d, want 2", submitted)
	}

	// The token-before-slot order: while the pool's only token is held by
	// the fake import, the stale run must wait as a QUEUED job — it never
	// reaches compute and never takes the slot (the reverse order would
	// hold the slot while parked in the pool's FIFO).
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if started != 0 {
		mu.Unlock()
		t.Fatalf("%d run(s) started while the pool's only token was held, want 0", started)
	}
	mu.Unlock()
	if !r.gate().TryLock() {
		t.Fatal("the compute slot is held while the only token is: the run took the slot before the token")
	}
	r.gate().Unlock()

	b.Release() // the import finishes — the stale run may now start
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
	if !tokenHeld[1] {
		t.Errorf("token held = %v, want the stale (visibility) run inside its token", tokenHeld)
	}
	if tokenHeld[2] {
		t.Errorf("token held = %v, want the current run to take no token", tokenHeld)
	}
	want := []EncounterBuildEvent{{Active: true, Total: 1}, {Active: false}}
	if len(events) != len(want) || events[0] != want[0] || events[1] != want[1] {
		t.Errorf("encounter-build events = %+v, want %+v (one steady state per batch)", events, want)
	}
}

// The single-match path (RecomputeAnalysis) marks a run as visibility
// only when its encounter windows are stale: inside the compute a stale
// run holds ONE token alongside the slot, a current run holds the slot
// and no token.
func TestSingleRunTakesTokenOnlyWhenVisibilityIsStale(t *testing.T) {
	b := budget.New(1)
	b.SetHeadroom(0)
	var r recomputeRunner
	r.useBudget(b)
	r.useComputeLock(&sync.Mutex{})

	closed := make(chan struct{})
	close(closed)
	var mu sync.Mutex
	slotHeld := map[int64]bool{}
	tokenHeld := map[int64]bool{}
	done := make(chan struct{}, 2)
	emit := func(name string, payload any) {
		if name == eventAnalysisDone {
			done <- struct{}{}
		}
	}
	probe := func(id int64) func() error {
		return func() error {
			acquired := r.gate().TryLock()
			if acquired {
				r.gate().Unlock()
			}
			token := !b.AcquireWait(closed)
			if !token {
				b.Release()
			}
			mu.Lock()
			slotHeld[id] = !acquired
			tokenHeld[id] = token
			mu.Unlock()
			return nil
		}
	}
	if !r.submit(1, true, emit, probe(1)) {
		t.Fatal("the stale submit was deduped")
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the visibility run did not finish")
	}
	if !r.submit(2, false, emit, probe(2)) {
		t.Fatal("the current submit was deduped")
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the current run did not finish")
	}
	mu.Lock()
	defer mu.Unlock()
	if !slotHeld[1] || !slotHeld[2] {
		t.Errorf("slot held = %v, want both runs under the compute slot", slotHeld)
	}
	if !tokenHeld[1] {
		t.Errorf("token held = %v, want the stale (visibility) run inside its token", tokenHeld)
	}
	if tokenHeld[2] {
		t.Errorf("token held = %v, want the current run to take no token", tokenHeld)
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
