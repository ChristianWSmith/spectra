package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the stored-metrics VALUE surface (stored-metrics design
// §4): THE canonical behind predicate, the compute pass's two-phase
// per-metric writers (delete → insert), and the write-handle plan
// runner. There is NO schema here — metric_values is the W1 baseline
// table (schema.sql); this file only reads and writes it.

// MetricCoverage is one metric's answer to the behind predicate.
//
//	Behind      the metric needs a recompute (see MetricCoverage — the
//	            ONE spelling the sweep AND the read-state surface share)
//	HasFresh    true when some row carries both live stamps (metric_version
//	            >= the metric's live version, and for a match-bound row
//	            derivation stamps current against the published
//	            fingerprints) — the canonical read's supply
//	            (stale rows are never counted here, so a metric can
//	            report Behind with HasFresh false while outdated rows
//	            physically exist: present-but-invisible, design §4's
//	            crash matrix). Computed as an EXISTS (presence), not a
//	            COUNT: every reader needs only zero-or-not.
//	FreshRows   1 when HasFresh, else 0. Presence, not a row count; kept
//	            so existing readers keep their field.
type MetricCoverage struct {
	MetricID  int64
	Behind    bool
	HasFresh  bool
	FreshRows int
	// Enabled is false for a disabled metric; it never reads behind and the sweep never computes it.
	Enabled bool
	// BehindMatches is the per-unit answer for a :match_id metric: the
	// ready matches with no fresh run record. Behind is true when this is
	// non-empty (or another unit is behind). Other matches keep their fresh
	// values, so a per-match read answers from its own unit.
	BehindMatches []int64
	// BehindSteams is the per-player answer for a :steam_id metric: the
	// humans of ready matches with no fresh run record. Behind is true when
	// this is non-empty. A player not listed reads fresh for this metric.
	BehindSteams []string
}

// metricValueFreshCond is THE row-level freshness test (the behind
// predicate's row clause, negated): a row is fresh iff it was computed
// under the metric's CURRENT version and, for a match-bound row, from
// analysis stamps that are current against the published fingerprints.
// Stamps are INTERNAL-ONLY (never rendered); metric_version defaults to 0,
// so an unstamped row fails and reads as behind. Kept as one const so
// the sweep's selection, the canonical read and any coverage query can
// never spell the comparison differently (design §4: one spelling).
//
// The derivation stamps count only where the row's match has them: a
// MATCH-BOUND row (v.match_id > 0 — a match or round unit) is fresh only
// when every derivation its touched set reads is current for that match
// (rowStampsCurrentSQL). Rows with v.match_id = 0 (career, map, library)
// carry no single match, so the clause passes for them and they are
// judged by their run records and the pool probe instead (see UnitFresh).
// A fact-only metric touches no derivation, so its rows never take the
// stamp clause: it stays fresh across an analysis change, because nothing
// it reads was computed under the rules.
var metricValueFreshCond = `v.metric_version >= m.version AND (v.match_id = 0 OR ` + rowStampsCurrentSQL + `)`

// MetricCoverage reports every metric's coverage, in the canonical
// metric-list order (metricOrder — builtin → user → plugin, name ASC), so
// callers get a stable ordering without a second sort.
//
// Behind is decided in Go, not in the SQL: a disabled metric is never behind;
// a metric whose touched set is empty is behind; every other metric is
// behind iff rawBehind reports a unit (library-wide, each ready match, each
// ready human, or each ready round, per the metric's bind shape) with no run
// record at the current metric version and rule version. staleSteamUnits
// lists the per-player units behind for a :steam_id metric. The SQL supplies
// HasFresh (an EXISTS over the rows passing metricValueFreshCond) and the
// enabled flag only.
//
// Partitioning is the statement's dim column (ruling 51): the coverage
// predicate does not read dims, so a new dim value does not by itself mark
// a metric behind.
//
// The library-empty guards live in rawBehind: an empty library owes no
// library-wide or per-match unit, so not-behind + zero rows is the no-data
// state, never an infinite recompute loop. A newly imported match or a
// cleared career bucket reads behind through its missing run records, with
// no persisted target state. A dependency chain is not spelled here: a
// save's cascade bump moves every transitive dependent's own version
// (SaveMetricWithDeps), and input-regeneration deletes clear the dependents'
// run records too, so the chain is covered by the run-record check. The read
// gate takes the forward closure of a unit it computes: an upstream behind is
// recomputed before any dependent that reads it.
func (s *Store) MetricCoverage() ([]MetricCoverage, error) {
	return s.metricCoverage(true)
}

func (s *Store) metricCoverage(withFresh bool) ([]MetricCoverage, error) {
	freshCol := `0`
	if withFresh {
		freshCol = `EXISTS (SELECT 1 FROM metric_values v WHERE v.metric_id = m.id AND ` + metricValueFreshCond + `)`
	}
	rows, err := s.query(
		// The run form (run_expr), not the macro form: the gate analyzes SQL, and a macro
		// form such as {{DAMAGE_ROUND_CTE}} is refused, which would read the metric behind.
		// A row saved without a run form (run_expr '') is plain SQL, so its expr stands.
		`SELECT m.id, CASE WHEN m.run_expr <> '' THEN m.run_expr ELSE m.expr END, m.touched, m.version,
			` + freshCol + ` AS has_fresh, m.enabled
		FROM metrics m
		ORDER BY ` + metricOrder,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
	}
	defer rows.Close()
	type pending struct {
		cov     MetricCoverage
		expr    string
		touched string
		version int
	}
	var list []pending
	for rows.Next() {
		var p pending
		var enabled, hasFresh int
		if err := rows.Scan(&p.cov.MetricID, &p.expr, &p.touched, &p.version, &hasFresh, &enabled); err != nil {
			return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
		}
		p.cov.HasFresh = hasFresh != 0
		if p.cov.HasFresh {
			p.cov.FreshRows = 1
		}
		p.cov.Enabled = enabled != 0
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
	}
	// Classification runs after the cursor closes: a raw metric's coverage
	// is its own run-record predicate (rawBehind), never the sugar clauses
	// above, and a metric whose touched set is unknown ('') reads behind,
	// never fresh.
	_ = rows.Close()
	out := make([]MetricCoverage, 0, len(list))
	for _, p := range list {
		c := p.cov
		if !c.Enabled {
			// A disabled metric is never behind: nothing is pending for it.
			c.Behind, c.BehindMatches, c.BehindSteams = false, nil, nil
			out = append(out, c)
			continue
		}
		switch p.touched {
		case "":
			c.Behind = true
		default:
			behind, units, err := s.rawBehind(c.MetricID, p.version, p.touched, p.expr)
			if err != nil {
				return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
			}
			c.Behind = behind
			c.BehindMatches = units
			steams, err := s.staleSteamUnits(c.MetricID, p.version, p.touched, p.expr)
			if err != nil {
				return nil, fmt.Errorf("couldn't load the metric coverage: %w", err)
			}
			c.BehindSteams = steams
		}
		out = append(out, c)
	}
	return out, nil
}

// rawBehind is the raw metric's behind predicate:
// behind iff some UNIT the metric's bind shape expects has no run record
// at the current metric version and the current rule version. The units
// are the sweep's own enumeration (metrics.RawScopes): library-wide (one
// unit), :match_id (each ready match), :steam_id (each ready human) and
// match_id with :round (each ready round). A ready match with no rounds
// contributes no round unit, so it is covered (no-data, not behind). A
// statement whose binds cannot be classified is behind, never fresh.
func (s *Store) rawBehind(metricID int64, version int, touched, expr string) (bool, []int64, error) {
	// The bind shape is the one classification the per-unit read shares
	// (classifyBinds, metric_unit_coverage.go).
	shape := classifyBinds(expr)
	if shape == bindUnparsed || shape == bindConstBehind {
		return true, nil, nil
	}
	derivs := derivationsTouching(touched)
	if shape == bindMatch {
		return s.staleMatchUnits(metricID, version, derivs)
	}
	missing, err := s.libraryMissing(shape, metricID, version, derivs)
	if err != nil {
		return false, nil, err
	}
	return missing, nil, nil
}

// staleSteamUnits lists the human players of ready matches whose unit of a
// steam_id-only metric has no fresh run record: the per-unit spelling of
// rawBehind's steam branch. Empty for any other bind shape. The units are
// CAREER units (match_id 0): they carry no single match, so the analysis
// axis (metricValueFreshCond, UnitFresh) passes for them and is not spelled
// here either.
func (s *Store) staleSteamUnits(metricID int64, version int, touched, expr string) ([]string, error) {
	st, gerr := AnalyzeMetricSQL(expr, nil)
	if gerr != nil {
		return nil, nil
	}
	used := map[string]bool{}
	for _, b := range st.Binds {
		used[b] = true
	}
	if !used[":steam_id"] || used[":match_id"] || used[":round"] {
		return nil, nil
	}
	// Career units carry no match, so no stamp gates them (their pool is
	// refused at read time by AnalysisPending, and bumped on change).
	rows, err := s.query(`SELECT DISTINCT p.steam_id FROM players p JOIN matches mt ON mt.id = p.match_id
		WHERE mt.status = 'ready' AND p.is_bot = 0
		AND NOT EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = 0
			AND r.scope_steam_id = p.steam_id AND r.scope_round = 0
			AND r.metric_version >= ?)
		ORDER BY p.steam_id`, metricID, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// MetricFreshForPlayer counts, per metric, the FRESH career rows (match_id 0)
// of ONE player: the per-player half of the coverage read.
func (s *Store) MetricFreshForPlayer(steamID string) (map[int64]int, error) {
	rows, err := s.query(
		`SELECT v.metric_id, COUNT(*) FROM metric_values v JOIN metrics m ON m.id = v.metric_id
		 WHERE v.match_id = 0 AND v.subject_key = ? AND `+metricValueFreshCond+` GROUP BY v.metric_id`,
		steamID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player's metric rows: %w", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("couldn't load the player's metric rows: %w", err)
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the player's metric rows: %w", err)
	}
	return out, nil
}

// MetricFreshForMap counts, per metric, the FRESH map rows (match_id 0, the
// map's scope tag) of ONE map: the per-map half of the coverage read.
func (s *Store) MetricFreshForMap(mapName string) (map[int64]int, error) {
	rows, err := s.query(
		`SELECT v.metric_id, COUNT(*) FROM metric_values v JOIN metrics m ON m.id = v.metric_id
		 WHERE v.match_id = 0 AND v.scope_steam_id = '' AND v.scope_round = 0 AND v.scope_map = ? AND `+metricValueFreshCond+` GROUP BY v.metric_id`,
		mapName)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the map's metric rows: %w", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("couldn't load the map's metric rows: %w", err)
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the map's metric rows: %w", err)
	}
	return out, nil
}

// staleMatchUnits lists the ready matches whose unit of a :match_id metric has
// no fresh run record (the per-unit spelling of the match clause). An empty
// list means every ready match is fresh for this metric.
func (s *Store) staleMatchUnits(metricID int64, version int, derivs []string) (bool, []int64, error) {
	rows, err := s.query(`SELECT mt.id FROM matches mt WHERE mt.status = 'ready'
		AND NOT (`+stampsCurrentSQL("mt.id", derivs)+` AND EXISTS (SELECT 1 FROM metric_runs r WHERE r.metric_id = ? AND r.match_id = mt.id
			AND r.scope_steam_id = '' AND r.scope_round = 0
			AND r.metric_version >= ?))
		ORDER BY mt.id`, metricID, version)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return false, nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return false, nil, err
	}
	return len(ids) > 0, ids, nil
}

// MetricFreshForMatch counts, per metric, the FRESH rows (metricValueFreshCond)
// that belong to ONE match: the per-match half of the coverage read. The match
// view's state asks only whether this match holds fresh values.
func (s *Store) MetricFreshForMatch(matchID int64) (map[int64]int, error) {
	rows, err := s.query(
		`SELECT v.metric_id, COUNT(*) FROM metric_values v JOIN metrics m ON m.id = v.metric_id
		 WHERE v.match_id = ? AND `+metricValueFreshCond+` GROUP BY v.metric_id`,
		matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match's metric rows: %w", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("couldn't load the match's metric rows: %w", err)
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the match's metric rows: %w", err)
	}
	return out, nil
}

// unitRunRecordSQL is THE unit's run-record read: one row's
// metric_version under the unit's full scope tags. stampUnitTx (the
// stamp), unitMoved (the moved check) and the freshness probe share it,
// so the metric read fence's table set (sqlTables over these statements)
// and the query itself can never drift apart.
const unitRunRecordSQL = `SELECT metric_version FROM metric_runs WHERE metric_id = ? AND match_id = ? AND scope_steam_id = ? AND scope_round = ?
	 AND scope_window = ? AND scope_map = ? AND scope_side = ? AND scope_baseline = ?`

// markSeqSQL is THE mark-axis read (see markSeq).
const markSeqSQL = `SELECT seq FROM metric_mark_seq WHERE metric_id = ?`

// metricVersionSQL is the metric's live version — the version axis of
// the freshness test (metricValueFreshCond, UnitFresh, OverlayFresh).
const metricVersionSQL = `SELECT version FROM metrics WHERE id = ?`

// UnitFresh reports whether ONE unit (a run scope) of a metric holds a fresh
// run record: the per-unit spelling of rawBehind's fresh clause. touched is the
// metric's stored touched set; the rule axis counts only for an
// analysis-dependent metric, as in rawBehind.
//
// The ANALYSIS AXIS rides here too (metricValueFreshCond's second conjunct,
// in the run-record spelling): a match-bound unit (scope.MatchID > 0) of an
// analysis-dependent metric is fresh only when that match's
// the match's derivation stamps has reached the probe's rule version. The probe's
// rule is the adjusted one (0 for a fact-only metric, where the clause is
// vacuous), so both axes of the freshness test are decided by the one
// adjusted value — a unit with no match correlates to no row and passes.
//
// Plan 5.4: the fence is the metric read fence (the metric's own upstream
// closure), and the predicate runs inside ONE read transaction, so the
// answer is decided against a single committed snapshot — the same
// wrapper OverlayFresh gives its entry.
func (s *Store) UnitFresh(metricID int64, version int, touched []string, scope RawScope) (bool, error) {
	ctx := context.Background()
	// The statement first: sqlTables builds the fence's table set from the
	// very query the predicate then runs, so the two cannot drift.
	qs, _ := unitFreshQuery(metricID, version, derivationsTouching(touchedColumn(touched)), scope)
	if err := s.fenceMetricRead(ctx, []int64{metricID}, sqlTables(qs)); err != nil {
		return false, err
	}
	tx, err := s.beginReadOnly(ctx)
	if err != nil {
		return false, fmt.Errorf("couldn't read the metric's unit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return unitFreshQ(tx, metricID, version, touched, scope)
}

// unitFreshQuery is the freshness statement UnitFresh and unitFreshQ run:
// a run record at the metric's current version whose match (when the unit
// carries one) is current for every derivation the metric touches.
func unitFreshQuery(metricID int64, version int, derivs []string, scope RawScope) (string, []any) {
	q := `SELECT COUNT(*) FROM metric_runs r
		 WHERE r.metric_id = ? AND r.match_id = ? AND r.scope_steam_id = ? AND r.scope_round = ?
		   AND r.scope_window = ? AND r.scope_map = ? AND r.scope_side = ? AND r.scope_baseline = ?
		   AND r.metric_version >= ?
		   AND (r.match_id = 0 OR ` + stampsCurrentSQL("r.match_id", derivs) + `)`
	args := append([]any{metricID, scope.MatchID}, scopeUnitArgs(scope)...)
	args = append(args, version)
	return q, args
}

// AnalysisPending reports whether the read gate must NOT compute this unit
// right now: some match the unit POOLS over still carries analysis rows
// stamped under fingerprints that have since moved, and
// the metric reads an analysis table. Computing such a unit would store
// numbers derived from the OLD rules' analysis and stamp them fresh at the
// live ones — the exact wrong-data case the derivation-stamp axis of the
// freshness test (metricValueFreshCond / UnitFresh) exists to expose. The gate leaves
// the unit behind instead, so the cell keeps the honest pending state until
// the analysis lands (the auto-recompute, the startup reconciler or
// RecomputeAll).
//
// FENCE (plan 5.5): this read keeps the plain table fence — every table it
// touches (matches, players, the stamp and fingerprint tables) is written
// by marks and analysis, never by a metric-values op, so the metric read
// fence's exclusion would skip nothing here and the two fences wait for
// exactly the same ops.
//
// Which matches a unit waits on is its POOL — the ready matches its
// statement pools over — cut by THE behind-set definition
// (MatchListFilter.Behind, queries.go: status 'ready' AND
// a stamp that is not current), so the gate refuses exactly
// the units the recovery batch dispatches, no more and no less:
//
//   - a match-bound unit (scope.MatchID > 0) waits on its own match;
//   - a career unit (steam scope) waits on any ready match that player
//     appears in (ReadyMatchIDsForPlayer's membership);
//   - a map unit waits on any ready match on that map
//     (ReadyMatchIDsForMap's membership);
//   - a library unit waits on any ready match at all (ReadyMatchIDs).
//
// POOL SEMANTICS IS WHAT MAKES THE GATE'S TWO REFUSAL PATHS AGREE. A career
// metric that reaches the analysis tables THROUGH metric('…') has always
// been refused: its match-scoped upstream units refuse and the gate's
// upstream propagation carries the refusal downstream (ReadGate.ensureInputs).
// A career metric reading the SAME analysis table directly computed, because
// this function returned false for every match-less scope — same data, same
// staleness, two answers. Pooling makes the two refuse (and compute)
// together.
//
// The refusal never over-reaches: a fact-only metric (a touched set
// holding no analysis table) is exempt exactly as before,
// and a pool with no behind match probes false and computes. Each pool
// probe is ONE EXISTS over the pool's own indexes (idx_players_steam,
// idx_matches_map) — never a pool fetched and iterated in Go. A refused
// unit settles with no error (ReadGate.computeUnit) and clears as soon as
// the pool's behind matches reanalyze: the recovery paths dispatch exactly
// this set.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func (s *Store) AnalysisPending(touched []string, scope RawScope) (bool, error) {
	derivs := derivationsTouching(touchedColumn(touched))
	if len(derivs) == 0 {
		return false, nil
	}
	// A pool match is behind when any derivation the metric touches is not
	// current for it (stampsCurrentSQL over the match).
	var (
		q    string
		args []any
	)
	switch {
	case scope.MatchID > 0:
		q = `SELECT EXISTS (SELECT 1 FROM matches m WHERE m.id = ? AND NOT ` + stampsCurrentSQL("m.id", derivs) + `)`
		args = []any{scope.MatchID}
	case scope.SteamID != "":
		// The career pool: the ready matches this player appears in as a
		// human — the same membership ReadyMatchIDsForPlayer lists, so the
		// probe refuses exactly the pool the compute enumerates.
		q = `SELECT EXISTS (SELECT 1 FROM players p
			JOIN matches m ON m.id = p.match_id
			WHERE p.steam_id = ? AND p.is_bot = 0 AND m.status = 'ready'
			  AND NOT ` + stampsCurrentSQL("m.id", derivs) + `)`
		args = []any{scrub(scope.SteamID)}
	case scope.Map != "" && mappack.IsMapName(scope.Map):
		// The map pool: ReadyMatchIDsForMap's membership (ready matches on
		// this official map) cut by the same stamp conjunct. A name that is
		// not an official map has no pool — the helper's guard.
		q = `SELECT EXISTS (SELECT 1 FROM matches m
			WHERE m.status = 'ready' AND m.map = ? AND NOT ` + stampsCurrentSQL("m.id", derivs) + `)`
		args = []any{scope.Map}
	case scope.Map != "":
		return false, nil
	default:
		// The library pool: every ready match (ReadyMatchIDs).
		q = `SELECT EXISTS (SELECT 1 FROM matches m WHERE m.status = 'ready' AND NOT ` + stampsCurrentSQL("m.id", derivs) + `)`
	}
	var pending bool
	if err := s.queryRow(q, args...).Scan(&pending); err != nil {
		return false, fmt.Errorf("couldn't read the analysis pool: %w", err)
	}
	return pending, nil
}

// StoredTouched is the touched set a metric keeps. A statement that reads only
// metric() references touches no physical table (the reference adds none to the
// gate's set), but its stored set must not read as unknown (” reads behind),
// so it stores the stored-values table it reads through. hasRefs reports
// whether the statement carries any metric() reference.
func StoredTouched(touched []string, hasRefs bool) []string {
	if len(touched) == 0 && hasRefs {
		return []string{"metric_values"}
	}
	return touched
}

// SetMetricTouched stores a metric's derived touched set (the save gate's
// output). nil or empty stores ” — not derived (the behind predicate reads
// that as unknown).
//
// It is one Derived op (plan 2.1/2.8, tenant metric-touched keyed by the
// metric id): a newer pending touched-set write for the same metric supersedes
// an older one — the last write to the column wins — and the caller does NOT
// wait for the commit (plan 5.6): the value it just computed is held in
// memory (the plan already holds it), and every read of metrics.touched
// fences on the column, so the write precedes the next read either way.
func (s *Store) SetMetricTouched(metricID int64, tables []string) error {
	if _, err := s.enqueue(writeback.Derived(
		"metric-touched", fmt.Sprintf("%d", metricID), []string{"metrics"},
		metricTouchedPayload{MetricID: metricID, Tables: tables},
		applySetMetricTouched,
	)); err != nil {
		return fmt.Errorf("couldn't save the metric's touched tables: %w", err)
	}
	return nil
}

// metricTouchedPayload is the touched-set op's data, owned by the op from
// enqueue on.
type metricTouchedPayload struct {
	MetricID int64
	Tables   []string
}

// applySetMetricTouched is the op's apply: the one UPDATE of metrics.touched,
// on the batch transaction.
func applySetMetricTouched(tx *sql.Tx, p metricTouchedPayload) error {
	res, err := tx.Exec(`UPDATE metrics SET touched = ? WHERE id = ?`, touchedColumn(p.Tables), p.MetricID)
	if err != nil {
		return fmt.Errorf("couldn't save the metric's touched tables: %w", err)
	}
	return affectedOrNotFound(res, "saving the metric's touched tables")
}

// RawScope is the reserved-bind scope of one raw-SQL run (03-QUERIES.md
// §5): MatchID for :match_id (and :round), SteamID for :steam_id, Round
// for :round. Window, Map, Side and Baseline are the live-scope binds
// (phase 4): set together for a live run and ” otherwise. The zero value is
// the unbound, library-wide run.
type RawScope struct {
	MatchID  int64
	SteamID  string
	Round    int
	Window   string
	Map      string
	Side     string
	Baseline string
}

// scopeUnitArgs is a unit's scope tags in the column order every metric_values
// and metric_runs statement uses: steam id, round, window, map, side, baseline.
func scopeUnitArgs(scope RawScope) []any {
	return []any{scrub(scope.SteamID), scope.Round, scrub(scope.Window), scrub(scope.Map),
		scrub(scope.Side), scrub(scope.Baseline)}
}

// RawMetricRow is one row of a raw statement's result after the engine has
// read its reserved columns: Value nil is SQL NULL (no data, ruling 23);
// RowJSON is the opaque JSON of every other column.
type RawMetricRow struct {
	SubjectKey string
	Dim        string
	Value      *float64
	// ValueKey is the identity slot: the winner's key on an identity row, '' otherwise.
	ValueKey string
	RowJSON  string
}

// UnitStamp is what a compute observed about the unit it was about to
// compute, taken just before its statement runs: the unit's stored run
// record (its mark state), the metric's mark-axis counter, and, for a map or
// career unit, the pool of ready matches its upstream units are enumerated
// from. The store re-reads all three inside its OWN transaction and skips
// the store when any of them moved — the statement runs on the read-only
// connection, so a write that marks the unit behind commits freely while it
// runs, and storing over that mark would leave a value that reads fresh
// while missing the write. Reading inside the store's transaction is what
// makes the check airtight: a mark that commits before the store opens is
// seen there, and one that arrives later waits for the store's commit and
// then zeroes the fresh rows (the single writer serializes them), so no mark
// can slip between the check and the store.
//
// The run record alone cannot show every mark: a mark on a unit with no run
// record (a first-ever compute) updates nothing, and a mark on an already
// zeroed record leaves it at zero. The mark axis (metric_mark_seq) carries
// exactly those — every unit-level mark bumps the metric's counter whether
// or not the unit has a row to zero — so a counter that moved aborts the
// store like a moved run record. Whole-metric version bumps deliberately do
// not touch the counter: the store stamps the plan's pre-bump version read
// when the read started, so the stored row fails the fresh test and reads
// behind on its own (a wasted compute, never a stale serve).
//
// The pool read covers the case that matters most for a map or career unit —
// a match that became ready after the pool was enumerated contributes no
// rows to the result, and its ready-flip mark on an already-behind unit
// leaves no trace either.
type UnitStamp struct {
	// RunVersion is the unit's stored metric_runs.metric_version, or -1
	// when the unit has no run record yet.
	RunVersion int
	// MarkSeq is the metric's mark-axis counter when the stamp was taken,
	// 0 when no write has reached the metric's units yet. It moves for
	// marks the run record cannot show (see the type's doc).
	MarkSeq int
	// Pooled reports whether Pool was taken; Pool is nil when it was not.
	Pooled bool
	// Pool is the unit's ready-match pool, ascending.
	Pool []int64
}

// StampUnit observes one unit's mark state and, for a map or career unit,
// its ready-match pool. It is one Derived op (plan 2.8, tenant metric-stamp,
// key "" — every caller needs its own observed stamp, so two requests never
// coalesce): the reads move inside the apply, on the batch transaction, so
// the stamp takes a definite position in the write queue — every write
// enqueued before it has committed by the time it reads — and the caller
// waits for that before it computes. The apply fills payload.Stamp only
// once every read has succeeded, so a failed attempt leaves the payload
// exactly as enqueue snapshotted it (the writer's mutation check compares
// before each attempt).
//
// FENCE (plan 5.5): no pool read runs on this path — the reads are the
// apply's own transaction reads, and the writer applies in queue order, so
// the stamp already sees every write enqueued before it. That is strictly
// stronger than the metric read fence (which orders against the same ops),
// so there is nothing to fence here. The wait for that op is the fence on
// its own tenant and key (plan §7 step 8.1: no ticket waits in production —
// FenceOps drives the queue up to the op, exactly what the old ticket Wait
// did, and Ticket.State then reads the outcome: a dropped stamp read is the
// error this used to return through Wait).
func (s *Store) StampUnit(metricID int64, scope RawScope) (UnitStamp, error) {
	p := &stampUnitPayload{MetricID: metricID, Scope: scope, Stamp: UnitStamp{RunVersion: -1}}
	tk, err := s.enqueue(writeback.Derived(
		"metric-stamp", "", nil, p, applyStampUnit,
	))
	if err != nil {
		return UnitStamp{}, fmt.Errorf("couldn't read the metric's unit: %w", err)
	}
	if err := s.settleOp(context.Background(), tk, "metric-stamp", ""); err != nil {
		return UnitStamp{}, fmt.Errorf("couldn't read the metric's unit: %w", err)
	}
	return p.Stamp, nil
}

// settleOp fences on one op's own tenant and keys — FenceOps waits for
// anything still queued under them (driving Manual mode's queue, as a
// ticket wait did) — and then reads the op's outcome from its ticket.
// FenceOps alone is not enough: a drop RESOLVED before the scan is out
// of the queue and invisible to it, while the ticket still reports its
// own op's outcome (the same two-window rule chainfence.go keeps tickets
// for). The State read is ordered after the apply: resolution takes the
// writer's mutex, which FenceOps took before returning.
func (s *Store) settleOp(ctx context.Context, tk writeback.Ticket, tenant, key string) error {
	if err := s.w.FenceOps(ctx, tenant, []string{key}); err != nil && !errors.Is(err, writeback.ErrDropped) {
		return err
	}
	switch tk.State() {
	case writeback.StateDropped:
		return writeback.ErrDropped
	case writeback.StateHalted:
		return writeback.ErrHalted
	}
	return nil
}

// stampUnitPayload is StampUnit's op data: the unit to observe and — filled
// in by the apply, owned by the op from enqueue on — the mark state it read.
type stampUnitPayload struct {
	MetricID int64
	Scope    RawScope
	Stamp    UnitStamp
}

// applyStampUnit is the op's apply: it reads the unit through the batch
// transaction and hands the stamp back through the payload, writing it only
// on full success (see StampUnit).
func applyStampUnit(tx *sql.Tx, p *stampUnitPayload) error {
	stamp, err := stampUnitTx(tx, p.MetricID, p.Scope)
	if err != nil {
		return err
	}
	p.Stamp = stamp
	return nil
}

// stampUnitTx is StampUnit's read body on the transaction the apply holds:
// the unit's stored run record, the metric's mark axis and — for a map or
// career unit — its ready-match pool, all read through tx.
func stampUnitTx(tx *sql.Tx, metricID int64, scope RawScope) (UnitStamp, error) {
	stamp := UnitStamp{RunVersion: -1}
	var v sql.NullInt64
	err := tx.QueryRow(unitRunRecordSQL,
		append([]any{metricID, scope.MatchID}, scopeUnitArgs(scope)...)...,
	).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// No run record: the unit has never been stored.
	case err != nil:
		return UnitStamp{}, fmt.Errorf("couldn't read the metric's unit: %w", err)
	default:
		stamp.RunVersion = int(v.Int64)
	}
	if stamp.MarkSeq, err = markSeq(tx, metricID); err != nil {
		return UnitStamp{}, err
	}
	pool, pooled, err := unitPool(tx, scope)
	if err != nil {
		return UnitStamp{}, err
	}
	stamp.Pooled, stamp.Pool = pooled, pool
	return stamp, nil
}

// unitMoved reports whether a unit's stamp has moved since it was taken: a
// write stamped the unit's run record behind or removed it, the metric's
// mark axis moved, or the unit's ready-match pool changed. Either way the
// compute that took the stamp is holding a result the write has already
// invalidated. It reads on q — the write handle or the store's own
// transaction — so the caller decides how close to the store the check
// sits.
func unitMoved(q rowQuerier, metricID int64, scope RawScope, stamp UnitStamp) (bool, error) {
	var v sql.NullInt64
	err := q.QueryRow(unitRunRecordSQL,
		append([]any{metricID, scope.MatchID}, scopeUnitArgs(scope)...)...,
	).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if stamp.RunVersion >= 0 {
			return true, nil // the run record the stamp read is gone
		}
	case err != nil:
		return false, fmt.Errorf("couldn't read the metric's unit: %w", err)
	default:
		if int(v.Int64) != stamp.RunVersion {
			return true, nil
		}
	}
	seq, err := markSeq(q, metricID)
	if err != nil {
		return false, err
	}
	if seq != stamp.MarkSeq {
		return true, nil // a write reached this metric's units during the run
	}
	if stamp.Pooled {
		pool, _, err := unitPool(q, scope)
		if err != nil {
			return false, err
		}
		if !slices.Equal(pool, stamp.Pool) {
			return true, nil
		}
	}
	return false, nil
}

