package main

import (
	"context"
	"log"
	"sync/atomic"
)

// The shutdown drain's two events; the frontend's SavingDialog is their
// only consumer (onSaving / onSavingError in lib/services.js).
const (
	// eventSaving opens the "Saving" popup: a quit was cancelled
	// because it cannot be decided at once, and the drain is starting.
	eventSaving = "spectra:saving"
	// eventSavingError switches the popup to its halted-writer state
	// with the message the "Quit anyway" button appears beside.
	eventSavingError = "spectra:saving-error"
)

// durableDrainer is the slice of the store the quit gate needs: the
// blocking and non-blocking seal, the pending-Durable count and the
// shutdown flush. The gate takes it as an interface so its tests drive
// it against a fake; main points it at the real *store.Store.
type durableDrainer interface {
	// DurablePending counts acknowledged-but-unapplied Durable writes.
	DurablePending() int
	// TrySeal seals admission only if no admission is in flight, so it
	// never blocks the caller.
	TrySeal() bool
	// Seal seals admission, waiting for in-flight admissions.
	Seal()
	// Drain seals, discards pending Derived writes, applies the
	// Durable ones and returns the writer's halt error if it halted.
	Drain(ctx context.Context) error
}

// savingFailedMessage is the Saving dialog's halted-writer copy: what the
// user reads when the shutdown flush cannot finish. User-domain words only
// (AGENTS.md — user-facing text speaks the user's domain): the writer's own
// halt error names batches, sequences and tables, so it goes to the log from
// drain() and never reaches the frontend.
const savingFailedMessage = "Spectra couldn't finish saving. Your changes are kept and will be retried when Spectra starts again."

// savingErrorEvent is the payload of eventSavingError: the message the
// dialog shows above its "Quit anyway" button. It carries the user-domain
// line above, never the writer's technical halt error.
type savingErrorEvent struct {
	Message string `json:"message"`
}

// quitGate is the one hook every quit goes through (window close, the
// Quit action, any programmatic quit). Request decides at once when it
// can — the fast path — and otherwise cancels the quit, starts the
// drain once, and lets the drain re-issue the quit when the flush
// finishes. The frontend shows the "Saving" popup off eventSaving
// meanwhile.
type quitGate struct {
	st durableDrainer
	// producers is the ordered list of producer stops, each idempotent
	// because the gate may run it twice (the fast path and the drain)
	// and main's deferred closes run it again after app.Run returns.
	producers []func()
	emit      func(string, any)
	quit      func()
	// busy reports whether any producer has work in flight, so the
	// fast path does not run a stop that would wait on it (a stop is
	// instant only when its producer is idle). nil means nothing is
	// ever busy; main wires the producers' busy predicates here.
	busy     func() bool
	draining atomic.Bool
	open     atomic.Bool
}

// Request reports whether the quit may proceed: true means the gate is
// open — either it already was, or the fast path just opened it and the
// framework continues quitting itself. false means the quit was
// cancelled: a drain is already running, or this call started one, and
// the drain re-issues the quit when the flush finishes.
func (g *quitGate) Request() bool {
	return g.decide(nil)
}

// RequestThen is Request for an action that must run once the gate is
// open: the fast path and the drain call then instead of re-issuing the
// quit, so an action that quits the app (the update restart) runs only
// after the flush finished, and the app's own quit then finds the gate
// open. A second call while a drain runs is ignored, as Request's is.
func (g *quitGate) RequestThen(then func()) {
	g.decide(then)
}

// decide is the one decision both entry points share. after is nil for a
// plain quit request, which the framework itself continues (true) or
// which the drain re-issues through g.quit; a non-nil after runs instead
// of the re-issued quit, and the fast path runs it before returning.
func (g *quitGate) decide(after func()) bool {
	if g.open.Load() {
		if after != nil {
			after()
		}
		return true
	}
	if g.draining.Load() {
		return false // a drain is already in flight; this request is ignored
	}
	if g.busy != nil && g.busy() {
		// A producer has work in flight: its stop would block, so the
		// fast path is not decidable at once. The drain waits it out.
		g.startDrain(after)
		return false
	}
	// Fast path: the stops are instant when idle, TrySeal fails instead
	// of waiting on an in-flight admission, and the seal is taken
	// BEFORE the count — so nothing can be acknowledged between the
	// count and the exit.
	for _, stop := range g.producers {
		stop()
	}
	if g.st.TrySeal() && g.st.DurablePending() == 0 {
		g.open.Store(true)
		if after != nil {
			after()
		}
		return true
	}
	g.startDrain(after)
	return false
}

// startDrain starts the drain goroutine at most once: every later
// Request while it runs is ignored.
func (g *quitGate) startDrain(after func()) {
	if g.draining.CompareAndSwap(false, true) {
		go g.drain(after)
	}
}

// drain is the slow path: announce the popup, stop every producer in
// order (waiting for each), seal admission — which waits for
// admissions already in flight — flush the Durable writes, and then
// continue: re-issue the quit, or run after. A halted flush logs the
// writer's halt error and reports the user-domain message instead; the
// gate stays shut, after never runs, and the popup offers Quit anyway.
func (g *quitGate) drain(after func()) {
	g.emitEvent(eventSaving, nil)
	for _, stop := range g.producers {
		stop()
	}
	g.st.Seal()
	if err := g.st.Drain(context.Background()); err != nil {
		// The halt error is developer detail — batch sequences, marker
		// rows, SQLite codes — so it is logged with its context here,
		// and the dialog gets the user-domain line instead (the dialog
		// is the Saving popup's audience, and it renders what this
		// event carries).
		log.Printf("spectra: shutdown save did not finish: %v", err)
		g.emitEvent(eventSavingError, savingErrorEvent{Message: savingFailedMessage})
		return
	}
	if g.open.CompareAndSwap(false, true) {
		if after != nil {
			after()
			return
		}
		g.quit()
	}
}

// QuitAnyway opens the gate and quits: the escape hatch after a halted
// drain, when the flush cannot finish and the popup offers the button.
// It is a no-op if the gate is already open (the quit is under way).
func (g *quitGate) QuitAnyway() {
	if g.open.CompareAndSwap(false, true) {
		g.quit()
	}
}

// QuitOpen quits with the gate open whatever its state: the path after a
// restart failed once the gate was open (the library sealed), where
// QuitAnyway's compare-and-swap would find the gate open and do nothing.
func (g *quitGate) QuitOpen() {
	g.open.Store(true)
	g.quit()
}

// emitEvent publishes one of the drain's events through emit; a
// handle-less construction (emit nil) never emits.
func (g *quitGate) emitEvent(name string, payload any) {
	if g.emit == nil {
		return
	}
	g.emit(name, payload)
}
