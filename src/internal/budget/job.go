package budget

import (
	"log"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sort"
	"time"
)

// The memory allowance (owner's rule, 2026-12-30). Every budgeted job has a
// TYPE (its kind; a render also has a name, the map). A job's placeholder is
// the memory its type is known to need when it is granted: the type's peak.
// Admission is by the allowance of the whole machine:
//
//	actual      = Spectra's memory in use now (processMemory): committed memory minus
//	              the released heap minus the free heap Go still holds for reuse
//	idle        = Spectra's memory in use with no job running
//	expected    = idle + the placeholders of the running jobs
//	outstanding = max(0, expected - actual)   (what the running jobs still have to take)
//	available   = the platform's free memory (MemAvailable) plus Spectra's free heap,
//	              which a job reuses without asking the OS for anything
//	allowance   = available - outstanding
//
// A job starts when allowance > headroom + its placeholder and a token is free.
// The double count is avoided by construction: a running job's memory is in
// actual and its placeholder is in expected, and only the excess of expected
// over actual is outstanding. As the job takes its memory, available falls and
// outstanding falls by the same amount. Nothing is ever split per job.
//
// No job waits for another one to finish growing, and none is run alone to
// measure it. Nothing running: a job always starts. Order is FIFO, no overtaking.
//
// Peaks (the placeholders) are measured, never estimated, and kept in memory
// only:
//   - Sampling: while any job runs, Spectra's memory is read every
//     sampleInterval (100 ms), for the whole life of the job.
//   - A job that held a token alone, from grant to release, records its peak
//     over idle for its type. That clean reading replaces the recorded peak.
//   - When ALL running jobs are of one type and (actual - idle) is above the sum
//     of their placeholders, that type's peak is raised to (actual - idle) divided
//     by the number of running jobs: at least one of them needed that much. Such
//     a reading only raises the peak; it is an estimate while jobs overlap.
//   - Mixed types record nothing. A measurement replaces the starting value, and
//     a placeholder already granted is never changed by a later measurement.
//   - Before a non-final release, the finished job's garbage is collected, so the
//     memory it leaves is free heap and not charged to the jobs still running.
//
// Starting values before any measurement: renders (KindMapDrawing) use the
// first-job reserve setting (FirstJobReserve by default); demo imports and
// visibility runs use the measured ImportReserve and VisibilityReserve. Any
// other kind has no placeholder until it is measured, though its real memory
// still counts in actual.
//
// Idle: when the last job ends, freed memory is returned to the OS and Spectra's
// memory is sampled as the idle sample. At the next first start, idle is the
// lower of that sample and the current reading.

// The kinds of the budgeted jobs. A render's kind starts at the first-job
// reserve, a demo import and a visibility run at their measured figures, and
// the others have no placeholder until measured.
const (
	KindMapDrawing = "map-drawing"
	KindMapRead    = "map-read"
	KindDemoImport = "demo-import"
	KindVisibility = "visibility"
)

// ImportReserve is the starting placeholder of a demo import: 2 GiB. It applies
// until the first import is measured. The seven golden demos, each alone on the
// after-fix accounting (2026-12-31): 0.78 to 1.83 GiB peak, the largest de_ancient.
// 2 GiB is above that peak; the measured peak replaces it at the first recording.
const ImportReserve int64 = 2 << 30

// VisibilityReserve is the starting placeholder of a visibility rebuild: 1.6
// GiB, the measured rebuild growth (2026-12-28).
const VisibilityReserve int64 = 8 << 30 / 5

// FirstJobReserve is the DEFAULT starting placeholder of a render, the
// "First-job reserve" setting's default (SetFirstReserve overrides it per
// budget). 4 GiB is the highest peak of the whole process over all supported
// maps at the default map detail, each drawn alone (2026-12-28: 1.8 to 4.0
// GiB, the highest on de_train). The top detail (4K) stays under it on the
// largest maps: de_train 3.9, de_inferno 3.7.
const FirstJobReserve int64 = 4 << 30

// sampleInterval is the cadence of the memory sampling while a job runs.
const sampleInterval = 100 * time.Millisecond

