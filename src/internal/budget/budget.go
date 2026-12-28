// Package budget is the machine-wide work-token pool: ONE shared budget
// sized to the machine's execution parallelism, out of which every
// sustained heavy unit (an import job, an asset map job, a visibility
// analysis run — the encounter build, owner 2026-12-14) takes exactly
// ONE token for its duration. The other rules recomputes are light work
// and take none (they serialize on the compute slot only). Alone, a
// subsystem still gets ALL tokens (no throughput loss); overlapping,
// the subsystems share the machine deterministically instead of
// stacking (owner ruling 2026-11-13: per-subsystem thread ladders let
// the SUM of heavy work stack to ~9 runnable units on a 4-way machine).
// The pool is RESIZABLE (SetSize — the backend of the "parallel work"
// Settings control, 2026-11-13): the size is the user's knob, clamped
// to [1, MachineTokens()] so it can never oversubscribe the machine.
// Counting pool (one mutex + FIFO waiter hand-off), no dependencies.
//
// The pool also carries ONE free-memory ADMISSION GATE (the "memory
// headroom" setting — owner 2026-12-07, default 1 GiB): a token is
// granted only while system free memory is ABOVE the headroom, so
// budgeted work stays ENQUEUED — never started, never failed, never
// cancelled — while the machine is at or below the headroom, and starts
// the moment memory frees. It is a SECOND condition beside the count,
// never a replacement for it (the token pool stays exactly as it was).
//
// Provenance (salvage, 2026-12-07): this is the ONE part of the axed
// budgetmem branch (work/budgetmem, evidence commit d840ea7b) the owner
// asked to soft-resurrect — the free-memory admission at job START plus
// the platform query (ram_linux.go / ram_windows.go / ram_other.go,
// copied verbatim from d840ea7b with a dated provenance note). The rest
// of budgetmem stays DEAD on the owner's ruling ("i'd rather ship no
// solution to it than a bad one"): per-job memory projections, the
// weight ledger, quantum sizing, TotalRAM ceilings and observation
// tables are NOT coming back — tokens are plain counts, and the gate
// compares free memory against ONE user setting.
// The owner decided a narrower form on 2026-12-27: heavy jobs (heavy.go)
// serialize only their memory GROWTH, one at a time, with a reserve per
// job kind measured in memory; no projections are stored or estimated.
package budget

import (
	"runtime"
	"sync"
	"time"
)

// MachineTokens is THE thread-ladder helper — the one place the ladder
// is documented (owner's thread ladder, 2026-11-12; consolidated here
// 2026-11-13 from the three former runtime.NumCPU copies:
// library.workerCount, mappack.poolSize, prefs.clampParallelWork):
//
//  1. Threads: runtime.GOMAXPROCS(0) — Go's actual execution
//     parallelism, rung 1. It honors a GOMAXPROCS env var or a
//     container CPU quota where runtime.NumCPU would over-allocate the
//     host's logical CPUs.
//  2. Cores: unreachable portably — Go exposes no physical-core API
//     (SMT makes threads ≠ cores), so this rung stays documented
//     rather than taken.
//  3. Single-threaded: the floor — the n < 1 guard below (GOMAXPROCS
//     is ≥ 1 in practice; the guard keeps a degenerate answer from
//     ever sizing a pool or clamp at 0).
//
// Callers that size a concurrency pool OR clamp a concurrency pref use
// THIS — never a second spelling of the ladder.
func MachineTokens() int {
	if n := runtime.GOMAXPROCS(0); n >= 1 {
		return n
	}
	return 1 // single-threaded rung (defensive — see the ladder above)
}

// DefaultHeadroom is the DEFAULT free-memory headroom (1 GiB, the
// owner's spec: "a default of 1 gig") — the bytes below which the gate
// holds work back. The same number seeds budget.New and the
// memory_headroom pref's unset case (prefs.memoryHeadroomPref), so the
// pool and the stored setting can never disagree about the default.
const DefaultHeadroom int64 = 1 << 30

// availableRAM is the free-memory query seam: production wires the
// platform query (platformAvailableRAM in ram_*.go — MemAvailable on
// Linux, AvailPhys on Windows, fail-off elsewhere), tests inject a
// fixed answer and restore it with t.Cleanup. ok = false means "query
// unavailable" = the gate fails OFF (headroomAllowsLocked) — never a
// guessed size, never a stall.
var availableRAM = platformAvailableRAM

