package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestValidateReadOnlySQL is the console statement policy (layer 1):
// tokenizer-aware (a ';' inside a string literal is fine), single
// statement only, read-only leading keyword, no write verbs anywhere,
// PRAGMA limited to the read allowlist. This rejects BEFORE execution.
func TestValidateReadOnlySQL(t *testing.T) {
	ok := []string{
		"SELECT 1",
		"select * from matches",
		"SELECT 1;",                     // trailing terminator
		"SELECT 1; -- trailing comment", // ';' still the last token
		"SELECT ';' AS s",               // semicolon inside a string
		`SELECT "a;b" AS s`,             // semicolon inside a quoted ident
		"SELECT name FROM matches WHERE path LIKE '%;%'",
		"SELECT replace(path, 'a', 'b') FROM matches", // replace() function
		"WITH x AS (SELECT 1) SELECT * FROM x",
		"EXPLAIN SELECT * FROM matches",
		"PRAGMA table_info('matches')",
		"PRAGMA page_count",
		"(SELECT 1) UNION ALL SELECT 2",
		"", // handled below — empty is rejected, listed to keep intent clear
	}
	for _, q := range ok[:len(ok)-1] {
		if err := ValidateReadOnlySQL(q); err != nil {
			t.Errorf("ValidateReadOnlySQL(%q) = %v, want nil", q, err)
		}
	}
	bad := []struct{ q, want string }{
		{"", "empty statement"},
		{"   -- only a comment", "empty statement"},
		{"SELECT 1; DROP TABLE matches", "single statement"},
		{"SELECT 1; SELECT 2", "single statement"},
		{"SELECT 1;;", "single statement"},
		{";SELECT 1", "single statement"},
		{"INSERT INTO matches (path, sha256) VALUES ('x', 'y')", "insert"},
		{"UPDATE matches SET map = 'x'", "update"},
		{"DELETE FROM matches", "delete"},
		{"DROP TABLE matches", "drop"},
		{"CREATE TABLE evil (x)", "create"},
		{"ALTER TABLE matches ADD COLUMN x INT", "alter"},
		{"ATTACH DATABASE '/tmp/evil.db' AS evil", "attach"},
		{"DETACH evil", "detach"},
		{"VACUUM INTO '/tmp/out.db'", "vacuum"},
		{"REINDEX", "reindex"},
		{"ANALYZE", "analyze"},
		{"BEGIN", "begin"},
		{"COMMIT", "commit"},
		{"ROLLBACK", "rollback"},
		{"WITH x AS (SELECT 1) INSERT INTO matches SELECT 1", "insert"},
		{"EXPLAIN INSERT INTO matches VALUES (1)", "insert"},
		{"PRAGMA journal_mode=DELETE", "not allowed"},
		{"PRAGMA query_only=0", "not allowed"},
		{"PRAGMA user_version=9", "not allowed"},
		{"PRAGMA wal_checkpoint", "not allowed"},
		{"SELECT load_extension('x')", "load_extension"},
		{"SELECT writefile('/tmp/x', 'y')", "writefile"},
		{"SELECT 'unterminated", "unterminated"},
		{"DROP--comment\nTABLE matches", "drop"}, // verb after comment
	}
	for _, c := range bad {
		err := ValidateReadOnlySQL(c.q)
		if err == nil {
			t.Errorf("ValidateReadOnlySQL(%q) accepted, want error containing %q", c.q, c.want)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("ValidateReadOnlySQL(%q) = %v, want substring %q", c.q, err, c.want)
		}
	}
}

// TestHasParameters: the console's parameterized-statement detector is
// tokenizer-aware like the validator — `?`/`:name`/`@name`/`$name`
// outside literals and comments are markers; the same characters inside
// a string, a quoted identifier or a comment are text (a LIKE pattern
// must never be mistaken for a parameterized statement).
func TestHasParameters(t *testing.T) {
	markers := []string{
		"SELECT id FROM matches WHERE id = ?",
		"SELECT ? AS a, ? AS b",
		"SELECT id FROM matches WHERE id = :match_id",
		"SELECT id FROM matches WHERE id = @match_id",
		"SELECT id FROM matches WHERE id = $match_id",
		"SELECT ?1 AS a", // numbered marker
	}
	for _, q := range markers {
		if !HasParameters(q) {
			t.Errorf("HasParameters(%q) = false, want true", q)
		}
	}
	plain := []string{
		"SELECT 1",
		"SELECT 'a?b' AS s",
		`SELECT "a?b" AS s`,
		"SELECT path FROM matches WHERE path LIKE '%?%'",
		"SELECT replace(path, 'a?', 'b') FROM matches",
		"SELECT 1 -- ? and :name",
		"SELECT 1 /* ? :name @name */",
		"SELECT name FROM matches WHERE map = 'de_cache'", // '=' is not a marker
	}
	for _, q := range plain {
		if HasParameters(q) {
			t.Errorf("HasParameters(%q) = true, want false", q)
		}
	}
	// Malformed input is not this detector's report — the validator owns
	// that error (it lexes again and says what is wrong).
	if HasParameters("SELECT 'unterminated") {
		t.Error("HasParameters flagged an unterminated literal")
	}
}

