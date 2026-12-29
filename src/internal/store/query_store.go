package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the persistence surface: the read-only SQL console
// session (PRD §5.17) plus query_history / saved_queries CRUD.
//
// Console safety is layered, in execution order:
//
//  1. ValidateReadOnlySQL rejects multi-statement input, write verbs and
//     non-read PRAGMAs BEFORE anything reaches SQLite (the driver would
//     otherwise happily run a script).
//  2. RunReadOnly executes on a SEPARATE connection opened
//     `file:<path>?mode=ro&_pragma=query_only(1)` — the VFS refuses every
//     page write to the main file and query_only refuses writes on the
//     connection (temp/attached schemas), so no statement can mutate data
//     even if (1) were bypassed. The write connection is never used here.
//  3. A context deadline or cancel is enforced server-side: modernc.org/sqlite v1.64
//     installs sqlite3_progress_handler (every 1000 VM steps) plus
//     sqlite3_interrupt when the context is done, so a runaway statement
//     (e.g. a recursive-CTE bomb) is interrupted during its FIRST
//     execution step — the step where aggregates/sorts/CTEs actually run.
//     Driver caveat, documented honestly: the driver tears the progress
//     handler down when the first step returns rows, so stepping that
//     happens LATER during row iteration is not server-side interruptible;
//     iteration is bounded instead by the row cap and a per-row ctx check.
//  4. Row cap (bounded reads only): a read through RunReadOnly stops at
//     `limit` rows (Truncated set when more existed), so a wide result
//     can never flood the frontend grid.
//
// The console itself runs UNBOUNDED (RunConsole below): no row cap and
// no deadline — the owner's ruling for the console path (2026-12-11).
// Its escape hatch for a runaway statement is CANCELLATION: RunConsole
// takes the caller's context, so the console service's run registry
// (queryservice.go, CancelQuery) interrupts the statement through layer
// 3's interrupt and the per-row check, and the failure is worded as a
// cancel (ctxErr below), never as a timeout. Layers 3 and 4 stay for
// bounded callers: RunReadOnly applies them by default and takes an
// explicit unbounded sentinel (below) for the console's and the
// component reads' unbounded asks, so every production read runs on one
// path (runRO).
//
// The write-side history/saved-query tables live on the normal handle —
// only query RESULTS are read-only.

const (
	// DefaultRowLimit is the bounded read's row cap (RunReadOnly's default
	// when a caller passes no limit). The console itself runs unbounded —
	// RunConsole passes no cap.
	DefaultRowLimit = 5000
	// DefaultTimeoutMS is the bounded read's statement timeout (5 s),
	// RunReadOnly's default when a caller passes none. The console runs
	// with no deadline (RunConsole).
	DefaultTimeoutMS = 5000
	// QueryHistoryCap is the history FIFO depth (newest kept).
	QueryHistoryCap = 100
)

// roHandles maps a *Store to its lazily-opened read-only handle. The
// Store struct lives in store.go (owned elsewhere) so the handle cannot be
// a struct field; the side table keyed by pointer gives the same
// lazily-once-per-store behavior. Store.Close releases it (via CloseRO).
var roHandles sync.Map // *Store -> *sql.DB

// ROResult is one read-only execution result (row-major, JSON-scalar
// values: int64/float64/string/nil).
type ROResult struct {
	Columns   []string
	Rows      [][]any
	MS        int64
	Truncated bool
}

// roDSN builds the read-only connection string: SQLite's own mode=ro (the
// VFS refuses every page write to this file) plus query_only (writes on
// the connection — temp/attached schemas — fail too) and a busy timeout
// for WAL coordination with the write handle. A Windows drive path gets
// forward slashes and a leading one, which keeps "C:" out of the URI's
// authority (file:///C:/...): SQLite refuses it there.
func roDSN(absPath string) string {
	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := &url.URL{
		Scheme:   "file",
		Path:     slashPath,
		RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)",
	}
	return u.String()
}

// roDB returns (creating once) the read-only handle for this store. The
// database path is recovered from the open write connection
// (PRAGMA database_list); in-memory stores have no file to reopen and are
// rejected with a clear error.
func (s *Store) roDB() (*sql.DB, error) {
	return s.openRO(&roHandles, 1)
}

// openRO returns (creating once) a read-only handle recorded in handles,
// with at most maxOpen connections (0 = unbounded). Every read-only
// handle shares roDSN — the console's and the metric path's differ only
// in pool size and in what runs on them.
func (s *Store) openRO(handles *sync.Map, maxOpen int) (*sql.DB, error) {
	if h, ok := handles.Load(s); ok {
		return h.(*sql.DB), nil
	}
	var (
		seq  int
		name string
		file string
	)
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		return nil, fmt.Errorf("couldn't open the read-only connection: %w", err)
	}
	if file == "" {
		return nil, errors.New("a read-only session requires a file-backed database")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, fmt.Errorf("couldn't open the read-only connection: %w", err)
	}
	db, err := sql.Open("sqlite", roDSN(abs))
	if err != nil {
		return nil, fmt.Errorf("couldn't open the read-only connection: %w", err)
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("couldn't open the read-only connection: %w", err)
	}
	if actual, loaded := handles.LoadOrStore(s, db); loaded {
		_ = db.Close() // lost the race; the stored handle wins
		return actual.(*sql.DB), nil
	}
	return db, nil
}

