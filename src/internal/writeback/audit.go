package writeback

import (
	"database/sql"
	"fmt"
	"slices"
	"sync"

	"modernc.org/sqlite"
)

// The Writes audit (write-back plan §6 risk 2, step 2.9): in test
// builds the writer records the tables each apply ACTUALLY changed and
// fails the test when they are not a subset of the op's declared
// Writes, naming the op (tenant + key + seq). A missing or wrong
// declaration is the most widespread risk once every write sits behind
// the fence: the fence would let a read through early, so the whole
// suite runs with this audit on.
//
// The mechanism is the pinned driver's SQLite pre-update hook
// (modernc.org/sqlite RegisterPreUpdateHook, reachable through
// (*sql.Conn).Raw), which reports every row change with its table name
// — verified in-tree by TestPreUpdateHookReportsTableNames. It is
// attached to the batch's own connection right before BEGIN (the hook
// is per connection, so the audit pins the connection instead of
// trusting the pool), and collection windows wrap each op's Apply. The
// audit observes only: it never changes what an apply writes, never
// runs in production (testing.Testing() gates it in New), and costs one
// nil check per batch outside tests.

// preUpdateHookDriver is the pinned driver's hook registration method
// on its connection (modernc.org/sqlite's *conn). The parameter is the
// driver's named func type — an interface spelling the bare func type
// would not match it.
type preUpdateHookDriver interface {
	RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn)
}

// auditState is one writer's audit: the collection window around each
// Apply and the tables seen inside it. The mutex is what makes a stray
// hook fire — the driver connection keeps its hook after the batch
// commits, so a later write through the pool on that same connection
// reaches this callback on another goroutine — safe against the window
// the writer goroutine is holding on a different connection.
type auditState struct {
	mu         sync.Mutex
	collecting bool
	tables     map[string]struct{}
	hook       sqlite.PreUpdateHookFn
}

func newAuditState() *auditState {
	a := &auditState{tables: map[string]struct{}{}}
	a.hook = func(d sqlite.SQLitePreUpdateData) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !a.collecting {
			return // a write outside any Apply: stray, not the op's doing
		}
		// A change in another attached database is recorded qualified so
		// it can never match a bare table name in a declaration.
		name := d.TableName
		if d.DatabaseName != "main" {
			name = d.DatabaseName + "." + d.TableName
		}
		a.tables[name] = struct{}{}
	}
	return a
}

// startOp opens one op's collection window (writer goroutine only).
func (a *auditState) startOp() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.collecting = true
	a.tables = map[string]struct{}{}
}

// finishOp closes the window and reports every changed table the op did
// not declare. It runs whether the apply succeeded or failed: the
// ATTEMPT is what the declaration must cover, because a fence decided
// from Writes whether a read may pass.
func (a *auditState) finishOp(hook func(Op, uint64, []string), e *entry) {
	a.mu.Lock()
	a.collecting = false
	changed := make([]string, 0, len(a.tables))
	for t := range a.tables {
		if !declaresTable(e.op.Writes, t) {
			changed = append(changed, t)
		}
	}
	a.mu.Unlock()
	if len(changed) == 0 {
		return
	}
	slices.Sort(changed)
	reportAuditViolation(hook, e.op, e.seq, changed)
}

// declaresTable reports whether writes covers table: the op's own
// declaration, or the AllTables sentinel a declaration may carry for
// "everything" (the same sentinel sqlTables fails closed to).
func declaresTable(writes []string, table string) bool {
	return slices.Contains(writes, AllTables) || slices.Contains(writes, table)
}

// reportAuditViolation delivers one audit failure. The default panics
// on the writer goroutine with the op named (tenant, key, seq), which
// fails the test binary running the suite — the audit's whole point is
// that a wrong declaration must not survive a green run. A test that
// injects a deliberately wrong declaration replaces the hook through
// Options.OnAuditViolation to assert on the report instead of taking
// the binary down; the default's message is pinned by
// TestWritesAuditDefaultReportNamesTheOp.
func reportAuditViolation(hook func(Op, uint64, []string), op Op, seq uint64, undeclared []string) {
	if hook != nil {
		hook(op, seq, undeclared)
		return
	}
	panic(fmt.Sprintf(
		"writeback: Writes audit: op tenant=%q key=%q seq=%d wrote table(s) %v but declared Writes %v",
		op.Tenant, op.Key, seq, undeclared, op.Writes))
}

// noopRelease is the non-audit begin's release: the pool owns the
// connection there, so there is nothing to hand back (production pays
// two calls of an empty function per batch, and no hook, no checkout
// and no collection window at all).
func noopRelease() {}

// applyOp runs one op's Apply inside the batch transaction. With no
// audit (production) it is the plain call; with one, the collection
// window wraps the apply so finishOp sees exactly the tables this op
// changed.
func (w *Writer) applyOp(e *entry, tx *sql.Tx) error {
	if w.audit == nil {
		return e.op.Apply(tx, e.op.Payload)
	}
	w.audit.startOp()
	err := e.op.Apply(tx, e.op.Payload)
	w.audit.finishOp(w.opts.OnAuditViolation, e)
	return err
}

// attachAuditHook registers this writer's collection callback on the
// batch's driver connection. A driver that cannot register it fails the
// begin (and the writer halts loudly) rather than letting the audit
// pass silently with nothing watching.
func (w *Writer) attachAuditHook(conn *sql.Conn) error {
	return conn.Raw(func(dc any) error {
		h, ok := dc.(preUpdateHookDriver)
		if !ok {
			return fmt.Errorf("writeback: Writes audit: driver connection %T has no pre-update hook", dc)
		}
		h.RegisterPreUpdateHook(w.audit.hook)
		return nil
	})
}
