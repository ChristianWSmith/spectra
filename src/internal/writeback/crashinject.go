package writeback

import (
	"fmt"
	"os"
	"testing"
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
// The three points (the values SPECTRA_TEST_CRASH_POINT takes):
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
