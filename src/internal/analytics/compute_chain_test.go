package analytics

// The §4.4 chaining tests (write-back plan 6.8): a producer that writes
// and then reads back what it wrote must STOP with ErrDropped when that
// write was dropped, instead of building on the rows it never replaced
// and stamping its result fresh. Each test runs the real pass in Manual
// mode with one injected drop (storetest.DropOps) and asserts two things:
// the pass returns an error wrapping writeback.ErrDropped, and the
// dependent step stamped NOTHING.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// manualWriteback and dropOps are this package's twins of
// storetest.ManualWriteback / storetest.DropOps: storetest imports
// analytics (its stamp helper), so an in-package test here cannot import
// it back. The environment keys are the ones store/writer.go's
// testWritebackEnv and store/faultinject.go's testDropEnv read.
func manualWriteback(t *testing.T) { t.Setenv("SPECTRA_TEST_WRITEBACK", "manual") }

func dropOps(t *testing.T, selector string) { t.Setenv("SPECTRA_TEST_DROP_OPS", selector) }

// seedChainMatch is the chain tests' fixture: a bare lifecycle match,
// ready under the published fingerprints with an encounter-build stamp
// (the shape TestComputeZeroRoundNoOpLeavesMatchCurrent uses) — enough
// for a full pass to run every stamp with no extract behind it.
func seedChainMatch(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chain.db"))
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
	id, err := st.CreateMatchRow("/d/chain.dem", "sha-chain", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	if err := saveEncounterWindowsForTest(st, id, nil, fps[store.EncounterBuildDerivation]); err != nil {
		t.Fatalf("saveEncounterWindowsForTest: %v", err)
	}
	return st, id
}

// chainDrop selects one derivation write of the fixture match for
// injection: the tenant is store.DerivationOp, the key "<match>:<name>".
func chainDrop(id int64, derivation string) string {
	return fmt.Sprintf("%s:%d:%s", store.DerivationOp, id, derivation)
}

// assertNothingStamped fails when any stamp-checked derivation other than
// the fixture's own encounter-build stamp landed: the producer must stop
// and stamp nothing downstream of the dropped write.
func assertNothingStamped(t *testing.T, st *store.Store, id int64, except ...string) {
	t.Helper()
	for _, name := range computeStampedNames() {
		if name == store.EncounterBuildDerivation || contains(except, name) {
			continue
		}
		if _, ok, err := st.DerivationStamp(id, name); err != nil {
			t.Fatalf("DerivationStamp(%s): %v", name, err)
		} else if ok {
			t.Errorf("derivation %s stamped after an upstream write was lost", name)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// TestComputeStopsWhenRoundAttributionWriteDrops: RoundAttribution is
// written first and every later read of events.round sees the attributed
// rounds. A lost attribution stops the pass before ANY of its stamps.
func TestComputeStopsWhenRoundAttributionWriteDrops(t *testing.T) {
	manualWriteback(t)
	st, id := seedChainMatch(t)
	dropOps(t, chainDrop(id, "RoundAttribution"))

	err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil)
	if !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("compute with a dropped attribution = %v, want ErrDropped", err)
	}
	if !strings.Contains(err.Error(), "attribute") {
		t.Fatalf("error %q does not name the attribution step", err)
	}
	assertNothingStamped(t, st, id)
}

// TestComputeStopsWhenEncounterBuildWriteDrops: the windows the step
// before this pass wrote are AimFacts's input. The pass fences them
// FIRST, so a lost windows write stops it before anything is stamped.
func TestComputeStopsWhenEncounterBuildWriteDrops(t *testing.T) {
	manualWriteback(t)
	st, id := seedChainMatch(t)
	dropOps(t, chainDrop(id, store.EncounterBuildDerivation))
	// A fresh windows write under the selector: the fixture's own write
	// already applied when SetMatchStatus drove the queue.
	if err := st.WriteDerivation(id, store.EncounterBuildDerivation, "dropped", struct{}{}, store.Stamped[struct{}](nil)); err != nil {
		t.Fatalf("WriteDerivation(EncounterBuild): %v", err)
	}

	err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil)
	if !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("compute with a dropped windows write = %v, want ErrDropped", err)
	}
	if !strings.Contains(err.Error(), "encounter windows") {
		t.Fatalf("error %q does not name the encounter windows", err)
	}
	assertNothingStamped(t, st, id)
}

// TestComputeStopsWhenAimFactsWriteDrops: AimRules' statements read the
// AimFacts rows the stamp just wrote, so a lost aim-facts write stops the
// pass at the AimRules fence and AimRules stamps nothing.
func TestComputeStopsWhenAimFactsWriteDrops(t *testing.T) {
	manualWriteback(t)
	st, id := seedChainMatch(t)
	dropOps(t, chainDrop(id, "AimFacts"))

	err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil)
	if !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("compute with a dropped aim-facts write = %v, want ErrDropped", err)
	}
	if !strings.Contains(err.Error(), "aim rules") {
		t.Fatalf("error %q does not name the aim rules", err)
	}
	if _, ok, err := st.DerivationStamp(id, "AimRules"); err != nil || ok {
		t.Fatalf("AimRules stamped after its input was lost (ok=%v, err=%v)", ok, err)
	}
}

// careerRebuildForTest is the caller-owned career rebuild that
// ComputeContextDeferCareer hands back (compute.go's compute runs the same
// two steps when it owns the rebuild): fence the match's derivations, then
// rebuild the players' career rows. A fence failure names the career rebuild.
func careerRebuildForTest(ctx context.Context, st *store.Store, id int64) error {
	if err := FenceMatchDerivations(ctx, st, []int64{id}); err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	if err := st.RebuildCareerForMatches([]int64{id}); err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	return nil
}

// TestComputeStopsWhenCareerInputDerivationDrops: the career rollup
// folds the derivations this pass wrote (player_stats.won is TeamSides's
// output). A lost derivation write stops the rebuild — the chain fence
// resolves the kept ticket even though an earlier fence already drove
// the dropped op out of the writer's queue. The fixture has players, so
// a rebuild that ran WOULD have written their career rows: none exist.
func TestComputeStopsWhenCareerInputDerivationDrops(t *testing.T) {
	manualWriteback(t)
	st, id := seedStampedMatch(t)
	dropOps(t, chainDrop(id, "TeamSides"))

	err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil)
	if err == nil {
		// The deferred pass has no rollup of its own: the caller's explicit
		// rebuild (the same fence + rebuild compute runs) is what must stop.
		err = careerRebuildForTest(context.Background(), st, id)
	}
	if !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("compute with a dropped TeamSides write = %v, want ErrDropped", err)
	}
	if !strings.Contains(err.Error(), "career") {
		t.Fatalf("error %q does not name the career rebuild", err)
	}
	if _, err := st.GetCareer("A"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("career row for A after a lost derivation write = %v, want ErrNotFound (the rollup stopped)", err)
	}
}
