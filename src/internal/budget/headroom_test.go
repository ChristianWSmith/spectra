package budget

// Unit pins for the free-memory admission gate (the "memory headroom"
// setting, owner spec 2026-12-07): the exact boundary (<= blocks,
// > allows), the 1 GiB default, fail-off on a broken query, both wakeup
// sources (our Release re-checks the gate for memory our own jobs
// returned; the recheck timer covers memory EXTERNAL processes free),
// the hold figure that drives the frontend's "system memory low" line
// (held ONLY while the gate holds something — a job merely queued
// behind a full token pool reports 0), and DEADLOCK FREEDOM: N jobs
// parked on the gate with ZERO running (the gate runs before the token
// grant, so the blocked case is purely external-memory-bound) all start
// once the fake memory rises.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// holdWindow is the negative-observation window: while the fake memory
// says the machine is at/below the headroom, no acquire may complete
// inside it. Its absence of activity IS the gate (an ungated pool
// produces a grant in microseconds), mirroring boundWindow in
// budget_test.go.
const holdWindow = 150 * time.Millisecond

// tick is the injected recheck cadence for tests that WANT the timer to
// wake a held job (the negative assertions below are immune to it: a
// held job stays held no matter how often the timer re-checks).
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
// platform query afterwards (the t.Cleanup discipline the seam's doc
// prescribes).
func (f *fakeRAM) install(t *testing.T) {
	t.Helper()
	prev := availableRAM
	availableRAM = func() (int64, bool) { return f.v.Load(), f.ok.Load() }
	t.Cleanup(func() { availableRAM = prev })
	f.ok.Store(true)
}

// heldTokens reads the pool's held count under its mutex (the tests
// assert the "zero running" property directly).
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
	const gib = int64(1073741824)
	if got := New(2).Headroom(); got != gib {
		t.Errorf("New(2).Headroom() = %d, want %d (1 GiB)", got, gib)
	}
	if DefaultHeadroom != gib {
		t.Errorf("DefaultHeadroom = %d, want %d", DefaultHeadroom, gib)
	}
	if got := (*Budget)(nil).Headroom(); got != gib {
		t.Errorf("nil.Headroom() = %d, want the default %d", got, gib)
	}
}

// TestGateBoundaryBlocksAtAndAllowsAbove pins the exact boundary in
// both directions: free memory == headroom BLOCKS, headroom+1 ALLOWS.
// The blocked half then frees its memory the EXTERNAL way (a Store from
// outside the pool) and the held job starts on the recheck timer — the
// liveness bridge for a Firefox the user just closed.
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
			b.SetHeadroom(head)
			b.interval = tick

			started := make(chan struct{}, 1)
			go func() { b.Acquire(); close(started) }()
			if got := awaitStart(started, holdWindow); got == tc.blocks {
				t.Fatalf("avail=%d headroom=%d: acquire started=%v, want %v",
					tc.avail, head, got, !tc.blocks)
			}
			if tc.blocks {
				if got := b.HoldCount(); got != 1 {
					t.Errorf("HoldCount() = %d, want 1 (the gate holds this job)", got)
				}
				if got := b.heldTokens(); got != 0 {
					t.Errorf("held = %d, want 0 — the gate runs BEFORE the token grant, so a held waiter owns no token", got)
				}
				ram.v.Store(head + 1) // the external free
				if !awaitStart(started, 5*time.Second) {
					t.Fatal("the held job never started after memory rose")
				}
				if got := b.HoldCount(); got != 0 {
					t.Errorf("HoldCount() = %d after the job started, want 0", got)
				}
			}
		})
	}
}

// TestGateFailOffGrants pins the fail-off contract: a platform query
// that fails (no /proc, unsupported OS, error) admits every start and
// reports no hold — a broken probe must NEVER deadlock the pipeline.
func TestGateFailOffGrants(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.ok.Store(false)
	ram.v.Store(0)
	b := New(2)
	b.SetHeadroom(1 << 40) // an absurd headroom: only fail-off can let this through
	b.interval = tick

	started := make(chan struct{}, 1)
	go func() { b.Acquire(); close(started) }()
	if !awaitStart(started, holdWindow) {
		t.Fatal("a failed memory query must fail the gate OFF — work starts")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d, want 0 with the query unavailable", got)
	}
}