// openROFileStore is openFileStore: Store.Close (its cleanup) releases
// the read-only handles too.
func openROFileStore(t *testing.T) *Store {
	t.Helper()
	s, _ := openFileStore(t)
	return s
}

// seedROData fills a little data through the write handle (test-internal)
// so rejection tests can prove tables stay intact.
func seedROData(t *testing.T, s *Store) (matches, events int) {
	t.Helper()
	for i := 0; i < 5; i++ {
		if _, err := s.db.Exec(
			`INSERT INTO matches (path, sha256, map, status) VALUES (?, ?, 'de_mirage', 'ready')`,
			"/x.dem", "sha-"+string(rune('a'+i)),
		); err != nil {
			t.Fatalf("seed match: %v", err)
		}
	}
	if _, err := s.db.Exec(
		`INSERT INTO events (match_id, seq, tick, kind) VALUES (1, 0, 100, 'kill')`,
	); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	insertKillCredit(t, s, 1, 0, 0, 0, 0, 0, "")
	return 5, 1
}

func roCount(t *testing.T, s *Store, table string) int {
	t.Helper()
	res, err := s.RunReadOnly("SELECT COUNT(*) FROM "+table, nil, 1, 5000)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return int(res.Rows[0][0].(int64))
}

// TestRunReadOnlyRejectsWrites: every write verb fails (layer 1) and the
// tables are untouched afterwards.
func TestRunReadOnlyRejectsWrites(t *testing.T) {
	s := openROFileStore(t) // validation runs before the RO handle opens
	matches, events := seedROData(t, s)

	writes := []string{
		"INSERT INTO matches (path, sha256) VALUES ('evil', 'evil')",
		"UPDATE matches SET map = 'pwned'",
		"DELETE FROM matches",
		"DELETE FROM events",
		"DROP TABLE matches",
		"CREATE TABLE pwned (x)",
		"ALTER TABLE matches ADD COLUMN pwned INT",
		"REPLACE INTO matches (id, path, sha256) VALUES (1, 'x', 'y')",
		"ATTACH DATABASE '" + filepath.Join(t.TempDir(), "evil.db") + "' AS evil",
		"VACUUM INTO '" + filepath.Join(t.TempDir(), "vac.db") + "'",
		"WITH x AS (SELECT 1) DELETE FROM events",
		"PRAGMA journal_mode=DELETE",
	}
	for _, q := range writes {
		if _, err := s.RunReadOnly(q, nil, 100, 5000); err == nil {
			t.Errorf("RunReadOnly(%q) succeeded, want rejection", q)
		}
	}
	if n := roCount(t, s, "matches"); n != matches {
		t.Errorf("matches rows = %d after write attempts, want %d", n, matches)
	}
	if n := roCount(t, s, "events"); n != events {
		t.Errorf("events rows = %d after write attempts, want %d", n, events)
	}
}

// TestRunReadOnlyConnectionIsImmutable exercises layer 2 directly: the
// handle's mode=ro + query_only connection refuses writes even when the
// validator is bypassed (mirrors roDSN — the handle itself is otherwise
// unreachable: roDB is unexported and RunReadOnly validates first).
func TestRunReadOnlyConnectionIsImmutable(t *testing.T) {
	s, path := openFileStore(t)
	seedROData(t, s)

	db, err := sql.Open("sqlite", roDSN(path))
	if err != nil {
		t.Fatalf("open ro: %v", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		t.Fatalf("ping ro: %v", err)
	}
	var qo int
	if err := db.QueryRow(`PRAGMA query_only`).Scan(&qo); err != nil || qo != 1 {
		t.Fatalf("query_only = %d (err %v), want 1", qo, err)
	}

	attempts := []string{
		"INSERT INTO matches (path, sha256) VALUES ('evil', 'evil')",
		"UPDATE matches SET map = 'pwned'",
		"DELETE FROM matches",
		"DROP TABLE events",
		"CREATE TABLE pwned (x)",
		"CREATE TEMP TABLE tpwned (x)",                                // query_only refuses temp writes
		"VACUUM INTO '" + filepath.Join(t.TempDir(), "vac2.db") + "'", // query_only refuses output writes
		"ATTACH DATABASE '" + filepath.Join(t.TempDir(), "evil2.db") + "' AS e; CREATE TABLE e.t (x)", // chained: script leg 2 fails
	}
	for _, q := range attempts {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("ro connection accepted %q, want SQLITE_READONLY", q)
		}
	}
	// Flipping query_only off does not help: mode=ro is enforced by the VFS.
	if _, err := db.Exec(`PRAGMA query_only=0`); err != nil {
		t.Fatalf("reset query_only: %v", err)
	}
	if _, err := db.Exec("INSERT INTO matches (path, sha256) VALUES ('evil', 'evil')"); err == nil {
		t.Error("ro connection wrote after query_only=0, mode=ro must still refuse")
	}
	// Reads work.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM matches`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("ro read matches = %d (err %v), want 5", n, err)
	}
}

