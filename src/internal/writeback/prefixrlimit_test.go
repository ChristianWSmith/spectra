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
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// prefixRLIMITChildEnv marks the re-executed test binary that runs the
// body. Only that child lowers RLIMIT_FSIZE: go test keeps a testlog
// file open in the test process and flushes it in the background, and a
// flush made while the limit is lowered fails and sticks, which makes
// the package report "can't write testlog.txt: file too large" at exit.
// The child is started without -test.testlogfile, so it never has one.
const prefixRLIMITChildEnv = "SPECTRA_TEST_RLIMIT_CHILD"

// prefixRLIMITTest is this test's name: the -test.run pattern the child
// is started with, and the name its PASS/SKIP lines carry.
const prefixRLIMITTest = "TestRLIMITFSizeCommitFailureHaltsAndReplaysOnce"

// TestRLIMITFSizeCommitFailureHaltsAndReplaysOnce lowers the file-size
// limit for one COMMIT and asserts the halt/restart column of a real
// (unmodelled) commit failure. The parent process only starts the
// child (this binary, -test.run for this test alone) and asserts its
// outcome: the child must run the body and pass, or skip where the body
// skips. A child that fails, exits non-zero, or never runs the body
// fails the parent.
func TestRLIMITFSizeCommitFailureHaltsAndReplaysOnce(t *testing.T) {
	if os.Getenv(prefixRLIMITChildEnv) == "" {
		runPrefixRLIMITChild(t)
		return
	}
	prefixRLIMITBody(t)
}

// runPrefixRLIMITChild re-executes the test binary for this test alone
// and checks its verdict.
func runPrefixRLIMITChild(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	cmd := exec.Command(exe,
		"-test.run=^"+prefixRLIMITTest+"$",
		"-test.v=true",
		"-test.timeout=5m",
	)
	cmd.Env = append(os.Environ(), prefixRLIMITChildEnv+"=1")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()
	output := out.String()

	if runErr != nil {
		t.Fatalf("the RLIMIT_FSIZE child failed (exit: %v):\n%s", runErr, output)
	}
	if strings.Contains(output, "--- SKIP: "+prefixRLIMITTest+" ") {
		// The body's own skip (the limit is below the WAL size plus
		// margin): the same skip the in-process test made.
		t.Skipf("the RLIMIT_FSIZE child skipped:\n%s", strings.TrimSpace(output))
	}
	if !strings.Contains(output, "--- PASS: "+prefixRLIMITTest+" ") {
		t.Fatalf("the RLIMIT_FSIZE child never ran the body (no PASS line for %s):\n%s", prefixRLIMITTest, output)
	}
}

// prefixRLIMITBody is the test body; it runs only in the child.
func prefixRLIMITBody(t *testing.T) {
	// Ignoring SIGXFSZ turns an exceeded write into EFBIG at the
	// call site instead of terminating the test binary. Process-wide
	// and permanent: no other test relies on the default action.
	// Only the child lowers the limit, so this stays out of the process
	// that go test runs.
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
