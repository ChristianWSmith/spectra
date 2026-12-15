package store

import (
	"context"
	"database/sql"
	"fmt"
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

// runOp admits op on the store's writer and waits for it: the op is
// applied before runOp returns, so a converted write site keeps the
// synchronous behavior its direct write had (plan 4.1, step 2.8). The
// apply's OWN error is what the caller gets — the error it matched on
// before the conversion (ErrNotFound, a unique-constraint failure) — and
// only when no apply ran does the writer's outcome (a seal, a drop, a
// halt) wear through, labeled with the op's tenant.
//
// While Open is still running — the restart repair, before the writer
// exists — there is no queue to admit on: the op applies synchronously
// on the write handle (runOpNow), which is the repair's own path.
func (s *Store) runOp(op writeback.Op) error {
	if s.w == nil {
		return s.runOpNow(op)
	}
	apply := op.Apply
	var applyErr error
	// The wrapper records the apply's error for the caller. It wraps the
	// op AFTER the Derived/Durable call site, so nothing about the named
	// apply changes (applycheck) and the payload still carries every
	// input; the writer resolves the ticket after this closure returns,
	// so reading applyErr after Wait is ordered after the apply.
	op.Apply = func(tx *sql.Tx, payload any) error {
		applyErr = apply(tx, payload)
		return applyErr
	}
	tk, err := s.enqueue(op)
	if err != nil {
		return fmt.Errorf("%s: %w", op.Tenant, err)
	}
	if werr := tk.Wait(); werr != nil && applyErr == nil {
		return fmt.Errorf("%s: %w", op.Tenant, werr)
	}
	return applyErr
}

// runOpNow applies op on the write handle in its own transaction: the
// path Open's restart repair takes, before the writer exists (nothing
// else can be pending yet, so there is no ordering to give up).
func (s *Store) runOpNow(op writeback.Op) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("%s: %w", op.Tenant, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := op.Apply(tx, op.Payload); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: %w", op.Tenant, err)
	}
	return nil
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