// recheckInterval is how often the gate re-checks system free memory
// WHILE at least one job is held by it. Memory freed by an EXTERNAL
// process (the owner closes Firefox, page-cache reclaim) produces no
// event in this pool, so without a re-check a held job could sit after
// the machine became able to run it. One timer-armed re-check per
// second (see armRecheckLocked) is the liveness bridge: a held job
// starts within ≤1 s of externally freed memory, and the timer is
// armed ONLY while the gate holds something — never idle-polling. Our
// own Release always re-checks too, so the timer exists purely for the
// external-free case.
const recheckInterval = time.Second

// EventWorkHold is the event the app emits when the gate's held-job
// count CHANGES (0↔N and count changes only — never per-tick): the
// frontend's background-work indicator adds its "system memory low"
// line while the count is above zero. The emission itself lives at the
// wiring seam (main → Budget.SetHoldNotify), because this package is a
// leaf and knows nothing about the app's event bus.
const EventWorkHold = "spectra:work-hold"

// waiter is ONE parked acquire, waiting on its own hand-off channel.
// granted records that a slot was handed to it (set under the pool
// mutex before ch closes), which is what lets an AcquireWait whose done
// fired concurrently resolve the race without losing the token.
type waiter struct {
	ch      chan struct{}
	granted bool
	heavy   *Heavy // non-nil for a heavy acquire (heavy.go): admitted by the growth rule too
}

