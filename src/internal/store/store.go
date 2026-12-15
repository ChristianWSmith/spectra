// Package store persists extraction output in SQLite and serves the
// frontend-facing queries. The database is opened with WAL, a busy timeout
// and foreign keys enabled, capped at a single connection; every string
// bound into SQL is scrubbed of NUL bytes (demo names contain them).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a requested row does not exist. Its message
// is the bare "not found": the sentinel reaches errText verbatim on stale
// deep links and deleted rows, so it speaks the user's domain (reworded
// 2026-11-15, store-A); identity is all callers rely on (errors.Is).
var ErrNotFound = errors.New("not found")

// interruptedJobErr is stamped into jobs.error (and matches.error, for a
// match row left lifecycle-pending by a dead process) when Open finds rows
// left queued/running by a previous process.
const interruptedJobErr = "interrupted by restart"

// childTables are the per-match child tables deleted (oldest dependency
// first) by SaveExtracted and DeleteMatchData. All FK to matches(id)
// except metric_values, which keys a reprocessed match's stored metric
// rows off its match_id column without a matches FK (it REFERENCES
// metrics(id)) and is cleared the same way. sound_events joins with the
// extract's other children (SaveExtracted re-inserts the rows every
// reprocess). The voice CHUNK index is not a table — it lives in the
// per-match sidecar (internal/sidecar).
var childTables = []string{
	"events", "generic_events", "chat", "sound_events", "round_economy", "rounds",
	"round_player_sides", "round_player_money", "round_player_freeze_equip", "round_player_freeze_gear", "death_inventory", "death_positions", "player_stats", "players", "teams", "team_captains", "warnings",
	"round_classifications", "round_side_classes", "round_loss_bonus", "round_free_pistols", "player_round_stats",
	"match_derivation_stamps",
	"kill_tags", "trade_kill_tags", "utility_events", "utility_flash_blinds", "grenade_links", "death_utility", "event_zones", "match_trade_opps", "match_trade_forced_opps",
	"encounter_window_samples", "encounters", "encounter_windows",
	"metric_values", "metric_runs",
}

// Store is a SQLite-backed persistence handle. The underlying database is
// capped at one open connection (single-writer design).
type Store struct {
	db *sql.DB
	// inMem reports that this store is the ":memory:" special path: no file
	// exists to reopen, so rdb() serves its reads from db itself (the read
	// pool is never opened for it). Decided once in Open.
	inMem bool
	// w is the ordered writer that owns s.db for every write admitted
	// through enqueue (plan 4.1). It is created at the end of Open —
	// after the schema, backfill and restart repair, which still run
	// synchronously on the write handle until step 2.8 turns them into
	// ops — and closed first in Close, before any handle it uses.
	// Reads fenced through it (fenced.go) see it nil only while Open is
	// still running, when there are no pending ops to wait for.
	w *writeback.Writer
	// gate is the read gate the metrics package installs (SetValueReadGate):
	// every metric value read calls it first, so a missing or behind unit is
	// computed before its rows are served. nil = no gate, rows as stored.
	gate ValueReadGate
}

