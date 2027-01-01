package library

// Machine-wide work-token pins for the import pipeline (internal/budget
// through Options.Budget): a budget=1 run SERIALIZES parses even when
// the concurrency seam would admit two (channel/barrier proof, no
// sleeps-as-sync), the token is always taken BEFORE the compute lock
// (the lock-order invariant), and Shutdown unblocks a worker parked in
// AcquireWait (the classic token-pool bug — a hung shutdown). Every
// other library test constructs no budget (nil = unbudgeted no-op) and
// stays green unchanged.

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestBudgetSerializesParsesAtOne: with Options.Budget = budgettest.New(1)
// and the concurrency seam at 2 (the admission semaphore WOULD overlap
// two parses — TestParseConcurrency pins that without a budget), the
// machine token is the binding bound: the second claimed job parks
// waiting for the token and never enters parse until the first job's
// Release hands it over. Proof is all channels — the bounded negative
// window only ever waits for an arrival a working budget makes
// impossible, and the post-release arrival proves the run wasn't
// stranded.
func TestBudgetSerializesParsesAtOne(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	entered := make(chan struct{}, 4)
	block := make(chan struct{})
	release := sync.OnceFunc(func() { close(block) })
	defer release()
	var inFlight, maxInFlight atomic.Int32
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		n := inFlight.Add(1)
		for {
			old := maxInFlight.Load()
			if n <= old || maxInFlight.CompareAndSwap(old, n) {
				break
			}
		}
		defer inFlight.Add(-1)
		entered <- struct{}{} // announce before parking: the overlap proof
		select {
		case <-block:
		case <-ctx.Done():
		}
		return fakeParse(ctx, r, opts)
	}
	im, st := newTestImporterWith(t, Options{
		Parse:       parse,
		Concurrency: func() int { return 2 }, // would admit two parses — the budget must not
		Budget:      b,
	})
	ids := im.Enqueue([]string{writeDemo(t, "budget-1.dem", "1"), writeDemo(t, "budget-2.dem", "2")})
	if len(ids) != 2 {
		t.Fatalf("Enqueue returned %d ids, want 2", len(ids))
	}

	// One job claims, takes the only token, and parks inside parse.
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first parse never started — the budget never handed out its token")
	}
	// The other job has a free concurrency slot but the token is held, so
	// it waits in the queue: its row stays queued until it actually starts
	// (running means started), and it cannot enter parse.
	select {
	case <-entered:
		t.Fatal("second parse entered while the budget's only token was held — WithBudget is not bounding")
	case <-time.After(100 * time.Millisecond):
	}

	// Let the holder finish: its Release hands the token to the waiter,
	// which then enters (the arrival proves the bound serializes rather
	// than deadlocks; the watchdogs only turn a stranded run into a
	// failure instead of a hang).
	//
	// The post-release arrival is asserted off the run's TERMINAL
	// condition, never a wall clock: after release the holder still
	// runs its store and analyze stages — a full fake pipeline takes
	// ~12 s on this codebase even on an idle machine (the same reason
	// queue_test's concurrencyWait exists: "a parse can take far
	// longer than the 5 s the shared helpers allow") — so a fixed
	// short deadline here races the pipeline, not the budget. job2
	// cannot reach done without its parse, so both jobs done IS the
	// post-release arrival, and the announce parse2 made on its way in
	// is then sitting in the channel to read.
	release()
	waitStatusWithin(t, st, ids[0], models.JobDone, concurrencyWait)
	waitStatusWithin(t, st, ids[1], models.JobDone, concurrencyWait)
	select {
	case <-entered:
	default:
		t.Fatal("second parse never announced after the token was released")
	}
	if got := maxInFlight.Load(); got != 1 {
		t.Errorf("max concurrent parses = %d, want 1 (budget=1 bounds below the concurrency seam)", got)
	}
}

