package store

import (
	"context"
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestFenceCareerRollupReportsDroppedRebuild pins the career chain the
// derived-drop differential test found (plan §4.4): a metric statement
// that reads the rollup must not run over a rollup whose rebuild was
// dropped — the fence reports ErrDropped, keeps reporting it (the kept
// ticket is restored, so a producer that retries refuses again), and a
// successful rebuild clears the refusal. A statement that does not read
// the rollup is not fenced at all.
func TestFenceCareerRollupReportsDroppedRebuild(t *testing.T) {
	s := mustOpenMemory(t)
	// Drops are armed after Open: the baseline schema and the touched
	// backfill are infrastructure, not this test's subject.
	t.Setenv(testDropEnv, careerRebuildOp)
	const careerStmt = `SELECT pc.longest_win_streak FROM player_career pc WHERE pc.steam_id = :steam_id`

	if err := s.RebuildCareerFor([]string{"F1"}); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
	err := s.FenceCareerRollup(context.Background(), careerStmt)
	if !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("fence after a dropped rebuild = %v, want ErrDropped", err)
	}
	// The refusal is not consumed: a later compute of the same unit must
	// keep refusing until a new rebuild lands, or it would store values
	// fresh over the lost write on its second attempt.
	if err := s.FenceCareerRollup(context.Background(), careerStmt); !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("second fence = %v, want ErrDropped (the kept ticket must survive the first report)", err)
	}
	// A statement that does not read the rollup is never fenced.
	if err := s.FenceCareerRollup(context.Background(), `SELECT COUNT(*) FROM events`); err != nil {
		t.Fatalf("fence of a statement that does not read the rollup = %v, want nil", err)
	}
	// A successful rebuild replaces the dropped ticket: the fence passes
	// and the compute may run.
	t.Setenv(testDropEnv, "")
	if err := s.RebuildCareerFor([]string{"F1"}); err != nil {
		t.Fatalf("RebuildCareerFor(success): %v", err)
	}
	if err := s.FenceCareerRollup(context.Background(), careerStmt); err != nil {
		t.Fatalf("fence after a successful rebuild = %v, want nil", err)
	}
}