// TestGateOffWithZeroHeadroom pins the 0 = never-hold reading of the
// setting (the control's floor).
func TestGateOffWithZeroHeadroom(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(0)
	b := New(1)
	b.SetHeadroom(0)
	b.interval = tick

	started := make(chan struct{}, 1)
	go func() { b.Acquire(); close(started) }()
	if !awaitStart(started, holdWindow) {
		t.Fatal("a headroom of 0 must hold nothing")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d, want 0 with the gate off", got)
	}
}

// TestReleaseHandsOverOnlyWhenMemoryAllows pins the Release path: a
// token returned while the machine is STILL low on memory does not start
// the next job (the gate re-runs on every Release — the hand-off is
// gated, not just the first admission), and the memory coming back later
// starts it on the timer. Nothing is failed or cancelled while held.
func TestReleaseHandsOverOnlyWhenMemoryAllows(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31) // plenty free
	b := New(1)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	first := make(chan struct{}, 1)
	go func() { b.Acquire(); close(first) }()
	if !awaitStart(first, holdWindow) {
		t.Fatal("the first job must start with memory free")
	}

	ram.v.Store(1 << 29) // the machine goes low while the job runs
	second := make(chan struct{}, 1)
	go func() { b.Acquire(); close(second) }()
	if awaitStart(second, holdWindow) {
		t.Fatal("a job started while free memory was at/below the headroom")
	}

	b.Release() // our job finishes — but memory is still low
	if awaitStart(second, holdWindow) {
		t.Fatal("Release handed a token over while the gate still held the job")
	}
	if got := b.HoldCount(); got != 1 {
		t.Errorf("HoldCount() = %d after Release with low memory, want 1", got)
	}
	if got := b.heldTokens(); got != 0 {
		t.Errorf("held = %d, want 0 — a gate-held waiter owns no token", got)
	}

	ram.v.Store(8 << 30) // external free
	if !awaitStart(second, 5*time.Second) {
		t.Fatal("the held job never started after memory rose")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after the job started, want 0", got)
	}
	b.Release()
}

// TestReleaseWakesJobWhenItsOwnMemoryReturns pins wakeup source (a) with
// the timer parked an hour away: the ONLY thing that can start the held
// job is the first job's Release re-checking the gate as its own
// footprint goes away (the fake's memory is high exactly while no job
// of ours is running).
func TestReleaseWakesJobWhenItsOwnMemoryReturns(t *testing.T) {
	prev := availableRAM
	var running atomic.Int64
	availableRAM = func() (int64, bool) {
		if running.Load() > 0 {
			return 1 << 29, true // 512 MiB <= 1 GiB: the gate holds
		}
		return 1 << 31, true
	}
	t.Cleanup(func() { availableRAM = prev })

	b := New(1)
	b.interval = time.Hour // the timer must not be the wake source
	b.SetHeadroom(1 << 30)

	first := make(chan struct{}, 1)
	go func() { b.Acquire(); close(first) }()
	if !awaitStart(first, holdWindow) {
		t.Fatal("the first job must start while no job of ours is running")
	}
	running.Store(1) // the running job's footprint is on the machine

	second := make(chan struct{}, 1)
	go func() { b.Acquire(); close(second) }()
	if awaitStart(second, holdWindow) {
		t.Fatal("the second job started while the first one's memory was still out")
	}

	running.Store(0) // the job finishes: its memory is back
	b.Release()      // the only wake source with the timer an hour out
	if !awaitStart(second, holdWindow) {
		t.Fatal("Release did not re-check the gate and hand the token over")
	}
	b.Release()
}

// TestNoDeadlockWhileEveryJobIsHeld is the acceptance test for
// deadlock-freedom: N jobs park on the gate with ZERO tokens handed out
// (the gate runs before the token grant, so the whole case is purely
// external-memory-bound and only the timer can wake it), nothing runs,
// nothing fails, nothing is cancelled — then the fake memory rises and
// every one of them starts.
func TestNoDeadlockWhileEveryJobIsHeld(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 29) // 512 MiB, below the 1 GiB default
	const n = 3
	b := New(4) // more tokens than jobs: only the gate can be holding them
	b.interval = tick
	b.SetHeadroom(1 << 30)

	var wg sync.WaitGroup
	started := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Acquire()
			started <- struct{}{}
		}()
	}

	if awaitStart(started, holdWindow) {
		t.Fatal("a job started while free memory was at/below the headroom")
	}
	if got := b.heldTokens(); got != 0 {
		t.Fatalf("held = %d, want 0 — with every job held the pool must hand out no token at all", got)
	}
	if got := b.HoldCount(); got != n {
		t.Errorf("HoldCount() = %d, want %d (every parked job is held)", got, n)
	}

	ram.v.Store(8 << 30) // the external free (owner closes Firefox)
	for i := 0; i < n; i++ {
		if !awaitStart(started, 5*time.Second) {
			t.Fatalf("only %d of %d held jobs started after memory rose", i, n)
		}
	}
	wg.Wait()
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after all jobs started, want 0", got)
	}
	if got := b.heldTokens(); got != n {
		t.Errorf("held = %d, want %d (all jobs running)", got, n)
	}
	for i := 0; i < n; i++ {
		b.Release()
	}
}

