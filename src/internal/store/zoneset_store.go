package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the zone set persistence surface (schema.sql zone_sets, zone_set_zones,
// zone_set_overrides, zone_set_override_zones, map_zone_selection). A map uses exactly ONE active
// zone set: the one its map_zone_selection row names, else the map's extracted set, else none.
// An extracted set is edited IN PLACE: saving it writes an override (its zones replace the shipped
// ones wherever the set is read, the id and origin stay 'extracted'), and restore deletes the
// override. Re-extraction replaces the shipped zones and leaves the override alone. User sets are
// editable outright; a plugin set is read-only, and the user copies it to edit it (CopyZoneSet).

// Zone set errors the service maps to user messages.
var (
	ErrZoneSetNotFound     = errors.New("that zone set does not exist")
	ErrZoneSetNameTaken    = errors.New("a zone set with that name already exists")
	ErrZoneSetReadOnly     = errors.New("only your own zone sets can be changed; copy this one to edit it")
	ErrZoneSetNotExtracted = errors.New("only an extracted zone set has a shipped default to restore")
	ErrZoneSetRenamed      = errors.New("an extracted zone set keeps its name; only its zones can be edited")
	ErrZoneSetNotEdited    = errors.New("that zone set has no edits to restore")
)

// maxZoneSetNameLen is the longest accepted zone set name, in characters.
const maxZoneSetNameLen = 60

// ValidateZoneSet checks what the store can decide about a set before it is written: the map is
// an official defuse map, the name is present and short, and every zone is well-formed. A zone
// needs a label; its name defaults to its label and its label to its name in the returned copy.
func ValidateZoneSet(set models.ZoneSet) (models.ZoneSet, error) {
	if !mappack.IsMapName(set.Map) {
		return set, fmt.Errorf("zone sets are for official maps only; %q is not one", set.Map)
	}
	set.Name = strings.TrimSpace(set.Name)
	if set.Name == "" {
		return set, errors.New("a zone set needs a name")
	}
	if n := len([]rune(set.Name)); n > maxZoneSetNameLen {
		return set, fmt.Errorf("a zone set name is at most %d characters (this one has %d)", maxZoneSetNameLen, n)
	}
	for i := range set.Zones {
		z := &set.Zones[i]
		// A zone is named by its label (the radar text); the name is the game's place key for an
		// extracted zone and mirrors the label for a user or plugin zone (the one name a zone carries).
		if strings.TrimSpace(z.Label) == "" {
			z.Label = z.Name
		}
		if strings.TrimSpace(z.Label) == "" {
			return set, fmt.Errorf("zone %d needs a label", i+1)
		}
		if strings.TrimSpace(z.Name) == "" {
			z.Name = z.Label
		}
		if z.BadShape() != "" {
			return set, fmt.Errorf("zone %q: %s", z.Name, z.BadShape())
		}
		if len(z.Polygon) < 3 {
			return set, fmt.Errorf("zone %q needs at least 3 outline points", z.Name)
		}
		for _, p := range z.Polygon {
			if !finiteF(p[0]) || !finiteF(p[1]) {
				return set, fmt.Errorf("zone %q has a point that is not a finite number", z.Name)
			}
		}
		if math.Abs(polygonAreaXY(z.Polygon)) < 1e-9 {
			return set, fmt.Errorf("zone %q has no area", z.Name)
		}
		if z.ZMin != nil && z.ZMax != nil && *z.ZMin > *z.ZMax {
			return set, fmt.Errorf("zone %q has a lower height above its upper height", z.Name)
		}
		if (z.ZMin != nil && !finiteF(*z.ZMin)) || (z.ZMax != nil && !finiteF(*z.ZMax)) {
			return set, fmt.Errorf("zone %q has a height that is not a finite number", z.Name)
		}
		if err := validateHull(z); err != nil {
			return set, fmt.Errorf("zone %q: %w", z.Name, err)
		}
	}
	return set, nil
}

// maxZonePlanes caps a zone's hull planes: measuring a zone's volume intersects every triple of
// planes, so the cap bounds that work.
const maxZonePlanes = 64

// validateHull checks a zone's optional hull (planes and centroid). Extracted zones carry them, and
// a user copy of an extracted set keeps them, so user and plugin sets may too. Each plane is four
// finite numbers with a non-zero normal; the centroid is three finite numbers.
func validateHull(z *models.Zone) error {
	if len(z.Planes) > maxZonePlanes {
		return fmt.Errorf("has %d planes (at most %d)", len(z.Planes), maxZonePlanes)
	}
	for i, q := range z.Planes {
		for _, v := range q {
			if !finiteF(v) {
				return fmt.Errorf("plane %d is not four finite numbers", i+1)
			}
		}
		n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2])
		if !finiteF(n) || n < 1e-9 {
			return fmt.Errorf("plane %d has a zero normal", i+1)
		}
	}
	if z.Centroid != nil {
		for _, v := range z.Centroid {
			if !finiteF(v) {
				return errors.New("centroid is not three finite numbers")
			}
		}
	}
	return nil
}