// TestTokenWaitPrecedesComputeLock pins the LOCK-ORDER invariant
// (internal/budget's type doc): a token is ALWAYS acquired BEFORE the
// compute lock, never reversed. With the test holding the budget's
// only token, the claimed job parks waiting for it — TryLock proves it
// does NOT hold computeLock while parked (a reversed order would have
// taken the lock at claim and be sitting on it here). Deterministic:
// in the correct order the job never touches the lock before its
// token, so TryLock cannot flake.
func TestTokenWaitPrecedesComputeLock(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0)                      // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "") // the machine's only token is out
	defer hold.Release()
	lock := &sync.Mutex{}
	im, _ := newTestImporterWith(t, Options{
		Parse:       fakeParse,
		Concurrency: func() int { return 1 },
		Budget:      b,
		ComputeLock: lock,
	})
	im.Enqueue([]string{writeDemo(t, "token-order.dem", "x")})
	waitClaimed(t, im, 1) // claimed → parked waiting for the token

	if !lock.TryLock() {
		t.Fatal("job holds computeLock while waiting for a work token — lock order reversed (token must be acquired BEFORE the compute lock)")
	}
	lock.Unlock()
}

// TestShutdownUnblocksTokenWaiter is the classic token-pool bug check:
// every token is held elsewhere (a full import batch), so the claimed
// job is parked in AcquireWait when Shutdown fires. Shutdown cancels
// every ctx in im.cancels — which IS this wait's done channel — so the
// wait aborts through the running-cancel path and the worker exits;
// Shutdown must return without the token ever being released, and the
// job must land terminal (cancelled), never stranded running.
func TestShutdownUnblocksTokenWaiter(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0)                      // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "") // the pool's only token held by "another subsystem"
	defer hold.Release()
	im, st := newTestImporterWith(t, Options{
		Parse:       fakeParse,
		Concurrency: func() int { return 1 },
		Budget:      b,
	})
	id := im.Enqueue([]string{writeDemo(t, "shut-token.dem", "x")})[0]
	waitClaimed(t, im, 1) // claimed → parked in AcquireWait (the token is held, so it cannot proceed)

	done := make(chan struct{})
	go func() {
		im.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown hung on a worker parked in AcquireWait — the token wait must abort on the shutdown cancel")
	}
	if j := jobByID(t, st, id); j.Status != models.JobCancelled {
		t.Errorf("token-waiting job after Shutdown = %q, want cancelled (the four-outcome table's running row)", j.Status)
	}
}

// TestImportWithBudgetOneCompletesEncounterBuild is the self-deadlock check
// for the import's analyze stage: the import already holds the pool's only
// token, and its stale EncounterBuild must build under that token, not take a
// second one (a second acquire on a budget of one parks forever). The job must
// finish with the encounter stamp current and the token returned to the pool.
func TestImportWithBudgetOneCompletesEncounterBuild(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	im, st := newTestImporterWith(t, Options{
		Parse:       fakeParse,
		Concurrency: func() int { return 1 },
		Budget:      b,
	})
	id := im.Enqueue([]string{writeDemo(t, "enc-budget.dem", "x")})[0]
	job := waitStatus(t, st, id, models.JobDone)
	if stale, err := st.EncounterBuildStale(job.MatchID); err != nil || stale {
		t.Fatalf("EncounterBuildStale after import = %v, %v; want the build to have stamped the match", stale, err)
	}
	acquired := make(chan struct{})
	go func() {
		j, _ := b.Acquire(nil, "test", "")
		j.Release()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(10 * time.Second):
		t.Fatal("the import did not return its work token to the pool")
	}
}

