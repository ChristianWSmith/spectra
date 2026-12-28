package budget

import (
	"runtime/metrics"
	"sort"
	"time"
)

// Heavy jobs: the memory-growth rule on top of the token pool (owner's
// rules, 2026-12-27). A heavy job takes ONE token like any other job,
// but its memory GROWTH is serialized: only one heavy job at a time may
// be growing, where growing ends when the job reports DoneGrowing (once,
// when it has grown to the majority of its maximum), or when it ends
// (Release, a failure or a panic clears it). Growth is measured per KIND
// of job: the largest measured growth of a kind is the reserve the next
// job of that kind must find free on top of the headroom, and a kind not
// measured yet uses FirstJobReserve. The measurements live in memory
// until Spectra closes; nothing is stored on disk.
//
// Start rule for a heavy job (grant): no other heavy job is growing, a
// free token, and free memory > headroom + reserve. When no other heavy
// job runs at all, a heavy job never waits for memory: it goes ahead.
// A heavy job waiting only for another one to report is QUEUED, not
// held by memory: it is not counted in HoldCount and needs no timer
// (DoneGrowing and Release wake it). Ordinary jobs keep the headroom
// rule exactly as before.

// FirstJobReserve is the DEFAULT reserve of a heavy kind that has no
// measurement yet. The "First-job reserve" setting overrides it per
// budget (SetFirstReserve); this constant is what an unset pref means.
// It is a general constant, not a value per map. 4 GiB is the highest
// peak of the whole process over all supported maps at the default map
// detail, each drawn alone (2026-12-28: 1.8 to 4.0 GiB, the highest on
// de_train). The top detail (4K) stays under it on the largest maps:
// de_train 3.9, de_inferno 3.7. It also covers the growth of the ordinary
// jobs measured that day: a demo import 0.9 to 2.2 GiB, a read of seven
// maps 1.9, a visibility rebuild 1.6.
const FirstJobReserve int64 = 4 << 30

// heavySampleEvery is the default cadence of the growth sampling.
const heavySampleEvery = 100 * time.Millisecond

// Heavy is one granted heavy acquire. A nil *Heavy (an unbudgeted
// caller, or a cancelled wait) is valid: DoneGrowing and Release do
// nothing on it.
type Heavy struct {
	b    *Budget
	kind string
	name string // the job's name (the map) in the running set; "" = the kind

	// guarded by b.mu
	start, peak uint64
	stop        chan struct{}
	reported    bool // DoneGrowing ran (the growth is recorded)
	stopped     bool // sampling ended (stop closed)
	released    bool // the token is back
}

// AcquireHeavyNamedWait is AcquireHeavyNamed that gives the wait up when done fires first: ok is false then, and
// no token is taken. A nil Budget is unbudgeted: a nil Heavy with ok true. Release on the returned Heavy is nil safe.
func (b *Budget) AcquireHeavyNamedWait(done <-chan struct{}, kind, name string) (h *Heavy, ok bool) {
	if b == nil {
		return nil, true
	}
	h = b.acquireHeavy(kind, name, done)
	return h, h != nil
}

// acquireHeavy blocks until a heavy job of kind may start (see the
// file comment) and returns its Heavy, or nil if done fires first (no
// token is taken). nil Budget returns nil (unbudgeted).
func (b *Budget) acquireHeavy(kind, name string, done <-chan struct{}) *Heavy {
	if b == nil {
		return nil
	}
	h := &Heavy{b: b, kind: kind, name: name}
	b.mu.Lock()
	if !b.parkLocked(&waiter{ch: make(chan struct{}), heavy: h}, done) {
		return nil
	}
	return h
}