// markSeq reads a metric's mark-axis counter: how many unit-level writes
// have reached it. A metric no write has ever reached reads 0.
func markSeq(q rowQuerier, metricID int64) (int, error) {
	var seq int
	if err := q.QueryRow(markSeqSQL, metricID).Scan(&seq); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("couldn't read the metric's mark axis: %w", err)
	}
	return seq, nil
}

// unitPool is the ready-match pool a compute of this scope enumerates when
// it gathers its upstream units (the read gate's upstreamUnits), in the same
// precedence: a player unit pools that player's ready matches, a map unit
// the map's, and every other unit draws on no pool. A unit whose upstream is
// shaped differently takes a pool it did not enumerate — the conservative
// direction: an extra abort costs one recompute, a missed one costs a stale
// value.
func unitPool(q rowQuerier, scope RawScope) ([]int64, bool, error) {
	switch {
	case scope.SteamID != "":
		ids, err := readyMatchIDsForPlayer(q, scope.SteamID)
		return ids, true, err
	case scope.Round > 0, scope.MatchID > 0:
		return nil, false, nil
	case scope.Map != "":
		ids, err := readyMatchIDsForMap(q, scope.Map)
		return ids, true, err
	}
	return nil, false, nil
}

// ReplaceRawMetricValues stores one raw run's result. It replaces the rows
// carrying the run's own scope tags and nothing else: a :match_id run for
// match 5 leaves match 6's rows alone, and the unbound run replaces the
// whole unbound result. One transaction, so a failure keeps the previous
// rows (the caller clears them when the metric as a whole fails). It takes
// no stamp, so it stores unconditionally — a stamped store takes the moved
// check inside its apply (EnqueueRawMetricValues).
func (s *Store) ReplaceRawMetricValues(metricID int64, metricVersion int, scope RawScope, rows []RawMetricRow) error {
	return s.replaceRawMetricValues(metricID, metricVersion, scope, rows, nil)
}