// TestRunReadOnlyTimeout: the recursive-CTE bomb is interrupted server-side
// (driver progress handler + sqlite3_interrupt on ctx deadline — see the
// file doc of query_store.go) around the timeout, far under the +1 s slack.
// The slack is measured on the MINIMUM of three repetitions: the parallel
// suite saturates the box, and one sample of "500 ms wall-clock timeout +
// interrupt latency" can ride that contention; a genuinely broken or slow
// interrupt is slow on every repetition, so its minimum still busts the
// budget.
func TestRunReadOnlyTimeout(t *testing.T) {
	s := openROFileStore(t)
	const timeout = 500
	const reps = 3
	best := time.Duration(1<<63 - 1)
	samples := make([]string, reps)
	for i := 0; i < reps; i++ {
		start := time.Now()
		_, err := s.RunReadOnly(
			`WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c) SELECT COUNT(*) FROM c`,
			nil, 1, timeout,
		)
		el := time.Since(start)
		if err == nil {
			t.Fatalf("rep %d: CTE bomb completed, want timeout error", i+1)
		}
		if !strings.Contains(err.Error(), "timeout") {
			t.Errorf("rep %d: err = %v, want timeout message", i+1, err)
		}
		samples[i] = el.Round(time.Millisecond).String()
		if el < best {
			best = el
		}
	}
	if best > timeout+1000*time.Millisecond {
		t.Errorf("interrupt took %s at best of %d reps (%s), want ≤ %dms + 1s slack",
			best.Round(time.Millisecond), reps, strings.Join(samples, " "), timeout)
	}
	t.Logf("recursive-CTE bomb interrupted after %s (timeout %dms, best of %d reps: %s)",
		best.Round(time.Millisecond), timeout, reps, strings.Join(samples, " "))
}

// TestRunConsoleCancelInterruptsAndWordsTheFailure: the console's own
// path takes the CALLER's context (store.RunConsole), so cancelling it
// interrupts the recursive-CTE bomb server-side, promptly — the runaway
// statement's escape hatch, since this path sets no deadline of its own.
// The failure says "canceled" and never the timeout wording: no budget
// was ever set here, and a cancel is the caller's own action.
func TestRunConsoleCancelInterruptsAndWordsTheFailure(t *testing.T) {
	s := openROFileStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := s.RunConsole(ctx,
		`WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c) SELECT COUNT(*) FROM c`, nil)
	el := time.Since(start)
	if err == nil {
		t.Fatal("CTE bomb completed, want the canceled failure")
	}
	if !strings.Contains(err.Error(), "canceled") {
		t.Errorf("err = %v, want the canceled wording", err)
	}
	if strings.Contains(err.Error(), "timeout") {
		t.Errorf("err = %v, a cancel must never wear the timeout wording", err)
	}
	if el > 10*time.Second {
		t.Errorf("interrupt took %s, want the statement stopped promptly", el.Round(time.Millisecond))
	}
	t.Logf("recursive-CTE bomb canceled after %s", el.Round(time.Millisecond))
}

// TestRunReadOnlyRowCap: default cap 5000 semantics (here: explicit
// limits), Truncated only when more rows existed.
func TestRunReadOnlyRowCap(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)
	for i := 0; i < 50; i++ {
		if _, err := s.db.Exec(
			`INSERT INTO events (match_id, seq, tick, kind) VALUES (1, ?, ?, 'damage')`, i+1, 200+i,
		); err != nil {
			t.Fatalf("seed events: %v", err)
		}
	}
	total := roCount(t, s, "events") // 51

	res, err := s.RunReadOnly(`SELECT tick FROM events ORDER BY tick`, nil, 10, 5000)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(res.Rows) != 10 || !res.Truncated {
		t.Fatalf("rows = %d truncated = %v, want 10 + truncated", len(res.Rows), res.Truncated)
	}
	res, err = s.RunReadOnly(`SELECT tick FROM events ORDER BY tick`, nil, total, 5000)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(res.Rows) != total || res.Truncated {
		t.Fatalf("rows = %d truncated = %v, want all %d untruncated", len(res.Rows), res.Truncated, total)
	}
	// limit 0 → DefaultRowLimit (5000): plenty for these rows, no cap hit.
	// (A negative limit is the unbounded sentinel — the console's path.)
	res, err = s.RunReadOnly(`SELECT tick FROM events`, nil, 0, 5000)
	if err != nil || len(res.Rows) != total || res.Truncated {
		t.Fatalf("default limit run: rows=%d truncated=%v err=%v", len(res.Rows), res.Truncated, err)
	}
}

