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

// saveComponentPayload is SaveComponent's op payload: the arguments the
// write applies (owner, new name, source and the parsed references) and,
// filled by the apply, the stored row it read back through its own
// transaction.
type saveComponentPayload struct {
	original string
	name     string
	source   string
	refs     ComponentRefs
	out      ComponentRow
}

// applySaveComponent performs SaveComponent's write through the op's own
// transaction: the builtin-name and placement/reference refusals, the
// insert or rename, the reference rewrite and the read-back.
func applySaveComponent(tx *sql.Tx, p *saveComponentPayload) error {
	original, name, source, refs := p.original, p.name, p.source, p.refs
	if original != "" {
		if builtin, err := isBuiltinNamed(tx, original); err != nil {
			return err
		} else if builtin {
			return fmt.Errorf("the built-in component %q can't be renamed or changed here", original)
		}
	}
	if name != original {
		if builtin, err := isBuiltinNamed(tx, name); err != nil {
			return err
		} else if builtin {
			return fmt.Errorf("%q is the name of a built-in component", name)
		}
	}
	now := time.Now()
	if original == "" {
		if _, err := tx.Exec(
			`INSERT INTO components (name, source, created_at, updated_at) VALUES (?, ?, ?, ?)`, name, source, now, now,
		); err != nil {
			if isUniqueErr(err) {
				return fmt.Errorf("a component named %q already exists", name)
			}
			return fmt.Errorf("couldn't save the component: %w", err)
		}
	} else {
		if name != original {
			placed, err := placementsReferencing(tx, original)
			if err != nil {
				return err
			}
			if len(placed) > 0 {
				return &ComponentInUseError{Name: original, Placements: placed}
			}
			if err := refuseIfReferenced(tx, "component", original, original); err != nil {
				return err
			}
		}
		res, err := tx.Exec(`UPDATE components SET name = ?, source = ?, updated_at = ? WHERE name = ? AND origin = 'user'`, name, source, now, original)
		if err != nil {
			if isUniqueErr(err) {
				return fmt.Errorf("a component named %q already exists", name)
			}
			return fmt.Errorf("couldn't save the component: %w", err)
		}
		if err := affectedOrNotFound(res, "saving the component"); err != nil {
			return err
		}
	}
	if err := replaceComponentRefs(tx, original, name, refs); err != nil {
		return err
	}
	out, err := scanComponent(tx.QueryRow(`SELECT `+componentCols+` FROM components WHERE name = ?`, name))
	if err != nil {
		return fmt.Errorf("couldn't save the component: %w", err)
	}
	p.out = out
	return nil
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
// dangling. The check and the write share one transaction
// (applySaveComponent).
//
// CLASS (step 2.8): plan 2.2 lists this write as Durable, and it is
// classified Derived here for the reason extraction_batch.go's
// ApplyExtraction gives — the transaction carries DELIBERATELY REACHABLE
// refusals (a duplicate name, a placed component, a builtin's name), and
// a Durable op that fails its retry halts the whole writer (plan 4.2),
// turning a user's typo into a dead store. Derived keeps today's
// behavior: the caller gets the apply's error and the writer runs on.
// Reclassify to Durable when Phase 3.9's admission moves these name and
// placement checks out of the apply, so nothing expected can fail in it.
func (s *Store) SaveComponent(original, name, source string, refs ComponentRefs) (ComponentRow, error) {
	name, source, original = scrub(name), scrub(source), scrub(original)
	if strings.TrimSpace(name) == "" {
		return ComponentRow{}, fmt.Errorf("a component needs a name")
	}
	if strings.TrimSpace(source) == "" {
		return ComponentRow{}, fmt.Errorf("a component needs source")
	}
	p := &saveComponentPayload{original: original, name: name, source: source, refs: refs}
	// Unkeyed: each save's stored row belongs to its own caller, so two
	// saves must never coalesce into one.
	if err := s.runOp(writeback.Derived("couldn't save the component", "", saveComponentWrites, p, applySaveComponent)); err != nil {
		return ComponentRow{}, err
	}
	return p.out, nil
}

// deleteComponentPayload is DeleteComponent's op payload.
type deleteComponentPayload struct {
	name string
}

// applyDeleteComponent removes one user component through the op's own
// transaction: the builtin and plugin-origin refusals, the
// placement/reference refusals, then the reference rows and the component
// itself.
func applyDeleteComponent(tx *sql.Tx, p *deleteComponentPayload) error {
	name := p.name
	if builtin, err := isBuiltinNamed(tx, name); err != nil {
		return err
	} else if builtin {
		return fmt.Errorf("the built-in component %q can't be deleted", name)
	}
	var origin, pluginID string
	err := tx.QueryRow(`SELECT origin, plugin_id FROM components WHERE name = ?`, name).Scan(&origin, &pluginID)
	if err == nil && origin == "plugin" {
		return fmt.Errorf("the component %q comes from the plugin %q; remove or disable that plugin to change it", name, pluginID)
	}
	refs, err := placementsReferencing(tx, name)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return &ComponentInUseError{Name: name, Placements: refs}
	}
	if err := refuseIfReferenced(tx, "component", name, name); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM component_refs WHERE referrer = ?`, name); err != nil {
		return fmt.Errorf("couldn't delete the component: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM components WHERE name = ? AND origin = 'user'`, name)
	if err != nil {
		return fmt.Errorf("couldn't delete the component: %w", err)
	}
	return affectedOrNotFound(res, "deleting the component")
}

// deleteComponentWrites is DeleteComponent's table set: the reference rows
// it removes and the component row itself.
var deleteComponentWrites = []string{"component_refs", "components"}

// DeleteComponent removes one user component. Refused with
// *ComponentInUseError while any placement references it (nothing is
// deleted); an unknown name yields ErrNotFound. The check and the delete
// share one transaction (applyDeleteComponent).
//
// CLASS (step 2.8): Derived for the same reason as SaveComponent (see
// there): the transaction carries deliberately reachable refusals, and a
// Durable apply failure halts the whole writer (plan 4.2).
func (s *Store) DeleteComponent(name string) error {
	name = scrub(name)
	p := &deleteComponentPayload{name: name}
	return s.runOp(writeback.Derived("couldn't delete the component", "", deleteComponentWrites, p, applyDeleteComponent))
}
