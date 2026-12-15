package writeback

import (
	"strings"
	"testing"
)

// The Writes audit's own tests (step 2.9): the audit must catch an op
// that writes a table it did not declare — naming the op — let a
// truthful declaration pass, and stay out of the way of writes that
// happen outside any apply.

// TestWritesAuditFailsUnderdeclaredWrites pins the failure the audit
// exists for: an op whose Writes names a table its apply never touches
// while it writes one it never declared. The declaration is deliberately
// wrong INSIDE this test; the audit reports it through the test seam
// (OnAuditViolation) instead of panicking, so the report itself is what
// gets asserted.
func TestWritesAuditFailsUnderdeclaredWrites(t *testing.T) {
	var (
		called    bool
		gotOp     Op
		gotSeq    uint64
		gotTables []string
	)
	h := newHarness(t, Options{
		Mode: Manual,
		OnAuditViolation: func(op Op, seq uint64, undeclared []string) {
			called = true
			gotOp, gotSeq, gotTables = op, seq, undeclared
		},
	})
	// The wrong declaration: writes the ops table (applyPayload's Row)
	// while declaring "other".
	tk := h.enqueue(Derived("audit-tenant", "audit-key", []string{"other"},
		payload{ID: 1, Row: true}, applyPayload))
	if err := tk.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !called {
		t.Fatal("the audit did not report the under-declared op")
	}
	if gotOp.Tenant != "audit-tenant" || gotOp.Key != "audit-key" {
		t.Fatalf("reported op tenant=%q key=%q, want audit-tenant/audit-key", gotOp.Tenant, gotOp.Key)
	}
	if gotSeq != tk.Seq() {
		t.Fatalf("reported seq = %d, want the op's seq %d", gotSeq, tk.Seq())
	}
	if len(gotTables) != 1 || gotTables[0] != "ops" {
		t.Fatalf("undeclared tables = %v, want [ops]", gotTables)
	}
}

// TestWritesAuditPassesTruthfulDeclaration is the other direction: an
// op whose declaration covers every table its apply changes is never
// reported, so the audit does not invent failures for the suite it
// watches.
func TestWritesAuditPassesTruthfulDeclaration(t *testing.T) {
	called := false
	h := newHarness(t, Options{
		Mode:             Manual,
		OnAuditViolation: func(Op, uint64, []string) { called = true },
	})
	tk := h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))
	if err := tk.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if called {
		t.Fatal("the audit reported a truthful declaration")
	}
}

// TestWritesAuditDefaultReportNamesTheOp pins the default reporter a
// suite run gets when no test seam is installed: it panics with the op
// named (tenant, key, seq) and the tables it wrote undeclared, which is
// what fails the test binary running the suite.
func TestWritesAuditDefaultReportNamesTheOp(t *testing.T) {
	op := Derived("tenant-x", "key-y", []string{"declared"}, payload{}, applyPayload)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("the default reporter did not panic")
		}
		msg, ok := r.(string)
		if !ok {
			t.Fatalf("panic value = %T, want string", r)
		}
		for _, want := range []string{`tenant="tenant-x"`, `key="key-y"`, "seq=42", "[undeclared]", "[declared]"} {
			if !strings.Contains(msg, want) {
				t.Errorf("panic message %q does not name %q", msg, want)
			}
		}
	}()
	reportAuditViolation(nil, op, 42, []string{"undeclared"})
}

// TestWritesAuditIgnoresWritesOutsideApply pins the audit's scope: the
// driver connection keeps its hook after the batch commits, so a
// later write through the pool still reaches the callback — but with no
// Apply running there is no collection window, and the write is not
// attributed to any op. (Policing writes outside the writer is the
// store's handle guard's job, step 2.10, not this audit's.)
func TestWritesAuditIgnoresWritesOutsideApply(t *testing.T) {
	called := false
	h := newHarness(t, Options{
		Mode:             Manual,
		OnAuditViolation: func(Op, uint64, []string) { called = true },
	})
	tk := h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))
	if err := tk.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	// A direct write on the writer's handle, between batches: the hook
	// fires (it is still registered on that connection) and must not
	// blame the op that ran before it.
	if _, err := h.db.Exec(`INSERT INTO ops(id) VALUES (99)`); err != nil {
		t.Fatalf("stray write: %v", err)
	}
	if called {
		t.Fatal("the audit attributed a write outside any apply to an op")
	}
}
