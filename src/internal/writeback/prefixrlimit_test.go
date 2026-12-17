//go:build linux

package writeback_test

// The REAL-fault test of write-back plan 3.10 (Linux): no synthetic
// error anywhere — the process lowers RLIMIT_FSIZE just below the WAL's
// current size (SIGXFSZ ignored, so the exceeded write surfaces as
// EFBIG instead of killing the process) and SQLite's own write inside
// COMMIT then fails with a real SQLITE_FULL/IOERR. The writer must take
// its default "outcome uncertain" halt — nothing retried, the batch
// absent — and a restart without the limit must replay each Durable op
// exactly once.
//
// Why the margin is 256 bytes: a WAL frame is page_size+24 bytes (page
// size is at least 512), so the FIRST frame write of the commit already
// crosses the limit and fails whole — no partial frame sequence can
// land in the WAL, which is what makes "the batch is absent" and
// exactly-once deterministic rather than a coin flip on a torn commit.
// The Durable op's journal record is staged (and fsynced) at its
// acknowledgement, BEFORE the limit is lowered, so the failure lands in
// COMMIT and nowhere else — the plan's target.

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestRLIMITFSizeCommitFailureHaltsAndReplaysOnce lowers the file-size
// limit for one COMMIT and asserts the halt/restart column of a real
// (unmodelled) commit failure.
func TestRLIMITFSizeCommitFailureHaltsAndReplaysOnce(t *testing.T) {
	// Ignoring SIGXFSZ turns an exceeded write into EFBIG at the
	// call site instead of terminating the test binary. Process-wide
	// and permanent: no other test relies on the default action.
	signal.Ignore(syscall.SIGXFSZ)
	var orig syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &orig); err != nil {
		t.Fatalf("getrlimit(RLIMIT_FSIZE): %v", err)
	}
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &orig); err != nil {
			t.Errorf("restore RLIMIT_FSIZE: %v", err)
		}
	}
	// Restore before any cleanup that writes (the phase's close, the
	// restart's replay) and again as a backstop if the test fails
	// early.
	t.Cleanup(restore)

	prefixRec.reset()
	paths := newPrefixPaths(t)
	ledger := newPrefixLedger(t)
	// Manual mode: the op under test is acknowledged (its journal
	// record fsynced) but not applied until Wait drives the batch —
	// that is the window the limit is lowered in.
	p := openPrefixPhaseMode(t, paths, ledger, writeback.Manual)

	warmD := ledger.nextOpID()
	p.enqueue(t, warmD, prefixDurableOp(warmD, 0))
	warmV := ledger.nextOpID()
	p.enqueue(t, warmV, prefixDerivedOp(warmV, 0, prefixTenant))
	if err := p.fence(); err != nil {
		t.Fatalf("warmup fence: %v", err)
	}
	_, warmBatch, present := p.markers(t)
	if !present || warmBatch < 1 {
		t.Fatalf("warmup markers: present=%v batch=%d", present, warmBatch)
	}

	// The op under test: acknowledged now, applied later.
	id := ledger.nextOpID()
	tk := p.enqueue(t, id, prefixDurableOp(id, 0))

	// Lower the limit just below the WAL's current size. Nothing writes
	// between the stat and the Wait: Manual mode holds the queue until
	// Wait asks for the apply.
	walInfo, err := os.Stat(paths.dbPath + "-wal")
	if err != nil {
		t.Fatalf("stat the WAL: %v", err)
	}
	var lim syscall.Rlimit
	lim.Cur = uint64(walInfo.Size()) + 256
	lim.Max = orig.Max
	if lim.Cur > orig.Cur {
		t.Skipf("RLIMIT_FSIZE cur=%d is below the WAL size+margin %d; cannot lower it", orig.Cur, lim.Cur)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &lim); err != nil {
		t.Fatalf("setrlimit(RLIMIT_FSIZE): %v", err)
	}

	// Drive the batch: the apply runs inside the transaction and
	// COMMIT's WAL write crosses the limit — a real driver error, not
	// a synthetic one. A watchdog turns a misclassified (busy-looping)
	// failure into a clear test failure instead of a hung suite.
	waitCh := make(chan error, 1)
	go func() { waitCh <- tk.Wait() }()
	var tkErr error
	select {
	case tkErr = <-waitCh:
	case <-time.After(30 * time.Second):
		restore()
		t.Fatal("the writer neither halted nor settled within 30s of the real COMMIT failure")
	}
	if !errors.Is(tkErr, writeback.ErrHalted) {
		t.Errorf("wait = %v, want ErrHalted: a real COMMIT failure halts with the outcome uncertain", tkErr)
	}

	// The batch is absent: nothing of it committed (the first frame
	// write failed whole, so no partial frames landed), and the
	// markers still read the warmup's.
	rows := p.rowsByID(t)
	if _, ok := rows[id]; ok {
		t.Errorf("op id=%d has a row; the failed COMMIT applied nothing", id)
	}
	if _, _, present := p.markers(t); !present {
		t.Error("the marker row is gone; only the markers' values may have been attempted")
	}

	// The limit is lifted before anything else writes: the phase close
	// (a checkpoint) and the restart's replay.
	restore()
	if err := p.shutdown(); err == nil {
		t.Error("Close on the halted writer must report the halt")
	}

	// Restart without the limit: replay applies the acknowledged Durable
	// op exactly once (the generic restart assertions also re-check the
	// ledger, the trim and the no-reuse probe).
	assertPrefixRestart(t, paths, ledger, false)
}