// Job is one granted budgeted job. It holds a token from Acquire until
// Release. A nil *Job (an unbudgeted caller, or a cancelled wait) is valid:
// Release does nothing on it. Its fields are guarded by b.mu.
type Job struct {
	b           *Budget
	kind, name  string // name: the map of a render (listed in the running set); "" = not listed
	placeholder int64  // bytes counted in expected until Release
	peak        int64  // the largest memory seen while it held a token
	overlapped  bool   // another job held a token while this one did
	clean       bool   // granted from a clean baseline (no release since idle was sampled)
	released    bool
}

// Release gives the job's token back and removes its placeholder: the memory
// it holds is then real in actual alone. The placeholder stays until here,
// never earlier, so the job's memory is not counted twice. Idempotent and nil
// safe.
func (j *Job) Release() {
	if j == nil || j.b == nil {
		return
	}
	b := j.b
	b.mu.Lock()
	others := len(b.running) > 1
	if others {
		// A release while others run leaves the survivors carrying this job's
		// live caches: their readings are contaminated until idle is resampled.
		b.dirty = true
	}
	b.mu.Unlock()
	if others {
		// The finished job's garbage must not be charged to the jobs still
		// running: collect it now, so its memory is free heap (reusable,
		// counted as available) rather than in use.
		runtime.GC()
	}
	b.mu.Lock()
	if j.released {
		b.mu.Unlock()
		return
	}
	j.released = true
	if v := b.read(); v > j.peak {
		j.peak = v
	}
	if !j.overlapped && j.clean {
		b.measureLocked(j.kind, j.peak-b.idle, "alone")
	}
	delete(b.running, j)
	b.perKind[j.kind]--
	if b.perKind[j.kind] == 0 {
		delete(b.perKind, j.kind)
	}
	b.placed -= j.placeholder
	if b.held > 0 {
		b.held--
	}
	last := len(b.running) == 0
	if last {
		close(b.stopSampler)
		b.stopSampler = nil
	}
	b.grant()
	b.mu.Unlock()
	b.deliverHold()
	if last {
		b.settleIdle()
	}
}

// startLocked is the grant of a job (called from grant with b.mu held): its
// placeholder is counted from now, the first start fixes idle, and the
// sampler runs while anything does.
func (b *Budget) startLocked(j *Job, ph int64) {
	j.placeholder = ph
	j.clean = !b.dirty
	if len(b.running) == 0 {
		b.idle = b.idleNowLocked()
		b.stopSampler = make(chan struct{})
		go b.sampleLoop(b.stopSampler)
	}
	j.peak = b.read()
	b.running[j] = struct{}{}
	b.perKind[j.kind]++
	b.placed += ph
	if len(b.running) > 1 {
		for r := range b.running {
			r.overlapped = true
		}
	}
}

// logAdmitLocked logs one admission decision with the figures it was made on
// (b.mu held): the free memory, what the running jobs still have to take, and
// the in-use, free and idle memory behind them.
func (b *Budget) logAdmitLocked(what string, j *Job, ph int64) {
	avail, _ := b.availableLocked()
	log.Printf("budget: %s kind=%s name=%q placeholder=%d available=%d outstanding=%d in-use=%d free-heap=%d idle=%d placed=%d running=%d headroom=%d",
		what, j.kind, j.name, ph, avail, b.outstandingLocked(), b.read(), b.retainedNow(), b.idle, b.placed, len(b.running), b.headroom)
}

// idleNowLocked is the idle figure at a first start (b.mu held): the lower of
// the last idle sample and the current reading.
func (b *Budget) idleNowLocked() int64 {
	cur := b.read()
	if b.haveIdle && b.idleSample < cur {
		return b.idleSample
	}
	return cur
}

// settleIdle runs after the last job ends, outside the lock: freed memory goes
// back to the OS, then Spectra's memory is sampled if nothing runs yet.
func (b *Budget) settleIdle() {
	debug.FreeOSMemory()
	b.mu.Lock()
	if len(b.running) == 0 {
		b.idleSample = b.read()
		b.haveIdle = true
		b.dirty = false // idle is fresh again: readings may be recorded
	}
	b.mu.Unlock()
}

// sampleLoop reads Spectra's memory every sampleInterval until stop closes.
// The read runs outside the mutex; the sample is observed under it.
func (b *Budget) sampleLoop(stop <-chan struct{}) {
	t := time.NewTicker(sampleInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			v := b.read()
			b.mu.Lock()
			b.observeLocked(v)
			b.mu.Unlock()
		}
	}
}