// metricValueOpWrites is every table replaceRawMetricValues' apply writes
// (plan §5.1 item 1, audited over invalidateDependents/invalidateDependent
// and checked by the step-2.9 Writes audit): the run's own rows
// (metric_values delete+insert, metric_runs replace) plus the scope-aware
// dependent cascade — metrics.version bumps, the dependents' marked
// metric_values/metric_runs rows, and the metric_mark_seq bump that carries
// marks the run record cannot show.
var metricValueOpWrites = []string{"metric_values", "metric_runs", "metrics", "metric_mark_seq"}

// unitKeyString is one metric unit's coalescing identity (plan §5.1): the
// metric id plus the FULL scope — every scope tag a stored row carries — so
// two ops with this key replace exactly the same rows and a newer store of
// the same unit may supersede a pending older one. The scope strings are
// scrubbed like the stored values, so the key names the same unit the rows
// do.
func unitKeyString(metricID int64, scope RawScope) string {
	return fmt.Sprintf("%d\x1f%d\x1f%s\x1f%d\x1f%s\x1f%s\x1f%s\x1f%s",
		metricID, scope.MatchID, scrub(scope.SteamID), scope.Round,
		scrub(scope.Window), scrub(scope.Map), scrub(scope.Side), scrub(scope.Baseline))
}

