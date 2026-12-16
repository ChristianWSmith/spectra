package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/avatars"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The quit gate's tests drive it against a fake durableDrainer: every
// call the gate makes lands in one ordered log the tests compare, the
// drain can be held open mid-flight, and the two events plus the quit
// are observable as they happen.

// savedEvent is one emit the gate made: its name and payload.
type savedEvent struct {
	name    string
	payload any
}

// gateProbe is the fake drainer plus the event and quit sinks. Its zero
// value is not usable; newGateProbe seeds the answers a test does not
// override.
type gateProbe struct {
	mu  sync.Mutex
	log []string

	// TrySeal's answer, its simulated cost and its call bookkeeping.
	trySeal      bool
	trySealDelay time.Duration
	trySealCalls int
	trySealDur   time.Duration

	// DurablePending's answer.
	pending int

	// Drain's behavior: the error it returns, and optional channels to
	// observe its entry (drainStarted, closed once) and to hold it open
	// (drainRelease, waited on while non-nil).
	drainErr     error
	drainCalls   int
	drainStarted chan struct{}
	drainRelease chan struct{}

	events chan savedEvent // every emitted event, in order
	quitCh chan struct{}   // one token per quit() call
	quitN  int
}

func newGateProbe() *gateProbe {
	return &gateProbe{
		trySeal: true,
		events:  make(chan savedEvent, 16),
		quitCh:  make(chan struct{}, 8),
	}
}

func (p *gateProbe) record(entry string) {
	p.mu.Lock()
	p.log = append(p.log, entry)
	p.mu.Unlock()
}

func (p *gateProbe) snapshot() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.log...)
}

func (p *gateProbe) DurablePending() int {
	p.record("pending")
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pending
}

func (p *gateProbe) TrySeal() bool {
	start := time.Now()
	if p.trySealDelay > 0 {
		time.Sleep(p.trySealDelay)
	}
	p.mu.Lock()
	p.trySealCalls++
	p.trySealDur = time.Since(start)
	p.log = append(p.log, "tryseal")
	ok := p.trySeal
	p.mu.Unlock()
	return ok
}

func (p *gateProbe) Seal() { p.record("seal") }

func (p *gateProbe) Drain(context.Context) error {
	p.mu.Lock()
	p.drainCalls++
	call := p.drainCalls
	p.log = append(p.log, "drain")
	started, release, err := p.drainStarted, p.drainRelease, p.drainErr
	p.mu.Unlock()
	if call == 1 && started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	return err
}

func (p *gateProbe) emit(name string, payload any) {
	p.record("event:" + name)
	p.events <- savedEvent{name: name, payload: payload}
}

func (p *gateProbe) quit() {
	p.mu.Lock()
	p.log = append(p.log, "quit")
	p.quitN++
	p.mu.Unlock()
	p.quitCh <- struct{}{}
}

// newTestGate wires a gate to a probe with one stop per named index.
func newTestGate(p *gateProbe, stops ...func()) *quitGate {
	return &quitGate{
		st:        p,
		producers: stops,
		emit:      p.emit,
		quit:      p.quit,
	}
}

// stopFunc is a producer stop that only logs its name: running it any
// number of times, in any order relative to other runs of itself, is
// harmless — which is what the double-run assertion checks.
func stopFunc(p *gateProbe, i int) func() {
	return func() { p.record("stop" + strconv.Itoa(i)) }
}

func waitGateToken(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// waitGateEvent returns the first not-yet-consumed event with the given
// name, skipping others.
func waitGateEvent(t *testing.T, p *gateProbe, name string) savedEvent {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-p.events:
			if ev.name == name {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for event %s", name)
		}
	}
}

func indexOf(log []string, entry string) int {
	for i, s := range log {
		if s == entry {
			return i
		}
	}
	return -1
}

func countOf(log []string, entry string) int {
	n := 0
	for _, s := range log {
		if s == entry {
			n++
		}
	}
	return n
}

