package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the M5 platform persistence surface: the declarative-plugin
// registry and the plugin-metric rows it mirrors into the `metrics` table
// (created by the baseline schema — G1).
//
// COORDINATION CONTRACT with the metrics engine (M5 §2.1): the metrics
// table this file writes against is exactly:
//
//	CREATE TABLE IF NOT EXISTS metrics (
//		id INTEGER PRIMARY KEY AUTOINCREMENT,
//		name TEXT UNIQUE NOT NULL,
//		title TEXT NOT NULL DEFAULT '',
//		short_name TEXT NOT NULL DEFAULT '',
//		expr TEXT NOT NULL,
//		format TEXT NOT NULL DEFAULT '',
//		doc TEXT NOT NULL DEFAULT '',
//		origin TEXT NOT NULL DEFAULT 'user',
//		plugin_id TEXT NOT NULL DEFAULT '',
//		version INTEGER NOT NULL DEFAULT 1,
//		created_at DATETIME
//
// ensureMetricsTable creates that table IF NOT EXISTS before any plugin
// metric write: a no-op once the baseline schema has created it, and a
// safety net if this code ever runs against a database that predates it.
// Full expression validation belongs to the metrics engine on preview/use
// (plugin metric budget) — the plugin loader enforces structural sanity
// (name + expr non-empty) and runs the engine gate at install.
//
// short_name (optional user-entered short label — the width-constrained
// column-header display criterion short_name || title || name) is NOT a
// plugin-metric field: ReplacePluginMetrics omits it from its INSERT, so
// plugin rows always carry the DEFAULT ''. There is no scope column: a
// plugin metric's scope is derived from its binds like any other metric's
// (ruling 51). version stays omitted — plugin rows start at the column
// DEFAULT 1.

// PluginRow is one plugins-registry row (M5 §2.7).
type PluginRow struct {
	ID          string
	Name        string
	Version     string
	Path        string
	Hash        string
	Enabled     bool
	Error       string
	InstalledAt time.Time
}

// PluginMetricDef is one manifest metric ready to be written into the
// metrics table (origin forced to 'plugin' by the writer).
type PluginMetricDef struct {
	Name   string
	Title  string
	Expr   string
	Format string
	Doc    string
	// Deps are the metric names the statement reads (its metric() references), the
	// dependency edges the row carries. The plugin loader gets them from the gate.
	Deps []string
}

// metricsTableDDL is the exact coordination contract (see file doc).
const metricsTableDDL = `CREATE TABLE IF NOT EXISTS metrics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT UNIQUE NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	short_name TEXT NOT NULL DEFAULT '',
	expr TEXT NOT NULL,
	-- The expanded form of expr: the plain SQL that runs. expr keeps the macro form
	-- (what the editor shows); ExpandMetricMacros writes this at every save.
	run_expr TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL DEFAULT '',
	doc TEXT NOT NULL DEFAULT '',
	origin TEXT NOT NULL DEFAULT 'user',
	plugin_id TEXT NOT NULL DEFAULT '',
	-- The physical tables the metric's compiled statement reads, comma-
	-- joined and sorted, derived by the save
	-- gate. '' means not derived (builtins until their port; plugin rows
	-- after an upsert until the next gate pass).
	touched TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME,
	held INTEGER NOT NULL DEFAULT 0,
	-- 0 = disabled: the row, its values and edges stay, but nothing computes it (SetMetricEnabled).
	enabled INTEGER NOT NULL DEFAULT 1,
	-- The side a larger value favours: higher | lower | neutral (neutral = no side; the default for
	-- user and plugin rows). Best marks and tone classes read it from the catalog, never a view set.
	direction TEXT NOT NULL DEFAULT 'neutral',
	-- The pooled career metric shown as the trend panel's reference line (never a window mean;
	-- '' = none). The panel reads it from the catalog.
	career_twin TEXT NOT NULL DEFAULT ''
)`

