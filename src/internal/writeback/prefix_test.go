package writeback_test

// The journal prefix property test (write-back plan 7, step 3.10):
// random sequences of Derived and Durable ops with failures injected at
// savepoint and at retry (payload.Fail), plus every COMMIT-fault kind of
// commitfault.go — asserted on BOTH columns of the plan's fault table:
// the writer's behaviour (halt vs retry, which ops applied, order sorted
// by seq) and the state a restart finds.
//
// The restart is the REAL one: every phase ends by closing the test
// writer and running store.Open over the same files, so replay, the
// trim and the marker refusals under test are the shipped code paths,
// not a harness copy. A phase boundary models a process restart: the
// apply-failure counters are reset (payload.Fail is a transient
// condition tracked in the recorder, never in the payload — a fresh
// process starts with it gone, so replay's applies succeed).
//
// Determinism: the random plan is generated from a logged seed
// (SPECTRA_TEST_PREFIX_SEED overrides it; each run logs its seed and a
// digest of the generated plan), so a failure reproduces from the
// report. Batch grouping inside a run is timing-dependent; every
// invariant asserted here holds under any grouping, which is what makes
// it a property.
//
// The seq ledger (plan 3.10's "no seq is reused"): every sequence
// number the writer hands out — across every phase and restart of a
// subtest — is claimed once, and a second claim fails the test; every
// journal record above the setup marker must belong to a claimed Durable
// op, and the first enqueue after each restart must sit above every seq
// ever claimed.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// ---- the test op ----

const (
	// prefixKind is the registered record kind of every Durable test op:
	// decodePrefixRecord rebuilds it at replay.
	prefixKind = "prefix-op"
	// prefixTenant is the tenant of every op except the fault table's
	// blocker (which needs its own so its apply time never feeds the
	// faulted batch's admission prediction).
	prefixTenant = "prefix-test"
	// prefixTable is the one table every test op writes; its columns are
	// the three assertions the plan makes of an apply: applies counts
	// committed applies of the id (a replay over an already-applied row
	// shows 2, never hidden by the primary key), ord is the global apply
	// order computed inside the batch transaction (apply order == seq
	// order, across restarts — replay appends after the last committed
	// ord).
	prefixTable = "prefix_ops"
)

// prefixPayload is the test op's data: plain, copyable values so the
// mutation detector's snapshot works. Fail is the number of attempts
// that fail (tracked in the recorder, never by mutating the payload).
type prefixPayload struct {
	ID   uint64 `json:"id"`
	Fail int    `json:"fail"`
}

// prefixApply is the one apply of the test op: record the attempt, wait
// on a registered gate, fail the first Fail attempts (the plan's
// savepoint and retry injection), then upsert the op's row.
func prefixApply(tx *sql.Tx, p prefixPayload) error {
	n := prefixRec.enter(p.ID)
	prefixRec.waitHold(p.ID)
	// The row goes in BEFORE the injected failure, like writer_test.go's
	// Row flag: a savepoint that failed to roll back would leave it
	// behind, and the applies count would show the double apply.
	var ord int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(ord),0)+1 FROM ` + prefixTable).Scan(&ord); err != nil {
		return fmt.Errorf("prefix: next apply order: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO `+prefixTable+`(id, applies, ord) VALUES (?, 1, ?) `+
			`ON CONFLICT(id) DO UPDATE SET applies = applies + 1, ord = excluded.ord`,
		p.ID, ord); err != nil {
		return fmt.Errorf("prefix: upsert op %d: %w", p.ID, err)
	}
	if !prefixRec.replayPhase() && n <= p.Fail {
		return fmt.Errorf("prefix: injected apply failure for op %d (attempt %d)", p.ID, n)
	}
	return nil
}

// decodePrefixRecord rebuilds the op a journal record carries — the
// store's replay path reaches it through writeback.DecodeRecord at
// every restart, so it must reproduce the exact op the enqueue staged.
func decodePrefixRecord(b []byte) (writeback.Op, error) {
	var p prefixPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return writeback.Op{}, fmt.Errorf("prefix: decode payload: %w", err)
	}
	return writeback.Durable(prefixKind, prefixTenant, "", []string{prefixTable}, p, prefixApply), nil
}

func init() {
	writeback.RegisterKind(prefixKind, 1, decodePrefixRecord)
}

// prefixDerivedOp / prefixDurableOp build the two op shapes. Key is ""
// so nothing supersedes: the property is about applies and seqs, not
// coalescing (pinned by the writer's own tests).
func prefixDerivedOp(id uint64, fail int, tenant string) writeback.Op {
	return writeback.Derived(tenant, "", []string{prefixTable}, prefixPayload{ID: id, Fail: fail}, prefixApply)
}

func prefixDurableOp(id uint64, fail int) writeback.Op {
	return writeback.Durable(prefixKind, prefixTenant, "", []string{prefixTable}, prefixPayload{ID: id, Fail: fail}, prefixApply)
}

// ---- the apply recorder ----

// prefixHold gates one op's apply: the apply signals started and blocks
// until release (the fault table's blocker choreography).
type prefixHold struct {
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once
	relOnce   sync.Once
}

// prefixRecorder tracks every attempt of every test op. It is package
// state because the apply is a named function (the applycheck rule) and
// can only reach package-level state — the shape writer_test.go's
// recorder takes. replayPhase models a process restart: a phase
// boundary sets it around store.Open, so replay's applies run with the
// transient failure condition gone.
type prefixRecorder struct {
	mu       sync.Mutex
	attempts map[uint64]int
	order    []uint64
	holds    map[uint64]*prefixHold
	replay   bool
}

var prefixRec = &prefixRecorder{
	attempts: map[uint64]int{},
	holds:    map[uint64]*prefixHold{},
}

// reset clears the recorder for a fresh subtest: ids repeat across
// subtests, so attempt history must not leak into the next run.
func (r *prefixRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts = map[uint64]int{}
	r.order = nil
	r.holds = map[uint64]*prefixHold{}
	r.replay = false
}

func (r *prefixRecorder) enter(id uint64) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts[id]++
	r.order = append(r.order, id)
	return r.attempts[id]
}

func (r *prefixRecorder) attemptsFor(id uint64) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts[id]
}

// retryOrder returns the ids whose SECOND attempt ran, in attempt order
// — the "retries its ops individually, in order" observation.
func (r *prefixRecorder) retryOrder(ids []uint64) []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	want := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	seen := map[uint64]int{}
	var out []uint64
	for _, id := range r.order {
		seen[id]++
		if seen[id] == 2 && want[id] {
			out = append(out, id)
		}
	}
	return out
}

func (r *prefixRecorder) setReplay(v bool) {
	r.mu.Lock()
	r.replay = v
	r.mu.Unlock()
}

func (r *prefixRecorder) replayPhase() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.replay
}

func (r *prefixRecorder) hold(id uint64) (started <-chan struct{}, release func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := &prefixHold{started: make(chan struct{}), release: make(chan struct{})}
	r.holds[id] = h
	return h.started, func() {
		h.relOnce.Do(func() { close(h.release) })
	}
}

func (r *prefixRecorder) waitHold(id uint64) {
	r.mu.Lock()
	h := r.holds[id]
	r.mu.Unlock()
	if h == nil {
		return
	}
	h.startOnce.Do(func() { close(h.started) })
	<-h.release
}