// Budget is a pool of `size` work tokens: a COUNTING pool guarded by one
// mutex, with waiters parked on their own hand-off channel in FIFO
// order. Acquire takes a token out (held++), Release hands one back
// (held--, then the free slot is granted to the longest-waiting waiter),
// and SetSize resizes the pool. A GROW grants the new slots to parked
// waiters immediately — a waiter blocked while size=1 wakes the moment
// size grows — and a SHRINK never revokes tokens holders already have:
// the bound re-tightens as they drain.
//
// Why a counting pool and not the pre-filled channel this replaced
// (2026-11-13, for SetSize): a fixed-capacity channel cannot resize
// without abandoning waiters parked on it, and a waiter must be able to
// re-evaluate against the NEW size. Here every state change (acquire,
// release, resize, waiter enqueue/removal) happens under the one mutex
// and grants are delivered by closing the waiter's channel while still
// holding it — a closed channel delivers even if the waiter has not
// parked yet, so there are no lost wakeups, and no goroutine ever blocks
// while the mutex is held (the hand-off close never blocks), so the
// pool cannot deadlock on itself. There is no polling: a waiter sleeps
// on its channel until a grant closes it.
//
// NIL RECEIVER = UNBUDGETED, and every method is a deliberate no-op on
// it: Acquire/AcquireWait return immediately (AcquireWait reports true
// = "proceed"), Release and SetSize do nothing, Size reports
// MachineTokens() (an unbudgeted caller imposes no budget of its own —
// a worker pool sizing itself from it gets the whole machine). This is
// load-bearing, not incidental — every existing test constructs its
// subsystem WITHOUT a budget and must stay green unchanged; production
// wiring (main.go hands ONE budget to every consumer) is the invariant
// the nil path must never mask. Never "fix" a nil check away.
//
// Lock order (the invariant, pinned by
// library.TestTokenWaitPrecedesComputeLock): a token is ALWAYS
// acquired BEFORE a compute lock (the import pipeline's computeLock),
// never reversed. The recompute runner's slot is the same compute lock:
// a VISIBILITY run (the encounter build — owner 2026-12-14) takes its
// token before that slot too, and every other analysis run takes it
// WITHOUT a token and never waits for one, so those add no edge into the
// pool and the two still cannot cycle. The pool
// mutex itself is a leaf: it is never held while calling out, so no
// caller's lock can cycle against it either. ONE documented exception,
// inherited from the salvaged budgetmem gate: the free-memory query
// (headroomAllowsLocked) runs UNDER the mutex — it is a /proc/meminfo
// read or a single GlobalMemoryStatusEx call, it never blocks on our
// own heap and it takes no caller's lock, so it cannot cycle either
// (and holding the gate decision under the mutex is what makes a grant
// and its hold-count publication atomic).
//
// The gate, precisely (owner spec 2026-12-07, pinned by the headroom
// tests): the memory check happens BEFORE the token is handed out, so a
// held waiter owns NO token and holds no compute lock — with every job
// held, the pool is at held == 0 and the whole case is purely
// external-memory-bound (timer-woken), which is what makes it
// deadlock-free. Exact boundary: free memory <= headroom BLOCKS, >
// ALLOWS (headroomAllowsLocked). Fail-off: a failed platform query
// admits (ok = false → no gate), so a broken probe can never stall the
// pipeline. ADVISORY, not a guarantee: the check runs at start and
// memory can drop immediately after it (TOCTOU) — same honesty as the
// original budgetmem's live check — the headroom is an admission
// nudge, not a reservation, and nothing here re-checks a job already
// running. A held job is WOKEN two ways: our own Release re-checks
// (a finished job returning its memory), and the recheckInterval timer
// covers memory freed by external processes (see its note).
//
// Pairing: every Release must follow a successful Acquire. The counting
// pool cannot reproduce the old channel's stray-Release hang (a send on
// a full pool blocks): held never drops below zero, so a stray Release
// on a full pool is simply ignored — it can no longer grow the bound,
// and pairing is pinned by the tests rather than by a hang (deliberate
// change from the chan implementation).
type Budget struct {
	mu              sync.Mutex
	size            int           // total tokens (the parallel-work knob; SetSize clamps [1, MachineTokens()])
	held            int           // tokens currently out (never < 0; exceeds size only until holders drain after a shrink)
	waiters         []*waiter     // FIFO: parked acquires waiting for a slot
	headroom        int64         // free-memory gate, bytes (≤0 = off); SetHeadroom, default DefaultHeadroom
	firstReserve    int64         // reserve of a heavy kind not measured yet, bytes; SetFirstReserve (zero value: FirstJobReserve)
	firstReserveSet bool          // firstReserve was set (false = the FirstJobReserve default)
	hold            int           // jobs currently held by the gate (0 = none) — the published figure
	recheck         bool          // a recheck timer is armed (guarded by mu)
	interval        time.Duration // recheck cadence (0 = the default; tests inject)

	// notifyMu serializes hold publications (deliverHold) so the
	// frontend always ends on the LATEST count even when two state
	// changes race; published (guarded by notifyMu alone) is the last
	// count handed to notify, so only CHANGES are delivered — no
	// per-tick spam. notify itself is set once at wiring
	// (SetHoldNotify, before any acquire) and read under mu.
	notifyMu  sync.Mutex
	published int
	notify    func(held int)

	// Heavy jobs (heavy.go): heavyRunning counts the heavy tokens out
	// (reported or not), heavyGrowing is the ONE heavy job that has not
	// yet reported "done growing" (nil = none), growth keeps the largest
	// measured growth per kind until Spectra closes (never on disk),
	// memory is the sampling seam (nil = processMemory) and sampleEvery
	// its cadence (0 = heavySampleEvery).
	heavyRunning int
	heavyGrowing *Heavy
	growth       map[string]int64
	memory       func() uint64
	sampleEvery  time.Duration

	// The running heavy set (SetHeavyNotify, heavy.go): heavyRun is the
	// jobs holding a token, guarded by mu; heavyNotify by mu; heavyPublished
	// by heavyNotifyMu, which serializes each delivery.
	heavyRun       map[*Heavy]struct{}
	heavyNotify    func(names []string)
	heavyNotifyMu  sync.Mutex
	heavyPublished []string
}

// New returns a Budget of n tokens; n ≤ 0 falls back to
// MachineTokens() (a caller that doesn't size the budget gets the
// whole machine). New honors an explicit n as given — it is the wiring
// and test constructor; the USER-facing ceiling rule lives in SetSize
// (and in the pref clamp, prefs.clampParallelWork), both of which
// cannot exceed MachineTokens().
func New(n int) *Budget {
	if n <= 0 {
		n = MachineTokens()
	}
	// headroom starts at the user-facing default (1 GiB); production
	// overwrites it with the stored pref at the wiring seam
	// (prefs.wireHeadroom), so an unwired budget still gates.
	return &Budget{size: n, headroom: DefaultHeadroom, interval: recheckInterval, growth: map[string]int64{}}
}

