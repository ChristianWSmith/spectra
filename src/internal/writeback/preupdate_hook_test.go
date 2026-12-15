package writeback

import (
	"context"
	"fmt"
	"testing"

	"modernc.org/sqlite"
)

// TestPreUpdateHookReportsTableNames pins the mechanism the Writes audit
// is built on (step 2.9): the pinned modernc.org/sqlite connection
// exposes SQLite's pre-update hook through (*sql.Conn).Raw, and the hook
// reports every row change with its table name. Every behavior the audit
// relies on — and the two it must not rely on — is asserted here, so a
// driver upgrade that changes any of them fails loudly instead of
// silently weakening the audit.

type hookDriver interface {
	RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn)
}

func TestPreUpdateHookReportsTableNames(t *testing.T) {
	db, dsn := newTestDB(t)
	var events []string // "INSERT main.ops", "UPDATE main.t2 depth=1", ...
	// SQLite's operation codes (sqlite3.h): the driver passes them
	// through unchanged.
	const (
		opDelete = 9
		opInsert = 18
		opUpdate = 23
	)
	label := func(d sqlite.SQLitePreUpdateData) string {
		op := map[int32]string{opInsert: "INSERT", opDelete: "DELETE", opUpdate: "UPDATE"}[d.Op]
		return fmt.Sprintf("%s %s.%s depth=%d", op, d.DatabaseName, d.TableName, d.Depth())
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.Raw(func(dc any) error {
		// The exact interface writeback/audit.go attaches to: a driver
		// without this method cannot be audited at all.
		h, ok := dc.(hookDriver)
		if !ok {
			return fmt.Errorf("driver connection %T has no RegisterPreUpdateHook", dc)
		}
		h.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) {
			events = append(events, label(d))
		})
		return nil
	}); err != nil {
		t.Fatalf("register pre-update hook: %v", err)
	}
	run := func(qlabel, q string, args ...any) []string {
		t.Helper()
		before := len(events)
		if _, err := conn.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatalf("%s: %v", qlabel, err)
		}
		return events[before:]
	}

	// Row changes report the table, qualified with the database.
	if got := run("insert", `INSERT INTO ops (id) VALUES (1)`); len(got) != 1 || got[0] != "INSERT main.ops depth=0" {
		t.Fatalf("insert events = %v, want [INSERT main.ops depth=0]", got)
	}
	// DDL reports nothing: the schema op's declaration is never checked
	// against a CREATE, and an unrecorded DDL can only make the audit
	// quieter, never wrong about a row change.
	beforeDDL := len(events)
	run("create", `CREATE TABLE ddl (id INTEGER PRIMARY KEY)`)
	if len(events) != beforeDDL {
		t.Fatalf("DDL fired hook events: %v", events[beforeDDL:])
	}
	// A trigger's own row change is reported too (depth > 0, on the table
	// the trigger wrote): the audit sees through triggers without a
	// static trigger map.
	run("trigger", `CREATE TRIGGER trg AFTER INSERT ON ops BEGIN UPDATE ops SET id = id WHERE id = NEW.id; END;`)
	got := run("insert-under-trigger", `INSERT INTO ops (id) VALUES (3)`)
	want := []string{"INSERT main.ops depth=0", "UPDATE main.ops depth=1"}
	if len(got) != len(want) {
		t.Fatalf("under-trigger events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("under-trigger events = %v, want %v", got, want)
		}
	}
	run("drop-trigger", `DROP TRIGGER trg`)

	// The hook is per connection: a write on another handle never reaches
	// it — which is why the audit pins the batch's own connection instead
	// of trusting the pool.
	other := newReader(t, dsn)
	before := len(events)
	if _, err := other.ExecContext(context.Background(), `INSERT INTO ops (id) VALUES (4)`); err != nil {
		t.Fatalf("other handle write: %v", err)
	}
	if len(events) != before {
		t.Fatalf("another handle's write fired the hook: %v", events[before:])
	}
	// And it PERSISTS on the pooled connection after the checkout is
	// released: a later write through the pool still fires, which is why
	// collection only happens inside an Apply's window.
	if err := conn.Close(); err != nil {
		t.Fatalf("conn close: %v", err)
	}
	before = len(events)
	if _, err := db.ExecContext(context.Background(), `INSERT INTO ops (id) VALUES (5)`); err != nil {
		t.Fatalf("pooled write: %v", err)
	}
	if len(events) != before+1 {
		t.Fatalf("post-release pool write events = %v, want exactly one", events[before:])
	}
}
