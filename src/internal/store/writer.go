package store

import (
	"context"
	"os"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The store's write path: every write funnels through one ordered
// writer (plan 4.1) whose goroutine owns s.db, and reads take the fence
// first (fenced.go) so no read observes a table with a pending op
// writing to it (plan 4.3). Until the write sites convert to ops with
// explicit table sets (step 2.8), inTx is the only enqueue path and its
// ops declare no tables — every caller still waits for its commit
// through the ticket, so behavior is unchanged for all of them.

// testWritebackEnv puts a store opened by a test into Manual mode when
// set to "manual": pending writes then apply only when a read fences on
// them. export_test.go's ManualWriteback sets it; the plan's full-suite
// second pass (step 5.9) uses the same switch.
const testWritebackEnv = "SPECTRA_TEST_WRITEBACK"

// writebackMode selects the writer's mode at Open.
func writebackMode() writeback.Mode {
	if os.Getenv(testWritebackEnv) == "manual" {
		return writeback.Manual
	}
	return writeback.Deferred
}

// enqueue puts one op on the store's writer and returns its ticket. It
// is the store's only write admission: the writer goroutine becomes the
// only thing that begins transactions on s.db for these paths (the
// direct s.db.Begin sites convert in step 2.8).
func (s *Store) enqueue(op writeback.Op) (writeback.Ticket, error) {
	return s.w.Enqueue(op)
}

// Fence waits until every pending op acknowledged before this call whose
// declared Writes overlap tables has resolved — applied, dropped, or
// superseded with its replacement resolved (plan 4.3, 4.8). It is
// exported for the file side-effect audit (step 2.11) and later phases;
// reads reach it through the fenced helpers in fenced.go. While Open is
// still running — before the writer exists — there are no pending ops,
// so the fence resolves at once.
func (s *Store) Fence(ctx context.Context, tables ...string) error {
	if s.w == nil {
		return nil
	}
	return s.w.Fence(ctx, tables, nil)
}