// Nothing pending: the fast path quits at once — stops, seal, count —
// with no popup, no drain and no quit() from the gate (returning true
// lets the framework continue quitting itself).
func TestQuitGateQuitsAtOnceWhenNothingIsPending(t *testing.T) {
	p := newGateProbe() // TrySeal succeeds, nothing durable pending
	g := newTestGate(p, stopFunc(p, 0))

	if !g.Request() {
		t.Fatal("Request = false with nothing pending, want true (quit at once)")
	}
	if !g.open.Load() {
		t.Fatal("gate not open after the fast path")
	}
	if g.draining.Load() {
		t.Fatal("the fast path started a drain")
	}
	log := p.snapshot()
	tryseal, pending := indexOf(log, "tryseal"), indexOf(log, "pending")
	if tryseal < 0 || pending < 0 {
		t.Fatalf("fast path incomplete: log %v, want tryseal and pending", log)
	}
	// The seal comes BEFORE the count, so nothing can be acknowledged
	// between the count and the exit.
	if tryseal > pending {
		t.Fatalf("the count (%d) ran before the seal (%d): an admission between them could be acknowledged", pending, tryseal)
	}
	if i := indexOf(log, "event:"+eventSaving); i >= 0 {
		t.Fatalf("the fast path announced a drain (%v)", log)
	}
	if p.quitN != 0 {
		t.Fatalf("quit() ran %d times on the fast path, want 0", p.quitN)
	}
	// The gate stays open: every later request reports true at once.
	before := len(log)
	if !g.Request() {
		t.Fatal("Request = false although the gate is open")
	}
	if after := len(p.snapshot()); after != before {
		t.Fatalf("a request on the open gate did work: log grew from %d to %d entries", before, after)
	}
}

// A pending Durable write cancels the quit: spectra:saving is emitted,
// the flush runs behind it, and the quit happens only after the drain.
func TestQuitGateCancelsQuitAndDrainsWhenDurableIsPending(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainStarted = make(chan struct{})
	p.drainRelease = make(chan struct{})
	g := newTestGate(p, stopFunc(p, 0))

	if g.Request() {
		t.Fatal("Request = true with a Durable write pending, want false (quit cancelled)")
	}
	if g.open.Load() {
		t.Fatal("the gate opened although the flush has not run")
	}
	waitGateEvent(t, p, eventSaving) // the popup is up
	if p.quitN != 0 {
		t.Fatalf("quit() ran %d times before the flush finished, want 0", p.quitN)
	}
	close(p.drainRelease)
	waitGateToken(t, p.quitCh, "the quit after the drain")
	if !g.open.Load() {
		t.Fatal("gate not open after a successful drain")
	}
	log := p.snapshot()
	if drain, quit := indexOf(log, "drain"), indexOf(log, "quit"); drain < 0 || quit < drain {
		t.Fatalf("quit (%d) did not follow the drain (%d): %v", quit, drain, log)
	}
	if p.drainCalls != 1 {
		t.Fatalf("Drain ran %d times, want 1", p.drainCalls)
	}
}

// A second Request while the drain runs is ignored: it neither opens
// the gate nor re-runs the producer stops nor starts a second drain.
func TestQuitGateIgnoresSecondRequestWhileDraining(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainStarted = make(chan struct{})
	p.drainRelease = make(chan struct{})
	g := newTestGate(p, stopFunc(p, 0))

	if g.Request() {
		t.Fatal("Request = true with a Durable write pending, want false")
	}
	waitGateToken(t, p.drainStarted, "the drain to start")
	// By now the fast path ran stop0 once and the drain ran it again.
	before := countOf(p.snapshot(), "stop0")
	if before != 2 {
		t.Fatalf("stop0 ran %d times before the second request, want 2 (fast path + drain)", before)
	}
	if g.Request() {
		t.Fatal("second Request = true while draining, want false")
	}
	if after := countOf(p.snapshot(), "stop0"); after != before {
		t.Fatalf("the second Request ran producer stops: stop0 count %d, want %d", after, before)
	}
	close(p.drainRelease)
	waitGateToken(t, p.quitCh, "the quit after the drain")
	if p.drainCalls != 1 {
		t.Fatalf("Drain ran %d times, want 1", p.drainCalls)
	}
	if !g.Request() {
		t.Fatal("Request = false after the drain opened the gate, want true")
	}
}

