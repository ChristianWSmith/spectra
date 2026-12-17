package writeback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"
)

// Mode selects when pending ops apply (plan 4.2).
type Mode int

const (
	// Deferred applies pending ops as soon as the writer has work: the
	// production and CLI mode.
	Deferred Mode = iota
	// Manual applies nothing until a fence (or a ticket's Wait) asks for
	// an op, so tests can hold writes pending as long as they like.
	Manual
)

// Options configures a Writer. The zero value is usable: BatchMaxOps
// defaults to 64 and BatchBudget to 25 ms (plan 4.2's starting budget).
type Options struct {
	Mode        Mode
	BatchMaxOps int
	BatchBudget time.Duration
	// OnApplied runs after a batch commits, once per applied op, off the
	// writer's lock: (op, seq, nil). Overlay compare-and-delete (plan 4.8)
	// hangs off it. No fence or ticket wait on that op returns until this
	// callback has returned (the callback-ordering rule, releaseAfter),
	// so a callback must not fence the writer itself — it would wait on
	// the release that follows it.
	OnApplied func(Op, uint64, error)
	// OnDrop runs when a Derived op fails its retry (and for an op
	// discarded at Close, with a nil error): (op, seq, the apply error).
	// No fence or ticket wait on that op returns until this callback has
	// returned (the callback-ordering rule, releaseAfter) — a settle
	// that reports the drop can assume the tenant recorded it.
	OnDrop func(Op, uint64, error)
	// OnError runs for the Durable op whose retry failure halts the
	// writer: (op, seq, the apply error). There is no Unblock: recovery
	// is a restart, which replays the journal (plan 4.2). The failed
	// op's waiters release after this callback, like OnDrop's.
	OnError func(Op, uint64, error)
	// OnAuditViolation receives a Writes-audit failure (step 2.9) in
	// place of the default reporter, which panics on the writer
	// goroutine with the op named. Set it only in tests that inject a
	// deliberately wrong declaration and want to assert on the report
	// instead of taking the binary down.
	OnAuditViolation func(Op, uint64, []string)
	// SlowApply delays each Durable apply (never a Derived one) — the
	// dev-only SPECTRA_WRITEBACK_SLOW_APPLY switch of plan 4.6, so a
	// shutdown's drain is visible while testing it. Zero (production
	// and every default) delays nothing; main fills it through
	// SetSlowApply before store.Open, and New folds the package default
	// in when the caller leaves it unset.
	SlowApply time.Duration
}

// slowApplyDefault is the package-level delay SetSlowApply records for
// the next writer main's dev switch creates (main computes the value
// from the environment behind the version gate; this package never
// reads either). Atomic because a test may set it while another test's
// writer is being constructed.
var slowApplyDefault atomic.Int64 // nanoseconds

// SetSlowApply sets the default Durable-apply delay for writers created
// from now on. It is main's plumbing for the dev-only
// SPECTRA_WRITEBACK_SLOW_APPLY switch; pass 0 to clear it (tests reset
// with it in cleanup so no delay leaks into the rest of the suite).
func SetSlowApply(d time.Duration) {
	slowApplyDefault.Store(int64(d))
}

// keyID is a (tenant, key) pair — the coalescing identity.
type keyID struct{ tenant, key string }

// entry is one op in the writer's queue. state and the linked-list fields
// are guarded by the writer's mutex; done closes exactly once, when the
// entry reaches a state fences can pass on (applied, dropped, halted — or
// superseded, whose channel closes only when its replacement resolves, so
// a fence waiting on a superseded op follows the chain).
type entry struct {
	seq    uint64
	op     Op
	state  State
	done   chan struct{}
	closed bool

	// replacedBy is the op that superseded this one; linkedBy is the list
	// of ops this one superseded (their done waits on this entry's).
	replacedBy *entry
	linkedBy   []*entry

	// attempts counts savepoint failures, so "retried once, alone" is
	// exactly two failures (plan 4.2).
	attempts int

	// snapshot is the deep copy of Payload taken at enqueue in test
	// builds; checkMutation compares it just before apply (plan 4.4).
	snapshot   any
	snapshotOK bool
}

// Writer is the single ordered writer: one goroutine, one FIFO queue, one
// transaction per batch. See the package doc and plan 4.1–4.8.
type Writer struct {
	db   *sql.DB
	opts Options

	// admitMu makes Seal atomic with in-flight admissions: Enqueue holds
	// it in read mode for the whole critical section, Seal/TrySeal take
	// it in write mode (plan 4.6).
	admitMu sync.RWMutex

	mu           sync.Mutex
	cond         *sync.Cond
	queue        []*entry
	byTable      map[string]map[uint64]*entry
	byKey        map[keyID]*entry
	nextSeq      uint64
	sealed       bool
	closing      bool
	halted       bool
	haltErr      error
	avg          map[string]time.Duration // per-tenant EWMA of apply time
	stats        Stats
	applyTarget  uint64 // Manual mode: apply up to this seq
	soloUntil    uint64 // apply one at a time up to this seq (retries)
	prevBatchSeq uint64 // marker value as of the last batch known committed
	// applying marks that an Apply is in flight (test-build probe for
	// AssertNotInApply); audit is the Writes audit of test builds (step
	// 2.9), nil in production.
	applying atomic.Bool   // a run-goroutine Apply is in flight
	runGID   atomic.Uint64 // that goroutine's ID (test-build probe)
	audit    *auditState   // test builds only: the Writes audit (step 2.9)

	// journal stages every Durable record before its caller is
	// acknowledged (plan 4.5 item 3); nil until store.Open attaches one
	// (SetJournal), and always nil for a writer that opens no journal
	// (:memory: stores, writer tests). Guarded by mu: Enqueue reads it
	// inside its critical section.
	journal DurableSink
	// markersReady is set once store.Open has read writeback_applied
	// (InitMarkers). Before that the row may not exist — the schema op
	// runs first on a new library — so markAndCommit updates the
	// markers only after the read; the schema op is the one batch that
	// commits without touching them (plan 3.4). Guarded by mu.
	markersReady bool

	wg sync.WaitGroup
}

// New starts a writer over db. Every batch transaction is begun with a
// context carrying the in-apply marker (see AssertNotInApply), and the
// connection's DSN is expected to carry `_txlock=immediate` so BEGIN
// takes SQLite's write lock up front (plan 4.2) — the DSN is the
// opener's (the store's) responsibility.
func New(db *sql.DB, opts Options) *Writer {
	if opts.BatchMaxOps <= 0 {
		opts.BatchMaxOps = 64
	}
	if opts.BatchBudget <= 0 {
		opts.BatchBudget = 25 * time.Millisecond
	}
	if opts.SlowApply == 0 {
		// The dev switch's package default (SetSlowApply): main fills it
		// before store.Open, so a caller that sets Options.SlowApply
		// directly (a test) keeps its own value.
		opts.SlowApply = time.Duration(slowApplyDefault.Load())
	}
	w := &Writer{
		db:      db,
		opts:    opts,
		byTable: map[string]map[uint64]*entry{},
		byKey:   map[keyID]*entry{},
		avg:     map[string]time.Duration{},
		nextSeq: 1,
		stats:   Stats{Occupancy: newHistogram(), Commit: newHistogram()},
	}
	if testing.Testing() {
		// The Writes audit (step 2.9) runs for the whole suite: every
		// writer a test build creates watches its applies, so a wrong
		// Writes declaration fails wherever it lives.
		w.audit = newAuditState()
	}
	w.cond = sync.NewCond(&w.mu)
	w.wg.Add(1)
	go w.loop()
	return w
}

// SetJournal attaches the durable journal the store opened (plan 3.5):
// Open reads the markers first, then opens the journal with them, then
// attaches it here — from the next Enqueue on, every Durable op stages
// its record before its caller is acknowledged (plan 4.5 item 3). It
// takes the lock so an admission can never see half an attachment: an
// Enqueue either journals or does not, never both halves.
func (w *Writer) SetJournal(j DurableSink) {
	w.mu.Lock()
	w.journal = j
	w.mu.Unlock()
}

