package budget

// Unit pins for the memory side of admission (the "memory headroom"
// setting, job.go): the exact boundary (<= blocks, > allows), the 1 GiB
// default, fail-off on a broken query, the rule that nothing running
// always starts, both wakeup sources (our own Release re-checks the
// allowance; the recheck timer covers memory EXTERNAL processes free),
// the hold figure behind "system memory low" (held ONLY while the memory
// allowance holds something, never a job merely queued behind a full
// token pool), and deadlock freedom (the last job out lets the next one in).
//
// The process-memory seam is pinned in these tests, so outstanding
// (expected - actual) is exactly zero and the only moving figure is the
// fake free memory.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// holdWindow is the negative-observation window: while the fake memory
// says the machine is at/below the headroom, no acquire may complete
// inside it.
const holdWindow = 150 * time.Millisecond

// tick is the injected recheck cadence for tests that WANT the timer to
// wake a held job.
const tick = 10 * time.Millisecond

// fakeRAM is the injected platform query: a fixed answer the test
// raises and lowers like real system memory. An EXTERNAL process
// freeing memory is just a Store from the test — no event reaches the
// pool, which is exactly the case the recheck timer exists for.
type fakeRAM struct {
	v  atomic.Int64
	ok atomic.Bool
}

// install wires the fake as availableRAM for one test and restores the
// platform query afterwards.
func (f *fakeRAM) install(t *testing.T) {
	t.Helper()
	prev := availableRAM
	availableRAM = func() (int64, bool) { return f.v.Load(), f.ok.Load() }
	t.Cleanup(func() { availableRAM = prev })
	f.ok.Store(true)
}

// pinMemory fixes Spectra's own memory, so the allowance's outstanding
// term does not move with the test's real heap.
func pinMemory(b *Budget) {
	b.memory = func() uint64 { return 1 << 30 }
}

// heldTokens reads the pool's held count under its mutex.
func (b *Budget) heldTokens() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held
}

// awaitStart waits up to d for an acquire to complete and reports it.
func awaitStart(started <-chan struct{}, d time.Duration) bool {
	select {
	case <-started:
		return true
	case <-time.After(d):
		return false
	}
}

// TestHeadroomDefaultIsOneGiB pins the default the owner specified
// ("a default of 1 gig"): every unwired budget gates at 1 GiB, the same
// number the memory_headroom pref falls back to.
func TestHeadroomDefaultIsOneGiB(t *testing.T) {
	if got := New(1).Headroom(); got != 1<<30 {
		t.Errorf("Headroom() = %d, want 1 GiB", got)
	}
	var nilB *Budget
	if got := nilB.Headroom(); got != DefaultHeadroom {
		t.Errorf("nil Headroom() = %d, want %d", got, DefaultHeadroom)
	}
}

// TestGateBoundaryBlocksAtAndAllowsAbove pins the exact boundary in both
// directions with a job already running: free memory == headroom BLOCKS,
// headroom+1 ALLOWS. The blocked half then frees its memory the EXTERNAL
// way (a Store from outside the pool) and the held job starts on the
// recheck timer.
func TestGateBoundaryBlocksAtAndAllowsAbove(t *testing.T) {
	const head = int64(1 << 30)
	for _, tc := range []struct {
		name   string
		avail  int64
		blocks bool
	}{
		{"below the headroom blocks", head - 1, true},
		{"exactly the headroom blocks (<=)", head, true},
		{"one byte above the headroom allows (>)", head + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ram := &fakeRAM{}
			ram.install(t)
			ram.v.Store(tc.avail)
			b := New(2)
			pinMemory(b)
			b.SetHeadroom(head)
			b.interval = tick

			holder := take(b) // nothing running: always starts
			started := make(chan struct{}, 1)
			go func() { take(b); close(started) }()
			if got := awaitStart(started, holdWindow); got == tc.blocks {
				t.Fatalf("avail=%d headroom=%d: acquire started=%v, want %v",
					tc.avail, head, got, !tc.blocks)
			}
			if tc.blocks {
				if got := b.HoldCount(); got != 1 {
					t.Errorf("HoldCount() = %d, want 1 (the gate holds this job)", got)
				}
				if got := b.heldTokens(); got != 1 {
					t.Errorf("held = %d, want 1 — a held waiter owns no token, only the holder does", got)
				}
				ram.v.Store(head + 1) // the external free
				if !awaitStart(started, 5*time.Second) {
					t.Fatal("the held job never started after memory rose")
				}
				if got := b.HoldCount(); got != 0 {
					t.Errorf("HoldCount() = %d after the job started, want 0", got)
				}
			}
			holder.Release()
		})
	}
}

