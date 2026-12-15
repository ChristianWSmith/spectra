package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file writes a plugin's zone sets (origin 'plugin', plugin_id = the plugin). They follow the
// plugin's metrics and components: written on install and enable, deleted on disable and remove.
// Set names are unique across ALL sets, so a plugin set that clashes is refused at install.

// CheckPluginZoneSetNames refuses an install whose zone set names clash with a set of any origin
// (extracted, user, or another plugin's). A name the same plugin already holds is its own: a
// reinstall or re-enable replaces it. Nothing is written. The read runs on the fence, and
// ReplacePluginZoneSets' apply re-runs the same check on its own transaction (the RMW read moved into
// the op), so a name taken between the check and the apply can never clobber a foreign set.
func (s *Store) CheckPluginZoneSetNames(pluginID string, names []string) error {
	return checkPluginZoneSetNames(fencedReads{s}, pluginID, names)
}

// checkPluginZoneSetNames is the name check over an arbitrary read
// surface: the fence before the enqueue, the batch's transaction inside
// the apply.
func checkPluginZoneSetNames(q rowQuerier, pluginID string, names []string) error {
	for _, name := range names {
		var origin, owner, mapName string
		err := q.QueryRow(`SELECT origin, plugin_id, map FROM zone_sets WHERE name = ?`, scrub(name)).
			Scan(&origin, &owner, &mapName)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("couldn't check the plugin's zone sets: %w", err)
		}
		switch {
		case origin == "plugin" && owner == pluginID:
			continue
		case origin == "plugin":
			return fmt.Errorf("the plugin's zone set %q is already supplied by the plugin %q", name, owner)
		case origin == "user":
			return fmt.Errorf("the plugin's zone set %q clashes with one of your zone sets; rename yours first", name)
		default:
			return fmt.Errorf("the plugin's zone set %q clashes with the extracted zone set of %s", name, mapName)
		}
	}
	return nil
}

// pluginZoneSetWrites is every table the replace and the delete write:
// the sets and their zone rows, the selection rows and override rows
// whose ON DELETE CASCADE goes with a dropped set (schema.sql:
// zone_set_zones, zone_set_overrides, zone_set_override_zones and
// map_zone_selection all reference zone_sets), and the two tables
// zoneSetChanged may bump — the map's ZoneLinks stamps
// (match_derivation_stamps) and the metric versions of every
// zone-touching metric (metrics).
var pluginZoneSetWrites = []string{
	"zone_sets", "zone_set_zones", "zone_set_overrides", "zone_set_override_zones",
	"map_zone_selection", "match_derivation_stamps", "metrics",
}

// pluginZoneSetsOp is ReplacePluginZoneSets' payload: the validated
// sets (validation is pure and runs before the enqueue), the id range
// the allocator reserved for the sets' creates (plan 4.5 item 2,
// aligned with Sets; a set kept in place skips its id), owned by the
// op from enqueue on. pluginZoneSetsDeleteOp is DeletePluginZoneSets'.
// Both carry the apply's own error back through out (the runOp rule).
type pluginZoneSetsOp struct {
	PluginID string
	Sets     []models.ZoneSet
	IDs      []int64
	out      *pluginZoneSetsResult
}

type pluginZoneSetsDeleteOp struct {
	PluginID string
	out      *pluginZoneSetsResult
}

type pluginZoneSetsResult struct {
	Err error
}