// releaseAll opens every registered gate — the cleanup path, so a failed
// assertion never leaves the writer goroutine parked in an apply.
func (r *prefixRecorder) releaseAll() {
	r.mu.Lock()
	holds := make([]*prefixHold, 0, len(r.holds))
	for _, h := range r.holds {
		holds = append(holds, h)
	}
	r.mu.Unlock()
	for _, h := range holds {
		h.relOnce.Do(func() { close(h.release) })
	}
}

// ---- the sequence ledger ----

// prefixLedgerOp is one enqueued op's identity.
type prefixLedgerOp struct {
	id      uint64
	seq     uint64
	durable bool
	who     string
}

// prefixLedger claims every sequence number this test's ops earn in the
// plan's no-reuse universe — "every seq written to a valid journal
// record and every seq in a committed batch" — across every phase and
// restart of a subtest, and fails the test on a reuse. A seq assigned
// to an op that neither journaled nor committed (a Derived op halted
// before its batch) is outside that universe: the store may reissue it
// at the next restart, exactly like a torn-tail seq (plan 3.5), so it
// is recorded for lookups but never claimed.
type prefixLedger struct {
	t  *testing.T
	mu sync.Mutex
	// assigned: every seq handed out, for lookups (overwritten if a
	// later restart reissues it — the old op is unreachable then anyway).
	assigned map[uint64]prefixLedgerOp
	// claimed: seq -> op id, THE no-reuse universe (Durable at
	// enqueue — its journal record pins the seq — plus every op that
	// got a row, i.e. committed).
	claimed map[uint64]uint64
	byID    map[uint64]prefixLedgerOp
	nextID  uint64
	maxSeq  uint64 // max claimed seq
}

func newPrefixLedger(t *testing.T) *prefixLedger {
	return &prefixLedger{t: t,
		assigned: map[uint64]prefixLedgerOp{},
		claimed:  map[uint64]uint64{},
		byID:     map[uint64]prefixLedgerOp{}}
}

func (l *prefixLedger) nextOpID() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nextID++
	return l.nextID
}

// claim records an enqueue: assigned + byID always, and the no-reuse
// claim when the op is Durable (its journal record pins the seq).
func (l *prefixLedger) claim(id, seq uint64, durable bool, who string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if prev, ok := l.byID[id]; ok {
		l.t.Errorf("op id=%d enqueued twice (%s and %s)", id, prev.who, who)
	}
	op := prefixLedgerOp{id: id, seq: seq, durable: durable, who: who}
	l.assigned[seq] = op
	l.byID[id] = op
	if durable {
		l.claimSeqLocked(seq, id, who)
	}
}

// claimCommitted records that an op's seq is in a committed batch (its
// row exists), completing the claim of a Derived op.
func (l *prefixLedger) claimCommitted(op prefixLedgerOp) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.claimSeqLocked(op.seq, op.id, op.who)
}

func (l *prefixLedger) claimSeqLocked(seq, id uint64, who string) {
	if prev, ok := l.claimed[seq]; ok && prev != id {
		l.t.Errorf("sequence number %d reused: first by %s, then by %s", seq, l.byID[prev].who, who)
	}
	l.claimed[seq] = id
	if seq > l.maxSeq {
		l.maxSeq = seq
	}
}

func (l *prefixLedger) op(id uint64) prefixLedgerOp {
	l.mu.Lock()
	defer l.mu.Unlock()
	op, ok := l.byID[id]
	if !ok {
		l.t.Fatalf("op id=%d is not in the ledger", id)
	}
	return op
}

func (l *prefixLedger) byIDLookup(id uint64) (prefixLedgerOp, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	op, ok := l.byID[id]
	return op, ok
}

func (l *prefixLedger) bySeq(seq uint64) (prefixLedgerOp, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	op, ok := l.assigned[seq]
	return op, ok
}

// isClaimed reports whether seq is in the no-reuse universe.
func (l *prefixLedger) isClaimed(seq uint64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.claimed[seq]
	return ok
}

// claimedOp returns the op that claimed seq.
func (l *prefixLedger) claimedOp(seq uint64) (prefixLedgerOp, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id, ok := l.claimed[seq]
	if !ok {
		return prefixLedgerOp{}, false
	}
	op, ok := l.byID[id]
	return op, ok
}

// forEach walks the claimed universe in seq order.
func (l *prefixLedger) forEach(f func(seq uint64, op prefixLedgerOp)) {
	l.mu.Lock()
	seqs := make([]uint64, 0, len(l.claimed))
	for seq := range l.claimed {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	ops := make(map[uint64]prefixLedgerOp, len(l.byID))
	for id, op := range l.byID {
		ops[id] = op
	}
	claimed := make(map[uint64]uint64, len(l.claimed))
	for seq, id := range l.claimed {
		claimed[seq] = id
	}
	l.mu.Unlock()
	for _, seq := range seqs {
		if op, ok := ops[claimed[seq]]; ok {
			f(seq, op)
		}
	}
}

func (l *prefixLedger) max() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.maxSeq // the max CLAIMED seq (the plan's no-reuse universe)
}

func (l *prefixLedger) maxDurable() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var max uint64
	for _, op := range l.byID {
		if op.durable && op.seq > max {
			max = op.seq
		}
	}
	return max
}

// ---- paths and raw readers ----

// prefixPaths are the shared files one subtest runs every phase
// against: the library database and its journal, exactly where
// store.Open looks for them.
type prefixPaths struct {
	dbPath  string
	journal string
	dsn     string
	probes  int
}

// prefixDSN is store.Open's own DSN, including the test-only
// synchronous(NORMAL): a SIGKILL-recoverable WAL at suite speed.
func prefixDSN(dbPath string) string {
	return dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate&_pragma=synchronous(NORMAL)"
}

