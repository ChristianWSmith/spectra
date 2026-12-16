package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Storage for the in-place edits of builtins (owner rulings 43 and 44;
// `builtin_overrides` in the baseline schema.sql). A row is one builtin's
// key and the text that replaces its shipped text wherever it is used:
// a component's source, a report template's body, or a metric's expr (with
// the shipped expr kept in `shipped`, since the metric row itself is
// overwritten by the edit). The writers never validate the text (the save
// gates run first, as for user rows); they refuse an empty key or source only.

// builtinOverrideCols is the builtin_overrides column list in scan order,
// pinned to the DDL by TestColumnListConstsMatchSchema.
const builtinOverrideCols = `id, source, shipped, created_at, updated_at`

// Key prefixes for the override kinds. A component key is the builtin id
// itself (the `builtin-` namespace, see componentservice.go).
const (
	ReportOverridePrefix = "report:"
	MetricOverridePrefix = "metric:"
)

// BuiltinOverrideRow is one stored override.
type BuiltinOverrideRow struct {
	ID        string
	Source    string
	Shipped   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// builtinOverrideExec is the statement surface the override writers need,
// so a metric save can write its override inside its own transaction.
type builtinOverrideExec interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func scanBuiltinOverride(row interface{ Scan(...any) error }) (BuiltinOverrideRow, error) {
	var r BuiltinOverrideRow
	err := row.Scan(&r.ID, &r.Source, &r.Shipped, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

// ListBuiltinOverrides returns every override, id ASC.
func (s *Store) ListBuiltinOverrides() ([]BuiltinOverrideRow, error) {
	rows, err := s.query(`SELECT ` + builtinOverrideCols + ` FROM builtin_overrides ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the edited builtins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []BuiltinOverrideRow{}
	for rows.Next() {
		r, err := scanBuiltinOverride(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the edited builtins: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the edited builtins: %w", err)
	}
	return out, nil
}

// GetBuiltinOverride returns one builtin's override (ErrNotFound when the
// builtin has none, i.e. it renders its shipped text).
func (s *Store) GetBuiltinOverride(id string) (BuiltinOverrideRow, error) {
	r, err := scanBuiltinOverride(s.queryRow(
		`SELECT `+builtinOverrideCols+` FROM builtin_overrides WHERE id = ?`, scrub(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return BuiltinOverrideRow{}, ErrNotFound
	}
	if err != nil {
		return BuiltinOverrideRow{}, fmt.Errorf("couldn't load the edited builtin: %w", err)
	}
	return r, nil
}

// saveBuiltinOverridePayload is SaveBuiltinOverride's op payload.
type saveBuiltinOverridePayload struct {
	ID     string
	Source string
}

// applySaveBuiltinOverride writes the override through the op's own
// transaction (writeBuiltinOverride is the shared upsert a metric save
// also runs inside its transaction).
func applySaveBuiltinOverride(tx *sql.Tx, p *saveBuiltinOverridePayload) error {
	return writeBuiltinOverride(tx, p.ID, p.Source, "")
}

// SaveBuiltinOverride writes (or replaces) the override of one builtin key
// whose shipped text lives in the app (components, reports).
//
// The empty-argument refusals run BEFORE the enqueue: they are facts of the
// arguments, not of the database, so nothing expected can fail inside the
// apply — which is what makes this op Durable (plan 2.2), since a Durable
// apply that fails its retry halts the whole writer (plan 4.2).
func (s *Store) SaveBuiltinOverride(id, source string) (BuiltinOverrideRow, error) {
	id, source = scrub(id), scrub(source)
	if id == "" {
		return BuiltinOverrideRow{}, fmt.Errorf("an edited builtin needs an id")
	}
	if source == "" {
		return BuiltinOverrideRow{}, fmt.Errorf("an edited builtin needs source")
	}
	p := &saveBuiltinOverridePayload{ID: id, Source: source}
	if err := admitOp(s, "save-builtin-override", "couldn't save the edited builtin", "",
		[]string{"builtin_overrides"}, p, applySaveBuiltinOverride); err != nil {
		return BuiltinOverrideRow{}, err
	}
	// Read back through the fence, which waits for this op before it
	// reads (read-your-writes) — the call itself returned at the
	// acknowledgement, since this is a no-wait tenant (admit.go's
	// noWaitKinds). The row is the contract the list and the renderer
	// resolve against.
	return s.GetBuiltinOverride(id)
}

// writeBuiltinOverride is the one upsert every override write goes through.
// shipped is written only when given: an existing row keeps the shipped
// text it was created with, so an edit never loses the default it restores to.
func writeBuiltinOverride(q builtinOverrideExec, id, source, shipped string) error {
	id, source, shipped = scrub(id), scrub(source), scrub(shipped)
	if id == "" {
		return fmt.Errorf("an edited builtin needs an id")
	}
	if source == "" {
		return fmt.Errorf("an edited builtin needs source")
	}
	now := time.Now()
	if _, err := q.Exec(
		`INSERT INTO builtin_overrides (`+builtinOverrideCols+`) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET source = excluded.source,
		   shipped = CASE WHEN excluded.shipped = '' THEN builtin_overrides.shipped ELSE excluded.shipped END,
		   updated_at = excluded.updated_at`,
		id, source, shipped, now, now,
	); err != nil {
		return fmt.Errorf("couldn't save the edited builtin: %w", err)
	}
	return nil
}

// deleteBuiltinOverridePayload is DeleteBuiltinOverride's op payload.
type deleteBuiltinOverridePayload struct {
	ID string
}

// applyDeleteBuiltinOverride removes the override through the op's own
// transaction. Deleting a key with no override is not an error: the builtin
// already renders its shipped text.
func applyDeleteBuiltinOverride(tx *sql.Tx, p *deleteBuiltinOverridePayload) error {
	if _, err := tx.Exec(`DELETE FROM builtin_overrides WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("couldn't restore the builtin: %w", err)
	}
	return nil
}

// DeleteBuiltinOverride removes one builtin's override (restore to default).
// A no-wait tenant (admit.go's noWaitKinds): the empty-id refusal runs
// before the enqueue and the apply can only fail on I/O, so the call
// returns at the acknowledgement; a later read of builtin_overrides
// fences on the op.
func (s *Store) DeleteBuiltinOverride(id string) error {
	id = scrub(id)
	if id == "" {
		return fmt.Errorf("an edited builtin needs an id")
	}
	p := &deleteBuiltinOverridePayload{ID: id}
	// Durable (plan 2.2): the apply only ever fails on I/O — the empty-id
	// refusal above is a fact of the argument, checked before the enqueue.
	return admitOp(s, "delete-builtin-override", "couldn't restore the builtin", "",
		[]string{"builtin_overrides"}, p, applyDeleteBuiltinOverride)
}