// DoneGrowing reports, once, that the job has grown to the majority of
// its maximum: the growth so far is recorded for its kind (the largest
// value is kept), the growing slot opens for the next heavy job, and the
// sampling ends. The job keeps its token until Release. Idempotent and
// nil safe.
func (h *Heavy) DoneGrowing() {
	if h == nil || h.b == nil {
		return
	}
	b := h.b
	b.mu.Lock()
	if h.reported || h.released {
		b.mu.Unlock()
		return
	}
	h.reported = true
	h.recordLocked(b.readMemoryLocked())
	var growth int64
	if h.peak > h.start {
		growth = int64(h.peak - h.start)
	}
	if cur, ok := b.growth[h.kind]; !ok || growth > cur {
		b.growth[h.kind] = growth
	}
	h.stopLocked()
	if b.heavyGrowing == h {
		b.heavyGrowing = nil
	}
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}

// Release hands the heavy job's token back and clears its growth if it
// has not reported (no measurement is taken from an unreported job).
// Idempotent and nil safe.
func (h *Heavy) Release() {
	if h == nil || h.b == nil {
		return
	}
	b := h.b
	b.mu.Lock()
	if h.released {
		b.mu.Unlock()
		return
	}
	h.released = true
	h.stopLocked()
	if b.heavyGrowing == h {
		b.heavyGrowing = nil
	}
	if b.heavyRunning > 0 {
		b.heavyRunning--
	}
	delete(b.heavyRun, h)
	if b.held > 0 {
		b.held--
	}
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}

// startHeavyLocked is the grant of a heavy job (called from grant with
// b.mu held): it opens the growing slot, takes the start sample and
// starts the sampler, which ends on stopLocked.
func (b *Budget) startHeavyLocked(h *Heavy) {
	b.heavyRunning++
	if b.heavyRun == nil {
		b.heavyRun = map[*Heavy]struct{}{}
	}
	b.heavyRun[h] = struct{}{}
	b.heavyGrowing = h
	h.start = b.readMemoryLocked()
	h.peak = h.start
	h.stop = make(chan struct{})
	every := b.sampleEvery
	if every <= 0 {
		every = heavySampleEvery
	}
	read := b.memory
	if read == nil {
		read = processMemory
	}
	go h.sampleLoop(h.stop, every, read)
}

// sampleLoop samples the process memory every `every` until stop closes.
// read runs outside the mutex; the sample is recorded under it.
func (h *Heavy) sampleLoop(stop <-chan struct{}, every time.Duration, read func() uint64) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			v := read()
			h.b.mu.Lock()
			h.recordLocked(v)
			h.b.mu.Unlock()
		}
	}
}

// recordLocked keeps the highest sample (b.mu held).
func (h *Heavy) recordLocked(v uint64) {
	if !h.stopped && v > h.peak {
		h.peak = v
	}
}

// stopLocked ends the sampling exactly once (b.mu held).
func (h *Heavy) stopLocked() {
	if !h.stopped && h.stop != nil {
		h.stopped = true
		close(h.stop)
	}
}

// readMemoryLocked reads the sampling seam (b.mu held; the default
// reads runtime/metrics, which never takes a Budget lock).
func (b *Budget) readMemoryLocked() uint64 {
	if b.memory != nil {
		return b.memory()
	}
	return processMemory()
}

// heavyMemOKLocked is the memory half of the heavy start rule: free
// memory must be above headroom + the kind's reserve. A gate that is off
// (headroom <= 0) or a failed query admits, as for ordinary jobs.
func (b *Budget) heavyMemOKLocked(kind string) bool {
	if b.headroom <= 0 {
		return true
	}
	avail, ok := availableRAM()
	if !ok {
		return true
	}
	return avail > b.headroom+b.reserveLocked(kind)
}

// MemoryShort reports whether a heavy job of kind would be held by free
// memory right now: free memory at or below headroom + the kind's reserve,
// the memory half of the start rule itself (nothing is copied from it).
// False when the gate is off, the query fails, or the budget is nil.
// Used to warn before a user starts work that will grow heavily.
func (b *Budget) MemoryShort(kind string) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.headroom <= 0 {
		return false
	}
	avail, ok := availableRAM()
	if !ok {
		return false
	}
	return avail <= b.headroom+b.reserveLocked(kind)
}