// SetHeadroom sets the free-memory gate in bytes: budgeted work is only
// GRANTED a token while system free memory is strictly above this
// value (<= blocks, > allows — see headroomAllowsLocked). v <= 0 turns
// the gate off (nothing is ever held). A LOWERING re-grants immediately
// (held jobs start without waiting for the timer); a RAISING never
// revokes a token a holder already has — it applies to the next grant.
// No-op on a nil Budget (unbudgeted — see the type doc).
// Render geometry is shared per map (encounter.GeometryCache), so the memory
// this gate protects peaks at the sum over distinct in-flight maps, not per import.
func (b *Budget) SetHeadroom(v int64) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.headroom = v
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}

// Headroom reports the current gate value in bytes (the live value of
// the "memory headroom" setting). nil Budget reports the default.
func (b *Budget) Headroom() int64 {
	if b == nil {
		return DefaultHeadroom
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.headroom
}

// HoldCount reports how many jobs the gate is holding back RIGHT NOW:
// 0 when nothing is held (including work merely queued behind a token,
// or work waiting while memory is above the headroom — those are
// "queued", not "held", and must never be reported as a memory hold).
// It is the figure behind EventWorkHold's addendum, and it is only ever
// refreshed on a state change (enqueue, grant, cancellation removal,
// resize, headroom change) — never on a timer tick alone.
func (b *Budget) HoldCount() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hold
}

// SetHoldNotify registers the publication callback for hold-count
// CHANGES (0↔N and count changes — never per-tick). Call it once at
// wiring, BEFORE any acquire runs: the callback is read under the pool
// mutex but INVOKED outside it (deliverHold), and it must not call back
// into this budget. nil clears it (headless wiring, tests).
func (b *Budget) SetHoldNotify(fn func(held int)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.notify = fn
	b.mu.Unlock()
	b.deliverHold() // a hold already in hand is published to the new listener
}

