package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the M5 §2.1 persistence surface: CRUD over the `metrics`
// table created by the baseline schema (schema.sql — column list fixed by
// the coordination contract in platform_store.go). Every write runs as
// one Durable op on the ordered writer (plan 4.1/4.2), with its
// user-facing refusals checked on the fence before the enqueue; the
// read-only console session never reaches these methods.

// metricColumns is the stored metrics column list in scan order. There is
// no scope, subject or partition column (ruling 51): scope
// is derived from the expr's binds on scan (ScopeOfExpr).
const metricColumns = `id, name, title, short_name, expr, run_expr, format, doc, origin,
	plugin_id, touched, version, created_at, enabled, direction, career_twin`

// touchedColumn encodes a touched set for metrics.touched: the sorted table
// names, comma-joined (” = not derived). Table names never contain a comma.
func touchedColumn(tables []string) string {
	return strings.Join(tables, ",")
}

// parseTouched decodes metrics.touched; ” is nil (not derived).
func parseTouched(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// scanMetric reads one metrics row (created_at is nullable → zero time on
// NULL, which the coordination-contract DDL allows).
func scanMetric(row interface{ Scan(...any) error }) (models.MetricRow, error) {
	var (
		m         models.MetricRow
		createdAt sql.NullTime
		touched   string
		enabled   int
	)
	err := row.Scan(
		&m.ID, &m.Name, &m.Title, &m.ShortName, &m.Expr, &m.RunExpr,
		&m.Format, &m.Doc, &m.Origin, &m.PluginID, &touched, &m.Version, &createdAt, &enabled,
		&m.Direction, &m.CareerTwin,
	)
	if err != nil {
		return models.MetricRow{}, err
	}
	m.Scope = ScopeOfExpr(m.RunExpr)
	m.Touched = parseTouched(touched)
	m.CreatedAt = nullTime(createdAt)
	m.Enabled = enabled != 0
	return m, nil
}

// metricOriginRank is the canonical origin ordering expression: builtin
// → user → plugin. It is THE order every metric list sorts by, shared by
// ListMetrics' reference order and ListMetricsPage's windowed walk so the
// two can never drift, and it is the first half of the paged read's
// keyset key.
const metricOriginRank = `CASE origin WHEN 'builtin' THEN 0 WHEN 'user' THEN 1 ELSE 2 END`

// metricOrder is the canonical ORDER BY body (origin rank, then name
// ASC). metrics.name is UNIQUE across every origin (schema.sql), so
// (rank, name) is a unique, stable key for the whole list.
const metricOrder = metricOriginRank + `, name ASC`

// ListMetrics returns every definition, builtin first, then user, then
// plugin (name ASC within each origin).
func (s *Store) ListMetrics() ([]models.MetricRow, error) {
	rows, err := s.query(
		`SELECT ` + metricColumns + ` FROM metrics ORDER BY ` + metricOrder,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	defer rows.Close()
	var out []models.MetricRow
	for rows.Next() {
		m, err := scanMetric(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the metrics: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	return out, nil
}

// Metric-list window bounds (ListMetricsPage's rows per window).
const (
	// ListMetricsPageSize is the default window (the Builder's first
	// window and every "Load more" click fetches one of these). It is
	// deliberately smaller than the library list's 200: the left rail is
	// narrow, rows are two lines tall, and a realistic catalog (the
	// seeded builtin + user + plugin definitions) fits one window — so
	// the window bound only matters for a pathological catalog, where it
	// still keeps the scan and the IPC payload bounded.
	ListMetricsPageSize = 100
	// ListMetricsPageMaxRows is the largest window any caller may ask
	// for — the row scan stays bounded either way.
	ListMetricsPageMaxRows = 500
)

// metricOriginTokens is the CANONICAL metric-origin vocabulary in
// origin-rank order (the three values metricOriginRank sorts by) — the
// tokens ListMetricsPage's origin filter accepts: the Builder Origin
// group's three boxes (Built-in / Custom / Plugin — "builtin",
// "user" the user-authored origin behind the Custom box, "plugin" the
// installed-plugin origin). Like metricFormatTokens it is what makes a
// subset word canonical instead of merely valid; the empty checked set
// is the caller's separate "none" word (see the ORIGIN FILTER note
// below).
var metricOriginTokens = []string{"builtin", "user", "plugin"}

// originFilterPredicate renders ListMetricsPage's origin-subset
// predicate for a word that is neither "" (all-on) nor "none" (all-off,
// the caller's switch): one `origin IN (?, …)` — the canonical
// comma-subset, every token a literal column value (the format vocabulary
// binds its ” value as its own equality; origin has no such bucket). Every token must be known,
// DISTINCT and in metricOriginTokens order (a known-but-reordered word
// is a non-canonical word, and an empty segment is an unknown token),
// so anything else is the pre-SQL rejection `unknown origin filter %q`
// (the scope/format copy) and NO SQL ever runs.
func originFilterPredicate(word string) (string, []any, error) {
	var (
		literals []string
		lastRank = -1
	)
	for _, tok := range strings.Split(word, ",") {
		rank := slices.Index(metricOriginTokens, tok)
		if rank < 0 || rank <= lastRank { // unknown, duplicate or reordered
			return "", nil, fmt.Errorf("couldn't load the metrics: unknown origin filter %q", word)
		}
		lastRank = rank
		literals = append(literals, tok)
	}
	args := make([]any, 0, len(literals))
	for _, lit := range literals {
		args = append(args, lit)
	}
	return `origin IN (` + strings.TrimSuffix(strings.Repeat("?,", len(literals)), ",") + `)`, args, nil
}

// metricFormatTokens is the CANONICAL metric-format vocabulary in enum
// order — the tokens ListMetricsPage's format filter accepts, with
// "auto" naming the format column's ” value (the form's own Auto /
// Int / Float1 / Float2 / Percent / Currency — the editor's format
// select — plus "identity", the key-valued format (metrics expansion
// D2 — the M1 identity seeds), which the Builder's Type filter offers
// but the editor's Format select never does (the filter-only split
// lives in the frontend twin, lib/metricformats.js — metrics expansion
// Phase 7, 2026-11-18). It is the store-side twin of the service's
// metricFormats
// contract (metricservice.go — same vocabulary, one order): the filter
// word is a comma-subset of THESE tokens in THIS order, which is what
// makes the subset word canonical instead of merely valid.
var metricFormatTokens = []string{"auto", "int", "float1", "float2", "percent", "currency", "identity"}

// formatFilterPredicate renders ListMetricsPage's format-subset
// predicate for a word that is neither "" (all-on) nor "none" (all-off,
// the caller's switch): `(format = ? OR format IN (?, …))` — the
// canonical comma-subset with "auto" (the column's ” format) spelled
// as its own equality beside the literal tokens' single IN — plus its
// bound arguments. Every token must be known, DISTINCT and in
// metricFormatTokens order (a known-but-reordered word is a non-
// canonical word, and an empty segment is an unknown token), so
// anything else is the pre-SQL rejection `unknown format filter %q`
// (the origin/scope copy) and NO SQL ever runs.
func formatFilterPredicate(word string) (string, []any, error) {
	var (
		preds    []string
		args     []any
		literals []string
		lastRank = -1
	)
	for _, tok := range strings.Split(word, ",") {
		rank := slices.Index(metricFormatTokens, tok)
		if rank < 0 || rank <= lastRank { // unknown, duplicate or reordered
			return "", nil, fmt.Errorf("couldn't load the metrics: unknown format filter %q", word)
		}
		lastRank = rank
		if tok == "auto" {
			preds = append(preds, `format = ?`)
			args = append(args, "")
			continue
		}
		literals = append(literals, tok)
	}
	if len(literals) > 0 {
		preds = append(preds, `format IN (`+strings.TrimSuffix(strings.Repeat("?,", len(literals)), ",")+`)`)
		for _, lit := range literals {
			args = append(args, lit)
		}
	}
	return `(` + strings.Join(preds, " OR ") + `)`, args, nil
}

// ListMetricsPage returns ONE keyset window of the metric-definition
// list ListMetrics returns: the rows strictly after the cursor row
// (afterID — 0 starts the first window) in ListMetrics' exact order,
// limited to limit rows (<= 0 means ListMetricsPageSize, clamped to
// ListMetricsPageMaxRows). HasNext reports whether another window exists
// beyond the returned rows (the query reads limit+1 rows — a window of
// exactly limit rows with no successor reports false).
//
// SEARCH: query narrows the window SERVER-side with a case-insensitive
// LIKE over name and title — the store.ListPlayers search spelling
// (scrubbed, %-wrapped; SQLite's LIKE is ASCII case-insensitive by
// default). It rides the SAME WHERE as the cursor predicate, so a
// filtered walk tiles the filtered list exactly.
//
// ORIGIN FILTER: originFilter narrows the window SERVER-side to a
// SUBSET of the origin column — the Builder Origin group's three
// checkboxes (Built-in / Custom / Plugin). It is the same canonical
// comma-subset shape as FORMAT below, over
// metricOriginTokens (builtin, user, plugin — metricOriginRank's three
// values): "" = every box checked (no predicate — the whole catalog),
// "none" = no box checked (the empty set, the same spelling scope
// uses), and any other word is a CANONICAL COMMA-SUBSET
// ("builtin,plugin"): every token known, distinct and in
// metricOriginTokens order. An unknown token, an empty element, a
// duplicate or a reorder is rejected before any SQL. It rides the SAME
// WHERE as the search and the cursor, so the composed walk tiles the
// composed list exactly; a client-side filter over a page window would
// drop rows at the window edges.
//
// FORMAT FILTER: formatFilter narrows the window to a SUBSET of the
// format column — the Builder Filters popover's fourth group (Type).
// Unlike the three pairs it is not a pair but a seven-way checkbox set,
// so the word is the CHECKED SET in metricFormatTokens' canonical order:
// "" = every box checked (no predicate — the other groups' all-on),
// "none" = no box checked (the empty set, the same spelling origin
// uses), and any other word is a CANONICAL COMMA-SUBSET
// ("auto,int,float1"): every token known, distinct, in enum order — and
// the "auto" token names the column's ” format, bound as its own
// `format = ?` equality beside the literal tokens' single
// `format IN (?, …)`. The whole disjunction is parameterized — no
// token ever reaches the SQL text. An unknown token or an unknown word
// shape is rejected before any SQL.
//
// CURSOR: the caller passes the last window's row id, and the store
// resolves it to that row's stored (origin rank, name) — the same
// in-store resolution ListMatchesPage does (one driver path, and a
// cursor row that vanished between two windows is ErrNotFound instead of
// a silently mis-placed page). The cursor row may sit OUTSIDE a
// filtered set (a builtin cursor on a "user,plugin" walk): it still
// resolves, because the predicate is the row's stored key, not membership.
//
// KEYSET PREDICATE: `(rank, name) > (?, ?)` — SQLite's row-value
// comparison is lexicographic over the pair, which is exactly what
// `ORDER BY rank, name ASC` needs, and it keeps the CASE expression
// spelled once instead of the three-fold composite expansion. The
// composite key is unique (metrics.name is UNIQUE across origins), so
// no id tie-break is needed: windows can neither skip nor duplicate a
// row, and each origin stays contiguous across window boundaries — the
// view renders its Builtins/Custom/Plugins headers from those runs.
func (s *Store) ListMetricsPage(query string, originFilter string, formatFilter string, afterID int64, limit int) (*models.MetricListPage, error) {
	if limit <= 0 {
		limit = ListMetricsPageSize
	}
	if limit > ListMetricsPageMaxRows {
		limit = ListMetricsPageMaxRows
	}
	var (
		where strings.Builder
		args  []any
	)
	// addWhere appends ONE ANDed predicate to the shared WHERE — every
	// narrowing (origin filter, format filter, search, cursor) rides the same
	// clause, so they compose in any order and none can silently bypass
	// another.
	addWhere := func(pred string, a ...any) {
		if where.Len() == 0 {
			where.WriteString(" WHERE ")
		} else {
			where.WriteString(" AND ")
		}
		where.WriteString(pred)
		args = append(args, a...)
	}
	// The origin subset goes first (the coarsest narrowing). "none" is
	// a constant-false predicate rather than a view-side short-circuit
	// so all-off keeps the ONE read path (same cache key shape, same
	// cursor semantics as every other window); every other word is the
	// canonical comma-subset originFilterPredicate renders — its
	// rejection happens there, before any SQL.
	switch originFilter {
	case "": // no predicate — the whole catalog
	case "none":
		addWhere(`0 = 1`)
	default:
		pred, a, err := originFilterPredicate(originFilter)
		if err != nil {
			return nil, err
		}
		addWhere(pred, a...)
	}
	// The format subset (see the FORMAT FILTER note above): "none" is
	// the empty set like origin's, and every other non-empty word is
	// the canonical comma-subset formatFilterPredicate renders — its
	// rejection happens there, before any SQL.
	switch formatFilter {
	case "": // no predicate — every format
	case "none":
		addWhere(`0 = 1`)
	default:
		pred, a, err := formatFilterPredicate(formatFilter)
		if err != nil {
			return nil, err
		}
		addWhere(pred, a...)
	}
	if qq := scrub(query); qq != "" {
		addWhere(`(name LIKE ? OR title LIKE ?)`, "%"+qq+"%", "%"+qq+"%")
	}
	if afterID > 0 {
		after, a, err := s.metricKeysetAfter(afterID)
		if err != nil {
			return nil, err
		}
		addWhere("("+after+")", a...)
	}
	// limit+1: the extra row is the "there is more" probe, never returned.
	var b strings.Builder
	b.WriteString(`SELECT ` + metricColumns + ` FROM metrics`)
	b.WriteString(where.String())
	fmt.Fprintf(&b, " ORDER BY %s LIMIT %d", metricOrder, limit+1)

	rows, err := s.query(b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	defer rows.Close()
	page := &models.MetricListPage{Rows: []models.MetricRow{}}
	for rows.Next() {
		m, err := scanMetric(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the metrics: %w", err)
		}
		page.Rows = append(page.Rows, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	if len(page.Rows) > limit {
		page.Rows = page.Rows[:limit]
		page.HasNext = true
	}
	return page, nil
}

// metricKeysetAfter resolves the cursor row (afterID) to its stored
// (origin rank, name) and renders the "strictly after" row-value
// predicate with its bound arguments (see ListMetricsPage). ErrNotFound
// when the cursor row no longer exists.
func (s *Store) metricKeysetAfter(afterID int64) (string, []any, error) {
	var (
		rank int
		name string
	)
	err := s.queryRow(
		`SELECT `+metricOriginRank+`, name FROM metrics WHERE id = ?`, afterID,
	).Scan(&rank, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, fmt.Errorf("couldn't load the metrics: %w", ErrNotFound)
	}
	if err != nil {
		return "", nil, fmt.Errorf("couldn't load the metrics: %w", err)
	}
	return `(` + metricOriginRank + `, name) > (?, ?)`, []any{rank, name}, nil
}

// GetMetric returns one definition by id (ErrNotFound when absent). The
// read goes through the fence, so it never races a pending save.
func (s *Store) GetMetric(id int64) (models.MetricRow, error) {
	return getMetricRow(fencedReads{s}, id)
}

// GetMetricByName returns one definition by its UNIQUE name (ErrNotFound
// when absent). metrics.name is UNIQUE across every origin, so name→id
// resolution is TOTAL — this is the lookup behind metric() references
// (design §2 identity: the name IS the expression's identity).
func (s *Store) GetMetricByName(name string) (models.MetricRow, error) {
	m, err := scanMetric(s.queryRow(
		`SELECT `+metricColumns+` FROM metrics WHERE name = ?`, scrub(name),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return models.MetricRow{}, ErrNotFound
	}
	if err != nil {
		return models.MetricRow{}, fmt.Errorf("couldn't load the metric: %w", err)
	}
	return m, nil
}

// metricsExec is the statement surface a metrics write runs on: the
// open transaction SaveMetricWithDeps' apply wraps its writes in (the
// store's only write path since every save became one op). Reads ride
// the same surface — a transaction must do its own reads (a fenced
// read while the tx holds the connection would block on it, and an
// apply may never reach the fence).
type metricsExec interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// fencedReads is the read-only statement surface a validation runs on:
// the fenced helpers (fenced.go), so a check waits for every pending op
// that writes the tables it reads before it decides. A save's gates run
// twice — once here, INSIDE the admission (plan 4.5 item 1), where the
// check and the enqueue are one critical section and a user-facing
// refusal returns before any op is enqueued (a Durable apply that
// refused would halt the writer, plan 4.2), and again inside the apply
// on the transaction as the race backstop.
type fencedReads struct{ s *Store }

// The reads of an admission build run inside Admit's gate, so they fence
// raw: a deferred career flush would re-enter admission (analytics.go).
func (f fencedReads) Query(query string, args ...any) (*sql.Rows, error) {
	if err := f.s.fenceRaw(context.Background(), sqlTables(query)...); err != nil {
		return nil, err
	}
	return f.s.rdb().QueryContext(context.Background(), query, args...)
}

func (f fencedReads) QueryRow(query string, args ...any) *sql.Row {
	if err := f.s.fenceRaw(context.Background(), sqlTables(query)...); err != nil {
		return f.s.rdb().QueryRow(`SELECT 1 WHERE 1 = ?`, err)
	}
	return f.s.rdb().QueryRow(query, args...)
}

// getMetricRow is GetMetric over an arbitrary statement surface (an
// open transaction inside an apply, or the fenced surface a validation
// reads through).
func getMetricRow(q rowQuerier, id int64) (models.MetricRow, error) {
	m, err := scanMetric(q.QueryRow(`SELECT `+metricColumns+` FROM metrics WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return models.MetricRow{}, ErrNotFound
	}
	if err != nil {
		return models.MetricRow{}, fmt.Errorf("couldn't load the metric: %w", err)
	}
	return m, nil
}

// metricDirection is the direction a save writes: the caller's catalog word
// (higher|lower|neutral), or `keep` when the caller carried none. A create
// passes neutral (the column default's word) and an update passes the stored
// row's side, so an empty direction is never written to the column. The
// vocabulary check lives at the service (MetricsService.saveMetric, beside the
// format check); this function only resolves the empty case.
func metricDirection(given, keep string) string {
	if strings.TrimSpace(given) == "" {
		return keep
	}
	return given
}

// errMetricNameTaken is the friendly form of the metrics.name UNIQUE
// constraint — one spelling for the apply's isUniqueErr backstop and
// the pre-enqueue name check (metricNameFree), so a refusal reads the
// same wherever it is caught.
func errMetricNameTaken(name string) error {
	return fmt.Errorf("a metric named %q already exists", scrub(name))
}

// metricNameFree refuses a name another metric already holds. It is
// the pre-enqueue run of the UNIQUE check: a refusal here returns
// before any op is enqueued, while insertMetric's isUniqueErr stays as
// the apply's backstop for the race between the check and the apply.
func metricNameFree(q rowQuerier, name string) error {
	var id int64
	err := q.QueryRow(`SELECT id FROM metrics WHERE name = ?`, scrub(name)).Scan(&id)
	switch {
	case err == nil:
		return errMetricNameTaken(name)
	case errors.Is(err, sql.ErrNoRows):
		return nil
	default:
		return fmt.Errorf("couldn't save the metric: %w", err)
	}
}

// insertMetric is the INSERT of a new definition: it runs on the save's
// transaction. direction is the catalog's side a larger value favours;
// the empty one never lands — metricDirection normalizes it to neutral
// on a create, so the column keeps its vocabulary. id is the row's id,
// taken from the allocator at enqueue (plan 4.5 item 2); 0 means a
// record written before ids moved into the app, and SQLite assigns one
// (see idArg).
func insertMetric(q metricsExec, m models.MetricRow, id int64) (int64, error) {
	res, err := q.Exec(
		`INSERT INTO metrics (id, name, title, short_name, expr, run_expr, format, doc, direction, origin, plugin_id, touched, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		idArg(id),
		scrub(m.Name), scrub(m.Title), scrub(m.ShortName), scrub(m.Expr), scrub(m.RunExpr),
		scrub(m.Format), scrub(m.Doc), metricDirection(m.Direction, "neutral"), scrub(m.Origin), scrub(m.PluginID),
		touchedColumn(m.Touched), time.Now(),
	)
	if err != nil {
		if isUniqueErr(err) {
			return 0, errMetricNameTaken(m.Name)
		}
		return 0, fmt.Errorf("couldn't save the metric: %w", err)
	}
	id, err = res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("couldn't save the metric: %w", err)
	}
	return id, nil
}

// metricUpdateGate is every refusal an update can raise, over an
// arbitrary read surface: the origin gate, the builtin rename gate, the
// rename's dangling-reference refusals and the rename-target name
// check. It returns the stored row the UPDATE writes through (the
// keep-side direction). It runs inside the admission on the fenced
// surface, so a refusal never reaches the writer and no op can be
// admitted between the check and the save (plan 4.5 item 1), and again
// inside the apply on the transaction — the same gate either way, so
// the two can never disagree on a single-threaded flow.
func metricUpdateGate(q rowQuerier, m models.MetricRow, builtinEdit bool) (models.MetricRow, error) {
	existing, err := getMetricRow(q, m.ID)
	if err != nil {
		return models.MetricRow{}, err
	}
	if existing.Origin != "user" && (!builtinEdit || existing.Origin != "builtin") {
		return models.MetricRow{}, fmt.Errorf("the %s metric %q cannot be modified", existing.Origin, existing.Name)
	}
	// A built-in keeps its name: other metrics and components compose it by name.
	if existing.Origin == "builtin" && m.Name != existing.Name {
		return models.MetricRow{}, fmt.Errorf("the built-in metric %q can't be renamed", existing.Name)
	}
	// A rename must not leave a component using the old name dangling.
	if m.Name != existing.Name {
		if err := refuseIfReferenced(q, "metric", existing.Name, ""); err != nil {
			return models.MetricRow{}, err
		}
		// Nor another metric: metric() edges are stored by NAME and are
		// never rewritten (there is no splice that rewrites raw SQL), so a
		// rename with dependents would strand every edge on a name that no
		// longer resolves — its invalidation would never reach them and its
		// metric('…') literals would fail the gate. The rename is refused
		// instead, naming the referrers like the component refusal above.
		deps, err := metricDependents(q, existing.Name)
		if err != nil {
			return models.MetricRow{}, err
		}
		if len(deps) > 0 {
			names := make([]string, len(deps))
			for i, d := range deps {
				names[i] = d.Name
			}
			return models.MetricRow{}, fmt.Errorf("can't rename metric %q while %s reads it — edit or delete those first",
				existing.Name, strings.Join(names, ", "))
		}
		// And not onto a name another metric already holds: the friendly
		// UNIQUE refusal, caught before the UPDATE runs (the apply's
		// own isUniqueErr is the backstop for a name taken in between).
		if err := metricNameFree(q, m.Name); err != nil {
			return models.MetricRow{}, err
		}
	}
	return existing, nil
}

// updateMetric is the metric UPDATE: the gate (metricUpdateGate) runs
// on the SAME transactional surface as the write, so it sees the
// transaction's own view, then the row is written through the stored
// row's keep-side direction.
func updateMetric(q metricsExec, m models.MetricRow, builtinEdit bool) error {
	existing, err := metricUpdateGate(q, m, builtinEdit)
	if err != nil {
		return err
	}
	// direction is the catalog's side a larger value favours (neutral =
	// none). It is written with the row, and an EMPTY one from the caller —
	// a payload that never carried the field — keeps the stored side
	// (metricDirection), so a legacy or partial save can never wipe a
	// stored 'lower' to ''.
	if _, err := q.Exec(
		`UPDATE metrics SET name = ?, title = ?, short_name = ?, expr = ?, run_expr = ?, format = ?,
			doc = ?, direction = ?, plugin_id = ?, touched = ? WHERE id = ?`,
		scrub(m.Name), scrub(m.Title), scrub(m.ShortName), scrub(m.Expr), scrub(m.RunExpr),
		scrub(m.Format), scrub(m.Doc), metricDirection(m.Direction, existing.Direction),
		scrub(m.PluginID), touchedColumn(m.Touched), m.ID,
	); err != nil {
		if isUniqueErr(err) {
			return errMetricNameTaken(m.Name)
		}
		return fmt.Errorf("couldn't update the metric: %w", err)
	}
	return nil
}

// validateMetricSave is the save's pre-enqueue gate over the fenced
// surface: every user-facing refusal the save's transaction can raise
// is raised here first, so it is returned before any op exists (a
// Durable apply that refused would halt the writer). It runs INSIDE the
// admission (plan 4.5 item 1), so the reads and the enqueue are one
// critical section; the apply re-runs the same gates on its transaction
// as the race backstop.
//
// deps are the statement's metric() references: they are what the cycle
// check walks with the stored edges (design §2), so a save whose refs
// would close a loop is refused here, before the write exists.
func validateMetricSave(q rowQuerier, m models.MetricRow, builtinEdit bool, deps []string) error {
	if m.ID > 0 {
		existing, err := metricUpdateGate(q, m, builtinEdit)
		if err != nil {
			return err
		}
		return metricCycleFree(q, m.Name, existing.Name, deps)
	}
	if err := metricNameFree(q, m.Name); err != nil {
		return err
	}
	return metricCycleFree(q, m.Name, "", deps)
}

// metricCycleFree refuses a save whose references would close a cycle
// through the metric being saved. The graph is the stored edges, with
// the saved metric's own out-edges replaced by its new references (and
// its old name's edges dropped on a rename); FindCycle walks it, and a
// self-reference is the one-node cycle. This is the service-level check
// moved into the save's admission (plan 4.5 item 1): reading the graph
// and writing it used to be two transactions, so two concurrent saves
// could each pass and close the loop between them.
func metricCycleFree(q rowQuerier, name, oldName string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	edges, err := metricEdges(q)
	if err != nil {
		return err
	}
	if oldName != "" && oldName != name {
		delete(edges, oldName)
	}
	edges[name] = refs
	if cycle := FindCycle(name, edges); cycle != nil {
		return fmt.Errorf("metric %q would reference itself through a cycle (%s); remove one of the references", name, strings.Join(cycle, " -> "))
	}
	return nil
}

// deleteMetricGate is every refusal a delete can raise — the row must
// exist, a built-in is protected, and nothing may still reference the
// metric — over an arbitrary read surface. Pre-enqueue on the fence,
// again inside the apply on the transaction (see validateMetricSave).
func deleteMetricGate(q rowQuerier, id int64) (models.MetricRow, error) {
	existing, err := getMetricRow(q, id)
	if err != nil {
		return models.MetricRow{}, err
	}
	if existing.Origin == "builtin" {
		return models.MetricRow{}, fmt.Errorf("the built-in metric %q can't be deleted", existing.Name)
	}
	if err := refuseIfReferenced(q, "metric", existing.Name, ""); err != nil {
		return models.MetricRow{}, err
	}
	return existing, nil
}

// metricDeleteOp is DeleteMetric's payload: the row it deletes is
// re-checked inside the apply (deleteMetricGate on the transaction) as
// the race backstop. Its out slot is the runOp rule's record of the
// apply's own error (never read here: the call returns at the
// acknowledgement, so the refusal it can still raise is the one its
// admission raised).
type metricDeleteOp struct {
	ID  int64
	out *metricDeleteResult
}

// metricDeleteResult is the delete's apply-side record: Err is the
// apply's own error (unwrapped — the runOp rule).
type metricDeleteResult struct {
	Err error
}

// metricDeleteWrites is every table the delete's apply writes: the row
// itself plus the four tables whose ON DELETE CASCADE rows go with it
// (metric_values, metric_runs, metric_mark_seq, metric_deps — all
// metric_id REFERENCES metrics ON DELETE CASCADE in schema.sql, and
// foreign_keys is on in the DSN).
var metricDeleteWrites = []string{
	"metrics", "metric_values", "metric_runs", "metric_mark_seq", "metric_deps",
}

// applyMetricDelete is DeleteMetric's write: gate (on the tx), DELETE,
// the zero-row refusal. It reads only through tx.
func applyMetricDelete(tx *sql.Tx, p metricDeleteOp) error {
	var err error
	if _, gerr := deleteMetricGate(tx, p.ID); gerr != nil {
		err = gerr
	} else {
		res, e := tx.Exec(`DELETE FROM metrics WHERE id = ?`, p.ID)
		if e != nil {
			err = fmt.Errorf("couldn't delete the metric: %w", e)
		} else {
			err = affectedOrNotFound(res, "deleting the metric")
		}
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// DeleteMetric removes one definition; builtins are protected (contract:
// "builtin protected"), unknown ids yield ErrNotFound. Plugin rows are
// removable by the API — the plugin host re-seeds them on enable. The
// refusals run INSIDE the admission (plan 4.5 item 1); the apply
// re-runs the same gate on its transaction as the race backstop. The
// admission ends at the journal record's fsync (plan 7 Phase 7(e)):
// the gate's tables are admitLocks' lock set, so nothing can move
// them between the check and
// the commit and the apply's copy cannot refuse — the caller returns
// once the journal record is fsynced, and a reader of metrics (or of the
// cascade's four tables) fences on the delete.
func (s *Store) DeleteMetric(id int64) error {
	p := metricDeleteOp{ID: id, out: &metricDeleteResult{}}
	if err := s.admit(admitLocks(metricDeleteWrites, metricDeleteReads...), func() (writeback.Op, error) {
		if _, err := deleteMetricGate(fencedReads{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("metric.delete", "metric.delete", fmt.Sprintf("%d", id), metricDeleteWrites, p, applyMetricDelete), nil
	}); err != nil {
		return err
	}
	return nil
}

// SaveMetricWithDeps upserts one definition AND re-derives its
// metric_deps edges wholesale from the caller-extracted refs (design §2
// no-history rule: edges always describe the CURRENT expression, so no
// edge ever points at a superseded one) — ALL in ONE transaction, so a
// failed save (a name collision, a failed write) leaves every row untouched.
//
// semanticBump is design §4's version-axis marking: when the save
// changed the metric's SEMANTICS (expr / scope — the
// caller decides by comparing against the stored row, the
// analyticservice.go SetConfig no-op pattern), the same transaction
// bumps the metric's version AND every transitive dependent's
// (bumpMetricAndDependents), so after commit nothing is partially
// behind and the behind set IS the remaining work. Display-only edits,
// no-op saves and renames pass false: no bump, no recompute (a rename
// changes no semantics). The bump writes NOTHING into metric_values —
// deleting outdated rows is the sweep's alone.
//
// The edges are keyed by NAME, never by id: metrics.name is the
// expression's identity and ids churn on plugin replace
// (ReplacePluginMetrics deletes + re-inserts). dep_name deliberately
// has NO foreign key — a system-removed upstream (plugin disable) must
// leave the edge so the compute pass resolves-or-fails it honestly;
// metric_id's ON DELETE CASCADE is the backstop for the metric's OWN
// edges (pinned by TestMetricRefDeleteRefusedWhileReferenced).
//
// ReplacePluginMetrics never routes through here (it owns its own
// transaction and never parses exprs), so this method's edge
// maintenance can never block a plugin replace.
func (s *Store) SaveMetricWithDeps(m models.MetricRow, deps []string, semanticBump bool) (models.MetricRow, error) {
	return s.saveMetricWithOverride(m, deps, semanticBump, nil)
}

// MetricOverrideWrite is the builtin_overrides change a builtin metric's
// save carries in its own transaction (owner ruling 44). An edit stores the
// saved expr as the override, keeping Shipped (the shipped SQL) for restore;
// a restore deletes the override and the saved expr is the shipped SQL.
type MetricOverrideWrite struct {
	Restore bool
	Shipped string
}

// SaveBuiltinMetric saves a builtin metric's edited definition (or its
// restored one) and its override in ONE transaction, with the same dependency
// rewrite and semantic-bump cascade as SaveMetricWithDeps.
func (s *Store) SaveBuiltinMetric(m models.MetricRow, deps []string, semanticBump bool, ov MetricOverrideWrite) (models.MetricRow, error) {
	return s.saveMetricWithOverride(m, deps, semanticBump, &ov)
}

// metricSaveOp is the payload of one metric save (SaveMetricWithDeps,
// SaveBuiltinMetric): owned by the op from enqueue on — the row, the
// extracted refs, the semantic-bump flag and the builtin override are
// exactly what was enqueued, and the apply reads nothing else.
type metricSaveOp struct {
	M            models.MetricRow
	Deps         []string
	SemanticBump bool
	Ov           *MetricOverrideWrite
	// NewID is the row id the allocator handed out for a CREATE (m.ID is
	// 0 on a create — it is the update's key, so the new row's id travels
	// beside it), inserted explicitly by the apply (plan 4.5 item 2).
	NewID int64
	// RunExpr and Touched are M's json:"-" inputs: both feed the save's
	// INSERT/UPDATE but never marshal with MetricRow (they are internal
	// to the frontend contract), so the record carries them in their own
	// fields and the decoder copies them back onto M (plan 3.3's payload
	// round-trip — without them a replayed save would write an empty run
	// form and an empty freshness list).
	RunExpr string
	Touched []string
	out     *metricSaveResult
}

// metricSaveResult is the save's apply-side record: Err is the apply's
// own error and ID the row it wrote. Neither reaches the caller — the
// save returns at the acknowledgement and reads the row back through
// the fence instead (see saveMetricWithOverride) — the slot is the
// runOp rule's record.
type metricSaveResult struct {
	Err error
	ID  int64
}

// metricSaveWrites is every table the save's apply writes: the row
// (INSERT or UPDATE), its metric_deps edge set (replaced wholesale),
// the builtin override when the save carries one, and the version bump
// the semantic cascade writes (metrics only — bumpMetricAndDependents
// writes nothing into metric_values).
func metricSaveWrites(ov *MetricOverrideWrite) []string {
	w := []string{"metrics", "metric_deps"}
	if ov != nil {
		w = append(w, "builtin_overrides")
	}
	return w
}

// applyMetricSave is the save's write: insert or update (with its
// gate), the edge rewrite, the override, the semantic bump — the
// synchronous transaction's body, on the batch's transaction. It reads
// only through tx.
func applyMetricSave(tx *sql.Tx, p metricSaveOp) error {
	var (
		id  int64
		err error
	)
	if p.M.ID > 0 {
		err = updateMetric(tx, p.M, p.Ov != nil)
		id = p.M.ID
	} else {
		id, err = insertMetric(tx, p.M, p.NewID)
	}
	if err == nil {
		err = replaceMetricDeps(tx, id, p.Deps)
	}
	if err == nil && p.Ov != nil {
		err = writeMetricOverride(tx, p.M, *p.Ov)
	}
	// The cascade bump runs LAST inside the same tx (order is irrelevant
	// — atomic): by now the graph the walk sees is the post-save one
	// (edges replaced).
	if err == nil && p.SemanticBump && p.M.ID > 0 {
		err = bumpMetricAndDependents(tx, id)
	}
	if p.out != nil {
		p.out.Err = err
		if err == nil {
			p.out.ID = id
		}
	}
	return err
}

func (s *Store) saveMetricWithOverride(m models.MetricRow, deps []string, semanticBump bool, ov *MetricOverrideWrite) (models.MetricRow, error) {
	// A row always carries its run form (see saveMetricWithOverride): the change walk reads it to tell
	// which unit a dependent is bound to, so an empty one would read as unbound.
	if m.RunExpr == "" {
		run, err := ExpandMetricMacros(m.Expr)
		if err != nil {
			return models.MetricRow{}, err
		}
		m.RunExpr = run
	}
	// Every refusal the save can raise runs INSIDE the admission (plan
	// 4.5 item 1): the reads (name, update gate, cycle) and the enqueue
	// are one critical section, so nothing can be admitted between a
	// passed check and this save. A Durable apply that refused would
	// halt the writer (plan 4.2), so the refusal has to come back here;
	// the apply re-runs the same gates as the race backstop. The
	// admission returns at the journal record's fsync (plan 7 Phase 7(e)),
	// so those gates inside it are the
	// refusals the caller sees — admitLocks' fence on metricSaveReads
	// (metrics, metric_deps, component_refs — every table a save gate
	// reads) is what keeps the apply's copies from ever disagreeing.
	p := metricSaveOp{M: m, Deps: deps, SemanticBump: semanticBump, Ov: ov, RunExpr: m.RunExpr, Touched: m.Touched, out: &metricSaveResult{}}
	if m.ID == 0 {
		// A create's row id comes from the allocator (plan 4.5 item 2):
		// m.ID stays 0 — it is the update's key — and the new id travels
		// in NewID for the apply to insert.
		p.NewID = s.ids.next(fencedReads{s}, "metrics")
	}
	writes := metricSaveWrites(ov)
	if err := s.admit(admitLocks(writes, metricSaveReads...), func() (writeback.Op, error) {
		if err := validateMetricSave(fencedReads{s}, m, ov != nil, deps); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("metric.save", "metric.save", m.Name, writes, p, applyMetricSave), nil
	}); err != nil {
		return models.MetricRow{}, err
	}
	// Read the row back through the fence, never from the apply's out
	// slot: the apply has not run when admit returns, so
	// p.out.ID would be zero. The id is the payload's own (the update's
	// key, or the allocator's for a create), and GetMetric's fence on
	// metrics waits for this very save — read-your-writes holds, and a
	// save that never commits surfaces here as ErrHalted instead of a
	// half-written row.
	id := m.ID
	if id == 0 {
		id = p.NewID
	}
	return s.GetMetric(id)
}

// writeMetricOverride keeps builtin_overrides in step with a builtin
// metric's save, inside the save's transaction: an edit upserts the saved
// expr as the override (the shipped SQL is kept from the existing row, or
// from the row's expr before the edit), a restore deletes it.
func writeMetricOverride(q builtinOverrideExec, m models.MetricRow, ov MetricOverrideWrite) error {
	key := MetricOverridePrefix + m.Name
	if ov.Restore {
		if _, err := q.Exec(`DELETE FROM builtin_overrides WHERE id = ?`, scrub(key)); err != nil {
			return fmt.Errorf("couldn't restore the builtin metric: %w", err)
		}
		return nil
	}
	return writeBuiltinOverride(q, key, m.Expr, ov.Shipped)
}

// replaceMetricDeps rewrites ONE metric's edge set from the extracted
// refs: delete every current row, then insert the new set
// (deduplicated — metric_deps is a SET keyed (metric_id, dep_name),
// while the extractor legitimately lists a name once per occurrence).
func replaceMetricDeps(q metricsExec, metricID int64, deps []string) error {
	if _, err := q.Exec(`DELETE FROM metric_deps WHERE metric_id = ?`, metricID); err != nil {
		return fmt.Errorf("couldn't save the metric dependencies: %w", err)
	}
	seen := make(map[string]bool, len(deps))
	for _, d := range deps {
		if seen[d] {
			continue
		}
		seen[d] = true
		if _, err := q.Exec(
			`INSERT INTO metric_deps (metric_id, dep_name) VALUES (?, ?)`, metricID, scrub(d),
		); err != nil {
			return fmt.Errorf("couldn't save the metric dependencies: %w", err)
		}
	}
	return nil
}

// MetricDependents returns every metric whose expression references
// `name` as a full row (name ASC), served by the dep_name-leading index
// — the delete-block read and the rename refusal's work list.
func (s *Store) MetricDependents(name string) ([]models.MetricRow, error) {
	return metricDependents(fencedReads{s}, name)
}

// metricDependents is MetricDependents over an arbitrary statement surface
// (an open transaction inside an apply, or the fenced surface a
// validation reads through), so a save runs the same read inside its
// own transaction — a transaction must do its own reads, and a fenced
// read from inside an apply would fence on the writer's own pending op.
func metricDependents(q rowQuerier, name string) ([]models.MetricRow, error) {
	rows, err := q.Query(
		`SELECT `+metricColumns+` FROM metrics WHERE id IN
			(SELECT metric_id FROM metric_deps WHERE dep_name = ?) ORDER BY name ASC`,
		scrub(name),
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependents: %w", err)
	}
	defer rows.Close()
	var out []models.MetricRow
	for rows.Next() {
		m, err := scanMetric(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the metric dependents: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependents: %w", err)
	}
	return out, nil
}

// metricEdges loads the whole dependency graph keyed by metric name
// (name → the names its expression references), both levels sorted —
// the pure cycle check's input (design §2: a save walks {existing
// edges} ∪ {the saved metric's new refs}). It runs on any read surface:
// the fenced one a validation reads through, or the store's own.
func metricEdges(q rowQuerier) (map[string][]string, error) {
	rows, err := q.Query(
		`SELECT m.name, d.dep_name FROM metric_deps d
		 JOIN metrics m ON m.id = d.metric_id
		 ORDER BY m.name ASC, d.dep_name ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
		}
		out[from] = append(out[from], to)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the metric dependency graph: %w", err)
	}
	return out, nil
}

// ListMetricEdges returns the whole dependency graph on the store's own
// fenced read surface (metricEdges over it) — the read the cycle rule
// and the read gate take outside a save.
func (s *Store) ListMetricEdges() (map[string][]string, error) {
	return metricEdges(fencedReads{s})
}
