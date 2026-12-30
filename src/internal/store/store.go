// Package store persists extraction output in SQLite and serves the
// frontend-facing queries. The database is opened with WAL, a busy timeout
// and foreign keys enabled, capped at a single connection; every string
// bound into SQL is scrubbed of NUL bytes (demo names contain them).
//
// Every write is an op on the ordered writer and every read takes the read
// fence first — there is no synchronous write API. The rule, the two op
// classes, the fence's guarantee, the journal files and how to add a
// Durable tenant are stated in AGENTS.md "Write-back (every write is an
// op)" (Conventions); this package is the half that implements them.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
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

// LibraryVersion is the library's format version, stored in SQLite's
// user_version. It is 1 at the baseline. Raise it only AFTER the first
// release, and only when a change to the library's layout needs a number
// an older reader must refuse; before release it never moves. A library
// with version 0 (new, or from before versioning) is opened and set to
// this value; any other number is refused with ErrLibraryVersion.
const LibraryVersion = 1

// ErrLibraryVersion refuses a library written by a different version of
// Spectra. The refusal happens before anything is written, and the library
// is never treated as damaged, moved aside or rebuilt over: the app shows
// this sentence, and the user updates Spectra.
var ErrLibraryVersion = errors.New("This library was made by a different version of Spectra. Update Spectra to open it.") //nolint:staticcheck // ST1005: the sentence is shown to the user as written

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
// reprocess). The voice facts are not chunk rows: the analysis sidecar holds
// them (asidecar voice section), and the audio is in the replay sidecar.
// match_voice is the per-match presence row (SaveExtracted writes it).
var childTables = []string{
	"events", "generic_events", "chat", "sound_events", "round_economy", "rounds",
	"round_player_sides", "round_player_money", "round_player_freeze_equip", "round_player_freeze_gear", "death_inventory", "death_positions", "player_stats", "players", "teams", "team_captains", "warnings",
	"round_classifications", "round_side_classes", "round_loss_bonus", "round_free_pistols", "player_round_stats",
	"match_voice", "match_content_identity",
	"match_derivation_stamps",
	"kill_tags", "trade_kill_tags", "utility_events", "utility_flash_blinds", "grenade_links", "death_utility", "event_zones", "match_trade_opps", "match_trade_forced_opps",
	"encounter_window_samples", "encounters", "encounter_windows", "comm_segments",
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
	// through enqueue (plan 4.1). It is created in Open right after the
	// handle exists — before the schema op, the journal replay and the
	// restart repair ops, which it applies and Open waits for — and
	// closed first in Close, before any handle it uses. Reads fenced
	// through it (fenced.go) see it nil only for a Store that failed
	// before the writer was created, when there are no pending ops to
	// wait for.
	w *writeback.Writer
	// journal is the durable journal (spectra.wbj beside the database),
	// opened by replayJournalAndSeed after the markers are read and
	// attached to the writer, so every Durable op stages its record
	// before its caller is acknowledged (plan 4.5 item 3). nil for an
	// in-memory store (no file, no crash surface) and for a Store that
	// failed before the journal opened.
	journal *writeback.Journal
	// overlay is the metric values tenant's in-memory state: the
	// computed-but-uncommitted rows of a pending metric-values op and the
	// failures of dropped ones (plan 5.3/5.10). It exists before the
	// writer, whose OnApplied/OnDrop hooks drive it.
	overlay *metricOverlay
	// gate is the read gate the metrics package installs (SetValueReadGate):
	// every metric value read calls it first, so a missing or behind unit is
	// computed before its rows are served. nil = no gate, rows as stored.
	gate ValueReadGate
	// chainTix keeps the tickets of the chaining tenants' ops (chainfence.go)
	// so their chain fences can report a drop that resolved before the fence
	// scanned the writer's queue (plan §4.4). It exists before the writer,
	// whose enqueue records into it.
	chainTix *chainTickets
	// ids is the app-side id allocator (plan 4.5 item 2, step 3.6): every
	// create that returns a generated integer id takes it from here before
	// its op is enqueued, and the apply inserts that explicit id. Seeded in
	// Open after the journal replay and before the restart repair, so a
	// replayed row's id is already counted. nil only for a Store that
	// failed before Open seeded it — when nothing can create a row.
	ids *idAlloc
	// careerQueue is the career rollup's pending rebuild: the newest
	// rebuild op enqueued under careerRebuildKey and the players its
	// scope still owes (see rebuildCareer). careerMu guards it, and it is
	// taken across the enqueue so a superseding op and its scope are
	// decided together.
	careerMu    sync.Mutex
	careerQueue careerPending
	// careerDirty is the set of players whose career rollup is owed but not
	// yet enqueued (analytics.go flushCareer). Imports only mark it; the
	// rebuild is enqueued by the first read that needs the rollup, or by
	// shutdown, so no import queues a rebuild that a later import's fence
	// would wait behind.
	careerDirty map[string]bool
}