// Size reports the pool's current token count — the live value of the
// "parallel work" setting. Production's import admission seam reads it
// per claim (library.Options.Concurrency = b.Size), so a resize applies
// to jobs already queued. A nil Budget reports MachineTokens(): the
// unbudgeted seam imposes no budget, so a pool sized from it runs at
// the machine's parallelism (see the type doc).
func (b *Budget) Size() int {
	if b == nil {
		return MachineTokens()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.size
}

// SetSize resizes the pool to n, clamped to [1, MachineTokens()] — the
// ceiling rule in code: the user-facing setting can never offer
// oversubscription, and the stored pref (prefs.clampParallelWork)
// clamps to the same bounds, so the two always agree. A GROW hands the
// new slots to parked waiters immediately (FIFO — a waiter blocked
// while size=1 wakes as soon as size grows); a SHRINK never revokes
// tokens holders already have — the bound re-tightens as they drain,
// and no queued work is admitted above the new size. No-op on a nil
// Budget (unbudgeted — see the type doc).
func (b *Budget) SetSize(n int) {
	if b == nil {
		return
	}
	if n < 1 {
		n = 1 // single-threaded floor (a degenerate request never zeroes the pool)
	}
	if max := MachineTokens(); n > max {
		n = max // the ceiling rule: never oversubscribe the machine
	}
	b.mu.Lock()
	b.size = n
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}

// headroomAllowsLocked answers the gate: may a token be granted right
// now? True when the gate is off (headroom <= 0), when the platform
// query FAILED (fail-off — a broken probe must never deadlock the
// pipeline: no query = no gate = work starts), and when free memory is
// STRICTLY above the headroom. The boundary is exact and pinned by the
// tests: avail <= headroom BLOCKS, avail > headroom ALLOWS.
//
// The metric is MemAvailable (Linux) / AvailPhys (Windows) — memory a
// new workload can take WITHOUT swapping, so reclaimable page cache
// COUNTS (deliberately not MemFree: an app that reads a lot of files
// would look starved while the kernel happily reclaims cache). This is
// the salvaged budgetmem query (ram_*.go), verbatim.
//
// ADVISORY: this runs at START only — see the type doc. It is an
// admission nudge, not a reservation; memory may drop the instant after
// this returns true, and a job already running is never re-checked.
// Called with b.mu held (the documented leaf exception in the type
// doc).
func (b *Budget) headroomAllowsLocked() bool {
	if b.headroom <= 0 {
		return true // gate off (a headroom of 0 = never hold)
	}
	avail, ok := availableRAM()
	if !ok {
		return true // fail-off: the query is unavailable, so there is no gate
	}
	return avail > b.headroom
}

// refreshHoldLocked recomputes the hold count (the figure behind
// EventWorkHold) and re-arms the re-check timer while — and ONLY while
// — the gate is holding something. A waiter counts as HELD only when it
// could take a free token right now if memory allowed: tokens full
// (held >= size) or memory above the headroom means the job is merely
// QUEUED and reports 0 (honesty: the "system memory low" addendum must
// never flash for a job that was about to start anyway). With FIFO
// head-blocking, every waiter behind a memory-held head is held too, so
// the count is len(waiters). Called with b.mu held; the query runs only
// when a waiter and a free token are both present.
func (b *Budget) refreshHoldLocked() {
	hold := 0
	if b.headBlockedByMemoryLocked() {
		hold = len(b.waiters)
	}
	b.hold = hold
	if hold > 0 {
		b.armRecheckLocked()
	}
}

// armRecheckLocked schedules ONE gate re-check after recheckInterval so
// memory freed by an EXTERNAL process is noticed (the liveness bridge —
// see recheckInterval). Called with b.mu held; AfterFunc only schedules
// (it never runs the callback inline), so the mutex is never held across
// a sleep. One timer at a time (b.recheck): the callback clears the
// flag under the mutex and re-grants, which re-arms only if the gate is
// STILL holding something — so the polling stops the moment nothing is
// held (never idle-poll).
func (b *Budget) armRecheckLocked() {
	if b.recheck {
		return
	}
	b.recheck = true
	interval := b.interval
	if interval <= 0 {
		interval = recheckInterval
	}
	time.AfterFunc(interval, func() {
		b.mu.Lock()
		b.recheck = false
		b.grant()
		b.mu.Unlock()
		b.deliverHold()
	})
}

// deliverHold publishes a hold-count CHANGE to the notify callback.
// Call AFTER unlocking (the pool mutex never wraps a call-out);
// notifyMu serializes publications so racing state changes cannot
// deliver out of order — the last one in always reads the freshest
// count, so the frontend cannot be left on a stale figure. Only changes
// reach the callback (published), so a steady state never spams.
func (b *Budget) deliverHold() {
	if b == nil {
		return
	}
	defer b.deliverHeavy() // the running heavy set changes with the same state changes
	b.notifyMu.Lock()
	defer b.notifyMu.Unlock()
	n := b.HoldCount() // the live figure — the accessor's production read
	b.mu.Lock()
	fn := b.notify
	b.mu.Unlock()
	if fn == nil || n == b.published {
		return
	}
	b.published = n
	fn(n)
}

// grant hands free slots to the longest-waiting waiters (FIFO), one per
// waiter, while BOTH conditions hold: a free token (held < size) AND —
// the gate — enough system free memory (headroomAllowsLocked). Called
// with b.mu held: it only touches pool state and closes hand-off
// channels (a close never blocks), so the mutex is never held across a
// park. A grow, every Release, the recheck timer and SetHeadroom all
// run it. Strict head-blocking: a head that cannot be admitted stops
// the line (no scanning ahead — the owner's "wait in queue"), and a
// memory-blocked head arms the re-check timer so externally freed
// memory is noticed (see refreshHoldLocked).
func (b *Budget) grant() {
	memOK, checked := false, false
	for len(b.waiters) > 0 {
		if b.held >= b.size {
			break // count ceiling: Release/SetSize re-grant, no timer needed
		}
		w := b.waiters[0]
		if h := w.heavy; h != nil {
			// A heavy head: with another heavy job running it waits for
			// that job to report "done growing" (QUEUED, not held by
			// memory), then for memory above headroom + its reserve.
			if b.heavyRunning > 0 {
				if b.heavyGrowing != nil {
					break
				}
				if !b.heavyMemOKLocked(h.kind) {
					break
				}
			}
		} else {
			if !checked { // one query per pass, not per waiter
				memOK = b.headroomAllowsLocked()
				checked = true
			}
			if !memOK {
				break // the gate holds the line (head blocked — no token is handed out)
			}
		}
		b.waiters = b.waiters[1:]
		w.granted = true
		b.held++
		if h := w.heavy; h != nil {
			b.startHeavyLocked(h)
			checked = false // a heavy grant is followed by a fresh memory query
		}
		close(w.ch)
	}
	b.refreshHoldLocked()
}

// Acquire blocks until a token is taken out of the pool. No-op on a
// nil Budget (unbudgeted — see the type doc).
func (b *Budget) Acquire() {
	// A nil done never fires, so this IS the plain blocking wait: the
	// fast path takes a free slot, otherwise we park FIFO like every
	// other acquire.
	_ = b.AcquireWait(nil)
}

// AcquireWait blocks until a token is taken AND the free-memory gate
// admits a start (see the type doc) — returning false WITHOUT taking
// one if done fires first — the cancel/shutdown path (a token-waiting
// import job's ctx, so Shutdown/Cancel unblocks its worker; see
// library.worker). nil Budget reports true immediately. A job parked by
// the gate holds NO token: it is simply queued, and it starts when
// memory frees (Release or the recheck timer) or when the setting is
// lowered.
//
// When done has ALREADY fired and a token is also free AND the queue is
// empty, the token check wins (this reports true): the caller got a
// token it must Release and it must still respect done itself — the
// import pipeline does (its parse aborts on the cancelled ctx). The
// chan implementation picked randomly in that state; either outcome was
// always legal, and taking the token is the cheaper, allocation-free
// one. Otherwise a fired done resolves through the park path below and
// reports false — a cancelled job never starts behind the gate either.
//
// done firing while we are parked resolves under the pool mutex: if a
// grant landed in the same instant (w.granted), the token is already
// ours and this reports true; otherwise we remove ourselves from the
// queue and report false with no token taken — no token can be lost to
// the race because grants and removals serialize on the same mutex.
func (b *Budget) AcquireWait(done <-chan struct{}) bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	// Fast path: queue EMPTY (nobody may jump a parked waiter — with the
	// gate, waiters can sit on free tokens, so barging would be visible),
	// a free token, AND the gate allows a start.
	if len(b.waiters) == 0 && b.held < b.size && b.headroomAllowsLocked() {
		b.held++
		b.mu.Unlock()
		b.deliverHold()
		return true
	}
	return b.parkLocked(&waiter{ch: make(chan struct{})}, done)
}

