package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// PluginComponentDef is one component a plugin supplies: its name and its Svelte source. The source is
// compiled in the frontend (the component builder's save gate), not here, so a broken one is shown where
// it is used rather than refused at install.
type PluginComponentDef struct {
	Name   string
	Source string
}

// CheckPluginComponentNames refuses an install whose component names clash with a built-in component,
// with one of yours, or with a component another plugin supplies. A name the same plugin already holds is
// its own (a reinstall replaces it). Nothing is written. The read runs on the fence, and
// ReplacePluginComponents' apply re-runs the same check on its own transaction (the RMW read moved into
// the op), so a name taken between the check and the apply can never clobber a foreign component.
func (s *Store) CheckPluginComponentNames(pluginID string, defs []PluginComponentDef) error {
	return checkPluginComponentNames(fencedReads{s}, pluginID, defs)
}

// checkPluginComponentNames is the name check over an arbitrary read
// surface: the fence before the enqueue, the batch's transaction inside
// the apply.
func checkPluginComponentNames(q rowQuerier, pluginID string, defs []PluginComponentDef) error {
	for _, d := range defs {
		var origin, owner string
		err := q.QueryRow(`SELECT origin, plugin_id FROM components WHERE name = ?`, scrub(d.Name)).Scan(&origin, &owner)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("couldn't check the plugin's components: %w", err)
		}
		switch {
		case origin == "builtin":
			return fmt.Errorf("the plugin's component %q clashes with a built-in component", d.Name)
		case origin == "user":
			return fmt.Errorf("the plugin's component %q clashes with one of your components; rename yours first", d.Name)
		case owner != pluginID:
			return fmt.Errorf("the plugin's component %q is already supplied by the plugin %q", d.Name, owner)
		}
	}
	return nil
}

// pluginComponentWrites is every table the replace and the delete write:
// the component rows and the reference rows recorded against them.
var pluginComponentWrites = []string{"components", "component_refs"}

// pluginComponentsOp is ReplacePluginComponents' payload;
// pluginComponentsDeleteOp is DeletePluginComponents'. Both carry the
// apply's own error back through out (the runOp rule).
type pluginComponentsOp struct {
	PluginID string
	Defs     []PluginComponentDef
	// IDs is the id range the allocator reserved for the defs' rows
	// (plan 4.5 item 2), aligned with Defs.
	IDs []int64
	out *pluginComponentsResult
}

type pluginComponentsDeleteOp struct {
	PluginID string
	out      *pluginComponentsResult
}

type pluginComponentsResult struct {
	Err error
}