// InitMarkers records what store.Open read from writeback_applied
// (plan 3.5 step 3): batchSeq becomes the BUSY decision's baseline
// (prevBatchSeq) and turns on the per-batch marker updates (plan 3.4).
// The schema op — the one batch that runs before the row has been read,
// because its own transaction is what creates the row on a new library —
// commits without touching the markers; every batch after this call
// updates them. durable_seq needs no seeding here: Open reads it for the
// journal and the sequence counter itself.
func (w *Writer) InitMarkers(batchSeq uint64) {
	w.mu.Lock()
	w.prevBatchSeq = batchSeq
	w.markersReady = true
	w.mu.Unlock()
}

// SeedSeq raises the sequence counter to n (plan 3.5 step 7: seed at
// max(durable_seq, batch_seq) + 1). It never lowers it: replay has
// already advanced the counter past every record it applied, and a
// lower seed would hand a seq back out.
func (w *Writer) SeedSeq(n uint64) {
	w.mu.Lock()
	if n > w.nextSeq {
		w.nextSeq = n
	}
	w.mu.Unlock()
}

// Replay applies one op at its journal record's sequence number and
// waits for it — plan 3.5 step 5's replay path. It never stages a
// journal record (the record it replays IS the one on disk) and takes
// the seq from that record, so both markers end at or above every
// record's seq (plan 4.5 item 4, fact 2). It runs inside Open, before
// the store exists for anyone else: admission cannot be sealed, nothing
// else enqueues, so it takes no admission lock. A halted writer
// refuses, and the outcome is the same fail-stop as any batch — the
// caller stops replay with the error and the journal stays untrimmed.
func (w *Writer) Replay(seq uint64, op Op) error {
	if op.OutsideTx {
		return errors.New("writeback: replay: outside-transaction ops are never journaled")
	}
	if op.Apply == nil {
		return errors.New("writeback: replay: op has no Apply function")
	}
	if op.Class != ClassDurable {
		kind := ""
		if op.Record != nil {
			kind = op.Record.Kind
		}
		return fmt.Errorf("writeback: replay: op kind %q is %s; only Durable ops are journaled", kind, op.Class)
	}
	w.mu.Lock()
	switch {
	case w.halted:
		err := w.haltErr
		w.mu.Unlock()
		return err
	case w.sealed:
		w.mu.Unlock()
		return ErrClosing
	}
	e := &entry{seq: seq, op: op, state: StatePending, done: make(chan struct{})}
	if seq+1 > w.nextSeq {
		w.nextSeq = seq + 1
	}
	if testing.Testing() {
		if snap, ok := deepCopy(op.Payload); ok {
			e.snapshot, e.snapshotOK = snap, true
		}
	}
	// Manual mode: Replay waits on this entry below, so raise the apply
	// target to its seq — Replay IS the ask (plan 3.5 step 5's wait),
	// and without it the loop never runs the record and Open deadlocks
	// (found by the plan 5.9 manual-mode suite pass).
	if w.opts.Mode == Manual && w.applyTarget < seq {
		w.applyTarget = seq
	}
	w.queue = append(w.queue, e)
	for _, t := range op.Writes {
		m := w.byTable[t]
		if m == nil {
			m = map[uint64]*entry{}
			w.byTable[t] = m
		}
		m[e.seq] = e
	}
	w.cond.Broadcast()
	w.mu.Unlock()
	<-e.done
	return w.outcomeOf(e)
}

// Enqueue assigns the op its sequence number (its acknowledgement point),
// supersedes a pending Derived op with the same (Tenant, Key), indexes
// the op's Writes into the table index and appends it to the FIFO. It
// returns ErrClosing after Seal and ErrHalted after a halt; a rejected
// ticket carries that error and no op.
//
// A Durable op is journaled inside the admission: its record is staged
// (with the queue entry's seq, under the same lock, so the file's order
// is the seq order) and the returned ticket is only handed out after the
// record's group commit has fsynced it — plan 4.5 item 3's
// acknowledgement point. The fsync wait happens with w.mu released but
// the admission lock still held, which is exactly what lets concurrent
// acknowledgements collect into one group commit while Seal still waits
// for every in-flight admission.
func (w *Writer) Enqueue(op Op) (Ticket, error) {
	w.admitMu.RLock()
	defer w.admitMu.RUnlock()
	return w.enqueueGated(op)
}

// Admit runs build while the admission gate is held in read mode and
// enqueues the op it returns (plan 4.5 item 1). It is what makes a
// validation and its enqueue ONE critical section: the gate covers the
// whole callback, so Seal waits for a validation that is in flight, and
// nothing can be refused (or admitted) between a passed check and the
// enqueue it belongs to. A build error is returned with no op and
// without touching the queue; the caller's validation error therefore
// arrives unchanged.
//
// The gate is held while build runs, so build must not enqueue — a
// nested Admit would take the same read lock again, and Go's RWMutex
// deadlocks a second reader when a writer is queued between them. The
// store's admit (internal/store/admit.go) is the only caller.
func (w *Writer) Admit(build func() (Op, error)) (Ticket, error) {
	w.admitMu.RLock()
	defer w.admitMu.RUnlock()
	op, err := build()
	if err != nil {
		return Ticket{}, err
	}
	return w.enqueueGated(op)
}

// enqueueGated is Enqueue's body, run with the admission gate already
// held by the caller.
func (w *Writer) enqueueGated(op Op) (Ticket, error) {
	switch {
	case op.OutsideTx && op.ApplyDB == nil:
		return Ticket{}, errors.New("writeback: outside-transaction op has no ApplyDB function")
	case !op.OutsideTx && op.Apply == nil:
		return Ticket{}, errors.New("writeback: op has no Apply function")
	}
	ticket, wait, err := w.enqueueLocked(op)
	if err != nil {
		return ticket, err
	}
	if wait != nil {
		if err := wait(); err != nil {
			// The record never became durable: fail-stop (plan 4.2).
			// The entry is queued but the writer halts, so it can never
			// apply unacknowledged; the caller is told the write failed.
			jerr := fmt.Errorf("writeback: journal record seq=%d: %w", ticket.Seq(), err)
			w.mu.Lock()
			w.haltLocked(jerr)
			w.mu.Unlock()
			return Ticket{err: jerr}, jerr
		}
		// Crash injection (plan 7, step 3.7): wait returned nil, so the
		// record just landed fsynced — the acknowledgement point — and
		// nothing has applied the op yet (Manual mode: the apply only
		// starts at the Wait/Fence that follows this return).
		crashAt(CrashAfterJournal)
	}
	return ticket, nil
}

// enqueueLocked runs Enqueue's critical section under the writer's lock
// and returns the ticket, the journal wait to run after the lock is
// released (nil when there is no journal or the op is Derived), and a
// rejection error. Holding w.mu across the journal STAGING is what makes
// the file's order the seq order; never across the wait.
func (w *Writer) enqueueLocked(op Op) (Ticket, func() error, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.halted {
		return Ticket{err: ErrHalted}, nil, ErrHalted
	}
	if w.sealed {
		w.stats.RejectedClosing++
		if op.Class == ClassDerived {
			log.Printf("writeback: closing: rejected derived op tenant=%q key=%q", op.Tenant, op.Key)
		}
		return Ticket{err: ErrClosing}, nil, ErrClosing
	}
	if op.Class == ClassDurable {
		// The record is the op's snapshot for the journal (plan 4.5):
		// encode it now, at the acknowledgement point. Its kind must be
		// registered — replay has to rebuild this exact op (plan 3.3) —
		// and the version comes from the registry, so a record and its
		// decoder can never disagree about the payload shape.
		if op.Record == nil || op.Record.Kind == "" {
			return Ticket{}, nil, errors.New("writeback: durable op has no record kind")
		}
		def, ok := lookupKind(op.Record.Kind)
		if !ok {
			return Ticket{}, nil, fmt.Errorf("writeback: durable op kind %q is not registered; it could not be replayed", op.Record.Kind)
		}
		op.Record.Version = def.version
		b, err := encodePayload(op.Payload)
		if err != nil {
			return Ticket{}, nil, err
		}
		op.Record.Payload = b
	}

	e := &entry{seq: w.nextSeq, op: op, state: StatePending, done: make(chan struct{})}
	w.nextSeq++
	if testing.Testing() {
		if snap, ok := deepCopy(op.Payload); ok {
			e.snapshot, e.snapshotOK = snap, true
		}
	}

	// Stage the journal record while the seq assignment still holds the
	// lock (plan 4.5 item 3): the file's order becomes the seq order,
	// and the fsync wait below runs after the lock is released so
	// concurrent admissions share one group commit. A staging failure
	// halts the writer before the op is queued — it never applies.
	var wait func() error
	if op.Class == ClassDurable && w.journal != nil {
		var jerr error
		wait, jerr = w.journal.Queue(e.seq, op.Tenant, *op.Record)
		if jerr != nil {
			jerr = fmt.Errorf("writeback: journal record seq=%d: %w", e.seq, jerr)
			w.haltLocked(jerr)
			return Ticket{err: jerr}, nil, jerr
		}
	}

	// Supersede (plan 4.2): only a Derived op replaces a pending Derived
	// op that has not started. A Durable op never coalesces — replay
	// must reproduce every acknowledged transition — and a running op
	// always applies.
	if op.Class == ClassDerived && op.Key != "" {
		k := keyID{op.Tenant, op.Key}
		if old := w.byKey[k]; old != nil && old.state == StatePending && old.op.Class == ClassDerived {
			w.supersedeLocked(old, e)
		}
	}

	w.queue = append(w.queue, e)
	for _, t := range op.Writes {
		m := w.byTable[t]
		if m == nil {
			m = map[uint64]*entry{}
			w.byTable[t] = m
		}
		m[e.seq] = e
	}
	if op.Class == ClassDerived && op.Key != "" {
		w.byKey[keyID{op.Tenant, op.Key}] = e
	}
	w.cond.Broadcast()
	return Ticket{w: w, e: e}, wait, nil
}

