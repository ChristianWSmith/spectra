package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// QueryService is M5 §2.2: the read-only SQL console (PRD §5.17 power-user
// escape hatch). Runs open a SEPARATE read-only connection (file:…?mode=ro
// + query_only) and are UNBOUNDED — no row cap, no timeout — the write
// connection is never reachable from the console. One run is in flight at
// a time (the shared read-only handle takes one statement) and it is
// CANCELLABLE: Run registers the run's context here and CancelQuery
// interrupts it, so a runaway statement frees the handle instead of
// holding it until the app restarts. History + saved queries
// persist in `query_history` / `saved_queries`.
//
// Every row type here is a models type (the shared contract package): the
// SQL engine (internal/query) and the store produce them directly and this
// service only validates input — no re-typing.

// errRunInFlight is the refusal a second console run gets while one is
// already in flight: the console runs ONE statement at a time on the
// shared read-only handle, so the answer is to cancel the running one or
// wait for it. User-facing copy in the console's own domain (it rides
// QueryResult.Err, like any failed run); tier 1 (≤70).
var errRunInFlight = errors.New("another query is already running — cancel it or wait for it to finish")

// QueryService — see doc comment above.
type QueryService struct {
	st  *store.Store
	app *application.App

	// runMu guards runCancel — the cancel func of the ONE console run in
	// flight (a single slot: one active run at a time, enforced by Run
	// below). This is the metric run registry's shape (metriccompute.go
	// startRun) in its single-run form: the service never threads a
	// context through its method signatures — Run builds the context,
	// registers it here for the duration of the statement, and
	// CancelQuery reaches it from the binding.
	runMu     sync.Mutex
	runCancel context.CancelFunc
}

// Run executes one statement read-only (multi-statement input rejected),
// with no row cap and no timeout (the console's unbounded path —
// store.RunConsole). It claims the run slot first: while another
// statement is in flight, Run answers errRunInFlight as an error RESULT
// and never reaches the handle, so a second run can neither queue behind
// the first nor overwrite its cancel. The claim is released when the run
// settles (endRun), which also cancels the context it registered. Run
// writes no history: the console calls RecordHistory after each run.
//
// Failures — single-statement/write-verb rejection, SQL errors and a
// cancel — are reported in QueryResult.Err (so the grid can show them);
// the Go error stays reserved for harness failures and is nil in practice.
func (s *QueryService) Run(sql string) (models.QueryResult, error) {
	ctx, cancel := context.WithCancel(context.Background())
	if !s.beginRun(cancel) {
		cancel()
		return models.QueryResult{Err: errRunInFlight.Error()}, nil
	}
	defer s.endRun()
	return query.New(s.st).Run(ctx, sql), nil
}

// beginRun claims the run slot for cancel and reports whether it could:
// false means another console run owns the slot right now.
func (s *QueryService) beginRun(cancel context.CancelFunc) bool {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if s.runCancel != nil {
		return false
	}
	s.runCancel = cancel
	return true
}

