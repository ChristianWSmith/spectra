package writeback

import (
	"fmt"
	"sync"
)

// The record-kind registry (plan 3.3): a Durable op's Record.Kind names
// the decoder that rebuilds it from the journal at replay, so Enqueue
// refuses a Durable op nothing could replay, and DecodeRecord refuses a
// journal record this build no longer knows — plan 4.5 item 4: "An
// unknown kind stops Open with the journal kept, and is never skipped."
// The owning package (the store) registers its kinds in an init, before
// any Open can enqueue.

// kindDef is one kind's registered decoder and the record version it
// reads. The version travels with the decoder: a kind's payload shape
// moves them together, and a record at any other version is refused
// rather than guessed at (each kind keeps a decoder for at least one
// release — plan 4.5 item 4).
type kindDef struct {
	version int
	decode  func(payload []byte) (Op, error)
}

var (
	kindMu sync.RWMutex
	kinds  = map[string]kindDef{}
)

// RegisterKind registers the decoder for a Durable record kind at the
// given version. Re-registering a kind at the version it already has is
// a no-op (the decoders are equivalent — both are the owning package's
// named functions); registering a DIFFERENT version for a registered
// kind panics, because a version move is a deliberate act that must ship
// with its decoder, never a runtime accident.
func RegisterKind(kind string, version int, decode func(payload []byte) (Op, error)) {
	if kind == "" {
		panic("writeback: RegisterKind: empty kind")
	}
	if decode == nil {
		panic(fmt.Sprintf("writeback: RegisterKind(%q): nil decode", kind))
	}
	kindMu.Lock()
	defer kindMu.Unlock()
	if def, ok := kinds[kind]; ok {
		if def.version != version {
			panic(fmt.Sprintf("writeback: RegisterKind(%q): version %d, already registered at version %d", kind, version, def.version))
		}
		return
	}
	kinds[kind] = kindDef{version: version, decode: decode}
}

// lookupKind returns a registered kind's decoder (the Enqueue gate).
func lookupKind(kind string) (kindDef, bool) {
	kindMu.RLock()
	defer kindMu.RUnlock()
	def, ok := kinds[kind]
	return def, ok
}

// KindVersion returns the version a kind is registered at — what a
// record must carry to decode (the registry is the version's single
// source; Enqueue fills it into every record).
func KindVersion(kind string) (int, bool) {
	def, ok := lookupKind(kind)
	if !ok {
		return 0, false
	}
	return def.version, true
}

// DecodeRecord rebuilds the Op a journal record carries — replay's input
// (plan 3.5 step 4). It refuses an unknown kind, a version this build
// does not read, a payload that will not decode, and a record that
// decodes to anything but a Durable op (plan 4.5 item 4's fact 1: only
// Durable ops are journaled, so a Derived record cannot exist — a
// decoded Derived op is a forged or corrupt record and stops replay).
// Tenant and Key come from the record: they travel with it, so a decoder
// reconstructs only the payload and the apply.
func DecodeRecord(rec JournalRecord) (Op, error) {
	def, ok := lookupKind(rec.Kind)
	if !ok {
		return Op{}, fmt.Errorf("writeback: journal record seq=%d has unknown kind %q", rec.Seq, rec.Kind)
	}
	if rec.Version != def.version {
		return Op{}, fmt.Errorf("writeback: journal record seq=%d kind %q has version %d, this build reads %d", rec.Seq, rec.Kind, rec.Version, def.version)
	}
	op, err := def.decode(rec.Payload)
	if err != nil {
		return Op{}, fmt.Errorf("writeback: journal record seq=%d kind %q: %w", rec.Seq, rec.Kind, err)
	}
	if op.Class != ClassDurable {
		return Op{}, fmt.Errorf("writeback: journal record seq=%d kind %q decoded a %s op; only Durable ops are journaled", rec.Seq, rec.Kind, op.Class)
	}
	op.Tenant = rec.Tenant
	op.Key = rec.Key
	return op, nil
}