// TestRunReadOnlyReads: the console happy path — SELECT, strings carrying
// semicolons, PRAGMA from the read allowlist, and multi-row scan values.
func TestRunReadOnlyReads(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)

	res, err := s.RunReadOnly(`SELECT id, map FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if len(res.Columns) != 2 || res.Columns[0] != "id" || len(res.Rows) != 5 {
		t.Fatalf("columns=%v rows=%d", res.Columns, len(res.Rows))
	}
	if res.MS < 0 {
		t.Errorf("MS = %d", res.MS)
	}
	// Semicolon inside a literal passes validation and returns the value.
	res, err = s.RunReadOnly(`SELECT 'a;b' AS s`, nil, 10, 5000)
	if err != nil {
		t.Fatalf("literal semicolon: %v", err)
	}
	if v := res.Rows[0][0].(string); v != "a;b" {
		t.Errorf("value = %q, want a;b", v)
	}
	// Allowed PRAGMA returns rows.
	res, err = s.RunReadOnly(`PRAGMA table_info('matches')`, nil, 100, 5000)
	if err != nil {
		t.Fatalf("pragma: %v", err)
	}
	if len(res.Rows) < 20 {
		t.Errorf("table_info rows = %d, want the matches columns", len(res.Rows))
	}
}

// TestSchema: every user table with columns (pragma_table_info binding
// works), sqlite internals excluded, metrics present.
func TestSchema(t *testing.T) {
	s, _ := openFileStore(t)
	tables, err := s.Schema()
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	byName := map[string][]string{}
	for _, tb := range tables {
		if tb.Name == "sqlite_sequence" || strings.HasPrefix(tb.Name, "sqlite_") {
			t.Errorf("sqlite internal table %q leaked into schema", tb.Name)
		}
		for _, c := range tb.Columns {
			byName[tb.Name] = append(byName[tb.Name], c.Name)
		}
	}
	for _, want := range []string{"matches", "events", "rounds", "metrics", "query_history", "saved_queries", "plugins"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("schema missing table %q", want)
		}
	}
	if cols := byName["matches"]; !contains(cols, "map") || !contains(cols, "enc_messages") {
		t.Errorf("matches columns = %v, want map + enc_messages", cols)
	}
	if cols := byName["events"]; !contains(cols, "pos_x") || !contains(cols, "assisted_flash") {
		t.Errorf("events columns = %v, want pos_x + assisted_flash", cols)
	}
}

// TestQueryHistoryFIFO: append success + failure rows, cap at 100 newest,
// clear.
func TestQueryHistoryFIFO(t *testing.T) {
	s := openMem(t)
	for i := 0; i < 120; i++ {
		if err := s.AppendQueryHistory(modelsQueryHistory(i)); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	all, err := s.ListQueryHistory(0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != QueryHistoryCap {
		t.Fatalf("history len = %d, want %d", len(all), QueryHistoryCap)
	}
	if all[0].ID != 120 { // newest first
		t.Errorf("newest id = %d, want 120", all[0].ID)
	}
	// Trim keeps the NEWEST cap: oldest recorded id still present = 21.
	if all[len(all)-1].ID != 21 {
		t.Errorf("oldest kept id = %d, want 21", all[len(all)-1].ID)
	}
	if all[0].OK != (119%2 == 0) {
		t.Errorf("ok flag round-trip wrong: %+v", all[0])
	}
	// Page limit.
	page, err := s.ListQueryHistory(10)
	if err != nil || len(page) != 10 {
		t.Fatalf("page len = %d (err %v), want 10", len(page), err)
	}
	if err := s.ClearHistory(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if all, _ := s.ListQueryHistory(0); len(all) != 0 {
		t.Fatalf("history after clear = %d rows", len(all))
	}
}

// TestQueryHistoryDeleteOne pins the console's per-line Remove: one row
// goes, its neighbours and their newest-first order stay, and the FIFO
// trim still runs on append (deleting a line never wedges the cap).
func TestQueryHistoryDeleteOne(t *testing.T) {
	s := openMem(t)
	for i := 0; i < QueryHistoryCap+10; i++ {
		if err := s.AppendQueryHistory(modelsQueryHistory(i)); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	all, err := s.ListQueryHistory(0)
	if err != nil || len(all) != QueryHistoryCap {
		t.Fatalf("history len = %d (err %v), want the full cap", len(all), err)
	}
	victim := all[3].ID
	if err := s.DeleteQueryHistory(victim); err != nil {
		t.Fatalf("DeleteQueryHistory: %v", err)
	}
	after, err := s.ListQueryHistory(0)
	if err != nil || len(after) != QueryHistoryCap-1 {
		t.Fatalf("history after delete = %d rows (err %v), want %d", len(after), err, QueryHistoryCap-1)
	}
	for i, r := range after {
		if r.ID == victim {
			t.Errorf("deleted id %d still listed at %d", victim, i)
		}
		if i > 0 && r.ID >= after[i-1].ID {
			t.Errorf("order broken at %d: id %d follows %d, want strictly newest-first", i, r.ID, after[i-1].ID)
		}
	}
	// The FIFO trim still runs on the next appends: one row over the cap
	// is dropped from the OLD end, the cap holds, the deleted row stays
	// deleted and the newest row leads.
	for i := 0; i < 2; i++ {
		if err := s.AppendQueryHistory(modelsQueryHistory(QueryHistoryCap + 10 + i)); err != nil {
			t.Fatalf("append after delete %d: %v", i, err)
		}
	}
	trimmed, err := s.ListQueryHistory(0)
	if err != nil || len(trimmed) != QueryHistoryCap {
		t.Fatalf("history after refilled cap = %d rows (err %v), want %d", len(trimmed), err, QueryHistoryCap)
	}
	if trimmed[0].ID != int64(QueryHistoryCap+12) {
		t.Errorf("newest id = %d, want %d", trimmed[0].ID, QueryHistoryCap+12)
	}
	for _, r := range trimmed {
		if r.ID == victim {
			t.Error("deleted id resurrected by the trim")
		}
	}
	// Unknown id → ErrNotFound (the service maps it to a friendly message).
	if err := s.DeleteQueryHistory(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete unknown id err = %v, want ErrNotFound", err)
	}
}

// TestSavedQueries: unique names + CRUD + the description field +
// the update path (UpdateQuery: round-trip, colliding rename, unknown id).
func TestSavedQueries(t *testing.T) {
	s := openMem(t)
	q, err := s.SaveQuery("openings", "SELECT * FROM kill_tags WHERE kind = 'opening'", "opening kills by player")
	if err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}
	if q.ID == 0 || q.Name != "openings" || q.Description != "opening kills by player" || q.CreatedAt.IsZero() {
		t.Fatalf("saved = %+v", q)
	}
	if _, err := s.SaveQuery("openings", "SELECT 1", "dup"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("duplicate err = %v, want friendly uniqueness error", err)
	}
	if _, err := s.SaveQuery("second", "SELECT 2", "second row"); err != nil {
		t.Fatalf("SaveQuery: %v", err)
	}
	listPage, err := s.ListSavedQueriesPage("", "", 0)
	if err != nil || len(listPage.Rows) != 2 {
		t.Fatalf("list = %d (err %v), want 2", len(listPage.Rows), err)
	}
	list := listPage.Rows
	if list[0].Name != "openings" || list[1].Name != "second" { // name ASC
		t.Errorf("order = %q,%q", list[0].Name, list[1].Name)
	}
	if list[0].Description != "opening kills by player" {
		t.Errorf("description = %q, want the stored one (both reads carry the field)", list[0].Description)
	}

	// Update round-trip: SQL + description + name rewrite in place, the
	// created_at stamp untouched.
	up, err := s.UpdateQuery(models.SavedQueryRow{
		ID: q.ID, Name: "openings v2", Description: "fixed typo", SQL: "SELECT 2",
	})
	if err != nil {
		t.Fatalf("UpdateQuery: %v", err)
	}
	if up.Name != "openings v2" || up.Description != "fixed typo" || up.SQL != "SELECT 2" || !up.CreatedAt.Equal(q.CreatedAt) {
		t.Fatalf("updated = %+v, want rewritten fields and the original created_at", up)
	}
	// The paged read (the console's window) carries it too.
	page, err := s.ListSavedQueriesPage("", "", 0)
	if err != nil || len(page.Rows) != 2 {
		t.Fatalf("page = %d rows (err %v), want 2", len(page.Rows), err)
	}
	if page.Rows[0].Description != "fixed typo" {
		t.Errorf("paged description = %q, want the updated one", page.Rows[0].Description)
	}
	// A rename onto a DIFFERENT row's name → the same friendly error.
	if _, err := s.SaveQuery("taken", "SELECT 1", "d"); err != nil {
		t.Fatalf("SaveQuery(taken): %v", err)
	}
	if _, err := s.UpdateQuery(models.SavedQueryRow{ID: q.ID, Name: "taken", Description: "d", SQL: "SELECT 2"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("colliding update err = %v, want friendly uniqueness error", err)
	}
	// Unknown id → ErrNotFound.
	if _, err := s.UpdateQuery(models.SavedQueryRow{ID: 9999, Name: "x", Description: "d", SQL: "SELECT 1"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown id err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteQuery(q.ID); err != nil {
		t.Fatalf("DeleteQuery: %v", err)
	}
	if err := s.DeleteQuery(q.ID); err == nil {
		t.Error("second delete succeeded, want ErrNotFound")
	}
	if page, _ := s.ListSavedQueriesPage("", "", 0); len(page.Rows) != 2 {
		t.Fatalf("list after delete = %d, want 2 (openings v2 + taken)", len(page.Rows))
	}
}

// --- ListSavedQueriesPage (the console's keyset "Load more" window) ----
// The saved-list twin of listpaged_test.go's ListMatchesPage contract:
// windows tile the seeded name ASC order exactly (no name skipped
// or duplicated), the limit+1 probe flips HasNext at the exact boundary,
// and a cursor — including one whose row was DELETED — positions the next
// window (a name cursor is a position, not a row reference: no
// ErrNotFound, see store.ListSavedQueriesPage).

// seedSavedNames saves n queries named q00… in REVERSE insertion order,
// so saved id order is the opposite of name order — a walk that followed
// insertion/id order instead of ORDER BY name would fail these tests.
func seedSavedNames(t *testing.T, s *Store, n int) []string {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("q%02d", i)
	}
	for i := len(names) - 1; i >= 0; i-- {
		if _, err := s.SaveQuery(names[i], "SELECT "+names[i], "seed "+names[i]); err != nil {
			t.Fatalf("SaveQuery(%q): %v", names[i], err)
		}
	}
	return names
}

// walkSavedPage drains every window from afterName, returning each
// window's row count and the concatenated names in order. It fails the
// test on a runaway loop (a cursor that never advances would spin).
func walkSavedPage(t *testing.T, s *Store, afterName, q string, limit int) (sizes []int, names []string) {
	t.Helper()
	seen := 0
	for {
		page, err := s.ListSavedQueriesPage(afterName, q, limit)
		if err != nil {
			t.Fatalf("ListSavedQueriesPage(after=%q): %v", afterName, err)
		}
		sizes = append(sizes, len(page.Rows))
		for _, r := range page.Rows {
			names = append(names, r.Name)
		}
		if !page.HasNext {
			return sizes, names
		}
		if len(page.Rows) == 0 {
			t.Fatalf("window after=%q reported HasNext with no rows", afterName)
		}
		afterName = page.Rows[len(page.Rows)-1].Name
		if seen++; seen > 1000 {
			t.Fatalf("paging did not terminate after 1000 windows")
		}
	}
}

// pageNames is the window's names in row order.
func pageNames(p *models.SavedQueryPage) []string {
	names := make([]string, 0, len(p.Rows))
	for _, r := range p.Rows {
		names = append(names, r.Name)
	}
	return names
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestListSavedQueriesPageWindows seeds 45 saved queries inserted in
// REVERSE id order and pages through them at limit 20. The windows must
// tile the seeded name ASC order exactly — every name once, in
// reference order, window sizes 20/20/5 — because the keyset is the
// UNIQUE name itself (no id tie-break needed, and insertion order must
// not leak into the window order).
func TestListSavedQueriesPageWindows(t *testing.T) {
	s := openMem(t)
	want := seedSavedNames(t, s, 45)

	sizes, got := walkSavedPage(t, s, "", "", 20)
	if len(sizes) != 3 || sizes[0] != 20 || sizes[1] != 20 || sizes[2] != 5 {
		t.Errorf("window sizes = %v, want [20 20 5]", sizes)
	}
	if !sameStrings(got, want) {
		t.Errorf("paged names = %v, want the seeded name ASC order", got)
	}
	seen := map[string]int{}
	for _, n := range got {
		seen[n]++
	}
	for n, c := range seen {
		if c != 1 {
			t.Errorf("name %q appeared %d times across windows", n, c)
		}
	}
	if len(seen) != 45 {
		t.Errorf("paged %d distinct names, want 45", len(seen))
	}
}

// TestListSavedQueriesPageBoundaries pins the exact boundary: 50 rows
// (the default window) is ONE window with HasNext false (the limit+1
// probe found no row), 51 rows splits 50/1 with HasNext flipping
// correctly, and limit 0 selects ListSavedQueriesPageSize.
func TestListSavedQueriesPageBoundaries(t *testing.T) {
	s := openMem(t)
	seeded := seedSavedNames(t, s, ListSavedQueriesPageSize)

	page, err := s.ListSavedQueriesPage("", "", 0)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage: %v", err)
	}
	if len(page.Rows) != ListSavedQueriesPageSize || page.HasNext {
		t.Errorf("%d rows → %d rows, HasNext=%v; want %d, false",
			ListSavedQueriesPageSize, len(page.Rows), page.HasNext, ListSavedQueriesPageSize)
	}

	// The 51st row: the first window now reports a successor.
	if _, err := s.SaveQuery("q50", "SELECT q50", "seed q50"); err != nil {
		t.Fatalf("SaveQuery(q50): %v", err)
	}
	// q50 sorts after every seeded name, so the expected order is the
	// seeded names followed by it.
	full := append(append([]string(nil), seeded...), "q50")
	first, err := s.ListSavedQueriesPage("", "", ListSavedQueriesPageSize)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage(first): %v", err)
	}
	if len(first.Rows) != ListSavedQueriesPageSize || !first.HasNext {
		t.Fatalf("51 rows → first window %d rows, HasNext=%v; want %d, true",
			len(first.Rows), first.HasNext, ListSavedQueriesPageSize)
	}
	if got, want := pageNames(first), full[:ListSavedQueriesPageSize]; !sameStrings(got, want) {
		t.Errorf("first window = %v, want the first %d reference names %v", got, ListSavedQueriesPageSize, want)
	}
	cursor := first.Rows[len(first.Rows)-1].Name
	second, err := s.ListSavedQueriesPage(cursor, "", ListSavedQueriesPageSize)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage(second): %v", err)
	}
	if len(second.Rows) != 1 || second.HasNext {
		t.Errorf("51 rows → second window %d rows, HasNext=%v; want 1, false", len(second.Rows), second.HasNext)
	}
	if got, want := pageNames(second), full[ListSavedQueriesPageSize:]; !sameStrings(got, want) {
		t.Errorf("second window = %v, want the final reference name %v", got, want)
	}
}

// TestListSavedQueriesPageCursorPositions covers a cursor into the
// middle of the list, a cursor at the very last row (empty window,
// HasNext false — never an error), and — the deliberate divergence from
// ListMatchesPage's id cursor — a cursor whose row was DELETED: a name
// is a POSITION in the order, so the window still lands exactly after
// that name instead of failing with ErrNotFound.
func TestListSavedQueriesPageCursorPositions(t *testing.T) {
	s := openMem(t)
	full := seedSavedNames(t, s, 25)

	// Cursor at the 10th name in order → the remaining 15.
	page, err := s.ListSavedQueriesPage(full[9], "", 50)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage(mid): %v", err)
	}
	if len(page.Rows) != 15 || page.HasNext {
		t.Errorf("mid cursor → %d rows, HasNext=%v; want 15, false", len(page.Rows), page.HasNext)
	}
	if got, want := pageNames(page), full[10:]; !sameStrings(got, want) {
		t.Errorf("mid cursor rows = %v, want the 15 names after the cursor %v", got, want)
	}

	// Cursor at the last row → an empty window, no successor.
	last := full[len(full)-1]
	page, err = s.ListSavedQueriesPage(last, "", 50)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage(end): %v", err)
	}
	if len(page.Rows) != 0 || page.HasNext {
		t.Errorf("end cursor → %d rows, HasNext=%v; want 0, false", len(page.Rows), page.HasNext)
	}
	if page.Rows == nil {
		t.Error("empty window rows = nil, want an empty (non-nil) slice for the JSON []")
	}

	// A cursor row that was deleted: the position still stands.
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM saved_queries WHERE name = ?`, full[9]).Scan(&id); err != nil {
		t.Fatalf("lookup cursor id: %v", err)
	}
	if err := s.DeleteQuery(id); err != nil {
		t.Fatalf("DeleteQuery: %v", err)
	}
	page, err = s.ListSavedQueriesPage(full[9], "", 50)
	if err != nil {
		t.Fatalf("ListSavedQueriesPage(deleted cursor): %v", err)
	}
	if got, want := pageNames(page), full[10:]; !sameStrings(got, want) {
		t.Errorf("deleted cursor rows = %v, want the same 15 names after the position %v", got, want)
	}
}

