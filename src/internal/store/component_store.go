package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the Component Builder's persistence surface: the writers
// and readers over `components` (schema.sql; layout_store.go holds the
// column lists and the placement read). Builtin components are code,
// never rows, so every row here is a user component. A component is
// addressed by its name, because placements reference it by name
// (layout_placements.component).
//
// The writers never validate the SOURCE: the Svelte compile check runs in
// the webview (frontend componentruntime/compile.js checkComponentSource)
// before the service is called, because the Go side has no Svelte
// compiler. The store and the service refuse what they can decide:
// an empty name or source, a duplicate name, and a delete or rename of a
// component that a placement still references.

// ComponentRow is one stored user component (every components column but
// id; the service maps it to its own DTO).
type ComponentRow struct {
	Name   string
	Source string
	// Origin is 'user' (yours), 'plugin' (supplied by PluginID) or 'builtin' (shipped).
	Origin    string
	PluginID  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ComponentInUseError refuses a delete or rename of a component that a
// placement references. Placements names every referencing placement so
// the service can name them to the user.
type ComponentInUseError struct {
	Name       string
	Placements []Placement
}

func (e *ComponentInUseError) Error() string {
	return fmt.Sprintf("the component %q is placed on %d surface(s)", e.Name, len(e.Placements))
}

// queryer is the read half shared by *sql.DB and *sql.Tx.
type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func scanComponent(row interface{ Scan(...any) error }) (ComponentRow, error) {
	var r ComponentRow
	if err := row.Scan(&r.Name, &r.Source, &r.Origin, &r.PluginID, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return ComponentRow{}, err
	}
	return r, nil
}

// ListComponents returns every stored user and plugin component, name ASC
// (case-insensitive, then exact, so the order is total). Builtins are not
// listed: the frontend ships them.
func (s *Store) ListComponents() ([]ComponentRow, error) {
	rows, err := s.query(`SELECT ` + componentCols + ` FROM components WHERE origin IN ('user', 'plugin') ORDER BY name COLLATE NOCASE ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load your components: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ComponentRow{}
	for rows.Next() {
		r, err := scanComponent(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load your components: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load your components: %w", err)
	}
	return out, nil
}

// GetComponent reads one component by name (ErrNotFound when absent).
func (s *Store) GetComponent(name string) (ComponentRow, error) {
	r, err := scanComponent(s.queryRow(`SELECT `+componentCols+` FROM components WHERE name = ? AND origin IN ('user', 'plugin')`, scrub(name)))
	if errors.Is(err, sql.ErrNoRows) {
		return ComponentRow{}, ErrNotFound
	}
	if err != nil {
		return ComponentRow{}, fmt.Errorf("couldn't load the component: %w", err)
	}
	return r, nil
}

func placementsReferencing(q queryer, name string) ([]Placement, error) {
	rows, err := q.Query(
		`SELECT `+layoutPlacementCols+` FROM layout_placements WHERE component = ? ORDER BY surface ASC, position ASC`,
		scrub(name),
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't read where the component is placed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Placement
	for rows.Next() {
		var p Placement
		var hidden int
		if err := rows.Scan(&p.Surface, &p.Position, &p.Component, &p.Props, &hidden); err != nil {
			return nil, fmt.Errorf("couldn't read where the component is placed: %w", err)
		}
		p.Hidden = hidden != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// saveComponentGate is every refusal SaveComponent's transaction can
// raise — the builtin-name refusals, a rename of a placed or referenced
// component, and a name another row already holds — over an arbitrary
// read surface. It runs PRE-ENQUEUE on the fence (so a refusal returns
// before any op exists and can never halt the writer) and again as the
// apply's first statement on its transaction (the race backstop): the
// same function, so the same byte-identical error text either way. The
// order mirrors the synchronous transaction's, so when several refusals
// apply the caller sees the same one it saw before.
func saveComponentGate(q rowQuerier, original, name string) error {
	if original != "" {
		if builtin, err := isBuiltinNamed(q, original); err != nil {
			return err
		} else if builtin {
			return fmt.Errorf("the built-in component %q can't be renamed or changed here", original)
		}
	}
	if name != original {
		if builtin, err := isBuiltinNamed(q, name); err != nil {
			return err
		} else if builtin {
			return fmt.Errorf("%q is the name of a built-in component", name)
		}
	}
	// A rename, of a component the old name still owns: the placement and
	// reference refusals come before the uniqueness the UPDATE enforces.
	if original != "" && name != original {
		placed, err := placementsReferencing(q, original)
		if err != nil {
			return err
		}
		if len(placed) > 0 {
			return &ComponentInUseError{Name: original, Placements: placed}
		}
		if err := refuseIfReferenced(q, "component", original, original); err != nil {
			return err
		}
	}
	// The name must be free of every row but this component's own (for a
	// create, original is "" and no name is its own).
	var hit int
	err := q.QueryRow(`SELECT 1 FROM components WHERE name = ? AND name <> ?`, name, original).Scan(&hit)
	if err == nil {
		return fmt.Errorf("a component named %q already exists", name)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("couldn't save the component: %w", err)
	}
	return nil
}

// saveComponentPayload is SaveComponent's op payload: the arguments the
// write applies (owner, new name, source and the parsed references) and
// the id the allocator reserved for a create. Every refusal it could
// once have reported from inside the apply (a name taken, a row gone) is
// the admission's now, so the payload carries no out-flag — a no-wait
// caller reads nothing the writer is still filling in.
type saveComponentPayload struct {
	Original string
	Name     string
	Source   string
	Refs     ComponentRefs
	// NewID is the row id the allocator reserved for a create (plan 4.5
	// item 2); original == "" is what makes this save a create.
	NewID int64
}

// applySaveComponent performs SaveComponent's write through the op's own
// transaction: the gate (the race backstop), the insert or rename and
// the reference rewrite. It reads only through tx.
func applySaveComponent(tx *sql.Tx, p *saveComponentPayload) error {
	original, name, source, refs := p.Original, p.Name, p.Source, p.Refs
	if err := saveComponentGate(tx, original, name); err != nil {
		return err
	}
	now := time.Now()
	if original == "" {
		if _, err := tx.Exec(
			`INSERT INTO components (id, name, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			idArg(p.NewID), name, source, now, now,
		); err != nil {
			if isUniqueErr(err) {
				// Unreachable: the admission held the components lock
				// while it checked the name (SaveComponent). Commit
				// nothing rather than fail a Durable op — a failure here
				// would halt the writer and could no longer be reported
				// to a caller that already has its acknowledgement.
				return nil
			}
			return fmt.Errorf("couldn't save the component: %w", err)
		}
	} else {
		res, err := tx.Exec(`UPDATE components SET name = ?, source = ?, updated_at = ? WHERE name = ? AND origin = 'user'`, name, source, now, original)
		if err != nil {
			if isUniqueErr(err) {
				return nil // same unreachable backstop as the insert
			}
			return fmt.Errorf("couldn't save the component: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("couldn't save the component: %w", err)
		} else if n == 0 {
			// The row the UPDATE rewrites is gone — unreachable too: the
			// admission proved it exists under the components lock
			// (componentExists). Nothing was written, so the op commits
			// an empty transaction instead of failing the writer.
			return nil
		}
	}
	return replaceComponentRefs(tx, original, name, refs)
}

// componentExists is the row-exists refusal shared by SaveComponent's
// edit path and DeleteComponent: ErrNotFound when no USER component
// holds the name. It reads exactly the predicate the writer's UPDATE /
// DELETE match (`name = ? AND origin = 'user'`), so the validate step's
// answer cannot differ from the zero-row outcome the apply used to
// report after the commit — which is what lets the caller see it now
// that the op no longer waits (admit.go's noWaitKinds). op words a
// database failure of the check itself.
func componentExists(q rowQuerier, name, op string) error {
	var hit int
	err := q.QueryRow(`SELECT 1 FROM components WHERE name = ? AND origin = 'user'`, scrub(name)).Scan(&hit)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}

// saveComponentWrites is SaveComponent's table set: the component row it
// inserts or renames and the references it rewrites beside it. The
// placement reads it makes (placementsReferencing) are reads, not writes.
var saveComponentWrites = []string{"components", "component_refs"}

// SaveComponent writes one user component. An empty `original` creates a
// row named `name`; otherwise the row named `original` is replaced with
// `name` + `source`. A rename (name != original) is refused with
// *ComponentInUseError while a placement references the old name, because
// a placement addresses its component by name and would be left
// dangling. The check and the enqueue share one admission.
//
// CLASS (step 2.8): Durable (plan 2.2 — a user's saved component is not
// re-derivable, so a pending one is journaled and flushed, never
// discarded at shutdown). Every user-facing refusal runs in
// saveComponentGate — and, for an edit, the row-exists refusal — INSIDE
// the admission (plan 4.5 item 1), so the check and the enqueue are one
// critical section and a refusal returns with no op in the queue and
// nothing to halt; the apply runs the same gate on its transaction as
// the race backstop. It is a no-wait tenant (admit.go's noWaitKinds):
// the caller returns at the acknowledgement, so those validate-step
// refusals are its ONLY answers, and the stored row comes back from the
// fenced read below (read-your-writes).
func (s *Store) SaveComponent(original, name, source string, refs ComponentRefs) (ComponentRow, error) {
	name, source, original = scrub(name), scrub(source), scrub(original)
	if strings.TrimSpace(name) == "" {
		return ComponentRow{}, fmt.Errorf("a component needs a name")
	}
	if strings.TrimSpace(source) == "" {
		return ComponentRow{}, fmt.Errorf("a component needs source")
	}
	p := &saveComponentPayload{Original: original, Name: name, Source: source, Refs: refs}
	if original == "" {
		p.NewID = s.ids.next(fencedReads{s}, "components")
	}
	if err := s.admit(admitLocks(saveComponentWrites, componentSaveReads...), func() (writeback.Op, error) {
		// The gate moves INSIDE the admission (plan 4.5 item 1): its
		// read and the enqueue are now one critical section, so a name
		// can no longer be taken between them. The apply re-runs the
		// same gate on its transaction as the race backstop.
		if err := saveComponentGate(fencedQuerier{s}, original, name); err != nil {
			return writeback.Op{}, err
		}
		if original != "" {
			// An edit rewrites a row the old name owns; the apply's
			// zero-row UPDATE used to answer ErrNotFound after the
			// commit, so the same refusal is proved here first — under
			// the components lock, where no later op on the table can
			// take the row away before this one applies.
			if err := componentExists(fencedQuerier{s}, original, "couldn't save the component"); err != nil {
				return writeback.Op{}, err
			}
		}
		return writeback.Durable("save-component", "couldn't save the component", "",
			saveComponentWrites, p, applySaveComponent), nil
	}); err != nil {
		return ComponentRow{}, err
	}
	// The read-back fences on components, so it waits for this very op
	// and returns the row the apply wrote.
	out, err := scanComponent(s.queryRow(`SELECT `+componentCols+` FROM components WHERE name = ?`, name))
	if err != nil {
		return ComponentRow{}, fmt.Errorf("couldn't save the component: %w", err)
	}
	return out, nil
}

// deleteComponentGate is every refusal DeleteComponent's transaction can
// raise — a builtin's name, a plugin's component, a placed or referenced
// component — over an arbitrary read surface. Pre-enqueue on the fence,
// again inside the apply on the transaction (see saveComponentGate). It
// deliberately does NOT answer "no such component": that outcome comes
// from the DELETE's zero rows, as it always has.
func deleteComponentGate(q rowQuerier, name string) error {
	if builtin, err := isBuiltinNamed(q, name); err != nil {
		return err
	} else if builtin {
		return fmt.Errorf("the built-in component %q can't be deleted", name)
	}
	var origin, pluginID string
	err := q.QueryRow(`SELECT origin, plugin_id FROM components WHERE name = ?`, name).Scan(&origin, &pluginID)
	if err == nil && origin == "plugin" {
		return fmt.Errorf("the component %q comes from the plugin %q; remove or disable that plugin to change it", name, pluginID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("couldn't delete the component: %w", err)
	}
	refs, err := placementsReferencing(q, name)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return &ComponentInUseError{Name: name, Placements: refs}
	}
	return refuseIfReferenced(q, "component", name, name)
}

// deleteComponentPayload is DeleteComponent's op payload: the name to
// remove. Its not-found answer is the admission's, so no out-flag
// travels with it.
type deleteComponentPayload struct {
	Name string
}

// applyDeleteComponent removes one user component through the op's own
// transaction: the gate (the race backstop), the reference rows and the
// component itself. It reads only through tx. The row's existence is the
// admission's refusal, so a zero-row DELETE is unreachable; it commits
// empty rather than fail a Durable op (which halts the writer, plan 4.2).
func applyDeleteComponent(tx *sql.Tx, p *deleteComponentPayload) error {
	if err := deleteComponentGate(tx, p.Name); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM component_refs WHERE referrer = ?`, p.Name); err != nil {
		return fmt.Errorf("couldn't delete the component: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM components WHERE name = ? AND origin = 'user'`, p.Name); err != nil {
		return fmt.Errorf("couldn't delete the component: %w", err)
	}
	return nil
}

// deleteComponentWrites is DeleteComponent's table set: the reference rows
// it removes and the component row itself.
var deleteComponentWrites = []string{"component_refs", "components"}

// DeleteComponent removes one user component. Refused with
// *ComponentInUseError while any placement references it (nothing is
// deleted); an unknown name yields ErrNotFound. The check, the
// row-exists refusal and the enqueue share one admission.
//
// CLASS (step 2.8): Durable (plan 2.2 — a user's delete is not
// re-derivable), with deleteComponentGate running inside the admission
// (plan 4.5 item 1) and again inside the apply as the race backstop,
// exactly as SaveComponent does. The unknown-name answer used to come
// out of the apply's zero-row DELETE; it is proved in the admission now,
// because the op is a no-wait tenant (admit.go's noWaitKinds) and the
// caller never sees the apply's result.
func (s *Store) DeleteComponent(name string) error {
	name = scrub(name)
	p := &deleteComponentPayload{Name: name}
	return s.admit(admitLocks(deleteComponentWrites, componentSaveReads...), func() (writeback.Op, error) {
		if err := deleteComponentGate(fencedQuerier{s}, name); err != nil {
			return writeback.Op{}, err
		}
		// After the gate, in the order the writer applied them: the
		// gate's refusals first, then "no such component" — the DELETE's
		// zero rows, answered on the fence under the components lock.
		if err := componentExists(fencedQuerier{s}, name, "couldn't delete the component"); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("delete-component", "couldn't delete the component", "",
			deleteComponentWrites, p, applyDeleteComponent), nil
	})
}