// replaceRawValuesPayload is the store op's data: the run's identity, its
// rows, and the stamp the apply re-reads inside its own transaction (nil for
// the unconditional path) — owned by the op from enqueue on.
type replaceRawValuesPayload struct {
	MetricID      int64
	MetricVersion int
	Scope         RawScope
	Rows          []RawMetricRow
	Stamp         *UnitStamp
}

// replaceRawMetricValues is the one body both entries share; a nil stamp
// skips the moved check. It enqueues the store as a Derived op (tenant
// metric-values, keyed by unit — see unitKeyString) and then settles it
// through SettleRawMetricValues — a fence on the op's write tables plus
// the ticket's outcome (plan §7 step 8.1: no ticket wait in production) —
// so the store still precedes the return for every caller.
func (s *Store) replaceRawMetricValues(metricID int64, metricVersion int, scope RawScope, rows []RawMetricRow, stamp *UnitStamp) error {
	tk, err := s.EnqueueRawMetricValues(metricID, metricVersion, scope, rows, stamp)
	if err != nil {
		return err
	}
	if werr := s.SettleRawMetricValues(context.Background(), tk); werr != nil {
		return fmt.Errorf("couldn't save the metric values: %w", werr)
	}
	return nil
}

// SettleRawMetricValues waits for one enqueued metric-values store to
// resolve and reports its outcome: it fences on metricValueOpWrites (the
// op's own write tables — the fence waits for the op, and for every
// other store to those tables acknowledged before it, which is the
// batch a synchronous store used to wait out), then reads the ticket's
// outcome (a drop RESOLVED before the fence's scan is out of the queue
// and invisible to the fence, while the ticket still reports it —
// ErrDropped is what the old Ticket.Wait returned for it). This is the
// sanctioned shape for "observe my write" (plan §7 step 8.1): a fence on
// the op's tables, never a ticket wait. RunRaw, the eager references and
// the tests that batch stores take it; the read gate's own run path
// never settles (plan 5.8).
func (s *Store) SettleRawMetricValues(ctx context.Context, tk writeback.Ticket) error {
	if err := s.fenceRaw(ctx, metricValueOpWrites...); err != nil {
		return err
	}
	switch tk.State() {
	case writeback.StateDropped:
		return writeback.ErrDropped
	case writeback.StateHalted:
		return writeback.ErrHalted
	}
	return nil
}

