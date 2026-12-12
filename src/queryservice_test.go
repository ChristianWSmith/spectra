package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// newQueryService opens an in-memory store and returns a bare
// QueryService (the save/update paths never touch the app handle).
func newQueryService(t *testing.T) *QueryService {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &QueryService{st: st}
}

// TestSaveQueryRequiresNameAndDescription pins the save-side validation
// split: saving needs name AND description (plus SQL) — all trimmed, all
// server-side (the check a frontend cannot bypass). The Run path is
// untouched by construction: Run takes raw SQL only and never reads
// either field.
func TestSaveQueryRequiresNameAndDescription(t *testing.T) {
	s := newQueryService(t)

	cases := []struct {
		name, sql, desc string
		want            string
	}{
		{"", "SELECT 1", "d", "query name is required"},
		{"   ", "SELECT 1", "d", "query name is required"},
		{"q", "SELECT 1", "", "query description is required"},
		{"q", "SELECT 1", "   ", "query description is required"},
		{"q", "", "d", "SQL is required"},
		{"q", "  ", "d", "SQL is required"},
	}
	for _, c := range cases {
		if _, err := s.SaveQuery(c.name, c.sql, c.desc); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("SaveQuery(%q,%q,%q) err = %v, want %q", c.name, c.sql, c.desc, err, c.want)
		}
	}

	// Happy path: trimmed values land in the row.
	q, err := s.SaveQuery("  openings  ", "SELECT 1", "  first bloods  ")
	if err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}
	if q.Name != "openings" || q.Description != "first bloods" {
		t.Errorf("stored = %+v, want trimmed name and description", q)
	}
	// An insert whose name duplicates an existing row keeps the friendly
	// uniqueness error.
	if _, err := s.SaveQuery("openings", "SELECT 2", "d"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("duplicate err = %v, want friendly uniqueness error", err)
	}
}

// TestUpdateQueryServiceFlow pins the update path: an existing row's
// SQL/description/name can be rewritten (the typo fix INSERT-only save
// could never do), the same required-field validation applies, a name
// colliding with a DIFFERENT row errors friendly, and an unknown id
// reports the friendly not-found message (store.ErrNotFound mapped).
func TestUpdateQueryServiceFlow(t *testing.T) {
	s := newQueryService(t)

	q, err := s.SaveQuery("openings", "SELECT 1", "wrong wording")
	if err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}

	// Validation mirrors SaveQuery — an update can never blank a field.
	for _, c := range []struct {
		name, sql, desc, want string
	}{
		{"", "SELECT 1", "d", "query name is required"},
		{"q", "SELECT 1", " ", "query description is required"},
		{"q", " ", "d", "SQL is required"},
	} {
		if _, err := s.UpdateQuery(q.ID, c.name, c.sql, c.desc); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("UpdateQuery(%q,%q,%q) err = %v, want %q", c.name, c.sql, c.desc, err, c.want)
		}
	}

	// Round-trip: correct the wording + the SQL, same id.
	up, err := s.UpdateQuery(q.ID, "openings", "SELECT 2", "fixed description")
	if err != nil {
		t.Fatalf("UpdateQuery: %v", err)
	}
	if up.ID != q.ID || up.Description != "fixed description" || up.SQL != "SELECT 2" {
		t.Fatalf("updated = %+v, want the rewritten row", up)
	}
	page, err := s.ListSavedQueriesPage("", "", 0)
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Description != "fixed description" {
		t.Fatalf("page = %+v (err %v), want the updated row", page, err)
	}

	// A name colliding with a DIFFERENT row → friendly uniqueness error.
	if _, err := s.SaveQuery("taken", "SELECT 3", "other"); err != nil {
		t.Fatalf("SaveQuery(taken): %v", err)
	}
	if _, err := s.UpdateQuery(q.ID, "taken", "SELECT 2", "d"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("colliding update err = %v, want friendly uniqueness error", err)
	}

	// Unknown id → the friendly not-found message (not a raw ErrNotFound).
	if _, err := s.UpdateQuery(9999, "x", "SELECT 1", "d"); err == nil || !strings.Contains(err.Error(), "no saved query with id") {
		t.Errorf("unknown-id err = %v, want friendly not-found message", err)
	}
	if _, err := s.UpdateQuery(9999, "x", "SELECT 1", "d"); errors.Is(err, store.ErrNotFound) {
		t.Errorf("service leaked raw store.ErrNotFound: %v", err)
	}
}