// ensureMetricsTable creates the metrics table when missing (no-op when
// the baseline schema already created it). It is one Durable op: it is a
// write, and the writer owns every write (plan 4.1), so both of its
// callers (the collision check and the plugin-metric replace) wait for
// it like any other.
func (s *Store) ensureMetricsTable() error {
	p := metricsEnsureOp{out: &metricsEnsureResult{}}
	if err := admitOp(s, "metrics.ensure-table", "metrics.ensure-table", "", []string{"metrics"}, p, applyEnsureMetricsTable); err != nil {
		return err
	}
	return nil
}

// metricsEnsureOp is ensureMetricsTable's payload; metricsEnsureResult
// carries the apply's own error back to the caller (the runOp rule).
type metricsEnsureOp struct {
	out *metricsEnsureResult
}

type metricsEnsureResult struct {
	Err error
}

// applyEnsureMetricsTable runs the defensive CREATE TABLE IF NOT EXISTS
// on the batch's transaction.
func applyEnsureMetricsTable(tx *sql.Tx, p metricsEnsureOp) error {
	_, err := tx.Exec(metricsTableDDL)
	if err != nil {
		err = fmt.Errorf("couldn't prepare the metrics table: %w", err)
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// pluginCols is the plugins-registry row (G1): the ONE list — the upsert
// INSERT, GetPluginRow and ListPluginRows all use it verbatim.
const pluginCols = `id, name, version, path, hash, enabled, error, installed_at`

// UpsertPlugin inserts or replaces one plugins-registry row keyed by id.
// installed_at is refreshed on every upsert (reinstall time).
// The call ends at the journal record's fsync (plan 7 Phase 7(e)):
// there is no refusal to lose — the upsert's ON CONFLICT(id) is the
// only identity rule it answers to — so
// the call returns at the journal record's fsync.
func (s *Store) UpsertPlugin(row PluginRow) error {
	p := pluginUpsertOp{Row: row, out: &pluginUpsertResult{}}
	if err := admitOp(s, "plugin.upsert", "plugin.upsert", row.ID, []string{"plugins"}, p, applyPluginUpsert); err != nil {
		return err
	}
	return nil
}

// pluginUpsertOp is UpsertPlugin's payload; pluginUpsertResult carries
// the apply's own error back to the caller (the runOp rule).
type pluginUpsertOp struct {
	Row PluginRow
	out *pluginUpsertResult
}

type pluginUpsertResult struct {
	Err error
}

// applyPluginUpsert is the registry upsert on the batch's transaction.
// plugins.name carries no UNIQUE constraint (schema.sql keys the table
// by id alone) and no caller checks it, so there is no name validation
// to move into the admission here: the upsert's ON CONFLICT(id) is the
// only identity rule the write answers to (plan 4.5 item 1's table cites
// a column this schema does not have — see validationReadTables).
func applyPluginUpsert(tx *sql.Tx, p pluginUpsertOp) error {
	_, err := tx.Exec(
		`INSERT INTO plugins (`+pluginCols+`)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, version = excluded.version, path = excluded.path,
			hash = excluded.hash, enabled = excluded.enabled, error = excluded.error,
			installed_at = excluded.installed_at`,
		scrub(p.Row.ID), scrub(p.Row.Name), scrub(p.Row.Version), scrub(p.Row.Path),
		scrub(p.Row.Hash), b2i(p.Row.Enabled), scrub(p.Row.Error), time.Now(),
	)
	if err != nil {
		err = fmt.Errorf("couldn't save the plugin: %w", err)
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// GetPluginRow returns one registry row (ErrNotFound when absent).
func (s *Store) GetPluginRow(id string) (PluginRow, error) {
	var (
		row       PluginRow
		enabled   int64
		installed time.Time
	)
	err := s.queryRow(
		`SELECT `+pluginCols+`
		 FROM plugins WHERE id = ?`, scrub(id),
	).Scan(&row.ID, &row.Name, &row.Version, &row.Path, &row.Hash, &enabled, &row.Error, &installed)
	if errors.Is(err, sql.ErrNoRows) {
		return PluginRow{}, ErrNotFound
	}
	if err != nil {
		return PluginRow{}, fmt.Errorf("couldn't load the plugin: %w", err)
	}
	row.Enabled = i2b(enabled)
	row.InstalledAt = installed
	return row, nil
}

// ListPluginRows returns every registry row, id ASC.
func (s *Store) ListPluginRows() ([]PluginRow, error) {
	rows, err := s.query(
		`SELECT ` + pluginCols + `
		 FROM plugins ORDER BY id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the plugins: %w", err)
	}
	defer rows.Close()
	var out []PluginRow
	for rows.Next() {
		var (
			row       PluginRow
			enabled   int64
			installed time.Time
		)
		if err := rows.Scan(&row.ID, &row.Name, &row.Version, &row.Path, &row.Hash, &enabled, &row.Error, &installed); err != nil {
			return nil, fmt.Errorf("couldn't load the plugins: %w", err)
		}
		row.Enabled = i2b(enabled)
		row.InstalledAt = installed
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the plugins: %w", err)
	}
	return out, nil
}

// SetPluginEnabledRow toggles one registry row (ErrNotFound when absent).
// The row's existence is the gate INSIDE the admission (plan 4.5 item
// 1), so an unknown id returns ErrNotFound with no op in the queue and
// a concurrent delete cannot slip between the check and this write —
// the admission locks plugins and fences on it; the apply's zero-row
// check (affectedOrNotFound) is the race backstop. The call ends at
// the journal record's fsync (plan 7 Phase 7(e)): the refusal the
// caller gets is the gate's.
func (s *Store) SetPluginEnabledRow(id string, enabled bool) error {
	p := pluginEnableOp{ID: id, Enabled: enabled, out: &pluginRowResult{}}
	return s.admit(admitLocks([]string{"plugins"}, pluginRowReads...), func() (writeback.Op, error) {
		if err := pluginRowExistsGate(fencedReads{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("plugin.enable", "plugin.enable", id, []string{"plugins"}, p, applyPluginEnable), nil
	})
}

// DeletePluginRow removes one registry row (ErrNotFound when absent).
// The gate and the class are SetPluginEnabledRow's, inside the
// admission; the call ends at the journal record's fsync.
func (s *Store) DeletePluginRow(id string) error {
	p := pluginDeleteOp{ID: id, out: &pluginRowResult{}}
	return s.admit(admitLocks([]string{"plugins"}, pluginRowReads...), func() (writeback.Op, error) {
		if err := pluginRowExistsGate(fencedReads{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("plugin.delete", "plugin.delete", id, []string{"plugins"}, p, applyPluginDelete), nil
	})
}

// pluginRowReads is the registry row gate's read set (admit.go's
// naming): the row an enable or a delete must find. plugins is not in
// admit.go's validationReadTables — it carries no name UNIQUE and no
// other validation reads it — so these admissions name it themselves.
var pluginRowReads = []string{"plugins"}

// pluginRowExistsGate is the registry row gate over an arbitrary read
// surface: ErrNotFound when no row holds the id, the same wording the
// apply's affectedOrNotFound backstop produces. It runs inside the
// admission (the caller's refusal) and inside the apply.
func pluginRowExistsGate(q rowQuerier, id string) error {
	var one int
	err := q.QueryRow(`SELECT 1 FROM plugins WHERE id = ?`, scrub(id)).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("couldn't load the plugin: %w", err)
	}
	return nil
}

// pluginEnableOp / pluginDeleteOp are the registry toggle and delete
// payloads; pluginRowResult carries the apply's own error back to the
// caller (the runOp rule).
type pluginEnableOp struct {
	ID      string
	Enabled bool
	out     *pluginRowResult
}

type pluginDeleteOp struct {
	ID  string
	out *pluginRowResult
}

type pluginRowResult struct {
	Err error
}

// applyPluginEnable toggles one registry row on the batch's
// transaction.
func applyPluginEnable(tx *sql.Tx, p pluginEnableOp) error {
	res, err := tx.Exec(`UPDATE plugins SET enabled = ? WHERE id = ?`, b2i(p.Enabled), scrub(p.ID))
	if err != nil {
		err = fmt.Errorf("couldn't enable or disable the plugin: %w", err)
	} else {
		err = affectedOrNotFound(res, "enabling or disabling the plugin")
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// applyPluginDelete removes one registry row on the batch's
// transaction.
func applyPluginDelete(tx *sql.Tx, p pluginDeleteOp) error {
	res, err := tx.Exec(`DELETE FROM plugins WHERE id = ?`, scrub(p.ID))
	if err != nil {
		err = fmt.Errorf("couldn't delete the plugin: %w", err)
	} else {
		err = affectedOrNotFound(res, "deleting the plugin")
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// CheckBuiltinMetricCollisions refuses defs whose name already belongs to
// a BUILT-IN metric: the plugin writer upserts by name, so a bundled
// metric naming one would silently overwrite the immutable built-in row
// (it only comes back on a wipe) on the recipient's machine. The check is
// the install-side guard for that one origin — user-vs-plugin name
// collisions keep the upsert's existing behavior (pre-existing, out of
// scope here). It runs inside ReplacePluginMetrics' ADMISSION (the
// choke point Install and SetEnabled both funnel through — plan 4.5
// item 1, so the check and the enqueue are one critical section), and
// plugin.Manager.Install calls this method ahead of the bundle copy, so
// a refused install mutates nothing; the error is user copy surfaced
// through errText verbatim. ReplacePluginMetrics' apply re-runs the
// same check on its own transaction (the RMW read moved into the op),
// and admitLocks' fence on pluginMetricCollisionReads is what keeps a
// name taken in between from ever overwriting a built-in.
func (s *Store) CheckBuiltinMetricCollisions(defs []PluginMetricDef) error {
	if err := s.ensureMetricsTable(); err != nil {
		return err
	}
	return checkBuiltinMetricCollisions(fencedReads{s}, defs)
}

// pluginMetricCollisionReads is the builtin-collision gate's read set
// (admit.go's naming): the metrics rows a bundled name must not land on.
var pluginMetricCollisionReads = []string{"metrics"}

// checkBuiltinMetricCollisions is the collision check over an arbitrary
// read surface: the admission's fenced surface, the batch's transaction
// inside the apply.
func checkBuiltinMetricCollisions(q rowQuerier, defs []PluginMetricDef) error {
	for _, d := range defs {
		var n int
		if err := q.QueryRow(
			`SELECT COUNT(*) FROM metrics WHERE origin = 'builtin' AND name = ?`, scrub(d.Name),
		).Scan(&n); err != nil {
			return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
		}
		if n > 0 {
			return fmt.Errorf("the plugin metric %q would replace a built-in metric of the same name — rename it in the plugin first", scrub(d.Name))
		}
	}
	return nil
}

// pluginMetricReplaceWrites is every table the replace's apply writes:
// the metrics rows (the plugin's delete — whose ON DELETE CASCADE takes
// its metric_values, metric_runs, metric_mark_seq and metric_deps rows
// — and the by-name upsert) and the rewritten metric_deps edges. The
// dependent bump writes metrics only (bumpMetricAndDependents writes
// nothing into metric_values).
var pluginMetricReplaceWrites = []string{
	"metrics", "metric_values", "metric_runs", "metric_mark_seq", "metric_deps",
}

// pluginMetricsReplaceOp is ReplacePluginMetrics' payload: the defs and
// their pre-expanded run forms (the macro expansion is pure and runs
// before the enqueue), owned by the op from enqueue on. IDs is the id
// range the allocator reserved for the defs' new rows (plan 4.5 item 2),
// aligned with Defs: an upsert that hits an existing name keeps that
// row's id and the reserved one is skipped.
type pluginMetricsReplaceOp struct {
	PluginID string
	Defs     []PluginMetricDef
	Runs     []string
	IDs      []int64
	out      *pluginMetricsResult
}

// pluginMetricsDeleteOp is DeletePluginMetrics' payload.
type pluginMetricsDeleteOp struct {
	PluginID string
	out      *pluginMetricsResult
}

// pluginMetricsResult carries the apply's own error back to the caller
// (the runOp rule — callers match on driver text like isUniqueErr).
type pluginMetricsResult struct {
	Err error
}

// applyReplacePluginMetrics is the replace's write: the builtin-
// collision check first (so a refusal writes nothing), then the
// synchronous transaction's body. It reads only through tx.
func applyReplacePluginMetrics(tx *sql.Tx, p pluginMetricsReplaceOp) error {
	var err error
	if e := checkBuiltinMetricCollisions(tx, p.Defs); e != nil {
		err = e
	} else {
		err = replacePluginMetricsTx(tx, p.PluginID, p.Defs, p.Runs, p.IDs)
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// replacePluginMetricsTx is ReplacePluginMetrics' transactional body
// (the check has already run): the dependent bump, the delete, the
// by-name upsert and the edge rewrite, all on the caller's
// transaction.
func replacePluginMetricsTx(tx *sql.Tx, pluginID string, defs []PluginMetricDef, runs []string, ids []int64) error {
	// The plugin's names (the stored ones and the incoming ones) lose or
	// change their upstream rows, so every metric that reads them goes behind.
	names, err := pluginMetricNames(tx, pluginID)
	if err != nil {
		return err
	}
	for _, d := range defs {
		names = append(names, d.Name)
	}
	if err := bumpDependentsOf(tx, names); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM metrics WHERE plugin_id = ?`, scrub(pluginID)); err != nil {
		return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
	}
	stmt, err := tx.Prepare(
		`INSERT INTO metrics (id, name, title, expr, run_expr, format, doc, origin, plugin_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 'plugin', ?, ?)
		 ON CONFLICT(name) DO UPDATE SET
			title = excluded.title, expr = excluded.expr, run_expr = excluded.run_expr,
			format = excluded.format, doc = excluded.doc, origin = excluded.origin,
			plugin_id = excluded.plugin_id,
			touched = ''`,
	)
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
	}
	defer stmt.Close()
	for i, d := range defs {
		if _, err := stmt.Exec(
			idArgAt(ids, i),
			scrub(d.Name), scrub(d.Title), scrub(d.Expr), scrub(runs[i]),
			scrub(d.Format), scrub(d.Doc), scrub(pluginID), time.Now(),
		); err != nil {
			return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
		}
		// The edges follow the row: an upsert keeps the id, so the old edges are replaced too.
		var id int64
		if err := tx.QueryRow(`SELECT id FROM metrics WHERE name = ?`, scrub(d.Name)).Scan(&id); err != nil {
			return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
		}
		if err := replaceMetricDeps(tx, id, d.Deps); err != nil {
			return err
		}
	}
	return nil
}

// ReplacePluginMetrics swaps one plugin's metrics rows: deletes every row
// with plugin_id, then upserts defs keyed by name (origin='plugin').
// Pass nil/empty to just clear. Creates the metrics table when missing.
// The INSERT deliberately omits short_name (DEFAULT empty string) —
// plugin manifests carry no short label, so plugin metric rows never
// have one. version is omitted likewise (DEFAULT 1).
//
// Before any write the builtin-collision check below runs: the upsert is
// keyed by name, so a bundled metric naming a BUILT-IN would silently
// overwrite the immutable built-in row (it only comes back on a wipe).
// User-vs-plugin name collisions keep the upsert's existing behavior.
//
// Deliberately NOT replaceMatchRows: the delete keys on plugin_id (not
// match_id), the INSERT carries a literal 'plugin' for origin (9 of its
// 10 placeholders) plus an ON CONFLICT upsert clause — neither fits the
// helper's `WHERE match_id = ?` + plain-VALUES body.
func (s *Store) ReplacePluginMetrics(pluginID string, defs []PluginMetricDef) error {
	if err := s.ensureMetricsTable(); err != nil {
		return err
	}
	p := pluginMetricsReplaceOp{PluginID: pluginID, Defs: defs, out: &pluginMetricsResult{}}
	p.IDs = s.ids.nextN(fencedReads{s}, "metrics", len(defs))
	// Both user-facing refusals run INSIDE the admission (plan 4.5 item
	// 1), in the order the caller has always seen them: the builtin-
	// collision check first (the upsert is keyed by name, so a bundled
	// metric naming a BUILT-IN would silently overwrite the immutable
	// built-in row), then the macro expansion that produces the run
	// form. The apply re-runs the collision check on its transaction as
	// the race backstop; admitLocks' fence on metrics is what keeps the
	// two from disagreeing. The call ends at the journal record's fsync
	// (plan 7 Phase 7(e)): the gate's refusal is the one the caller gets.
	return s.admit(admitLocks(pluginMetricReplaceWrites, pluginMetricCollisionReads...), func() (writeback.Op, error) {
		if err := checkBuiltinMetricCollisions(fencedReads{s}, defs); err != nil {
			return writeback.Op{}, err
		}
		// The run form is the expanded statement, the same one the save path stores: a macro
		// metric that ran unexpanded would fail the gate at every run.
		runs := make([]string, len(defs))
		for i, d := range defs {
			run, err := ExpandMetricMacros(d.Expr)
			if err != nil {
				return writeback.Op{}, fmt.Errorf("couldn't save the plugin's metrics: %w", err)
			}
			runs[i] = run
		}
		p.Runs = runs
		return writeback.Durable("plugin.metrics.replace", "plugin.metrics.replace", pluginID, pluginMetricReplaceWrites, p, applyReplacePluginMetrics), nil
	})
}

// DeletePluginMetrics removes one plugin's metric rows (disable/remove).
// Its apply reads and writes only — no
// refusal can come out of it — so the call returns at the
// acknowledgement and the fence carries the delete to every reader.
func (s *Store) DeletePluginMetrics(pluginID string) error {
	p := pluginMetricsDeleteOp{PluginID: pluginID, out: &pluginMetricsResult{}}
	if err := admitOp(s, "plugin.metrics.delete", "plugin.metrics.delete", pluginID, pluginMetricReplaceWrites, p, applyDeletePluginMetrics); err != nil {
		return err
	}
	return nil
}

// applyDeletePluginMetrics is the disable/remove write: the dependent
// bump, then the delete (its ON DELETE CASCADE takes the rows' values,
// run records, mark-seq and edges with it). It reads only through tx.
func applyDeletePluginMetrics(tx *sql.Tx, p pluginMetricsDeleteOp) error {
	var err error
	names, e := pluginMetricNames(tx, p.PluginID)
	if e != nil {
		err = e
	} else {
		// A user metric that reads a removed plugin metric keeps its stored value
		// unless it goes behind here; the next read then fails honestly instead
		// of serving the old number.
		if e := bumpDependentsOf(tx, names); e != nil {
			err = e
		} else if _, e := tx.Exec(`DELETE FROM metrics WHERE plugin_id = ?`, scrub(p.PluginID)); e != nil {
			err = fmt.Errorf("couldn't delete the plugin's metrics: %w", e)
		}
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// pluginMetricNames lists the names of one plugin's stored metric rows.
func pluginMetricNames(tx *sql.Tx, pluginID string) ([]string, error) {
	rows, err := tx.Query(`SELECT name FROM metrics WHERE plugin_id = ?`, scrub(pluginID))
	if err != nil {
		return nil, fmt.Errorf("couldn't read the plugin's metrics: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("couldn't read the plugin's metrics: %w", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the plugin's metrics: %w", err)
	}
	return names, nil
}

// bumpDependentsOf marks behind every metric that reads one of names (its
// metric_deps edge names the name), and each of their dependents, through
// the same bump a save uses. It writes no values.
func bumpDependentsOf(tx *sql.Tx, names []string) error {
	var ids []int64
	for _, n := range names {
		rows, err := tx.Query(`SELECT DISTINCT metric_id FROM metric_deps WHERE dep_name = ?`, scrub(n))
		if err != nil {
			return fmt.Errorf("couldn't mark the dependent metrics behind: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return fmt.Errorf("couldn't mark the dependent metrics behind: %w", err)
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("couldn't mark the dependent metrics behind: %w", err)
		}
	}
	for _, id := range ids {
		if err := bumpMetricAndDependents(tx, id); err != nil {
			return err
		}
	}
	return nil
}
