package writeback

import (
	"errors"
	"log"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// The COMMIT-fault seam (write-back plan 7, step 3.10): a test-build
// hook that wraps the writer's commit so one table can pin every outcome
// a real COMMIT can have — committed-then-error, rolled-back-then-error,
// the three BUSY classifications and the marker failures — against both
// the writer's behaviour and the state a restart finds. SPECTRA_TEST_
// COMMIT_FAULT names the fault (and optionally the batch it targets);
// SPECTRA_TEST_MARKER_READ_FAULT independently fails the BUSY path's
// marker read, so the three BUSY outcomes are testable independently of
// how the commit itself was faked (plan 3.10's note).
//
// The seams follow crashinject.go exactly: testing.Testing() first (one
// bool read in a shipped binary), then the keyed env read. Everything
// below that guard is unreachable outside a test binary, so the fault
// choreography — rollback instead of commit, marker rows deleted or
// moved in their own committed transactions, synthetic driver errors —
// costs production nothing.
//
// Relation to crashinject.go's CrashInsideCommit (plan 5.9): that seam
// stops the PROCESS while tx.Commit runs — a kill at a point no
// synchronous stop can model — and never changes what the commit
// returns. This seam does the opposite: the process lives, the commit's
// real outcome is faked (COMMIT runs, or ROLLBACK runs instead), and
// the error the writer classifies is synthetic. They are independent
// env keys and may be armed separately; a test never arms both at once.

// The fault kinds (plan 3.10's COMMIT-fault table). Each models one
// possible outcome of a batch's commit and pins the writer's behaviour
// plus the state a restart finds.
type commitFaultKind int

const (
	// commitFaultNone is "no fault armed": the commit runs normally.
	commitFaultNone commitFaultKind = iota
	// committedButErr: COMMIT runs and succeeds, but the writer is
	// handed a synthetic SQLITE_IOERR_FSYNC — the post-crash view of a
	// WAL sync failure, where the frames may be on disk.
	committedButErr
	// rolledBackErr: ROLLBACK instead of commit, synthetic
	// SQLITE_IOERR — the in-process view of the same sync failure.
	rolledBackErr
	// busyRolledBack: ROLLBACK, synthetic SQLITE_BUSY — the marker
	// reads the previous batch's value, so the writer retries its ops
	// individually, in order.
	busyRolledBack
	// busyButCommitted: COMMIT succeeds, synthetic SQLITE_BUSY — the
	// marker reads this batch's value, so it is marked applied with no
	// retry.
	busyButCommitted
	// busyMarkerReadFails: ROLLBACK, synthetic SQLITE_BUSY, and the
	// marker read returns an injected error — the outcome was never
	// established, so the writer halts having retried nothing.
	busyMarkerReadFails
	// busyMarkerMissing: ROLLBACK, synthetic SQLITE_BUSY, and the
	// marker row is deleted in its own committed transaction — the
	// marker read finds no row and the writer halts.
	busyMarkerMissing
	// busyMarkerUnexpected: ROLLBACK, synthetic SQLITE_BUSY, and the
	// marker is moved to a value that is neither this batch's nor
	// prevBatchSeq — the three-way decision matches neither branch and
	// the writer halts.
	busyMarkerUnexpected
	// markerUpdateZeroRows: the marker row is deleted in its own
	// committed transaction BEFORE the batch begins, so the batch's own
	// marker UPDATE affects zero rows — an integrity failure: the batch
	// rolls back and halts with no synthetic commit error at all.
	markerUpdateZeroRows
)

// The environment keys the two hooks are armed through (the storetest
// pattern for SPECTRA_TEST_* keys: the strings live here and tests
// spell them through these consts).
const (
	// CommitFaultEnv arms the commit fault: "<kind>" for the next
	// batch, or "<kind>:<batchSeq>" to fire only on the batch whose
	// marker seq matches. An optional "#<nonce>" suffix is ignored by
	// the parser and exists so two armings of the same kind are never
	// the same env string (see commitFaultState).
	CommitFaultEnv = "SPECTRA_TEST_COMMIT_FAULT"
	// MarkerReadFaultEnv independently fails the BUSY path's marker
	// read while set: the classification then never establishes the
	// outcome and the writer halts without retrying.
	MarkerReadFaultEnv = "SPECTRA_TEST_MARKER_READ_FAULT"
)

// commitFaultState tracks the one-shot arming: the hook fires once per
// distinct env value, so a retry batch after a BUSY rollback cannot
// fault again (that would loop forever), while a later test re-arms by
// setting a NEW value (the "#<nonce>" suffix). Keyed parse, like
// store/faultinject.go's dropFault.
var commitFaultState struct {
	mu     sync.Mutex
	env    string
	fired  bool
	target uint64 // 0 = any batch
	kind   commitFaultKind
}

// parseCommitFault splits "<kind>[:<batchSeq>][#<nonce>]". ok is false
// for an empty or unrecognised value — the hook then behaves as disarmed
// (the same silent no-op crashinject takes for a mismatched point; the
// test's behaviour assertions fail loudly if a kind name was mistyped).
func parseCommitFault(v string) (kind commitFaultKind, target uint64, ok bool) {
	spec, _, _ := strings.Cut(v, "#") // nonce is state-keying only
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return commitFaultNone, 0, false
	}
	name, rest, hasTarget := strings.Cut(spec, ":")
	if hasTarget {
		n, err := strconv.ParseUint(rest, 10, 64)
		if err != nil {
			return commitFaultNone, 0, false
		}
		target = n
	}
	switch name {
	case "committedButErr":
		kind = committedButErr
	case "rolledBackErr":
		kind = rolledBackErr
	case "busyRolledBack":
		kind = busyRolledBack
	case "busyButCommitted":
		kind = busyButCommitted
	case "busyMarkerReadFails":
		kind = busyMarkerReadFails
	case "busyMarkerMissing":
		kind = busyMarkerMissing
	case "busyMarkerUnexpected":
		kind = busyMarkerUnexpected
	case "markerUpdateZeroRows":
		kind = markerUpdateZeroRows
	default:
		return commitFaultNone, 0, false
	}
	return kind, target, true
}

