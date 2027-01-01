package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// GetMatchBySHA reports the id of the match previously imported from a demo
// with the given sha256. The bool is false when no such match exists.
// It is a plain fenced read (plan §7 step 8.1): the fence on `matches`
// orders it after every write to matches acknowledged before it — the
// read half of the import's read-then-create sequence (the RMW read of
// step 1.2) can no longer slip past a pending write — without routing
// the lookup through the writer as an op.
func (s *Store) GetMatchBySHA(sha string) (int64, bool, error) {
	var id int64
	err := s.queryRow(`SELECT id FROM matches WHERE sha256 = ?`, scrub(sha)).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, false, nil
	case err != nil:
		return 0, false, fmt.Errorf("couldn't look up the match: %w", err)
	}
	return id, true, nil
}

// createMatchRowPayload is CreateMatchRow's op payload; ID is the id the
// allocator handed out at enqueue (plan 4.5 item 2), so the apply inserts
// it explicitly instead of asking AUTOINCREMENT for one. dup is filled by
// the apply when a row with this sha already exists — the residual-window
// backstop for the admission's matchSHAFree check. Nothing reads it now
// (the caller is gone when the apply runs), which is exactly why
// the apply must NOT report it as an error: it commits an empty
// transaction instead, so a duplicate can never halt the writer.
type createMatchRowPayload struct {
	Path string
	SHA  string
	Size int64
	ID   int64
	dup  bool
}

// applyCreateMatchRow inserts the lifecycle row and marks the metrics
// that read the match header behind, in its own transaction.
func applyCreateMatchRow(tx *sql.Tx, p *createMatchRowPayload) error {
	res, err := tx.Exec(
		`INSERT INTO matches (id, path, sha256, size, status, imported_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, scrub(p.Path), scrub(p.SHA), p.Size, models.StatusQueued, time.Now(),
	)
	if err != nil {
		// A row with this sha already exists: an EXPECTED answer, not an
		// apply failure — the op commits an empty transaction and the
		// caller reports the same refusal the admission's pre-check
		// returns (p.dup → errMatchSHATaken), exactly as matchExistsGate
		// does for an unknown id. Returning it instead would halt the
		// whole writer (a Durable apply failure is fail-stop), turning a
		// plain refusal into a dead store. The admission's matchSHAFree
		// check closes this window; the flag keeps the residual one
		// correct if a duplicate still slips through.
		if isUniqueErr(err) {
			p.dup = true
			return nil
		}
		return fmt.Errorf("couldn't create the match: %w", err)
	}
	// The row's own id is the one the allocator reserved at enqueue; the
	// mark must name the row that now exists.
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("couldn't create the match: %w", err)
	}
	if err := markTableWriteBehind(tx, id, "matches"); err != nil {
		return fmt.Errorf("couldn't create the match: %w", err)
	}
	return nil
}

// createMatchRowWrites is CreateMatchRow's table set: the matches header
// insert plus the freshness marks it makes beside it.
var createMatchRowWrites = append([]string{"matches"}, metricMarkTables...)

// errMatchSHATaken is the friendly form of the matches.sha256 UNIQUE
// constraint — ONE spelling for the admission's pre-check (matchSHAFree)
// and the apply's backstop (createMatchRowPayload.dup), so a refusal
// reads the same wherever it is caught (the errMetricNameTaken pattern).
// The sha itself never reaches the player: it is an implementation
// artifact, and the importer's dedupe path already names the match
// ("already imported (match N)") before it ever gets here.
func errMatchSHATaken() error {
	return errors.New("this demo is already in the library")
}

// matchSHAFree refuses a sha another match row already holds. It is the
// pre-enqueue run of the UNIQUE check: it runs inside the admission, on
// the fenced read surface (matchSHAFreeReads over matches), so the
// refusal returns before any op exists and the writer never sees a
// failing apply — a Durable apply failure halts the whole writer, which
// for an expected outcome would turn a plain refusal into a dead store.
// applyCreateMatchRow's dup flag stays as the backstop for the residual
// window between this check and the insert, mapping it to this same
// refusal.
func matchSHAFree(q rowQuerier, sha string) error {
	var id int64
	err := q.QueryRow(`SELECT id FROM matches WHERE sha256 = ?`, scrub(sha)).Scan(&id)
	switch {
	case err == nil:
		return errMatchSHATaken()
	case errors.Is(err, sql.ErrNoRows):
		return nil
	default:
		return fmt.Errorf("couldn't create the match: %w", err)
	}
}

// matchExists reports whether the matches row is present, through the
// caller's read surface (the fenced surface the lifecycle validations
// read): false for an unknown id, the raw driver error otherwise
// (callers wrap it with their own op label). It is the same row read
// applySaveExtracted and applyDeleteMatchData make inside their own
// transactions — one query shape, every call site.
func matchExists(q rowQuerier, id int64) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM matches WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// matchExistsGate is every match row-exists refusal in one place —
// jobExistsGate's twin and for the same reason: an apply's
// not-found answer has no caller to reach, so an unknown id is refused
// before any op exists, on the fence under the matches lock (so no
// earlier op on the header is still pending when the answer is read,
// and no later one can be admitted before this op is enqueued).
//
// It serves both families: SetMatchStatus and DeleteMatchData label the
// driver error with their own op label, and the import facts'
// SaveExtracted / SetPositionMeta pass "saving the match data" — the
// exact wording their apply's backstop used, so the pre-check and the
// backstop stay byte-identical. Two call sites once carried this as a
// second, label-less helper; one canonical gate instead.
func matchExistsGate(q rowQuerier, id int64, label string) error {
	ok, err := matchExists(q, id)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// CreateMatchRow inserts the lifecycle row for a newly accepted demo
// (status queued) and returns its id. The insert is a write to matches, so it
// marks the metrics that read that header behind — a metric counting or
// aggregating matches must not keep serving a library without the new row.
//
// A duplicate sha is refused in the admission (matchSHAFree), not in the
// apply: the check and the enqueue are one critical section, so two
// callers racing the same content produce exactly one row and one
// user-facing refusal. The call returns at the journal acknowledgement
// (admit.go), with the id the allocator handed out at
// enqueue, so nothing here reads the apply's result — the row-exists
// proof is the admission's, and no read-back is needed for an id that
// never came from the row. The apply's dup flag keeps the residual
// window (a matches writer outside the admission, of which there is
// none today) committing an empty transaction instead of failing the
// Durable op; it is the backstop, not an answer.
func (s *Store) CreateMatchRow(path, sha string, size int64) (int64, error) {
	p := &createMatchRowPayload{Path: path, SHA: sha, Size: size, ID: s.ids.next(fencedReads{s}, "matches")}
	if err := s.admit(admitLocks(createMatchRowWrites, matchSHAFreeReads...), func() (writeback.Op, error) {
		if err := matchSHAFree(fencedReads{s}, sha); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("create-match-row", "couldn't create the match", "", createMatchRowWrites, p, applyCreateMatchRow), nil
	}); err != nil {
		return 0, err
	}
	return p.ID, nil
}

// setMatchStatusPayload is SetMatchStatus's op payload: the flip
// itself, owned by the op from enqueue on. The apply also fills the two
// answers the Open-time repair reads back from it (players, built —
// store.go's applyRepairMatches reuses this apply as its canonical
// flip); SetMatchStatus's own caller reads its answers inside the
// admission instead, because the apply runs after the call returns.
type setMatchStatusPayload struct {
	ID     int64
	Status string
	ErrMsg string
	// players is the roster the mark reached, and built whether a career
	// rollup exists to refresh: the repair's record of what the flip
	// touched.
	players []string
	built   bool
}

// applySetMatchStatus updates the status and error, marks the metrics
// the header write reaches (matches plus every pool the flip moves the
// match in or out of, and its map's ready count), and reads whether the
// career rollup is built — all through its own transaction.
func applySetMatchStatus(tx *sql.Tx, p *setMatchStatusPayload) error {
	res, err := tx.Exec(
		`UPDATE matches SET status = ?, error = ? WHERE id = ?`,
		scrub(p.Status), scrub(p.ErrMsg), p.ID,
	)
	if err != nil {
		return fmt.Errorf("couldn't update the match status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("couldn't update the match status: %w", err)
	}
	if n == 0 {
		// An unknown id is the admission's refusal (matchExistsGate), so
		// nothing was written and the transaction commits an empty one:
		// an expected answer is not an apply failure, which for a
		// Durable op would halt the whole writer.
		return nil
	}
	// The status column is a match-header write: a metric that reads matches
	// (its status, or any other column of the row) goes behind for this match
	// and its players' careers.
	//
	// The flip also moves the match in and out of every POOL that counts its
	// rows (only ready matches count), so the mark covers the match's own
	// data tables the way an extract does: a pooled career or library reader
	// that folds player_stats or events through metric('…') must recompute
	// too, not only the statements that join matches. Without it the pooled
	// value keeps serving the pool it had before the flip, fresh, until an
	// unrelated bump moves it — the accident the ready filter exists to end.
	players, err := playerIDsOf(tx, []int64{p.ID})
	if err != nil {
		return fmt.Errorf("couldn't update the match status: %w", err)
	}
	p.players = players
	if err := markMatchWritesBehind(tx, p.ID, matchDataTables(), players); err != nil {
		return fmt.Errorf("couldn't update the match status: %w", err)
	}
	// A status change moves the match in or out of its map's ready count.
	if err := markMatchMapBehind(tx, p.ID); err != nil {
		return fmt.Errorf("couldn't update the match status: %w", err)
	}
	if len(players) == 0 {
		return nil
	}
	// Whether a rollup exists decides whether this flip refreshes it; the
	// repair reads the answer back from the payload (store.go's
	// applyRepairMatches), so it is recorded here, in the flip's own
	// transaction.
	var built bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM player_career)`).Scan(&built); err != nil {
		return fmt.Errorf("couldn't refresh the career: %w", err)
	}
	p.built = built
	return nil
}

