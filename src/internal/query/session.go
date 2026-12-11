// Package query is the read-only SQL console session (PRD §5.17
// power-user escape hatch): statement validation + execution on
// the store's separate read-only connection, result mapping with row cap
// and timing, run history, and the schema browser with provenance notes.
//
// Safety layers live in internal/store (documented on RunReadOnly): the
// single-statement/write-verb validator runs BEFORE execution, the session
// connection is `mode=ro` + `query_only` (the write handle is never
// reachable from a console statement), a context deadline is interrupted
// server-side by the driver's progress handler, and reads stop at the row
// cap. This package composes them and owns the console-facing policy:
// defaults (5 000 rows / 5 000 ms), history FIFO depth
// (100, newest kept), the rejection of statements carrying parameters
// (the console supplies no values — store.HasParameters), and the schema
// notes for known tables.
package query

import (
	"errors"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// errStatementParams is the console's parameterized-statement rejection.
// The session executes with NO values (Run below passes none), so a
// statement carrying markers could only fail inside the driver with its
// raw "missing argument with index 1" — say what to do instead, in the
// user's own domain (a pasted metric's compiled SQL is the common way to
// get here; its values are written into the statement on the Builder's
// provenance view). Tier-2 length (≤200), no package prefix.
var errStatementParams = errors.New("this statement has parameters — replace them with values")

const (
	// HistoryDefault is the history list page size when callers pass a
	// non-positive limit.
	HistoryDefault = 50
)

// Session is one console session over a store (the console opens its own
// read-only connection lazily inside the store — one per store).
type Session struct {
	st *store.Store
}

// New returns a console session bound to st.
func New(st *store.Store) *Session { return &Session{st: st} }

// Run validates sqlText (single statement, read verbs only) and executes it
// read-only with the row cap and statement timeout. It writes NO history:
// a read has no side effect on the console's history — the caller records
// the run explicitly through RecordHistory. A statement carrying parameters
// is refused with errStatementParams (this session supplies no values — see below).
// A statement that reads the zone-event linkages names the matches it reads
// through its own filter, so each one is re-linked first (store's
// RefreshZoneLinksForRead — the staleness ruling the metric read path shares):
// a zone-set edit can never be answered with stale zone labels. The result is
// models.QueryResult (row-major
// JSON scalars + timing + truncation + an Err string instead of a rejected
// call, so history can record failures too). Defaults are the store's
// (limit ≤0 → store.DefaultRowLimit, timeoutMS ≤0 → store.DefaultTimeoutMS):
// RunReadOnly owns the normalization.
func (s *Session) Run(sqlText string, limit, timeoutMS int) models.QueryResult {
	// Parameters first: this session supplies no values, so a statement
	// carrying markers is refused HERE (clear, user-facing) instead of
	// reaching the driver and failing with its raw missing-argument text.
	// Everything else — including statements that DO carry markers when a
	// caller passes values through RunReadOnly — keeps the store's layers.
	var (
		res store.ROResult
		err error
	)
	if store.HasParameters(sqlText) {
		err = errStatementParams
	} else if err = store.ValidateConsoleReadSQL(sqlText); err != nil {
		// The statement's own gate runs BEFORE the zone-linkage refresh
		// below: a statement that will be refused re-links nothing, so the
		// failure path carries no needless mark-behind. RunConsole applies
		// the same gate again on its way to execution; this is it, run early.
	} else if err = s.st.RefreshZoneLinksForRead(sqlText); err == nil {
		res, err = s.st.RunConsole(sqlText, nil, limit, timeoutMS)
	}
	out := models.QueryResult{
		Columns:   res.Columns,
		Rows:      res.Rows,
		RowCount:  len(res.Rows),
		Truncated: res.Truncated,
		MS:        res.MS,
	}
	if err != nil {
		out.Err = err.Error()
	}
	return out
}

// RecordHistory appends one console run (success or failure) to the query
// history. The console calls it once after each Run, with the run's own
// figures (ms, rows, ok = no error). Best-effort: a persistence hiccup is
// dropped so it never masks the result on screen (ClearHistory/ListHistory
// still surface store errors).
func (s *Session) RecordHistory(sqlText string, ms int64, rows int, ok bool) {
	_ = s.st.AppendQueryHistory(models.QueryHistoryRow{
		SQL:  sqlText,
		MS:   ms,
		Rows: rows,
		OK:   ok,
	})
}

// ComponentRead is a user component's `query(sql)`: the
// same validation and read-only connection as Run, but with no row cap,
// no timeout, and no history entry — a component read is not a console
// run, so it never lands in the console's history. Parameters are refused
// exactly as Run refuses them (this path supplies no values either). The
// component gate refuses the stored-value tables (store.ReadUnbounded).
// A statement that reads the zone-event linkages re-links the matches it
// names first, exactly as Run does (store's RefreshZoneLinksForRead): the
// throw log's zone column can never serve a zone a zone-set edit retired.
func (s *Session) ComponentRead(sqlText string) models.QueryResult {
	var (
		res store.ROResult
		err error
	)
	if store.HasParameters(sqlText) {
		err = errStatementParams
	} else if err = store.ValidateComponentReadSQL(sqlText); err != nil {
		// Validation before the refresh, exactly as Run does: a statement
		// that will be refused re-links nothing.
	} else if err = s.st.RefreshZoneLinksForRead(sqlText); err == nil {
		res, err = s.st.ReadUnbounded(sqlText, nil)
	}
	out := models.QueryResult{
		Columns:  res.Columns,
		Rows:     res.Rows,
		RowCount: len(res.Rows),
		MS:       res.MS,
	}
	if err != nil {
		out.Err = err.Error()
	}
	return out
}

// consoleHiddenTables are the stored-value tables the console does not list
// (sidebar, completions). They stay refused by the console gate; a metric's
// values are read through metric('name').
var consoleHiddenTables = map[string]bool{
	"metric_values":   true,
	"metric_deps":     true,
	"metric_runs":     true,
	"metric_mark_seq": true,
}

// hideConsoleTables drops consoleHiddenTables from a schema listing.
func hideConsoleTables(in []models.SchemaTableRow) []models.SchemaTableRow {
	out := in[:0]
	for _, tb := range in {
		if !consoleHiddenTables[tb.Name] {
			out = append(out, tb)
		}
	}
	return out
}

// Schema returns the schema browser model: every user table from
// sqlite_master with PRAGMA table_info columns (models.SchemaTableRow — the
// store's raw rows), annotated with the notes below (unknown tables/columns
// keep Note "" per contract).
func (s *Session) Schema() ([]models.SchemaTableRow, error) {
	out, err := s.st.Schema()
	if err != nil {
		return nil, err
	}
	out = hideConsoleTables(out)
	for i := range out {
		out[i].Note = tableNotes[out[i].Name]
		for j := range out[i].Columns {
			out[i].Columns[j].Note = columnNote(out[i].Name, out[i].Columns[j].Name)
		}
	}
	return out, nil
}
