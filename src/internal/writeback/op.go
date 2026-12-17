// Package writeback implements the ordered writer for the library database.
// Every write to the store becomes an op in one FIFO queue, applied by a
// single goroutine in batches; reads take a fence first so no read ever
// observes a table that has a pending op writing to it. The design is the
// write-back plan's sections 4.1 (one ordered writer), 4.2 (ops,
// coalescing, batching), 4.3 (the read fence), 4.4 (the derived class)
// and 4.8 (concurrency semantics).
//
// The package does not import internal/store: the store depends on this
// package, never the other way round.
package writeback

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Class decides what happens to a pending op on a crash or at shutdown.
type Class int

const (
	// ClassDerived is safe to lose: the value can be recomputed from
	// data the database keeps, so a pending Derived op is discarded at
	// Close and never journaled. (The constructors Derived/Durable take
	// the bare names — they are the call sites every op is built at.)
	ClassDerived Class = iota
	// ClassDurable cannot be recomputed: losing it loses user data or a
	// fact. A Durable op is journaled before its caller is acknowledged
	// (the journal lands in Phase 3) and drained at Close.
	ClassDurable
)

func (c Class) String() string {
	if c == ClassDurable {
		return "durable"
	}
	return "derived"
}

// Op is one write. It is built with Derived or Durable; the apply function
// must be a named function (never a func literal), and everything the apply
// reads arrives through Payload — the payload is owned by the op from
// enqueue on, so the writer runs the apply after the caller has returned
// without racing it. Payload rules: see Derived and Durable below.
type Op struct {
	// Tenant names the producer (metric values, job progress, imports…).
	Tenant string
	// Key is the coalescing identity within the tenant ("" = never
	// coalesce). A newer Derived op with the same (Tenant, Key) supersedes
	// a pending one that has not started; Durable ops never coalesce.
	Key string
	// Class decides shutdown and failure handling (see Class).
	Class Class
	// Writes is every table the apply writes — side effects included —
	// so the read fence can decide which reads wait on this op.
	Writes []string
	// Payload is the op's data, owned by the op from enqueue on.
	Payload any
	// Apply writes Payload inside the batch transaction. It must be a
	// named function: the applycheck analyzer rejects a func literal or a
	// method value at the Derived/Durable call site, so nothing mutable is
	// captured implicitly.
	Apply func(tx *sql.Tx, payload any) error
	// ApplyDB is the apply of an OutsideTx op: it runs Payload with the
	// writer's own handle instead of a transaction (see OutsideTx). An
	// OutsideTx op must set ApplyDB; a transactional op must set Apply.
	ApplyDB func(db *sql.DB, payload any) error
	// OutsideTx marks an op the writer runs outside any transaction —
	// on the writer goroutine, in queue position, between one batch's
	// COMMIT and the next batch's BEGIN (plan 4.7's export checkpoint:
	// PRAGMA wal_checkpoint is not meaningful inside a transaction).
	// Ordering is unchanged: it is still one FIFO entry with a seq, so
	// every op before it has committed when it starts and no batch
	// behind it starts until it returns (fence-then-run). It is never
	// batched with other ops, it writes no tables (Writes stays empty,
	// so no read fences on it), and a failure follows the usual
	// Derived-drop / Durable-halt rule.
	OutsideTx bool
	// Record is the serializable form of a Durable op (Phase 3's
	// journal). Durable[T] builds it; Enqueue encodes Payload into it.
	Record *Record
}

// Record is the journalable form of a Durable op: the kind names the
// decoder registered for it, Version is that kind's record version, Key is
// the op's coalescing key and Payload is the encoded op payload.
type Record struct {
	Kind    string
	Version int
	Key     string
	Payload []byte
}

