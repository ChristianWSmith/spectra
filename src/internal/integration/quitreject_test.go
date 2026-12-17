package integration_test

// TestQuitRejectsNothing is the plan §7 step 4.5 integration: a storm of
// concurrent Durable producers plus a metric read storm is running when
// the quit is requested, and the shutdown must lose nothing — the seal
// refuses no admission (Stats.RejectedClosing stays 0, because the gate
// stops every producer before it seals) and every Durable write the store
// acknowledged reaches the database before the process would have
// exited.
//
// Design choice — the storm's intent, not a literal demo parse. The plan
// reads "start an import and a metric read storm"; this test takes the
// import's ADMISSION SHAPE (the pipeline's own store writes: a match row
// keyed by the demo's sha256 and the queued import job it claims, beside
// a plugin-registry install) rather than parsing golden/de_cache.dem.zst,
// because the property under test lives in the admission/quit-gate
// contract every Durable tenant crosses through admit
// (internal/store/admit.go): a literal parse costs 35–95 s per run, and
// where a mid-parse quit lands decides which of the importer's writes
// were ever acknowledged — a result the test could neither pin nor
// reproduce. The metric read half IS literal: QueryMetric statements run
// concurrently with the quit.
//
// The quit itself: quitGate lives in package main (src/quitgate.go) and
// its ordering is pinned by src/quitgate_test.go; the integration
// boundary can only reach the durableDrainer surface it drives
// (internal/store/drain.go), so requestQuit mirrors that gate's two
// paths — stop every producer (waiting out its in-flight admissions),
// seal, flush, re-issue the quit.
//
// Two properties are held by construction, not sampled:
//
//   - The store runs in Manual writeback mode (storetest.ManualWriteback),
//     so an acknowledged op applies only when a read fences on it — which
//     is plan §7 step 8.1's world, where no production code waits on its
//     own commit. Every tenant here is a NO-WAIT write (the call returns
//     at the journal acknowledgement) and the readers read only tables the
//     storm does not write, so the last op the storm acknowledged is
//     still queued when the seal runs: the flush has acknowledged-but-
//     unapplied work to move, and pendingAtSeal pins that it did.
//   - The gate's stop runs before the seal, so no admission can meet it:
//     RejectedClosing stays 0 while producers are churning up to the
//     moment the stop lands.
//
// Heavy: a storm, a flush and a store reopen with a row-by-row
// verification, so it skips under -short.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

const (
	// stormProducers is two producers per Durable tenant; stormReaders
	// the concurrent metric readers.
	stormProducers = 6
	stormReaders   = 4
	// stormRampAcks / stormRampReads are the load the storm must have
	// reached before the quit is requested — the quit happens UNDER the
	// storm, never after it has run out of work.
	stormRampAcks  = 300
	stormRampReads = 50
	// stormMaxPerWorker bounds a producer that never gets stopped, so a
	// broken gate costs rows, not an endless loop.
	stormMaxPerWorker = 1000

	// The test's own deadlines: every wait below fails the test instead
	// of hanging the suite (a hung producer or reader is bounded by
	// these, and the producers additionally give up on their own after
	// stormProducerLimit).
	stormRampWait      = 60 * time.Second
	quitWait           = 90 * time.Second
	readerStopWait     = 30 * time.Second
	producerStopWait   = 30 * time.Second
	stormProducerLimit = 120 * time.Second
)

// ackedOp is one Durable admission the store acknowledged (the journal
// record fsynced — plan §7 step 8.1's acknowledgement point, after which
// the call's return says nothing about the apply): its tenant, the key
// the verification looks the effect up by, and the row id the allocator
// handed out at enqueue (0 where the write returns none).
type ackedOp struct {
	kind string // "match" | "job" | "plugin"
	key  string // the match's sha256, the job's path, the plugin's id
	id   int64
}

