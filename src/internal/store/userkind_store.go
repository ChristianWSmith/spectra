package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Storage for the user heatmap and zones kinds (`user_kinds` in schema.sql). A row is
// one user kind keyed by its name. The statements are stored as authored; the
// positions and metric gates run when the kind is saved and again when it is viewed,
// so the writers only refuse an empty name or an empty positive statement.

// userKindCols is the user_kinds column list in scan order, pinned to the DDL by
// TestColumnListConstsMatchSchema.
const userKindCols = `name, kind, polar, positive, negative, positive_label, negative_label, created_at, updated_at`

// UserKindRow is one stored user kind.
type UserKindRow struct {
	Name          string
	Kind          string
	Polar         bool
	Positive      string
	Negative      string
	PositiveLabel string
	NegativeLabel string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func scanUserKind(row interface{ Scan(...any) error }) (UserKindRow, error) {
	var r UserKindRow
	err := row.Scan(&r.Name, &r.Kind, &r.Polar, &r.Positive, &r.Negative,
		&r.PositiveLabel, &r.NegativeLabel, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

// ListUserKinds returns every user kind, name ASC.
func (s *Store) ListUserKinds() ([]UserKindRow, error) {
	rows, err := s.query(`SELECT ` + userKindCols + ` FROM user_kinds ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the user kinds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []UserKindRow{}
	for rows.Next() {
		r, err := scanUserKind(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the user kinds: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the user kinds: %w", err)
	}
	return out, nil
}

// GetUserKind returns one user kind (ErrNotFound when no kind has the name).
func (s *Store) GetUserKind(name string) (UserKindRow, error) {
	r, err := scanUserKind(s.queryRow(
		`SELECT `+userKindCols+` FROM user_kinds WHERE name = ?`, scrub(name)))
	if errors.Is(err, sql.ErrNoRows) {
		return UserKindRow{}, ErrNotFound
	}
	if err != nil {
		return UserKindRow{}, fmt.Errorf("couldn't load the user kind: %w", err)
	}
	return r, nil
}

// saveUserKindPayload is SaveUserKind's op payload.
type saveUserKindPayload struct {
	Row UserKindRow
}

// applySaveUserKind writes the row through the op's own transaction: an insert, or
// an update of the same name that keeps its created_at.
func applySaveUserKind(tx *sql.Tx, p *saveUserKindPayload) error {
	r := p.Row
	now := time.Now()
	if _, err := tx.Exec(
		`INSERT INTO user_kinds (`+userKindCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(name) DO UPDATE SET kind = excluded.kind, polar = excluded.polar,
		   positive = excluded.positive, negative = excluded.negative,
		   positive_label = excluded.positive_label, negative_label = excluded.negative_label,
		   updated_at = excluded.updated_at`,
		scrub(r.Name), scrub(r.Kind), r.Polar, scrub(r.Positive), scrub(r.Negative),
		scrub(r.PositiveLabel), scrub(r.NegativeLabel), now, now,
	); err != nil {
		return fmt.Errorf("couldn't save the user kind: %w", err)
	}
	return nil
}

// SaveUserKind creates a user kind or replaces the one of the same name. The empty
// refusals run before the enqueue (they are facts of the arguments), so the op is Durable.
func (s *Store) SaveUserKind(r UserKindRow) (UserKindRow, error) {
	r.Name = scrub(r.Name)
	if r.Name == "" {
		return UserKindRow{}, fmt.Errorf("a user kind needs a name")
	}
	if scrub(r.Positive) == "" {
		return UserKindRow{}, fmt.Errorf("a user kind needs a SQL statement")
	}
	p := &saveUserKindPayload{Row: r}
	if err := admitOp(s, "save-user-kind", "couldn't save the user kind", "",
		[]string{"user_kinds"}, p, applySaveUserKind); err != nil {
		return UserKindRow{}, err
	}
	return s.GetUserKind(r.Name)
}

// deleteUserKindPayload is DeleteUserKind's op payload.
type deleteUserKindPayload struct {
	Name string
}

// applyDeleteUserKind removes the row through the op's own transaction.
func applyDeleteUserKind(tx *sql.Tx, p *deleteUserKindPayload) error {
	if _, err := tx.Exec(`DELETE FROM user_kinds WHERE name = ?`, p.Name); err != nil {
		return fmt.Errorf("couldn't delete the user kind: %w", err)
	}
	return nil
}

// DeleteUserKind removes one user kind. Deleting a name that is not stored is not an error.
func (s *Store) DeleteUserKind(name string) error {
	name = scrub(name)
	if name == "" {
		return fmt.Errorf("a user kind needs a name")
	}
	p := &deleteUserKindPayload{Name: name}
	return admitOp(s, "delete-user-kind", "couldn't delete the user kind", "",
		[]string{"user_kinds"}, p, applyDeleteUserKind)
}
