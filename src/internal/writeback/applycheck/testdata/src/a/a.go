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

func good() {
	writeback.Derived("t", "k", nil, 1, named)
	writeback.Durable("kind", "t", "k", nil, 1, named)
	writeback.Derived[int]("t", "k", nil, 1, named)
	writeback.Durable[int]("kind", "t", "k", nil, 1, named)
}

func bad() {
	writeback.Derived("t", "k", nil, 1, func(tx *sql.Tx, p int) error { return nil })         // want `named function, not a func literal`
	writeback.Durable("kind", "t", "k", nil, 1, func(tx *sql.Tx, p int) error { return nil }) // want `named function, not a func literal`
	var a applier
	writeback.Derived("t", "k", nil, 1, a.apply) // want `named function, not a method value`
}
