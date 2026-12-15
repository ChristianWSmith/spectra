// Package writeback is the applycheck fixture's stand-in for the real
// internal/writeback package: analysistest loads this tree in GOPATH
// mode, where the module's import path does not resolve. The
// signatures must track the real Derived/Durable constructors.
package writeback

import "database/sql"

// Op mirrors the constructor's return type.
type Op struct{}

// Derived mirrors writeback.Derived.
func Derived[T any](tenant, key string, writes []string, payload T, apply func(tx *sql.Tx, payload T) error) Op {
	return Op{}
}

// Durable mirrors writeback.Durable.
func Durable[T any](kind, tenant, key string, writes []string, payload T, apply func(tx *sql.Tx, payload T) error) Op {
	return Op{}
}

// RegisterKind mirrors writeback.RegisterKind: the journal's kind
// registrar, whose decode callback rebuilds an op for replay.
func RegisterKind(kind string, version int, decode func(b []byte) (Op, error)) {
}