// setMatchStatusWrites is SetMatchStatus's table set: the header and the
// freshness marks of both kinds it makes. The career rollup refresh the
// caller enqueues behind the flip writes player_career, not these.
var setMatchStatusWrites = append([]string{"matches"}, metricMarkTables...)

// SetMatchStatus updates the lifecycle status and error of a match row.
// Because a status flip moves the match in or out of the ready pools, it also
// refreshes the career rollup when one exists (see the note at the end): the
// rollup's stored win streak folds ready matches only.
//
// The status write and its marks are one op (Durable: a lost flip strands
// the row in the wrong lifecycle state), admitted (plan 7 Phase
// 7(e)): the call returns once the journal record is fsynced, so every
// answer it needs is read INSIDE the admission, on the fenced read
// surface —
//
//   - the match's existence, the refusal the apply's notFound used to
//     hand back (it has no caller to reach now): matchExistsGate, the
//     same gate and wording DeleteMatchData uses;
//   - the roster and the rollup's state, the inputs of the refresh
//     below. Each read takes its own statement's fence (matches,
//     players, player_career), so a queued match-data write or career
//     rebuild has applied before these answers are read — and the
//     admission's own fence on matches has drained every earlier op on
//     the header.
//
// The refresh itself is enqueued AFTER the flip, so the writer applies
// it behind the flip whatever the two ops' timing is — a second op, so
// a failed refresh still leaves the flip applied.
func (s *Store) SetMatchStatus(id int64, status, errMsg string) error {
	return s.setMatchStatus(id, status, errMsg, false)
}

// SetMatchStatusAnalyzed is SetMatchStatus for the import's publish point,
// after its analyze pass. That pass leaves the career rollup to this flip
// (analytics.ComputeContextDeferCareer), so the refresh is ALWAYS enqueued
// behind the flip for the match's roster, whether or not a rollup exists yet:
// the analyze pass no longer builds it. The rollup is the same one the
// lifecycle refresh below would have built, and it is the only rebuild the
// import queues here. The admission does not read player_career itself; the
// writer still applies ops in FIFO order, so the flip queues behind any
// rebuild already ahead of it.
func (s *Store) SetMatchStatusAnalyzed(id int64, status, errMsg string) error {
	return s.setMatchStatus(id, status, errMsg, true)
}

func (s *Store) setMatchStatus(id int64, status, errMsg string, analyzed bool) error {
	p := &setMatchStatusPayload{ID: id, Status: status, ErrMsg: errMsg}
	var (
		players []string
		built   bool
	)
	err := s.admit(admitLocks(setMatchStatusWrites, matchExistsReads...), func() (writeback.Op, error) {
		if err := matchExistsGate(fencedReads{s}, id, "couldn't update the match status"); err != nil {
			return writeback.Op{}, err
		}
		q := fencedReads{s}
		roster, rerr := playerIDsOf(q, []int64{id})
		if rerr != nil {
			return writeback.Op{}, fmt.Errorf("couldn't update the match status: %w", rerr)
		}
		if !analyzed {
			if err := q.QueryRow(`SELECT EXISTS (SELECT 1 FROM player_career)`).Scan(&built); err != nil {
				return writeback.Op{}, fmt.Errorf("couldn't refresh the career: %w", err)
			}
		}
		players = roster
		return writeback.Durable("set-match-status", "couldn't update the match status", "", setMatchStatusWrites, p, applySetMatchStatus), nil
	})
	if err != nil {
		return err
	}
	// The flip moved the match in or out of every ready pool, and the career
	// rollup's stored win streak folds READY matches only (CareerRebuild):
	// refresh the rollup — and the career values it invalidates — the way
	// DeleteMatch does, or a match that left the pool keeps counting until
	// some later analysis happens to rebuild the career. Two guards keep
	// this a no-op where there is nothing to refresh: a match with no roster
	// contributes no rollup row, and an EMPTY rollup has not been built yet
	// (the analysis that builds it runs the rebuild itself). The refresh is
	// enqueued behind the flip, so it applies after it.
	if len(players) == 0 || (!analyzed && !built) {
		return nil
	}
	return s.RebuildCareerFor(players)
}

// createJobPayload is CreateJob's op payload: the id the allocator
// handed out at enqueue (plan 4.5 item 2), inserted explicitly by the apply.
type createJobPayload struct {
	Kind string
	Path string
	ID   int64
}