// supersedeLocked marks old replaced by new: old never applies, is taken
// out of the queue and the indexes, and its done channel closes only when
// new resolves — so a fence already waiting on old follows the chain
// (plan 4.8). new keeps its own (tail) sequence number, so it is never
// moved ahead of ops queued in between.
func (w *Writer) supersedeLocked(old, new *entry) {
	old.state = StateSuperseded
	old.replacedBy = new
	new.linkedBy = append(new.linkedBy, old)
	w.unindexLocked(old)
	w.queue = slices.DeleteFunc(w.queue, func(x *entry) bool { return x == old })
	w.stats.Superseded++
	// Manual mode: a fence that asked for old needs its replacement, so
	// the apply target follows the chain too.
	if w.opts.Mode == Manual && !w.closing && !w.halted && old.seq <= w.applyTarget && w.applyTarget < new.seq {
		w.applyTarget = new.seq
		w.cond.Broadcast()
	}
}

// unindexLocked removes an entry from the table and key indexes.
func (w *Writer) unindexLocked(e *entry) {
	for _, t := range e.op.Writes {
		if m := w.byTable[t]; m != nil {
			delete(m, e.seq)
		}
	}
	if e.op.Key != "" {
		k := keyID{e.op.Tenant, e.op.Key}
		if w.byKey[k] == e {
			delete(w.byKey, k)
		}
	}
}

// resolveLocked moves an entry to a terminal state and releases its
// waiters at once: markLocked followed by releaseLocked. It is for a
// resolution with NO tenant callback to order against (Close's discard,
// which fires none). The run paths that fire OnApplied/OnDrop/OnError
// mark first, run those callbacks off the lock and release only after
// them (releaseAfter), so no fence can observe the resolution before
// the tenant recorded it — see releaseAfter.
func (w *Writer) resolveLocked(e *entry, st State) {
	if w.markLocked(e, st) {
		w.releaseLocked(e)
	}
}

// markLocked is the state half of a resolution: it moves the entry to
// its terminal state and counts the stat, leaving the queue and index
// positions and the open done channel to releaseLocked. Until that
// release the entry stays visible to every fence and its waiters stay
// blocked (the callback-ordering rule: a waiter never observes a
// resolution the tenant has not recorded yet). It reports false for an
// entry that is closed, already terminal, or superseded — never
// applies, never re-resolves.
func (w *Writer) markLocked(e *entry, st State) bool {
	if e.closed || e.state == StateSuperseded {
		return false
	}
	switch e.state {
	case StateApplied, StateDropped, StateHalted:
		return false // already terminal
	}
	e.state = st
	switch st {
	case StateApplied:
		w.stats.Applied++
	case StateDropped:
		w.stats.Dropped++
	}
	return true
}

// markAllLocked marks every entry it can and returns the ones it did —
// the set releaseAfter must release.
func (w *Writer) markAllLocked(entries []*entry, st State) []*entry {
	marked := make([]*entry, 0, len(entries))
	for _, e := range entries {
		if w.markLocked(e, st) {
			marked = append(marked, e)
		}
	}
	return marked
}

// releaseLocked is the waiter-release half of a resolution: unindex,
// dequeue and close the entry's done channel plus, transitively, the
// channels of every op it superseded — a superseded op finishes only
// when its replacement does (plan 4.8). markLocked's counterpart, run
// exactly once per marked entry, after that resolution's callbacks.
func (w *Writer) releaseLocked(e *entry) {
	if e.closed {
		return
	}
	w.unindexLocked(e)
	w.queue = slices.DeleteFunc(w.queue, func(x *entry) bool { return x == e })
	w.closeChainLocked(e)
}

// releaseAfter returns the deferred release of the entries markLocked
// resolved: it goes into the callback slice AFTER that resolution's
// callbacks, so when it runs — off the lock, re-taking it for the
// unindex/dequeue/close — every tenant callback ahead of it has
// returned. This is what makes Fence/Settle a read-your-writes
// primitive for the callbacks' side effects: waiters observe the
// resolution only once the tenant has recorded it (the store reads its
// own drop record the moment Settle returns). Callbacks run off the
// lock by contract (Options), so this is the only piece that needs it
// back — and a callback must not fence the writer itself: it would be
// waiting on the release that follows it.
func (w *Writer) releaseAfter(entries []*entry) func() {
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, e := range entries {
			w.releaseLocked(e)
		}
	}
}

// closeAfter is releaseAfter's sibling for an op whose terminal state is
// StateHalted: a halted op STAYS in the queue (haltLocked's rule — a
// later FenceOps still finds it and reports the halt), so only its done
// channel is deferred until the callbacks ahead of it have run.
func (w *Writer) closeAfter(entries []*entry) func() {
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, e := range entries {
			w.closeChainLocked(e)
		}
	}
}

// closeChainLocked closes e's done channel and, transitively, the done
// channels of every op e superseded.
func (w *Writer) closeChainLocked(e *entry) {
	if e.closed {
		return
	}
	e.closed = true
	close(e.done)
	for _, f := range e.linkedBy {
		w.closeChainLocked(f)
	}
}

// haltLocked is the fail-stop (plan 4.2): the loop stops, Enqueue
// returns ErrHalted, and every pending op's done channel closes so
// fences return ErrHalted instead of hanging. There is no Unblock —
// recovery is a restart, which replays the journal.
func (w *Writer) haltLocked(err error) {
	if w.halted {
		return
	}
	w.halted = true
	w.haltErr = err
	for _, e := range w.queue {
		if e.state == StatePending || e.state == StateStarted {
			e.state = StateHalted
			w.closeChainLocked(e)
		}
	}
	w.cond.Broadcast()
	// Crash injection (plan 3.10, "right after the halt"): the halt is
	// fully processed — state set, every pending entry closed — and the
	// fault's on-disk state is what a restart will find. Inert in
	// production: one testing.Testing() read through crashAt.
	crashAt(CrashAfterHalt)
}

// ---- the run loop ----

// shouldRunLocked reports whether the loop has work right now. Deferred
// mode runs whenever the queue is non-empty; Manual mode runs only up to
// the newest op a fence or Wait asked for; once Close sets closing, every
// remaining (Durable) op drains regardless of mode.
func (w *Writer) shouldRunLocked() bool {
	if w.halted || len(w.queue) == 0 {
		return false
	}
	if w.closing || w.opts.Mode == Deferred {
		return true
	}
	return w.queue[0].seq <= w.applyTarget
}