// TestGateFailOffGrants pins fail-off: a failed platform query admits, so a
// broken probe can never stall the pipeline.
func TestGateFailOffGrants(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.ok.Store(false)
	b := New(2)
	pinMemory(b)
	b.SetHeadroom(1 << 40) // an absurd headroom: only fail-off can let this through
	b.interval = tick

	holder := take(b)
	started := make(chan struct{}, 1)
	go func() { take(b); close(started) }()
	if !awaitStart(started, holdWindow) {
		t.Fatal("a failed memory query must fail the gate OFF — work starts")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d, want 0 with the query unavailable", got)
	}
	holder.Release()
}

// TestGateOffWithZeroHeadroom pins the 0 = never-hold reading of the
// setting (the control's floor).
func TestGateOffWithZeroHeadroom(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(0)
	b := New(2)
	pinMemory(b)
	b.SetHeadroom(0)
	b.interval = tick

	holder := take(b)
	started := make(chan struct{}, 1)
	go func() { take(b); close(started) }()
	if !awaitStart(started, holdWindow) {
		t.Fatal("a headroom of 0 must hold nothing")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d, want 0 with the gate off", got)
	}
	holder.Release()
}

// TestNothingRunningAlwaysStarts pins the rule that a job never waits for
// memory when no other job runs, however little memory is free.
func TestNothingRunningAlwaysStarts(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 20)
	b := New(2)
	pinMemory(b)
	b.SetHeadroom(1 << 30)
	started := make(chan struct{}, 1)
	go func() { take(b); close(started) }()
	if !awaitStart(started, 5*time.Second) {
		t.Fatal("a lone job must start even with almost no memory free")
	}
}

// TestReleaseHandsOverOnlyWhenMemoryAllows pins the Release path: a token
// returned while the machine is STILL low on memory does not start the next
// job while another still runs (the allowance is re-checked on every
// Release), and the memory coming back later starts it on the timer.
func TestReleaseHandsOverOnlyWhenMemoryAllows(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31) // plenty free
	b := New(3)
	pinMemory(b)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	first := take(b)
	other := take(b) // a second job keeps running after first releases
	ram.v.Store(1 << 29)
	second := make(chan struct{}, 1)
	go func() { take(b); close(second) }()
	if awaitStart(second, holdWindow) {
		t.Fatal("a job started while free memory was at/below the headroom")
	}

	first.Release() // our job finishes — but memory is still low and other runs
	if awaitStart(second, holdWindow) {
		t.Fatal("Release handed a token over while the allowance still held the job")
	}
	if got := b.HoldCount(); got != 1 {
		t.Errorf("HoldCount() = %d after Release with low memory, want 1", got)
	}

	ram.v.Store(8 << 30) // external free
	if !awaitStart(second, 5*time.Second) {
		t.Fatal("the held job never started after memory rose")
	}
	other.Release()
}

// TestReleaseWakesJobWhenItsOwnMemoryReturns pins wakeup source (a) with the
// timer parked an hour away: the ONLY thing that can start the held job is
// the running job's Release re-checking the allowance as its footprint goes
// away. The fake's free memory is low exactly while two jobs run.
func TestReleaseWakesJobWhenItsOwnMemoryReturns(t *testing.T) {
	prev := availableRAM
	var running atomic.Int64
	availableRAM = func() (int64, bool) {
		if running.Load() >= 2 {
			return 1 << 29, true // 512 MiB <= 1 GiB: the gate holds
		}
		return 1 << 31, true
	}
	t.Cleanup(func() { availableRAM = prev })

	b := New(3)
	pinMemory(b)
	b.interval = time.Hour // the timer must not be the wake source
	b.SetHeadroom(1 << 30)

	first := take(b)
	second := take(b)
	running.Store(2)

	third := make(chan struct{}, 1)
	go func() { take(b); close(third) }()
	if awaitStart(third, holdWindow) {
		t.Fatal("a third job started while two jobs' memory was out")
	}

	running.Store(1) // the second job's footprint is back
	second.Release() // the only wake source with the timer an hour out
	if !awaitStart(third, holdWindow) {
		t.Fatal("Release did not re-check the allowance and hand the token over")
	}
	first.Release()
}