// observeLocked folds one memory reading into the running jobs' peaks and the
// per-type measurement (b.mu held). See the file comment for the rule.
func (b *Budget) observeLocked(v int64) {
	for j := range b.running {
		if v > j.peak {
			j.peak = v
		}
	}
	if len(b.perKind) != 1 {
		return // mixed types record nothing
	}
	if b.dirty {
		return // a survivor of a release: its reading carries finished jobs' caches
	}
	var kind string
	for k := range b.perKind {
		kind = k
	}
	n := int64(len(b.running))
	if g := v - b.idle; g > b.placed {
		b.measureLocked(kind, g/n, "sampled")
	}
}

// measureLocked records a measured growth for a kind (b.mu held) and logs
// each change. via says how it was measured. A job that held the machine alone
// ("alone") is the cleanest reading and replaces the recorded peak, so a bad
// earlier reading is corrected. A reading taken while other jobs ran
// ("sampled") only raises it: its share of the growth is an estimate.
func (b *Budget) measureLocked(kind string, g int64, via string) {
	if g <= 0 {
		return
	}
	p, ok := b.peaks[kind]
	if via == "alone" {
		if ok && g == p {
			return
		}
	} else if ok && g <= p {
		return
	}
	b.peaks[kind] = g
	log.Printf("budget: peak recorded kind=%s bytes=%d via=%s (was %d, in use %d, idle %d)",
		kind, g, via, p, b.read(), b.idle)
}

// probingLocked reports whether a job of kind must wait for the one of its kind that runs (b.mu held). A kind
// with a starting placeholder and no measured peak runs one job at a time: the first job runs alone, so its reading is clean
// ("alone"); jobs that overlapped never record one, so without this a batch would stay on the starting
// value forever. Once the kind is measured, the allowance admits the rest.
func (b *Budget) probingLocked(kind string) bool {
	if _, ok := b.peaks[kind]; ok {
		return false
	}
	if b.reserveLocked(kind) == 0 {
		return false // no starting placeholder: the memory gate does not count it, so there is nothing to measure
	}
	return b.perKind[kind] > 0
}

// reserveLocked is the placeholder a job of kind gets when granted (b.mu held):
// its measured peak, or its starting value before any measurement.
func (b *Budget) reserveLocked(kind string) int64 {
	if p, ok := b.peaks[kind]; ok {
		return p
	}
	switch kind {
	case KindMapDrawing:
		return b.firstReserveLocked()
	case KindDemoImport:
		return ImportReserve
	case KindVisibility:
		return VisibilityReserve
	}
	return 0
}

// outstandingLocked is what the running jobs still have to take: max(0,
// expected - actual), with expected = idle + the placeholders (b.mu held). It is
// 0 when nothing runs.
func (b *Budget) outstandingLocked() int64 {
	if len(b.running) == 0 {
		return 0
	}
	if o := b.idle + b.placed - b.read(); o > 0 {
		return o
	}
	return 0
}

// admitLocked is the start rule's memory half (b.mu held): a job with
// placeholder ph may start when allowance > headroom + ph. Nothing running
// always admits. The gate off (headroom <= 0) or a failed query admits, as
// before the allowance existed.
func (b *Budget) admitLocked(ph int64) bool {
	if b.headroom <= 0 {
		return true
	}
	avail, ok := b.availableLocked()
	if !ok || len(b.running) == 0 {
		return true
	}
	return avail-b.outstandingLocked() > b.headroom+ph
}

// headBlockedByMemoryLocked reports whether the head of the queue is held by
// memory (the hold count's rule, b.mu held).
func (b *Budget) headBlockedByMemoryLocked() bool {
	if len(b.waiters) == 0 || b.held >= b.size {
		return false
	}
	return !b.admitLocked(b.reserveLocked(b.waiters[0].job.kind))
}

// MemoryShort reports whether a job of kind would be held by memory right now:
// the allowance (with nothing running, the free memory) at or below headroom +
// the kind's placeholder, the memory half of the start rule itself. False when
// the gate is off, the query fails, or the budget is nil. Used to warn before a
// user starts work that will grow heavily.
func (b *Budget) MemoryShort(kind string) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.headroom <= 0 {
		return false
	}
	avail, ok := b.availableLocked()
	if !ok {
		return false
	}
	return avail-b.outstandingLocked() <= b.headroom+b.reserveLocked(kind)
}