// admitLocked takes the next batch from the head of the queue: ops are
// admitted while each tenant's moving average of apply time keeps the
// predicted total under BatchBudget, up to BatchMaxOps; an op predicted
// over budget on its own runs in a transaction of its own, and ops in a
// solo region (a failed op's retry, or a rolled-back batch's retry) go
// one at a time. Admitted entries are marked started, which stops any
// later supersede. It must only be called when shouldRunLocked is true,
// so it always takes at least the head entry.
func (w *Writer) admitLocked() []*entry {
	var batch []*entry
	var pred time.Duration
	for _, e := range w.queue {
		if len(batch) >= w.opts.BatchMaxOps {
			break
		}
		avg := w.avg[e.op.Tenant]
		solo := w.soloUntil > 0 && e.seq <= w.soloUntil
		// An OutsideTx op runs alone: it never joins a batch that has
		// other ops (it would have to run inside their transaction) and
		// stops admission behind it (its run must sit between COMMIT and
		// the next BEGIN — plan 4.7's export checkpoint).
		if len(batch) > 0 && (solo || e.op.OutsideTx || pred+avg > w.opts.BatchBudget || avg >= w.opts.BatchBudget) {
			break
		}
		batch = append(batch, e)
		pred += avg
		if solo || e.op.OutsideTx || avg >= w.opts.BatchBudget {
			break // one at a time, outside a transaction, or over budget on its own
		}
	}
	for _, e := range batch {
		e.state = StateStarted
		w.unindexLocked(e) // started ops are no longer supersede targets
	}
	return batch
}

func (w *Writer) loop() {
	defer w.wg.Done()
	w.runGID.Store(goroutineID())
	for {
		w.mu.Lock()
		for !w.shouldRunLocked() {
			if w.halted || (w.closing && len(w.queue) == 0) {
				w.mu.Unlock()
				return
			}
			w.cond.Wait()
		}
		batch := w.admitLocked()
		w.mu.Unlock()
		w.runBatch(batch)
	}
}

// runBatch applies one batch: BEGIN IMMEDIATE (the connection's
// `_txlock=immediate`), one SAVEPOINT per op, the batch marker as the
// last statement before COMMIT, then the commit and the bookkeeping. It
// holds no lock while applies run, so Enqueue and Fence stay live.
func (w *Writer) runBatch(batch []*entry) {
	// An OutsideTx op is admitted alone (admitLocked) and runs here with
	// no transaction: the checkpoint kind is not meaningful inside one.
	// It stays serial on the writer goroutine in queue position — the
	// batch before it has already committed and the next one begins only
	// after it returns — so the FIFO ordering guarantee is unchanged.
	if len(batch) == 1 && batch[0].op.OutsideTx {
		w.runOutsideTx(batch[0])
		return
	}
	// The COMMIT-fault seam (plan 3.10, commitfault.go): consult the
	// hook ONCE per batch, before BEGIN — the only point
	// markerUpdateZeroRows can model its "marker row deleted before the
	// batch begins" precondition (the batch's own transaction could not
	// run a competing committed transaction while it holds the write
	// lock). Every other kind choreographs the commit below with the
	// kind returned here. Test builds only: commitFault costs a
	// testing.Testing() bool read in production. batchSeq is the
	// batch's planned marker seq (its last entry's seq).
	fault := commitFault(batch[len(batch)-1].seq)
	if fault == markerUpdateZeroRows {
		w.deleteMarkerRowForFault()
	}
	// The apply context carries the in-apply marker: the transaction (and
	// every statement in it) runs under it, which is part of what makes a
	// fence from inside an apply detectable (plan 4.0, step 2.4).
	ctx := withInApply(context.Background())
	tx, release, beginStart, err := w.beginWithRetry(ctx)
	if err != nil {
		w.mu.Lock()
		w.haltLocked(fmt.Errorf("writeback: begin transaction: %w", err))
		w.mu.Unlock()
		return
	}

	var (
		applied []*entry
		failIdx = -1
		failErr error
	)
	for i, e := range batch {
		w.checkMutation(e)
		sp := fmt.Sprintf("op_%d", e.seq)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
			failIdx, failErr = i, err
			break
		}
		if w.opts.SlowApply > 0 && e.op.Class == ClassDurable {
			// Dev-only slow apply (plan 4.6): hold the batch on a
			// Durable op so a shutdown's drain is visible while testing
			// it. Derived ops never wait, and a zero duration (every
			// production build) never reaches the Sleep.
			time.Sleep(w.opts.SlowApply)
		}
		w.applying.Store(true)
		t0 := time.Now()
		aerr := w.applyOp(e, tx)
		dur := time.Since(t0)
		w.applying.Store(false)
		w.noteApply(e.op.Tenant, dur)
		if aerr != nil {
			// Roll back to this op's savepoint only: whatever it wrote
			// goes, the ops before it stay (plan 4.2).
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO "+sp)
			_, _ = tx.ExecContext(ctx, "RELEASE "+sp)
			failIdx, failErr = i, aerr
			break
		}
		if _, err := tx.ExecContext(ctx, "RELEASE "+sp); err != nil {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO "+sp)
			failIdx, failErr = i, err
			break
		}
		applied = append(applied, e)
		// Crash injection (plan 7, step 3.7, "in the middle of a
		// batch"): this op has applied inside the open transaction and
		// ops of the SAME batch are still un-applied — the tx commits
		// only after the loop, so a stop here loses it entirely and
		// replay owes exactly these ops.
		if len(applied) < len(batch) {
			crashAt(CrashMidBatch)
		}
	}

	// Commit the prefix that ran; with no prefix there is nothing to
	// commit and the transaction is rolled back instead. A BUSY commit
	// needs the batch marker read on the writer's own connection, before
	// the mutex is taken (that read must not hold up Enqueue).
	var (
		occupancy  time.Duration
		commitDur  time.Duration
		commitErr  error
		hasCommit  bool
		markerSeq  uint64
		durableSeq uint64
		marker     uint64
		markerOK   bool
		markerErr  error
	)
	if len(applied) > 0 {
		hasCommit = true
		markerSeq = applied[len(applied)-1].seq
		for _, e := range applied {
			if e.op.Class == ClassDurable && e.seq > durableSeq {
				durableSeq = e.seq
			}
		}
		commitDur, commitErr = w.markAndCommit(tx, markerSeq, durableSeq, fault)
		// Crash injection (plan 7, step 3.7, "after the commit and
		// before truncation"): the rows and both markers are durable
		// (markAndCommit returned nil) and the journal still holds this
		// batch's records — truncation only ever runs at the next Open.
		// A stop here must leave replay skipping every record of this
		// batch via durable_seq, never applying one twice.
		if commitErr == nil && durableSeq > 0 {
			crashAt(CrashAfterCommit)
		}
		occupancy = time.Since(beginStart)
		// The transaction is over (commit or rollback inside
		// markAndCommit): hand the audit's pinned connection back
		// BEFORE the marker read below, which needs the pool's only
		// connection. release is idempotent and noopRelease in
		// production.
		release()
		if commitErr != nil && isBusy(commitErr) {
			// COMMIT-fault side effects (plan 3.10): the two BUSY
			// kinds whose fault includes a marker manipulation do it
			// here — the batch's transaction is already rolled back,
			// so the pool's connection is free and the manipulation is
			// its own committed transaction, exactly as the plan's
			// table describes — and before the marker read they exist
			// to influence.
			w.applyMarkerFaultSideEffect(fault)
			if err := markerReadFault(fault); err != nil {
				markerErr = err
			} else {
				marker, markerOK, markerErr = w.readMarker()
			}
		}
	} else {
		_ = tx.Rollback()
		occupancy = time.Since(beginStart)
		release()
	}
	// Crash injection (plan 3.10, "right after the fault"): the armed
	// fault's full choreography is done — the fake commit or rollback,
	// the marker side effects and the marker read — and the
	// classification below (the halt) has not run. Inert unless
	// SPECTRA_TEST_CRASH_POINT names this point.
	crashAt(CrashAfterFault)

	var after []func()
	w.mu.Lock()
	w.stats.Occupancy.record(occupancy)
	var mk markerError
	switch {
	case !hasCommit:
		// Nothing committed; the failed op (if any) is handled below.
	case commitErr == nil:
		w.stats.Batches++
		w.stats.Commit.record(commitDur)
		marked := w.markAllLocked(applied, StateApplied)
		w.prevBatchSeq = markerSeq
		after = append(after, w.appliedCallbacks(applied)...)
		after = append(after, w.releaseAfter(marked))
	case errors.As(commitErr, &mk):
		// The marker update failed or affected no rows: an integrity
		// failure. The transaction is already rolled back; halt without
		// retrying anything (plan 3.4's rule, in force from day one).
		w.stats.Batches++
		w.haltLocked(fmt.Errorf("writeback: batch marker: %w", mk.err))
	case isBusy(commitErr):
		// Three-way decision on the batch marker (plan 4.2).
		w.stats.Batches++
		w.stats.Commit.record(commitDur)
		after = append(after, w.classifyBusyLocked(applied, markerSeq, marker, markerOK, markerErr)...)
	default:
		// Any other COMMIT error has an uncertain outcome: halt without
		// retrying anything (plan 4.2) — every op of the batch stays
		// pending, the Durable ones in the journal.
		w.stats.Batches++
		w.stats.Commit.record(commitDur)
		w.haltLocked(fmt.Errorf("writeback: the batch (seq %d) transaction failed, outcome uncertain: %w", markerSeq, commitErr))
	}

	// The savepoint failure: the batch ends at the failed op — the ops
	// before it have committed, the ops after it are still queued behind
	// it, and it is retried once alone before anything behind it runs.
	if failIdx >= 0 && !w.halted {
		after = append(after, w.handleFailureLocked(batch, failIdx, failErr)...)
	}

	w.mu.Unlock()
	for _, f := range after {
		f()
	}
}