// endRun releases the slot Run claimed and cancels the context it
// registered — a settled run's context is finished either way, and
// releasing is what lets the next run claim the slot (only this run can
// hold it: beginRun refuses while it is held).
func (s *QueryService) endRun() {
	s.runMu.Lock()
	cancel := s.runCancel
	s.runCancel = nil
	s.runMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// CancelQuery is the console's escape hatch: it cancels the run in
// flight, which interrupts its statement server-side (store's runRO —
// the driver's progress handler + sqlite3_interrupt) and lands the per-row
// check for a statement already iterating, so the shared read-only handle
// frees promptly. Run then returns the canceled failure in
// QueryResult.Err — the grid shows it like any failed run, worded as a
// cancel and never as a timeout. With no run in flight it is a NO-OP
// (the console shows Cancel only while a run runs; a cancel that lands
// after the run settled cancels nothing).
func (s *QueryService) CancelQuery() {
	s.runMu.Lock()
	cancel := s.runCancel
	s.runMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RecordHistory appends one console run to the query history. The frontend
// calls it once after each Run: ms = QueryResult.MS, rows = QueryResult.RowCount,
// ok = QueryResult.Err == "". Best-effort (a write failure is dropped, as
// Run's history write always was).
func (s *QueryService) RecordHistory(sql string, ms int64, rows int, ok bool) {
	query.New(s.st).RecordHistory(sql, ms, rows, ok)
}

// ComponentQuery is the user-component read (`query(sql)` in the
// component read API): one read-only statement on the console's
// read-only connection, unbounded like Run, with no history entry.
// It runs OUTSIDE the run registry — CancelQuery interrupts a console
// run only. Failures ride QueryResult.Err like Run's.
// DATA-BOUNDARY-EXCEPTION-7 — A component may read RECORDS live through query(); a view never runs SQL for a STATISTIC; declared in PRODUCT.md carve-out 2 (component record reads).
func (s *QueryService) ComponentQuery(sql string) (models.QueryResult, error) {
	return query.New(s.st).ComponentRead(sql), nil
}

// MetricReadableTables lists the tables a metric statement may read, for the
// Builder's completions (the same allowlist the save gate enforces).
func (s *QueryService) MetricReadableTables() []string {
	return store.MetricReadableTables()
}

// GetSchema returns tables + columns with notes for the sidebar
// (internal/query attaches the provenance notes).
func (s *QueryService) GetSchema() ([]models.SchemaTableRow, error) {
	return query.New(s.st).Schema()
}

// Saved queries + history.
// ListSavedQueriesPage returns ONE keyset window of the saved-query list
// (the SQL console's "Load more"): the rows strictly after afterName
// ("" = the first window) in name ASC order, narrowed by the search
// needle q ("" = no search; a substring of the name, description or
// SQL), at most limit rows (0 = the store's default window), plus
// HasNext (another window follows). The cursor is the last row's name —
// saved names are unique, so no id tie-break is needed.
func (s *QueryService) ListSavedQueriesPage(afterName, q string, limit int) (*models.SavedQueryPage, error) {
	return s.st.ListSavedQueriesPage(afterName, q, limit)
}

// SaveQuery stores a NEW saved query: name and description are BOTH
// required (the server-side check is the one a client cannot bypass;
// both are trimmed), SQL required as before. Run never sees either — it
// takes raw SQL only. Duplicate names surface the store's friendly
// "already exists" error.
func (s *QueryService) SaveQuery(name, sql, description string) (models.SavedQueryRow, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" {
		return models.SavedQueryRow{}, errors.New("query name is required")
	}
	if description == "" {
		return models.SavedQueryRow{}, errors.New("query description is required")
	}
	if strings.TrimSpace(sql) == "" {
		return models.SavedQueryRow{}, errors.New("SQL is required")
	}
	return s.st.SaveQuery(name, sql, description)
}

// UpdateQuery rewrites the saved query with id (name/description/SQL —
// same required-field validation as SaveQuery, so an update can never
// blank either). Unknown ids report "no saved query with id"; a name
// belonging to a DIFFERENT row reports the store's friendly uniqueness
// error.
func (s *QueryService) UpdateQuery(id int64, name, sql, description string) (models.SavedQueryRow, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" {
		return models.SavedQueryRow{}, errors.New("query name is required")
	}
	if description == "" {
		return models.SavedQueryRow{}, errors.New("query description is required")
	}
	if strings.TrimSpace(sql) == "" {
		return models.SavedQueryRow{}, errors.New("SQL is required")
	}
	row, err := s.st.UpdateQuery(models.SavedQueryRow{
		ID: id, Name: name, Description: description, SQL: sql,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return models.SavedQueryRow{}, fmt.Errorf("no saved query with id %d", id)
		}
		return models.SavedQueryRow{}, err
	}
	return row, nil
}

func (s *QueryService) DeleteQuery(id int64) error {
	if err := s.st.DeleteQuery(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no saved query with id %d", id)
		}
		return err
	}
	return nil
}

func (s *QueryService) ListHistory(limit int) ([]models.QueryHistoryRow, error) {
	if limit <= 0 {
		limit = query.HistoryDefault
	}
	return s.st.ListQueryHistory(limit)
}

// DeleteHistory removes ONE history line by id (the console's per-line
// Remove). Unknown ids report "no query history entry with id" — the
// friendly not-found message, never the raw store.ErrNotFound.
func (s *QueryService) DeleteHistory(id int64) error {
	if err := s.st.DeleteQueryHistory(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no query history entry with id %d", id)
		}
		return err
	}
	return nil
}

func (s *QueryService) ClearHistory() error { return s.st.ClearHistory() }
