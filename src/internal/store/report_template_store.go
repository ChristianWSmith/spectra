package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the Reports Builder's persistence surface: CRUD over the
// `report_templates` table created by the baseline schema (schema.sql —
// document-shaped like saved_queries, one row per authored template).
// The write handle owns all of it — the read-only console session never
// reaches these methods.
//
// The table holds ONE origin's rows (every insert writes origin 'user'),
// so there is no origin gate to re-check here (metrics' updateMetric gate
// exists because the metrics table holds all three origins) and no
// version/migration machinery (AGENTS "Version nothing until the first
// release"): this is THE current layout, applied by the one baseline.

// reportTemplateCols is the report_templates column list in scan order:
// every column except id (the PRIMARY KEY the readers address rows by),
// pinned to the DDL by TestColumnListConstsMatchSchema.
const reportTemplateCols = `title, scope, body, origin, created_at, updated_at`

// ReportTemplateRow is one stored user report template. The SERVICE maps
// it to its own ReportTemplate DTO (the frontend contract) — the store
// row carries no JSON tags because it never leaves the service layer.
type ReportTemplateRow struct {
	ID        string
	Title     string
	Scope     string
	Body      string
	Origin    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// scanReportTemplate reads one report_templates row (both timestamps are
// NOT NULL, so they scan straight into time.Time).
func scanReportTemplate(row interface{ Scan(...any) error }) (ReportTemplateRow, error) {
	var r ReportTemplateRow
	if err := row.Scan(
		&r.ID, &r.Title, &r.Scope, &r.Body, &r.Origin,
		&r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return ReportTemplateRow{}, err
	}
	return r, nil
}

// ListReportTemplates returns every stored template, title ASC. The
// service composes this list BETWEEN the builtins and the enabled-plugin
// templates — the metrics origin rank (builtin → user → plugin,
// store.metricOrder) so every template list in the app shares one order.
func (s *Store) ListReportTemplates() ([]ReportTemplateRow, error) {
	rows, err := s.query(
		`SELECT id, ` + reportTemplateCols + ` FROM report_templates ORDER BY title ASC, id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	defer rows.Close()
	out := []ReportTemplateRow{}
	for rows.Next() {
		r, err := scanReportTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the report templates: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	return out, nil
}

// reportTemplateScopes is the scope vocabulary schema.sql's CHECK
// declares (`scope TEXT NOT NULL CHECK (scope IN ('match','profile','map'))`).
// The store mirrors that fixed domain in Go so a bad value is refused
// BEFORE the enqueue — a CHECK violation inside a Durable apply would
// halt the writer (plan 4.2) — while the CHECK stays in the schema as
// the backstop for a hand-written row.
var reportTemplateScopes = []string{"match", "profile", "map"}

// checkReportScope refuses a scope outside the manifest's vocabulary and
// names the value. It depends only on the row being written, so the
// pre-enqueue check and the copy the apply runs always agree.
func checkReportScope(scope string) error {
	for _, s := range reportTemplateScopes {
		if scope == s {
			return nil
		}
	}
	return fmt.Errorf("a report template is for a match, a profile or a map (scope %q)", scope)
}

// reportTemplateTakenError is the duplicate-id refusal, one spelling for
// the pre-enqueue gate and the caller's flag path.
func reportTemplateTakenError(title string) error {
	return fmt.Errorf("a report template named %q already exists", scrub(title))
}

// createReportTemplateGate is every refusal CreateReportTemplate's write
// can raise — a scope outside the vocabulary, an id already in play —
// over an arbitrary read surface. Pre-enqueue on the fence (so it returns
// before any op exists), again as the apply's first statement on its
// transaction (the race backstop).
func createReportTemplateGate(q rowQuerier, t ReportTemplateRow) error {
	if err := checkReportScope(t.Scope); err != nil {
		return err
	}
	var hit int
	err := q.QueryRow(`SELECT 1 FROM report_templates WHERE id = ?`, scrub(t.ID)).Scan(&hit)
	if err == nil {
		return reportTemplateTakenError(t.Title)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("couldn't save the report template: %w", err)
	}
	return nil
}

// updateReportTemplateGate is every refusal UpdateReportTemplate's write
// can raise — a scope outside the vocabulary, an unknown id — over an
// arbitrary read surface (see createReportTemplateGate).
func updateReportTemplateGate(q rowQuerier, t ReportTemplateRow) error {
	if err := checkReportScope(t.Scope); err != nil {
		return err
	}
	var hit int
	err := q.QueryRow(`SELECT 1 FROM report_templates WHERE id = ?`, scrub(t.ID)).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("couldn't update the report template: %w", err)
	}
	return nil
}

// reportTemplateByID reads one report template back through the read
// fence. It is the caller's read-your-writes after a no-wait create or
// update: the fence waits for this op (and every earlier one on
// report_templates) before the SELECT runs, so the row it returns is the
// one the apply wrote. op words a failure of that read.
func (s *Store) reportTemplateByID(id, op string) (ReportTemplateRow, error) {
	r, err := scanReportTemplate(s.queryRow(
		`SELECT id, `+reportTemplateCols+` FROM report_templates WHERE id = ?`, scrub(id)))
	if err != nil {
		return ReportTemplateRow{}, fmt.Errorf("%s: %w", op, err)
	}
	return r, nil
}

// createReportTemplatePayload is CreateReportTemplate's op payload: the
// row to insert. The duplicate-id refusal and the stored row belong to
// the admission and the fenced read-back now — a no-wait op's payload
// carries no out-flag, because nothing may read one after the caller has
// its acknowledgement.
type createReportTemplatePayload struct {
	T ReportTemplateRow
}

// applyCreateReportTemplate inserts one user template through the op's
// own transaction (the INSERT normalized the timestamps itself). The
// gate runs first — the race backstop for a check the caller already
// passed — and a colliding id that got past it commits nothing rather
// than failing the op: unreachable (the admission held the
// report_templates lock while it checked), and a Durable apply failure
// halts the whole writer (plan 4.2) while a no-wait caller could no
// longer be told about it.
func applyCreateReportTemplate(tx *sql.Tx, p *createReportTemplatePayload) error {
	t := p.T
	if err := createReportTemplateGate(tx, t); err != nil {
		return err
	}
	now := time.Now()
	if t.Origin == "" {
		t.Origin = "user"
	}
	if _, err := tx.Exec(
		`INSERT INTO report_templates (id, title, scope, body, origin, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
		scrub(t.ID), scrub(t.Title), t.Scope, scrub(t.Body), t.Origin, now, now,
	); err != nil {
		if isUniqueErr(err) {
			return nil
		}
		return fmt.Errorf("couldn't save the report template: %w", err)
	}
	return nil
}

// CreateReportTemplate inserts ONE new user template with the id the
// CALLER minted — SaveReportTemplate slugifies the title and de-dupes it
// against every id already in play (the service owns the id contract,
// the store owns persistence). A duplicate id is a defensive failure
// there, reported as the friendly uniqueness error rather than the
// driver's constraint text. origin is written explicitly as 'user' and
// both timestamps are taken from now.
//
// CLASS (step 2.8): Durable (plan 2.2 — an authored template is not
// re-derivable, so a pending one is journaled and flushed, never
// discarded at shutdown). Every refusal runs in createReportTemplateGate
// INSIDE the admission (plan 4.5 item 1), so the check and the enqueue
// are one critical section; the apply runs the same gate as the race
// backstop. It is a no-wait tenant (admit.go's noWaitKinds): the
// caller returns at the acknowledgement, so that gate is its whole
// answer, and the stored row comes back from the fenced read below
// (read-your-writes).
func (s *Store) CreateReportTemplate(t ReportTemplateRow) (ReportTemplateRow, error) {
	p := &createReportTemplatePayload{T: t}
	if err := s.admit(admitLocks([]string{"report_templates"}, reportTemplateReads...), func() (writeback.Op, error) {
		if err := createReportTemplateGate(fencedQuerier{s}, t); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("create-report-template", "couldn't save the report template", "",
			[]string{"report_templates"}, p, applyCreateReportTemplate), nil
	}); err != nil {
		return ReportTemplateRow{}, err
	}
	return s.reportTemplateByID(t.ID, "couldn't save the report template")
}

// updateReportTemplatePayload is UpdateReportTemplate's op payload: the
// row to rewrite. Its not-found answer is the admission's
// (updateReportTemplateGate), so no out-flag travels with it.
type updateReportTemplatePayload struct {
	T ReportTemplateRow
}

// applyUpdateReportTemplate rewrites one stored template through the
// op's own transaction. The gate runs first: its not-found answer —
// unreachable, the admission proved the id on the fence under the
// report_templates lock — commits an empty transaction rather than
// failing a Durable op (which would halt the writer, plan 4.2, and could
// no longer be reported to a no-wait caller); any other gate error is
// the same argument refusal the admission already made, so it stays an
// op failure for the writer's own fail-stop, never a caller-visible
// answer.
func applyUpdateReportTemplate(tx *sql.Tx, p *updateReportTemplatePayload) error {
	t := p.T
	if err := updateReportTemplateGate(tx, t); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if _, err := tx.Exec(
		`UPDATE report_templates SET title = ?, scope = ?, body = ?, updated_at = ?
			WHERE id = ?`,
		scrub(t.Title), t.Scope, scrub(t.Body), time.Now(), scrub(t.ID),
	); err != nil {
		return fmt.Errorf("couldn't update the report template: %w", err)
	}
	return nil
}

// UpdateReportTemplate rewrites one stored template in place. The id is
// FIXED: renaming a template never re-mints it, so anything already
// pointing at the document keeps resolving (store.UpdateQuery precedent —
// a typo fix must not change the row's identity). Unknown ids yield
// ErrNotFound; a title rename does not collide with anything (uniqueness
// lives on id).
//
// CLASS (step 2.8): Durable for the reason CreateReportTemplate gives,
// with updateReportTemplateGate inside the admission and again inside
// the apply as the race backstop. It is a no-wait tenant
// (admit.go's noWaitKinds): the gate's ErrNotFound is the caller's
// whole answer, and the stored row comes back from the fenced read below
// (read-your-writes).
func (s *Store) UpdateReportTemplate(t ReportTemplateRow) (ReportTemplateRow, error) {
	p := &updateReportTemplatePayload{T: t}
	if err := s.admit(admitLocks([]string{"report_templates"}, reportTemplateReads...), func() (writeback.Op, error) {
		if err := updateReportTemplateGate(fencedQuerier{s}, t); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("update-report-template", "couldn't update the report template", "",
			[]string{"report_templates"}, p, applyUpdateReportTemplate), nil
	}); err != nil {
		return ReportTemplateRow{}, err
	}
	return s.reportTemplateByID(t.ID, "couldn't update the report template")
}

// reportTemplateExists is DeleteReportTemplate's row-exists refusal:
// ErrNotFound for an id no template holds — the answer the apply's
// zero-row DELETE used to give after the commit, now proved on the fence
// inside the admission (see queryHistoryEntryExists). op words a
// database failure of the check itself.
func reportTemplateExists(q rowQuerier, id, op string) error {
	var hit int
	err := q.QueryRow(`SELECT 1 FROM report_templates WHERE id = ?`, scrub(id)).Scan(&hit)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}

// deleteReportTemplatePayload is DeleteReportTemplate's op payload: the
// id to remove. Its not-found answer is the admission's, so no out-flag
// travels with it.
type deleteReportTemplatePayload struct {
	ID string
}

// applyDeleteReportTemplate removes one stored template through the op's
// own transaction. Its id's existence is the admission's refusal, so a
// zero-row DELETE is unreachable; it commits empty rather than fail a
// Durable op (which halts the writer, plan 4.2).
func applyDeleteReportTemplate(tx *sql.Tx, p *deleteReportTemplatePayload) error {
	if _, err := tx.Exec(`DELETE FROM report_templates WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("couldn't delete the report template: %w", err)
	}
	return nil
}

// DeleteReportTemplate removes one stored template (unknown id →
// ErrNotFound, the DeleteQuery precedent). Only user rows live here, so
// there is no builtin/plugin guard to mirror from DeleteMetric — the
// service never routes a builtin or plugin id through this path (they
// have no row to delete).
//
// The unknown-id refusal runs inside the admission (plan 4.5 item 1):
// the fence has drained every earlier op on report_templates and the
// lock keeps later ones out until this op is enqueued, so the row cannot
// disappear between the check and the apply. That is what lets the
// caller's ErrNotFound come from here — the op is a no-wait tenant
// (admit.go's noWaitKinds) and never reads the apply's result.
func (s *Store) DeleteReportTemplate(id string) error {
	p := &deleteReportTemplatePayload{ID: scrub(id)}
	return s.admit(admitLocks([]string{"report_templates"}, reportTemplateReads...), func() (writeback.Op, error) {
		if err := reportTemplateExists(fencedQuerier{s}, id, "couldn't delete the report template"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("delete-report-template", "couldn't delete the report template", "",
			[]string{"report_templates"}, p, applyDeleteReportTemplate), nil
	})
}