// runOutsideTx applies one OutsideTx op with no transaction, on the
// writer's own goroutine and in queue position: the batch before it has
// committed and the next one begins only after it returns (fence-then-run),
// so every op enqueued before it is in the database when it runs and every
// op behind it waits for it — the FIFO ordering guarantee is unchanged.
// The ambient in-apply probe is set exactly as in runBatch: an OutsideTx
// apply must not reach the fence either (it would wait on itself; it gets
// no context of its own, so the test-build ambient check is what catches
// it). It records no commit — there is none — and stays out of the
// occupancy histogram the batch budget is tuned from; only the tenant's
// apply average is fed, so admission still predicts it. A failure follows
// the batch rule: retried once alone (it already runs alone), then a
// Derived op is dropped and a Durable one halts the writer.
func (w *Writer) runOutsideTx(e *entry) {
	w.checkMutation(e)
	if w.opts.SlowApply > 0 && e.op.Class == ClassDurable {
		// Same dev-only delay as a batched Durable op (plan 4.6): it
		// holds the writer goroutine in queue position, which is what
		// makes the drain visible. The audit does NOT watch this path:
		// an OutsideTx op writes no tables by contract (plan 4.7) and
		// runs on the pool handle rather than the batch connection the
		// hook is registered on.
		time.Sleep(w.opts.SlowApply)
	}
	w.applying.Store(true)
	t0 := time.Now()
	err := e.op.ApplyDB(w.db, e.op.Payload)
	w.applying.Store(false)
	w.noteApply(e.op.Tenant, time.Since(t0))

	w.mu.Lock()
	var after []func()
	if err != nil {
		after = w.handleFailureLocked([]*entry{e}, 0, err)
	} else {
		marked := w.markAllLocked([]*entry{e}, StateApplied)
		after = append(w.appliedCallbacks([]*entry{e}), w.releaseAfter(marked))
	}
	w.mu.Unlock()
	for _, f := range after {
		f()
	}
}

// beginWithRetry begins the batch transaction, retrying a BUSY begin a
// bounded number of times (another writer may hold the lock briefly) and
// failing into a halt for anything else. The returned time is the start
// of the successful attempt, from which occupancy is measured. The
// returned release hands the writer's connection back to the pool (the
// audit pins one connection for the batch, so BEGIN can register the
// hook on it); it is noopRelease in production and must be called after
// the transaction is over — before any other handle use, because the
// store's write handle is capped at one connection.
func (w *Writer) beginWithRetry(ctx context.Context) (*sql.Tx, func(), time.Time, error) {
	backoff := 5 * time.Millisecond
	for attempt := 0; ; attempt++ {
		t0 := time.Now()
		tx, release, err := w.beginOnce(ctx)
		if err == nil {
			return tx, release, t0, nil
		}
		if !isBusy(err) || attempt >= 3 {
			return nil, noopRelease, t0, err
		}
		time.Sleep(backoff)
		if backoff < 250*time.Millisecond {
			backoff *= 2
		}
	}
}

// beginOnce is one begin attempt. In audit builds it checks the
// batch's connection out of the pool, registers the collection hook on
// that exact connection (a pool round-trip could otherwise hand the
// batch a connection nothing watches) and begins the transaction from
// it; every failure path closes the checkout before returning. In
// production it is the plain pool begin — no checkout, no hook.
func (w *Writer) beginOnce(ctx context.Context) (*sql.Tx, func(), error) {
	if w.audit == nil {
		tx, err := w.db.BeginTx(ctx, nil)
		return tx, noopRelease, err
	}
	conn, err := w.db.Conn(ctx)
	if err != nil {
		return nil, noopRelease, err
	}
	var once sync.Once
	release := func() { once.Do(func() { _ = conn.Close() }) }
	if err := w.attachAuditHook(conn); err != nil {
		release()
		return nil, noopRelease, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		release()
		return nil, noopRelease, err
	}
	return tx, release, nil
}

// markAndCommit writes the batch markers — batch_seq to this batch's
// highest seq (every batch, Derived-only ones included: the BUSY
// decision reads it back) and durable_seq to the highest DURABLE seq
// this batch applied (plan 3.4) — as the last statements before COMMIT,
// and commits. The table belongs to the store's schema (plan 3.4);
// until store.Open has read the row (InitMarkers) no marker is touched,
// because on a new library the row does not exist until the schema op's
// own transaction creates it — that one batch commits without markers,
// which leaves the BUSY decision with nothing to read and degrades it to
// the halt branch (the safe one — the same degradation the old
// table-absent probe produced for writer tests, whose database has no
// writeback_applied and never calls InitMarkers). Every marker update
// that RUNS must affect exactly one row: the `id = 1` row, moved only
// forward by the `< ?` guards. A missing row or a backwards move
// affects zero rows and is an integrity failure — rollback and halt,
// never a no-op (plan 3.4).
//
// fault (plan 3.10, commitfault.go) wraps the commit itself when a
// COMMIT fault is armed: the real COMMIT runs or a ROLLBACK runs in its
// place, and the returned error is the synthetic one the table names.
// With no fault armed the switch falls through to the plain tx.Commit()
// a shipped binary always takes.
func (w *Writer) markAndCommit(tx *sql.Tx, markerSeq, durableSeq uint64, fault commitFaultKind) (time.Duration, error) {
	ctx := context.Background()
	w.mu.Lock()
	ready := w.markersReady
	w.mu.Unlock()
	if ready {
		// Probe first: the markers were readable at Open, so a missing
		// table now is corruption, not the pre-schema absence the
		// markersReady skip still tolerates.
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='writeback_applied'`).Scan(&one)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_ = tx.Rollback()
			return 0, markerError{fmt.Errorf("the marker table is missing from the schema")}
		case err != nil:
			_ = tx.Rollback()
			return 0, markerError{fmt.Errorf("probe failed: %w", err)}
		}
		if uerr := updateMarker(ctx, tx, "batch_seq", markerSeq); uerr != nil {
			_ = tx.Rollback()
			return 0, uerr
		}
		if durableSeq > 0 {
			if uerr := updateMarker(ctx, tx, "durable_seq", durableSeq); uerr != nil {
				_ = tx.Rollback()
				return 0, uerr
			}
		}
	}
	t0 := time.Now()
	// Crash injection (plan 5.9 scenario 3, "killed during commit"):
	// with SPECTRA_TEST_CRASH_POINT=inside-commit armed, the process
	// stops while COMMIT runs — the one point none of the three
	// synchronous stops can reach (they fire before it or after it).
	// Inert in production: one testing.Testing() read.
	crashDuringCommit()
	// The COMMIT-fault seam (plan 3.10): model the outcome the armed
	// kind names. committedButErr and busyButCommitted run the REAL
	// commit and then hand back a synthetic error, so the rows and both
	// markers are durable while the writer sees a failure — the
	// post-crash view of a WAL sync failure. The rollback kinds never
	// call Commit at all: ROLLBACK instead, so nothing of the batch
	// survives. busyMarkerReadFails behaves as busyRolledBack at the
	// commit site; its marker read fails through the separate
	// markerReadFault hook (plan 3.10's note).
	var cerr error
	switch fault {
	case committedButErr:
		cerr = tx.Commit()
		if cerr == nil {
			cerr = syntheticIOErrFSYNC()
		}
	case busyButCommitted:
		cerr = tx.Commit()
		if cerr == nil {
			cerr = syntheticBusy()
		}
	case rolledBackErr:
		_ = tx.Rollback()
		cerr = syntheticIOErr()
	case busyRolledBack, busyMarkerReadFails, busyMarkerMissing, busyMarkerUnexpected:
		_ = tx.Rollback()
		cerr = syntheticBusy()
	default:
		// commitFaultNone (and markerUpdateZeroRows, whose marker
		// UPDATE failed before this point): the plain commit.
		cerr = tx.Commit()
	}
	return time.Since(t0), cerr
}

// updateMarker moves one marker forward to value and enforces plan 3.4's
// RowsAffected rule: the `id = 1` primary key picks the single marker
// row and the `< ?` guard refuses a value that would not move it
// forward, so a missing row or a backwards move affects zero rows and
// reports as a markerError naming the column. column is always one of
// this file's own constants — the markers' names never reach SQL from a
// caller.
func updateMarker(ctx context.Context, tx *sql.Tx, column string, value uint64) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE writeback_applied SET `+column+` = ? WHERE id = 1 AND `+column+` < ?`, value, value)
	if err != nil {
		return markerError{fmt.Errorf("%s update failed: %w", column, err)}
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return markerError{fmt.Errorf("%s update affected %d rows, want 1", column, n)}
	}
	return nil
}