// TestNoDeadlockWhileEveryJobIsHeld is the deadlock-freedom acceptance test:
// N jobs park on the memory gate while one job runs; nothing fails or is
// cancelled. When that one job ends, the first waiter starts because nothing
// runs (the rule that makes the gate deadlock-free), and the rest start when
// the fake memory rises.
func TestNoDeadlockWhileEveryJobIsHeld(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 29) // 512 MiB, below the 1 GiB default
	const n = 3
	b := New(4)
	pinMemory(b)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	holder := take(b) // the one job running
	started := make(chan struct{}, n)
	jobs := make(chan *Job, n)
	for i := 0; i < n; i++ {
		go func() {
			jobs <- take(b)
			started <- struct{}{}
		}()
	}
	if awaitStart(started, holdWindow) {
		t.Fatal("a job started while free memory was at/below the headroom")
	}
	if got := b.HoldCount(); got != n {
		t.Errorf("HoldCount() = %d, want %d (every parked job is held)", got, n)
	}

	holder.Release() // nothing runs now: the first waiter must start at once
	if !awaitStart(started, 5*time.Second) {
		t.Fatal("no waiter started after the last running job ended — deadlock")
	}
	if got := b.HoldCount(); got != n-1 {
		t.Errorf("HoldCount() = %d, want %d (the first waiter runs, the rest are held)", got, n-1)
	}

	ram.v.Store(8 << 30) // the external free (owner closes Firefox)
	for i := 1; i < n; i++ {
		if !awaitStart(started, 5*time.Second) {
			t.Fatalf("only %d of %d held jobs started after memory rose", i, n)
		}
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after all jobs started, want 0", got)
	}
	for i := 0; i < n; i++ {
		(<-jobs).Release()
	}
}

// TestHoldCountCountsOnlyMemoryHeldJobs pins the honesty rule behind the
// frontend's addendum: a job waiting while a token is free and memory is low
// IS a memory hold and counts; the same job behind a full pool does not
// (see TestQueuedBehindFullPoolIsNotHeld).
func TestHoldCountCountsOnlyMemoryHeldJobs(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31)
	b := New(2)
	pinMemory(b)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	a := take(b) // runs with memory free

	ram.v.Store(1 << 29) // the machine goes low
	started := make(chan struct{}, 1)
	go func() { take(b); close(started) }()
	if awaitStart(started, holdWindow) {
		t.Fatal("the held job started while memory was low")
	}
	if got := b.HoldCount(); got != 1 {
		t.Errorf("HoldCount() = %d with a free token and low memory, want 1", got)
	}

	ram.v.Store(8 << 30)
	if !awaitStart(started, 5*time.Second) {
		t.Fatal("the held job never started after memory rose")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after the job started, want 0", got)
	}
	a.Release()
}

// TestQueuedBehindFullPoolIsNotHeld: with the pool full, a waiter is queued,
// not held by memory, even while memory is low.
func TestQueuedBehindFullPoolIsNotHeld(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 29)
	b := New(1)
	pinMemory(b)
	b.SetHeadroom(1 << 30)
	b.interval = tick

	a := take(b)
	started := make(chan struct{}, 1)
	go func() { take(b); close(started) }()
	waitForParkers(t, b, 1, "the queued job")
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d for a job queued behind a full pool, want 0", got)
	}
	a.Release() // nothing runs now, so the queued job starts
	if !awaitStart(started, 5*time.Second) {
		t.Fatal("the queued job did not start when the only token was released")
	}
}

// TestHoldNotifyPublishesChangesOnly pins the EventWorkHold contract: the count
// is published on 0<->N transitions and on count changes, never per timer
// tick, and the last published figure is always the truth.
func TestHoldNotifyPublishesChangesOnly(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31)
	b := New(2)
	pinMemory(b)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	var mu sync.Mutex
	var got []int
	b.SetHoldNotify(func(n int) {
		mu.Lock()
		got = append(got, n)
		mu.Unlock()
	})
	snapshot := func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), got...)
	}
	awaitLast := func(want int) []int {
		deadline := time.Now().Add(5 * time.Second)
		for {
			s := snapshot()
			if len(s) > 0 && s[len(s)-1] == want {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("notifications = %v, want a final %d", s, want)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}

	a := take(b) // runs with memory free: no hold, no notification
	if s := snapshot(); len(s) != 0 {
		t.Fatalf("notifications = %v, want none while nothing is held", s)
	}

	// The machine goes low: B parks on the gate with a token free → published 1.
	ram.v.Store(1 << 29)
	bJobs := make(chan *Job, 1)
	go func() { bJobs <- take(b) }()
	if s := awaitLast(1); len(s) != 1 {
		t.Fatalf("notifications = %v, want exactly [1] for the first held job", s)
	}

	// A steady hold: the recheck timer keeps firing, and an unchanged count
	// is never re-published.
	before := len(snapshot())
	time.Sleep(100 * time.Millisecond) // ~10 timer intervals
	if after := len(snapshot()); after != before {
		t.Errorf("a steady hold published %d more times (%v) — changes only, never per tick",
			after-before, snapshot())
	}

	// Memory frees: B starts and the hold clears → published 0.
	ram.v.Store(8 << 30)
	awaitLast(0)
	(<-bJobs).Release()
	a.Release()
}