// TestDeleteHistoryServiceFlow pins the console's per-line Remove: a
// recorded line deletes through the store the service wraps (the list
// drops it), and an unknown id reports the friendly not-found message —
// never the raw store.ErrNotFound (the pattern DeleteQuery/UpdateQuery
// pin above).
func TestDeleteHistoryServiceFlow(t *testing.T) {
	s := newQueryService(t)

	// A recorded run — history is written by the session on every Run
	// (session.Run appends success OR failure); the row itself is the
	// store's contract, exercised in query_store_test.go.
	if err := s.st.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", MS: 2, Rows: 1, OK: true}); err != nil {
		t.Fatalf("AppendQueryHistory: %v", err)
	}
	list, err := s.ListHistory(0)
	if err != nil || len(list) != 1 {
		t.Fatalf("history = %d rows (err %v), want 1", len(list), err)
	}
	if err := s.DeleteHistory(list[0].ID); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
	if list, err := s.ListHistory(0); err != nil || len(list) != 0 {
		t.Errorf("history after delete = %d rows (err %v), want 0", len(list), err)
	}

	// Unknown id → the friendly message, and the raw sentinel stays
	// wrapped inside the service.
	if err := s.DeleteHistory(9999); err == nil || !strings.Contains(err.Error(), "no query history entry with id") {
		t.Errorf("unknown-id err = %v, want friendly not-found message", err)
	}
	if err := s.DeleteHistory(9999); errors.Is(err, store.ErrNotFound) {
		t.Errorf("service leaked raw store.ErrNotFound: %v", err)
	}
}

// --- The console's run registry: one run at a time, cancelable -------------

// consoleRunForever is the runaway statement the Cancel exists to stop: a
// read-only recursive-CTE bomb that never finishes on its own (the shape
// the console's own interrupt path is proven against in
// store.TestRunReadOnlyTimeout). Single statement, no parameters.
const consoleRunForever = `WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c) SELECT COUNT(*) FROM c`

// newFileQueryService opens a FILE-backed store for a console run: the
// console's read-only connection refuses an in-memory database (store's
// roDB), so the run path needs a file. The save/update flows above use
// newQueryService (in-memory) — they never run a statement.
func newFileQueryService(t *testing.T) *QueryService {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "console.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	return &QueryService{st: st}
}

// waitForRunRegistered blocks until the run has claimed the registry's
// single slot — the state from which CancelQuery reaches it — and fails
// the test if it never does.
func waitForRunRegistered(t *testing.T, s *QueryService) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		s.runMu.Lock()
		registered := s.runCancel != nil
		s.runMu.Unlock()
		if registered {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the console run never registered for cancel")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestQueryServiceCancelInterruptsRunningRun: the escape hatch end to end
// through the service — a runaway statement is registered for cancel
// while it runs, CancelQuery interrupts it promptly, the run comes back
// with the canceled failure in QueryResult.Err (never the timeout
// wording: this path sets no deadline), and the slot it held is released.
func TestQueryServiceCancelInterruptsRunningRun(t *testing.T) {
	s := newFileQueryService(t)

	done := make(chan models.QueryResult, 1)
	go func() {
		res, err := s.Run(consoleRunForever)
		if err != nil {
			res.Err = err.Error() // Run's contract: failures ride Err; keep the goroutine honest
		}
		done <- res
	}()
	waitForRunRegistered(t, s)
	// The slot is claimed before the statement starts: a beat lets the
	// bomb get INTO execution, so the cancel interrupts a RUNNING
	// statement — the case the shared read-only handle needs.
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	s.CancelQuery()
	select {
	case res := <-done:
		el := time.Since(start)
		if !strings.Contains(res.Err, "canceled") {
			t.Fatalf("canceled run = %q, want the canceled failure", res.Err)
		}
		if strings.Contains(res.Err, "timeout") {
			t.Errorf("canceled run = %q, a cancel must never wear the timeout wording", res.Err)
		}
		if el > 10*time.Second {
			t.Errorf("cancel returned after %s, want the statement stopped promptly", el.Round(time.Millisecond))
		}
		t.Logf("console run canceled after %s", el.Round(time.Millisecond))
	case <-time.After(15 * time.Second):
		t.Fatal("the canceled run did not return — the statement still holds the read-only handle")
	}

	// The run released its slot on the way out: a cancel with nothing in
	// flight is a no-op (the button is only shown while a run runs).
	s.CancelQuery()
	s.runMu.Lock()
	held := s.runCancel != nil
	s.runMu.Unlock()
	if held {
		t.Error("the run slot is still held after the run settled")
	}
}

// TestQueryServiceRefusesASecondRunWhileOneIsRunning: one console run at
// a time (the shared read-only handle takes one statement): a second Run
// during an in-flight run answers the refusal as an error RESULT and
// never reaches the statement, so it can neither queue behind the first
// nor overwrite the cancel slot the first run still needs.
func TestQueryServiceRefusesASecondRunWhileOneIsRunning(t *testing.T) {
	s := newFileQueryService(t)

	done := make(chan models.QueryResult, 1)
	go func() {
		res, err := s.Run(consoleRunForever)
		if err != nil {
			res.Err = err.Error()
		}
		done <- res
	}()
	waitForRunRegistered(t, s)

	res, err := s.Run(`SELECT 1`)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if !strings.Contains(res.Err, "already running") {
		t.Errorf("second Run = %+v, want the in-flight refusal", res)
	}
	if res.RowCount != 0 || len(res.Columns) != 0 {
		t.Errorf("second Run answered %d rows / %v, want none: it never ran", res.RowCount, res.Columns)
	}

	// The first run still owns the slot, so its cancel reaches it.
	s.CancelQuery()
	select {
	case first := <-done:
		if !strings.Contains(first.Err, "canceled") {
			t.Errorf("first run = %q, want the canceled failure", first.Err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the first run did not return after its cancel")
	}
}
