package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestDevSlowApplySwitch pins plan §7 step 4.6's dev-only slow-apply
// switch end to end: how main resolves SPECTRA_WRITEBACK_SLOW_APPLY
// (dev builds only; a duration, a bare integer of seconds, or nothing),
// and what the resolved delay does to the writer — every Durable apply
// holds for it, a Derived apply never waits, and an unset or invalid
// value delays nothing. No other test sets the env, so the default
// (zero) is what the rest of the suite runs with.
func TestDevSlowApplySwitch(t *testing.T) {
	const delay = 500 * time.Millisecond

	// The resolution rules, with no writer involved yet.
	t.Setenv(slowApplyEnv, "")
	if d := devSlowApply(); d != 0 {
		t.Errorf("unset %s resolved to %s, want 0", slowApplyEnv, d)
	}
	t.Setenv(slowApplyEnv, "banana")
	if d := devSlowApply(); d != 0 {
		t.Errorf("invalid %s resolved to %s, want 0 (ignored, logged)", slowApplyEnv, d)
	}
	t.Setenv(slowApplyEnv, "500ms")
	if d := devSlowApply(); d != delay {
		t.Errorf(`%s="500ms" resolved to %s, want %s`, slowApplyEnv, d, delay)
	}
	t.Setenv(slowApplyEnv, "1")
	if d := devSlowApply(); d != time.Second {
		t.Errorf(`%s="1" resolved to %s, want 1s (bare integer is seconds)`, slowApplyEnv, d)
	}

	// The version gate: a release build ignores the switch entirely.
	// version is CI-stamped on release builds (version.go stays
	// stamp-only), so the test moves it and puts it back.
	stamp := version
	t.Cleanup(func() { version = stamp })
	t.Setenv(slowApplyEnv, "500ms")
	version = "1.0.0"
	if d := devSlowApply(); d != 0 {
		t.Errorf("a release build honored %s: %s, want 0", slowApplyEnv, d)
	}
	version = "dev"

	// The behavior, through the writer main's plumbing reaches: SetSlowApply
	// is what devSlowApply's result is passed to before store.Open, and
	// New folds it into every writer it creates.
	writeback.SetSlowApply(devSlowApply())
	t.Cleanup(func() { writeback.SetSlowApply(0) })
	writeback.RegisterKind("slow-apply-switch", 1, decodeSlowApplyRecord)
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "slow.db")+"?_txlock=immediate&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	w := writeback.New(db, writeback.Options{Mode: writeback.Deferred})

	// (a) A Durable apply takes at least the delay.
	_, err = w.Enqueue(writeback.Durable("slow-apply-switch", "durable", "", nil, 1, slowApplyNoop))
	if err != nil {
		t.Fatalf("enqueue durable: %v", err)
	}
	start := time.Now()
	// The settle is a fence on every pending op (plan §7 step 8.1: no
	// ticket waits outside writeback's test binary) — it waits for this
	// op exactly as Ticket.Wait did, and drives Manual mode's queue.
	if err := w.Fence(context.Background(), []string{writeback.AllTables}, nil); err != nil {
		t.Fatalf("fence durable: %v", err)
	}
	if d := time.Since(start); d < delay {
		t.Fatalf("Durable apply took %s, want at least the %s delay", d, delay)
	}

	// (b) A Derived apply does not wait for it. Best of three fences: the
	// parallel suite saturates the box, and one slow sample would measure
	// that contention (writer scheduling) rather than the switch. A
	// Derived apply that DID wait the delay is ≥ delay on every
	// repetition, so the minimum still fails it.
	bestDerived := time.Duration(1<<63 - 1)
	for i := 0; i < 3; i++ {
		if _, err := w.Enqueue(writeback.Derived("slow-apply-switch", "derived", nil, 2, slowApplyNoop)); err != nil {
			t.Fatalf("enqueue derived: %v", err)
		}
		start = time.Now()
		if err := w.Fence(context.Background(), []string{writeback.AllTables}, nil); err != nil {
			t.Fatalf("fence derived: %v", err)
		}
		if d := time.Since(start); d < bestDerived {
			bestDerived = d
		}
	}
	if bestDerived >= delay {
		t.Fatalf("Derived apply waited %s (best of 3), want less than the %s delay", bestDerived, delay)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	// (c) An unset (or invalid) value delays nothing: with the switch
	// cleared, a fresh writer's Durable apply does not wait. Best of
	// three fences — the same contention reasoning as (b).
	writeback.SetSlowApply(0)
	w = writeback.New(db, writeback.Options{Mode: writeback.Deferred})
	bestOff := time.Duration(1<<63 - 1)
	for i := 0; i < 3; i++ {
		if _, err := w.Enqueue(writeback.Durable("slow-apply-switch", "durable-off", "", nil, 3, slowApplyNoop)); err != nil {
			t.Fatalf("enqueue durable (switch off): %v", err)
		}
		start = time.Now()
		if err := w.Fence(context.Background(), []string{writeback.AllTables}, nil); err != nil {
			t.Fatalf("fence durable (switch off): %v", err)
		}
		if d := time.Since(start); d < bestOff {
			bestOff = d
		}
	}
	if bestOff >= delay {
		t.Fatalf("Durable apply with the switch off waited %s (best of 3), want less than %s", bestOff, delay)
	}
	_ = w.Close()
}

// slowApplyNoop is the test op's apply: named (the applycheck rule for
// op applies) and write-free, so the Writes audit sees nothing to
// question and only the delay is under test.
func slowApplyNoop(tx *sql.Tx, _ int) error { return nil }

// decodeSlowApplyRecord is the registered decoder for the test's
// Durable kind; this test never replays, but a kind must be registered
// for Enqueue to accept the op (the journal rule).
func decodeSlowApplyRecord(payload []byte) (writeback.Op, error) {
	return writeback.Durable("slow-apply-switch", "durable", "", nil, 0, slowApplyNoop), nil
}
