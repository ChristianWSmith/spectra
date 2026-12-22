package store

import (
	"context"
	"log"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The store's shutdown drain surface. The app's quit gate (quitgate.go
// in main) reaches admission sealing and the shutdown flush through
// these methods — the durableDrainer interface it defines — and points
// them at *Store. Nothing here closes a database handle: that
// stays Close's job, deferred in main, which by then finds an
// already-drained writer. WriterStats is the read beside them: the
// counters a test asserts the shutdown boundary with.

// Seal stops admission: it waits for every write already in flight
// through the admission gate, then refuses later ones with the writer's
// closing error. A write is therefore either acknowledged before the
// seal (and drained by Drain) or refused (and its caller told).
func (s *Store) Seal() {
	if s.w != nil {
		// The owed career rebuild is applied before admission closes: a
		// Derived op still pending at the drain is discarded, and the
		// dirty players' rollup and invalidation would be lost.
		if err := s.flushCareerAndWait(); err != nil {
			log.Printf("store: seal: career rollup not flushed: %v", err)
		}
		s.w.Seal()
	}
}

// TrySeal is Seal without the wait: it succeeds only when no admission
// is in flight, so the quit fast path never blocks the UI thread on a
// save that is mid-validation. A nil writer (a store not yet Open) has
// nothing to seal and reports success.
func (s *Store) TrySeal() bool {
	if s.w == nil {
		return true
	}
	// An owed career rebuild must be applied before the seal, and the
	// fast path cannot wait for it: enqueue it and report not sealed, so
	// the caller takes the blocking Seal, which waits for it.
	if err := s.flushCareer(); err != nil {
		log.Printf("store: try seal: career rollup not flushed: %v", err)
		return false
	}
	s.careerMu.Lock()
	owed := s.careerQueue.tk.State() == writeback.StatePending
	s.careerMu.Unlock()
	if owed {
		return false
	}
	return s.w.TrySeal()
}

// DurablePending counts the Durable writes acknowledged but not yet
// applied — user data or a fact that must reach the database before
// the process exits. Derived writes are not counted: they are safe to
// lose and are discarded at shutdown.
func (s *Store) DurablePending() int {
	if s.w == nil {
		return 0
	}
	return s.w.DurablePending()
}

// WriterStats is a point-in-time copy of the ordered writer's counters:
// what has applied, what is still queued, what was discarded and how
// many admissions the seal refused (RejectedClosing). It is the
// shutdown-boundary read — the quit test asserts through it that a quit
// under load refused no admission and left nothing queued
// (internal/store/storetest carries it to other packages' tests).
// A nil writer (a store not yet Open) reports zero counters.
func (s *Store) WriterStats() writeback.Stats {
	if s.w == nil {
		return writeback.Stats{}
	}
	return s.w.Stats()
}

// Drain is the shutdown flush: it seals admission, discards every
// pending Derived write (safe to lose — the value recomputes) and
// applies the Durable ones, waiting until the writer has drained. It
// returns the writer's halt error — the failure the writer's OnError
// reports, wrapping the first Durable apply that stopped it — or nil
// once everything durable has committed.
//
// The flush itself has no deadline: a shutdown must wait for the data,
// not race it. ctx is therefore checked once, before anything is sealed
// or discarded, and a canceled ctx returns without touching the
// writer; once the flush starts it runs to completion.
func (s *Store) Drain(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.w == nil {
		return nil
	}
	return s.w.Close()
}
