package budget

import (
	"runtime/metrics"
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

// FirstJobReserve is the reserve of a heavy kind that has no measurement
// yet. PLACEHOLDER: 3 GiB, a general constant; it is to be set from a
// measurement of all maps.
const FirstJobReserve int64 = 3 << 30

// heavySampleEvery is the default cadence of the growth sampling.
const heavySampleEvery = 100 * time.Millisecond

// Heavy is one granted heavy acquire. A nil *Heavy (an unbudgeted
// caller, or a cancelled wait) is valid: DoneGrowing and Release do
// nothing on it.
type Heavy struct {
	b    *Budget
	kind string

	// guarded by b.mu
	start, peak uint64
	stop        chan struct{}
	reported    bool // DoneGrowing ran (the growth is recorded)
	stopped     bool // sampling ended (stop closed)
	released    bool // the token is back
}

// AcquireHeavy is AcquireHeavyWait without a cancel path.
func (b *Budget) AcquireHeavy(kind string) *Heavy {
	return b.AcquireHeavyWait(kind, nil)
}

// AcquireHeavyWait blocks until a heavy job of kind may start (see the
// file comment) and returns its Heavy, or nil if done fires first (no
// token is taken). nil Budget returns nil (unbudgeted).
func (b *Budget) AcquireHeavyWait(kind string, done <-chan struct{}) *Heavy {
	if b == nil {
		return nil
	}
	h := &Heavy{b: b, kind: kind}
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

// reserveLocked is the reserve of a kind: its largest measured growth,
// or FirstJobReserve while the kind has no measurement.
func (b *Budget) reserveLocked(kind string) int64 {
	if g, ok := b.growth[kind]; ok {
		return g
	}
	return FirstJobReserve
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
