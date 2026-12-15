package writeback

import (
	"encoding/json"
	"testing"
)

// The writer tests enqueue Durable ops of kind "test-op"; plan 3.3's
// gate refuses a Durable op whose kind no decoder could replay, so the
// test kind registers here — through the same public API the store's
// kinds use, with its own payload type and named apply.

func init() {
	RegisterKind("test-op", 1, decodeTestOp)
}

// decodeTestOp rebuilds a test-op record the way a store kind does:
// unmarshal the payload, hand it to the named apply through Durable.
func decodeTestOp(b []byte) (Op, error) {
	var pl payload
	if err := json.Unmarshal(b, &pl); err != nil {
		return Op{}, err
	}
	return Durable("test-op", "", "", []string{"ops"}, pl, applyPayload), nil
}

// TestDurableEnqueueRequiresRegisteredKind pins plan 3.3's gate: a
// Durable op whose Record.Kind nothing registered is refused at Enqueue
// — before it takes a sequence number or reaches the queue — while the
// registered test kind passes. The refusal is what keeps a journal
// record from existing that replay could never decode.
func TestDurableEnqueueRequiresRegisteredKind(t *testing.T) {
	db, _ := newTestDB(t)
	w := New(db, Options{Mode: Manual})
	defer func() { _ = w.Close() }()

	unknown := Durable("not-registered", "t", "", []string{"ops"}, payload{}, applyPayload)
	if _, err := w.Enqueue(unknown); err == nil {
		t.Fatal("an unregistered durable kind was accepted")
	}
	if got := w.Stats().Pending; got != 0 {
		t.Errorf("the refused op reached the queue: %d pending", got)
	}

	known := Durable("test-op", "t", "", []string{"ops"}, payload{ID: 1}, applyPayload)
	tk, err := w.Enqueue(known)
	if err != nil {
		t.Fatalf("registered kind refused: %v", err)
	}
	// The record carries the registered version, filled from the
	// registry rather than the call site (plan 3.3).
	if tk.e == nil || tk.e.op.Record == nil {
		t.Fatal("the enqueued op carries no record")
	}
	if v := tk.e.op.Record.Version; v != 1 {
		t.Errorf("record version = %d, want the registered 1", v)
	}
}