// A halted flush reports the user-domain message and keeps the gate shut;
// the escape hatch then opens it and quits. The writer's own halt error is
// developer detail: it must land in the log, never in the dialog payload
// (AGENTS.md — user-facing text speaks the user's domain).
func TestQuitGateReportsDrainErrorAndQuitsAnyway(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainErr = errors.New("journal write failed")
	g := newTestGate(p, stopFunc(p, 0))

	// Capture the gate's log line: the technical detail goes there.
	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	if g.Request() {
		t.Fatal("Request = true with a Durable write pending, want false")
	}
	ev := waitGateEvent(t, p, eventSavingError)
	msg, ok := ev.payload.(savingErrorEvent)
	if !ok || msg.Message != savingFailedMessage {
		t.Fatalf("saving-error payload = %#v, want the user-domain message %q", ev.payload, savingFailedMessage)
	}
	if strings.Contains(msg.Message, p.drainErr.Error()) {
		t.Fatalf("the dialog message leaks the technical halt error: %q", msg.Message)
	}
	if !strings.Contains(logBuf.String(), p.drainErr.Error()) {
		t.Fatalf("the halt error was not logged; log = %q", logBuf.String())
	}
	if p.quitN != 0 {
		t.Fatalf("quit() ran %d times although the flush failed, want 0", p.quitN)
	}
	if g.open.Load() {
		t.Fatal("the gate opened although the flush failed")
	}

	g.QuitAnyway()
	waitGateToken(t, p.quitCh, "the quit from QuitAnyway")
	if !g.open.Load() {
		t.Fatal("QuitAnyway did not open the gate")
	}
	if p.quitN != 1 {
		t.Fatalf("quit() ran %d times after QuitAnyway, want 1", p.quitN)
	}
	if !g.Request() {
		t.Fatal("Request = false although the gate is open")
	}
}

// Every producer stop runs before Drain, in the given order, and
// running each twice (the fast path's run and the drain's) is
// harmless. The whole sequence is deterministic, so the log is
// compared exactly.
func TestQuitGateRunsProducerStopsInOrderBeforeDrain(t *testing.T) {
	p := newGateProbe()
	p.pending = 1 // the fast path seals, finds work, and falls through
	g := newTestGate(p, stopFunc(p, 0), stopFunc(p, 1))

	if g.Request() {
		t.Fatal("Request = true with a Durable write pending, want false")
	}
	waitGateToken(t, p.quitCh, "the quit after the drain")

	want := []string{
		// the fast path: stops, then seal, then count
		"stop0", "stop1", "tryseal", "pending",
		// the drain: announce, stops in order, seal, flush, quit
		"event:" + eventSaving,
		"stop0", "stop1", "seal", "drain", "quit",
	}
	got := p.snapshot()
	if len(got) != len(want) {
		t.Fatalf("log = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("log[%d] = %q, want %q (full log %v)", i, got[i], want[i], got)
		}
	}
	if p.drainCalls != 1 {
		t.Fatalf("Drain ran %d times, want 1", p.drainCalls)
	}
}

// Request never blocks longer than its TrySeal: the stops are instant
// when idle and nothing else on either path waits — neither the flush
// (it runs in the drain goroutine) nor an in-flight admission
// (TrySeal fails instead of waiting for one).
func TestQuitGateRequestNeverOutlastsItsTrySeal(t *testing.T) {
	for _, pending := range []int{0, 1} {
		p := newGateProbe()
		p.pending = pending
		p.trySealDelay = 50 * time.Millisecond
		g := newTestGate(p, stopFunc(p, 0))

		start := time.Now()
		g.Request()
		dur := time.Since(start)

		p.mu.Lock()
		sealDur := p.trySealDur
		p.mu.Unlock()
		if sealDur < p.trySealDelay {
			t.Fatalf("pending=%d: TrySeal took %v, less than its own delay", pending, sealDur)
		}
		if dur < sealDur {
			t.Fatalf("pending=%d: Request returned in %v, before its TrySeal finished (%v)", pending, dur, sealDur)
		}
		if bound := sealDur + 500*time.Millisecond; dur > bound {
			t.Fatalf("pending=%d: Request took %v although its TrySeal took %v: the gate blocked beyond the seal", pending, dur, sealDur)
		}
	}
}