// quitStorm is the load, and its quiesce is the gate's producer stop.
// A producer that is between begin and end is an admission in flight;
// stopped is set under the same mutex, so once quiesce has returned no
// admission can start or still be running — which is exactly what makes
// the seal that follows refuse nothing.
type quitStorm struct {
	st       *store.Store
	deadline time.Time

	mu       sync.Mutex
	stopped  bool
	inflight int
	quiesced bool
	acked    []ackedOp
	refusals int
	errs     []error
	// pendingAtSeal samples DurablePending at the end of the first
	// quiesce — the acknowledged-but-unapplied work the flush that
	// follows has to move.
	pendingAtSeal int

	reads atomic.Int64
}

// begin admits one producer into its next admission. It reports false
// once the stop has run or the producer's own deadline passed, so a
// stop can never wait on an admission that has not started yet and a
// broken gate cannot loop forever.
func (s *quitStorm) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || time.Now().After(s.deadline) {
		return false
	}
	s.inflight++
	return true
}

func (s *quitStorm) end() {
	s.mu.Lock()
	s.inflight--
	s.mu.Unlock()
}

// quiesce is the gate's producer stop: it refuses further admissions
// and waits out the ones in flight. Bounded — a producer wedged inside
// an admission is reported as an error rather than hanging the drain.
func (s *quitStorm) quiesce() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	limit := time.Now().Add(producerStopWait)
	for {
		s.mu.Lock()
		n, done := s.inflight, s.quiesced
		s.mu.Unlock()
		if done {
			return
		}
		if n == 0 {
			s.settle()
			return
		}
		if time.Now().After(limit) {
			s.recordErr(fmt.Errorf("a producer never left its admission: %d still in flight", n))
			s.settle()
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// settle closes the stop: no admission can start or still be running
// any more, and the work the flush owes is sampled once, for the log
// and the assertion.
func (s *quitStorm) settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quiesced {
		return
	}
	s.quiesced = true
	s.pendingAtSeal = s.st.DurablePending()
}

// active is the gate's busy predicate: producers still churning, so the
// fast path cannot decide at once and the drain takes over.
func (s *quitStorm) active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.quiesced
}

func (s *quitStorm) recordAck(op ackedOp) {
	s.mu.Lock()
	s.acked = append(s.acked, op)
	s.mu.Unlock()
}

func (s *quitStorm) recordRefusal() {
	s.mu.Lock()
	s.refusals++
	s.mu.Unlock()
}

func (s *quitStorm) recordErr(err error) {
	s.mu.Lock()
	s.errs = append(s.errs, err)
	s.mu.Unlock()
}

func (s *quitStorm) ackedOps() []ackedOp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ackedOp(nil), s.acked...)
}

func (s *quitStorm) ackCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.acked)
}

func (s *quitStorm) refusalCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refusals
}

func (s *quitStorm) sealedPending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingAtSeal
}

func (s *quitStorm) errorList() []error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]error(nil), s.errs...)
}

// matchSHA is the demo-content key of one synthetic match row: the shape
// CreateMatchRow's admission validates (a free sha256), unique per row.
func matchSHA(w, n int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("quit-reject-%d-%d", w, n)))
	return hex.EncodeToString(sum[:])
}