// applyReplacePluginComponents is the replace's write: the name check
// first (so a refusal writes nothing), then the synchronous
// transaction's body. It reads only through tx.
func applyReplacePluginComponents(tx *sql.Tx, p pluginComponentsOp) error {
	var err error
	if e := checkPluginComponentNames(tx, p.PluginID, p.Defs); e != nil {
		err = e
	} else {
		err = replacePluginComponentsTx(tx, p.PluginID, p.Defs, p.IDs)
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// replacePluginComponentsTx is ReplacePluginComponents' transactional
// body (the name check has already run): clear the plugin's rows, then
// insert the bundle's.
func replacePluginComponentsTx(tx *sql.Tx, pluginID string, defs []PluginComponentDef, ids []int64) error {
	if err := deletePluginComponentRows(tx, pluginID); err != nil {
		return err
	}
	now := time.Now()
	for i, d := range defs {
		if _, err := tx.Exec(
			`INSERT INTO components (id, name, source, origin, plugin_id, created_at, updated_at) VALUES (?, ?, ?, 'plugin', ?, ?, ?)`,
			idArgAt(ids, i), scrub(d.Name), scrub(d.Source), scrub(pluginID), now, now,
		); err != nil {
			if isUniqueErr(err) {
				return fmt.Errorf("a component named %q already exists", d.Name)
			}
			return fmt.Errorf("couldn't save the plugin's components: %w", err)
		}
	}
	return nil
}

// ReplacePluginComponents writes one plugin's component rows, replacing whatever the plugin held before.
// Run it after CheckPluginComponentNames — it runs that check itself, on the fence, before the write is
// enqueued.
func (s *Store) ReplacePluginComponents(pluginID string, defs []PluginComponentDef) error {
	if err := s.CheckPluginComponentNames(pluginID, defs); err != nil {
		return err
	}
	p := pluginComponentsOp{PluginID: pluginID, Defs: defs, out: &pluginComponentsResult{}}
	p.IDs = s.ids.nextN("components", len(defs))
	tk, err := s.enqueue(writeback.Durable(
		"plugin.components.replace", "plugin.components.replace", pluginID, pluginComponentWrites, p, applyReplacePluginComponents,
	))
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's components: %w", err)
	}
	if werr := tk.Wait(); werr != nil {
		// The apply wrote its error inside the apply that resolved the
		// ticket, so this read is ordered after it.
		if p.out.Err != nil {
			return p.out.Err
		}
		return fmt.Errorf("couldn't save the plugin's components: %w", werr)
	}
	return nil
}

// DeletePluginComponents removes every component a plugin supplied (its disable and its remove).
func (s *Store) DeletePluginComponents(pluginID string) error {
	p := pluginComponentsDeleteOp{PluginID: pluginID, out: &pluginComponentsResult{}}
	tk, err := s.enqueue(writeback.Durable(
		"plugin.components.delete", "plugin.components.delete", pluginID, pluginComponentWrites, p, applyDeletePluginComponents,
	))
	if err != nil {
		return fmt.Errorf("couldn't remove the plugin's components: %w", err)
	}
	if werr := tk.Wait(); werr != nil {
		if p.out.Err != nil {
			return p.out.Err
		}
		return fmt.Errorf("couldn't remove the plugin's components: %w", werr)
	}
	return nil
}

// applyDeletePluginComponents clears the plugin's component rows and
// the references they were recorded with. It reads only through tx.
func applyDeletePluginComponents(tx *sql.Tx, p pluginComponentsDeleteOp) error {
	err := deletePluginComponentRows(tx, p.PluginID)
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// deletePluginComponentRows clears one plugin's component rows and the references they were recorded with.
func deletePluginComponentRows(tx *sql.Tx, pluginID string) error {
	if _, err := tx.Exec(
		`DELETE FROM component_refs WHERE referrer IN (SELECT name FROM components WHERE origin = 'plugin' AND plugin_id = ?)`,
		scrub(pluginID),
	); err != nil {
		return fmt.Errorf("couldn't clear the plugin's components: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM components WHERE origin = 'plugin' AND plugin_id = ?`, scrub(pluginID)); err != nil {
		return fmt.Errorf("couldn't clear the plugin's components: %w", err)
	}
	return nil
}

// PluginComponentRefRow is one plugin component's references.
type PluginComponentRefRow struct {
	Name string
	Refs ComponentRefs
}

// pluginComponentRefsGate refuses any name that is not a component the
// plugin supplies, over an arbitrary read surface: the fence before the
// enqueue, the batch's transaction inside the apply.
func pluginComponentRefsGate(q rowQuerier, pluginID string, rows []PluginComponentRefRow) error {
	for _, r := range rows {
		var origin, owner string
		err := q.QueryRow(`SELECT origin, plugin_id FROM components WHERE name = ?`, scrub(r.Name)).Scan(&origin, &owner)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (origin != "plugin" || owner != pluginID)) {
			return fmt.Errorf("%q is not a component of the plugin %q", r.Name, pluginID)
		}
		if err != nil {
			return fmt.Errorf("couldn't save the plugin's references: %w", err)
		}
	}
	return nil
}

// pluginComponentRefsOp is SetPluginComponentRefs' payload.
type pluginComponentRefsOp struct {
	PluginID string
	Rows     []PluginComponentRefRow
	out      *pluginComponentRefsResult
}

type pluginComponentRefsResult struct {
	Err error
}

// applySetPluginComponentRefs is the refs write: the ownership gate on
// the transaction's own view, then the rewrite. It reads only through
// tx.
func applySetPluginComponentRefs(tx *sql.Tx, p pluginComponentRefsOp) error {
	var err error
	if e := pluginComponentRefsGate(tx, p.PluginID, p.Rows); e != nil {
		err = e
	} else {
		for _, r := range p.Rows {
			if e := replaceComponentRefs(tx, r.Name, r.Name, r.Refs); e != nil {
				err = e
				break
			}
		}
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// SetPluginComponentRefs records the references of a plugin's components. Every name must be a component
// that plugin supplies; any other name refuses the whole write. The gate runs on the fence before the
// write is enqueued, and again inside the apply.
func (s *Store) SetPluginComponentRefs(pluginID string, rows []PluginComponentRefRow) error {
	if err := pluginComponentRefsGate(fencedReads{s}, pluginID, rows); err != nil {
		return err
	}
	p := pluginComponentRefsOp{PluginID: pluginID, Rows: rows, out: &pluginComponentRefsResult{}}
	tk, err := s.enqueue(writeback.Durable(
		"plugin.components.refs", "plugin.components.refs", pluginID, []string{"component_refs"}, p, applySetPluginComponentRefs,
	))
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's references: %w", err)
	}
	if werr := tk.Wait(); werr != nil {
		// The apply wrote its error inside the apply that resolved the
		// ticket, so this read is ordered after it.
		if p.out.Err != nil {
			return p.out.Err
		}
		return fmt.Errorf("couldn't save the plugin's references: %w", werr)
	}
	return nil
}