// commitFault is the hook that wraps a batch's commit (plan 3.10). It
// returns the fault the batch's commit must model, or commitFaultNone.
// One-shot per armed env value: the value is re-read on every call (the
// crashinject shape), and a value that changed — including to "" —
// re-arms. It is consulted ONCE per batch, before BEGIN, which is the
// only point markerUpdateZeroRows can model its "deleted before a batch
// begins" precondition: the batch's own transaction could not run a
// competing committed transaction while it holds the write lock. The
// returned kind is executed at the commit site for every other kind.
//
// batchSeq is the batch's planned marker seq (its last entry's seq); a
// savepoint failure that ends the batch early makes the actual marker
// seq smaller, which only matters for the ":<batchSeq>" targeting form
// (tests that target arm a batch whose applies all succeed).
func commitFault(batchSeq uint64) commitFaultKind {
	if !testing.Testing() {
		return commitFaultNone // one bool read in production
	}
	v := os.Getenv(CommitFaultEnv)
	commitFaultState.mu.Lock()
	defer commitFaultState.mu.Unlock()
	if v != commitFaultState.env {
		commitFaultState.env = v
		commitFaultState.fired = false
		commitFaultState.target = 0
		commitFaultState.kind = commitFaultNone
	}
	if v == "" || commitFaultState.fired {
		return commitFaultNone
	}
	kind, target, ok := parseCommitFault(v)
	if !ok {
		return commitFaultNone
	}
	if target != 0 && target != batchSeq {
		return commitFaultNone // wrong batch: stay armed
	}
	commitFaultState.fired = true
	commitFaultState.target = target
	commitFaultState.kind = kind
	return kind
}

// markerReadFault is the plan's separate marker-read hook: it returns
// an injected failure for the BUSY path's marker read when the armed
// commit kind is busyMarkerReadFails (the table's row: ROLLBACK,
// synthetic SQLITE_BUSY, and the marker read then fails), OR whenever
// SPECTRA_TEST_MARKER_READ_FAULT is set on its own — the note's point
// that the marker-read hook is separate from the commit hook: the three
// BUSY outcomes (this batch's seq / prevBatchSeq / failure) are then
// testable independently of how the commit itself was faked. Unlike
// commitFault it is level-triggered, not one-shot: a failed marker read
// always halts the writer, so there is no second read to over-fire on.
func markerReadFault(kind commitFaultKind) error {
	if !testing.Testing() {
		return nil // one bool read in production
	}
	if kind == busyMarkerReadFails {
		return errors.New("injected marker read failure (busyMarkerReadFails)")
	}
	if os.Getenv(MarkerReadFaultEnv) == "" {
		return nil
	}
	return errors.New("injected marker read failure (SPECTRA_TEST_MARKER_READ_FAULT)")
}