// While a producer is busy the fast path does not run at all: no stop,
// no TrySeal, no count — the drain goroutine takes over and Request
// returns at once.
func TestQuitGateSkipsFastPathWhileAProducerIsBusy(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainStarted = make(chan struct{})
	p.drainRelease = make(chan struct{})
	g := newTestGate(p, stopFunc(p, 0))
	g.busy = func() bool { return true }

	if g.Request() {
		t.Fatal("Request = true while a producer is busy, want false")
	}
	waitGateToken(t, p.drainStarted, "the drain to start")
	if n := p.trySealCalls; n != 0 {
		t.Fatalf("TrySeal ran %d times although a producer was busy: the fast path must not start", n)
	}
	// The only run of stop0 is the drain's, after spectra:saving.
	log := p.snapshot()
	if n := countOf(log, "stop0"); n != 1 {
		t.Fatalf("stop0 ran %d times, want 1 (the drain's): %v", n, log)
	}
	if saving, stop := indexOf(log, "event:"+eventSaving), indexOf(log, "stop0"); saving < 0 || stop < saving {
		t.Fatalf("stop0 (%d) ran before the drain announced itself (%d): %v", stop, saving, log)
	}
	close(p.drainRelease)
	waitGateToken(t, p.quitCh, "the quit after the drain")
}