// runProducer admits Durable writes in a loop — one per tenant — until
// the stop quiesces it, its own deadline passes, or it meets an error.
// Every call that returns nil is acknowledged and recorded for the
// verification; nothing here waits for the apply.
func (s *quitStorm) runProducer(w int) {
	for n := 0; ; n++ {
		if !s.begin() {
			return
		}
		var (
			op   ackedOp
			err  error
			path = fmt.Sprintf("/storm/%d/%d.dem", w, n)
		)
		switch w % 3 {
		case 0: // the import's first write: a match row keyed by the demo's sha256
			sha := matchSHA(w, n)
			var id int64
			id, err = s.st.CreateMatchRow(path, sha, 4096)
			op = ackedOp{kind: "match", key: sha, id: id}
		case 1: // the import job that claims the path
			var id int64
			id, err = s.st.CreateJob("import", path)
			op = ackedOp{kind: "job", key: path, id: id}
		default: // a plugin install, the third no-wait registry write
			id := fmt.Sprintf("quit-reject-%d-%d", w, n)
			err = s.st.UpsertPlugin(store.PluginRow{ID: id, Name: "quit-reject", Version: "1", Path: path, Hash: id, Enabled: true})
			op = ackedOp{kind: "plugin", key: id}
		}
		s.end()
		switch {
		case err == nil:
			s.recordAck(op)
		case errors.Is(err, writeback.ErrClosing):
			// The seal refused an admission although the gate was to
			// stop every producer first — recorded, never swallowed.
			s.recordRefusal()
			return
		default:
			s.recordErr(fmt.Errorf("producer %d: %w", w, err))
			return
		}
		if n+1 >= stormMaxPerWorker {
			return
		}
	}
}

// runReader is the metric read storm: QueryMetric statements running
// concurrently with the quit. They read tables the producers never
// write — events, rounds and players — so a reader's fence can never
// settle the storm's queue out from under the seal (see the file doc),
// while still taking the read fence and the metric path's own handle
// beside the churning writer.
func (s *quitStorm) runReader(ctx context.Context, r int, stmts []string) {
	for n := 0; ; n++ {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.st.QueryMetric(ctx, stmts[(r+n)%len(stmts)], nil); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			s.recordErr(fmt.Errorf("metric read %d: %w", r, err))
			return
		}
		s.reads.Add(1)
	}
}

// quitHarness mirrors quitGate (src/quitgate.go), which package main
// owns: requestQuit is Request's decision (busy → drain, otherwise stop
// → TrySeal → count → open), drain is the slow path in the same order —
// stops, Seal, Drain, then the re-issued quit. The event sinks are left
// out: they are the frontend's, and src/quitgate_test.go pins them.
type quitHarness struct {
	st    *store.Store
	stops []func()
	busy  func() bool

	open     atomic.Bool
	draining atomic.Bool
	quitCh   chan struct{}
	quitOnce sync.Once

	mu       sync.Mutex
	drainErr error
}

func newQuitHarness(st *store.Store, stops []func(), busy func() bool) *quitHarness {
	return &quitHarness{st: st, stops: stops, busy: busy, quitCh: make(chan struct{})}
}

func (g *quitHarness) requestQuit() bool {
	if g.open.Load() {
		return true
	}
	if g.draining.Load() {
		return false
	}
	if g.busy != nil && g.busy() {
		g.startDrain()
		return false
	}
	for _, stop := range g.stops {
		stop()
	}
	if g.st.TrySeal() && g.st.DurablePending() == 0 {
		g.open.Store(true)
		return true
	}
	g.startDrain()
	return false
}

func (g *quitHarness) startDrain() {
	if g.draining.CompareAndSwap(false, true) {
		go g.drain()
	}
}

func (g *quitHarness) drain() {
	for _, stop := range g.stops {
		stop()
	}
	g.st.Seal()
	if err := g.st.Drain(context.Background()); err != nil {
		g.mu.Lock()
		g.drainErr = err
		g.mu.Unlock()
		return
	}
	g.open.Store(true)
	g.quitOnce.Do(func() { close(g.quitCh) })
}

func (g *quitHarness) flushError() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.drainErr
}