// SetFirstReserve sets the reserve of a heavy kind with no measurement
// yet (the "First-job reserve" setting), in bytes; a negative value is
// 0. A measured kind keeps its measured growth. A LOWERING re-grants at
// once, like SetHeadroom, so a waiting heavy job is looked at again; a
// raising applies to the next grant. No-op on a nil Budget.
func (b *Budget) SetFirstReserve(v int64) {
	if b == nil {
		return
	}
	if v < 0 {
		v = 0
	}
	b.mu.Lock()
	b.firstReserve, b.firstReserveSet = v, true
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
}

// FirstReserve reports the reserve of an unmeasured heavy kind in bytes:
// the set value, or FirstJobReserve when none was set. nil Budget reports
// the default.
func (b *Budget) FirstReserve() int64 {
	if b == nil {
		return FirstJobReserve
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.firstReserveLocked()
}

// firstReserveLocked is the unmeasured reserve (b.mu held).
func (b *Budget) firstReserveLocked() int64 {
	if b.firstReserveSet {
		return b.firstReserve
	}
	return FirstJobReserve
}

// reserveLocked is the reserve of a kind: its largest measured growth,
// or the first-job reserve (FirstReserve) while the kind has no measurement.
func (b *Budget) reserveLocked(kind string) int64 {
	if g, ok := b.growth[kind]; ok {
		return g
	}
	return b.firstReserveLocked()
}

// headBlockedByMemoryLocked reports whether the head of the queue is
// held by free memory (the hold count's rule, b.mu held). A heavy head
// behind another growing heavy job is queued, not held; a heavy head
// with no heavy job running goes ahead without a memory check.
func (b *Budget) headBlockedByMemoryLocked() bool {
	if len(b.waiters) == 0 || b.held >= b.size {
		return false
	}
	if h := b.waiters[0].heavy; h != nil {
		if b.heavyRunning == 0 || b.heavyGrowing != nil {
			return false
		}
		return !b.heavyMemOKLocked(h.kind)
	}
	return !b.headroomAllowsLocked()
}

// processMemory is the default sampling seam: the process's committed
// memory that is not returned to the OS (total classes minus the released
// heap), from runtime/metrics. It never blocks on the Budget.
func processMemory() uint64 {
	s := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
	}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 || s[1].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	total, released := s[0].Value.Uint64(), s[1].Value.Uint64()
	if released > total {
		return 0
	}
	return total - released
}

// SetHeavyNotify registers the callback for CHANGES of the running set:
// the names (the job's name, or its kind when unnamed) of the heavy jobs
// holding a token, sorted. It is called OUTSIDE the pool mutex, one call
// at a time and in order (heavyNotifyMu), always with the freshest set,
// and never on a steady state. Set it once at wiring; it must not call
// back into this budget. nil clears it.
func (b *Budget) SetHeavyNotify(fn func(names []string)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.heavyNotify = fn
	b.mu.Unlock()
	b.deliverHeavy()
}

func (b *Budget) runningHeavyLocked() []string {
	names := make([]string, 0, len(b.heavyRun))
	for h := range b.heavyRun {
		n := h.name
		if n == "" {
			n = h.kind
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// deliverHeavy publishes a CHANGE of the running set to the heavy notify
// callback. heavyNotifyMu serializes the whole read, compare and call, so
// the calls come in order and each one carries the set as it is then.
func (b *Budget) deliverHeavy() {
	if b == nil {
		return
	}
	b.heavyNotifyMu.Lock()
	defer b.heavyNotifyMu.Unlock()
	b.mu.Lock()
	fn := b.heavyNotify
	names := b.runningHeavyLocked()
	b.mu.Unlock()
	if fn == nil || sameNames(names, b.heavyPublished) {
		return
	}
	b.heavyPublished = names
	fn(names)
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