// newPrefixPaths creates the baseline library through the real
// store.Open — schema, marker row, journal — then adds the test's own
// table (not part of the schema; every CREATE in schema.sql is
// IF NOT EXISTS, so later opens leave it alone).
func newPrefixPaths(t *testing.T) *prefixPaths {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	p := &prefixPaths{
		dbPath:  dbPath,
		journal: filepath.Join(dir, "spectra.wbj"),
		dsn:     prefixDSN(dbPath),
	}
	db, err := sql.Open("sqlite", p.dsn)
	if err != nil {
		t.Fatalf("open for the test table: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE ` + prefixTable +
		` (id INTEGER PRIMARY KEY, applies INTEGER NOT NULL, ord INTEGER NOT NULL)`); err != nil {
		t.Fatalf("create %s: %v", prefixTable, err)
	}
	return p
}

// readPrefixMarkers reads the two write-back markers; present is false
// when the marker row is gone (the refusal kinds' fault deletes it).
func readPrefixMarkers(db *sql.DB) (durable, batch uint64, present bool, err error) {
	err = db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied WHERE id = 1`).Scan(&durable, &batch)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, 0, false, nil
	case err != nil:
		return 0, 0, false, err
	}
	return durable, batch, true, nil
}

type prefixRow struct {
	id      uint64
	applies uint64
	ord     uint64
}

// readPrefixRows returns every test row in apply order.
func readPrefixRows(db *sql.DB) ([]prefixRow, error) {
	rs, err := db.Query(`SELECT id, applies, ord FROM ` + prefixTable + ` ORDER BY ord`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rs.Close() }()
	var out []prefixRow
	for rs.Next() {
		var r prefixRow
		if err := rs.Scan(&r.id, &r.applies, &r.ord); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// readJournalRecords reads every valid record currently in the journal
// (the store must be closed: this opens the file on its own).
func readJournalRecords(t *testing.T, path string) []writeback.JournalRecord {
	t.Helper()
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open journal for reading: %v", err)
	}
	recs := j.Records()
	if err := j.Close(); err != nil {
		t.Fatalf("close journal: %v", err)
	}
	return recs
}

// readFileOrNil reads a file for the byte-for-byte refusal comparisons;
// a missing file reads as nil (a refusing Open must not create it).
func readFileOrNil(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return b
}

// ---- one run phase (a process lifetime) ----

// prefixPhase is one process lifetime over the shared files: a test
// writer with the journal attached, closed before the restart that
// replaces it.
type prefixPhase struct {
	t        *testing.T
	paths    *prefixPaths
	ledger   *prefixLedger
	db       *sql.DB
	reader   *sql.DB
	w        *writeback.Writer
	j        *writeback.Journal
	setupMax uint64
	// syntheticBatch is the one batch_seq value a busyMarkerUnexpected
	// round may leave behind (0 = none): the fault's own marker write,
	// prevBatchSeq-1, which can name a seq no batch committed (a dropped
	// Derived op). See runPrefixProperty.
	syntheticBatch uint64

	closeOnce sync.Once
	closeErr  error

	mu      sync.Mutex
	applied []uint64
	tickets []writeback.Ticket
}

func openPrefixPhase(t *testing.T, paths *prefixPaths, ledger *prefixLedger) *prefixPhase {
	t.Helper()
	return openPrefixPhaseMode(t, paths, ledger, writeback.Deferred)
}

// openPrefixPhaseMode is openPrefixPhase with the writer mode chosen by
// the caller — Manual lets a test enqueue (its Durable record fsynced
// at the acknowledgement) before anything applies, which the RLIMIT
// real-fault test needs to lower the file-size limit between the
// enqueue and the batch's COMMIT.
func openPrefixPhaseMode(t *testing.T, paths *prefixPaths, ledger *prefixLedger, mode writeback.Mode) *prefixPhase {
	t.Helper()
	db, err := sql.Open("sqlite", paths.dsn)
	if err != nil {
		t.Fatalf("open writer handle: %v", err)
	}
	// One writer connection, like the store's handle (the audit pins the
	// batch's connection; every test read goes through the reader).
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	reader, err := sql.Open("sqlite", paths.dsn)
	if err != nil {
		t.Fatalf("open reader handle: %v", err)
	}
	durable, batch, present, err := readPrefixMarkers(reader)
	if err != nil || !present {
		t.Fatalf("markers at phase start: present=%v err=%v, want the baseline marker row", present, err)
	}
	// The busyMarkerUnexpected precondition, asserted for every phase:
	// prevBatchSeq-1 only exists once a batch has committed
	// (commitfault.go's note — on a first-ever batch the fallback 0
	// would classify as a plain rollback instead of a halt).
	if batch < 1 {
		t.Fatalf("phase starts with batch_seq=%d; want a committed batch at seq >= 1 first", batch)
	}
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: paths.journal, DurableSeq: durable})
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	setupMax := durable
	if batch > setupMax {
		setupMax = batch
	}
	p := &prefixPhase{t: t, paths: paths, ledger: ledger, db: db, reader: reader, j: j, setupMax: setupMax}
	p.w = writeback.New(db, writeback.Options{
		Mode: mode,
		OnApplied: func(_ writeback.Op, seq uint64, _ error) {
			p.mu.Lock()
			p.applied = append(p.applied, seq)
			p.mu.Unlock()
		},
	})
	p.w.SetJournal(j)
	p.w.InitMarkers(batch)
	// The same seed store.Open applies: never hand out a seq the
	// markers or the journal already know (the journal's own
	// queueCheck would refuse a reuse; this makes it impossible).
	p.w.SeedSeq(setupMax + 1)
	t.Cleanup(func() { _ = p.shutdown() })
	return p
}

// enqueue assigns the op its seq and claims it in the ledger.
func (p *prefixPhase) enqueue(t *testing.T, id uint64, op writeback.Op) writeback.Ticket {
	t.Helper()
	tk, err := p.w.Enqueue(op)
	if err != nil {
		t.Fatalf("enqueue op id=%d: %v", id, err)
	}
	pl, ok := op.Payload.(prefixPayload)
	if !ok || pl.ID != id {
		t.Fatalf("op id=%d carries payload %+v", id, op.Payload)
	}
	p.ledger.claim(id, tk.Seq(), op.Class == writeback.ClassDurable, fmt.Sprintf("op id=%d", id))
	p.mu.Lock()
	p.tickets = append(p.tickets, tk)
	p.mu.Unlock()
	return tk
}

// tryEnqueue is enqueue for the random test, where a halt can land
// mid-round (a retry failure or an armed fault): a refused enqueue was
// never acknowledged and never took a seq.
func (p *prefixPhase) tryEnqueue(t *testing.T, id uint64, op writeback.Op) (writeback.Ticket, bool) {
	t.Helper()
	tk, err := p.w.Enqueue(op)
	if errors.Is(err, writeback.ErrHalted) {
		return writeback.Ticket{}, false
	}
	if err != nil {
		t.Fatalf("enqueue op id=%d: %v", id, err)
	}
	p.ledger.claim(id, tk.Seq(), op.Class == writeback.ClassDurable, fmt.Sprintf("op id=%d", id))
	p.mu.Lock()
	p.tickets = append(p.tickets, tk)
	p.mu.Unlock()
	return tk, true
}

// fence waits for every op that writes the test table: nil when they all
// resolved, ErrHalted when the writer stopped.
func (p *prefixPhase) fence() error {
	return p.w.Fence(context.Background(), []string{prefixTable}, nil)
}

func (p *prefixPhase) appliedSeqs() []uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]uint64(nil), p.applied...)
}

func (p *prefixPhase) markers(t *testing.T) (durable, batch uint64, present bool) {
	t.Helper()
	d, b, ok, err := readPrefixMarkers(p.reader)
	if err != nil {
		t.Fatalf("read markers: %v", err)
	}
	return d, b, ok
}

func (p *prefixPhase) rowsByID(t *testing.T) map[uint64]prefixRow {
	t.Helper()
	rows, err := readPrefixRows(p.reader)
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	out := make(map[uint64]prefixRow, len(rows))
	for _, r := range rows {
		out[r.id] = r
	}
	return out
}

// shutdown closes the phase: release every gate, close the writer (a
// halted writer reports its halt error), close the journal, check the
// journal against the ledger, close the handles. Idempotent — the
// cleanup hook runs it again after the explicit call.
func (p *prefixPhase) shutdown() error {
	p.closeOnce.Do(func() {
		prefixRec.releaseAll()
		p.closeErr = p.w.Close()
		_ = p.j.Close()
		p.checkJournal()
		_ = p.db.Close()
		_ = p.reader.Close()
	})
	return p.closeErr
}

// checkJournal asserts the journal's side of the prefix property: every
// record above this phase's setup markers belongs to a Durable op this
// test enqueued (nothing else writes here), and every such op has its
// record — the acknowledgement every restart owes exactly-once to.
// Records at or below the setup markers are the baseline's (the previous
// process's untrimmed applied prefix).
func (p *prefixPhase) checkJournal() {
	p.t.Helper()
	recs := readJournalRecords(p.t, p.paths.journal)
	have := map[uint64]bool{}
	for _, rec := range recs {
		have[rec.Seq] = true
		if rec.Seq <= p.setupMax {
			continue
		}
		op, ok := p.ledger.bySeq(rec.Seq)
		if !ok {
			p.t.Errorf("journal record seq=%d belongs to no op this test enqueued", rec.Seq)
			continue
		}
		if !op.durable {
			p.t.Errorf("journal record seq=%d (%s) carries a Derived op; only Durable ops are journaled", rec.Seq, op.who)
		}
		if rec.Kind != prefixKind {
			p.t.Errorf("journal record seq=%d has kind %q, want %q", rec.Seq, rec.Kind, prefixKind)
		}
	}
	p.ledger.forEach(func(seq uint64, op prefixLedgerOp) {
		if op.durable && seq > p.setupMax && !have[seq] {
			p.t.Errorf("durable op seq=%d (%s) has no journal record", seq, op.who)
		}
	})
}

// checkInvariants asserts the plan's run-phase prefix properties over
// everything this test has enqueued so far:
//
//   - every row belongs to a claimed op and applied EXACTLY once;
//   - apply order (ord) is sorted by seq;
//   - a Durable op has a row exactly when its seq is at or below
//     durable_seq — nothing above the applied prefix is in the database,
//     nothing covered by it is missing;
//   - OnApplied fired in strictly increasing seq order (commit order is
//     seq order);
//   - batch_seq names a seq this test enqueued (every committed batch
//     here is ours).
func (p *prefixPhase) checkInvariants(label string) {
	p.t.Helper()
	rows, err := readPrefixRows(p.reader)
	if err != nil {
		p.t.Fatalf("%s: read rows: %v", label, err)
	}
	durable, batch, present, err := readPrefixMarkers(p.reader)
	if err != nil {
		p.t.Fatalf("%s: read markers: %v", label, err)
	}
	rowByID := map[uint64]prefixRow{}
	var lastSeq uint64
	for _, r := range rows {
		rowByID[r.id] = r
		op, ok := p.ledger.byIDLookup(r.id)
		if !ok {
			p.t.Errorf("%s: row id=%d belongs to no op this test enqueued", label, r.id)
			continue
		}
		// A row exists only in a committed batch: complete the op's
		// claim in the no-reuse universe (a Derived op's seq becomes
		// un-reissuable the moment it commits).
		p.ledger.claimCommitted(op)
		if r.applies != 1 {
			p.t.Errorf("%s: op id=%d (seq %d) applied %d times, want exactly 1", label, r.id, op.seq, r.applies)
		}
		if op.seq <= lastSeq {
			p.t.Errorf("%s: apply order is not sorted by seq: id=%d seq %d after seq %d", label, r.id, op.seq, lastSeq)
		}
		lastSeq = op.seq
	}
	if present {
		p.ledger.forEach(func(seq uint64, op prefixLedgerOp) {
			if !op.durable {
				return
			}
			_, hasRow := rowByID[op.id]
			want := seq <= durable
			if hasRow != want {
				state := "absent"
				if hasRow {
					state = "present"
				}
				p.t.Errorf("%s: durable op id=%d seq %d has a row %s; durable_seq=%d says row present=%v",
					label, op.id, seq, state, durable, want)
			}
		})
		if batch > p.setupMax && batch != p.syntheticBatch {
			if !p.ledger.isClaimed(batch) {
				p.t.Errorf("%s: batch_seq %d names a seq this test never committed", label, batch)
			}
		}
	}
	applied := p.appliedSeqs()
	for i := 1; i < len(applied); i++ {
		if applied[i] <= applied[i-1] {
			p.t.Errorf("%s: OnApplied order is not sorted by seq: %d after %d", label, applied[i], applied[i-1])
		}
	}
	// Ticket/row coherence: an op the writer reported applied has its
	// row; one it dropped does not (a halted op may have a row — the
	// committed-then-errored batch is exactly that case).
	for _, tk := range p.ticketSnapshot() {
		op, ok := p.ledger.bySeq(tk.Seq())
		if !ok {
			p.t.Errorf("%s: ticket seq %d is not in the ledger", label, tk.Seq())
			continue
		}
		switch tk.State() {
		case writeback.StateApplied:
			if _, ok := rowByID[op.id]; !ok {
				p.t.Errorf("%s: op seq %d reports applied but has no row", label, tk.Seq())
			}
		case writeback.StateDropped:
			if _, ok := rowByID[op.id]; ok {
				p.t.Errorf("%s: op seq %d reports dropped but has a row", label, tk.Seq())
			}
		}
	}
}

func (p *prefixPhase) ticketSnapshot() []writeback.Ticket {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]writeback.Ticket(nil), p.tickets...)
}

// ---- the restart ----

// assertPrefixRestart runs the REAL restart over the shared files and
// asserts the plan's post-restart column: store.Open replays every
// acknowledged Durable op exactly once (or refuses naming the missing
// marker, with both files untouched), the applied prefix is trimmed,
// and the first enqueue after the restart sits above every seq ever
// claimed.
func assertPrefixRestart(t *testing.T, paths *prefixPaths, ledger *prefixLedger, wantRefusal bool) {
	t.Helper()
	dbBefore := readFileOrNil(paths.dbPath)
	journalBefore := readFileOrNil(paths.journal)

	// The restart models a fresh process: replay's applies run with the
	// transient failure condition gone (payload.Fail is recorder state).
	prefixRec.setReplay(true)
	s, err := store.Open(paths.dbPath)
	prefixRec.setReplay(false)

	if wantRefusal {
		if err == nil {
			_ = s.Close()
			t.Fatal("store.Open succeeded; want the missing-marker refusal")
		}
		if !strings.Contains(err.Error(), "write-back marker") {
			t.Errorf("Open error = %q, want it to name the missing marker", err)
		}
		// The refusal changes nothing: both files byte-for-byte as the
		// fault left them, every acknowledged record still in the
		// journal — Open never assumes 0, which would re-apply records
		// that already applied but were not truncated yet.
		if got := readFileOrNil(paths.dbPath); !bytes.Equal(got, dbBefore) {
			t.Error("the database file changed across the refusing open")
		}
		if got := readFileOrNil(paths.journal); !bytes.Equal(got, journalBefore) {
			t.Error("the journal changed across the refusing open")
		}
		recs := readJournalRecords(t, paths.journal)
		have := map[uint64]bool{}
		for _, rec := range recs {
			have[rec.Seq] = true
		}
		// Every Durable op the refusal left UNAPPLIED must still have
		// its record (the evidence Open keeps); one that already has a
		// row was applied and trimmed by an earlier restart.
		raw, oerr := sql.Open("sqlite", paths.dsn)
		if oerr != nil {
			t.Fatalf("open reader after the refusal: %v", oerr)
		}
		rows, rerr := readPrefixRows(raw)
		_ = raw.Close()
		if rerr != nil {
			t.Fatalf("read rows after the refusal: %v", rerr)
		}
		rowIDs := map[uint64]bool{}
		for _, row := range rows {
			rowIDs[row.id] = true
		}
		ledger.forEach(func(seq uint64, op prefixLedgerOp) {
			if op.durable && !rowIDs[op.id] && !have[seq] {
				t.Errorf("refused open lost the journal record of unapplied durable op seq=%d (%s)", seq, op.who)
			}
		})
		return
	}
	if err != nil {
		t.Fatalf("store.Open after the fault: %v", err)
	}

	reader, err := sql.Open("sqlite", paths.dsn)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	defer func() { _ = reader.Close() }()

	rows, err := readPrefixRows(reader)
	if err != nil {
		t.Fatalf("read rows after restart: %v", err)
	}
	rowByID := make(map[uint64]prefixRow, len(rows))
	for _, r := range rows {
		rowByID[r.id] = r
	}
	// Every Durable op ever acknowledged is in EXACTLY once — replayed
	// or skipped by durable_seq, never twice.
	ledger.forEach(func(seq uint64, op prefixLedgerOp) {
		if !op.durable {
			return
		}
		row, ok := rowByID[op.id]
		if !ok {
			t.Errorf("durable op id=%d seq=%d is missing after replay", op.id, seq)
			return
		}
		if row.applies != 1 {
			t.Errorf("durable op id=%d seq=%d applied %d times after replay, want exactly 1", op.id, seq, row.applies)
		}
	})
	// Apply order across the restart: every row belongs to the ledger,
	// applied once, sorted by seq.
	var lastSeq uint64
	for _, r := range rows {
		op, ok := ledger.byIDLookup(r.id)
		if !ok {
			t.Errorf("row id=%d belongs to no op this test enqueued", r.id)
			continue
		}
		if r.applies != 1 {
			t.Errorf("op id=%d applied %d times after restart, want exactly 1", r.id, r.applies)
		}
		if op.seq <= lastSeq {
			t.Errorf("apply order after restart is not sorted by seq: id=%d seq %d after seq %d", r.id, op.seq, lastSeq)
		}
		lastSeq = op.seq
	}
	durable, batch, present, err := readPrefixMarkers(reader)
	if err != nil || !present {
		t.Fatalf("markers after a successful open: present=%v err=%v", present, err)
	}
	if durable < ledger.maxDurable() {
		t.Errorf("durable_seq=%d after restart, below the highest durable seq %d", durable, ledger.maxDurable())
	}
	if batch < durable {
		t.Errorf("batch_seq=%d below durable_seq=%d after restart", batch, durable)
	}

	// No seq reuse: the first enqueue after the restart sits strictly
	// above every seq ever claimed (its own seq is read back through
	// batch_seq, the last committed batch being the probe alone).
	paths.probes++
	probePath := fmt.Sprintf("/demos/prefix-probe-%d.dem", paths.probes)
	if _, err := s.CreateJob("import", probePath); err != nil {
		t.Fatalf("probe create: %v", err)
	}
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("probe fence: %v", err)
	}
	var after uint64
	if err := reader.QueryRow(`SELECT batch_seq FROM writeback_applied WHERE id = 1`).Scan(&after); err != nil {
		t.Fatalf("probe batch_seq: %v", err)
	}
	if after <= ledger.max() {
		t.Errorf("the first enqueue after the restart took seq %d, must be above every seq used before (max %d)", after, ledger.max())
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close after restart: %v", err)
	}
	// The applied prefix left the journal: no record of THIS test's
	// claimed ops survives at or below durable_seq. (A record whose
	// seq is not claimed belongs to the store's own Open-time repair —
	// created after the trim, and the store's business, pinned by its
	// own replay tests. It may even reissue a seq that was only ever
	// assigned to an uncommitted Derived op: outside the plan's
	// universe, like a torn-tail seq.)
	for _, rec := range readJournalRecords(t, paths.journal) {
		if op, ok := ledger.claimedOp(rec.Seq); ok && rec.Seq <= durable {
			t.Errorf("journal still holds applied record seq=%d (%s), durable_seq=%d", rec.Seq, op.who, durable)
		}
	}
}

// ---- the fault table (plan 3.10's COMMIT faults) ----

// faultRun is one armed COMMIT-fault scenario: the warmup batch, the
// blocker-gated faulted batch, and the state the fence left behind.
type faultRun struct {
	t           *testing.T
	paths       *prefixPaths
	ledger      *prefixLedger
	phase       *prefixPhase
	warmDurable uint64
	faultedIDs  []uint64
	probeID     uint64
	fenceErr    error
	// The markers as the fault left them, captured before the one-shot
	// probe batch (which moves batch_seq for the non-halt kinds).
	durableAfter uint64
	batchAfter   uint64
	presentAfter bool
	// The blocker's seq: the marker state the faulted batch started
	// from (the blocker is Derived, so it moved batch_seq but not
	// durable_seq — a rolled-back faulted batch must leave exactly
	// this).
	blockerSeq uint64
}

// newFaultRun runs the common choreography of every fault kind:
//
//  1. warmup: one Durable + one Derived batch, committed before the
//     fault is armed (the busyMarkerUnexpected precondition);
//  2. a blocker op in its own tenant blocks in apply, so the four
//     faulted ops enqueued behind it are admitted as ONE batch once it
//     releases — the consult (before BEGIN) then sees the armed env;
//  3. arm the fault (one-shot, with a nonce), release the blocker,
//     fence;
//  4. assert the consult fired, take the halt/no-halt path (a probe
//     batch while still armed proves the one-shot for the non-halt
//     kinds; an Enqueue refusal proves the halt for the others);
//  5. disarm — before any restart, so store.Open's repair batches never
//     see the fault.
func newFaultRun(t *testing.T, kind string, markerReadEnv, wantHalt bool) *faultRun {
	t.Helper()
	paths := newPrefixPaths(t)
	ledger := newPrefixLedger(t)
	p := openPrefixPhase(t, paths, ledger)

	// 1. warmup.
	warmD := ledger.nextOpID()
	p.enqueue(t, warmD, prefixDurableOp(warmD, 0))
	warmV := ledger.nextOpID()
	p.enqueue(t, warmV, prefixDerivedOp(warmV, 0, prefixTenant))
	if err := p.fence(); err != nil {
		t.Fatalf("warmup fence: %v", err)
	}
	// markers() returns (durable, batch, present).
	warmDurable, warmBatch, present := p.markers(t)
	if !present || warmBatch < 1 {
		t.Fatalf("warmup precondition: marker present=%v batch_seq=%d, want a committed batch at seq >= 1", present, warmBatch)
	}

	// 2. the blocker gates the faulted batch's admission.
	blockerID := ledger.nextOpID()
	started, release := prefixRec.hold(blockerID)
	t.Cleanup(release)
	blockerTk := p.enqueue(t, blockerID, prefixDerivedOp(blockerID, 0, "prefix-blocker"))
	waitSignal(t, "the blocker's apply", started)

	var faultedIDs []uint64
	for i := 0; i < 4; i++ {
		id := ledger.nextOpID()
		var op writeback.Op
		if i%2 == 0 {
			op = prefixDurableOp(id, 0)
		} else {
			op = prefixDerivedOp(id, 0, prefixTenant)
		}
		p.enqueue(t, id, op)
		faultedIDs = append(faultedIDs, id)
	}

	// 3. arm, then release.
	t.Setenv(writeback.CommitFaultEnv, fmt.Sprintf("%s#%d", kind, time.Now().UnixNano()))
	if markerReadEnv {
		t.Setenv(writeback.MarkerReadFaultEnv, "1")
	}
	release()

	fenceErr := p.fence()
	fired := writeback.CommitFaultFired()
	markDurable, markBatch, markPresent := p.markers(t)

	// 4. the outcome path.
	r := &faultRun{t: t, paths: paths, ledger: ledger, phase: p,
		warmDurable: warmDurable, faultedIDs: faultedIDs, fenceErr: fenceErr,
		durableAfter: markDurable, batchAfter: markBatch, presentAfter: markPresent,
		blockerSeq: blockerTk.Seq()}
	if wantHalt {
		if !errors.Is(fenceErr, writeback.ErrHalted) {
			t.Errorf("fence = %v, want ErrHalted (%s halts the writer)", fenceErr, kind)
		}
		if _, err := p.w.Enqueue(prefixDerivedOp(ledger.nextOpID(), 0, prefixTenant)); !errors.Is(err, writeback.ErrHalted) {
			t.Errorf("enqueue after the halt = %v, want ErrHalted", err)
		}
	} else {
		if fenceErr != nil {
			t.Errorf("fence = %v, want nil (%s does not halt)", fenceErr, kind)
		}
		probeID := ledger.nextOpID()
		p.enqueue(t, probeID, prefixDerivedOp(probeID, 0, prefixTenant))
		r.probeID = probeID
		if err := p.fence(); err != nil {
			t.Errorf("probe fence: %v", err)
		}
	}
	if !fired {
		t.Errorf("the commit fault %q was never consulted", kind)
	}

	// 5. disarm before anything can restart the store.
	t.Setenv(writeback.CommitFaultEnv, "")
	t.Setenv(writeback.MarkerReadFaultEnv, "")
	return r
}

func waitSignal(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// faultedSeqs returns the faulted ops' seqs in enqueue order (seq
// order).
func (r *faultRun) faultedSeqs() []uint64 {
	out := make([]uint64, 0, len(r.faultedIDs))
	for _, id := range r.faultedIDs {
		out = append(out, r.ledger.op(id).seq)
	}
	return out
}

// faultedDurableMax is the highest seq among the faulted Durable ops —
// what a successful commit must have written to durable_seq.
func (r *faultRun) faultedDurableMax() uint64 {
	var max uint64
	for _, id := range r.faultedIDs {
		op := r.ledger.op(id)
		if op.durable && op.seq > max {
			max = op.seq
		}
	}
	return max
}

func (r *faultRun) faultedAllAttempted(times int) {
	r.t.Helper()
	for _, id := range r.faultedIDs {
		if n := prefixRec.attemptsFor(id); n != times {
			r.t.Errorf("op id=%d (seq %d) attempted %d times, want %d", id, r.ledger.op(id).seq, n, times)
		}
	}
}

// finishFaultRun closes the phase and asserts the restart column.
// wantCloseErr: a halted writer's Close reports the halt.
func finishFaultRun(t *testing.T, r *faultRun, wantRefusal, wantCloseErr bool) {
	t.Helper()
	r.phase.checkInvariants("after the fault")
	err := r.phase.shutdown()
	switch {
	case wantCloseErr && err == nil:
		t.Error("Close on the halted writer must report the halt")
	case !wantCloseErr && err != nil:
		t.Errorf("Close: %v", err)
	}
	assertPrefixRestart(t, r.paths, r.ledger, wantRefusal)
}

// hasSeq reports whether seq is in the list.
func hasSeq(list []uint64, seq uint64) bool {
	for _, s := range list {
		if s == seq {
			return true
		}
	}
	return false
}

// TestCommitFaultTable is plan 3.10's fault table, one subtest per
// kind, each asserting BOTH columns: the writer's behaviour and the
// state after restart. The extra last subtest pins the plan's note that
// the marker-read hook is separate from the commit hook: the same
// busyRolledBack commit faking halts instead of retrying when only the
// marker read fails.
func TestCommitFaultTable(t *testing.T) {
	t.Run("committedButErr", func(t *testing.T) {
		prefixRec.reset()
		// halt, retry nothing; the batch is in once, replay skips it.
		r := newFaultRun(t, "committedButErr", false, true)
		r.faultedAllAttempted(1) // no retry
		for _, tk := range r.phase.ticketSnapshot() {
			if hasSeq(r.faultedSeqs(), tk.Seq()) && tk.State() != writeback.StateHalted {
				t.Errorf("faulted op seq %d state = %s, want halted (never applied, never dropped)", tk.Seq(), tk.State())
			}
		}
		// COMMIT really ran: every faulted row is present with the
		// markers moved with it, even though the writer saw an error
		// and halted.
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if rows[id].applies != 1 {
				t.Errorf("faulted op id=%d has %d applies, want 1 (the committed batch is in once)", id, rows[id].applies)
			}
		}
		durable, batch, present := r.durableAfter, r.batchAfter, r.presentAfter
		if !present {
			t.Fatal("marker row missing; committedButErr commits the markers with the batch")
		}
		if want := r.faultedSeqs()[len(r.faultedIDs)-1]; batch != want {
			t.Errorf("batch_seq=%d, want the faulted batch's marker seq %d", batch, want)
		}
		if want := r.faultedDurableMax(); durable != want {
			t.Errorf("durable_seq=%d, want the faulted batch's highest durable seq %d", durable, want)
		}
		// The halt path fires no OnApplied for the batch.
		for _, seq := range r.faultedSeqs() {
			if hasSeq(r.phase.appliedSeqs(), seq) {
				t.Errorf("OnApplied fired for faulted seq %d; the halted batch reports nothing", seq)
			}
		}
		// Restart: the batch is in ONCE and replay skips its Durable
		// records (they are at or below durable_seq).
		finishFaultRun(t, r, false, true)
	})

	t.Run("rolledBackErr", func(t *testing.T) {
		prefixRec.reset()
		// halt, retry nothing; the batch is absent, replay applies each
		// Durable op once.
		r := newFaultRun(t, "rolledBackErr", false, true)
		r.faultedAllAttempted(1)
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; ROLLBACK left the batch absent", id)
			}
		}
		durable, batch, present := r.durableAfter, r.batchAfter, r.presentAfter
		if !present || batch != r.blockerSeq || durable != r.warmDurable {
			t.Errorf("markers (durable=%d batch=%d present=%v), want the pre-fault batch's (%d, %d): ROLLBACK moved nothing",
				durable, batch, present, r.warmDurable, r.blockerSeq)
		}
		finishFaultRun(t, r, false, true)
		// After the restart the Durable faulted ops are replayed once
		// each; the Derived ones are gone (never journaled).
	})

	t.Run("busyRolledBack", func(t *testing.T) {
		prefixRec.reset()
		// no restart needed: every op applied once, in seq order — the
		// writer read prevBatchSeq and retried the ops individually.
		r := newFaultRun(t, "busyRolledBack", false, false)
		r.faultedAllAttempted(2) // one retry each
		retry := prefixRec.retryOrder(r.faultedIDs)
		if len(retry) != len(r.faultedIDs) {
			t.Errorf("retry order %v covers %d of %d faulted ops", retry, len(retry), len(r.faultedIDs))
		}
		var lastSeq uint64
		for _, id := range retry {
			seq := r.ledger.op(id).seq
			if seq <= lastSeq {
				t.Errorf("retry order is not sorted by seq: id=%d seq %d after %d", id, seq, lastSeq)
			}
			lastSeq = seq
		}
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if rows[id].applies != 1 {
				t.Errorf("faulted op id=%d has %d applies, want exactly 1", id, rows[id].applies)
			}
		}
		for _, seq := range r.faultedSeqs() {
			if !hasSeq(r.phase.appliedSeqs(), seq) {
				t.Errorf("faulted seq %d never reported applied", seq)
			}
		}
		durable, batch, present := r.durableAfter, r.batchAfter, r.presentAfter
		if !present || batch != r.faultedSeqs()[len(r.faultedIDs)-1] || durable != r.faultedDurableMax() {
			t.Errorf("markers (durable=%d batch=%d present=%v), want the faulted batch's (%d, %d)",
				durable, batch, present, r.faultedDurableMax(), r.faultedSeqs()[len(r.faultedIDs)-1])
		}
		// The one-shot probe applied while the env was still armed.
		if rows[r.probeID].applies != 1 {
			t.Errorf("probe op has %d applies; a re-fired fault would have interrupted it", rows[r.probeID].applies)
		}
		finishFaultRun(t, r, false, false)
	})

	t.Run("busyButCommitted", func(t *testing.T) {
		prefixRec.reset()
		// no restart needed: every op applied once, no retry — the
		// writer read this batch's marker and marked it applied.
		r := newFaultRun(t, "busyButCommitted", false, false)
		r.faultedAllAttempted(1) // no retry
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if rows[id].applies != 1 {
				t.Errorf("faulted op id=%d has %d applies, want exactly 1", id, rows[id].applies)
			}
		}
		for _, seq := range r.faultedSeqs() {
			if !hasSeq(r.phase.appliedSeqs(), seq) {
				t.Errorf("faulted seq %d never reported applied", seq)
			}
		}
		durable, batch, present := r.durableAfter, r.batchAfter, r.presentAfter
		if !present || batch != r.faultedSeqs()[len(r.faultedIDs)-1] || durable != r.faultedDurableMax() {
			t.Errorf("markers (durable=%d batch=%d present=%v), want the faulted batch's (%d, %d)",
				durable, batch, present, r.faultedDurableMax(), r.faultedSeqs()[len(r.faultedIDs)-1])
		}
		if rows[r.probeID].applies != 1 {
			t.Errorf("probe op has %d applies, want 1", rows[r.probeID].applies)
		}
		finishFaultRun(t, r, false, false)
	})

	t.Run("busyMarkerReadFails", func(t *testing.T) {
		prefixRec.reset()
		// halts and retries NO op — asserted from the apply log (every
		// op attempted once) and the ops' states: all still pending
		// (halted: never applied, never dropped) — then replay applies
		// each Durable op once.
		r := newFaultRun(t, "busyMarkerReadFails", false, true)
		r.faultedAllAttempted(1)
		for _, tk := range r.phase.ticketSnapshot() {
			if !hasSeq(r.faultedSeqs(), tk.Seq()) {
				continue
			}
			switch tk.State() {
			case writeback.StateApplied, writeback.StateDropped:
				t.Errorf("faulted op seq %d resolved as %s; the unknown outcome must leave it pending", tk.Seq(), tk.State())
			case writeback.StateHalted:
				// the writer's word for "still pending, never resolved"
			default:
				t.Errorf("faulted op seq %d state = %s, want halted", tk.Seq(), tk.State())
			}
		}
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; the rolled-back batch must be absent", id)
			}
		}
		durable, batch, present := r.durableAfter, r.batchAfter, r.presentAfter
		if !present || batch != r.blockerSeq || durable != r.warmDurable {
			t.Errorf("markers (durable=%d batch=%d present=%v), want the pre-fault batch's (%d, %d)",
				durable, batch, present, r.warmDurable, r.blockerSeq)
		}
		finishFaultRun(t, r, false, true)
	})

	t.Run("busyMarkerMissing", func(t *testing.T) {
		prefixRec.reset()
		// halts, retries nothing; Open refuses naming the missing
		// marker, journal intact — it never assumes 0.
		r := newFaultRun(t, "busyMarkerMissing", false, true)
		r.faultedAllAttempted(1)
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; the rolled-back batch must be absent", id)
			}
		}
		if _, _, present := r.phase.markers(t); present {
			t.Fatal("the fault did not delete the marker row; Open would not refuse")
		}
		finishFaultRun(t, r, true, true)
	})

	t.Run("busyMarkerUnexpected", func(t *testing.T) {
		prefixRec.reset()
		// halts, retries nothing; the marker sits at prevBatchSeq-1
		// (the warmup asserted prev >= 1), and the restart replays each
		// Durable op once — the value is below every un-applied record,
		// so it never trips the durable<seq<=batch refusal.
		r := newFaultRun(t, "busyMarkerUnexpected", false, true)
		r.faultedAllAttempted(1)
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; the rolled-back batch must be absent", id)
			}
		}
		durable, batch, present := r.phase.markers(t)
		if !present {
			t.Fatal("marker row missing; busyMarkerUnexpected only moves it")
		}
		// prevBatchSeq is the last COMMITTED batch's marker — the
		// blocker's (the warmup's batch was superseded by it), and the
		// fault moves it one below that.
		if want := r.blockerSeq - 1; batch != want {
			t.Errorf("batch_seq=%d, want prevBatchSeq-1 = %d", batch, want)
		}
		if durable != r.warmDurable {
			t.Errorf("durable_seq=%d, want the pre-fault %d (ROLLBACK moved nothing)", durable, r.warmDurable)
		}
		finishFaultRun(t, r, false, true)
	})

	t.Run("markerUpdateZeroRows", func(t *testing.T) {
		prefixRec.reset()
		// rolls the batch back and halts with no synthetic commit
		// error — the batch's own marker UPDATE affected 0 rows; then
		// Open refuses (marker missing), journal intact.
		r := newFaultRun(t, "markerUpdateZeroRows", false, true)
		r.faultedAllAttempted(1)
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; the batch rolled back with its marker", id)
			}
		}
		if _, _, present := r.phase.markers(t); present {
			t.Fatal("the precondition did not delete the marker row; the marker UPDATE affected a row")
		}
		finishFaultRun(t, r, true, true)
	})

	t.Run("markerReadFaultSeparateFromCommitFault", func(t *testing.T) {
		prefixRec.reset()
		// The plan's note: the marker-read hook is separate from the
		// commit hook, so a BUSY outcome is testable independently of
		// how the commit was faked. Here the commit fakes the
		// busyRolledBack rollback (which would retry) but only the
		// marker READ fails — the writer must halt having retried
		// nothing, and the restart replays each Durable op once.
		r := newFaultRun(t, "busyRolledBack", true, true)
		r.faultedAllAttempted(1) // halt, not retry
		rows := r.phase.rowsByID(t)
		for _, id := range r.faultedIDs {
			if _, ok := rows[id]; ok {
				t.Errorf("faulted op id=%d has a row; the rolled-back batch must be absent", id)
			}
		}
		finishFaultRun(t, r, false, true)
	})
}

// ---- the random property ----

// The fault kinds, split by their plan row's expected writer behaviour
// and post-restart state. Refusal kinds terminate a run: after their
// refusal there is no store to continue in.
var (
	prefixHaltKinds = map[string]bool{
		"committedButErr":      true,
		"rolledBackErr":        true,
		"busyMarkerReadFails":  true,
		"busyMarkerMissing":    true,
		"busyMarkerUnexpected": true,
		"markerUpdateZeroRows": true,
		"busyRolledBack":       false,
		"busyButCommitted":     false,
	}
	prefixRefusalKinds = map[string]bool{
		"busyMarkerMissing":    true,
		"markerUpdateZeroRows": true,
	}
	prefixNormalFaults = []string{
		"committedButErr", "rolledBackErr", "busyRolledBack", "busyButCommitted",
		"busyMarkerReadFails", "busyMarkerUnexpected",
	}
	prefixRefusalFaults = []string{"busyMarkerMissing", "markerUpdateZeroRows"}
)

type prefixRandOp struct {
	durable bool
	fail    int
}

type prefixRandRound struct {
	ops   []prefixRandOp
	fault string
}

type prefixRandPhase struct {
	rounds []prefixRandRound
}

type prefixRandPlan struct {
	phases []prefixRandPhase
}

// generatePrefixPlan builds the whole run up front from the seed, so the
// logged seed + digest pin exactly what was attempted:
//
//   - three phases (three process lifetimes with a restart between
//     them), three rounds each;
//   - every early phase exercises a fault in its middle round; the last
//     phase may also pick a refusal kind, which terminates the run;
//   - armed rounds carry no apply failures, so their halt/no-halt
//     outcome is exactly the kind's plan row (a retry failure would be
//     a second, independent halt cause);
//   - unarmed rounds inject failures at savepoint and at retry:
//     fail=1 fails once and is retried into success, fail=2 fails both
//     attempts (Derived drops, Durable halts).
func generatePrefixPlan(rng *rand.Rand) prefixRandPlan {
	var plan prefixRandPlan
	for pi := 0; pi < 3; pi++ {
		var phase prefixRandPhase
		for ri := 0; ri < 3; ri++ {
			n := 4 + rng.Intn(9)
			fault := ""
			switch {
			case ri == 1 && pi < 2:
				fault = prefixNormalFaults[rng.Intn(len(prefixNormalFaults))]
			case rng.Intn(3) == 0 && rng.Intn(2) == 0:
				if pi == 2 {
					fault = prefixRefusalFaults[rng.Intn(len(prefixRefusalFaults))]
				} else {
					fault = prefixNormalFaults[rng.Intn(len(prefixNormalFaults))]
				}
			}
			round := prefixRandRound{fault: fault}
			for i := 0; i < n; i++ {
				op := prefixRandOp{durable: rng.Intn(2) == 0}
				if fault == "" {
					switch r := rng.Intn(10); {
					case r < 7:
						op.fail = 0
					case r < 9:
						op.fail = 1
					default:
						op.fail = 2
					}
				}
				round.ops = append(round.ops, op)
			}
			phase.rounds = append(phase.rounds, round)
		}
		plan.phases = append(plan.phases, phase)
	}
	return plan
}

// digest is the seed's fingerprint over the generated plan: the same
// seed must print the same digest, which is how a rerun proves it
// reproduced the run.
func (p prefixRandPlan) digest() string {
	var sb strings.Builder
	for _, phase := range p.phases {
		for _, round := range phase.rounds {
			fmt.Fprintf(&sb, "[%s", round.fault)
			for _, op := range round.ops {
				fmt.Fprintf(&sb, ",%d/%d", map[bool]int{true: 1, false: 0}[op.durable], op.fail)
			}
			sb.WriteString("]")
		}
		sb.WriteString(";")
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:8])
}

// TestJournalPrefixRandomSequences is the property test: random op
// sequences with savepoint/retry failures and COMMIT faults armed
// between fences, each phase closed and restarted through the real
// store.Open, asserting the prefix invariants after every round and
// every restart.
//
// Determinism: seed = SPECTRA_TEST_PREFIX_SEED or the wall clock, logged
// with the plan digest at the start of every run — rerun with the logged
// seed to reproduce the plan.
func TestJournalPrefixRandomSequences(t *testing.T) {
	base := time.Now().UnixNano()
	if v := os.Getenv("SPECTRA_TEST_PREFIX_SEED"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			t.Fatalf("SPECTRA_TEST_PREFIX_SEED=%q: %v", v, err)
		}
		base = n
	}
	for i := 0; i < 2; i++ {
		seed := base + int64(i)
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			runPrefixProperty(t, seed)
		})
	}
}

// TestJournalPrefixRegressionSeeds pins seeds that once failed, so they
// run on every `go test` without SPECTRA_TEST_PREFIX_SEED.
//
//   - 1797969482243058486: a busyMarkerUnexpected fault in round 1 leaves
//     batch_seq at 13, the seq of a Derived op dropped in round 0 (never
//     committed). The writer halts correctly; the check had required every
//     batch_seq to name a committed seq.
func TestJournalPrefixRegressionSeeds(t *testing.T) {
	for _, seed := range []int64{1797969482243058486} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			runPrefixProperty(t, seed)
		})
	}
}

func runPrefixProperty(t *testing.T, seed int64) {
	prefixRec.reset()
	rng := rand.New(rand.NewSource(seed)) //nolint:gosec // determinism, not security
	plan := generatePrefixPlan(rng)
	t.Logf("prefix property: seed=%d (rerun with SPECTRA_TEST_PREFIX_SEED=%d), plan digest=%s",
		seed, seed, plan.digest())

	paths := newPrefixPaths(t)
	ledger := newPrefixLedger(t)

	for pi, phasePlan := range plan.phases {
		p := openPrefixPhase(t, paths, ledger)
		halted := false
		wantRefusal := false
		for _, round := range phasePlan.rounds {
			_, batchBefore, _ := p.markers(t)
			if round.fault != "" {
				t.Setenv(writeback.CommitFaultEnv, fmt.Sprintf("%s#%d", round.fault, time.Now().UnixNano()))
			}
			for _, op := range round.ops {
				id := ledger.nextOpID()
				var built writeback.Op
				if op.durable {
					built = prefixDurableOp(id, op.fail)
				} else {
					built = prefixDerivedOp(id, op.fail, prefixTenant)
				}
				if _, ok := p.tryEnqueue(t, id, built); !ok {
					halted = true // the writer stopped mid-round; the rest were never acknowledged
					break
				}
			}
			ferr := p.fence()
			if round.fault != "" {
				fired := writeback.CommitFaultFired()
				t.Setenv(writeback.CommitFaultEnv, "")
				if !fired {
					t.Errorf("phase %d round fault %q was never consulted", pi, round.fault)
				}
				wantHalt := prefixHaltKinds[round.fault]
				if wantHalt != errors.Is(ferr, writeback.ErrHalted) {
					t.Errorf("phase %d fault %q: fence = %v, want halt=%v", pi, round.fault, ferr, wantHalt)
				}
				if errors.Is(ferr, writeback.ErrHalted) && prefixRefusalKinds[round.fault] {
					wantRefusal = true
				}
			}
			if round.fault == "busyMarkerUnexpected" && errors.Is(ferr, writeback.ErrHalted) {
				// The fault's side effect writes prevBatchSeq-1, where
				// prevBatchSeq is the batch_seq the round started from
				// (the last committed batch). That value may name a seq
				// no batch committed: a Derived op dropped before its
				// batch leaves a seq that is assigned but never claimed,
				// and it can be the one just below the committed marker.
				// The writer's correct response is to halt and leave the
				// marker exactly there, so the check allows that one value
				// and pins it exactly.
				want := uint64(0)
				if batchBefore > 0 {
					want = batchBefore - 1
				}
				_, got, _ := p.markers(t)
				if got != want {
					t.Errorf("phase %d round fault=%q: batch_seq=%d, want prevBatchSeq-1 = %d", pi, round.fault, got, want)
				}
				p.syntheticBatch = want
			}
			p.checkInvariants(fmt.Sprintf("phase %d round fault=%q", pi, round.fault))
			if errors.Is(ferr, writeback.ErrHalted) {
				halted = true
				break
			}
		}
		p.checkInvariants(fmt.Sprintf("phase %d end", pi))
		// After a halt nothing behind the failed op applies: the
		// applied log is frozen across the shutdown.
		appliedAtHalt := len(p.appliedSeqs())
		closeErr := p.shutdown()
		switch {
		case halted && closeErr == nil:
			t.Errorf("phase %d: Close after a halt must report it", pi)
		case !halted && closeErr != nil:
			t.Errorf("phase %d: Close: %v", pi, closeErr)
		}
		if n := len(p.appliedSeqs()); halted && n != appliedAtHalt {
			t.Errorf("phase %d: %d OnApplied callbacks after the halt, want none", pi, n-appliedAtHalt)
		}
		assertPrefixRestart(t, paths, ledger, wantRefusal)
		if wantRefusal {
			return // the refusal kinds terminate the run: no store to continue in
		}
	}
}