// TestQuitRejectsNothing: quit under a live storm. Nothing acknowledged
// before the seal may be refused (RejectedClosing 0), the flush must
// move the work still queued at the seal, and every acknowledged Durable
// op must be in the database — proved by closing the store and reading
// each row back from a freshly opened one, since after plan §7 step 8.1
// no production code waits on its own commit.
func TestQuitRejectsNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("heavy: a Durable-producer and metric-read storm, a quit and flush, then a store reopen with a row-by-row verification")
	}
	// Manual writeback holds every acknowledged op until a read fences on
	// it or the shutdown flush applies it — the world plan §7 step 8.1
	// describes, where nothing waits on its own commit, and the reason
	// the flush below has acknowledged-but-unapplied work to move.
	storetest.ManualWriteback(t)

	path := filepath.Join(t.TempDir(), "quit-reject.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	storm := &quitStorm{st: st, deadline: time.Now().Add(stormProducerLimit)}

	// The storm: producers admitting Durable writes and readers running
	// metric statements, both live before the quit is requested.
	var producers sync.WaitGroup
	for w := 0; w < stormProducers; w++ {
		producers.Add(1)
		go func(w int) {
			defer producers.Done()
			storm.runProducer(w)
		}(w)
	}
	readCtx, stopReads := context.WithCancel(context.Background())
	t.Cleanup(stopReads)
	stmts := []string{
		"SELECT count(*) FROM events",
		"SELECT count(*) FROM rounds",
		"SELECT count(*) FROM players",
	}
	var readers sync.WaitGroup
	for r := 0; r < stormReaders; r++ {
		readers.Add(1)
		go func(r int) {
			defer readers.Done()
			storm.runReader(readCtx, r, stmts)
		}(r)
	}

	// Load first: the quit must land while the storm is churning, not
	// after it ran dry.
	rampStart := time.Now()
	rampEnd := rampStart.Add(stormRampWait)
	for storm.ackCount() < stormRampAcks || storm.reads.Load() < stormRampReads {
		if time.Now().After(rampEnd) {
			t.Fatalf("the storm never reached load: %d acknowledged writes, %d metric reads",
				storm.ackCount(), storm.reads.Load())
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Logf("ramp: %d acknowledged writes, %d metric reads in %v",
		storm.ackCount(), storm.reads.Load(), time.Since(rampStart).Round(time.Millisecond))

	// Request the quit under load. The busy producer sends the request
	// down the drain path; a request that cannot be decided at once
	// must not block on the drain.
	stops := []func(){storm.quiesce}
	gate := newQuitHarness(st, stops, storm.active)
	start := time.Now()
	opened := gate.requestQuit()
	reqDur := time.Since(start)
	if reqDur > 5*time.Second {
		t.Fatalf("requesting the quit blocked %v — it must not wait on the drain", reqDur)
	}
	if !opened {
		select {
		case <-gate.quitCh:
		case <-time.After(quitWait):
			t.Fatal("the quit never came back after the drain")
		}
	}
	t.Logf("quit: request %v, flush and re-issue %v", reqDur.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
	if err := gate.flushError(); err != nil {
		t.Fatalf("the shutdown flush failed: %v", err)
	}
	if !gate.open.Load() {
		t.Fatal("the gate is not open although the quit was issued")
	}

	// The producers were stopped by the gate; the readers are ours.
	stopReads()
	waitGroup(t, "the metric readers", &readers, readerStopWait)
	waitGroup(t, "the producers", &producers, producerStopWait)

	// 1. Nothing was refused: the gate stopped every producer before it
	// sealed, so no admission could meet the seal.
	stats := storetest.WriterStats(st)
	if stats.RejectedClosing != 0 {
		t.Errorf("RejectedClosing = %d, want 0: the seal refused an admission although every producer was stopped first",
			stats.RejectedClosing)
	}
	if n := storm.refusalCount(); n != 0 {
		t.Errorf("%d producer admissions met the seal with ErrClosing, want 0", n)
	}
	// 2. The flush moved acknowledged-but-unapplied work and threw
	// nothing away: Manual mode held the last write of every lane at the
	// seal, and nothing after it could settle the queue.
	if pending := storm.sealedPending(); pending < 1 {
		t.Errorf("the storm had %d acknowledged writes still queued when the seal ran, want at least 1 — the flush had nothing to move", pending)
	}
	if stats.Pending != 0 {
		t.Errorf("Pending = %d after the flush, want 0", stats.Pending)
	}
	if stats.Dropped != 0 {
		t.Errorf("Dropped = %d, want 0: the shutdown flush must discard no Durable write", stats.Dropped)
	}
	if got, want := stats.Applied, int64(storm.ackCount()); got < want {
		t.Errorf("Applied = %d, fewer than the %d acknowledged Durable writes", got, want)
	}
	if errs := storm.errorList(); len(errs) > 0 {
		t.Errorf("the storm reported %d error(s), first: %v", len(errs), errs[0])
	}
	t.Logf("storm: %d acknowledged Durable writes, %d metric reads, %d still queued when the seal ran (applied=%d dropped=%d)",
		storm.ackCount(), storm.reads.Load(), storm.sealedPending(), stats.Applied, stats.Dropped)

	// The seal is real: an admission after the quit is refused with the
	// writer's closing error. Read the counters above first — this
	// refusal is the one RejectedClosing would count.
	if _, err := st.CreateMatchRow("/storm/post-seal.dem", matchSHA(-1, 0), 0); !errors.Is(err, writeback.ErrClosing) {
		t.Errorf("an admission after the quit returned %v, want the writer's closing refusal", err)
	}

	// 3. Every acknowledged Durable op is actually applied. "The call
	// returned" is not evidence (plan §7 step 8.1): close the store and
	// read each row back from a freshly opened one, where only a
	// committed row can answer.
	closeStart := time.Now()
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	t.Logf("close and reopen: %v", time.Since(closeStart).Round(time.Millisecond))

	acked := storm.ackedOps()
	missing, first := 0, error(nil)
	for _, op := range acked {
		if err := verifyAcked(reopened, op); err != nil {
			missing++
			if first == nil {
				first = fmt.Errorf("%s %q (id %d): %w", op.kind, op.key, op.id, err)
			}
		}
	}
	if missing > 0 {
		t.Fatalf("%d of %d acknowledged Durable writes are not in the reopened database; first: %v",
			missing, len(acked), first)
	}
	if len(acked) < stormRampAcks {
		t.Fatalf("only %d writes were acknowledged, want at least %d", len(acked), stormRampAcks)
	}
	t.Logf("verified %d acknowledged Durable writes in the reopened database", len(acked))
}

// verifyAcked reads one acknowledged write back from the reopened store.
// The jobs read goes through RunReadOnly because the reopen's restart
// repair rewrites a queued job's status — the row's existence and id are
// the fact the write committed, the status is the repair's.
func verifyAcked(st *store.Store, op ackedOp) error {
	switch op.kind {
	case "match":
		id, ok, err := st.GetMatchBySHA(op.key)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("no match row with that sha256")
		}
		if id != op.id {
			return fmt.Errorf("match id %d, acknowledged %d", id, op.id)
		}
		return nil
	case "job":
		res, err := st.RunReadOnly("SELECT id FROM jobs WHERE path = ?", []any{op.key}, 1, 10000)
		if err != nil {
			return err
		}
		if len(res.Rows) != 1 {
			return fmt.Errorf("%d job rows, want 1", len(res.Rows))
		}
		if id, ok := res.Rows[0][0].(int64); !ok || id != op.id {
			return fmt.Errorf("job id %v, acknowledged %d", res.Rows[0][0], op.id)
		}
		return nil
	case "plugin":
		row, err := st.GetPluginRow(op.key)
		if err != nil {
			return err
		}
		if row.Name != "quit-reject" {
			return fmt.Errorf("plugin name %q, want %q", row.Name, "quit-reject")
		}
		return nil
	default:
		return fmt.Errorf("unknown tenant %q", op.kind)
	}
}

// waitGroup bounds a WaitGroup wait so a wedged goroutine fails the
// test instead of hanging the suite.
func waitGroup(t *testing.T, what string, wg *sync.WaitGroup, limit time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s never returned within %v", what, limit)
	}
}