// CloseRO releases this store's read-only handles — the console's, the
// metric path's and the read pool's. Store.Close calls it, so it is
// needed only to drop the read-only handles while the store stays open.
// Safe to call when never opened.
func (s *Store) CloseRO() error {
	var first error
	for _, handles := range []*sync.Map{&roHandles, &metricROHandles, &readHandles} {
		if h, ok := handles.LoadAndDelete(s); ok {
			if err := h.(*sql.DB).Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// unbounded is RunReadOnly's sentinel for "NO row cap and NO deadline":
// 0 still means "use the default", a positive value is an explicit cap
// or timeout, and this negative value turns both off — the console's and
// the component reads' unbounded ask, routed through the one exported
// execution entry instead of around it.
const unbounded = -1

// RunReadOnly validates and executes one statement on the read-only
// connection (layers 1–4 above; see file doc). It is the ONE exported
// entry of the bounded ladder: limit > 0 caps at limit, limit 0 uses
// DefaultRowLimit (the bounded default), limit < 0 runs with NO cap
// (unbounded); timeoutMS follows the same ladder (> 0 a deadline, 0
// DefaultTimeoutMS, < 0 none). It builds its own context from that
// ladder; the console's path (RunConsole) instead takes the caller's
// context, so its run can be cancelled — both run the one runRO body.
// RunReadOnly and ReadUnbounded take the sentinel — the component reads
// are unbounded by ruling (2026-12-11). Errors are returned unwrapped
// from the driver/ctx (message includes the timeout on a deadline, or
// says "canceled" on a cancel); MS always reports the wall time spent.
func (s *Store) RunReadOnly(q string, args []any, limit, timeoutMS int) (ROResult, error) {
	if err := ValidateReadOnlySQL(q); err != nil {
		return ROResult{}, err
	}
	if limit == 0 {
		limit = DefaultRowLimit
	}
	if timeoutMS == 0 {
		timeoutMS = DefaultTimeoutMS
	}
	ctx := context.Background()
	if timeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
		defer cancel()
	}
	return s.runRO(ctx, q, args, limit, timeoutMS)
}

// RunConsole is the SQL console's execution path: the stored-value gate
// (ValidateConsoleReadSQL) first — a statement naming metric_values,
// metric_runs or metric_deps is refused before execution. The console
// reads metric values only through metric('name'), which
// expandConsoleMetrics rewrites to the fresh read (the read gate runs
// first). The statement then runs on runRO with NO row cap and NO
// deadline — the owner's ruling for the console path (2026-12-11) — and
// with the CALLER'S context, which is the console's escape hatch: the
// service's run registry (queryservice.go, CancelQuery) cancels it, the
// driver interrupts the statement server-side and the failure comes back
// worded as a cancel (ctxErr). RunReadOnly stays ungated for its other
// callers: the metric engine and its tests read the stored tables
// through it.
func (s *Store) RunConsole(ctx context.Context, q string, args []any) (ROResult, error) {
	if err := ValidateConsoleReadSQL(q); err != nil {
		return ROResult{}, err
	}
	expanded, err := s.expandConsoleMetrics(q)
	if err != nil {
		return ROResult{}, err
	}
	return s.runRO(ctx, expanded, args, unbounded, unbounded)
}

// ReadUnbounded validates and executes one statement on the same
// read-only connection as RunReadOnly (layers 1–2), with NO row cap and
// NO timeout (RunReadOnly's unbounded sentinel): the user-component
// read path (`query(sql)` in the component read API). The component gate
// (ValidateComponentReadSQL) refuses the stored-value tables, so a
// component reads metric values only through metric(...). The console
// (RunConsole) runs the same unbounded shape behind its own gate.
// Truncated is never set.
func (s *Store) ReadUnbounded(q string, args []any) (ROResult, error) {
	if err := ValidateComponentReadSQL(q); err != nil {
		return ROResult{}, err
	}
	return s.RunReadOnly(q, args, unbounded, unbounded)
}

// runRO is the one execution body behind RunReadOnly, RunConsole and
// ReadUnbounded: limit ≤0 means no row cap; timeoutMS only words a
// deadline failure and is 0 when ctx carries no deadline (a cancel is
// worded by ctxErr regardless of it). The statement is already validated.
func (s *Store) runRO(ctx context.Context, q string, args []any, limit, timeoutMS int) (ROResult, error) {
	// The one fence for every read-only surface routed through here —
	// RunReadOnly, the console's RunConsole and the component reads' //
	// ReadUnbounded — before the statement touches its own handle
	// (plan 4.3; internal/query's session reaches it through RunConsole).
	if err := s.Fence(ctx, sqlTables(q)...); err != nil {
		return ROResult{}, err
	}
	db, err := s.roDB()
	if err != nil {
		return ROResult{}, err
	}
	start := time.Now()
	elapsed := func() int64 { return time.Since(start).Milliseconds() }

	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return ROResult{MS: elapsed()}, roErr(err, ctx, timeoutMS)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return ROResult{MS: elapsed()}, roErr(err, ctx, timeoutMS)
	}
	out := ROResult{Columns: cols}
	for rows.Next() {
		if cerr := ctx.Err(); cerr != nil {
			return ROResult{MS: elapsed()}, ctxErr(cerr, timeoutMS)
		}
		if limit > 0 && len(out.Rows) >= limit {
			out.Truncated = true // one row beyond the cap was fetched and discarded
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return ROResult{MS: elapsed()}, roErr(err, ctx, timeoutMS)
		}
		for i, v := range vals {
			vals[i] = normValue(v)
		}
		out.Rows = append(out.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return ROResult{MS: elapsed()}, roErr(err, ctx, timeoutMS)
	}
	out.MS = elapsed()
	return out, nil
}

// errQueryCanceled is the failure a CANCELED read-only statement reports:
// the console's Cancel button (queryservice.go's run registry) or any
// other caller cancelling the context the statement runs under. It is
// the caller's own action, so it never wears the timeout wording below —
// that would name a deadline no console run ever had. User-facing copy
// (the console's error row): domain words, no package prefix.
var errQueryCanceled = errors.New("the query was canceled")

// ctxErr words a context failure of a read-only statement: a cancel
// reports errQueryCanceled ("canceled"), a deadline keeps the timeout
// message with its budget in ms.
func ctxErr(err error, timeoutMS int) error {
	if errors.Is(err, context.Canceled) {
		return errQueryCanceled
	}
	return fmt.Errorf("the query exceeded the %d ms timeout: %w", timeoutMS, err)
}

// roErr distinguishes deadline/cancel failures from SQL failures.
func roErr(err error, ctx context.Context, timeoutMS int) error {
	if ctx.Err() != nil {
		return ctxErr(ctx.Err(), timeoutMS)
	}
	return fmt.Errorf("couldn't run the query: %w", err)
}

// normValue converts driver values to JSON scalars: []byte → string,
// time.Time → RFC3339Nano (the console grid contract is numbers/strings/
// nil — models.QueryResult).
func normValue(v any) any {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case time.Time:
		return t.Format(time.RFC3339Nano)
	}
	return v
}

// readOnlyForbidden are identifier tokens rejected anywhere in a console
// statement (tokenizer-aware: a 'delete' string literal is fine, the
// ident delete is not). `replace` is handled separately because it is also
// a SQLite string function.
var readOnlyForbidden = map[string]bool{
	"insert": true, "update": true, "delete": true, "drop": true,
	"create": true, "alter": true, "attach": true, "detach": true,
	"vacuum": true, "reindex": true, "analyze": true, "replace": true,
	"begin": true, "commit": true, "rollback": true, "savepoint": true,
	"release": true, "load_extension": true, "writefile": true,
	"readfile": true,
}

// readOnlyLeading are the only permitted first keywords (after any leading
// '(' for parenthesized selects). Write forms never start these and the
// forbidden-verb scan above covers `WITH ... INSERT` as well.
var readOnlyLeading = map[string]bool{
	"select": true, "with": true, "explain": true, "pragma": true,
	"values": true,
}

// readOnlyPragmas whitelists PRAGMA names whose every form is read-only or
// connection-local (table browse, compile options, integrity checks,
// busy/cache/mmap settings). Mutating pragmas (journal_mode, query_only,
// user_version, writable_schema, wal_checkpoint, optimize, …) are absent by
// construction — they are rejected by name.
var readOnlyPragmas = map[string]bool{
	"table_info": true, "table_xinfo": true, "table_list": true,
	"database_list": true, "index_list": true, "index_info": true,
	"index_xinfo": true, "foreign_key_list": true, "foreign_key_check": true,
	"compile_options": true, "function_list": true, "pragma_list": true,
	"module_list": true, "page_count": true, "freelist_count": true,
	"integrity_check": true, "quick_check": true, "busy_timeout": true,
	"cache_size": true, "mmap_size": true, "temp_store": true,
}

// sqlTok is one console-statement token (strings/comments are consumed by
// the lexer and never appear — that is what makes `'1; DROP'` safe).
type sqlTok struct {
	kind byte // 'i' ident, 'n' number, 's' string, 'p' punctuation
	text string
	pos  int // byte offset of the token's first character in the statement
}

// lexSQL tokenizes a statement for validation. Quoted strings/idents and
// -- / /* */ comments are skipped (their contents never become tokens);
// two-character operators are merged. Unterminated quotes/comments and
// unknown characters are errors.
func lexSQL(q string) ([]sqlTok, error) {
	var toks []sqlTok
	isIdentStart := func(c byte) bool {
		return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	isIdent := func(c byte) bool { return isIdentStart(c) || (c >= '0' && c <= '9') || c == '$' }
	i := 0
	for i < len(q) {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(q) && q[i+1] == '-':
			for i < len(q) && q[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			j := strings.Index(q[i+2:], "*/")
			if j < 0 {
				return nil, errors.New("unterminated block comment")
			}
			i += 2 + j + 2
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(q) {
				if q[j] == c {
					if j+1 < len(q) && q[j+1] == c { // doubled quote escape
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(q) {
				return nil, errors.New("unterminated quoted string")
			}
			kind := 's'
			if c == '"' {
				kind = 'i' // quoted identifier (e.g. "select") stays an ident
			}
			toks = append(toks, sqlTok{kind: byte(kind), text: q[i : j+1], pos: i})
			i = j + 1
		case c >= '0' && c <= '9' || (c == '.' && i+1 < len(q) && q[i+1] >= '0' && q[i+1] <= '9'):
			j := i
			for j < len(q) && q[j] >= '0' && q[j] <= '9' {
				j++
			}
			if j < len(q) && q[j] == '.' {
				j++
				for j < len(q) && q[j] >= '0' && q[j] <= '9' {
					j++
				}
			}
			if j < len(q) && (q[j] == 'e' || q[j] == 'E') {
				k := j + 1
				if k < len(q) && (q[k] == '+' || q[k] == '-') {
					k++
				}
				if k < len(q) && q[k] >= '0' && q[k] <= '9' {
					for k < len(q) && q[k] >= '0' && q[k] <= '9' {
						k++
					}
					j = k
				}
			}
			toks = append(toks, sqlTok{kind: 'n', text: q[i:j], pos: i})
			i = j
		case isIdentStart(c):
			j := i
			for j < len(q) && isIdent(q[j]) {
				j++
			}
			toks = append(toks, sqlTok{kind: 'i', text: q[i:j], pos: i})
			i = j
		case c == '!' || c == '<' || c == '>' || c == '=':
			if i+1 < len(q) && q[i+1] == '=' {
				toks = append(toks, sqlTok{kind: 'p', text: q[i : i+2], pos: i})
				i += 2
			} else {
				toks = append(toks, sqlTok{kind: 'p', text: string(c), pos: i})
				i++
			}
		default:
			toks = append(toks, sqlTok{kind: 'p', text: string(c), pos: i})
			i++
		}
	}
	return toks, nil
}

// HasParameters reports whether q carries SQLite parameter markers (`?`,
// `:name`, `@name`, `$name`). It reuses the SAME lexer as the validator,
// so a `?` inside a string literal, a quoted identifier or a comment is
// text and never a marker (`WHERE map LIKE '%?%'` is not parameterized).
// The console never supplies values for markers, so it rejects them with
// a clear message (internal/query) instead of letting the driver fail
// with its raw "missing argument with index 1"; plan execution passes
// real args and is unaffected.
func HasParameters(q string) bool {
	toks, err := lexSQL(q)
	if err != nil {
		return false // malformed input: the validator reports the real error
	}
	for i, t := range toks {
		if t.kind != 'p' {
			continue
		}
		switch t.text {
		case "?":
			return true
		case ":", "@", "$":
			// A marker is the sigil immediately followed by a name
			// (`:name`); a bare sigil is malformed SQL, never a marker.
			if i+1 < len(toks) && (toks[i+1].kind == 'i' || toks[i+1].kind == 'n') {
				return true
			}
		}
	}
	return false
}

// ValidateReadOnlySQL enforces the console statement policy (layer 1):
// exactly one statement, a read-only leading keyword, no write verbs
// anywhere (tokenizer-aware), and PRAGMA limited to the read allowlist.
// This runs BEFORE execution — `SELECT 1; DROP TABLE matches` never
// reaches SQLite.
func ValidateReadOnlySQL(q string) error {
	toks, err := lexSQL(q)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return errors.New("empty statement")
	}
	// Single statement: at most one ';', allowed only as the final token
	// (a trailing terminator), never between statements.
	semi := -1
	for i, t := range toks {
		if t.text == ";" {
			if semi >= 0 || i != len(toks)-1 {
				return errors.New("only a single statement is allowed")
			}
			semi = i
		}
	}
	// Write verbs anywhere (covers WITH ... INSERT and friends).
	for i, t := range toks {
		if t.kind != 'i' {
			continue
		}
		word := strings.ToLower(t.text)
		if word == "replace" {
			// replace(...) is the string function; REPLACE INTO is a write.
			if i+1 < len(toks) && toks[i+1].text == "(" {
				continue
			}
		}
		if readOnlyForbidden[word] {
			return fmt.Errorf("%s statements are not allowed", word)
		}
	}
	// Leading keyword (skip parenthesized selects).
	first := 0
	for first < len(toks) && toks[first].text == "(" {
		first++
	}
	if first >= len(toks) || toks[first].kind != 'i' || !readOnlyLeading[strings.ToLower(toks[first].text)] {
		return fmt.Errorf("expected SELECT/WITH/EXPLAIN/PRAGMA, got %q", toks[first%len(toks)].text)
	}
	if strings.EqualFold(toks[first].text, "pragma") {
		if first+1 >= len(toks) || toks[first+1].kind != 'i' || !readOnlyPragmas[strings.ToLower(toks[first+1].text)] {
			name := "<missing>"
			if first+1 < len(toks) {
				name = toks[first+1].text
			}
			return fmt.Errorf("PRAGMA %s is not allowed", name)
		}
	}
	return nil
}

// Schema returns every user table plus its columns (PRAGMA table_info
// shape via the pragma table-valued function; table names come from
// sqlite_master and are bound, never interpolated). Notes are attached
// later by internal/query.
func (s *Store) Schema() ([]models.SchemaTableRow, error) {
	rows, err := s.query(
		`SELECT name FROM sqlite_master
		 WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
		 ORDER BY name ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the schema: %w", err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, fmt.Errorf("couldn't load the schema: %w", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("couldn't load the schema: %w", err)
	}
	rows.Close()

	out := make([]models.SchemaTableRow, 0, len(names))
	for _, n := range names {
		cols, err := s.schemaColumns(n)
		if err != nil {
			return nil, err
		}
		out = append(out, models.SchemaTableRow{Name: n, Columns: cols})
	}
	return out, nil
}

func (s *Store) schemaColumns(table string) ([]models.SchemaColumnRow, error) {
	rows, err := s.query(`SELECT name, type FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the schema columns for %s: %w", table, err)
	}
	defer rows.Close()
	var out []models.SchemaColumnRow
	for rows.Next() {
		var c models.SchemaColumnRow
		if err := rows.Scan(&c.Name, &c.Type); err != nil {
			return nil, fmt.Errorf("couldn't load the schema columns for %s: %w", table, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the schema columns for %s: %w", table, err)
	}
	return out, nil
}

// ---- query history (write handle; capped FIFO) ----

// Per-table column lists (G1): the row WITHOUT the autoincrement id — the
// writers insert the list verbatim, the readers select `id, ` + it.
const (
	queryHistoryCols = `sql, ms, row_count, ok, ran_at`

	savedQueryCols = `name, description, sql, created_at`
)

// appendQueryHistoryPayload is AppendQueryHistory's op payload: one
// console run, owned by the op from enqueue on.
type appendQueryHistoryPayload struct {
	E models.QueryHistoryRow
	// NewID is the row id the allocator handed out at enqueue (plan 4.5
	// item 2); the trim below keeps the newest rows by id, which is
	// exactly what a monotonic allocation gives it.
	NewID int64
}

// applyAppendQueryHistory records one console run and trims the table
// back to QueryHistoryCap newest entries, through the op's own
// transaction (both statements share it: a history line and its trim are
// one write).
func applyAppendQueryHistory(tx *sql.Tx, p *appendQueryHistoryPayload) error {
	e := p.E
	if _, err := tx.Exec(
		`INSERT INTO query_history (id, `+queryHistoryCols+`) VALUES (?, ?, ?, ?, ?, ?)`,
		idArg(p.NewID),
		scrub(e.SQL), e.MS, e.Rows, b2i(e.OK), e.RanAt,
	); err != nil {
		return fmt.Errorf("couldn't save the query history: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM query_history WHERE id NOT IN
			(SELECT id FROM query_history ORDER BY id DESC LIMIT ?)`,
		QueryHistoryCap,
	); err != nil {
		return fmt.Errorf("couldn't trim the query history: %w", err)
	}
	return nil
}

// AppendQueryHistory records one console run (success or error) and trims
// the table back to QueryHistoryCap newest entries. Durable (plan 2.2):
// the history is persisted user data and its apply can only fail on I/O.
// An admission (admit.go): the caller returns once the record has
// fsynced, so an apply failure never reaches it — it
// halts the writer and surfaces through the next fence on query_history
// (the console's own history read) instead.
func (s *Store) AppendQueryHistory(e models.QueryHistoryRow) error {
	if e.RanAt.IsZero() {
		e.RanAt = time.Now()
	}
	p := &appendQueryHistoryPayload{E: e, NewID: s.ids.next(fencedReads{s}, "query_history")}
	return admitOp(s, "append-query-history", "couldn't save the query history", "",
		[]string{"query_history"}, p, applyAppendQueryHistory)
}

// ListQueryHistory returns runs newest-first (limit ≤0 → cap).
func (s *Store) ListQueryHistory(limit int) ([]models.QueryHistoryRow, error) {
	if limit <= 0 {
		limit = QueryHistoryCap
	}
	rows, err := s.query(
		`SELECT id, `+queryHistoryCols+` FROM query_history
		 ORDER BY id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the query history: %w", err)
	}
	defer rows.Close()
	var out []models.QueryHistoryRow
	for rows.Next() {
		var (
			r  models.QueryHistoryRow
			ok int64
		)
		if err := rows.Scan(&r.ID, &r.SQL, &r.MS, &r.Rows, &ok, &r.RanAt); err != nil {
			return nil, fmt.Errorf("couldn't load the query history: %w", err)
		}
		r.OK = i2b(ok)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the query history: %w", err)
	}
	return out, nil
}

// deleteQueryHistoryPayload is DeleteQueryHistory's op payload: the id
// to remove. The row-exists refusal is the admission's (below), so the
// payload carries no out-flag — a no-wait caller never reads one.
type deleteQueryHistoryPayload struct {
	ID int64
}

// applyDeleteQueryHistory removes ONE history line through the op's own
// transaction. The id's existence is the admission's refusal, proved on
// the fence under the query_history lock, so the row cannot be gone by
// the time this runs; a zero-row DELETE would be a bug, and it commits
// empty rather than fail a Durable op (which would halt the writer).
func applyDeleteQueryHistory(tx *sql.Tx, p *deleteQueryHistoryPayload) error {
	if _, err := tx.Exec(`DELETE FROM query_history WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("couldn't delete the query history entry: %w", err)
	}
	return nil
}

// queryHistoryEntryExists is DeleteQueryHistory's row-exists refusal
// (plan 4.5 item 1): ErrNotFound for an id no history line holds — the
// exact answer the apply's zero-row DELETE used to hand back after the
// commit, now returned from inside the admission, where a no-wait
// caller can still see it.
func queryHistoryEntryExists(q rowQuerier, id int64) error {
	var hit int
	err := q.QueryRow(`SELECT 1 FROM query_history WHERE id = ?`, id).Scan(&hit)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("couldn't delete the query history entry: %w", err)
	}
}

// DeleteQueryHistory removes ONE history line (the console's per-line
// Remove — history is persisted, so the frontend cannot splice a row and
// have it stay gone). Unknown ids → ErrNotFound; the FIFO trim is
// untouched (it runs on append).
//
// The refusal runs inside the admission: the fence has drained every
// earlier op on query_history and the lock keeps later ones out until
// this op is enqueued, so the row it deletes cannot disappear between
// the check and the apply — which is what lets the caller's answer come
// from the validate step now that the op no longer waits for its commit
// (admit.go).
func (s *Store) DeleteQueryHistory(id int64) error {
	p := &deleteQueryHistoryPayload{ID: id}
	return s.admit(admitLocks([]string{"query_history"}, queryHistoryReads...), func() (writeback.Op, error) {
		if err := queryHistoryEntryExists(fencedReads{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("delete-query-history", "couldn't delete the query history entry", "",
			[]string{"query_history"}, p, applyDeleteQueryHistory), nil
	})
}

// applyClearHistory wipes the console history through the op's own
// transaction.
func applyClearHistory(tx *sql.Tx, _ struct{}) error {
	if _, err := tx.Exec(`DELETE FROM query_history`); err != nil {
		return fmt.Errorf("couldn't clear the query history: %w", err)
	}
	return nil
}

// ClearHistory wipes the console history. Durable (plan 2.2): the wipe is
// persisted user data and its apply can only fail on I/O.
func (s *Store) ClearHistory() error {
	return admitOp(s, "clear-query-history", "couldn't clear the query history", "",
		[]string{"query_history"}, struct{}{}, applyClearHistory)
}

// ---- saved queries (write handle; unique names) ----

// Saved-query window bounds (ListSavedQueriesPage's rows per window).
const (
	// ListSavedQueriesPageSize is the default window (the SQL console's
	// first window and every "Load more" click fetch one of these).
	ListSavedQueriesPageSize = 50
	// ListSavedQueriesPageMaxRows is the largest window any caller may
	// ask for — the row scan stays bounded either way.
	ListSavedQueriesPageMaxRows = 5000
)

// ListSavedQueriesPage returns ONE keyset window of the saved-query
// list: the rows strictly after the cursor name (afterName "" starts the
// first window) in name ASC order, narrowed by the search needle q
// ("" = no search; a case-insensitive substring of the name, description
// or SQL — the console's saved-list search), limited to
// limit rows (<= 0 means ListSavedQueriesPageSize, clamped to
// ListSavedQueriesPageMaxRows). HasNext reports whether another window
// exists beyond the returned rows (the query reads limit+1 rows — a
// window of exactly limit rows with no successor reports false).
//
// CURSOR: the last row's NAME. saved_queries.name is UNIQUE and NOT
// NULL (the service rejects a blank name before it can be stored), so a
// name is a stable keyset on its own: no id tie-break like
// ListMatchesPage's (sort value, id) pairs, and — unlike that id cursor
// — a cursor row deleted between windows is deliberately NOT an
// ErrNotFound: `name > ?` is a POSITION in the order, and deleting the
// row it named moves no other row's position. "" is the first-window
// sentinel (no stored name can equal it). The search needle ANDs with
// the cursor, so windows under a needle keep tiling the filtered order.
func (s *Store) ListSavedQueriesPage(afterName, q string, limit int) (*models.SavedQueryPage, error) {
	if limit <= 0 {
		limit = ListSavedQueriesPageSize
	}
	if limit > ListSavedQueriesPageMaxRows {
		limit = ListSavedQueriesPageMaxRows
	}
	var conds []string
	var args []any
	if afterName != "" {
		conds = append(conds, `name > ?`)
		args = append(args, afterName)
	}
	if qq := scrub(q); qq != "" {
		like := "%" + qq + "%"
		conds = append(conds, `(name LIKE ? OR description LIKE ? OR sql LIKE ?)`)
		args = append(args, like, like, like)
	}
	var b strings.Builder
	b.WriteString(`SELECT id, ` + savedQueryCols + ` FROM saved_queries`)
	if len(conds) > 0 {
		b.WriteString(` WHERE ` + strings.Join(conds, ` AND `))
	}
	// limit+1: the extra row is the "there is more" probe, never returned.
	fmt.Fprintf(&b, " ORDER BY name ASC LIMIT %d", limit+1)

	rows, err := s.query(b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the saved queries: %w", err)
	}
	defer rows.Close()
	page := &models.SavedQueryPage{Rows: []models.SavedQueryRow{}}
	for rows.Next() {
		var r models.SavedQueryRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.SQL, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("couldn't load the saved queries: %w", err)
		}
		page.Rows = append(page.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the saved queries: %w", err)
	}
	if len(page.Rows) > limit {
		page.Rows = page.Rows[:limit]
		page.HasNext = true
	}
	return page, nil
}

// SaveQuery inserts a named query with its description (duplicate names
// yield a user-facing error) and returns the stored row. Name and
// description are validated by the QueryService — the store only guards
// the unique-name constraint and the NOT NULL columns.
//
// The name check runs inside the admission (plan 4.5 item 1), so the
// refusal returns before any op exists; the stored row comes back from a
// fenced read of the id the allocator reserved, which waits for this op
// (read-your-writes) — the call itself ends at the acknowledgement
// (admit.go), so nothing here waits on its ticket.
func (s *Store) SaveQuery(name, query, description string) (models.SavedQueryRow, error) {
	newID := s.ids.next(fencedReads{s}, "saved_queries")
	p := &saveQueryPayload{Name: name, Query: query, Description: description, NewID: newID}
	if err := s.admit(admitLocks([]string{"saved_queries"}, savedQueryReads...), func() (writeback.Op, error) {
		// The UNIQUE check runs here, inside the admission (plan 4.5
		// item 1): the refusal's text is the apply's own dup message, so
		// a name taken between the check and the enqueue can no longer
		// reach the writer. Under the saved_queries lock no other op on
		// the table can be admitted between this check and the enqueue,
		// and none can apply between the enqueue and this op (the writer
		// is FIFO), so the INSERT's own UNIQUE refusal is unreachable —
		// which is what lets the caller's answer come from here alone.
		if err := savedQueryNameFree(fencedReads{s}, name, 0); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("save-query", "couldn't save the query", "",
			[]string{"saved_queries"}, p, applySaveQuery), nil
	}); err != nil {
		return models.SavedQueryRow{}, err
	}
	return s.savedQueryByID(newID, "couldn't save the query")
}

// savedQueryNameFree refuses a name another saved query already holds —
// the pre-enqueue run of saved_queries.name UNIQUE (plan 4.5 item 1),
// with the apply's own dup message so a refusal reads the same wherever
// it is caught. exceptID exempts one row (a rename onto its own name).
func savedQueryNameFree(q rowQuerier, name string, exceptID int64) error {
	var id int64
	err := q.QueryRow(`SELECT id FROM saved_queries WHERE name = ? AND id <> ?`, scrub(name), exceptID).Scan(&id)
	switch {
	case err == nil:
		return fmt.Errorf("a query named %q already exists", scrub(name))
	case errors.Is(err, sql.ErrNoRows):
		return nil
	default:
		return fmt.Errorf("couldn't save the query: %w", err)
	}
}

// savedQueryByID reads one saved query back through the read fence. It
// is the caller's read-your-writes after a no-wait insert or update: the
// fence waits for this op (and every earlier one on saved_queries)
// before the SELECT runs, so the row it returns is the one the apply
// wrote. op words a failure of that read (the path's own message).
func (s *Store) savedQueryByID(id int64, op string) (models.SavedQueryRow, error) {
	var r models.SavedQueryRow
	err := s.queryRow(`SELECT id, `+savedQueryCols+` FROM saved_queries WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.Description, &r.SQL, &r.CreatedAt)
	if err != nil {
		return models.SavedQueryRow{}, fmt.Errorf("%s: %w", op, err)
	}
	return r, nil
}

// saveQueryPayload is SaveQuery's op payload: the row to insert and the
// id the allocator reserved for it (plan 4.5 item 2). The caller reads
// the stored row back itself (savedQueryByID) — a no-wait op's payload
// carries no out-flag, because nothing may read one after the caller has
// its acknowledgement.
type saveQueryPayload struct {
	Name        string
	Query       string
	Description string
	NewID       int64
}

// applySaveQuery inserts one saved query through the op's own
// transaction. A colliding name is unreachable — the admission checked
// it under the saved_queries lock (SaveQuery) — and the UNIQUE backstop
// commits nothing rather than failing the op, because a Durable apply
// failure halts the whole writer (plan 4.2) and, with no wait, could no
// longer be reported to the caller anyway.
func applySaveQuery(tx *sql.Tx, p *saveQueryPayload) error {
	if _, err := tx.Exec(
		`INSERT INTO saved_queries (id, `+savedQueryCols+`) VALUES (?, ?, ?, ?, ?)`,
		idArg(p.NewID),
		scrub(p.Name), scrub(p.Description), scrub(p.Query), time.Now(),
	); err != nil {
		if isUniqueErr(err) {
			return nil
		}
		return fmt.Errorf("couldn't save the query: %w", err)
	}
	return nil
}

// UpdateQuery rewrites one saved query's name, SQL and description in
// place (store precedent: updateMetric) — the fix for a typo in a saved
// row, which INSERT-only SaveQuery could never correct. Unknown ids yield
// ErrNotFound; a name colliding with a DIFFERENT row yields the same
// friendly uniqueness error as SaveQuery.
//
// Both refusals run inside the admission: the name check and the
// row-exists check answer on the fence under the saved_queries lock, so
// they are the caller's whole answer — the admission
// (admit.go) reads nothing out of the apply. The stored
// row comes back from the fenced read-back (read-your-writes).
func (s *Store) UpdateQuery(q models.SavedQueryRow) (models.SavedQueryRow, error) {
	p := &updateQueryPayload{Q: q}
	if err := s.admit(admitLocks([]string{"saved_queries"}, savedQueryReads...), func() (writeback.Op, error) {
		// The same UNIQUE check as SaveQuery, with this row exempt
		// (renaming a query onto its own name is not a collision). It
		// runs first, exactly where the caller saw it before: an unknown
		// id AND a taken name used to report the collision, because the
		// name check was already in the admission while the not-found
		// answer still came out of the apply.
		if err := savedQueryNameFree(fencedReads{s}, q.Name, q.ID); err != nil {
			return writeback.Op{}, err
		}
		if err := savedQueryExists(fencedReads{s}, q.ID, "couldn't update the query"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("update-query", "couldn't update the query", "",
			[]string{"saved_queries"}, p, applyUpdateQuery), nil
	}); err != nil {
		return models.SavedQueryRow{}, err
	}
	return s.savedQueryByID(q.ID, "couldn't update the query")
}

// savedQueryExists is the saved-query row-exists refusal: ErrNotFound
// for an id no saved query holds — the answer the apply's zero-row
// UPDATE/DELETE used to give after the commit, now proved on the fence
// inside the admission (see queryHistoryEntryExists). op words a
// database failure of the check itself (the calling path's own message).
func savedQueryExists(q rowQuerier, id int64, op string) error {
	var hit int
	err := q.QueryRow(`SELECT 1 FROM saved_queries WHERE id = ?`, id).Scan(&hit)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}

// updateQueryPayload is UpdateQuery's op payload: the row to rewrite.
// Its refusals (a name held by another row, an unknown id) belong to the
// admission now, so the payload carries no out-flag for them.
type updateQueryPayload struct {
	Q models.SavedQueryRow
}

// applyUpdateQuery rewrites one saved query through the op's own
// transaction. A name held by another row and an unknown id are both
// unreachable here — the admission proved them under the saved_queries
// lock — and the backstops (a UNIQUE refusal, a zero-row UPDATE) commit
// nothing rather than fail a Durable op, which would halt the writer and
// could no longer be reported to a caller that has its acknowledgement.
func applyUpdateQuery(tx *sql.Tx, p *updateQueryPayload) error {
	if _, err := tx.Exec(
		`UPDATE saved_queries SET name = ?, description = ?, sql = ? WHERE id = ?`,
		scrub(p.Q.Name), scrub(p.Q.Description), scrub(p.Q.SQL), p.Q.ID,
	); err != nil {
		if isUniqueErr(err) {
			return nil
		}
		return fmt.Errorf("couldn't update the query: %w", err)
	}
	return nil
}

// DeleteQuery removes one saved query (unknown ids → ErrNotFound).
//
// The row-exists refusal runs inside the admission (plan 4.5 item 1),
// on the fence under the saved_queries lock, so it is the caller's
// whole answer: the call ends at the acknowledgement (admit.go)
// and nothing here reads the apply's result.
func (s *Store) DeleteQuery(id int64) error {
	p := &deleteQueryPayload{ID: id}
	return s.admit(admitLocks([]string{"saved_queries"}, savedQueryReads...), func() (writeback.Op, error) {
		if err := savedQueryExists(fencedReads{s}, id, "couldn't delete the query"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("delete-query", "couldn't delete the query", "",
			[]string{"saved_queries"}, p, applyDeleteQuery), nil
	})
}

// deleteQueryPayload is DeleteQuery's op payload: the id to remove. The
// not-found answer is the admission's, so no out-flag travels with it.
type deleteQueryPayload struct {
	ID int64
}

// applyDeleteQuery removes one saved query through the op's own
// transaction. Its id's existence is the admission's refusal, so a
// zero-row DELETE is unreachable; it would commit empty rather than fail
// a Durable op (which halts the writer, plan 4.2).
func applyDeleteQuery(tx *sql.Tx, p *deleteQueryPayload) error {
	if _, err := tx.Exec(`DELETE FROM saved_queries WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("couldn't delete the query: %w", err)
	}
	return nil
}