// Derived builds a Derived op, wrapping the typed apply so the op's Apply
// signature stays `func(*sql.Tx, any) error`. payload is owned by the op
// from enqueue on: the writer deep-copies it in test builds and fails the
// test if it changes before the apply runs.
func Derived[T any](tenant, key string, writes []string, payload T, apply func(tx *sql.Tx, payload T) error) Op {
	return Op{
		Tenant:  tenant,
		Key:     key,
		Class:   ClassDerived,
		Writes:  writes,
		Payload: payload,
		Apply: func(tx *sql.Tx, p any) error {
			return apply(tx, p.(T))
		},
	}
}

// Durable builds a Durable op with the given record kind. Enqueue encodes
// payload into Record.Payload (JSON) at the acknowledgement point, so the
// record — not the caller's value — is what the apply's data is snapshotted
// from once the journal lands (Phase 3). Durable ops never supersede each
// other: replay must reproduce every acknowledged transition in order.
func Durable[T any](kind, tenant, key string, writes []string, payload T, apply func(tx *sql.Tx, payload T) error) Op {
	return Op{
		Tenant:  tenant,
		Key:     key,
		Class:   ClassDurable,
		Writes:  writes,
		Payload: payload,
		Apply: func(tx *sql.Tx, p any) error {
			return apply(tx, p.(T))
		},
		Record: &Record{Kind: kind, Key: key},
	}
}

// State is an op's position in its life. Every op ends in exactly one
// terminal state — applied, superseded, dropped or rejected (plan 4.8) —
// except halted, which is the state of the Durable op that failed its
// retry and of every op behind it: it never resolves in this process.
type State uint8

const (
	// StatePending is queued but not yet in a batch.
	StatePending State = iota
	// StateStarted is in the current batch (it may no longer be
	// superseded: a running op always applies).
	StateStarted
	// StateApplied committed.
	StateApplied
	// StateSuperseded was replaced by a newer Derived op with the same
	// (Tenant, Key) before it started; it never applies.
	StateSuperseded
	// StateDropped is a Derived op that failed its retry (or was
	// discarded at Close): its savepoint rolled back and the writer
	// continued.
	StateDropped
	// StateHalted is a Durable op that failed its retry and every op
	// behind it. It never applies in this process; a fence waiting on it
	// returns ErrHalted.
	StateHalted
	// StateRejected was refused at Enqueue (after Seal or a halt) and was
	// never given a sequence number.
	StateRejected
)

func (s State) String() string {
	switch s {
	case StatePending:
		return "pending"
	case StateStarted:
		return "started"
	case StateApplied:
		return "applied"
	case StateSuperseded:
		return "superseded"
	case StateDropped:
		return "dropped"
	case StateHalted:
		return "halted"
	case StateRejected:
		return "rejected"
	}
	return "unknown"
}

// The writer's terminal errors. Enqueue returns ErrClosing after Seal and
// ErrHalted after a halt; Fence/FenceOps (and Ticket.Wait, in tests)
// return ErrHalted when anything they wait on is halted, and FenceOps
// additionally returns ErrDropped when one of its own ops was dropped —
// that is how a producer chaining on its own earlier write learns the
// write it needed was lost.
var (
	ErrClosing = errors.New("writeback: writer is closing")
	ErrHalted  = errors.New("writeback: writer halted")
	ErrDropped = errors.New("writeback: op was dropped")
)

// Ticket is an op's acknowledgement handle: Seq is its position in the
// order and State reads the op's current (or final) state without
// blocking. Waiting for an op to resolve is a fence's job — production
// code never waits on its own commit (plan §7 step 8.1); Ticket.Wait
// exists only in export_test.go, for tests. A ticket from a rejected
// Enqueue carries the Enqueue error and no op.
type Ticket struct {
	w   *Writer
	e   *entry
	err error
}

// Seq returns the op's sequence number (0 for a rejected enqueue).
func (t Ticket) Seq() uint64 {
	if t.e == nil {
		return 0
	}
	return t.e.seq
}