func finiteF(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func polygonAreaXY(poly [][2]float64) float64 {
	s := 0.0
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return s / 2
}

// ListZoneSets returns zone set summaries (no zones) for one map, or for every map when mapName is
// ”. origins filters by origin; an empty list is every origin. Ordered by name.
func (s *Store) ListZoneSets(mapName string, origins []string) ([]models.ZoneSet, error) {
	rows, err := s.ListZoneSetSummaries(mapName, origins)
	if err != nil {
		return nil, err
	}
	out := make([]models.ZoneSet, 0, len(rows))
	for _, r := range rows {
		out = append(out, models.ZoneSet{ID: r.ID, Name: r.Name, Map: r.Map, Origin: r.Origin, PluginID: r.PluginID,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Edited: r.Edited})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ListZoneSetSummaries is ListZoneSets with each set's in-use flag: a set is in use when its map's
// selection names it, or, for a map with no selection, when it is the map's extracted set.
func (s *Store) ListZoneSetSummaries(mapName string, origins []string) ([]models.ZoneSetSummary, error) {
	q := `SELECT id, name, map, origin, plugin_id, created_at, updated_at,
		EXISTS(SELECT 1 FROM zone_set_overrides o WHERE o.set_id = zone_sets.id),
		IFNULL(zone_sets.id = COALESCE(
			(SELECT m.zone_set_id FROM map_zone_selection m WHERE m.map = zone_sets.map),
			(SELECT e.id FROM zone_sets e WHERE e.map = zone_sets.map AND e.origin = 'extracted' LIMIT 1)), 0)
		FROM zone_sets WHERE 1=1`
	var args []any
	if mapName != "" {
		q += ` AND map = ?`
		args = append(args, mapName)
	}
	if len(origins) > 0 {
		q += ` AND origin IN (` + placeholders(len(origins)) + `)`
		for _, o := range origins {
			args = append(args, o)
		}
	}
	q += ` ORDER BY name`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the zone sets: %w", err)
	}
	defer rows.Close()
	var out []models.ZoneSetSummary
	for rows.Next() {
		var z models.ZoneSetSummary
		if err := rows.Scan(&z.ID, &z.Name, &z.Map, &z.Origin, &z.PluginID, &z.CreatedAt, &z.UpdatedAt, &z.Edited, &z.Active); err != nil {
			return nil, fmt.Errorf("couldn't list the zone sets: %w", err)
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// GetZoneSet returns one set with its zones in position order. ErrZoneSetNotFound when none.
func (s *Store) GetZoneSet(id int64) (models.ZoneSet, error) {
	return getZoneSet(s.db, id)
}

type zoneQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

func getZoneSet(q zoneQueryer, id int64) (models.ZoneSet, error) {
	var z models.ZoneSet
	err := q.QueryRow(`SELECT id, name, map, origin, plugin_id, created_at, updated_at,
		EXISTS(SELECT 1 FROM zone_set_overrides o WHERE o.set_id = zone_sets.id) FROM zone_sets WHERE id = ?`, id).
		Scan(&z.ID, &z.Name, &z.Map, &z.Origin, &z.PluginID, &z.CreatedAt, &z.UpdatedAt, &z.Edited)
	if errors.Is(err, sql.ErrNoRows) {
		return models.ZoneSet{}, ErrZoneSetNotFound
	}
	if err != nil {
		return models.ZoneSet{}, fmt.Errorf("couldn't load the zone set: %w", err)
	}
	// An edited extracted set reads its override's zones; every other set reads its own.
	table := "zone_set_zones"
	if z.Edited {
		table = "zone_set_override_zones"
	}
	rows, err := q.Query(`SELECT name, label, polygon, z_min, z_max, planes, cx, cy, cz
		FROM `+table+` WHERE set_id = ? ORDER BY position`, id)
	if err != nil {
		return models.ZoneSet{}, fmt.Errorf("couldn't load the zone set's zones: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		zn, err := scanZone(rows)
		if err != nil {
			return models.ZoneSet{}, fmt.Errorf("couldn't load the zone set's zones: %w", err)
		}
		z.Zones = append(z.Zones, zn)
	}
	if err := rows.Err(); err != nil {
		return models.ZoneSet{}, fmt.Errorf("couldn't load the zone set's zones: %w", err)
	}
	return z, nil
}

func scanZone(row interface{ Scan(...any) error }) (models.Zone, error) {
	var (
		zn         models.Zone
		polygon    string
		zmin, zmax sql.NullFloat64
		planes     sql.NullString
		cx, cy, cz sql.NullFloat64
	)
	if err := row.Scan(&zn.Name, &zn.Label, &polygon, &zmin, &zmax, &planes, &cx, &cy, &cz); err != nil {
		return models.Zone{}, err
	}
	if err := json.Unmarshal([]byte(polygon), &zn.Polygon); err != nil {
		return models.Zone{}, fmt.Errorf("zone %q has a corrupt outline: %w", zn.Name, err)
	}
	if zmin.Valid {
		v := zmin.Float64
		zn.ZMin = &v
	}
	if zmax.Valid {
		v := zmax.Float64
		zn.ZMax = &v
	}
	if planes.Valid && planes.String != "" {
		if err := json.Unmarshal([]byte(planes.String), &zn.Planes); err != nil {
			return models.Zone{}, fmt.Errorf("zone %q has corrupt planes: %w", zn.Name, err)
		}
	}
	if cx.Valid && cy.Valid && cz.Valid {
		zn.Centroid = &[3]float64{cx.Float64, cy.Float64, cz.Float64}
	}
	return zn, nil
}

// SaveUserZoneSet creates a user set (set.ID == 0) or replaces the zones and name of an existing
// user set (set.ID > 0). An extracted set (set.ID > 0) is edited in place: its zones are written as
// its override and its name must stay the same (ErrZoneSetRenamed). The set is validated; a name
// already held by ANY other set is refused; a plugin set is read-only (ErrZoneSetReadOnly). Returns
// the saved set.
func (s *Store) SaveUserZoneSet(set models.ZoneSet) (models.ZoneSet, error) {
	set, err := ValidateZoneSet(set)
	if err != nil {
		return models.ZoneSet{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now()
	if set.ID == 0 {
		if err := checkNameFree(tx, set.Name, 0); err != nil {
			return models.ZoneSet{}, err
		}
		res, err := tx.Exec(`INSERT INTO zone_sets (name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, 'user', '', ?, ?)`, set.Name, set.Map, now, now)
		if err != nil {
			return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
		}
		set.ID, _ = res.LastInsertId()
	} else {
		existing, err := getOriginMap(tx, set.ID)
		if err != nil {
			return models.ZoneSet{}, err
		}
		if existing.origin != "user" && existing.origin != "extracted" {
			return models.ZoneSet{}, ErrZoneSetReadOnly
		}
		// A set stays on its map once it has zones (they are drawn for that map); a user set with no
		// zones may move to another map.
		if existing.mapName != set.Map {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM zone_set_zones WHERE set_id = ?`, set.ID).Scan(&n); err != nil {
				return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
			}
			if existing.origin != "user" || n > 0 || len(set.Zones) > 0 {
				return models.ZoneSet{}, fmt.Errorf("a zone set stays on its map (%s)", existing.mapName)
			}
		}
		if existing.origin == "extracted" {
			if set.Name != existing.name {
				return models.ZoneSet{}, ErrZoneSetRenamed
			}
			if err := writeOverride(tx, set.ID, set.Zones); err != nil {
				return models.ZoneSet{}, err
			}
			if err := tx.Commit(); err != nil {
				return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
			}
			return s.GetZoneSet(set.ID)
		}
		if err := checkNameFree(tx, set.Name, set.ID); err != nil {
			return models.ZoneSet{}, err
		}
		if _, err := tx.Exec(`UPDATE zone_sets SET name = ?, map = ?, updated_at = ? WHERE id = ?`, set.Name, set.Map, now, set.ID); err != nil {
			return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
		}
	}
	if err := replaceZones(tx, set.ID, set.Zones); err != nil {
		return models.ZoneSet{}, err
	}
	if err := tx.Commit(); err != nil {
		return models.ZoneSet{}, fmt.Errorf("couldn't save the zone set: %w", err)
	}
	return s.GetZoneSet(set.ID)
}

// CopyZoneSet makes a user set with the zones of set id under newName (the way an extracted or
// plugin set is edited). The name must be free and valid; the copy is on the same map.
func (s *Store) CopyZoneSet(id int64, newName string) (models.ZoneSet, error) {
	src, err := s.GetZoneSet(id)
	if err != nil {
		return models.ZoneSet{}, err
	}
	src.ID = 0
	src.Name = newName
	src.Origin = "user"
	src.PluginID = ""
	return s.SaveUserZoneSet(src)
}

// RestoreExtractedZoneSet drops an extracted set's edits: the override row and its zones go, and the
// set reads its shipped zones again. A set with no override is ErrZoneSetNotEdited; a set that is
// not extracted is ErrZoneSetNotExtracted.
func (s *Store) RestoreExtractedZoneSet(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't restore the zone set: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := getOriginMap(tx, id)
	if err != nil {
		return err
	}
	if existing.origin != "extracted" {
		return ErrZoneSetNotExtracted
	}
	res, err := tx.Exec(`DELETE FROM zone_set_overrides WHERE set_id = ?`, id)
	if err != nil {
		return fmt.Errorf("couldn't restore the zone set: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrZoneSetNotEdited
	}
	return tx.Commit()
}

// writeOverride stores zones as the override of extracted set id (creating or replacing it) in the
// caller's transaction.
func writeOverride(tx *sql.Tx, id int64, zones []models.Zone) error {
	now := time.Now()
	if _, err := tx.Exec(`INSERT INTO zone_set_overrides (set_id, created_at, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(set_id) DO UPDATE SET updated_at = excluded.updated_at`, id, now, now); err != nil {
		return fmt.Errorf("couldn't save the zone set: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM zone_set_override_zones WHERE set_id = ?`, id); err != nil {
		return fmt.Errorf("couldn't save the zones: %w", err)
	}
	return insertZoneRows(tx, "zone_set_override_zones", id, zones)
}

// DeleteZoneSet removes a user set and its zones. The map's selection row (if it named this set)
// goes with it (ON DELETE CASCADE), so the map falls back. Extracted and plugin sets are refused.
func (s *Store) DeleteZoneSet(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't delete the zone set: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := getOriginMap(tx, id)
	if err != nil {
		return err
	}
	if existing.origin != "user" {
		return ErrZoneSetReadOnly
	}
	if _, err := tx.Exec(`DELETE FROM zone_sets WHERE id = ?`, id); err != nil {
		return fmt.Errorf("couldn't delete the zone set: %w", err)
	}
	return tx.Commit()
}

// UpsertExtractedZoneSet stores a map's extracted zones. The map keeps ONE extracted set: its id is
// stable across re-extraction, and its zones are replaced in one transaction. The set is named for
// its map (the bare map id, "de_mirage": the origin chip already says it was extracted); when a user
// or plugin set already holds that name, the first free "<map> N" (N from 2) is used, so the name is
// deterministic for a given database. An existing extracted set is renamed to its map's name on the
// next extraction (its name follows the rule above, not its old label). Returns the set id.
func (s *Store) UpsertExtractedZoneSet(mapName string, zones []models.Zone) (int64, error) {
	if !mappack.IsMapName(mapName) {
		return 0, fmt.Errorf("zone sets are for official maps only; %q is not one", mapName)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("couldn't save the extracted zones: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := upsertExtractedZoneSetTx(tx, mapName, zones)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("couldn't save the extracted zones: %w", err)
	}
	return id, nil
}

// upsertExtractedZoneSetTx is UpsertExtractedZoneSet inside the caller's transaction (the
// extraction batch). The map's name is checked by the caller.
func upsertExtractedZoneSetTx(tx *sql.Tx, mapName string, zones []models.Zone) (int64, error) {
	now := time.Now()
	var id int64
	err := tx.QueryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted'`, mapName).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		name, err := freeExtractedName(tx, mapName, 0)
		if err != nil {
			return 0, err
		}
		res, err := tx.Exec(`INSERT INTO zone_sets (name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, 'extracted', '', ?, ?)`, name, mapName, now, now)
		if err != nil {
			return 0, fmt.Errorf("couldn't save the extracted zones: %w", err)
		}
		id, _ = res.LastInsertId()
	case err != nil:
		return 0, fmt.Errorf("couldn't save the extracted zones: %w", err)
	default:
		// Sets written before the rule kept "<map> (extracted)": the name follows the rule now.
		name, err := freeExtractedName(tx, mapName, id)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`UPDATE zone_sets SET name = ?, updated_at = ? WHERE id = ?`, name, now, id); err != nil {
			return 0, fmt.Errorf("couldn't save the extracted zones: %w", err)
		}
	}
	// The shipped zones are replaced; an override (an edit of this set) is left alone.
	if err := replaceZones(tx, id, zones); err != nil {
		return 0, err
	}
	return id, nil
}

// freeExtractedName is the map id, or the first "<map> N" (N from 2) that no other set holds. self is
// the extracted set being named (0 for a new one): its own name does not count as taken.
func freeExtractedName(q zoneQueryer, mapName string, self int64) (string, error) {
	for n := 1; n < 1000; n++ {
		name := mapName
		if n > 1 {
			name = fmt.Sprintf("%s %d", mapName, n)
		}
		var hit int
		err := q.QueryRow(`SELECT 1 FROM zone_sets WHERE name = ? AND id <> ?`, name, self).Scan(&hit)
		if errors.Is(err, sql.ErrNoRows) {
			return name, nil
		}
		if err != nil {
			return "", fmt.Errorf("couldn't save the extracted zones: %w", err)
		}
	}
	return "", errors.New("couldn't save the extracted zones: no free set name")
}

// SetActiveZoneSet makes set id the map's zone set. The set must be on that map.
func (s *Store) SetActiveZoneSet(mapName string, id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't set the zone set: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := getOriginMap(tx, id)
	if err != nil {
		return err
	}
	if existing.mapName != mapName {
		return fmt.Errorf("the zone set %q is for %s, not %s", existing.name, existing.mapName, mapName)
	}
	if _, err := tx.Exec(`INSERT INTO map_zone_selection (map, zone_set_id) VALUES (?, ?)
		ON CONFLICT(map) DO UPDATE SET zone_set_id = excluded.zone_set_id`, mapName, id); err != nil {
		return fmt.Errorf("couldn't set the zone set: %w", err)
	}
	return tx.Commit()
}

// ClearActiveZoneSet removes the map's selection: the map falls back to its extracted set.
func (s *Store) ClearActiveZoneSet(mapName string) error {
	if _, err := s.db.Exec(`DELETE FROM map_zone_selection WHERE map = ?`, mapName); err != nil {
		return fmt.Errorf("couldn't clear the zone set: %w", err)
	}
	return nil
}

// ActiveZoneSet resolves the map's zone set: its selection, else its extracted set, else none
// (ok false). The returned set carries its zones.
func (s *Store) ActiveZoneSet(mapName string) (models.ZoneSet, bool, error) {
	var id int64
	err := s.db.QueryRow(`SELECT zone_set_id FROM map_zone_selection WHERE map = ?`, mapName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted'`, mapName).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return models.ZoneSet{}, false, nil
		}
	}
	if err != nil {
		return models.ZoneSet{}, false, fmt.Errorf("couldn't read the zone set: %w", err)
	}
	set, err := s.GetZoneSet(id)
	if err != nil {
		return models.ZoneSet{}, false, err
	}
	return set, true, nil
}

type zoneSetOrigin struct {
	name, mapName, origin string
}

// getOriginMap loads a set's name, map and origin, or ErrZoneSetNotFound.
func getOriginMap(q zoneQueryer, id int64) (zoneSetOrigin, error) {
	var o zoneSetOrigin
	err := q.QueryRow(`SELECT name, map, origin FROM zone_sets WHERE id = ?`, id).Scan(&o.name, &o.mapName, &o.origin)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrZoneSetNotFound
	}
	if err != nil {
		return o, fmt.Errorf("couldn't load the zone set: %w", err)
	}
	return o, nil
}

// checkNameFree refuses a name held by any set other than exceptID (0 = none).
func checkNameFree(q zoneQueryer, name string, exceptID int64) error {
	var other int64
	err := q.QueryRow(`SELECT id FROM zone_sets WHERE name = ? AND id <> ?`, name, exceptID).Scan(&other)
	if err == nil {
		return ErrZoneSetNameTaken
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return fmt.Errorf("couldn't check the zone set name: %w", err)
}

// replaceZones writes a set's zones in position order, replacing any it had. It runs in the
// caller's transaction.
func replaceZones(tx *sql.Tx, setID int64, zones []models.Zone) error {
	if _, err := tx.Exec(`DELETE FROM zone_set_zones WHERE set_id = ?`, setID); err != nil {
		return fmt.Errorf("couldn't save the zones: %w", err)
	}
	return insertZoneRows(tx, "zone_set_zones", setID, zones)
}

// insertZoneRows writes zones into table (zone_set_zones or zone_set_override_zones, the same
// columns) in position order. table is a constant from this package, never user input.
func insertZoneRows(tx *sql.Tx, table string, setID int64, zones []models.Zone) error {
	for pos, zn := range zones {
		poly, err := json.Marshal(zn.Polygon)
		if err != nil {
			return fmt.Errorf("couldn't save the zones: %w", err)
		}
		var planes any
		if len(zn.Planes) > 0 {
			b, err := json.Marshal(zn.Planes)
			if err != nil {
				return fmt.Errorf("couldn't save the zones: %w", err)
			}
			planes = string(b)
		}
		var cx, cy, cz any
		if zn.Centroid != nil {
			cx, cy, cz = zn.Centroid[0], zn.Centroid[1], zn.Centroid[2]
		}
		var zmin, zmax any
		if zn.ZMin != nil {
			zmin = *zn.ZMin
		}
		if zn.ZMax != nil {
			zmax = *zn.ZMax
		}
		label := zn.Label
		if label == "" {
			label = zn.Name
		}
		if _, err := tx.Exec(`INSERT INTO `+table+`
			(set_id, position, name, label, polygon, z_min, z_max, planes, cx, cy, cz)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			setID, pos, zn.Name, label, string(poly), zmin, zmax, planes, cx, cy, cz); err != nil {
			return fmt.Errorf("couldn't save the zones: %w", err)
		}
	}
	return nil
}

// HasExtractedZoneSet reports whether the map already has its extracted zone set.
func (s *Store) HasExtractedZoneSet(mapName string) (bool, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted'`, mapName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("couldn't read the zone sets: %w", err)
	}
	return true, nil
}