// Open opens (creating the parent directory if needed) the SQLite database
// at path, applies the embedded baseline schema, and repairs the lifecycle
// rows a dead process left behind: jobs stuck queued/running become failed
// ("interrupted by restart"), and so do match rows stuck queued/parsing
// that no live job owns — a dead worker cannot finish them, and leaving
// them would keep the Library's Reprocess/Delete buttons disabled forever.
// Each match flip runs through SetMatchStatus's apply, so it marks the
// metrics that read the match header behind like any other status write.
// The jobs repair runs FIRST so the matches pass sees the post-repair
// job table (a match whose job just became failed is by definition
// jobless).
//
// Every one of those writes is an op on the store's writer (plan 2.8),
// and Open waits for each before enqueueing the next, so the sequence is
// exactly the synchronous one it replaced:
//
//	open the handle → create the writer → journal guard → schema op →
//	marker read → journal open → replay → trim → sequence seed →
//	restart-repair ops (jobs, then the stuck matches) → backfill op →
//	open the read pool
//
// The journal half (marker read through sequence seed) is plan 3.5
// steps 3–7, in the plan's order: the markers and the replay precede
// both the repair and the backfill, so an acknowledged transition is
// replayed before a repair could touch the same rows and the backfill
// sees the replayed state. The writer is created before all of them
// because it owns s.db from then on; every failure after that point
// closes what Open has built so far, in Close's order (writer, journal,
// read handles, write handle), through the fail helper below. The
// special path ":memory:" opens a private in-memory database (no
// directory is created) and runs no journal — it has no file to
// recover.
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
	// Test builds only: testing.Testing() is true under `go test` and false
	// in every shipped binary, so production keeps SQLite's FULL default with
	// no env var or flag that could turn this on outside the suite. WAL +
	// NORMAL skips the per-commit fsync of WAL+FULL — the suite's dominant
	// disk cost — while still writing the WAL, so a process crash (SIGKILL)
	// stays recoverable: the WAL is in the OS page cache and the next open
	// replays it. Only power loss can lose the last commits, which no test
	// survives anyway, so crash-replay tests remain valid under NORMAL.
	if testing.Testing() {
		dsn += "&_pragma=synchronous(NORMAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("couldn't open the library: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		if isCorruptDatabaseErr(err) {
			return nil, unrecoverable(fmt.Errorf("couldn't open the library: %w", err))
		}
		return nil, fmt.Errorf("couldn't open the library: %w", err)
	}
	s := &Store{db: db, inMem: path == ":memory:", overlay: newMetricOverlay(), chainTix: newChainTickets(), ids: newIDAlloc()}
	// The writer exists first: from here it is the only thing that begins
	// transactions on s.db for the writes below (plan 2.8), and every op
	// Open admits is waited for before the next one is queued. Its
	// overlay hooks (plan 5.3) remove an entry only when its seq is still
	// the resolved op's own — the §4.8 compare-and-delete.
	s.w = writeback.New(db, writeback.Options{
		Mode:      writebackMode(),
		OnApplied: s.overlay.onApplied,
		OnDrop:    s.droppedOp,
	})
	// fail closes everything Open has created so far, in Close's order —
	// the writer first (it seals admission and drains through the write
	// handle), then the read handles (CloseRO releases them if a pool was
	// opened), then the write handle — and reports the failure with no
	// store.
	fail := func(err error) (*Store, error) {
		_ = s.Close()
		return nil, err
	}
	// Phase 0 — the library's format version (PRAGMA user_version) is read
	// before anything else can write: a library of another version is
	// refused here, with the files untouched, and it is never treated as
	// damaged (ErrLibraryVersion is not ErrLibraryUnrecoverable). A version
	// of 0 is a new library or one from before versioning, and reads as
	// LibraryVersion; the schema op sets it.
	if err := s.checkLibraryVersion(); err != nil {
		return fail(err)
	}
	// Phase A — everything whose refusal must leave the database
	// byte-for-byte unchanged runs BEFORE the schema op can write:
	// plan 3.4's journal guard, the marker read, the journal's
	// validations and every decode refusal (journal.go's prepareJournal
	// explains the split).
	pre, err := s.prepareJournal(path)
	if err != nil {
		return fail(err)
	}
	if err := s.applySchema(); err != nil {
		return fail(err)
	}
	// Phase B — plan 3.5 steps 5–7: attach the journal, replay every
	// decoded record above durable_seq exactly once, trim the applied
	// prefix and seed the sequence counter — before the repair and the
	// backfill (see startJournal for the ordering choice).
	if err := s.startJournal(pre, path); err != nil {
		return fail(err)
	}
	// Plan 3.5 step 8 — the id counters, seeded from the tables' MAX(id)
	// now that replay has applied every record that carries an id: the
	// repair below and every later create take their ids from here, never
	// from AUTOINCREMENT (plan 4.5 item 2, ids.go).
	if err := s.seedIDs(); err != nil {
		return fail(err)
	}
	if err := s.repairInterruptedJobs(); err != nil {
		return fail(err)
	}
	// Match rows stuck mid-lifecycle with no live job own them: the jobs
	// repair above just failed every non-terminal job, so a row still
	// queued/parsing here has nothing running that could finish it. Flip
	// each one through applySetMatchStatus — the canonical status writer's
	// apply — so the repair carries the same mark every other status write
	// does (the header is a metric input: a metric that reads
	// matches.status/error must go behind on a crash-recovery restart, not
	// keep serving its pre-repair value fresh). A service-level call is
	// unavailable this early, but the apply is a package-level function,
	// so the canonical path is reachable; an inline copy of its mark
	// breadth here would fork it. That re-enables Reprocess/Delete on the
	// row instead of stranding it behind a queue that no longer exists.
	// The op runs before the read pool exists, so its reads go through its
	// own transaction (an apply never reads through the pool).
	// CLASS (step 2.8): Durable — plan 2.2's lifecycle row covers
	// SetMatchStatus's transition, and the repair makes that same
	// transition for rows no process owns; its Writes is the canonical
	// flip's set (setMatchStatusWrites), never a copy of the mark breadth.
	m := &repairMatchesPayload{}
	if err := admitOp(s, "repair-matches", "couldn't restore the interrupted matches", "", setMatchStatusWrites, m, applyRepairMatches); err != nil {
		return fail(err)
	}
	// The admission returns at its journal acknowledgement (plan §7 step
	// 8.1), so the apply — which fills the payload's two facts — has not
	// run yet: fence on the flip's own write tables before reading them.
	// The fence both orders this read after the apply and, in Manual
	// mode, drives the queue up to the repair; the payload is the
	// apply's out-param, read here exactly as the waiting admission used
	// to hand it back.
	if err := s.fenceRaw(context.Background(), setMatchStatusWrites...); err != nil {
		return fail(fmt.Errorf("couldn't restore the interrupted matches: %w", err))
	}
	// The flip moved matches in or out of the ready pools, so the career
	// rollup refresh SetMatchStatus runs after its commit runs here too,
	// once — the same guard (a roster and a built rollup) and the same
	// rebuild, over the union of the rosters the repair reached.
	if len(m.players) > 0 && m.built {
		if err := s.RebuildCareerFor(m.players); err != nil {
			return fail(err)
		}
	}
	// The backfill runs after the repair (plan 3.5's order: restart
	// repair at 9, backfill at 10): it backfills the touched sets the
	// builtin rows are missing, over a library whose replayed and
	// repaired state is already in place. CLASS: Derived — the baseline
	// backfill is idempotent and a lost one is redone on the next Open.
	if err := s.backfillTouched(); err != nil {
		return fail(err)
	}
	// The read pool opens last: every read above (and openRO's own PRAGMA
	// database_list) runs on the write handle, which is the only handle
	// this early. An in-memory store has no file a second connection could
	// open, so it keeps serving every read from db (rdb).
	if !s.inMem {
		h, err := s.openRO(&readHandles, readPoolSize)
		if err != nil {
			return fail(fmt.Errorf("couldn't open the read pool: %w", err))
		}
		// Keep the pool's connections: openRO's shared idle cap (1) would
		// close every connection but one after each burst, so each read
		// burst would reopen them instead of reading.
		h.SetMaxIdleConns(readPoolSize)
	}
	return s, nil
}

