package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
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
// the baseline schema already created it).
func (s *Store) ensureMetricsTable() error {
	if _, err := s.db.Exec(metricsTableDDL); err != nil {
		return fmt.Errorf("couldn't prepare the metrics table: %w", err)
	}
	return nil
}

// pluginCols is the plugins-registry row (G1): the ONE list — the upsert
// INSERT, GetPluginRow and ListPluginRows all use it verbatim.
const pluginCols = `id, name, version, path, hash, enabled, error, installed_at`

// UpsertPlugin inserts or replaces one plugins-registry row keyed by id.
// installed_at is refreshed on every upsert (reinstall time).
func (s *Store) UpsertPlugin(row PluginRow) error {
	_, err := s.db.Exec(
		`INSERT INTO plugins (`+pluginCols+`)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, version = excluded.version, path = excluded.path,
			hash = excluded.hash, enabled = excluded.enabled, error = excluded.error,
			installed_at = excluded.installed_at`,
		scrub(row.ID), scrub(row.Name), scrub(row.Version), scrub(row.Path),
		scrub(row.Hash), b2i(row.Enabled), scrub(row.Error), time.Now(),
	)
	if err != nil {
		return fmt.Errorf("couldn't save the plugin: %w", err)
	}
	return nil
}

// GetPluginRow returns one registry row (ErrNotFound when absent).
func (s *Store) GetPluginRow(id string) (PluginRow, error) {
	var (
		row       PluginRow
		enabled   int64
		installed time.Time
	)
	err := s.rdb().QueryRow(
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
	rows, err := s.rdb().Query(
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
func (s *Store) SetPluginEnabledRow(id string, enabled bool) error {
	res, err := s.db.Exec(`UPDATE plugins SET enabled = ? WHERE id = ?`, b2i(enabled), scrub(id))
	if err != nil {
		return fmt.Errorf("couldn't enable or disable the plugin: %w", err)
	}
	return affectedOrNotFound(res, "enabling or disabling the plugin")
}

// DeletePluginRow removes one registry row (ErrNotFound when absent).
func (s *Store) DeletePluginRow(id string) error {
	res, err := s.db.Exec(`DELETE FROM plugins WHERE id = ?`, scrub(id))
	if err != nil {
		return fmt.Errorf("couldn't delete the plugin: %w", err)
	}
	return affectedOrNotFound(res, "deleting the plugin")
}

// CheckBuiltinMetricCollisions refuses defs whose name already belongs to
// a BUILT-IN metric: the plugin writer upserts by name, so a bundled
// metric naming one would silently overwrite the immutable built-in row
// (it only comes back on a wipe) on the recipient's machine. The check is
// the install-side guard for that one origin — user-vs-plugin name
// collisions keep the upsert's existing behavior (pre-existing, out of
// scope here). It is called BEFORE any write by ReplacePluginMetrics (the
// choke point Install and SetEnabled both funnel through) and ahead of the
// bundle copy by plugin.Manager.Install, so a refused install mutates
// nothing; the error is user copy surfaced through errText verbatim.
func (s *Store) CheckBuiltinMetricCollisions(defs []PluginMetricDef) error {
	if err := s.ensureMetricsTable(); err != nil {
		return err
	}
	for _, d := range defs {
		var n int
		// RMW read: moves into the op (Phase 2)
		if err := s.db.QueryRow(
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
	if err := s.CheckBuiltinMetricCollisions(defs); err != nil {
		return err
	}
	// The run form is the expanded statement, the same one the save path stores: a macro
	// metric that ran unexpanded would fail the gate at every run.
	runs := make([]string, len(defs))
	for i, d := range defs {
		run, err := ExpandMetricMacros(d.Expr)
		if err != nil {
			return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
		}
		runs[i] = run
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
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
		`INSERT INTO metrics (name, title, expr, run_expr, format, doc, origin, plugin_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'plugin', ?, ?)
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
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't save the plugin's metrics: %w", err)
	}
	return nil
}

// DeletePluginMetrics removes one plugin's metric rows (disable/remove).
func (s *Store) DeletePluginMetrics(pluginID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't delete the plugin's metrics: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	names, err := pluginMetricNames(tx, pluginID)
	if err != nil {
		return err
	}
	// A user metric that reads a removed plugin metric keeps its stored value
	// unless it goes behind here; the next read then fails honestly instead
	// of serving the old number.
	if err := bumpDependentsOf(tx, names); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM metrics WHERE plugin_id = ?`, scrub(pluginID)); err != nil {
		return fmt.Errorf("couldn't delete the plugin's metrics: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't delete the plugin's metrics: %w", err)
	}
	return nil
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
