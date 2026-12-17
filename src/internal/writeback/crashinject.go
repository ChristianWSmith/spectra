package writeback

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// The crash-injection seam (write-back plan 7, step 3.7): an env-gated
// stop point on the journal/apply/commit path, used only by the crash
// harness (internal/integration/crash_test.go). SPECTRA_TEST_CRASH_POINT
// names the armed injection point; while it is set, the matching hook
// stops THIS process at that exact moment, so a child test can die
// inside the write path and its parent can reopen the store and assert
// exactly-once replay.
//
// The environment is re-read on every check — the same keyed-read shape
// faultinject.go's SPECTRA_TEST_DROP_OPS uses — so a test arms the point
// AFTER the store is open and Open's own repair writes never trip it.
// An unset (or differently valued) variable makes every hook a no-op,
// and the first thing every check does is read testing.Testing(): false
// in a shipped binary, so production cost is one bool read per check —
// the hook returns before the environment is ever touched.
//
// The points (the values SPECTRA_TEST_CRASH_POINT takes):
//
//	CrashAfterJournal  writer.enqueueGated, right after the journal fsync
//	                   that acknowledges a Durable op and before anything
//	                   applies it — the record is durable, the row is not
//	                   in the database.
//	CrashMidBatch      writer.runBatch, after one op's apply inside the
//	                   batch transaction while ops of the SAME batch are
//	                   still un-applied — the transaction is open and
//	                   will vanish with the process.
//	CrashAfterCommit   writer.runBatch, right after a batch that moved
//	                   durable_seq commits — the rows and the markers are
//	                   durable and the journal still holds the records
//	                   (truncation happens at the next Open).
//	CrashInsideCommit  writer.markAndCommit, while tx.Commit runs — the
//	                   stop is asynchronous (crashDuringCommit), the one
//	                   shape no synchronous stop at that site can take.
//
// On the stop itself: the hook prints one marker line and then kills
// the process — SIGKILL on unix (crashstop_unix.go), and on Windows it
// blocks after the marker so the harness's parent can Kill it
// (crashstop_windows.go), the shape plan 7 step 3.7 describes.
const (
	// CrashPointEnv is the environment variable the injection points are
	// read from. The crash harness spells the same string — keep the two
	// in step (the storetest pattern for SPECTRA_TEST_* keys).
	CrashPointEnv = "SPECTRA_TEST_CRASH_POINT"
	// CrashAfterJournal stops after a Durable op's journal fsync, before
	// its apply (writer.enqueueGated).
	CrashAfterJournal = "after-journal"
	// CrashMidBatch stops inside a batch's transaction after the first
	// op applied, with later ops of the same batch un-applied
	// (writer.runBatch's apply loop).
	CrashMidBatch = "mid-batch"
	// CrashAfterCommit stops right after a durable batch's commit,
	// before any journal truncation (writer.runBatch, post-commit).
	CrashAfterCommit = "after-commit"
	// CrashInsideCommit stops WHILE a batch's COMMIT runs
	// (writer.markAndCommit, before tx.Commit): the one point the
	// synchronous stops above cannot reach — they fire before the
	// commit starts (mid-batch) or after it returns (after-commit).
	// Plan 5.9 scenario 3, "killed during commit".
	CrashInsideCommit = "inside-commit"
	// CrashAfterFault stops right after an armed COMMIT fault has
	// executed its FULL choreography — the fake commit or rollback,
	// the marker side effects and the marker read — and before the
	// writer classifies the outcome: the state the fault left on disk,
	// with the halt not yet processed (plan 3.10's "a SIGKILL right
	// after the fault").
	CrashAfterFault = "after-fault"
	// CrashAfterHalt stops right after a halt has been processed —
	// the writer marked halted and every pending entry closed — before
	// the closing callbacks run (plan 3.10's "right after the halt").
	CrashAfterHalt = "after-halt"
)

// crashMarker is the line the hook prints before it stops, so the
// harness's parent knows the injection point was reached even when the
// stop itself is the parent's job (Windows).
const crashMarker = "SPECTRA-CRASH-POINT"

// crashAt stops the process if point is the currently armed injection
// point. It is inert (one testing.Testing() read) unless a test has set
// SPECTRA_TEST_CRASH_POINT to exactly this point; see the const block
// for where each point's hook sits.
func crashAt(point string) {
	if !testing.Testing() {
		return
	}
	if os.Getenv(CrashPointEnv) != point {
		return
	}
	// One unbuffered line before the stop: the parent's signal that the
	// injection fired. fmt to os.Stdout is a single write syscall, so
	// SIGKILL right after it cannot lose the line.
	_, _ = fmt.Fprintf(os.Stdout, "%s %s\n", crashMarker, point)
	stopForCrash()
}

// commitCrashDelay is how long CrashInsideCommit waits after its marker
// before stopping. tx.Commit starts within microseconds of the hook
// returning, so a delay of this size lands the stop inside the commit's
// write when the batch is sized for it (a commit of several
// milliseconds' worth of frames), and just after it for an unsized
// batch — the all-in outcome the scenario accepts either way.
const commitCrashDelay = time.Millisecond

// crashDuringCommit arms the inside-COMMIT stop for the batch
// markAndCommit is about to commit: the SAME guards as crashAt
// (testing.Testing() first — one bool read in production — then the
// keyed env read), then the marker line, then an ASYNCHRONOUS stop.
// The asynchrony is the point: a stop fired synchronously at this site
// would land before tx.Commit runs or after it returns, never inside
// it, and only a kill while COMMIT is in flight can leave SQLite to
// settle a torn transaction (plan 5.9 scenario 3).
func crashDuringCommit() {
	if !testing.Testing() {
		return
	}
	if os.Getenv(CrashPointEnv) != CrashInsideCommit {
		return
	}
	_, _ = fmt.Fprintf(os.Stdout, "%s %s\n", crashMarker, CrashInsideCommit)
	go func() {
		time.Sleep(commitCrashDelay)
		stopForCrash()
	}()
}