// TestHoldCountCountsOnlyGateHeldJobs pins the honesty rule behind the
// frontend's addendum: a job QUEUED behind a full token pool is not a
// memory hold and reports 0 (it could not start even with memory to
// spare); the moment a token frees while the machine is still low, that
// job IS a gate hold and counts.
func TestHoldCountCountsOnlyGateHeldJobs(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31)
	b := New(1)
	b.interval = tick
	b.SetHeadroom(1 << 30)

	first := make(chan struct{}, 1)
	go func() { b.Acquire(); close(first) }()
	if !awaitStart(first, holdWindow) {
		t.Fatal("the first job must start with memory free")
	}

	ram.v.Store(1 << 29) // the machine goes low
	second := make(chan struct{}, 1)
	go func() { b.Acquire(); close(second) }()
	if awaitStart(second, holdWindow) {
		t.Fatal("the pool must not run two jobs at size 1")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d for a job queued behind a full pool, want 0 (memory is not what is holding it)", got)
	}

	b.Release() // the token frees while memory is still low
	if got := b.HoldCount(); got != 1 {
		t.Errorf("HoldCount() = %d with a free token and low memory, want 1", got)
	}
	if awaitStart(second, holdWindow) {
		t.Fatal("the job started on Release while the gate held it")
	}

	ram.v.Store(8 << 30)
	if !awaitStart(second, 5*time.Second) {
		t.Fatal("the held job never started after memory rose")
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after the job started, want 0", got)
	}
	b.Release()
}

// TestHoldNotifyPublishesChangesOnly pins the EventWorkHold contract:
// the count is published on the 0<->N transitions and on count changes,
// never per timer tick (many recheck intervals under a steady hold
// publish nothing), and the last published figure is always the truth.
func TestHoldNotifyPublishesChangesOnly(t *testing.T) {
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(1 << 31)
	b := New(2)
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

	// Job A starts with memory free: no hold, no notification.
	a := make(chan struct{})
	go func() { b.Acquire(); close(a) }()
	if !awaitStart(a, holdWindow) {
		t.Fatal("the first job must start with memory free")
	}
	if s := snapshot(); len(s) != 0 {
		t.Fatalf("notifications = %v, want none while nothing is held", s)
	}

	// The machine goes low: job B parks on the gate → published 1.
	ram.v.Store(1 << 29)
	bDone := make(chan struct{})
	go func() { b.Acquire(); close(bDone) }()
	s := awaitLast(1)
	if len(s) != 1 {
		t.Fatalf("notifications = %v, want exactly [1] for the first held job", s)
	}

	// Job C parks too: a count change → published 2.
	cDone := make(chan struct{})
	go func() { b.Acquire(); close(cDone) }()
	s = awaitLast(2)
	if len(s) != 2 {
		t.Fatalf("notifications = %v, want [1 2] for the count change", s)
	}

	// Steady state: the recheck timer keeps firing, but a count that
	// does not change is never re-published.
	before := len(snapshot())
	time.Sleep(100 * time.Millisecond) // ~10 timer intervals
	if after := len(snapshot()); after != before {
		t.Errorf("a steady hold published %d more times (%v) — changes only, never per tick",
			after-before, snapshot())
	}

	// Memory frees: both jobs start and the hold clears → published 0.
	ram.v.Store(8 << 30)
	awaitLast(0)
	<-bDone
	b.Release() // hand B's token on to C, which is queued behind it
	<-cDone
	b.Release() // C
	b.Release() // B
	b.Release() // A (its goroutine parks on the token, never releases)
}