// checkLibraryVersion is Open's first read: the library's user_version.
// Runs before the writer's first op, on the only handle, so a refusal
// leaves the database untouched (see the guard's dbHandleExceptions).
func (s *Store) checkLibraryVersion() error {
	var userVersion int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("couldn't open the library: %w", err)
	}
	if userVersion != 0 && userVersion != LibraryVersion {
		return fmt.Errorf("%w (the library is version %d; this Spectra opens version %d)", ErrLibraryVersion, userVersion, LibraryVersion)
	}
	return nil
}

// repairInterruptedJobs is the first half of the restart repair: every job
// a dead process left queued or running becomes failed, stamped with the
// restart's error and finish time. CLASS (step 2.8): Durable — plan 2.2
// lists the job lifecycle transitions as durable state the Library's
// buttons depend on, and this is the same transition UpdateJob makes
// after a crash. Its apply reports nothing back: unlike a status flip, a
// job failure marks no metric, so the op's Writes is the jobs table
// alone. The admission returns at its journal acknowledgement (plan §7
// step 8.1), so the fence below is what keeps Open's contract — the
// repair has committed before Open returns and the match pass reads the
// job table — with every later reader fenced anyway (fenced.go).
func (s *Store) repairInterruptedJobs() error {
	if err := admitOp(s, "repair-jobs", "couldn't restore the interrupted jobs", "", jobWrites, struct{}{}, applyRepairJobs); err != nil {
		return err
	}
	if err := s.fenceRaw(context.Background(), jobWrites...); err != nil {
		return fmt.Errorf("couldn't restore the interrupted jobs: %w", err)
	}
	return nil
}