// TestAnalyzeMapHashOutsideComputeLock pins that the analyze pass reads the
// match's map geometry hash BEFORE it takes computeLock (warmMapHash): the
// first read per map is the whole render/door file read, and under the lock it
// would hold every other analysis behind it. The hash source records whether
// the lock was free at the call; the driver's own call under the lock reports
// held, so the pass must produce at least one free call.
func TestAnalyzeMapHashOutsideComputeLock(t *testing.T) {
	lock := &sync.Mutex{}
	var freeCalls atomic.Int32
	im, st := newTestImporterWith(t, Options{
		Parse:       fakeParse,
		Concurrency: func() int { return 1 },
		ComputeLock: lock,
		EncounterMapHash: func(string) (string, error) {
			if lock.TryLock() {
				lock.Unlock()
				freeCalls.Add(1)
			}
			return "no-walls", nil
		},
	})
	id := im.Enqueue([]string{writeDemo(t, "hash-outside.dem", "x")})[0]
	waitStatus(t, st, id, models.JobDone)
	if n := freeCalls.Load(); n == 0 {
		t.Fatal("the map hash was only read while computeLock was held; it must be warmed before the lock")
	}
}

// TestAnalyzeProgressThrottled pins the analyze callback's throttle
// (progressReporter.progress): the stage's start (0) and final (1) always
// reach the job row, and a tight run of intermediate fractions collapses to
// the throttle's time-based sample instead of one write per fraction. The
// loop is far shorter than progressMinInterval, so the bound holds unless the
// machine stalls for the whole loop; there is no clock seam to make it exact.
func TestAnalyzeProgressThrottled(t *testing.T) {
	var mu sync.Mutex
	var points []float64
	im, _ := newTestImporterEmit(t, fakeParse, func(name string, data any) {
		ev, ok := data.(JobProgressEvent)
		if !ok || name != EventJobProgress || ev.Stage != models.StageAnalyze {
			return
		}
		mu.Lock()
		points = append(points, ev.StagePoint)
		mu.Unlock()
	})
	rep := &progressReporter{im: im, plan: models.StageRanges(false)}
	const steps = 500
	rep.progress(models.StageAnalyze, 0)
	for i := 1; i < steps; i++ {
		rep.progress(models.StageAnalyze, float64(i)/steps)
	}
	rep.progress(models.StageAnalyze, 1)

	mu.Lock()
	defer mu.Unlock()
	if len(points) < 2 || points[0] != 0 || points[len(points)-1] != 1 {
		t.Fatalf("analyze points = %v, want a leading 0 and a final 1", points)
	}
	if intermediate := len(points) - 2; intermediate > 10 {
		t.Errorf("%d intermediate analyze points for %d fractions in one burst; the throttle must collapse them", intermediate, steps)
	}
}

// TestCancelUnblocksTokenWaiter: Cancel of a job parked in AcquireWait (the
// running-cancel path, not Shutdown) ends it cancelled, and the aborted wait
// takes no token: after the held token is released, a fresh Acquire grants.
func TestCancelUnblocksTokenWaiter(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0)                      // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "") // the pool's only token is held by "another subsystem"
	im, st := newTestImporterWith(t, Options{
		Parse:       fakeParse,
		Concurrency: func() int { return 1 },
		Budget:      b,
	})
	id := im.Enqueue([]string{writeDemo(t, "cancel-token.dem", "x")})[0]
	waitClaimed(t, im, 1) // claimed → parked in AcquireWait

	if err := im.Cancel(id); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	waitStatus(t, st, id, models.JobCancelled)

	hold.Release() // the only token comes back; no cancelled waiter may have taken it
	got := make(chan struct{})
	go func() {
		j, _ := b.Acquire(nil, "test", "")
		close(got)
		j.Release()
	}()
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled token waiter kept the token: a fresh Acquire parked forever")
	}
}

// waitClaimed waits until the importer has claimed n jobs (its running count):
// a claimed job parked for the budget's token stays queued in its row until it
// starts, so the claim is observed here, not through the status.
func waitClaimed(t *testing.T, im *Importer, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		im.mu.Lock()
		got := im.running
		im.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no job claimed within 5 s, want %d", n)
}