// parkLocked enqueues w and waits for its grant or done. Called with
// b.mu held; it releases the mutex. A grant that is possible at once
// (a heavy job behind no heavy job) lands here and resolves at once.
func (b *Budget) parkLocked(w *waiter, done <-chan struct{}) bool {
	b.waiters = append(b.waiters, w)
	b.grant() // a grant possible right now lands here; grant also publishes the hold
	b.mu.Unlock()
	b.deliverHold()

	select {
	case <-w.ch: // a slot was granted to us (accounted under the mutex)
		return true
	case <-done:
		b.mu.Lock()
		if w.granted {
			// A grant won the race: the token is already ours — report
			// true (the caller must Release it and still respect done).
			b.mu.Unlock()
			return true
		}
		// Still queued: take ourselves out; no token was taken. Only
		// grant() removes waiters, and granted is false, so we are
		// still in the list.
		for i, x := range b.waiters {
			if x == w {
				b.waiters = append(b.waiters[:i], b.waiters[i+1:]...)
				break
			}
		}
		b.refreshHoldLocked() // one held job fewer (or none left)
		b.mu.Unlock()
		b.deliverHold()
		return false
	}
}

// Release hands a held token back to the pool: the slot is granted to
// the longest-waiting waiter when there is one (held drops, then grant
// hands it straight on — and grant re-runs the free-memory gate, so a
// token returned while the machine is still low on memory does NOT start
// the next job), else held simply drops. This is wake source (a) for
// the gate: memory freed by OUR jobs finishes here. No-op on a nil
// Budget.
func (b *Budget) Release() {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.held > 0 {
		b.held--
	}
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}