// TestListSavedQueriesPageSearch pins the console's saved-list search:
// the needle narrows the window by name, description OR statement (the
// case-insensitive substring LIKE the library's other searches use), an
// empty needle is no filter at all, a needle that matches nothing is an
// empty window (never an error), and the keyset cursor keeps tiling the
// FILTERED order — HasNext and every window boundary answer against the
// narrowed set.
func TestListSavedQueriesPageSearch(t *testing.T) {
	s := openMem(t)
	// Each row carries the needle in exactly one searchable column.
	for _, q := range []struct{ name, sql, desc string }{
		{"openings", "SELECT 1", "opening kills by player"},
		{"trades", "SELECT * FROM match_trade_opps", "trade opportunities"},
		{"utility", "SELECT * FROM utility_events", "flash assists by side"},
	} {
		if _, err := s.SaveQuery(q.name, q.sql, q.desc); err != nil {
			t.Fatalf("SaveQuery(%q): %v", q.name, err)
		}
	}
	for _, c := range []struct{ needle, want string }{
		{"open", "openings"},          // the name
		{"OPEN", "openings"},          // case-insensitive, like the library search
		{"opportunit", "trades"},      // the description
		{"utility_events", "utility"}, // the statement
	} {
		page, err := s.ListSavedQueriesPage("", c.needle, 0)
		if err != nil {
			t.Fatalf("search %q: %v", c.needle, err)
		}
		if got := pageNames(page); len(got) != 1 || got[0] != c.want || page.HasNext {
			t.Errorf("search %q = %v (HasNext %v), want exactly [%s]", c.needle, got, page.HasNext, c.want)
		}
	}
	// No needle: every row, exactly as the unfiltered list.
	page, err := s.ListSavedQueriesPage("", "", 0)
	if err != nil || len(page.Rows) != 3 {
		t.Fatalf("empty needle = %d rows (err %v), want 3", len(page.Rows), err)
	}
	// A needle that matches nothing: an empty window, no successor, and a
	// non-nil Rows slice for the JSON [].
	page, err = s.ListSavedQueriesPage("", "no such saved query", 0)
	if err != nil || len(page.Rows) != 0 || page.HasNext {
		t.Fatalf("miss = %d rows, HasNext=%v (err %v), want an empty window", len(page.Rows), page.HasNext, err)
	}
	if page.Rows == nil {
		t.Error("miss rows = nil, want an empty (non-nil) slice for the JSON []")
	}
	// The cursor tiles the FILTERED order: five more rows carry a second
	// needle in their description, windows of 2 over it are 2/2/1 and name
	// every carrying row once, in name ASC order — the three rows above
	// carry no part of that needle and never appear.
	want := []string{"w0", "w1", "w2", "w3", "w4"} // name ASC, whatever the insertion order
	for i := 4; i >= 0; i-- {                      // saved in REVERSE name order, like seedSavedNames
		name := fmt.Sprintf("w%d", i)
		if _, err := s.SaveQuery(name, "SELECT 1", "a windowed needle"); err != nil {
			t.Fatalf("SaveQuery(%q): %v", name, err)
		}
	}
	sizes, got := walkSavedPage(t, s, "", "windowed", 2)
	if len(sizes) != 3 || sizes[0] != 2 || sizes[1] != 2 || sizes[2] != 1 {
		t.Errorf("filtered window sizes = %v, want [2 2 1]", sizes)
	}
	if !sameStrings(got, want) {
		t.Errorf("filtered paged names = %v, want the carrying rows %v", got, want)
	}
}