// applyCreateJob inserts the queued job row through its own transaction.
func applyCreateJob(tx *sql.Tx, p *createJobPayload) error {
	_, err := tx.Exec(
		`INSERT INTO jobs (id, kind, path, status, stage, progress, error, created_at, match_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, scrub(p.Kind), scrub(p.Path), models.JobQueued, models.StageQueued, 0.0, "", time.Now(), int64(0),
	)
	if err != nil {
		return fmt.Errorf("couldn't create the job: %w", err)
	}
	return nil
}

// CreateJob inserts a queued job for path and returns its id.
//
// The insert raises no refusal and
// the id is the allocator's own, so nothing the apply could learn is
// the caller's answer — the call returns once the journal record has
// fsynced. Every reader of jobs fences on the table (ListJobs, the
// pending-job lookups, the job-exists gates), so a caller that reads the
// row back still sees it.
func (s *Store) CreateJob(kind, path string) (int64, error) {
	p := &createJobPayload{Kind: kind, Path: path, ID: s.ids.next(fencedReads{s}, "jobs")}
	if err := admitOp(s, "create-job", "couldn't create the job", "", jobWrites, p, applyCreateJob); err != nil {
		return 0, err
	}
	return p.ID, nil
}

// jobWrites is every job writer's table set: the jobs table alone (the
// job lifecycle writes nothing else — no freshness mark rides them).
var jobWrites = []string{"jobs"}

// setJobMatchPayload is SetJobMatch's op payload: the link itself. Its
// not-found answer is the admission's, so no out-flag travels with it.
type setJobMatchPayload struct {
	JobID   int64
	MatchID int64
}

// applySetJobMatch links the job to its match through its own
// transaction. An unknown id is unreachable — the admission's
// jobExistsGate refused it before any op existed — so a zero-row UPDATE
// commits empty rather than fail a Durable op (which would halt the
// writer, plan 4.2).
func applySetJobMatch(tx *sql.Tx, p *setJobMatchPayload) error {
	res, err := tx.Exec(`UPDATE jobs SET match_id = ? WHERE id = ?`, p.MatchID, p.JobID)
	if err != nil {
		return fmt.Errorf("couldn't link the job to the match: %w", err)
	}
	if _, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("linking the job to the match: %w", err)
	}
	return nil
}

// SetJobMatch links a job to its match row (unknown job id →
// ErrNotFound).
//
// The job-exists refusal runs inside the admission (plan 4.5 item 1),
// on the fence under the jobs lock, and is the caller's whole answer:
// the call ends at the acknowledgement (admit.go) and never reads the apply's
// result. The link's own write is unconditional — the match id is the
// caller's fact, not a state the store checks.
func (s *Store) SetJobMatch(jobID, matchID int64) error {
	p := &setJobMatchPayload{JobID: jobID, MatchID: matchID}
	return s.admit(admitLocks(jobWrites, jobExistsReads...), func() (writeback.Op, error) {
		if err := jobExistsGate(fencedReads{s}, jobID, "couldn't link the job to the match"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("set-job-match", "couldn't link the job to the match", "", jobWrites, p, applySetJobMatch), nil
	})
}

// updateJobPayload is UpdateJob's op payload: the transition itself.
// Its not-found answer is the admission's, so no out-flag travels with
// it.
type updateJobPayload struct {
	ID       int64
	Status   string
	Stage    string
	Progress float64
	ErrMsg   string
}

// applyUpdateJob stamps the job's lifecycle columns through its own
// transaction. An unknown id is unreachable (the admission's
// jobExistsGate), so a zero-row UPDATE commits empty — never an apply
// failure.
func applyUpdateJob(tx *sql.Tx, p *updateJobPayload) error {
	now := time.Now()
	res, err := tx.Exec(
		`UPDATE jobs SET status = ?, stage = ?, progress = ?, error = ?,
			started_at = CASE WHEN ? = ? AND started_at IS NULL THEN ? ELSE started_at END,
			finished_at = CASE WHEN ? IN (?, ?, ?) THEN ? ELSE finished_at END
		 WHERE id = ?`,
		scrub(p.Status), scrub(p.Stage), p.Progress, scrub(p.ErrMsg),
		scrub(p.Status), models.JobRunning, now,
		scrub(p.Status), models.JobDone, models.JobFailed, models.JobCancelled, now,
		p.ID,
	)
	if err != nil {
		return fmt.Errorf("couldn't update the job: %w", err)
	}
	if _, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("updating the job: %w", err)
	}
	return nil
}

// UpdateJob stamps a job's status/stage/progress/error. Transitioning to
// running stamps started_at (once); done/failed/cancelled stamp
// finished_at. Unknown ids return ErrNotFound.
//
// The job-exists refusal is the admission's (plan 4.5 item 1), the same
// gate and wording CancelJob uses, so it is the caller's whole answer —
// the call ends at the acknowledgement (admit.go). UpdateJob is the explicit
// lifecycle writer: its transition is unconditional, while the guarded
// writers (UpdateJobProgress, CancelJob) keep their status guard in the
// apply, where it decides what the write does.
func (s *Store) UpdateJob(id int64, status, stage string, progress float64, errMsg string) error {
	p := &updateJobPayload{ID: id, Status: status, Stage: stage, Progress: progress, ErrMsg: errMsg}
	return s.admit(admitLocks(jobWrites, jobExistsReads...), func() (writeback.Op, error) {
		if err := jobExistsGate(fencedReads{s}, id, "couldn't update the job"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("update-job", "couldn't update the job", "", jobWrites, p, applyUpdateJob), nil
	})
}

// cancelJobPayload is CancelJob's op payload: the id to cancel. Its
// not-found answer is the admission's, so no out-flag travels with it.
type cancelJobPayload struct {
	ID int64
}

// applyCancelJob cancels a non-terminal job through its own transaction;
// an already-terminal job is left untouched (the guard matches no row).
//
// The status guard is a CONDITIONAL WRITE and stays here (plan 7 (b)):
// it decides what the write does — cancel, or leave a terminal job
// alone — never whether the op errors. An unknown id cannot reach it:
// jobs are never deleted and jobExistsGate admitted this op over an
// existing row, so a zero-row update is a terminal job, not a missing
// one.
func applyCancelJob(tx *sql.Tx, p *cancelJobPayload) error {
	if _, err := tx.Exec(
		`UPDATE jobs SET status = ?, finished_at = ? WHERE id = ? AND status IN (?, ?)`,
		models.JobCancelled, time.Now(), p.ID, models.JobQueued, models.JobRunning,
	); err != nil {
		return fmt.Errorf("couldn't cancel the job: %w", err)
	}
	return nil
}

// CancelJob moves a non-terminal (queued/running) job to cancelled. Jobs
// already terminal are left untouched; unknown ids return ErrNotFound.
//
// The job's existence is the validation (plan 4.5 item 1): it runs
// inside the admission, on the fence, so the refusal returns before any
// op exists — so the gate's refusal is the caller's whole answer
// (plan 7 Phase 7(e)): the apply has no result to hand back. The WHERE status IN (…) guard stays
// INSIDE the apply — it decides what the write does (cancel or leave a
// terminal job alone), never whether the op errors.
func (s *Store) CancelJob(id int64) error {
	p := &cancelJobPayload{ID: id}
	return s.admit(admitLocks(jobWrites, jobExistsReads...), func() (writeback.Op, error) {
		if err := jobExistsGate(fencedReads{s}, id, "couldn't cancel the job"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("cancel-job", "couldn't cancel the job", "", jobWrites, p, applyCancelJob), nil
	})
}

// FindPendingJobByPath returns the newest non-terminal (queued/running)
// job recorded for path — the dedupe key behind Importer.Enqueue (a file
// already in flight never gets a second job, which is what stops a double
// click from turning into a guaranteed "already imported" failure) and
// the pending signal the Library's import-dir row flips on. The bool is
// false when no job is pending for the path.
func (s *Store) FindPendingJobByPath(path string) (models.Job, bool, error) {
	return s.findPendingJob(`path = ?`, scrub(path))
}

// FindPendingJobByMatch returns the newest non-terminal (queued/running)
// job linked to matchID — Importer.Reprocess's coalesce key (one reparse
// in flight per match). The bool is false when none is pending.
func (s *Store) FindPendingJobByMatch(matchID int64) (models.Job, bool, error) {
	return s.findPendingJob(`match_id = ?`, matchID)
}

// findPendingJob runs the one-job lookup behind the two exported forms:
// newest pending job matching where (args bound verbatim), false on no
// row. Callers label their own errors — the two lookups are one query
// shape, not one concept. It is a plain fenced read (plan §7 step 8.1):
// the fence on `jobs` orders it after every pending write to jobs, so
// the import's read-then-create sequence (the RMW read of step 1.2)
// still cannot slip past one, without routing the lookup through the
// writer as an op.
func (s *Store) findPendingJob(where string, args ...any) (models.Job, bool, error) {
	row := s.queryRow(
		`SELECT `+jobsCols+` FROM jobs
		 WHERE `+where+` AND status IN (?, ?)
		 ORDER BY created_at DESC, id DESC LIMIT 1`,
		append(args, models.JobQueued, models.JobRunning)...,
	)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Job{}, false, nil
	}
	if err != nil {
		return models.Job{}, false, fmt.Errorf("couldn't look up the pending job: %w", err)
	}
	return job, true, nil
}

// jobExists reports whether the jobs row is present, through the
// caller's read surface (the fenced surface the lifecycle validations
// read): false for an unknown id, the raw driver error otherwise
// (callers wrap it with their own op label).
func jobExists(q rowQuerier, id int64) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM jobs WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// jobExistsGate is the job-exists refusal of the three lifecycle
// admissions that answer from inside admit (CancelJob, UpdateJob,
// SetJobMatch — plan 4.5 item 1): the apply has no
// not-found answer to hand back, so an unknown id is refused before any
// op exists. jobExists is the ONE row read the answer comes from — the
// applies need no copy of it, because an admitted op's row cannot
// disappear (jobs are never deleted) — and ErrNotFound is the refusal
// itself, byte-identical to what the old apply reported.
func jobExistsGate(q rowQuerier, id int64, label string) error {
	ok, err := jobExists(q, id)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// updateJobProgressPayload is UpdateJobProgress's op payload.
type updateJobProgressPayload struct {
	id       int64
	stage    string
	progress float64
}

// applyUpdateJobProgress stamps stage and progress on a RUNNING job only,
// through its own transaction.
func applyUpdateJobProgress(tx *sql.Tx, p *updateJobProgressPayload) error {
	if _, err := tx.Exec(
		`UPDATE jobs SET stage = ?, progress = ? WHERE id = ? AND status = ?`,
		scrub(p.stage), p.progress, p.id, models.JobRunning,
	); err != nil {
		return fmt.Errorf("couldn't update the job progress: %w", err)
	}
	return nil
}

// UpdateJobProgress stamps stage + job-wide progress on a RUNNING job
// only. The status guard matters: a progress write racing a concurrent
// Cancel must never resurrect a job the store already moved to cancelled
// (UpdateJob has no such guard — it is the explicit lifecycle writer).
// A zero-row update is not an error: progress is advisory and "not
// running" (queued, terminal, or an unknown id) has nothing to write.
//
// It is the one Derived job write: a pending progress stamp is safe to
// lose (the next tick restamps it) and it keys by job, so a queue of
// ticks collapses to the newest one instead of replaying every stage.
//
// Write-back (plan 6.1): the enqueue does not wait for the commit — the
// job list fences on `jobs` when it reads (ListJobs), so the reader sees
// the stamp through the fence and the reporter never queues behind its
// own write. The enqueue's own error (a sealed or halted writer) is still
// returned; a later apply failure drops the stamp, which the next tick
// replaces.
func (s *Store) UpdateJobProgress(id int64, stage string, progress float64) error {
	p := &updateJobProgressPayload{id: id, stage: stage, progress: progress}
	if _, err := s.enqueue(writeback.Derived("update job progress", fmt.Sprintf("job:%d", id), jobWrites, p, applyUpdateJobProgress)); err != nil {
		return fmt.Errorf("update job progress: %w", err)
	}
	return nil
}

// jobsCols is the jobs row read projection (ListJobs and the pending-job
// lookups), pinned to the DDL by TestColumnListConstsMatchSchema.
const jobsCols = `id, kind, path, status, progress, stage, error, created_at, started_at, finished_at, match_id`

// ListJobs returns the most recent jobs, newest first (created_at DESC,
// id DESC), capped at 200. The cap bounds the display list only: jobs is
// an append-forever history table and this query never prunes it —
// trimming the table itself is Tier 2 work.
func (s *Store) ListJobs() ([]models.Job, error) {
	rows, err := s.query(
		`SELECT ` + jobsCols + ` FROM jobs ORDER BY created_at DESC, id DESC LIMIT 200`,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the jobs: %w", err)
	}
	defer rows.Close()
	var jobs []models.Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the jobs: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the jobs: %w", err)
	}
	return jobs, nil
}

func scanJob(row interface{ Scan(...any) error }) (models.Job, error) {
	var (
		j                 models.Job
		created           time.Time
		started, finished sql.NullTime
	)
	err := row.Scan(
		&j.ID, &j.Kind, &j.Path, &j.Status, &j.Progress, &j.Stage, &j.Error,
		&created, &started, &finished, &j.MatchID,
	)
	if err != nil {
		return j, err
	}
	j.CreatedAt = created
	j.StartedAt = nullTimePtr(started)
	j.FinishedAt = nullTimePtr(finished)
	return j, nil
}

// Per-table column lists (G1 — the ONE hand-written list per table). The
// consts below carry the row WITHOUT the match_id key column: SaveExtracted
// prefixes `match_id, ` for the INSERT, the readers select the list
// verbatim. player_stats/rounds/events have no second identical site (the
// read projections interleave joined display names and computed columns —
// eventRowCols, roundRowSelect, GetScoreboard), so they are named here for
// the schema test to pin against the DDL instead.
const (
	// The import's INSERT lists (the team keys — player_stats.team and won, rounds.winner_team,
	// round_economy.team, round_player_sides.team — are the TeamSides derivation's, so the import
	// names every other column and leaves those to their DEFAULT).
	playerStatsCols = `steam_id, side, name, mvps, score, map`

	roundCols = `number, winner, reason, start_tick, win_tick,
		mvp, mvp_reason, equip_ct, equip_t, bomb_site, freeze_end_tick, round_end_tick`

	roundEconomyCols = `round, side, equip_value, money_sampled_sum, money_samples, spent`

	// round and observed_round are both the import's round open at dispatch: analysis
	// (RoundAttribution) rewrites round to the attributed round and leaves observed_round.
	eventCols = `seq, tick, round, observed_round, kind, attacker, victim, assister, weapon,
		headshot, wallbang, noscope, through_smoke, attacker_blind, attacker_inair, assisted_flash, distance,
		hitgroup, dmg, victim_health, victim_armor, site, detail_json, raw_json, pos_x, pos_y, pos_z, apos_x, apos_y, apos_z, post_match`

	// chatCols is the chat row WITHOUT match_id; the reader additionally
	// selects `id, ` + it + `, decrypted` (decrypted is M4 provenance with
	// a column default — no writer names it).
	chatCols = `tick, round, steam_id, name, text, kind, channel`

	// soundEventsCols is the sound_events row WITHOUT match_id (G1);
	// SaveExtracted's INSERT uses this list, pinned to the DDL by
	// TestColumnListConstsMatchSchema.
	soundEventsCols = `tick, round, steam_id, kind, material, team_prefix, sos_name`
)

// saveExtractedPayload is SaveExtracted's op payload: the match's
// extract output, owned by the op from enqueue on (the writer applies it
// after the importer has moved on). It carries no not-found out-flag:
// the row-exists refusal is the admission's (SaveExtracted below), so
// nothing the apply could report travels with a payload whose caller is
// already gone (admit.go: the call ends at the acknowledgement).
type saveExtractedPayload struct {
	MatchID int64
	EM      *models.ExtractedMatch
}

// applySaveExtracted persists a complete extract output for one match in
// a single transaction: existing child rows are deleted, all children are
// inserted (events numbered seq=0..n in slice order), and the matches
// header is updated from the extract with status set to parsing (the
// analyze stage makes it ready). Lifecycle columns path/sha256/size are
// kept, and the first extracted_at stamp is kept. A second call replaces
// the first. An unknown match id writes nothing: the admission proved the
// row exists (SaveExtracted), so a residual miss commits an EMPTY
// transaction rather than fail a Durable op (which would halt the whole
// writer) — and reports to nobody anyway.
func applySaveExtracted(tx *sql.Tx, p *saveExtractedPayload) error {
	matchID, em := p.MatchID, p.EM
	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM matches WHERE id = ?`, matchID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("saving the match data: %w", err)
	}
	oldPlayers, err := playerIDsOf(tx, []int64{matchID})
	if err != nil {
		return err
	}
	for _, table := range childTables {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE match_id = ?`, matchID); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}
	// A reprocess changes the match's facts, so its floor scan is stale (it goes
	// with its match explicitly). The zone linkages and their ZoneLinks stamp go
	// with childTables (event_zones, match_derivation_stamps).
	if _, err := tx.Exec(`DELETE FROM floor_scans WHERE match_id = ?`, matchID); err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO match_content_identity (match_id, content_sha256, computed_at)
		VALUES (?, ?, ?)`, matchID, em.ContentSHA256, time.Now().UTC()); err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}

	teamsStmt, err := tx.Prepare(
		`INSERT INTO teams (match_id, side, name, flag, score)
		 VALUES (?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer teamsStmt.Close()
	for _, t := range em.Teams {
		if _, err := teamsStmt.Exec(matchID, scrub(t.Side), scrub(t.Name), scrub(t.Flag), t.Score); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	playersStmt, err := tx.Prepare(
		`INSERT INTO players (match_id, steam_id, name, is_bot, side, clan_tag, crosshair_code,
			rank, rank_type, wins, ping, final_alive, final_state_present)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer playersStmt.Close()
	for _, p := range em.Players {
		if _, err := playersStmt.Exec(
			matchID, scrub(p.SteamID), scrub(p.Name), b2i(p.IsBot), scrub(p.Side), scrub(p.ClanTag),
			scrub(p.CrosshairCode), p.Rank, p.RankType, p.Wins, p.Ping, b2i(p.FinalAlive), b2i(p.FinalStatePresent),
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	// The score line's team captains (team_captains): the roster rows just
	// written are the pick's input, so the row lands in THIS transaction
	// with them — a captain row is never readable without its roster (the
	// `team_<player>` names need both). No row when neither side records a
	// representative (the reads keep their neutral fallback).
	if a, b := captainsOf(em); a != "" || b != "" {
		if _, err := tx.Exec(
			`INSERT INTO team_captains (match_id, captain_a_steam_id, captain_b_steam_id) VALUES (?, ?, ?)`,
			matchID, scrub(a), scrub(b),
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	// The team keys (player_stats.team and won, rounds.winner_team, matches.winner_team,
	// round_economy.team, round_player_sides.team) are NOT written here: they apply the
	// side-switch rule, which is analysis (the TeamSides derivation writes them with its
	// stamp, store.ReplaceTeamSidesTx). Import stores the per-side facts only.

	statsStmt, err := tx.Prepare(
		`INSERT INTO player_stats (match_id, ` + playerStatsCols + `)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer statsStmt.Close()
	for _, ps := range em.PlayerStats {
		if _, err := statsStmt.Exec(
			matchID, scrub(ps.SteamID), scrub(ps.Side), scrub(ps.Name), ps.MVPs, ps.Score,
			scrub(em.Match.Map),
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	roundsStmt, err := tx.Prepare(
		`INSERT INTO rounds (match_id, ` + roundCols + `)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer roundsStmt.Close()
	models.StampRoundEnds(em.Rounds, em.Match.DurationTicks)
	for _, r := range em.Rounds {
		if _, err := roundsStmt.Exec(
			matchID, r.Number, scrub(r.Winner), scrub(r.Reason), r.StartTick, r.WinTick,
			scrub(r.MVP), scrub(r.MVPReason), r.EquipCT, r.EquipT,
			scrub(r.BombSite), r.FreezeEndTick, r.RoundEndTick,
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	sidesStmt, err := tx.Prepare(
		`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer sidesStmt.Close()
	for _, rs := range em.RoundSides {
		if _, err := sidesStmt.Exec(matchID, rs.Round, scrub(rs.SteamID), scrub(rs.Side)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	moneyStmt, err := tx.Prepare(
		`INSERT INTO round_player_money (match_id, round, steam_id, money_start, equip, spent) VALUES (?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer moneyStmt.Close()
	for _, rm := range em.RoundMoney {
		if _, err := moneyStmt.Exec(matchID, rm.Round, scrub(rm.SteamID), rm.MoneyStart, rm.Equip, rm.Spent); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	freezeStmt, err := tx.Prepare(
		`INSERT INTO round_player_freeze_equip (match_id, round, steam_id, side, equip) VALUES (?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer freezeStmt.Close()
	for _, fe := range em.RoundFreezeEquip {
		if _, err := freezeStmt.Exec(matchID, fe.Round, scrub(fe.SteamID), scrub(fe.Side), fe.Equip); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	// The freeze-end loadouts (round_player_freeze_gear): one row per item
	// type per player per round, keyed exactly like the value rows above.
	gearStmt, err := tx.Prepare(
		`INSERT INTO round_player_freeze_gear (match_id, round, steam_id, item, qty, original_owner) VALUES (?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer gearStmt.Close()
	for _, g := range em.RoundFreezeGear {
		if _, err := gearStmt.Exec(matchID, g.Round, scrub(g.SteamID), scrub(g.Item), g.Qty, scrub(g.OriginalOwner)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	deathInvStmt, err := tx.Prepare(
		`INSERT OR IGNORE INTO death_inventory (match_id, tick, round, steam_id, slot, kind, item, mag, reserve) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer deathInvStmt.Close()
	for _, di := range em.DeathInventory {
		if _, err := deathInvStmt.Exec(matchID, di.Tick, di.Round, scrub(di.SteamID), di.Slot, scrub(di.Kind), scrub(di.Item), di.Mag, di.Reserve); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	deathPosStmt, err := tx.Prepare(
		`INSERT OR IGNORE INTO death_positions (match_id, round, tick, steam_id, x, y, z, alive) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer deathPosStmt.Close()
	for _, dp := range em.DeathPositions {
		alive := 0
		if dp.Alive {
			alive = 1
		}
		if _, err := deathPosStmt.Exec(matchID, dp.Round, dp.Tick, scrub(dp.SteamID), dp.X, dp.Y, dp.Z, alive); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	econStmt, err := tx.Prepare(
		`INSERT INTO round_economy (match_id, ` + roundEconomyCols + `)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer econStmt.Close()
	for _, e := range em.RoundEconomy {
		if _, err := econStmt.Exec(matchID, e.Round, scrub(e.Side), e.EquipValue, e.MoneySampledSum, e.MoneySamples, e.Spent); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	eventsStmt, err := tx.Prepare(
		`INSERT INTO events (match_id, ` + eventCols + `)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer eventsStmt.Close()
	for i, e := range em.Events {
		if _, err := eventsStmt.Exec(
			matchID, i, e.Tick, e.Round, e.Round, scrub(e.Kind), scrub(e.Attacker), scrub(e.Victim),
			scrub(e.Assister), scrub(e.Weapon), b2i(e.Headshot), b2i(e.Wallbang), b2i(e.Noscope),
			b2i(e.ThroughSmoke), b2i(e.AttackerBlind), nb2i(e.AttackerInAir), b2i(e.AssistedFlash), e.Distance, scrub(e.Hitgroup),
			e.Dmg, e.VictimHealth, e.VictimArmor, scrub(e.Site), scrub(e.DetailJSON), scrub(e.RawJSON),
			nvl(e.PosX), nvl(e.PosY), nvl(e.PosZ),
			nvl(e.AttackerPosX), nvl(e.AttackerPosY), nvl(e.AttackerPosZ), b2i(e.PostMatch),
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	genericStmt, err := tx.Prepare(
		`INSERT INTO generic_events (match_id, name, tick, round, observed_round, payload_json) VALUES (?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer genericStmt.Close()
	for _, g := range em.GenericEvents {
		if _, err := genericStmt.Exec(matchID, scrub(g.Name), g.Tick, g.Round, g.Round, scrub(g.PayloadJSON)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	chatStmt, err := tx.Prepare(
		`INSERT INTO chat (match_id, observed_round, ` + chatCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer chatStmt.Close()
	for _, c := range em.Chat {
		if _, err := chatStmt.Exec(matchID, c.Round, c.Tick, c.Round, scrub(c.SteamID), scrub(c.Name), scrub(c.Text), scrub(c.Kind), scrub(c.Channel)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	soundStmt, err := tx.Prepare(
		`INSERT INTO sound_events (match_id, observed_round, ` + soundEventsCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer soundStmt.Close()
	for _, se := range em.SoundEvents {
		if _, err := soundStmt.Exec(matchID, se.Round, se.Tick, se.Round, scrub(se.SteamID), scrub(se.Kind), scrub(se.Material), scrub(se.TeamPrefix), scrub(se.SOSName)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	warnStmt, err := tx.Prepare(`INSERT INTO warnings (match_id, seq, message) VALUES (?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	defer warnStmt.Close()
	for i, w := range em.Warnings {
		if _, err := warnStmt.Exec(matchID, i, scrub(w)); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}

	m := em.Match
	// ONE matches list: the SET clause walks matchColumns, skipping the
	// columns other writers own (path/sha256/size = lifecycle,
	// position_* = sidecar), so the extract write can never drift from
	// GetMatch's SELECT list.
	set := make([]string, 0, len(matchColumns))
	for _, c := range matchColumns {
		if matchOwnedElsewhere[c] {
			continue
		}
		if c == "extracted_at" {
			// The first extraction stamps the row; a reprocess keeps it, so the row keeps its place.
			set = append(set, "extracted_at = COALESCE(extracted_at, ?)")
			continue
		}
		set = append(set, c+" = ?")
	}
	res, err := tx.Exec(
		`UPDATE matches SET `+strings.Join(set, ", ")+` WHERE id = ?`,
		scrub(m.Map), m.PatchVersion, m.TickRate, m.DurationTicks, m.PlaybackTimeS, m.Frames,
		scrub(m.ServerName), scrub(m.ClientName), scrub(m.GameDir), scrub(m.NetProto), b2i(m.IsPOV),
		m.RealRounds, m.ScoreCT, m.ScoreT, m.HalfCT, m.HalfT, m.SideSwitches,
		m.EntityClasses, m.EndEntityCount, scrub(m.ParserVersion), m.ExtractedAt, m.ParseMS,
		m.WarningsCount, models.StatusParsing, "", m.EncryptedMessages, m.MpMaxRounds, m.MpStartingLosses, matchID,
	)
	if err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	if err := affectedOrNotFound(res, "saving the match data"); err != nil {
		return err
	}
	// The voice presence row. Test doubles and hand-built matches carry no
	// voice provenance (Status ""); for them no row is written, and MatchVoice
	// reports not-found. Every real extract sets Status.
	if em.Voice.Status != "" {
		if _, err := tx.Exec(
			`INSERT INTO match_voice (match_id, status, voice_messages, chunks, speakers, casters)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			matchID, em.Voice.Status, em.Voice.VoiceMessages, em.Voice.Chunks, em.Voice.Speakers, em.Voice.Casters,
		); err != nil {
			return fmt.Errorf("saving the match data: %w", err)
		}
	}
	// Every player the save replaced, before and after: a reprocess can drop
	// a player whose career the old rows fed.
	newPlayers, err := playerIDsOf(tx, []int64{matchID})
	if err != nil {
		return err
	}
	if err := markMatchWritesBehind(tx, matchID, matchDataTables(), append(oldPlayers, newPlayers...)); err != nil {
		return fmt.Errorf("saving the match data: %w", err)
	}
	return nil
}

// saveExtractedWrites is SaveExtracted's table set: every child table the
// save replaces (childTables, metric stores included — a reprocess clears
// them), floor_scans (a reprocess stales the match's scan), the matches
// header and the freshness marks the save makes beside them.
var saveExtractedWrites = func() []string {
	out := append([]string{}, childTables...)
	out = append(out, "floor_scans", "matches")
	return append(out, metricMarkTables...)
}()

// SaveExtracted persists a complete extract output for one match in a
// single transaction (applySaveExtracted). It is Durable: a lost extract
// loses the demo's rows, which nothing else can rebuild without a
// reprocess.
//
// CLASS (plan 7 Phase 7): an admission — the caller returns once
// the journal record has fsynced, so the import pipeline moves on and
// the rows land behind it (every later read of these tables fences on
// this op, which is what ReplayRows/ReplayDetails already rely on). Its
// ONE refusal — an unknown match id, ErrNotFound — runs inside the
// admission on the fenced surface (matchRowExists over matches, under
// the matches lock, so no delete of the row can land between the check
// and the enqueue); the apply keeps the same empty-commit backstop for
// the residual window rather than failing a Durable op.
func (s *Store) SaveExtracted(matchID int64, em *models.ExtractedMatch) error {
	p := &saveExtractedPayload{MatchID: matchID, EM: em}
	return s.admit(admitLocks(saveExtractedWrites, matchExistsReads...), func() (writeback.Op, error) {
		if err := matchExistsGate(fencedQuerier{s}, matchID, "saving the match data"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("save-extracted", "saving the match data", "", saveExtractedWrites, p, applySaveExtracted), nil
	})
}

// setPositionMetaPayload is SetPositionMeta's op payload. It carries no
// not-found out-flag: the row-exists refusal is the admission's
// (SetPositionMeta below), so nothing the apply could report travels
// with a payload whose caller is already gone (admit.go: the call ends
// at the acknowledgement).
type setPositionMetaPayload struct {
	MatchID    int64
	SampleRate int
	Frames     int
	Encoding   string
}

// applySetPositionMeta records the sidecar's mirror columns on the match
// row through its own transaction, and marks the metrics that read the
// header behind; an unknown id writes nothing. The admission proved the
// row exists, so a residual miss commits an EMPTY transaction rather
// than fail a Durable op (which would halt the whole writer) — and
// reports to nobody anyway.
func applySetPositionMeta(tx *sql.Tx, p *setPositionMetaPayload) error {
	res, err := tx.Exec(
		`UPDATE matches SET sample_rate = ?, position_frames = ?, position_encoding = ? WHERE id = ?`,
		p.SampleRate, p.Frames, p.Encoding, p.MatchID,
	)
	if err != nil {
		return fmt.Errorf("couldn't save the position data: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("recording the position data: %w", err)
	}
	if n == 0 {
		return nil
	}
	// A match-header write: metrics that read matches go behind for it.
	if err := markTableWriteBehind(tx, p.MatchID, "matches"); err != nil {
		return fmt.Errorf("couldn't save the position data: %w", err)
	}
	return nil
}

// setPositionMetaWrites is SetPositionMeta's table set: the header and
// the freshness marks it makes beside it.
var setPositionMetaWrites = append([]string{"matches"}, metricMarkTables...)

// SetPositionMeta records the position sidecar's mirror columns on the
// match row (sample rate, frame count, encoding). Callers write it
// from sidecar.Writer.Close's meta after a successful parse; 0 values and an
// empty encoding mean "no sidecar". Unknown ids return ErrNotFound —
// the admission's refusal (matchRowExists), which is why the call
// returns at the journal
// record's fsync, never reading the apply's result, and every later
// read of matches fences on this op.
func (s *Store) SetPositionMeta(matchID int64, sampleRate, frames int, encoding string) error {
	p := &setPositionMetaPayload{MatchID: matchID, SampleRate: sampleRate, Frames: frames, Encoding: encoding}
	return s.admit(admitLocks(setPositionMetaWrites, matchExistsReads...), func() (writeback.Op, error) {
		if err := matchExistsGate(fencedQuerier{s}, matchID, "saving the match data"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("set-position-meta", "couldn't save the position data", "", setPositionMetaWrites, p, applySetPositionMeta), nil
	})
}

// deleteMatchDataPayload is DeleteMatchData's op payload: the match to
// remove. Its not-found answer and the roster the caller refreshes are
// the admission's — the apply runs after the call returns.
type deleteMatchDataPayload struct {
	ID int64
}

// applyDeleteMatchData removes a match row and all of its child data in
// its own transaction, marking behind every metric the delete reaches
// (and its map's ready count) before the rows go.
func applyDeleteMatchData(tx *sql.Tx, p *deleteMatchDataPayload) error {
	id := p.ID
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM matches WHERE id = ?`, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// An unknown id is the admission's refusal (matchExistsGate),
			// so nothing was written and the transaction commits an empty
			// one: an expected answer is not an apply failure, which for
			// a Durable op would halt the whole writer.
			return nil
		}
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	// The players whose career this delete changes (read before their rows go).
	steamIDs, err := playerIDsOf(tx, []int64{id})
	if err != nil {
		return err
	}
	// The deleted match's data leaves: every metric it fed goes behind (a
	// library-wide one as a whole, a per-match one for this match only).
	if err := markMatchWritesBehind(tx, id, matchDataTables(), steamIDs); err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	// The deleted match leaves its map's ready count (while its map is still on the row).
	if err := markMatchMapBehind(tx, id); err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	for _, table := range childTables {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE match_id = ?`, id); err != nil {
			return fmt.Errorf("couldn't delete the match data: %w", err)
		}
	}
	// Floor spots are NOT deleted here: they belong to the map (see schema.sql).
	if _, err := tx.Exec(`DELETE FROM floor_scans WHERE match_id = ?`, id); err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	// The match's pinned throws go with it: a pin is a snapshot of one of
	// the match's throws, so it cannot outlive the match. (Not in childTables:
	// a reprocess clears childTables and must keep the pins.)
	if _, err := tx.Exec(`DELETE FROM utility_pins WHERE match_id = ?`, id); err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM matches WHERE id = ?`, id); err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	return nil
}

// deleteMatchAndNotesWrites is the user's delete's table set: the match delete's, and the annotation
// tables the notes cascade removes.
var deleteMatchAndNotesWrites = append(append([]string{}, deleteMatchDataWrites...), annotationWrites...)

// applyDeleteMatchAndNotes is the user's delete: the notes cascade reads the match's content hash, so
// it runs before the match rows (and their identity row) go, in the same transaction.
func applyDeleteMatchAndNotes(tx *sql.Tx, p *deleteMatchDataPayload) error {
	if err := applyMatchNotesCascade(tx, p.ID); err != nil {
		return err
	}
	return applyDeleteMatchData(tx, p)
}

// applyMatchNotesCascade removes the notes on a match's content (every annotator's document, record
// and picture reference) unless another match row still holds that content: a .dem and its .dem.zst
// share the notes, and they go with the last copy. A match with no identity row holds no notes. The
// pictures the references held are left to the sweep (annotation_media rows with no reference go
// after their grace).
func applyMatchNotesCascade(tx *sql.Tx, id int64) error {
	var hash string
	err := tx.QueryRow(`SELECT content_sha256 FROM match_content_identity WHERE match_id = ?`, id).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	var other int
	err = tx.QueryRow(`SELECT 1 FROM match_content_identity WHERE content_sha256 = ? AND match_id <> ? LIMIT 1`, hash, id).Scan(&other)
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("couldn't delete the match data: %w", err)
	}
	for _, q := range []string{
		`DELETE FROM annotation_media_refs WHERE match_hash = ?`,
		`DELETE FROM annotation_records WHERE match_hash = ?`,
		`DELETE FROM annotation_documents WHERE match_hash = ?`,
	} {
		if _, err := tx.Exec(q, hash); err != nil {
			return fmt.Errorf("couldn't delete the match data: %w", err)
		}
	}
	return nil
}

// MatchNotesOnDelete reports what deleting the match would do to its notes: how many notes (all
// annotators) sit on its content, and whether another match row keeps them. Records is 0 for a match
// with no identity or no notes.
func (s *Store) MatchNotesOnDelete(id int64) (models.MatchNotesOnDelete, error) {
	var out models.MatchNotesOnDelete
	q := fencedReads{s}
	var hash string
	err := q.QueryRow(`SELECT content_sha256 FROM match_content_identity WHERE match_id = ?`, id).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("couldn't read the match's notes: %w", err)
	}
	if err := q.QueryRow(`SELECT COUNT(*) FROM annotation_records WHERE match_hash = ?`, hash).Scan(&out.Records); err != nil {
		return out, fmt.Errorf("couldn't read the match's notes: %w", err)
	}
	var other int
	err = q.QueryRow(`SELECT 1 FROM match_content_identity WHERE content_sha256 = ? AND match_id <> ? LIMIT 1`, hash, id).Scan(&other)
	switch {
	case err == nil:
		out.Kept = true
	case !errors.Is(err, sql.ErrNoRows):
		return out, fmt.Errorf("couldn't read the match's notes: %w", err)
	}
	return out, nil
}

// deleteMatchDataWrites is DeleteMatchData's table set: every child table
// it removes, floor_scans, utility_pins, the matches row itself and the
// freshness marks it makes before the rows go.
var deleteMatchDataWrites = func() []string {
	out := append([]string{}, childTables...)
	out = append(out, "floor_scans", "utility_pins", "matches")
	return append(out, metricMarkTables...)
}()

// DeleteMatchData removes a match row and all of its child data (the
// childTables) in one transaction, and leaves its notes: the notes are keyed by
// content, so a re-import, a reparse or a cancelled import (which all come
// through here) must never lose them. Returns ErrNotFound when no such match exists.
//
// The delete is Durable: a lost delete leaves a demo the user removed
// sitting in the library. It is an admission (plan 7 Phase
// 7(e)): the match-exists refusal (matchExistsGate) and the roster the
// career refresh needs are read inside it, on the fenced read surface —
// the roster read takes its own statement's fence on players, so a
// queued write to the match's rows has applied before the answer is
// read, and the admission's fence on matches has drained every earlier
// op on the header. The refresh is then enqueued BEHIND the delete, so
// the writer applies it after the rows are gone (a second op, so a
// failed refresh still leaves the delete applied).
func (s *Store) DeleteMatchData(id int64) error {
	return s.deleteMatch(id, false)
}

// DeleteMatchDataAndNotes is the user's delete of a match: DeleteMatchData, and in the same
// transaction the notes on the match's content when no other match row still holds that content
// (see applyMatchNotesCascade). Only the library's DeleteMatch calls it.
func (s *Store) DeleteMatchDataAndNotes(id int64) error {
	return s.deleteMatch(id, true)
}

// deleteMatch is the shared admission of both deletes: the kind, its table set and its apply are the
// only difference, so the notes cascade cannot be reached by any other path.
func (s *Store) deleteMatch(id int64, withNotes bool) error {
	p := &deleteMatchDataPayload{ID: id}
	kind, writes, apply := "delete-match-data", deleteMatchDataWrites, applyDeleteMatchData
	reads := matchExistsReads
	if withNotes {
		kind, writes, apply = "delete-match-and-notes", deleteMatchAndNotesWrites, applyDeleteMatchAndNotes
		reads = append(append([]string{}, matchExistsReads...), annotationReads...)
	}
	var roster []string
	err := s.admit(admitLocks(writes, reads...), func() (writeback.Op, error) {
		if err := matchExistsGate(fencedReads{s}, id, "couldn't delete the match data"); err != nil {
			return writeback.Op{}, err
		}
		// Read BEFORE the enqueue: the delete's own apply removes these
		// rows, and the apply has no answer to read back.
		ids, rerr := playerIDsOf(fencedReads{s}, []int64{id})
		if rerr != nil {
			return writeback.Op{}, rerr
		}
		roster = ids
		return writeback.Durable(kind, "couldn't delete the match data", "", writes, p, apply), nil
	})
	if err != nil {
		return err
	}
	// The deleted match's rows leave the library — refresh the career
	// rollup so profiles stay correct (M3: LibraryService.DeleteMatch →
	// rebuild). Only the career values of metrics that read a table this
	// delete changed are cleared (invalidateCareerValues).
	return s.RebuildCareerFor(roster)
}

// affectedOrNotFound turns a zero-row UPDATE into ErrNotFound.
func affectedOrNotFound(res sql.Result, op string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// replaceMatchRowsTx is the canonical delete-then-insert of one match's child
// table inside the caller's transaction, plus its write-behind mark: DELETE
// FROM <table> WHERE match_id = ?, prepare INSERT INTO <table> (<cols>) VALUES
// (?, …) — placeholders derived from the column list — fill n rows in slice
// order. The caller commits (the derivation writers run several tables in one
// commit). op wraps the delete/prepare failures with the caller's label; fill
// returns its per-row error ALREADY labeled (row errors carry context the
// helper cannot know, e.g. a row index), so they pass through unwrapped.
func replaceMatchRowsTx(tx *sql.Tx, op, table, cols string, matchID int64, n int, fill func(*sql.Stmt, int) error) error {
	if err := replaceMatchRowsIn(tx, op, table, cols, matchID, n, fill); err != nil {
		return err
	}
	if err := markTableWriteBehind(tx, matchID, table); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// replaceMatchRowsIn is the delete-then-insert body of replaceMatchRowsTx, run
// inside the caller's transaction (several tables in one commit share it).
// The caller marks the write-behind and commits.
func replaceMatchRowsIn(tx *sql.Tx, op, table, cols string, matchID int64, n int, fill func(*sql.Stmt, int) error) error {
	if _, err := tx.Exec(`DELETE FROM `+table+` WHERE match_id = ?`, matchID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	// n columns → n-1 commas → n placeholders (`?,?,?`).
	placeholders := strings.Repeat("?,", strings.Count(cols, ",")) + "?"
	stmt, err := tx.Prepare(`INSERT INTO ` + table + ` (` + cols + `) VALUES (` + placeholders + `)`)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer stmt.Close()
	for i := 0; i < n; i++ {
		if err := fill(stmt, i); err != nil {
			return err
		}
	}
	return nil
}

// markTableWriteBehind is markMatchWritesBehind for a write to one table of
// one match: it reads the match's players inside the caller's transaction.
func markTableWriteBehind(tx *sql.Tx, matchID int64, table string) error {
	players, err := playerIDsOf(tx, []int64{matchID})
	if err != nil {
		return err
	}
	return markMatchWritesBehind(tx, matchID, []string{table}, players)
}
