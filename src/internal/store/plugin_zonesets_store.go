package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file writes a plugin's zone sets (origin 'plugin', plugin_id = the plugin). They follow the
// plugin's metrics and components: written on install and enable, deleted on disable and remove.
// Set names are unique across ALL sets, so a plugin set that clashes is refused at install.

// CheckPluginZoneSetNames refuses an install whose zone set names clash with a set of any origin
// (extracted, user, or another plugin's). A name the same plugin already holds is its own: a
// reinstall or re-enable replaces it. Nothing is written.
func (s *Store) CheckPluginZoneSetNames(pluginID string, names []string) error {
	for _, name := range names {
		var origin, owner, mapName string
		// RMW read: moves into the op (Phase 2)
		err := s.db.QueryRow(`SELECT origin, plugin_id, map FROM zone_sets WHERE name = ?`, scrub(name)).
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

// ReplacePluginZoneSets writes one plugin's zone sets, replacing whatever the plugin held before. A
// set whose name and map the plugin already held keeps its id, so a map that selected it keeps the
// selection across a reinstall. A set the new bundle drops (or moves to another map) is deleted, and
// its selection goes with it (ON DELETE CASCADE), so its map falls back. Runs in one transaction.
// Run it after CheckPluginZoneSetNames.
func (s *Store) ReplacePluginZoneSets(pluginID string, sets []models.ZoneSet) error {
	valid := make([]models.ZoneSet, 0, len(sets))
	for _, set := range sets {
		v, err := ValidateZoneSet(set)
		if err != nil {
			return fmt.Errorf("the plugin's zone set %q: %w", set.Name, err)
		}
		valid = append(valid, v)
	}
	want := make(map[string]models.ZoneSet, len(valid))
	for _, v := range valid {
		want[v.Name] = v
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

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
	for _, v := range valid {
		if o, kept := held[v.Name]; kept && o.mapName == v.Map {
			if _, err := tx.Exec(`UPDATE zone_sets SET updated_at = ? WHERE id = ?`, now, heldIDs[v.Name]); err != nil {
				return fmt.Errorf("couldn't save the plugin's zone sets: %w", err)
			}
			if err := replaceZones(tx, heldIDs[v.Name], v.Zones); err != nil {
				return err
			}
			continue
		}
		res, err := tx.Exec(`INSERT INTO zone_sets (name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, 'plugin', ?, ?, ?)`, scrub(v.Name), v.Map, scrub(pluginID), now, now)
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
	return tx.Commit()
}

// DeletePluginZoneSets removes every zone set a plugin supplied (its disable and its remove). The
// maps that selected one fall back to their extracted set (the selection cascades).
func (s *Store) DeletePluginZoneSets(pluginID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	maps, err := pluginZoneSetMaps(tx, pluginID)
	if err != nil {
		return err
	}
	before := map[string]zoneSetSnapshot{}
	for _, mapName := range maps {
		sn, err := captureZoneSetSnapshot(tx, mapName)
		if err != nil {
			return err
		}
		before[mapName] = sn
	}
	if _, err := tx.Exec(`DELETE FROM zone_sets WHERE origin = 'plugin' AND plugin_id = ?`, scrub(pluginID)); err != nil {
		return fmt.Errorf("couldn't remove the plugin's zone sets: %w", err)
	}
	for _, mapName := range maps {
		if err := zoneSetChanged(tx, mapName, before[mapName]); err != nil {
			return err
		}
	}
	return tx.Commit()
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