// modelsQueryHistory builds history rows for the FIFO test.
func modelsQueryHistory(i int) models.QueryHistoryRow {
	return models.QueryHistoryRow{
		SQL:  fmt.Sprintf("SELECT %d", i),
		MS:   int64(i),
		Rows: i,
		OK:   i%2 == 0,
	}
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// TestStoreCloseReleasesReadOnlyHandles: the console's and the metric
// path's read-only handles are both opened by live reads and both closed
// by Store.Close — none outlives the store.
func TestStoreCloseReleasesReadOnlyHandles(t *testing.T) {
	s, _ := openFileStore(t)
	if _, err := s.RunReadOnly(`SELECT 1`, nil, 1, 0); err != nil {
		t.Fatalf("RunReadOnly: %v", err)
	}
	if _, err := s.QueryMetric(t.Context(), `SELECT 1`, nil); err != nil {
		t.Fatalf("QueryMetric: %v", err)
	}
	var handles []*sql.DB
	for _, side := range []*sync.Map{&roHandles, &metricROHandles} {
		h, ok := side.Load(s)
		if !ok {
			t.Fatal("a live read opened no read-only handle")
		}
		handles = append(handles, h.(*sql.DB))
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, side := range []*sync.Map{&roHandles, &metricROHandles} {
		if _, ok := side.Load(s); ok {
			t.Error("Close left a read-only handle registered")
		}
	}
	for i, h := range handles {
		if err := h.Ping(); err == nil {
			t.Errorf("read-only handle %d still open after Close", i)
		}
	}
}