// markerError is a batch-marker integrity failure: the transaction is
// already rolled back and the writer halts without classifying the error
// (there is no uncertain outcome — nothing was committed).
type markerError struct{ err error }

func (e markerError) Error() string { return "writeback: batch marker: " + e.err.Error() }
func (e markerError) Unwrap() error { return e.err }

// classifyBusyLocked takes the three-way decision on a BUSY commit from
// the batch marker (plan 4.2): equal to this batch's seq means the batch
// committed (mark it applied, advance prevBatchSeq); equal to
// prevBatchSeq means it rolled back (its ops go back to the head and are
// retried one at a time, in order); anything else — a read error, a
// missing row, an unexpected value — means the outcome was never
// established, so the writer halts without retrying any op. It returns
// the OnApplied callbacks to fire off the lock, followed by the deferred
// waiter release that must run after them.
func (w *Writer) classifyBusyLocked(ops []*entry, batchSeq, marker uint64, markerOK bool, markerErr error) []func() {
	switch {
	case markerErr != nil:
		w.haltLocked(fmt.Errorf("writeback: the batch (seq %d) transaction hit BUSY and the batch marker could not be read: %w", batchSeq, markerErr))
	case !markerOK:
		w.haltLocked(fmt.Errorf("writeback: the batch (seq %d) transaction hit BUSY and the batch marker row is missing", batchSeq))
	case marker == batchSeq:
		// The batch committed: its ops are applied and never retried.
		marked := w.markAllLocked(ops, StateApplied)
		w.prevBatchSeq = batchSeq
		out := w.appliedCallbacks(ops)
		return append(out, w.releaseAfter(marked))
	case marker == w.prevBatchSeq:
		// The batch rolled back: its ops go back to the head of the
		// queue and are retried one at a time, in order.
		if batchSeq > w.soloUntil {
			w.soloUntil = batchSeq
		}
	default:
		w.haltLocked(fmt.Errorf("writeback: the batch (seq %d) transaction hit BUSY and the batch marker reads %d (want %d or %d)", batchSeq, marker, batchSeq, w.prevBatchSeq))
	}
	return nil
}

// handleFailureLocked ends the batch at a savepoint failure (plan 4.2):
// the ops before the failure have committed, the failed op is retried
// once alone before anything behind it runs, and on that retry's failure
// a Derived op is dropped while a Durable op halts the writer. The
// failure's callbacks (OnError/OnDrop) are returned to fire off the
// lock, followed by the failed op's deferred waiter release — its done
// channel stays open until those have run (the callback-ordering rule),
// so a settle returns ErrDropped/ErrHalted only after the tenant
// recorded the outcome.
func (w *Writer) handleFailureLocked(batch []*entry, failIdx int, failErr error) []func() {
	failed := batch[failIdx]
	failed.attempts++
	var after []func()
	if failed.attempts >= 2 {
		op, seq := failed.op, failed.seq
		if op.Class == ClassDurable {
			// Halt the writer, but release this op's waiters only after
			// OnError below: pre-marking it halted takes it out of
			// haltLocked's sweep (which closes the OTHER queued ops
			// outright — they have no callback to order against)
			// without changing what its ticket or a fence reports.
			w.markLocked(failed, StateHalted)
			if w.opts.OnError != nil {
				f := w.opts.OnError
				after = append(after, func() { f(op, seq, failErr) })
			}
			w.haltLocked(fmt.Errorf("writeback: durable op tenant=%q key=%q seq=%d failed its retry: %w", op.Tenant, op.Key, seq, failErr))
			after = append(after, w.closeAfter([]*entry{failed}))
			return after
		}
		w.markLocked(failed, StateDropped) // counts Stats.Dropped
		if w.opts.OnDrop != nil {
			f := w.opts.OnDrop
			after = append(after, func() { f(op, seq, failErr) })
		}
		after = append(after, w.releaseAfter([]*entry{failed}))
		return after
	}
	// First failure: retry alone before anything behind it runs.
	if failed.seq > w.soloUntil {
		w.soloUntil = failed.seq
	}
	return after
}

// appliedCallbacks builds the OnApplied calls for a committed batch, to
// be fired off the lock.
func (w *Writer) appliedCallbacks(ops []*entry) []func() {
	if w.opts.OnApplied == nil {
		return nil
	}
	f := w.opts.OnApplied
	out := make([]func(), 0, len(ops))
	for _, e := range ops {
		op, seq := e.op, e.seq
		out = append(out, func() { f(op, seq, nil) })
	}
	return out
}

// noteApply feeds one apply's duration into its tenant's moving average,
// which is what admission predicts from.
func (w *Writer) noteApply(tenant string, d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if cur, ok := w.avg[tenant]; ok {
		w.avg[tenant] = cur + time.Duration(float64(d-cur)*0.25)
	} else {
		w.avg[tenant] = d
	}
}

// readMarker reads writeback_applied.batch_seq on the writer's own
// connection. ok is false when the row (or the table) is absent.
func (w *Writer) readMarker() (uint64, bool, error) {
	var seq uint64
	err := w.db.QueryRowContext(context.Background(), `SELECT batch_seq FROM writeback_applied WHERE id = 1`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return seq, true, nil
}

// isBusy reports whether err is SQLITE_BUSY (primary code 5): the one
// COMMIT error whose outcome the batch marker can settle (plan 4.2).
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 5
}

// ---- sealing and shutdown ----

// Seal stops admission: it waits for every Enqueue already in flight,
// then refuses later ones with ErrClosing. An op is therefore either
// acknowledged before the seal (and drained by Close) or refused (and its
// caller told) — the exact boundary plan 4.6 needs.
func (w *Writer) Seal() {
	w.admitMu.Lock()
	w.sealed = true
	w.admitMu.Unlock()
}

// TrySeal is Seal without the wait: it succeeds only when no admission
// is in flight, so the quit fast path never blocks the UI thread (plan
// 4.6).
func (w *Writer) TrySeal() bool {
	if !w.admitMu.TryLock() {
		return false
	}
	w.sealed = true
	w.admitMu.Unlock()
	return true
}

