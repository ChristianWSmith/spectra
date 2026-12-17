package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// WriterPoolStats reports the pool statistics of the store's one write
// handle (s.db): the single connection every read and write in this package
// queues on. The writer-contention probe (contention_test.go, this
// package's external test) records WaitCount and WaitDuration from it as
// its baseline. It lives in export_test.go on purpose: a helper reachable
// only from tests must not sit in a production file, where the dead-code
// scan classifies it as test-only (failing), and export_test.go is
// compiled only into this package's test binary.
func (s *Store) WriterPoolStats() sql.DBStats { return s.db.Stats() }

// ManualWriteback puts every store this test opens into Manual mode: a
// pending write applies only when a read fences on it or its ticket
// waits, which is how a test observes the fence holding a write back.
// It sets the SPECTRA_TEST_WRITEBACK switch Open reads (the same switch
// the plan's full-suite second pass uses); t.Setenv restores it.
func ManualWriteback(t testing.TB) { t.Setenv(testWritebackEnv, "manual") }

// runOpSync is runOp's synchronous shape, kept for tests only (plan §7
// step 8.1 moved the wait out of production): it admits the op and then
// FENCES on the op's write tables, so the op has applied before this
// returns and a fixture's follow-up read sees it — the same contract
// runOp had before the wait retired, through the sanctioned primitive
// (a fence, never Ticket.Wait, which now lives in writeback's test
// binary). The apply's error is what comes back: the wrapper captures it
// before the writer resolves the ticket, and the fence's wait on that
// ticket orders this read after the apply. An op with no declared
// writes fences on every table (writeback.AllTables), so a read-shaped
// test op is still settled.
func (s *Store) runOpSync(op writeback.Op) error {
	if op.Class == writeback.ClassDurable {
		return fmt.Errorf("%s: a durable write must be admitted through admit, not runOpSync", op.Tenant)
	}
	apply := op.Apply
	var applyErr error
	// The wrapper wraps the op AFTER the Derived call site, so nothing
	// about the named apply changes (applycheck) and the payload still
	// carries every input; the writer resolves the ticket after this
	// closure returns, so reading applyErr after the fence is ordered
	// after the apply (resolution takes the writer's mutex, which this
	// fence takes too).
	op.Apply = func(tx *sql.Tx, payload any) error {
		applyErr = apply(tx, payload)
		return applyErr
	}
	if _, err := s.enqueue(op); err != nil {
		return fmt.Errorf("%s: %w", op.Tenant, err)
	}
	tables := op.Writes
	if len(tables) == 0 {
		tables = []string{writeback.AllTables}
	}
	if werr := s.Fence(context.Background(), tables...); werr != nil && applyErr == nil {
		return fmt.Errorf("%s: %w", op.Tenant, werr)
	}
	return applyErr
}
