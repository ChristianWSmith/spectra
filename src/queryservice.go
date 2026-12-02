package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// QueryService is M5 §2.2: the read-only SQL console (PRD §5.17 power-user
// escape hatch). Runs open a SEPARATE read-only connection (file:…?mode=ro
// + query_only) with a statement timeout and row cap — the write connection
// is never reachable from the console. History + saved queries persist in
// `query_history` / `saved_queries`.
//
// Every row type here is a models type (the shared contract package): the
// SQL engine (internal/query) and the store produce them directly and this
// service only validates input — no re-typing.

// QueryService — see doc comment above.
type QueryService struct {
	st  *store.Store
	app *application.App
}

// Run executes one statement read-only (multi-statement input rejected).
// limit ≤0 uses the default row cap; timeout ≤0 uses the 5 s default.
// Run writes no history: the console calls RecordHistory after each run.
//
// Failures — single-statement/write-verb rejection, SQL errors, and the
// statement timeout — are reported in QueryResult.Err (so the grid can
// show them); the Go error stays reserved for harness failures and is nil
// in practice.
func (s *QueryService) Run(sql string, limit int, timeoutMS int) (models.QueryResult, error) {
	return query.New(s.st).Run(sql, limit, timeoutMS), nil
}

// RecordHistory appends one console run to the query history. The frontend
// calls it once after each Run: ms = QueryResult.MS, rows = QueryResult.RowCount,
// ok = QueryResult.Err == "". Best-effort (a write failure is dropped, as
// Run's history write always was).
func (s *QueryService) RecordHistory(sql string, ms int64, rows int, ok bool) {
	query.New(s.st).RecordHistory(sql, ms, rows, ok)
}

// ComponentQuery is the user-component read (`query(sql)` in the
// component read API): one read-only statement on the console's read-only
// connection, with no row cap, no timeout and no history entry. Failures
// ride QueryResult.Err like Run's.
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
func (s *QueryService) ListSavedQueries() ([]models.SavedQueryRow, error) {
	return s.st.ListSavedQueries()
}

// ListSavedQueriesPage returns ONE keyset window of the saved-query list
// (the SQL console's "Load more"): the rows strictly after afterName
// ("" = the first window) in name ASC order, at most limit rows (0 = the
// store's default window), plus HasNext (another window follows). The
// cursor is the last row's name — saved names are unique, so no id
// tie-break is needed. ListSavedQueries stays unbounded for
// CommandPalette's whole-list fuzzy search (see store.ListSavedQueriesPage).
func (s *QueryService) ListSavedQueriesPage(afterName string, limit int) (*models.SavedQueryPage, error) {
	return s.st.ListSavedQueriesPage(afterName, limit)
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
