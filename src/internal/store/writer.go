package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The store's write path: every write funnels through one ordered
// writer (plan 4.1) whose goroutine owns s.db, and reads take the fence
// first (fenced.go) so no read observes a table with a pending op
// writing to it (plan 4.3). Every write site is an op with an explicit
// table set (step 2.8), so enqueue is the only admission and runOp the
// only way a caller waits for its own commit.

// testWritebackEnv puts a store opened by a test into Manual mode when
// set to "manual": pending writes then apply only when a read fences on
// them. export_test.go's ManualWriteback sets it; the plan's full-suite
// second pass (step 5.9) uses the same switch.
const testWritebackEnv = "SPECTRA_TEST_WRITEBACK"

// writebackMode selects the writer's mode at Open.
//
// Test builds only: testing.Testing() is true under `go test` and false
// in every shipped binary, so a production process that happens to carry
// SPECTRA_TEST_WRITEBACK can never enter Manual mode (writes would then
// apply only when a read fences on them). Every test seam reads
// testing.Testing() first — crashinject.go, the audit hook, store.go's
// synchronous(NORMAL) pragma — and this one follows the same rule.
// storetest.ManualWriteback and export_test.go's ManualWriteback both
// set the switch from inside a test, where the guard is true.
func writebackMode() writeback.Mode {
	if testing.Testing() && os.Getenv(testWritebackEnv) == "manual" {
		return writeback.Manual
	}
	return writeback.Deferred
}

// enqueue puts one op on the store's writer and returns its ticket. It
// is the store's only write admission: the writer goroutine is the only
// thing that begins transactions on s.db.
//
// Two bookkeeping steps ride the admission (both are no-ops outside the
// cases they name): the test fault-injection seam may swap the apply of a
// selected Derived op for one that fails (faultinject.go), and the
// chaining tenants' tickets are remembered for their chain fences
// (chainfence.go).
func (s *Store) enqueue(op writeback.Op) (writeback.Ticket, error) {
	// The test fault-injection seam may swap this op's apply for one that
	// fails (faultinject.go); it reports nothing the caller needs here —
	// a selected op surfaces as ErrDropped through Wait/FenceOps.
	dropFaultHit(&op)
	tk, err := s.w.Enqueue(op)
	if err == nil {
		s.chainTix.remember(op, tk)
	}
	return tk, err
}

// runOp admits op on the store's writer and waits for it: the op is
// applied before runOp returns, so a converted write site keeps the
// synchronous behavior its direct write had (plan 4.1, step 2.8). The
// apply's OWN error is what the caller gets — the error it matched on
// before the conversion (ErrNotFound, a unique-constraint failure) — and
// only when no apply ran does the writer's outcome (a seal, a drop, a
// halt) wear through, labeled with the op's tenant.
//
// The writer exists before the first runOp Open makes (store.go), so
// there is no path that applies an op on the write handle directly —
// enqueue is always the writer's queue.
func (s *Store) runOp(op writeback.Op) error {
	// Fail closed: a Durable write's validation and its enqueue must be
	// one critical section (plan 4.5 item 1), which only admit gives —
	// and cmd/applycheck rejects a Durable construction outside an admit
	// callback, so this is the backstop for a path the analyzer cannot
	// see (a Durable op built into a variable first).
	if op.Class == writeback.ClassDurable {
		return fmt.Errorf("%s: a durable write must be admitted through admit, not runOp", op.Tenant)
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

// Fence waits until every pending op acknowledged before this call whose
// declared Writes overlap tables has resolved — applied, dropped, or
// superseded with its replacement resolved (plan 4.3, 4.8). It is
// exported for the file side-effect audit (step 2.11) and later phases;
// reads reach it through the fenced helpers in fenced.go. The nil-writer
// guard is defensive: a Store with no writer has no queue, so nothing can
// be pending and the fence resolves at once.
func (s *Store) Fence(ctx context.Context, tables ...string) error {
	if s.w == nil {
		return nil
	}
	return s.w.Fence(ctx, tables, nil)
}
