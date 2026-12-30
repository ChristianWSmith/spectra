package analytics

// The derivation-stamp contract of ComputeContextDeferCareer/ComputeForBatch (the DERIVATION
// STAMPS note on ComputeContextDeferCareer): a successful pass leaves the match current for
// every stamp-checked derivation — including the zero-round no-op — and a
// pass that fails mid-way leaves only the derivations whose replaces
// committed, so the match reads behind and stays retryable.

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// stampCfg is a valid rules input. The fingerprints depend on the rule
// values alone — a derivation's declared inputs — so one config stands in
// for all of these tests.
func stampCfg() Config {
	return Config{TradeWindowS: 5, Buy: testBuy(20000, 10000)}
}

// seedStampedMatch stores tradeFixture under a unique path/sha and publishes
// the live fingerprints the pass's stamps must equal, then returns the store
// + match id.
func seedStampedMatch(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "seedstampedmatch.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fps, err := Fingerprints(stampCfg())
	if err != nil {
		t.Fatalf("Fingerprints: %v", err)
	}
	if err := st.PublishFingerprints(fps); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	em := tradeFixture()
	em.Match.Path = "/d/compute-stamp.dem"
	em.Match.SHA256 = "sha-compute-stamp"
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// Import writes the encounter windows and their EncounterBuild stamp;
	// ComputeContextDeferCareer never does, so the fixture stands in for the import step.
	if err := saveEncounterWindowsForTest(st, id, nil, fps[store.EncounterBuildDerivation]); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	// The talk segment step runs beside the import the same way: it writes its stamp
	// (no rows: the fixture has no voice facts) before the compute pass.
	if err := st.WriteDerivation(id, store.CommSegmentsDerivation, fps[store.CommSegmentsDerivation], []models.CommSegment(nil),
		store.Stamped(store.ReplaceCommSegmentsTx)); err != nil {
		t.Fatalf("WriteDerivation(CommSegments): %v", err)
	}
	// The behind facet only counts ready matches — the state the analyze
	// stage leaves the match in.
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	return st, id
}

// stampsCurrent is the recompute-completion signal: the behind facet's
// answer for one match — ready AND carrying no stamp that is stale against
// the published analysis fingerprints (store.MatchListFilter.Behind, the
// predicate the library list counts with).
func stampsCurrent(t *testing.T, st *store.Store, id int64) bool {
	t.Helper()
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch(%d): %v", id, err)
	}
	if m.Status != models.StatusReady {
		return false
	}
	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind): %v", err)
	}
	for _, row := range behind {
		if row.ID == id {
			return false
		}
	}
	return true
}

// TestComputeLeavesMatchCurrent: a fresh successful compute stamps every
// derivation the freshness check reads, so the match reads current — the
// value the behind facet and the read gate compare against.
func TestComputeLeavesMatchCurrent(t *testing.T) {
	st, id := seedStampedMatch(t)

	if stampsCurrent(t, st, id) {
		t.Fatal("match current before compute, want behind (never analyzed)")
	}
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after a successful compute, want current")
	}
	// The batch twin stamps identically (it differs only in the career
	// rebuild — see TestRecomputeAllResolvesBehindSet for the batch's
	// single-rebuild wiring).
	if err := ComputeForBatch(st, id, stampCfg()); err != nil {
		t.Fatalf("ComputeForBatch: %v", err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after a successful batch compute, want current")
	}
}

// TestComputeZeroRoundNoOpLeavesMatchCurrent: a match with no extracted
// rounds is a no-op (not an error) but ComputeContextDeferCareer DID run under the live
// fingerprints — it must stamp, otherwise such matches are "behind" forever
// and every re-run-all churns them again.
func TestComputeZeroRoundNoOpLeavesMatchCurrent(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "testcomputezeroroundnoopstamps.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fps, err := Fingerprints(stampCfg())
	if err != nil {
		t.Fatalf("Fingerprints: %v", err)
	}
	if err := st.PublishFingerprints(fps); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	// Bare lifecycle row: no extract, no rounds, status queued.
	id, err := st.CreateMatchRow("/d/bare.dem", "sha-compute-bare", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	// Import's EncounterBuild stamp (zero windows still stamp); ComputeContextDeferCareer never writes it.
	if err := saveEncounterWindowsForTest(st, id, nil, fps[store.EncounterBuildDerivation]); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	// The talk segment step runs beside the import the same way: it writes its stamp
	// (no rows: the fixture has no voice facts) before the compute pass.
	if err := st.WriteDerivation(id, store.CommSegmentsDerivation, fps[store.CommSegmentsDerivation], []models.CommSegment(nil),
		store.Stamped(store.ReplaceCommSegmentsTx)); err != nil {
		t.Fatalf("WriteDerivation(CommSegments): %v", err)
	}
	if stampsCurrent(t, st, id) {
		t.Fatal("match current before compute, want behind (never analyzed)")
	}
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer(zero rounds): %v", err)
	}
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after a zero-round compute, want current")
	}
}

// TestComputeFailureLeavesMatchBehind: a pass that dies AFTER some replaces
// already committed must leave the match NOT current (a failed
// compute stays behind → retryable): the derivations past the failure never
// stamp. The reachable mid-pass failure is
// forced by dropping utility_events through a second connection — the
// store holds a single connection, and tests elsewhere (query, metrics,
// library) already open a raw second handle to the same file.
func TestComputeFailureLeavesMatchBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stamp.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fps, err := Fingerprints(stampCfg())
	if err != nil {
		t.Fatalf("Fingerprints: %v", err)
	}
	if err := st.PublishFingerprints(fps); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	em := tradeFixture()
	em.Match.Path = "/d/compute-fail.dem"
	em.Match.SHA256 = "sha-compute-fail"
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// SaveExtracted returns at the acknowledgement and its apply DELETES the
	// match's child rows — utility_events among them (store.childTables).
	// The drop below must not race that apply: in Manual mode the seed's
	// op is still pending here, so without this fence it would be the
	// first thing to touch the dropped table — the writer would halt in
	// the SEED, before any derivation ran, and the failure would not be
	// mid-pass at all. Settling first is what makes the injected failure
	// land on the pass's own writes, where the assertion below looks.
	if err := st.Fence(context.Background(), "utility_events"); err != nil {
		t.Fatalf("fence after SaveExtracted: %v", err)
	}

	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db2, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("second connection: %v", err)
	}
	if _, err := db2.Exec(`DROP TABLE utility_events`); err != nil {
		t.Fatalf("drop utility_events: %v", err)
	}
	if err := db2.Close(); err != nil {
		t.Fatalf("close second connection: %v", err)
	}

	err = ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil)
	if err == nil {
		// The import fences a deferred pass's derivations before it flips the
		// match ready (library.go analyze); that fence is what surfaces the
		// dropped utility write.
		err = FenceMatchDerivations(context.Background(), st, []int64{id})
	}
	if err == nil {
		t.Fatal("ComputeContextDeferCareer succeeded with utility_events dropped, want an error")
	}
	// The pass got PAST several replaces before dying (they commit per
	// table) — proof the failure was mid-pass, not at the first write.
	classes, _, err := st.GetRoundClasses(id)
	if err != nil {
		t.Fatalf("GetRoundClasses: %v", err)
	}
	if len(classes) == 0 {
		t.Fatal("no classifications written — the failure was not mid-pass")
	}
	// …and the derivations past the failure never stamped, so the match
	// still reads behind.
	if stampsCurrent(t, st, id) {
		t.Fatal("match current after a failed compute, want behind (retryable)")
	}
}