// DurablePending counts the Durable ops acknowledged but not yet
// applied: every Durable entry still in the queue, in whatever state it
// holds (pending, started — or halted, which is acknowledged and never
// applies, so it stays pending as far as a caller deciding whether to
// quit is concerned). It is the quit fast path's count, read right after
// TrySeal: once the seal holds, nothing new can be acknowledged, so a
// zero here means every acknowledged Durable write has already
// committed.
func (w *Writer) DurablePending() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, e := range w.queue {
		if e.op.Class != ClassDurable {
			continue
		}
		// A resolved-but-not-yet-released entry (its callbacks are
		// still running) is not pending: only an op short of a
		// terminal state counts — pending, started, or halted, which
		// never applies but is acknowledged.
		switch e.state {
		case StatePending, StateStarted, StateHalted:
			n++
		}
	}
	return n
}

// Close seals the writer, discards every pending Derived op (safe to
// lose, plan 4.4), drains the Durable ones through the normal loop and
// waits for the loop to stop. It returns the halt error if the writer
// halted instead of draining. The journal hookup that makes the drain
// durable arrives with Phase 3.
func (w *Writer) Close() error {
	w.Seal()
	// The quit path's summary (plan 4.6): a close that drained Durable
	// work or halted reports what the writer held — the occupancy
	// histogram the batch budget is tuned from, the commit time and the
	// outcome counts. A quiet close (nothing pending, no halt) logs
	// nothing, so the line always means "this shutdown moved data or
	// stopped early".
	durPending := w.DurablePending()
	defer w.logCloseSummary(durPending)
	w.mu.Lock()
	if w.halted {
		err := w.haltErr
		w.mu.Unlock()
		return err
	}
	w.closing = true
	// Collect first: resolveLocked removes entries from w.queue, and
	// DeleteFunc zeroes the vacated tail — mutating the slice under its
	// own range would walk into nil entries.
	var discard []*entry
	for _, e := range w.queue {
		if e.state == StatePending && e.op.Class == ClassDerived {
			discard = append(discard, e)
		}
	}
	for _, e := range discard {
		// Discarded at shutdown, not dropped for a failure: counted as
		// dropped by resolveLocked, but with no OnDrop and no
		// store-failure record.
		w.resolveLocked(e, StateDropped)
	}
	w.cond.Broadcast()
	w.mu.Unlock()

	w.wg.Wait()

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.halted {
		return w.haltErr
	}
	return nil
}

// logCloseSummary prints the writer's final counters when a close is
// worth reporting: a halt (plan 4.2's fail-stop, which the quit gate
// surfaces as a saving error) or a drain of Durable ops (plan 4.6's
// shutdown flush, where the line makes the wait visible). It runs from
// Close's defer, after every lock the function holds has been released.
func (w *Writer) logCloseSummary(durPending int) {
	w.mu.Lock()
	halted := w.halted
	w.mu.Unlock()
	if !halted && durPending == 0 {
		return
	}
	st := w.Stats()
	reason := fmt.Sprintf("drained %d durable op(s)", durPending)
	if halted {
		reason = "halted"
		if durPending > 0 {
			reason = fmt.Sprintf("halted with %d durable op(s) pending", durPending)
		}
	}
	log.Printf("writeback: writer closed (%s): applied=%d superseded=%d dropped=%d rejected=%d batches=%d occupancy=%s commit=%s",
		reason, st.Applied, st.Superseded, st.Dropped, st.RejectedClosing, st.Batches,
		histogramSummary(st.Occupancy), histogramSummary(st.Commit))
}

// histogramSummary renders one histogram for the close line: every
// non-empty bucket as its upper bound and count, then the total time
// and the worst single sample.
func histogramSummary(h Histogram) string {
	var parts []string
	for i, c := range h.Counts() {
		if c == 0 {
			continue
		}
		label := "over"
		if i < len(DurationBounds) {
			label = DurationBounds[i].String()
		}
		parts = append(parts, label+":"+strconv.FormatInt(c, 10))
	}
	return fmt.Sprintf("[%s] sum=%s max=%s", strings.Join(parts, " "), h.Sum(), h.Max())
}

// Stats returns a point-in-time copy of the writer's counters.
func (w *Writer) Stats() Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.stats
	s.Pending = int64(len(w.queue))
	s.Occupancy = w.stats.Occupancy.snapshot()
	s.Commit = w.stats.Commit.snapshot()
	return s
}

// ---- the read fence (plan 4.3, 4.8) ----

// Fence waits until every op acknowledged before this call whose Writes
// overlap tables — and every op queued before the newest of those — has
// resolved (applied, dropped, or superseded with its replacement
// resolved). Resolved means the tenant's callbacks for that outcome have
// returned (releaseAfter): a wait never exposes a resolution the tenant
// has not recorded yet, which is what makes a fence the read-your-writes
// primitive for OnApplied/OnDrop side effects. skip may exclude ops from
// the wait set; ops enqueued after the call are never added, so a steady
// stream of new work cannot starve the fence. It returns nil when
// everything resolved, ErrHalted if anything it waits on is halted, and
// ctx's error on cancel. A dropped op does not fail the plain table
// fence: its tables are exactly as they were before the attempt, a
// consistent state an ordinary read may serve. A table list containing
// AllTables waits on every pending op.
func (w *Writer) Fence(ctx context.Context, tables []string, skip func(Op) bool) error {
	w.AssertNotInApply(ctx)
	w.mu.Lock()
	wildcard := slices.Contains(tables, AllTables)
	var (
		newest uint64
		found  bool
	)
	consider := func(e *entry) {
		if skip != nil && skip(e.op) {
			return
		}
		if !found || e.seq > newest {
			newest, found = e.seq, true
		}
	}
	if wildcard {
		for _, e := range w.queue {
			consider(e)
		}
	} else {
		for _, t := range tables {
			for _, e := range w.byTable[t] {
				consider(e)
			}
		}
		if !found {
			// The table index holds only PENDING ops: admitLocked
			// unindexes an op when it marks it started (so it can no
			// longer be superseded), and releaseLocked — which runs
			// only after the resolution's tenant callbacks — takes a
			// resolved op out of both the index and the queue. An op
			// acknowledged before this call but not RELEASED yet is
			// therefore invisible above and still owed the wait (plan
			// 4.8): a started one, a halted one (started-then-halted),
			// or a resolved one whose OnApplied/OnDrop is still
			// running — its tables are not settled for a reader until
			// that has returned. Scanning every queue entry
			// overlapping the tables covers all of them; found == false
			// already proved no PENDING overlap is missing from the
			// index, so the scan can only add entries further along,
			// where waiting is the safe direction. (When the index DID
			// find a pending op, collectLocked below already includes
			// every started, halted or marked-unreleased op: admission
			// takes from the head, so all of them are a prefix of the
			// queue with seqs below the newest pending one.)
			for _, e := range w.queue {
				for _, t := range tables {
					if slices.Contains(e.op.Writes, t) {
						consider(e)
						break
					}
				}
			}
		}
	}
	if !found {
		w.mu.Unlock()
		return nil
	}
	wait := w.collectLocked(newest)
	w.requestApplyLocked(newest)
	w.mu.Unlock()
	return w.await(ctx, wait, nil)
}

// FenceOps is Fence for the pending ops with the given tenant and keys:
// the same guarantee, and additionally ErrDropped when one of its own
// ops was dropped — how a producer chaining on its own earlier write
// learns the write it needed was lost (plan 4.4).
func (w *Writer) FenceOps(ctx context.Context, tenant string, keys []string) error {
	w.AssertNotInApply(ctx)
	w.mu.Lock()
	keySet := make(map[string]bool, len(keys))
	for _, k := range keys {
		keySet[k] = true
	}
	var (
		newest uint64
		found  bool
	)
	own := map[uint64]bool{}
	for _, e := range w.queue {
		if e.op.Tenant == tenant && keySet[e.op.Key] {
			own[e.seq] = true
			if !found || e.seq > newest {
				newest, found = e.seq, true
			}
		}
	}
	if !found {
		w.mu.Unlock()
		return nil
	}
	wait := w.collectLocked(newest)
	w.requestApplyLocked(newest)
	w.mu.Unlock()
	return w.await(ctx, wait, own)
}