// EnqueueRawMetricValues is replaceRawMetricValues with the settle
// factored out: the SAME Derived op (tenant, unit key, Writes and apply),
// enqueued and returned as its ticket instead of waited on. A nil stamp
// stores unconditionally (the ReplaceRawMetricValues path); a stamp takes
// the moved check inside the apply (the stamped path). A caller that
// stores many units in a row collects the tickets and settles them once
// at the end (SettleRawMetricValues), so the writer batches their
// commits — but the settle is what surfaces the apply's outcome (a
// dropped store), so a batching caller must not drop it.
func (s *Store) EnqueueRawMetricValues(metricID int64, metricVersion int, scope RawScope, rows []RawMetricRow, stamp *UnitStamp) (writeback.Ticket, error) {
	p := &replaceRawValuesPayload{
		MetricID: metricID, MetricVersion: metricVersion, Scope: scope,
		Rows: rows, Stamp: stamp,
	}
	tk, err := s.enqueue(writeback.Derived(
		"metric-values", unitKeyString(metricID, scope), metricValueOpWrites, p,
		applyReplaceRawMetricValues,
	))
	if err != nil {
		return writeback.Ticket{}, fmt.Errorf("couldn't save the metric values: %w", err)
	}
	return tk, nil
}

// applyReplaceRawMetricValues is the op's apply: the store body against the
// batch transaction, which the writer commits (the body never commits).
func applyReplaceRawMetricValues(tx *sql.Tx, p *replaceRawValuesPayload) error {
	return replaceRawMetricValuesTx(tx, p.MetricID, p.MetricVersion, p.Scope, p.Rows, p.Stamp)
}

// StoreRawMetricValuesBack stores one raw run's result as a write-back op
// (plan 5.2): the SAME tenant (metric-values), key (unitKeyString),
// Writes (metricValueOpWrites — reused, never re-derived) and apply
// (replaceRawMetricValuesTx, with its in-transaction unitMoved check and
// dependent cascade) as the synchronous path — but the caller does not
// wait for the commit (plan 5.8).
//
// The rows are published in the overlay under the overlay mutex right
// after the enqueue, both inside the same critical section (plan 5.3): a
// reader can only ever see an entry that already has its op behind it,
// and an op that applies in that window finds the entry and removes it
// (compare-and-delete with its own seq). The read gate settles the unit
// from this entry instead of waiting (plan 5.6), which is the point: the
// value is served from memory while the writer drains.
func (s *Store) StoreRawMetricValuesBack(metricID int64, metricVersion int, scope RawScope, rows []RawMetricRow, stamp UnitStamp) error {
	key := unitKeyString(metricID, scope)
	p := &replaceRawValuesPayload{
		MetricID: metricID, MetricVersion: metricVersion, Scope: scope,
		Rows: rows, Stamp: &stamp,
	}
	s.overlay.mu.Lock()
	defer s.overlay.mu.Unlock()
	tk, err := s.enqueue(writeback.Derived(
		metricValuesTenant, key, metricValueOpWrites, p,
		applyReplaceRawMetricValues,
	))
	if err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	s.overlay.putLocked(key, overlayEntry{
		seq:      tk.Seq(),
		metricID: metricID,
		scope:    scope,
		version:  metricVersion,
		stamp:    stamp,
		rows:     rows,
	})
	return nil
}

