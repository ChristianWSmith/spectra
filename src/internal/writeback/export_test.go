package writeback

// Ticket.Wait lives here on purpose (plan §7 step 8.1): it blocks on one
// op's commit, which is exactly what production code must not do — a
// caller that needs to observe what it wrote takes a fence instead (the
// read fence, or FenceOps for a producer chaining on its own write). Test
// code may still wait on a ticket directly, so the method is compiled
// only into this package's test binary.

// Wait blocks until the op resolves and returns its outcome: nil when it
// applied (or was superseded and its replacement applied), ErrDropped when
// it was dropped, ErrHalted when it or its replacement is halted, and the
// Enqueue error for a rejected ticket. In Manual mode Wait asks the writer
// to apply up to this op first, the same way a fence does.
func (t Ticket) Wait() error {
	if t.e == nil {
		if t.err != nil {
			return t.err
		}
		return ErrClosing
	}
	return t.w.awaitOne(t.e)
}

// awaitOne is Ticket.Wait's body: it asks Manual mode to apply up to this
// op (following its supersede chain, so a replacement behind the target
// still runs) and waits for the resolution.
func (w *Writer) awaitOne(e *entry) error {
	w.mu.Lock()
	if w.opts.Mode == Manual && !w.closing && !w.halted {
		t := e
		for t.replacedBy != nil {
			t = t.replacedBy
		}
		w.requestApplyLocked(t.seq)
	}
	w.mu.Unlock()
	<-e.done
	return w.outcomeOf(e)
}
