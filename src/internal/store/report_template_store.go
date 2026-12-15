package store

import (
	"database/sql"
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

// createReportTemplatePayload is CreateReportTemplate's op payload: the
// row to insert, whether the id collided (the caller's friendly refusal),
// and the stored row the apply read back through its own transaction.
type createReportTemplatePayload struct {
	t   ReportTemplateRow
	dup bool
	out ReportTemplateRow
}

// applyCreateReportTemplate inserts one user template and reads the stored
// row back through the op's own transaction (the INSERT normalized the
// timestamps itself, and the stored row is the contract the list and the
// renderer resolve against). A colliding id reports dup instead of failing
// the op: the caller's refusal, not an I/O failure.
func applyCreateReportTemplate(tx *sql.Tx, p *createReportTemplatePayload) error {
	t := p.t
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
// The duplicate-id refusal arrives as the payload's dup flag; but the
// table's own CHECK on scope is reachable too (a hand-written row outside
// the manifest's vocabulary — report_template_store_test.go drives it),
// and a constraint failure inside a Durable apply HALTS the whole writer
// (plan 4.2), turning a rejected row into a dead store. So this op is
// Derived, for the reason extraction_batch.go's ApplyExtraction gives: the
// transaction carries deliberately reachable refusals, and the caller
// still gets the apply's own error. Reclassify to Durable when Phase
// 3.9's admission moves the row checks out of the apply.
func (s *Store) CreateReportTemplate(t ReportTemplateRow) (ReportTemplateRow, error) {
	p := &createReportTemplatePayload{t: t}
	if err := s.runOp(writeback.Derived("couldn't save the report template", "",
		[]string{"report_templates"}, p, applyCreateReportTemplate)); err != nil {
		return ReportTemplateRow{}, err
	}
	if p.dup {
		return ReportTemplateRow{}, fmt.Errorf("a report template named %q already exists", scrub(t.Title))
	}
	return p.out, nil
}

// updateReportTemplatePayload is UpdateReportTemplate's op payload: the
// row to rewrite, whether the id was unknown (the caller's ErrNotFound),
// and the stored row the apply read back through its own transaction.
type updateReportTemplatePayload struct {
	t        ReportTemplateRow
	notFound bool
	out      ReportTemplateRow
}

// applyUpdateReportTemplate rewrites one stored template through the op's
// own transaction and reads it back; an unknown id writes nothing and
// reports notFound (the caller's ErrNotFound) — an expected answer is not
// an apply failure.
func applyUpdateReportTemplate(tx *sql.Tx, p *updateReportTemplatePayload) error {
	t := p.t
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
// CLASS (step 2.8): Derived for the same reason as CreateReportTemplate —
// the table's CHECK on scope can reject the rewritten row, and a
// constraint failure inside a Durable apply halts the whole writer (plan
// 4.2).
func (s *Store) UpdateReportTemplate(t ReportTemplateRow) (ReportTemplateRow, error) {
	p := &updateReportTemplatePayload{t: t}
	if err := s.runOp(writeback.Derived("couldn't update the report template", "",
		[]string{"report_templates"}, p, applyUpdateReportTemplate)); err != nil {
		return ReportTemplateRow{}, err
	}
	if p.notFound {
		return ReportTemplateRow{}, ErrNotFound
	}
	return p.out, nil
}

// deleteReportTemplatePayload is DeleteReportTemplate's op payload.
type deleteReportTemplatePayload struct {
	id       string
	notFound bool
}

// applyDeleteReportTemplate removes one stored template through the op's
// own transaction; an unknown id writes nothing and reports notFound (the
// caller's ErrNotFound).
func applyDeleteReportTemplate(tx *sql.Tx, p *deleteReportTemplatePayload) error {
	res, err := tx.Exec(`DELETE FROM report_templates WHERE id = ?`, p.id)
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
	p := &deleteReportTemplatePayload{id: scrub(id)}
	if err := s.runOp(writeback.Durable("delete-report-template", "couldn't delete the report template", "",
		[]string{"report_templates"}, p, applyDeleteReportTemplate)); err != nil {
		return err
	}
	if p.notFound {
		return ErrNotFound
	}
	return nil
}