// applyReplacePluginZoneSets is the replace's write: the name check
// first (so a refusal writes nothing), then the synchronous
// transaction's body. It reads only through tx.
func applyReplacePluginZoneSets(tx *sql.Tx, p pluginZoneSetsOp) error {
	var err error
	names := make([]string, len(p.Sets))
	for i, v := range p.Sets {
		names[i] = v.Name
	}
	if e := checkPluginZoneSetNames(tx, p.PluginID, names); e != nil {
		err = e
	} else {
		err = replacePluginZoneSetsTx(tx, p.PluginID, p.Sets, p.IDs)
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// replacePluginZoneSetsTx is ReplacePluginZoneSets' transactional body
// (the name check has already run): the held-set diff — stale sets go
// first, so a name freed by a drop or a map move is free for its new
// set — the zone rewrite, and the zoneSetChanged hook for every map
// the bundle can change. It reads only through tx.
func replacePluginZoneSetsTx(tx *sql.Tx, pluginID string, valid []models.ZoneSet, ids []int64) error {
	want := make(map[string]models.ZoneSet, len(valid))
	for _, v := range valid {
		want[v.Name] = v
	}

	held := map[string]zoneSetOrigin{}
	heldIDs := map[string]int64{}
	rows, err := tx.Query(`SELECT id, name, map FROM zone_sets WHERE origin = 'plugin' AND plugin_id = ?`, scrub(pluginID))
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
	}
	for rows.Next() {
		var id int64
		var o zoneSetOrigin
		if err := rows.Scan(&id, &o.name, &o.mapName); err != nil {
			_ = rows.Close()
			return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
		}
		held[o.name] = o
		heldIDs[o.name] = id
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
	}
	// Every map the bundle can change — the maps its sets are on now and the maps
	// the new bundle puts them on — captured before the write (zoneSetChanged's contract).
	maps := map[string]zoneSetSnapshot{}
	capture := func(mapName string) error {
		if _, seen := maps[mapName]; seen {
			return nil
		}
		sn, err := captureZoneSetSnapshot(tx, mapName)
		if err != nil {
			return err
		}
		maps[mapName] = sn
		return nil
	}
	for _, o := range held {
		if err := capture(o.mapName); err != nil {
			return err
		}
	}
	for _, v := range valid {
		if err := capture(v.Map); err != nil {
			return err
		}
	}

	// Stale sets go first, so a name freed by a drop or a map move is free for its new set.
	for name, o := range held {
		v, kept := want[name]
		if kept && v.Map == o.mapName {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM zone_sets WHERE id = ?`, heldIDs[name]); err != nil {
			return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
		}
	}
	now := time.Now()
	for i, v := range valid {
		if o, kept := held[v.Name]; kept && o.mapName == v.Map {
			if _, err := tx.Exec(`UPDATE zone_sets SET updated_at = ? WHERE id = ?`, now, heldIDs[v.Name]); err != nil {
				return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
			}
			if err := replaceZones(tx, heldIDs[v.Name], v.Zones); err != nil {
				return err
			}
			continue
		}
		res, err := tx.Exec(`INSERT INTO zone_sets (id, name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, ?, 'plugin', ?, ?, ?)`, idArgAt(ids, i), scrub(v.Name), v.Map, scrub(pluginID), now, now)
		if err != nil {
			if isUniqueErr(err) {
				return fmt.Errorf("a zone set named %q already exists", v.Name)
			}
			return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
		}
		id, _ := res.LastInsertId()
		if err := replaceZones(tx, id, v.Zones); err != nil {
			return err
		}
	}
	for mapName, before := range maps {
		if err := zoneSetChanged(tx, mapName, before); err != nil {
			return err
		}
	}
	return nil
}

// ReplacePluginZoneSets writes one plugin's zone sets, replacing whatever the plugin held before. A
// set whose name and map the plugin already held keeps its id, so a map that selected it keeps the
// selection across a reinstall. A set the new bundle drops (or moves to another map) is deleted, and
// its selection goes with it (ON DELETE CASCADE), so its map falls back. It runs in one op.
// Run it after CheckPluginZoneSetNames — it runs that check itself, on the fence, before the write is
// enqueued.
func (s *Store) ReplacePluginZoneSets(pluginID string, sets []models.ZoneSet) error {
	valid := make([]models.ZoneSet, 0, len(sets))
	for _, set := range sets {
		v, err := ValidateZoneSet(set)
		if err != nil {
			return fmt.Errorf("the plugin's zone set %q: %w", set.Name, err)
		}
		valid = append(valid, v)
	}
	names := make([]string, len(valid))
	for i, v := range valid {
		names[i] = v.Name
	}
	if err := s.CheckPluginZoneSetNames(pluginID, names); err != nil {
		return err
	}
	p := pluginZoneSetsOp{PluginID: pluginID, Sets: valid, out: &pluginZoneSetsResult{}}
	p.IDs = s.ids.nextN("zone_sets", len(valid))
	tk, err := s.enqueue(writeback.Durable(
		"plugin.zonesets.replace", "plugin.zonesets.replace", pluginID, pluginZoneSetWrites, p, applyReplacePluginZoneSets,
	))
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
	}
	if werr := tk.Wait(); werr != nil {
		// The apply wrote its error inside the apply that resolved the
		// ticket, so this read is ordered after it.
		if p.out.Err != nil {
			return p.out.Err
		}
		return fmt.Errorf("couldn't save the plugin's zone sets: %w", werr)
	}
	return nil
}

// DeletePluginZoneSets removes every zone set a plugin supplied (its disable and its remove). The
// maps that selected one fall back to their extracted set (the selection cascades).
func (s *Store) DeletePluginZoneSets(pluginID string) error {
	p := pluginZoneSetsDeleteOp{PluginID: pluginID, out: &pluginZoneSetsResult{}}
	tk, err := s.enqueue(writeback.Durable(
		"plugin.zonesets.delete", "plugin.zonesets.delete", pluginID, pluginZoneSetWrites, p, applyDeletePluginZoneSets,
	))
	if err != nil {
		return fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
	}
	if werr := tk.Wait(); werr != nil {
		if p.out.Err != nil {
			return p.out.Err
		}
		return fmt.Errorf("couldn't remove the plugin's zone sets: %w", werr)
	}
	return nil
}

// applyDeletePluginZoneSets captures each affected map's snapshot,
// drops the plugin's sets and runs the zoneSetChanged hook per map. It
// reads only through tx.
func applyDeletePluginZoneSets(tx *sql.Tx, p pluginZoneSetsDeleteOp) error {
	var err error
	maps, e := pluginZoneSetMaps(tx, p.PluginID)
	if e != nil {
		err = e
	} else {
		before := map[string]zoneSetSnapshot{}
		for _, mapName := range maps {
			sn, e := captureZoneSetSnapshot(tx, mapName)
			if e != nil {
				err = e
				break
			}
			before[mapName] = sn
		}
		if err == nil {
			if _, e := tx.Exec(`DELETE FROM zone_sets WHERE origin = 'plugin' AND plugin_id = ?`, scrub(p.PluginID)); e != nil {
				err = fmt.Errorf("couldn't remove the plugin's zone sets: %w", e)
			}
		}
		if err == nil {
			for _, mapName := range maps {
				if e := zoneSetChanged(tx, mapName, before[mapName]); e != nil {
					err = e
					break
				}
			}
		}
	}
	if p.out != nil {
		p.out.Err = err
	}
	return err
}

// pluginZoneSetMaps lists the distinct maps a plugin's zone sets sit on, read inside the
// caller's transaction before the sets go.
func pluginZoneSetMaps(q zoneQueryer, pluginID string) ([]string, error) {
	rows, err := q.Query(`SELECT DISTINCT map FROM zone_sets WHERE origin = 'plugin' AND plugin_id = ?`, scrub(pluginID))
	if err != nil {
		return nil, fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
	}
	return out, nil
}