// Open opens (creating the parent directory if needed) the SQLite database
// at path, applies the embedded baseline schema, and repairs the lifecycle
// rows a dead process left behind: jobs stuck queued/running become failed
// ("interrupted by restart"), and so do match rows stuck queued/parsing
// that no live job owns — a dead worker cannot finish them, and leaving
// them would keep the Library's Reprocess/Delete buttons disabled forever.
// Each match flip runs through SetMatchStatus, so it marks the metrics
// that read the match header behind like any other status write.
// The jobs repair runs FIRST so the matches pass sees the post-repair
// job table (a match whose job just became failed is by definition
// jobless). The special path ":memory:" opens a private in-memory database
// (no directory is created).
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("couldn't create the database folder: %w", err)
			}
		}
	}
	// _txlock=immediate makes every BEGIN take SQLite's write lock up
	// front (plan 4.2): the writer's batches hold the lock from their
	// first statement, so a COMMIT never discovers a competing writer.
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("couldn't open the library: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("couldn't open the library: %w", err)
	}
	s := &Store{db: db, inMem: path == ":memory:"}
	if err := s.applySchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.backfillTouched(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := s.db.Exec(
		`UPDATE jobs SET status = ?, error = ?, finished_at = ? WHERE status IN (?, ?)`,
		models.JobFailed, interruptedJobErr, time.Now(), models.JobQueued, models.JobRunning,
	); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("couldn't restore the interrupted jobs: %w", err)
	}
	// Match rows stuck mid-lifecycle with no live job own them: the jobs
	// repair above just failed every non-terminal job, so a row still
	// queued/parsing here has nothing running that could finish it. Flip
	// each one through SetMatchStatus — the canonical status writer — so the
	// repair carries the same mark every other status write does (the header
	// is a metric input: a metric that reads matches.status/error must go
	// behind on a crash-recovery restart, not keep serving its pre-repair
	// value fresh). A service-level call is unavailable this early, but
	// SetMatchStatus is a *Store method, so the canonical path is reachable;
	// an inline copy of its mark breadth here would fork it. That re-enables
	// Reprocess/Delete on the row instead of stranding it behind a queue that
	// no longer exists.
	// These reads run before the read pool exists, so they stay on the
	// write handle (rdb falls back to it until Open has opened the pool).
	rows, err := s.db.Query(
		`SELECT id FROM matches
		 WHERE status IN (?, ?)
		   AND NOT EXISTS (
		     SELECT 1 FROM jobs
		     WHERE jobs.match_id = matches.id AND jobs.status IN (?, ?)
		   )`,
		models.StatusQueued, models.StatusParsing,
		models.JobQueued, models.JobRunning,
	)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("couldn't restore the interrupted matches: %w", err)
	}
	var stuck []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			_ = db.Close()
			return nil, fmt.Errorf("couldn't restore the interrupted matches: %w", err)
		}
		stuck = append(stuck, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		_ = db.Close()
		return nil, fmt.Errorf("couldn't restore the interrupted matches: %w", err)
	}
	rows.Close()
	for _, id := range stuck {
		if err := s.SetMatchStatus(id, models.StatusFailed, interruptedJobErr); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("couldn't restore the interrupted matches: %w", err)
		}
	}
	// The read pool opens last: every read above (and openRO's own PRAGMA
	// database_list) runs on the write handle, which is the only handle
	// this early. An in-memory store has no file a second connection could
	// open, so it keeps serving every read from db (rdb).
	if !s.inMem {
		h, err := s.openRO(&readHandles, readPoolSize)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("couldn't open the read pool: %w", err)
		}
		// Keep the pool's connections: openRO's shared idle cap (1) would
		// close every connection but one after each burst, so each read
		// burst would reopen them instead of reading.
		h.SetMaxIdleConns(readPoolSize)
	}
	// The writer exists last: everything above ran synchronously on s.db
	// (schema, backfill and the restart repair become ops in step 2.8),
	// and from here every inTx write enqueues on the writer and waits —
	// behavior unchanged for its callers, now through one ordered
	// goroutine (plan 4.1). The read helpers fenced in fenced.go see a
	// nil writer only before this line, when no op can be pending.
	s.w = writeback.New(db, writeback.Options{Mode: writebackMode()})
	return s, nil
}

// Close releases the store in dependency order: the writer first (it
// seals admission, discards pending Derived ops and drains through the
// write handle, so it must stop before any handle closes), then the
// read-only handles, then the write handle — so no read-only handle
// outlives the store.
func (s *Store) Close() error {
	var werr error
	if s.w != nil {
		werr = s.w.Close()
	}
	roErr := s.CloseRO()
	if err := s.db.Close(); err != nil {
		return err
	}
	if werr != nil {
		return werr
	}
	return roErr
}

// scrub removes NUL bytes from demo-sourced strings before they are bound
// into SQL.
func scrub(s string) string { return strings.ReplaceAll(s, "\x00", "") }

// nullableInt maps a nil pointer to SQL NULL (a value that was never sampled
// or stamped), otherwise the integer — never 0 for "unknown".
func nullableInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// b2i converts a bool to its SQLite INTEGER encoding (0/1).
func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// nb2i is b2i for a nullable flag: nil (unknown) is stored as NULL.
func nb2i(b *bool) any {
	if b == nil {
		return nil
	}
	return b2i(*b)
}

// i2b is b2i's inverse for scanned INTEGER columns (0/1 → bool).
func i2b(v int64) bool { return v != 0 }

// nullTime dereferences a scanned nullable DATETIME: the zero time on NULL
// (ListMatches/GetMatch/GetPlayerHistory/scanMetric — "never extracted").
func nullTime(nt sql.NullTime) time.Time {
	if !nt.Valid {
		return time.Time{}
	}
	return nt.Time
}

// nullTimePtr dereferences a scanned nullable DATETIME into an OPTIONAL
// timestamp: nil on NULL (jobs.started_at/finished_at before the job
// reaches that stage).
func nullTimePtr(nt sql.NullTime) *time.Time {
	if !nt.Valid {
		return nil
	}
	t := nt.Time
	return &t
}

// nullFloat dereferences a scanned nullable REAL into an optional float:
// nil on NULL (utility_events.det_x/det_y — grenades with no detonation
// position).
func nullFloat(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

// isUniqueErr reports whether err is SQLite's UNIQUE-constraint violation
// (the driver message carries "UNIQUE" — used to turn duplicate names into
// user-facing errors).
func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE")
}

// nvl dereferences a nullable float for SQL binding: nil becomes an untyped
// NULL, non-nil its value (events.pos_* are NULL-able by design).
func nvl(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