// State reads the op's current state without blocking: the entry's own
// state, or — for a superseded op — the state of the replacement chain's
// last entry (the same resolution Ticket.Wait reported: an op that was
// replaced has not itself decided anything). A rejected enqueue reads as
// StateRejected. State is a read of where the op IS: a caller that needs
// the op resolved first takes a fence (Fence/FenceOps on its tables or
// its tenant+keys), and only then reads the outcome.
func (t Ticket) State() State {
	if t.e == nil {
		return StateRejected
	}
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	return t.w.finalOf(t.e)
}

// AllTables is the sentinel a table list carries for "every table": the
// fence waits on every pending op when it sees it. sqlTables returns it
// for a statement it cannot resolve, so an unresolvable read fails closed
// (it waits for everything rather than for nothing).
const AllTables = "*"

// DurationBounds are the upper bounds of a Histogram's buckets, in order.
// Bucket i holds durations greater than bounds[i-1] and up to bounds[i]
// (bounds[-1] is 0); the final bucket holds everything above the last
// bound.
var DurationBounds = []time.Duration{
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond,
	10 * time.Millisecond, 25 * time.Millisecond, 50 * time.Millisecond,
	100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond,
	time.Second, 2 * time.Second, 5 * time.Second,
}

// Histogram records durations into the fixed DurationBounds buckets, with
// their sum and maximum, so a budget can be tuned from what the writer
// actually held rather than from op counts. It is not safe for concurrent
// use on its own: the writer records under its mutex and Stats returns a
// copy.
type Histogram struct {
	counts []int64
	sum    time.Duration
	max    time.Duration
}

func newHistogram() Histogram {
	return Histogram{counts: make([]int64, len(DurationBounds)+1)}
}

func (h *Histogram) record(d time.Duration) {
	if h.counts == nil {
		h.counts = make([]int64, len(DurationBounds)+1)
	}
	i := 0
	for i < len(DurationBounds) && d > DurationBounds[i] {
		i++
	}
	h.counts[i]++
	h.sum += d
	if d > h.max {
		h.max = d
	}
}

// Counts returns the per-bucket counts (read-only; index against
// DurationBounds, with the last entry the overflow bucket).
func (h Histogram) Counts() []int64 { return h.counts }

// Sum returns the total of every recorded duration.
func (h Histogram) Sum() time.Duration { return h.sum }

// Max returns the largest recorded duration.
func (h Histogram) Max() time.Duration { return h.max }

// snapshot copies the histogram so a Stats copy never shares buckets with
// the live writer.
func (h Histogram) snapshot() Histogram {
	if h.counts == nil {
		return h
	}
	c := make([]int64, len(h.counts))
	copy(c, h.counts)
	return Histogram{counts: c, sum: h.sum, max: h.max}
}

// Stats is a point-in-time copy of the writer's counters. Pending counts
// every op still in the queue (queued, started or halted). Batches counts
// COMMIT attempts; Applied, Superseded and Dropped count resolved ops;
// RejectedClosing counts Enqueues refused by Seal; Moved and
// UpstreamFenceWait are recorded by tenants that invalidate overlay
// entries and by reads that wait on upstream units (plan 5.1).
type Stats struct {
	Pending         int64
	Batches         int64
	Applied         int64
	Superseded      int64
	Dropped         int64
	Moved           int64
	RejectedClosing int64
	// Occupancy is each batch's writer occupancy: BEGIN IMMEDIATE to the
	// return of COMMIT, including lock acquisition, every apply and the
	// commit's fsync (plan 4.2).
	Occupancy Histogram
	// Commit is the COMMIT call alone, separated so the budget can tell
	// lock-and-apply time from the commit itself.
	Commit Histogram
	// UpstreamFenceWait is the time reads spent waiting on upstream
	// units' pending ops (plan 5.1 item 8).
	UpstreamFenceWait time.Duration
}

// encodePayload encodes a Durable payload into its Record. JSON is the
// Phase 2 stand-in for the journal's record encoding; the journal (Phase
// 3) keeps the same bytes as its payload.
func encodePayload(payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("writeback: encode payload: %w", err)
	}
	return b, nil
}