// replaceRawMetricValuesTx is the store body in the caller's transaction: it
// replaces the rows carrying the run's own scope tags, replaces the run
// record and cascades to the dependents the run's scope reaches — all on tx,
// so the writer's commit makes the whole store atomic and a failed apply
// rolls the savepoint back to exactly the state the previous rows were in.
func replaceRawMetricValuesTx(tx *sql.Tx, metricID int64, metricVersion int, scope RawScope, rows []RawMetricRow, stamp *UnitStamp) error {
	if stamp != nil {
		moved, err := unitMoved(tx, metricID, scope, *stamp)
		if err != nil {
			return err
		}
		if moved {
			// A write landed while the statement ran: it marked this unit
			// behind (or joined a match to the pool this result was
			// computed from), and storing now would overwrite that mark
			// with a value computed from the older data. Nothing is
			// stored — the op's savepoint releases with no writes — and
			// the unit reads behind for its next read.
			return nil
		}
	}
	unit := scopeUnitArgs(scope)
	if _, err := tx.Exec(
		`DELETE FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_steam_id = ? AND scope_round = ?
		 AND scope_window = ? AND scope_map = ? AND scope_side = ? AND scope_baseline = ?`,
		append([]any{metricID, scope.MatchID}, unit...)...,
	); err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	// The run record is replaced in the same transaction: a scope with no
	// rows still gets one, so "computed, zero rows" is distinguishable from
	// "never computed" (rawBehind).
	if _, err := tx.Exec(
		`DELETE FROM metric_runs WHERE metric_id = ? AND match_id = ? AND scope_steam_id = ? AND scope_round = ?
		 AND scope_window = ? AND scope_map = ? AND scope_side = ? AND scope_baseline = ?`,
		append([]any{metricID, scope.MatchID}, unit...)...,
	); err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO metric_runs (metric_id, match_id, scope_steam_id, scope_round, scope_window, scope_map, scope_side, scope_baseline, metric_version, computed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		append(append([]any{metricID, scope.MatchID}, unit...), metricVersion, time.Now())...,
	); err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	stmt, err := tx.Prepare(
		`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, value_key, metric_version, computed_at, scope_steam_id, scope_round, scope_window, scope_map, scope_side, scope_baseline, row_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	defer stmt.Close()
	now := time.Now()
	for _, r := range rows {
		var value any // nil binds SQL NULL
		if r.Value != nil {
			value = *r.Value
		}
		args := []any{metricID, scope.MatchID, scrub(r.SubjectKey), scrub(r.Dim), value, scrub(r.ValueKey),
			metricVersion, now}
		args = append(args, unit...)
		if _, err := stmt.Exec(append(args, scrub(r.RowJSON))...); err != nil {
			return fmt.Errorf("couldn't save the metric values: %w", err)
		}
	}
	// This run's result is a change to metricID's data for its own unit:
	// the dependents bound to that unit go behind, the rest stay fresh
	// (scope-aware cascade). A library-wide run is a whole change; a round
	// run names its round, so only that round's units of a dependent move.
	//
	// A match-scoped run fans out to the match's players exactly like a
	// write to the match's data does (markMatchWritesBehind): a career
	// dependent pools this match's rows through metric('…'), and a change
	// scope carrying no steam id never reaches a steam-bound dependent —
	// without the fan-out, a career unit computed while the match was not
	// ready kept serving the pool it had then, fresh, after the match
	// became ready.
	scopes := []changeScope{{MatchID: scope.MatchID, Round: scope.Round, SteamID: scope.SteamID, MapName: scope.Map}}
	switch {
	case scope.MatchID == 0 && scope.SteamID == "" && scope.Map == "":
		scopes = []changeScope{{Whole: true}}
	case scope.MatchID > 0 && scope.SteamID == "":
		scopes = []changeScope{{MatchID: scope.MatchID, Round: scope.Round, MapName: scope.Map}}
		players, err := playerIDsOf(tx, []int64{scope.MatchID})
		if err != nil {
			return fmt.Errorf("couldn't save the metric values: %w", err)
		}
		for _, p := range players {
			scopes = append(scopes, changeScope{MatchID: scope.MatchID, Round: scope.Round, SteamID: p, MapName: scope.Map})
		}
	}
	for _, sc := range scopes {
		if err := invalidateDependents(tx, metricID, sc); err != nil {
			return fmt.Errorf("couldn't save the metric values: %w", err)
		}
	}
	return nil
}

// ---- The canonical READ (stored-metrics design §5) -------------------------
//
// ONE read per value surface: GetMetricValuesForMatch (the match grain —
// scoreboard pins, Reports appendix) and GetMetricValuesForPlayer (the
// career grain — PlayerProfile's panel, Builder's saved preview), plus
// GetPlayerMetricSeries. All three
// serve FRESH rows only — the SAME metricValueFreshCond the sweep's
// selection and MetricCoverage spell (design §4: one predicate, shared
// by sweep and read), so an outdated row never leaves the store and no
// caller can ever render a stale value. The DTO is exactly
// {metricId, subjectKey, dim, value, valueKey}: no stamps, no
// computed_at (they are INTERNAL-ONLY — models.MetricValue carries no
// such field, so a stamp cannot reach a view, tooltip or export by
// construction). Rows come
// back in the canonical metric order (metricOrder — builtin → user →
// plugin, name ASC) then subject_key, so a caller zips them against
// ListMetrics without a second sort.

// scanMetricValues drains a canonical-read cursor into canonical order.
func scanMetricValues(rows *sql.Rows) ([]models.MetricValue, error) {
	var out []models.MetricValue
	for rows.Next() {
		var v models.MetricValue
		var value sql.NullFloat64
		if err := rows.Scan(&v.MetricID, &v.SubjectKey, &v.Dim, &value, &v.ValueKey); err != nil {
			return nil, err
		}
		if value.Valid {
			x := value.Float64
			v.Value = &x
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMetricValuesForMatch is THE match-grain value read (design §5):
// every FRESH stored row of the requested metrics for ONE match
// (match_id = matchID; matchID must be > 0 — the career grain is
// GetMetricValuesForPlayer), in canonical metric order then subject_key.
// metricIDs narrows the read (empty = every metric). Absent rows are
// ABSENT: the read never fabricates a 0 for a player the statement did
// not produce — the view renders the state instead.
func (s *Store) GetMetricValuesForMatch(matchID int64, metricIDs []int64) ([]models.MetricValue, error) {
	if matchID <= 0 {
		return nil, errors.New("a match id is required")
	}
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainMatch, MatchID: matchID, MetricIDs: metricIDs}); err != nil {
		return nil, fmt.Errorf("couldn't load the match metric values: %w", err)
	}
	ctx := context.Background()
	// Overlay units first (plan 5.7): the entries this grain's SELECT
	// covers, validated, then excluded from the stored query and appended
	// in their place.
	units, err := s.collectOverlay(ctx, metricIDs, overlayMatch{
		covers: func(sc RawScope) bool {
			return sc.MatchID == matchID && sc.Round == 0 && sc.SteamID == "" && liveTagsEmpty(sc)
		},
		rowOK: allRows,
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match metric values: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopeMatch,
		metricIDs: metricIDs,
		binds:     map[string]sqlVal{"match_id": argVal(matchID)},
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, metricIDs, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match metric values: %w", err)
	}
	defer rows.Close()
	out, err := scanMetricValues(rows)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match metric values: %w", err)
	}
	if extra := overlayRows(units); len(extra) > 0 {
		out = append(out, extra...)
		if err := s.sortMerged(ctx, out, false); err != nil {
			return nil, fmt.Errorf("couldn't load the match metric values: %w", err)
		}
	}
	return out, nil
}

// GetMetricValuesForMatchBatch is the batched match-grain read the
// frontend's value drainer sends: one result per requested metric (request
// order, duplicates served once), each carrying that metric's fresh rows or
// its own error. A metric that fails (its gate or read) reports on its own
// entry; the rest of the batch still comes back. The gate runs per id, so
// the failure is attributed to the metric that caused it. matchID must be
// > 0 and metricIDs non-empty (empty would mean every metric, which a batch
// never serves).
func (s *Store) GetMetricValuesForMatchBatch(matchID int64, metricIDs []int64) ([]models.MetricValueResult, error) {
	if matchID <= 0 {
		return nil, errors.New("a match id is required")
	}
	if len(metricIDs) == 0 {
		return nil, errors.New("a metric id is required")
	}
	seen := make(map[int64]bool, len(metricIDs))
	out := make([]models.MetricValueResult, 0, len(metricIDs))
	for _, id := range metricIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		res := models.MetricValueResult{MetricID: id, Values: []models.MetricValue{}}
		vals, err := s.GetMetricValuesForMatch(matchID, []int64{id})
		if err != nil {
			res.Error = err.Error()
		} else if vals != nil {
			res.Values = vals
		}
		out = append(out, res)
	}
	return out, nil
}

// GetMetricValuesForPlayerBatch is the batched career-grain read the
// frontend's value drainer sends: one result per (steam id, metric id)
// pair, steam ids in request order then metric ids in request order
// (duplicates served once). Each pair runs the single-player read
// (GetMetricValuesForPlayer) on its own, so a failing pair reports on its
// own entry and the rest of the batch still comes back. steamIDs and
// metricIDs must be non-empty, and every steam id non-empty (an empty id
// would mean the whole career bucket, which a batch never serves).
func (s *Store) GetMetricValuesForPlayerBatch(steamIDs []string, metricIDs []int64) ([]models.PlayerMetricValueResult, error) {
	if len(steamIDs) == 0 {
		return nil, errors.New("a steam id is required")
	}
	if len(metricIDs) == 0 {
		return nil, errors.New("a metric id is required")
	}
	for _, steamID := range steamIDs {
		if steamID == "" {
			return nil, errors.New("a steam id is required")
		}
	}
	seenMetric := make(map[int64]bool, len(metricIDs))
	uniqueMetrics := make([]int64, 0, len(metricIDs))
	for _, id := range metricIDs {
		if !seenMetric[id] {
			seenMetric[id] = true
			uniqueMetrics = append(uniqueMetrics, id)
		}
	}
	out := make([]models.PlayerMetricValueResult, 0, len(steamIDs)*len(uniqueMetrics))
	seenSteam := make(map[string]bool, len(steamIDs))
	for _, steamID := range steamIDs {
		if seenSteam[steamID] {
			continue
		}
		seenSteam[steamID] = true
		for _, id := range uniqueMetrics {
			res := models.PlayerMetricValueResult{SteamID: steamID, MetricID: id, Values: []models.MetricValue{}}
			vals, err := s.GetMetricValuesForPlayer(steamID, []int64{id})
			if err != nil {
				res.Error = err.Error()
			} else if vals != nil {
				res.Values = vals
			}
			out = append(out, res)
		}
	}
	return out, nil
}

// GetMetricValuesForRound is THE round-grain value read: FRESH stored rows of one round of one
// match, in canonical metric order then subject_key then dim. metricIDs
// narrows the read (empty = every metric). Absent rows are absent: a
// player or side the statement did not produce has no row, and a NULL
// value is returned as nil (ruling 23), never as 0.
func (s *Store) GetMetricValuesForRound(matchID, round int64, metricIDs []int64) ([]models.MetricValue, error) {
	if matchID <= 0 {
		return nil, errors.New("a match id is required")
	}
	if round <= 0 {
		return nil, errors.New("a round number is required")
	}
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainRound, MatchID: matchID, Round: round, MetricIDs: metricIDs}); err != nil {
		return nil, fmt.Errorf("couldn't load the round metric values: %w", err)
	}
	ctx := context.Background()
	units, err := s.collectOverlay(ctx, metricIDs, overlayMatch{
		covers: func(sc RawScope) bool {
			return sc.MatchID == matchID && sc.Round == int(round) && sc.SteamID == "" && liveTagsEmpty(sc)
		},
		rowOK: allRows,
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round metric values: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopeRound,
		metricIDs: metricIDs,
		binds:     map[string]sqlVal{"match_id": argVal(matchID), "round": argVal(round)},
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, metricIDs, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round metric values: %w", err)
	}
	defer rows.Close()
	out, err := scanMetricValues(rows)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round metric values: %w", err)
	}
	if extra := overlayRows(units); len(extra) > 0 {
		out = append(out, extra...)
		// The round grain's canonical order carries dim as its last key
		// (freshValueSQL's round tiebreaker).
		if err := s.sortMerged(ctx, out, true); err != nil {
			return nil, fmt.Errorf("couldn't load the round metric values: %w", err)
		}
	}
	return out, nil
}

// GetMetricValuesForPlayer is THE career-grain value read (design §5):
// FRESH stored rows at match_id = 0 (the profile grain), in canonical
// metric order then subject_key. steamID "" reads the WHOLE career bucket
// (every player — the coverage a value slot needs to tell "no data for
// this player" from "behind", and Builder's all-players profile
// preview); a non-empty steamID narrows to that one player's subject_key.
// metricIDs narrows the read (empty = every metric). Same honesty rule
// as the match read: a player with no stored row has NO row.
func (s *Store) GetMetricValuesForPlayer(steamID string, metricIDs []int64) ([]models.MetricValue, error) {
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainPlayer, SteamID: steamID, MetricIDs: metricIDs}); err != nil {
		return nil, fmt.Errorf("couldn't load the player metric values: %w", err)
	}
	ctx := context.Background()
	binds := map[string]sqlVal{}
	if steamID != "" {
		binds["steam_id"] = argVal(steamID)
	}
	// Coverage: the career unit of the named player (or, on the narrow
	// read, the library unit whose rows carry that subject), or every
	// match-less unit of the bucket — freshValueSQL's scopePlayer spells
	// match 0 with all live tags empty, which is exactly this.
	units, err := s.collectOverlay(ctx, metricIDs, overlayMatch{
		covers: func(sc RawScope) bool {
			if sc.MatchID != 0 || sc.Round != 0 || !liveTagsEmpty(sc) {
				return false
			}
			return steamID == "" || sc.SteamID == steamID || sc.SteamID == ""
		},
		rowOK: func(r RawMetricRow) bool { return steamID == "" || r.SubjectKey == steamID },
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player metric values: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopePlayer,
		metricIDs: metricIDs,
		binds:     binds,
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, metricIDs, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player metric values: %w", err)
	}
	defer rows.Close()
	out, err := scanMetricValues(rows)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player metric values: %w", err)
	}
	if extra := overlayRows(units); len(extra) > 0 {
		out = append(out, extra...)
		if err := s.sortMerged(ctx, out, false); err != nil {
			return nil, fmt.Errorf("couldn't load the player metric values: %w", err)
		}
	}
	return out, nil
}

// GetMetricValuesForMap is THE map-grain value read: FRESH stored rows of one
// official map's map-scoped metrics (match 0, no steam id, the map's scope
// tag), in canonical metric order then subject_key. metricIDs narrows the read
// (empty = every metric). Absent rows are absent, as for the player read.
func (s *Store) GetMetricValuesForMap(mapName string, metricIDs []int64) ([]models.MetricValue, error) {
	if mapName == "" {
		return nil, errors.New("a map name is required")
	}
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainMap, Map: mapName, MetricIDs: metricIDs}); err != nil {
		return nil, fmt.Errorf("couldn't load the map metric values: %w", err)
	}
	ctx := context.Background()
	units, err := s.collectOverlay(ctx, metricIDs, overlayMatch{
		covers: func(sc RawScope) bool {
			return sc.MatchID == 0 && sc.SteamID == "" && sc.Round == 0 && sc.Map == mapName &&
				sc.Window == "" && sc.Side == "" && sc.Baseline == ""
		},
		rowOK: allRows,
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the map metric values: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopeMap,
		metricIDs: metricIDs,
		binds:     map[string]sqlVal{"map": argVal(mapName)},
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, metricIDs, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the map metric values: %w", err)
	}
	defer rows.Close()
	out, err := scanMapMetricValues(rows)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the map metric values: %w", err)
	}
	if extra := overlayRows(units); len(extra) > 0 {
		// A map panel reads row_json (its denominator) from the same rows;
		// collectOverlay carries it on every appended row.
		out = append(out, extra...)
		if err := s.sortMerged(ctx, out, false); err != nil {
			return nil, fmt.Errorf("couldn't load the map metric values: %w", err)
		}
	}
	return out, nil
}

// scanMapMetricValues scans a map read's rows: scanMetricValues plus the row's extra
// columns (row_json), which a map panel reads as its denominators.
func scanMapMetricValues(rows *sql.Rows) ([]models.MetricValue, error) {
	var out []models.MetricValue
	for rows.Next() {
		var v models.MetricValue
		var value sql.NullFloat64
		if err := rows.Scan(&v.MetricID, &v.SubjectKey, &v.Dim, &value, &v.ValueKey, &v.RowJSON); err != nil {
			return nil, err
		}
		if value.Valid {
			x := value.Float64
			v.Value = &x
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// MetricDisplayScale is THE format-keyed display-unit conversion for a
// stored metric value: percent metrics store a 0..1 FRACTION while every
// percent surface renders 0..100 (fmtPercent, the profile's trend and
// history DTOs, the report read-back), so a FRESH value multiplies by
// 100 on its way out; every other format stores its display number as
// it stands (scale 1). One spelling — seriesMetricFor (the trend and
// history series read) and the report package's Go read-back both derive
// from it, so a format tag can never mean two scales in two readers
// This is a unit
// conversion on a fresh stored value, never a recomputation: a subject
// with no fresh row never reaches it (the reads omit it).
func MetricDisplayScale(format string) float64 {
	if format == "percent" {
		return 100
	}
	return 1
}

// seriesMetric is one metric's series-read parameters: the definition id
// GetPlayerMetricSeries filters on, plus the display scale its format
// tag implies (MetricDisplayScale — percent metrics store a 0..1
// FRACTION while the profile's trend and history DTOs have always
// carried the 0..100 percent their consumers render).
type seriesMetric struct {
	id    int64
	scale float64
}

// seriesMetricFor resolves a metric NAME (the trend's picked definition —
// any match-scope name the catalog carries, the history's
// assists|adr|kast seeds) to its seriesMetric. ok=false when the catalog
// carries no such definition — the caller then renders the unknown-name
// error / an honest empty series instead of falling back to Go
// arithmetic.
func (s *Store) seriesMetricFor(seedName string) (seriesMetric, bool, error) {
	def, err := s.GetMetricByName(seedName)
	if errors.Is(err, ErrNotFound) {
		return seriesMetric{}, false, nil
	}
	if err != nil {
		return seriesMetric{}, false, err
	}
	return seriesMetric{id: def.ID, scale: MetricDisplayScale(def.Format)}, true, nil
}

// GetPlayerMetricSeries is THE match-grain SERIES read — the one store
// read behind the profile's trend sparkline and match-history cells
// every FRESH
// stored row of the requested metrics for ONE subject at match grain
// (match_id > 0), carrying the match's patch and import time.
//
// Same honesty rules as the two canonical reads above: FRESH rows only
// (metricValueFreshCond — the ONE spelling; an outdated row is present
// but never served), and an ABSENT row is ABSENT — a match the compute
// pass produced no fresh row for does not appear, so the caller renders
// an honest gap (the sparkline's ≥2-point requirement does the rest)
// and never a recomputed or fabricated number.
//
// The row order IS the trend's x axis (the rationale lives on GetTrend's
// doc, which used to spell this query): known CS2 patch numbers
// ascending, unknowns (patch_version = 0 — the column default, never
// "patch 0") trailing, then m.extracted_at ASC (the within-patch
// tiebreaker), m.id ASC, and finally v.metric_id ASC so a multi-metric
// request is deterministic inside one match.
//
// HUMANS ONLY (HumanOnlyBySteamID): the compute pass never writes a bot
// row, and the guard keeps a bot id from ever resolving to a series —
// the same contract GetTrend has always documented (this is the profile
// read reachable from a bare /player/<id> URL).
func (s *Store) GetPlayerMetricSeries(steamID string, metricIDs []int64) ([]models.MetricSeriesPoint, error) {
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainSeries, SteamID: scrub(steamID), MetricIDs: metricIDs}); err != nil {
		return nil, fmt.Errorf("couldn't load the metric series: %w", err)
	}
	ctx := context.Background()
	// The trend's overlay units: one per match of the subject's series
	// (freshValueSQL's scopeSeries selects match-grain rows of a ready
	// match with a non-NULL value and this subject's key).
	units, err := s.collectOverlay(ctx, metricIDs, overlayMatch{
		covers: func(sc RawScope) bool {
			return sc.MatchID > 0 && sc.Round == 0 && sc.SteamID == "" && liveTagsEmpty(sc)
		},
		rowOK: func(r RawMetricRow) bool {
			return r.Value != nil && r.SubjectKey == scrub(steamID)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric series: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopeSeries,
		metricIDs: metricIDs,
		binds:     map[string]sqlVal{"steam_id": argVal(scrub(steamID))},
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, metricIDs, q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric series: %w", err)
	}
	defer rows.Close()
	var out []models.MetricSeriesPoint
	for rows.Next() {
		var p models.MetricSeriesPoint
		var extracted sql.NullTime
		if err := rows.Scan(&p.MetricID, &p.MatchID, &p.Value, &p.Patch, &extracted); err != nil {
			return nil, fmt.Errorf("couldn't load the metric series: %w", err)
		}
		p.ExtractedAt = nullTime(extracted)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metric series: %w", err)
	}
	if extra := overlayRows(units); len(extra) > 0 {
		pts, err := s.seriesPointsFromOverlay(ctx, units)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the metric series: %w", err)
		}
		out = append(out, pts...)
		// The trend's x axis is the SELECT's own ORDER BY (patch order,
		// then import time, then match id, then metric id), spelled in Go
		// for the merged rows.
		slices.SortStableFunc(out, seriesPointLess)
	}
	return out, nil
}

// seriesPointsFromOverlay builds trend points for the overlay units'
// rows: each point carries its match's patch number and import time —
// the same matches columns the SELECT joins in — so a merged point is
// indistinguishable from a stored one.
func (s *Store) seriesPointsFromOverlay(ctx context.Context, units []overlayUnit) ([]models.MetricSeriesPoint, error) {
	matchIDs := make([]int64, 0, len(units))
	seen := map[int64]bool{}
	for _, u := range units {
		if id := u.ref.scope.MatchID; !seen[id] {
			seen[id] = true
			matchIDs = append(matchIDs, id)
		}
	}
	ph := make([]string, len(matchIDs))
	args := make([]any, len(matchIDs))
	for i, id := range matchIDs {
		ph[i] = "?"
		args[i] = id
	}
	q := `SELECT id, patch_version, extracted_at FROM matches WHERE id IN (` + strings.Join(ph, ",") + `)`
	rows, err := s.queryMetric(ctx, nil, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type matchMeta struct {
		patch     int
		extracted sql.NullTime
	}
	meta := map[int64]matchMeta{}
	for rows.Next() {
		var id int64
		var m matchMeta
		if err := rows.Scan(&id, &m.patch, &m.extracted); err != nil {
			return nil, err
		}
		meta[id] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []models.MetricSeriesPoint
	for _, u := range units {
		m, ok := meta[u.ref.scope.MatchID]
		if !ok {
			continue // the match is gone; its point would not be served
		}
		for _, row := range u.rows {
			if row.Value == nil {
				continue
			}
			out = append(out, models.MetricSeriesPoint{
				MetricID:    row.MetricID,
				MatchID:     u.ref.scope.MatchID,
				Value:       *row.Value,
				Patch:       m.patch,
				ExtractedAt: nullTime(m.extracted),
			})
		}
	}
	return out, nil
}

// seriesPointLess is the trend's ORDER BY in Go (freshValueSQL's
// scopeSeries): unknown patches (0) trailing, patch ascending, then
// import time, match id and metric id — so a merged point lands exactly
// where the SELECT would have put it.
func seriesPointLess(a, b models.MetricSeriesPoint) int {
	if (a.Patch == 0) != (b.Patch == 0) {
		if a.Patch == 0 {
			return 1
		}
		return -1
	}
	if c := cmp.Compare(a.Patch, b.Patch); c != 0 {
		return c
	}
	if c := a.ExtractedAt.Compare(b.ExtractedAt); c != 0 {
		return c
	}
	if c := cmp.Compare(a.MatchID, b.MatchID); c != 0 {
		return c
	}
	return cmp.Compare(a.MetricID, b.MetricID)
}

// bumpMetricAndDependents is the cascade version bump (design §4): in
// the CALLER'S transaction it walks metric_deps forward from id — the
// edited metric plus every TRANSITIVE dependent — and adds 1 to each
// row's version. One tx = atomic: nothing is partially behind after
// commit, and the order of the UPDATEs inside it is irrelevant.
//
// The walk is by NAME (metric_deps stores the referenced metric's UNIQUE
// name — ids churn on plugin replace) and only ever moves FORWARD
// (dependents of already-bumped names), so a hand-edited cycle cannot
// loop forever: every metric is bumped exactly once. The walk reads
// metric_deps as the transaction sees it, and no edge has been rewritten:
// a rename with dependents is refused, so every name the walk follows
// still resolves to a metric that exists.
//
// The bump marks the metric behind (MetricCoverage reads the stored
// version); it writes NOTHING into metric_values — deletion of outdated
// rows is the sweep's alone (design §4: SaveMetric stays a pure bump tx,
// SetConfig a pure config bump).
func bumpMetricAndDependents(tx *sql.Tx, id int64) error {
	seen := map[int64]bool{}
	frontier := []int64{id}
	for len(frontier) > 0 {
		ids := make([]any, 0, len(frontier))
		ph := make([]string, 0, len(frontier))
		for _, f := range frontier {
			ids = append(ids, f)
			ph = append(ph, "?")
		}
		// Read the frontier's (id, name) pairs FIRST — the rows must be
		// closed before any UPDATE runs: a tx is one connection, and an
		// open cursor would block the writes below.
		type node struct {
			id   int64
			name string
		}
		var nodes []node
		rows, err := tx.Query(`SELECT id, name FROM metrics WHERE id IN (`+strings.Join(ph, ",")+`)`, ids...)
		if err != nil {
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		for rows.Next() {
			var n node
			if err := rows.Scan(&n.id, &n.name); err != nil {
				rows.Close()
				return fmt.Errorf("couldn't update the metric versions: %w", err)
			}
			nodes = append(nodes, n)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		rows.Close()
		if len(nodes) == 0 {
			break
		}
		var names []any
		var namePh []string
		for _, n := range nodes {
			if _, err := tx.Exec(`UPDATE metrics SET version = version + 1 WHERE id = ?`, n.id); err != nil {
				return fmt.Errorf("couldn't update the metric versions: %w", err)
			}
			seen[n.id] = true
			names = append(names, n.name)
			namePh = append(namePh, "?")
		}
		// Next frontier: every metric referencing a bumped name that has
		// not been bumped yet.
		next, err := tx.Query(
			`SELECT DISTINCT metric_id FROM metric_deps WHERE dep_name IN (`+strings.Join(namePh, ",")+`)`,
			names...,
		)
		if err != nil {
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		var f2 []int64
		for next.Next() {
			var nid int64
			if err := next.Scan(&nid); err != nil {
				next.Close()
				return fmt.Errorf("couldn't update the metric versions: %w", err)
			}
			if !seen[nid] {
				f2 = append(f2, nid)
			}
		}
		if err := next.Err(); err != nil {
			next.Close()
			return fmt.Errorf("couldn't update the metric versions: %w", err)
		}
		next.Close()
		frontier = f2
	}
	return nil
}

// RawRoundKey is one round of a ready match: the (match_id, number) pair
// the :round bind is keyed by (03-QUERIES.md §5).
type RawRoundKey struct {
	MatchID int64
	Round   int
}

// ReadyMatchIDs lists the ready matches, ascending: the units a :match_id
// raw metric runs over.
func (s *Store) ReadyMatchIDs() ([]int64, error) {
	rows, err := s.query(`SELECT id FROM matches WHERE status = 'ready' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ReadyMapNames lists the distinct map names of ready matches, ascending, as
// the matches row spells them (a workshop path is listed too). The caller
// filters to the official defuse maps (mappack.IsMapName): the store does not
// decide what a map unit is.
func (s *Store) ReadyMapNames() ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT map FROM matches WHERE status = 'ready' AND map != '' ORDER BY map`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the ready maps: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("couldn't list the ready maps: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// ReadyHumanSteamIDs lists the distinct human players of ready matches,
// ascending: the units a :steam_id raw metric runs over.
func (s *Store) ReadyHumanSteamIDs() ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT p.steam_id FROM players p
		JOIN matches m ON m.id = p.match_id
		WHERE m.status = 'ready' AND p.is_bot = 0 ORDER BY p.steam_id`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the players: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the players: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ReadyRounds lists the rounds of ready matches in (match, number) order:
// the units a :match_id + :round raw metric runs over.
func (s *Store) ReadyRounds() ([]RawRoundKey, error) {
	rows, err := s.query(`SELECT r.match_id, r.number FROM rounds r
		JOIN matches m ON m.id = r.match_id
		WHERE m.status = 'ready' ORDER BY r.match_id, r.number`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the rounds: %w", err)
	}
	defer rows.Close()
	var out []RawRoundKey
	for rows.Next() {
		var k RawRoundKey
		if err := rows.Scan(&k.MatchID, &k.Round); err != nil {
			return nil, fmt.Errorf("couldn't list the rounds: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// backfillTouched is the first gate pass for raw metrics whose touched set
// is unknown: the baseline schema inserts the builtins with touched ”, so
// Open derives each one's set through the statement gate (AnalyzeMetricSQL,
// the same statement half GateSQL runs at save). A statement the gate
// refuses keeps ” and reads behind. Rows are collected before any write:
// a cursor and the UPDATEs that consume it share one transaction.
//
// The admission is an op (plan 2.8). CLASS: Derived — like every
// Open-time write (plan 2.1): it re-runs on every Open until it has
// nothing left to do. Unkeyed: the backfill is one statement sweep, not
// a per-metric write to coalesce. Like applySchema, the call ends with a
// fence on the op's tables (plan §7 step 8.1): Open hands back a store
// whose baseline writes have all committed — an empty queue, which the
// Manual-mode tests use as their baseline — and a dropped backfill is
// redone by the next Open.
func (s *Store) backfillTouched() error {
	if err := s.runOp(writeback.Derived("couldn't derive the touched tables", "", []string{"metrics"}, struct{}{}, applyBackfillTouched)); err != nil {
		return err
	}
	if err := s.fenceRaw(context.Background(), "metrics"); err != nil {
		return fmt.Errorf("couldn't derive the touched tables: %w", err)
	}
	return nil
}

// applyBackfillTouched derives and stores the touched set inside the
// writer's transaction. The RMW read (which rows still need one) is part
// of that transaction, so it cannot race a save that lands between the
// read and the writes; the writer owns the commit, so there is no BEGIN
// or COMMIT here — an error returns out and rolls the op's savepoint back.
func applyBackfillTouched(tx *sql.Tx, _ struct{}) error {
	rows, err := tx.Query(`SELECT id, run_expr FROM metrics WHERE touched = ''`)
	if err != nil {
		return fmt.Errorf("couldn't derive the touched tables: %w", err)
	}
	type todo struct {
		id   int64
		expr string
	}
	var list []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.id, &t.expr); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't derive the touched tables: %w", err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't derive the touched tables: %w", err)
	}
	rows.Close()
	// One transaction for the whole backfill: each autocommit UPDATE is its
	// own fsync, which made a fresh open take tens of seconds on disk.
	for _, t := range list {
		st, gerr := AnalyzeMetricSQL(t.expr, nil)
		if gerr != nil {
			continue
		}
		res, err := tx.Exec(`UPDATE metrics SET touched = ? WHERE id = ?`,
			touchedColumn(StoredTouched(st.Touched, len(st.Refs) > 0)), t.id)
		if err == nil {
			err = affectedOrNotFound(res, "saving the metric's touched tables")
		}
		if err != nil {
			return fmt.Errorf("couldn't save the metric's touched tables: %w", err)
		}
	}
	return nil
}