// applyRepairJobs is the jobs repair's apply: one UPDATE inside the
// writer's transaction (the writer owns the commit).
func applyRepairJobs(tx *sql.Tx, _ struct{}) error {
	if _, err := tx.Exec(
		`UPDATE jobs SET status = ?, error = ?, finished_at = ? WHERE status IN (?, ?)`,
		models.JobFailed, interruptedJobErr, time.Now(), models.JobQueued, models.JobRunning,
	); err != nil {
		return fmt.Errorf("couldn't restore the interrupted jobs: %w", err)
	}
	return nil
}

// repairMatchesPayload is the stuck-matches repair's op payload: the
// union of the rosters the flips reached and whether a career rollup
// exists to refresh — the two facts SetMatchStatus's apply reports, read
// inside the apply and consumed by Open after the op has committed.
type repairMatchesPayload struct {
	players []string
	built   bool
}

// applyRepairMatches is the stuck-matches repair's apply: it selects the
// rows the jobs repair left lifecycle-pending with no live job, then flips
// each through applySetMatchStatus — the SAME apply SetMatchStatus uses,
// so the mark breadth and the career read come from the canonical writer
// and never fork here. The selection is collected and its cursor closed
// before the first flip, so no UPDATE runs under a live cursor over the
// table it reads.
func applyRepairMatches(tx *sql.Tx, p *repairMatchesPayload) error {
	rows, err := tx.Query(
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
		return fmt.Errorf("couldn't restore the interrupted matches: %w", err)
	}
	var stuck []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't restore the interrupted matches: %w", err)
		}
		stuck = append(stuck, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't restore the interrupted matches: %w", err)
	}
	rows.Close()
	seen := make(map[string]bool, len(p.players))
	for _, id := range stuck {
		row := &setMatchStatusPayload{ID: id, Status: models.StatusFailed, ErrMsg: interruptedJobErr}
		if err := applySetMatchStatus(tx, row); err != nil {
			return fmt.Errorf("couldn't restore the interrupted matches: %w", err)
		}
		for _, pl := range row.players {
			if !seen[pl] {
				seen[pl] = true
				p.players = append(p.players, pl)
			}
		}
		p.built = p.built || row.built
	}
	return nil
}

// Close releases the store in dependency order: the writer first (it
// seals admission, discards pending Derived ops and drains through the
// write handle, so it must stop before any handle closes), then the
// journal (its appender flushes whatever the drain staged), then the
// read-only handles, then the write handle — so no read-only handle
// outlives the store.
func (s *Store) Close() error {
	var werr error
	// The owed career rebuild is applied before the writer drains: Close
	// discards pending Derived ops, so a dirty set must land first.
	ferr := s.flushCareerAndWait()
	if s.w != nil {
		werr = s.w.Close()
	}
	if werr == nil {
		werr = ferr
	}
	var jerr error
	if s.journal != nil {
		jerr = s.journal.Close()
	}
	roErr := s.CloseRO()
	if err := s.db.Close(); err != nil {
		return err
	}
	if werr != nil {
		return werr
	}
	if jerr != nil {
		return jerr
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