// collectLocked returns every queued op up to and including seq — the
// qualifying op plus everything queued before it, which must apply first
// anyway (step 2.4).
func (w *Writer) collectLocked(seq uint64) []*entry {
	wait := make([]*entry, 0, len(w.queue))
	for _, e := range w.queue {
		if e.seq > seq {
			break
		}
		wait = append(wait, e)
	}
	return wait
}

// requestApplyLocked asks Manual mode to apply up to seq (a fence drives
// the queue itself in that mode). In Deferred mode the loop runs on its
// own and the call is a no-op.
func (w *Writer) requestApplyLocked(seq uint64) {
	if w.opts.Mode == Manual && !w.closing && !w.halted && w.applyTarget < seq {
		w.applyTarget = seq
		w.cond.Broadcast()
	}
}

// await waits for every collected entry to resolve and maps the outcome:
// ErrHalted if any waited op (following supersede chains) is halted, and
// for FenceOps ErrDropped if one of its own ops was dropped.
func (w *Writer) await(ctx context.Context, wait []*entry, own map[uint64]bool) error {
	for _, e := range wait {
		select {
		case <-e.done:
			continue
		default:
		}
		select {
		case <-e.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var halted, dropped bool
	for _, e := range wait {
		switch w.finalOf(e) {
		case StateHalted:
			halted = true
		case StateDropped:
			if own[e.seq] {
				dropped = true
			}
		}
	}
	if halted {
		return ErrHalted
	}
	if dropped {
		return ErrDropped
	}
	return nil
}

// finalOf follows an entry's supersede chain to the state that settled
// it. Reading states after the entry's done channel was received is
// safe: the writer sets every state before closing the channel that
// reaches the reader.
func (w *Writer) finalOf(e *entry) State {
	for e.state == StateSuperseded && e.replacedBy != nil {
		e = e.replacedBy
	}
	return e.state
}

func (w *Writer) outcomeOf(e *entry) error {
	switch w.finalOf(e) {
	case StateDropped:
		return ErrDropped
	case StateHalted:
		return ErrHalted
	default:
		return nil
	}
}

// ---- the in-apply marker (plan 4.0, step 2.4) ----

type inApplyKey struct{}

// withInApply marks ctx as running inside an op's Apply. The writer
// begins every batch transaction with such a context.
func withInApply(ctx context.Context) context.Context {
	return context.WithValue(ctx, inApplyKey{}, true)
}

// InApply reports whether ctx carries the writer's in-apply marker.
func InApply(ctx context.Context) bool {
	_, ok := ctx.Value(inApplyKey{}).(bool)
	return ok
}

// errInApply is the panic an in-apply fence raises; the fence tests
// match on it.
const errInApply = "writeback: a fence ran inside an op's Apply — an apply reads through its own transaction only, never through the fence"

// AssertNotInApply panics when called from inside an op's Apply. The
// fenced read helpers (the store's query helpers, once they land in step
// 2.6) call it before touching the read pool, so an apply that reads
// outside its transaction is caught in any test that reaches it — the
// alternative is the writer deadlocking on its own fence. The marker
// travels two ways because Apply receives no context of its own: a
// marked context is honored if one is passed, and in test builds the
// writer's own apply goroutine is recognized ambiently. In production
// the ambient check is off (plan 4.0 scopes the panic to test builds).
func (w *Writer) AssertNotInApply(ctx context.Context) {
	if InApply(ctx) {
		panic(errInApply)
	}
	if testing.Testing() && w.applying.Load() && w.runGID.Load() != 0 && goroutineID() == w.runGID.Load() {
		panic(errInApply)
	}
}

// goroutineID returns the current goroutine's ID, parsed from its stack
// header — the ambient half of the in-apply probe, used only in test
// builds. While an apply runs, the run goroutine is alive, so its ID
// cannot be recycled under a concurrent fence from another goroutine.
func goroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := string(buf[:n])
	s, ok := strings.CutPrefix(s, "goroutine ")
	if !ok {
		return 0
	}
	if i := strings.IndexByte(s, ' '); i >= 0 {
		s = s[:i]
	}
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// ---- payload mutation detection (plan 4.4, test builds only) ----

// mutationFailure reports a payload found mutated between enqueue and
// apply. The default names the tenant and key and fails loudly; tests
// that inject a mutation replace it to assert on the report instead of
// taking the whole binary down.
var mutationFailure = func(tenant, key string) {
	panic(fmt.Sprintf("writeback: payload mutated after enqueue (tenant %q key %q)", tenant, key))
}

// checkMutation compares the live payload with the copy taken at enqueue
// and fails the test on any difference, naming the tenant and key. It
// only runs in test builds; a payload it cannot snapshot (funcs, chans)
// is skipped, and unexported reference fields inside a payload struct are
// shared by the copy — the documented edge of reflection-based copying.
func (w *Writer) checkMutation(e *entry) {
	if !testing.Testing() || !e.snapshotOK {
		return
	}
	if !reflect.DeepEqual(e.snapshot, e.op.Payload) {
		mutationFailure(e.op.Tenant, e.op.Key)
	}
}

// deepCopy snapshots a payload by reflection. ok is false for values it
// cannot copy faithfully (funcs, channels, unsafe pointers), which turns
// the detector off for that op rather than reporting a phantom mutation.
func deepCopy(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	rv := reflect.ValueOf(v)
	if !copyable(rv) {
		return nil, false
	}
	out := reflect.New(rv.Type()).Elem()
	if !copyInto(out, rv) {
		return nil, false
	}
	return out.Interface(), true
}

// copyable reports whether deepCopy can snapshot v.
func copyable(rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return false
	}
	return true
}

func copyInto(dst, src reflect.Value) bool {
	switch src.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
		dst.Set(src)
		return true
	case reflect.Pointer:
		if src.IsNil() {
			dst.Set(reflect.Zero(src.Type()))
			return true
		}
		dst.Set(reflect.New(src.Type().Elem()))
		return copyInto(dst.Elem(), src.Elem())
	case reflect.Struct:
		// Whole-value assignment copies unexported fields too (it is
		// allowed: src is not a read-only value); exported reference
		// fields are then deep-copied over it.
		dst.Set(src)
		for i := 0; i < src.NumField(); i++ {
			if src.Type().Field(i).PkgPath != "" {
				// Unexported: shared with the copy — the documented
				// edge of reflection-based copying. But a func or
				// channel among them can never compare equal:
				// reflect.DeepEqual treats distinct non-nil funcs as
				// different, so the copy would report a phantom
				// mutation for a payload that never moved. Refuse the
				// snapshot instead and the caller skips detection.
				if !copyable(src.Field(i)) {
					return false
				}
				continue
			}
			if !copyable(src.Field(i)) {
				return false
			}
			if !copyInto(dst.Field(i), src.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if src.IsNil() {
			dst.Set(reflect.Zero(src.Type()))
			return true
		}
		out := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			if !copyable(src.Index(i)) {
				return false
			}
			if !copyInto(out.Index(i), src.Index(i)) {
				return false
			}
		}
		dst.Set(out)
		return true
	case reflect.Array:
		dst.Set(src)
		for i := 0; i < src.Len(); i++ {
			if !copyable(src.Index(i)) {
				return false
			}
			if !copyInto(dst.Index(i), src.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if src.IsNil() {
			dst.Set(reflect.Zero(src.Type()))
			return true
		}
		out := reflect.MakeMapWithSize(src.Type(), src.Len())
		iter := src.MapRange()
		for iter.Next() {
			k, ok := copyValue(iter.Key())
			if !ok {
				return false
			}
			v, ok := copyValue(iter.Value())
			if !ok {
				return false
			}
			out.SetMapIndex(k, v)
		}
		dst.Set(out)
		return true
	case reflect.Interface:
		if src.IsNil() {
			dst.Set(reflect.Zero(src.Type()))
			return true
		}
		v, ok := copyValue(src.Elem())
		if !ok {
			return false
		}
		dst.Set(v)
		return true
	default:
		return false
	}
}

// copyValue deep-copies a non-addressable value into a fresh one.
func copyValue(rv reflect.Value) (reflect.Value, bool) {
	if !copyable(rv) {
		return reflect.Value{}, false
	}
	out := reflect.New(rv.Type()).Elem()
	if !copyInto(out, rv) {
		return reflect.Value{}, false
	}
	return out, true
}