// The admission race: Durable saves are admitted in a loop against the
// REAL store while the gate is asked to quit. Every save acknowledged
// before the seal is applied before the quit, every save behind the seal
// gets the writer's closing refusal, and Request itself never blocks on
// an admission — it is bounded by its own TrySeal, which fails instead
// of waiting for one.
func TestQuitGateAdmissionRaceAppliesAcknowledgedSaves(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "admission-race.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	p := newGateProbe()                                // the event and quit sinks
	g := &quitGate{st: st, emit: p.emit, quit: p.quit} // the real store is the drainer

	var (
		mu       sync.Mutex
		acked    []string
		refused  int
		otherErr []error
	)
	var admissions sync.WaitGroup
	for w := 0; w < 3; w++ {
		admissions.Add(1)
		go func(w int) {
			defer admissions.Done()
			// Each worker admits until the seal refuses it; there is no
			// other exit, so every worker must meet ErrClosing.
			for n := 0; ; n++ {
				name := fmt.Sprintf("race-%d-%d", w, n)
				_, err := st.SaveComponent("", name, "source", store.ComponentRefs{})
				mu.Lock()
				switch {
				case err == nil:
					acked = append(acked, name)
					mu.Unlock()
				case errors.Is(err, writeback.ErrClosing):
					refused++
					mu.Unlock()
					return
				default:
					otherErr = append(otherErr, err)
					mu.Unlock()
					return
				}
			}
		}(w)
	}

	// Ask for the quit while admissions churn. A request the gate cannot
	// decide at once returns false and starts the drain (which re-issues
	// the quit); the loop ends at the first true.
	var maxRequest time.Duration
	deadline := time.Now().Add(30 * time.Second)
	for {
		start := time.Now()
		if g.Request() {
			if d := time.Since(start); d > maxRequest {
				maxRequest = d
			}
			break
		}
		if d := time.Since(start); d > maxRequest {
			maxRequest = d
		}
		if time.Now().After(deadline) {
			t.Fatal("the gate never opened")
		}
		time.Sleep(time.Millisecond)
	}
	if !g.open.Load() {
		t.Fatal("Request returned true without opening the gate")
	}

	// Every worker meets the seal and returns; bounded so a stranded
	// admission fails the test instead of hanging it.
	workersDone := make(chan struct{})
	go func() {
		admissions.Wait()
		close(workersDone)
	}()
	select {
	case <-workersDone:
	case <-time.After(30 * time.Second):
		t.Fatal("an admission never returned after the seal")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(otherErr) > 0 {
		t.Fatalf("unexpected save errors: %v", otherErr)
	}
	if refused == 0 {
		t.Fatal("no save met the seal: the race never exercised a refusal")
	}
	// Every acknowledged save is in the database — applied before the
	// quit, whichever path the gate took.
	for _, name := range acked {
		if _, err := st.GetComponent(name); err != nil {
			t.Fatalf("acknowledged save %q is not applied: %v", name, err)
		}
	}
	// Request's whole body is its (non-blocking) TrySeal: nothing on
	// either path waits for an admission or for the drain.
	if maxRequest > 500*time.Millisecond {
		t.Fatalf("Request blocked %v — it must never outlast its own TrySeal", maxRequest)
	}
}

// Every producer stop the gate runs must be harmless when run twice:
// the gate itself may run one on the fast path and again in the drain,
// and main's deferred closes run it again after app.Run returns. Each
// real stop below is run twice; the analytics stop's wait and the
// metric stop's interrupt are asserted on the first run.
func TestQuitGateProducerStopsAreIdempotent(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "producers.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	imp := library.New(library.Options{Store: st, Parse: extract.Parse, ParserVersion: "test"})
	avatarSvc := avatars.Start(avatars.NewFetcher(st, data.AvatarsDir()))
	floorSvc := floorlearn.Start(floorlearn.Options{
		Store: st, MatchesDir: data.MatchesDir(), FloorsDir: data.RenderGeometryDir(),
	})
	analyticsSvc := &AnalyticsService{st: st, computeLock: &sync.Mutex{}}
	metricsSvc := &MetricsService{st: st}

	// The first stop of the importer, floor service and avatar service,
	// then again — the second run must be a no-op, not a panic or a hang.
	imp.Shutdown()
	imp.Shutdown()
	floorSvc.Close()
	floorSvc.Close()
	avatarSvc.Close()
	avatarSvc.Close()

	// The analytics stop with a batch member actually running and the
	// follow-up coordinator armed: the first StopBackground must end the
	// coordinator and wait for the member; the second returns at once.
	memberStarted := make(chan struct{})
	releaseMember := make(chan struct{})
	if submitted, _ := analyticsSvc.rc.submitBatch([]int64{1}, nil,
		func(string, any) {},
		func(int64) error {
			close(memberStarted)
			<-releaseMember
			return nil
		}, nil); submitted != 1 {
		t.Fatalf("submitted = %d, want 1", submitted)
	}
	<-memberStarted
	if analyticsSvc.rc.startFollowUp() {
		go analyticsSvc.followUpLoop()
	}
	stopped := make(chan struct{})
	go func() {
		analyticsSvc.StopBackground()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("StopBackground returned while a batch member was running")
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseMember)
	select {
	case <-stopped:
	case <-time.After(30 * time.Second):
		t.Fatal("StopBackground never returned after the member finished")
	}
	if analyticsSvc.rc.inFlight() != 0 {
		t.Fatalf("in-flight = %d after StopBackground, want 0", analyticsSvc.rc.inFlight())
	}
	start := time.Now()
	analyticsSvc.StopBackground() // second run: immediate, harmless
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the second StopBackground took %v, want an immediate no-op", d)
	}

	// The metric stop with a statement registered: the first run
	// interrupts it, the second is harmless.
	runCtx, releaseRun := metricsSvc.startRun(context.Background(), 1)
	metricsSvc.CancelAllRuns()
	if runCtx.Err() == nil {
		t.Fatal("CancelAllRuns did not interrupt the running statement")
	}
	start = time.Now()
	metricsSvc.CancelAllRuns()
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the second CancelAllRuns took %v, want an immediate no-op", d)
	}
	releaseRun()
}