// SetFirstReserve sets the starting placeholder of renders with no measurement
// yet (the "First-job reserve" setting), in bytes; a negative value is 0. A
// measured kind keeps its measurement. A LOWERING re-grants at once, like
// SetHeadroom; a raising applies to the next grant. No-op on a nil Budget.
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

// FirstReserve reports the render starting placeholder in bytes: the set value,
// or FirstJobReserve when none was set. nil Budget reports the default.
func (b *Budget) FirstReserve() int64 {
	if b == nil {
		return FirstJobReserve
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.firstReserveLocked()
}

// firstReserveLocked is the unmeasured render placeholder (b.mu held).
func (b *Budget) firstReserveLocked() int64 {
	if b.firstReserveSet {
		return b.firstReserve
	}
	return FirstJobReserve
}

// read is the memory seam: Spectra's memory now (the default reads
// runtime/metrics, which never takes a Budget lock).
func (b *Budget) read() int64 {
	if b.memory != nil {
		return int64(b.memory())
	}
	return int64(processMemory())
}

// processMemory is the default sampling seam: Spectra's memory in use. That is
// the committed memory that is not returned to the OS (total classes minus the
// released heap) minus the free heap that is still held for reuse. Free heap is
// not in use: a new allocation takes it without asking the OS for anything, and
// availableLocked counts it as available. Read from runtime/metrics, which never
// takes a Budget lock.
func processMemory() uint64 {
	total, released, free := goMemory()
	if released+free > total {
		return 0
	}
	return total - released - free
}

// processRetained is the default free-memory seam: heap that Go holds free but
// has not returned to the OS. It is still resident (so MemAvailable does not
// count it) and it is reusable by any job without growing the process.
func processRetained() uint64 {
	_, _, free := goMemory()
	return free
}

// goMemory reads the three runtime figures the accounting uses: committed
// memory, the released heap and the free heap that is not yet released.
func goMemory() (total, released, free uint64) {
	s := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	metrics.Read(s)
	for _, x := range s {
		if x.Value.Kind() != metrics.KindUint64 {
			return 0, 0, 0
		}
	}
	return s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Uint64()
}

// platformFree is the free-memory query of this budget: its own (NewSeeded), else the platform's.
func (b *Budget) platformFree() (int64, bool) {
	if b.free != nil {
		return b.free()
	}
	return availableRAM()
}

// availableLocked is the memory a new job can take (b.mu held): the platform's
// MemAvailable plus Spectra's free heap, which Go reuses before it needs more
// from the OS. ok = false when the platform query fails (the gate fails off).
func (b *Budget) availableLocked() (int64, bool) {
	avail, ok := b.platformFree()
	if !ok {
		return 0, false
	}
	return avail + int64(b.retainedNow()), true
}

// retainedNow reads the free heap seam (0 when a test injects only the memory
// seam, so its figures stay exact).
func (b *Budget) retainedNow() uint64 {
	if b.retained != nil {
		return b.retained()
	}
	if b.memory != nil {
		return 0
	}
	return processRetained()
}

// SetHeavyNotify registers the callback for CHANGES of the running set: the
// names of the named jobs (the maps of the renders) holding a token, sorted.
// Unnamed jobs are not listed. It is called OUTSIDE the pool mutex, one call at
// a time and in order (heavyNotifyMu), always with the freshest set, and never
// on a steady state. Set it once at wiring; it must not call back into this
// budget. nil clears it.
func (b *Budget) SetHeavyNotify(fn func(names []string)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.heavyNotify = fn
	b.mu.Unlock()
	b.deliverRunning()
}

func (b *Budget) runningNamesLocked() []string {
	names := make([]string, 0, len(b.running))
	for j := range b.running {
		if j.name != "" {
			names = append(names, j.name)
		}
	}
	sort.Strings(names)
	return names
}

// deliverRunning publishes a CHANGE of the running set to the heavy notify
// callback. heavyNotifyMu serializes the whole read, compare and call, so the
// calls come in order and each one carries the set as it is then.
func (b *Budget) deliverRunning() {
	if b == nil {
		return
	}
	b.heavyNotifyMu.Lock()
	defer b.heavyNotifyMu.Unlock()
	b.mu.Lock()
	fn := b.heavyNotify
	names := b.runningNamesLocked()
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
