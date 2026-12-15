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

// createReportTemplatePayload is CreateReportTemplate's op payload: the
// row to insert, whether the id collided (the caller's friendly
// refusal), and the stored row the apply read back through its own
// transaction.
type createReportTemplatePayload struct {
	T   ReportTemplateRow
	dup bool
	out ReportTemplateRow
}

// applyCreateReportTemplate inserts one user template and reads the stored
// row back through the op's own transaction (the INSERT normalized the
// timestamps itself, and the stored row is the contract the list and the
// renderer resolve against). The gate runs first — the race backstop for
// a check the caller already passed — and a colliding id that gets past
// it reports dup instead of failing the op.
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
			p.dup = true
			return nil
		}
		return fmt.Errorf("couldn't save the report template: %w", err)
	}
	if err := tx.QueryRow(
		`SELECT id, `+reportTemplateCols+` FROM report_templates WHERE id = ?`, scrub(t.ID),
	).Scan(&p.out.ID, &p.out.Title, &p.out.Scope, &p.out.Body, &p.out.Origin, &p.out.CreatedAt, &p.out.UpdatedAt); err != nil {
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
// backstop.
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
	if p.dup {
		return ReportTemplateRow{}, reportTemplateTakenError(t.Title)
	}
	return p.out, nil
}

// updateReportTemplatePayload is UpdateReportTemplate's op payload: the
// row to rewrite, whether the id was unknown (the caller's ErrNotFound),
// and the stored row the apply read back through its own transaction.
type updateReportTemplatePayload struct {
	T        ReportTemplateRow
	notFound bool
	out      ReportTemplateRow
}

// applyUpdateReportTemplate rewrites one stored template through the op's
// own transaction and reads it back. The gate runs first; an id that
// vanished between the caller's check and this write writes nothing and
// reports notFound (the caller's ErrNotFound) — an expected answer is not
// an apply failure.
func applyUpdateReportTemplate(tx *sql.Tx, p *updateReportTemplatePayload) error {
	t := p.T
	if err := updateReportTemplateGate(tx, t); err != nil {
		if errors.Is(err, ErrNotFound) {
			p.notFound = true
			return nil
		}
		return err
	}
	res, err := tx.Exec(
		`UPDATE report_templates SET title = ?, scope = ?, body = ?, updated_at = ?
			WHERE id = ?`,
		scrub(t.Title), t.Scope, scrub(t.Body), time.Now(), scrub(t.ID),
	)
	if err != nil {
		return fmt.Errorf("couldn't update the report template: %w", err)
	}
	if err := markNotFound(res, &p.notFound, "updating the report template"); err != nil {
		return err
	}
	if p.notFound {
		return nil
	}
	if err := tx.QueryRow(
		`SELECT id, `+reportTemplateCols+` FROM report_templates WHERE id = ?`, scrub(t.ID),
	).Scan(&p.out.ID, &p.out.Title, &p.out.Scope, &p.out.Body, &p.out.Origin, &p.out.CreatedAt, &p.out.UpdatedAt); err != nil {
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
// the apply as the race backstop.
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
	if p.notFound {
		return ReportTemplateRow{}, ErrNotFound
	}
	return p.out, nil
}

// deleteReportTemplatePayload is DeleteReportTemplate's op payload.
type deleteReportTemplatePayload struct {
	ID       string
	notFound bool
}

// applyDeleteReportTemplate removes one stored template through the op's
// own transaction; an unknown id writes nothing and reports notFound (the
// caller's ErrNotFound).
func applyDeleteReportTemplate(tx *sql.Tx, p *deleteReportTemplatePayload) error {
	res, err := tx.Exec(`DELETE FROM report_templates WHERE id = ?`, p.ID)
	if err != nil {
		return fmt.Errorf("couldn't delete the report template: %w", err)
	}
	return markNotFound(res, &p.notFound, "deleting the report template")
}

// DeleteReportTemplate removes one stored template (unknown id →
// ErrNotFound, the DeleteQuery precedent). Only user rows live here, so
// there is no builtin/plugin guard to mirror from DeleteMetric — the
// service never routes a builtin or plugin id through this path (they
// have no row to delete).
func (s *Store) DeleteReportTemplate(id string) error {
	p := &deleteReportTemplatePayload{ID: scrub(id)}
	if err := admitOp(s, "delete-report-template", "couldn't delete the report template", "",
		[]string{"report_templates"}, p, applyDeleteReportTemplate); err != nil {
		return err
	}
	if p.notFound {
		return ErrNotFound
	}
	return nil
}