// deleteMarkerRowForFault performs markerUpdateZeroRows' precondition —
// the marker row gone in its OWN committed transaction (an autocommit
// DELETE, nothing to roll back with) before the batch begins. It runs
// while the pool is free: the caller has not begun the batch yet. Only
// reachable with a fault armed, hence test builds only.
func (w *Writer) deleteMarkerRowForFault() {
	if _, err := w.db.Exec(`DELETE FROM writeback_applied WHERE id = 1`); err != nil {
		logFault("delete the marker row", err)
	}
}

// applyMarkerFaultSideEffect performs the marker manipulation of the two
// BUSY kinds whose fault includes one: the row deleted (missing) or
// moved to a value that is neither this batch's nor prevBatchSeq
// (unexpected). It runs after the batch's transaction is over — rolled
// back, so its own write lock is gone and the pool's connection is free
// — and before the marker read the fault exists to influence. Each is
// its own committed transaction (autocommit), exactly as the plan's
// table describes.
func (w *Writer) applyMarkerFaultSideEffect(kind commitFaultKind) {
	switch kind {
	case busyMarkerMissing:
		w.deleteMarkerRowForFault()
	case busyMarkerUnexpected:
		// A value below every un-applied record's seq: every Durable
		// record at or below prevBatchSeq is applied (covered by
		// durable_seq). The value may name a seq no batch committed (a
		// Derived op dropped before its batch leaves no record), which
		// the prefix property test allows for exactly this value. So
		// prevBatchSeq-1 can never make the next Open's
		// durable<seq<=batch consistency check refuse — the restart
		// must replay, not refuse (plan 3.10's row). It is
		// neither this batch's marker seq (larger) nor prevBatchSeq by
		// construction. prevBatchSeq is 0 only before any batch
		// committed; 0 would equal prevBatchSeq and classify as a plain
		// rollback, so tests warm up a batch first (asserted there).
		w.mu.Lock()
		prev := w.prevBatchSeq
		w.mu.Unlock()
		val := uint64(0)
		if prev > 0 {
			val = prev - 1
		}
		if _, err := w.db.Exec(`UPDATE writeback_applied SET batch_seq = ? WHERE id = 1`, val); err != nil {
			logFault("move the marker to an unexpected value", err)
		}
	}
}

// logFault reports a failed fault side effect. The fault's own
// assertions fail loudly on the wrong state; this line only says which
// manipulation did not happen.
func logFault(what string, err error) {
	log.Printf("writeback: commit fault: could not %s: %v", what, err)
}

// syntheticSQLiteError builds the plan's synthetic driver errors. The
// pinned driver's Error type has no exported constructor (its fields are
// unexported), so the two fields are written through their addresses —
// the standard reflect.NewAt pattern. Only reachable with a fault armed
// (testing.Testing()), so a shipped binary never runs it.
func syntheticSQLiteError(code int, msg string) error {
	e := &sqlite.Error{}
	v := reflect.ValueOf(e).Elem()
	m := v.FieldByName("msg")
	reflect.NewAt(m.Type(), unsafe.Pointer(m.UnsafeAddr())).Elem().SetString(msg)
	c := v.FieldByName("code")
	reflect.NewAt(c.Type(), unsafe.Pointer(c.UnsafeAddr())).Elem().SetInt(int64(code))
	return e
}

// The synthetic errors the table names: SQLITE_BUSY so isBusy classifies
// the commit into the three-way marker decision, and the IOERR codes so
// the writer takes its "outcome uncertain, halt without retrying"
// branch — never busy, never a markerError.
func syntheticBusy() error {
	return syntheticSQLiteError(sqlite3.SQLITE_BUSY, "SQLITE_BUSY (injected commit fault)")
}

func syntheticIOErrFSYNC() error {
	return syntheticSQLiteError(sqlite3.SQLITE_IOERR_FSYNC, "SQLITE_IOERR_FSYNC (injected commit fault)")
}

func syntheticIOErr() error {
	return syntheticSQLiteError(sqlite3.SQLITE_IOERR, "SQLITE_IOERR (injected commit fault)")
}
