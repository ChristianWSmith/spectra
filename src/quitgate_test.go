package main

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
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

// A halted flush reports its message and keeps the gate shut; the
// escape hatch then opens it and quits.
func TestQuitGateReportsDrainErrorAndQuitsAnyway(t *testing.T) {
	p := newGateProbe()
	p.pending = 1
	p.drainErr = errors.New("journal write failed")
	g := newTestGate(p, stopFunc(p, 0))

	if g.Request() {
		t.Fatal("Request = true with a Durable write pending, want false")
	}
	ev := waitGateEvent(t, p, eventSavingError)
	msg, ok := ev.payload.(savingErrorEvent)
	if !ok || msg.Message != p.drainErr.Error() {
		t.Fatalf("saving-error payload = %#v, want the drain's message", ev.payload)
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
