// Package a is the applycheck analyzer's fixture: the good calls stay
// clean, the bad ones carry the expected diagnostics.
package a

import (
	"database/sql"

	"internal/writeback"
)

type applier struct{}

func (applier) apply(tx *sql.Tx, p int) error { return nil }

func named(tx *sql.Tx, p int) error { return nil }

// admit mirrors the store's admission entry point (internal/store's
// admit): the analyzer matches the name, so a Durable construction is
// legal inside its callback.
func admit(build func() (writeback.Op, error)) error {
	_, err := build()
	return err
}

// admitOp mirrors the store's typed convenience wrapper: its body builds
// the op inside admit, which is what makes the call site legal too.
func admitOp(p int, apply func(tx *sql.Tx, payload int) error) error {
	return admit(func() (writeback.Op, error) {
		return writeback.Durable("kind", "t", "k", nil, p, apply), nil
	})
}

func good() {
	writeback.Derived("t", "k", nil, 1, named)
	if err := admit(func() (writeback.Op, error) {
		return writeback.Durable("kind", "t", "k", nil, 1, named), nil
	}); err != nil {
		return
	}
	writeback.Derived[int]("t", "k", nil, 1, named)
	admitOp(1, named)
	// A replay decoder builds the op for the journal, never an enqueue
	// (plan 3.3), so the kind registrar is the one legal home outside
	// admit.
	writeback.RegisterKind("kind", 1, func(b []byte) (writeback.Op, error) {
		return writeback.Durable("kind", "t", "k", nil, 1, named), nil
	})
}

func bad() {
	writeback.Derived("t", "k", nil, 1, func(tx *sql.Tx, p int) error { return nil }) // want `named function, not a func literal`
	// A Durable op that no admit callback enqueues (plan 4.5 item 1).
	writeback.Durable("kind", "t", "k", nil, 1, named)                                        // want `admit callback`
	writeback.Durable("kind", "t", "k", nil, 1, func(tx *sql.Tx, p int) error { return nil }) // want `named function, not a func literal` `admit callback`
	var a applier
	writeback.Derived("t", "k", nil, 1, a.apply) // want `named function, not a method value`
}
