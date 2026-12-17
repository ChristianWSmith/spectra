package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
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
		// extracted zone — of a duplicated key, only the member nearest the map center keeps the
		// raw key (the others are renamed at extraction) — and mirrors the label for a user or
		// plugin zone (the one name a zone carries).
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
	rows, err := s.query(q, args...)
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
	return getZoneSet(fencedQuerier{s}, id)
}

// fencedQuerier reads through the store's fenced read helpers, so a zone
// reader that runs OUTSIDE a transaction takes the read fence first (the
// writer owns s.db; a raw handle read would run straight past a pending
// zone-set op). Inside a transaction the zone helpers take the *sql.Tx
// directly, which satisfies zoneQueryer on its own.
type fencedQuerier struct{ s *Store }

func (q fencedQuerier) QueryRow(query string, args ...any) *sql.Row {
	return q.s.queryRow(query, args...)
}

func (q fencedQuerier) Query(query string, args ...any) (*sql.Rows, error) {
	return q.s.query(query, args...)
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
	z.Zones, err = loadZoneRows(q, table, id)
	if err != nil {
		return models.ZoneSet{}, err
	}
	return z, nil
}

// loadZoneRows reads one set's zones from table (zone_set_zones or
// zone_set_override_zones — the same columns) in position order, over the
// caller's connection. table is a constant from this package, never user input.
func loadZoneRows(q zoneQueryer, table string, setID int64) ([]models.Zone, error) {
	rows, err := q.Query(`SELECT name, label, polygon, z_min, z_max, planes, cx, cy, cz
		FROM `+table+` WHERE set_id = ? ORDER BY position`, setID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the zone set's zones: %w", err)
	}
	defer rows.Close()
	var out []models.Zone
	for rows.Next() {
		zn, err := scanZone(rows)
		if err != nil {
			return nil, fmt.Errorf("couldn't load the zone set's zones: %w", err)
		}
		out = append(out, zn)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the zone set's zones: %w", err)
	}
	return out, nil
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
		if lo, hi, ok := models.HullZRange(zn.Planes); ok {
			zn.HullZMin, zn.HullZMax = &lo, &hi
		}
	}
	if cx.Valid && cy.Valid && cz.Valid {
		zn.Centroid = &[3]float64{cx.Float64, cy.Float64, cz.Float64}
	}
	return zn, nil
}

// saveUserZoneSetGate is every refusal SaveUserZoneSet's write can raise
// over an arbitrary read surface: an unknown set, a read-only origin, a
// map move the rules refuse, a rename of an extracted set and a name
// another set already holds. It runs PRE-ENQUEUE on the fence (so a
// refusal returns before any op exists and can never halt the writer)
// and again as the apply's first statement on its transaction (the race
// backstop): the same function, so the same sentinel or text either way.
// It also hands back the origin and map the write branches on.
func saveUserZoneSetGate(q rowQuerier, set models.ZoneSet) (zoneSetOrigin, error) {
	if set.ID == 0 {
		if err := checkNameFree(q, set.Name, 0); err != nil {
			return zoneSetOrigin{}, err
		}
		return zoneSetOrigin{}, nil
	}
	existing, err := getOriginMap(q, set.ID)
	if err != nil {
		return zoneSetOrigin{}, err
	}
	if existing.origin != "user" && existing.origin != "extracted" {
		return existing, ErrZoneSetReadOnly
	}
	if existing.mapName != set.Map {
		// What this guard refuses: a map move by an extracted set, or by a user set that
		// has zones (stored or incoming — they are drawn for that map). It PERMITS a
		// zoneless user set to move maps, and the pane offers NO map move for a stored
		// set at all (only a new set's first save carries a chosen map — a saved set
		// keeps its map, even with every zone of it deleted), so no pane flow reaches
		// this check. A plugin's save never gets here either: the read-only check above
		// refuses every non-user, non-extracted origin first.
		var n int
		if err := q.QueryRow(`SELECT COUNT(*) FROM zone_set_zones WHERE set_id = ?`, set.ID).Scan(&n); err != nil {
			return existing, fmt.Errorf("couldn't save the zone set: %w", err)
		}
		if existing.origin != "user" || n > 0 || len(set.Zones) > 0 {
			return existing, fmt.Errorf("a zone set stays on its map (%s)", existing.mapName)
		}
	}
	if existing.origin == "extracted" {
		if set.Name != existing.name {
			return existing, ErrZoneSetRenamed
		}
		return existing, nil
	}
	if err := checkNameFree(q, set.Name, set.ID); err != nil {
		return existing, err
	}
	return existing, nil
}

// saveUserZoneSetPayload is SaveUserZoneSet's op payload: the validated
// set to create or replace, the id the allocator reserved for a create
// (set.ID stays 0 — it is the update's key — plan 4.5 item 2), and —
// filled by the apply — the id of the set it wrote.
type saveUserZoneSetPayload struct {
	Set   models.ZoneSet
	NewID int64
	ID    int64
}

// zoneSetOpWrites is the table set of EVERY zone-set write: the five
// definition tables (a save, a select, a restore, a delete and a
// re-extraction reach different members, and the zone-set write hook
// hashes all of them), the ZoneLinks stamps a moved effective set deletes
// (markZoneLinksBehind) and the metrics that change bumps
// (zoneSetChanged → bumpRuleAffectedMetrics). Declared once and shared by
// the ops below, so no zone-set write can forget a side effect.
var zoneSetOpWrites = []string{
	"zone_sets", "zone_set_zones", "zone_set_overrides", "zone_set_override_zones",
	"map_zone_selection", "match_derivation_stamps", "metrics",
}

// applySaveUserZoneSet runs SaveUserZoneSet's write through the op's own
// transaction: the gate (the race backstop), the insert or the in-place
// edit (an extracted set's override), the zone replacement, and the
// zone-set write hook for every map whose state the save can move. It
// reads only through tx.
func applySaveUserZoneSet(tx *sql.Tx, p *saveUserZoneSetPayload) error {
	set := p.Set
	existing, err := saveUserZoneSetGate(tx, set)
	if err != nil {
		return err
	}
	// The maps whose zone-set state this save can change, captured BEFORE
	// the write (zoneSetChanged's contract): the set's own map, and — a
	// zone-less set may move maps, and a map may still be selecting it —
	// the map it was on.
	before := map[string]zoneSetSnapshot{}
	capture := func(mapName string) error {
		sn, err := captureZoneSetSnapshot(tx, mapName)
		if err != nil {
			return err
		}
		before[mapName] = sn
		return nil
	}
	// The write hook for every captured map (the old commit's body, minus
	// the COMMIT the writer owns).
	changed := func() error {
		for mapName, h := range before {
			if err := zoneSetChanged(tx, mapName, h); err != nil {
				return err
			}
		}
		return nil
	}
	if err := capture(set.Map); err != nil {
		return fmt.Errorf("couldn't save the zone set: %w", err)
	}
	// A zone-less user set MAY move maps (the gate permits exactly that),
	// and a map may still be selecting it: the map it moved OFF keeps its
	// own snapshot, so its hook runs too.
	if set.ID != 0 && existing.mapName != set.Map {
		if err := capture(existing.mapName); err != nil {
			return fmt.Errorf("couldn't save the zone set: %w", err)
		}
	}
	now := time.Now()
	if set.ID == 0 {
		res, err := tx.Exec(`INSERT INTO zone_sets (id, name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, ?, 'user', '', ?, ?)`, idArg(p.NewID), set.Name, set.Map, now, now)
		if err != nil {
			return fmt.Errorf("couldn't save the zone set: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("couldn't save the zone set: %w", err)
		}
		set.ID = id
	} else if existing.origin == "extracted" {
		if err := writeOverride(tx, set.ID, set.Zones); err != nil {
			return err
		}
		if err := changed(); err != nil {
			return fmt.Errorf("couldn't save the zone set: %w", err)
		}
		p.ID = set.ID
		return nil
	} else {
		if _, err := tx.Exec(`UPDATE zone_sets SET name = ?, map = ?, updated_at = ? WHERE id = ?`, set.Name, set.Map, now, set.ID); err != nil {
			return fmt.Errorf("couldn't save the zone set: %w", err)
		}
	}
	if err := replaceZones(tx, set.ID, set.Zones); err != nil {
		return err
	}
	if err := changed(); err != nil {
		return fmt.Errorf("couldn't save the zone set: %w", err)
	}
	p.ID = set.ID
	return nil
}

// SaveUserZoneSet creates a user set (set.ID == 0) or replaces the zones and name of an existing
// user set (set.ID > 0). An extracted set (set.ID > 0) is edited in place: its zones are written as
// its override and its name must stay the same (ErrZoneSetRenamed). The set is validated; a name
// already held by ANY other set is refused; a plugin set is read-only (ErrZoneSetReadOnly). Returns
// the saved set.
//
// CLASS (step 2.8): Durable (plan 2.2 — a user's zone set is not
// re-derivable, so a pending one is journaled and flushed, never
// discarded at shutdown). Every refusal runs in saveUserZoneSetGate
// INSIDE the admission (plan 4.5 item 1), so the check and the enqueue
// are one critical section and a refusal returns with no op in the queue
// and nothing to halt; the apply runs the same gate as the race
// backstop. The admission returns at the journal record's fsync (plan
// 7 Phase 7(e)): the gate's tables are admitLocks' lock set, so the
// apply's copy cannot disagree,
// and the saved set is read back through the fence instead of waiting
// on the op.
func (s *Store) SaveUserZoneSet(set models.ZoneSet) (models.ZoneSet, error) {
	set, err := ValidateZoneSet(set)
	if err != nil {
		return models.ZoneSet{}, err
	}
	p := &saveUserZoneSetPayload{Set: set}
	if set.ID == 0 {
		p.NewID = s.ids.next(fencedReads{s}, "zone_sets")
	}
	if err := s.admit(admitLocks(zoneSetOpWrites, zoneSetSaveReads...), func() (writeback.Op, error) {
		// The gate inside the admission (plan 4.5 item 1): the name
		// check and the enqueue are one critical section; the apply
		// re-runs the same gate as the race backstop.
		if _, err := saveUserZoneSetGate(fencedQuerier{s}, set); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("save-user-zone-set", "couldn't save the zone set", "",
			zoneSetOpWrites, p, applySaveUserZoneSet), nil
	}); err != nil {
		return models.ZoneSet{}, err
	}
	// The id is the payload's, not the apply's (the apply has not run
	// when admit returns): the update's key, or the allocator's
	// for a create. GetZoneSet fences on zone_sets, so it waits for this
	// very save — read-your-writes holds.
	id := set.ID
	if id == 0 {
		id = p.NewID
	}
	return s.GetZoneSet(id)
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

// restoreExtractedZoneSetGate is every refusal
// RestoreExtractedZoneSet's write can raise — an unknown set, a set that
// is not extracted, a set with no edits — over an arbitrary read surface
// (inside the admission, again as the apply's first statement).
func restoreExtractedZoneSetGate(q rowQuerier, id int64) (zoneSetOrigin, error) {
	existing, err := getOriginMap(q, id)
	if err != nil {
		return zoneSetOrigin{}, err
	}
	if existing.origin != "extracted" {
		return existing, ErrZoneSetNotExtracted
	}
	var edited bool
	if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM zone_set_overrides WHERE set_id = ?)`, id).Scan(&edited); err != nil {
		return existing, fmt.Errorf("couldn't restore the zone set: %w", err)
	}
	if !edited {
		return existing, ErrZoneSetNotEdited
	}
	return existing, nil
}

// restoreExtractedZoneSetPayload is RestoreExtractedZoneSet's op payload.
type restoreExtractedZoneSetPayload struct {
	ID int64
}

// applyRestoreExtractedZoneSet drops an extracted set's edits through the
// op's own transaction: the gate (the race backstop), the override row
// (and its zones, by cascade) and the zone-set write hook.
func applyRestoreExtractedZoneSet(tx *sql.Tx, p *restoreExtractedZoneSetPayload) error {
	existing, err := restoreExtractedZoneSetGate(tx, p.ID)
	if err != nil {
		return err
	}
	before, err := captureZoneSetSnapshot(tx, existing.mapName)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM zone_set_overrides WHERE set_id = ?`, p.ID)
	if err != nil {
		return fmt.Errorf("couldn't restore the zone set: %w", err)
	}
	// Backstop for a set edited away between the gate and this write.
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrZoneSetNotEdited
	}
	if err := zoneSetChanged(tx, existing.mapName, before); err != nil {
		return err
	}
	return nil
}

// RestoreExtractedZoneSet drops an extracted set's edits: the override row and its zones go, and the
// set reads its shipped zones again. A set with no override is ErrZoneSetNotEdited; a set that is
// not extracted is ErrZoneSetNotExtracted.
//
// CLASS (step 2.8): Durable (plan 2.2), with
// restoreExtractedZoneSetGate inside the admission and again inside the
// apply — see SaveUserZoneSet. The call ends at the journal record's
// fsync (plan 7 Phase 7(e)): the gate's
// table (zone_sets) is in the lock set, so the apply's copy cannot
// disagree and the caller returns at the acknowledgement.
func (s *Store) RestoreExtractedZoneSet(id int64) error {
	p := &restoreExtractedZoneSetPayload{ID: id}
	return s.admit(admitLocks(zoneSetOpWrites, zoneSetSaveReads...), func() (writeback.Op, error) {
		if _, err := restoreExtractedZoneSetGate(fencedQuerier{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("restore-extracted-zone-set", "couldn't restore the zone set", "",
			zoneSetOpWrites, p, applyRestoreExtractedZoneSet), nil
	})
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

// deleteZoneSetGate is every refusal DeleteZoneSet's write can raise —
// an unknown set, a set that is not the user's — over an arbitrary read
// surface (inside the admission, again as the apply's first
// statement). It also hands back the origin and map the write branches
// on.
func deleteZoneSetGate(q rowQuerier, id int64) (zoneSetOrigin, error) {
	existing, err := getOriginMap(q, id)
	if err != nil {
		return zoneSetOrigin{}, err
	}
	if existing.origin != "user" {
		return existing, ErrZoneSetReadOnly
	}
	return existing, nil
}

// deleteZoneSetPayload is DeleteZoneSet's op payload.
type deleteZoneSetPayload struct {
	ID int64
}

// applyDeleteZoneSet removes a user set through the op's own transaction:
// the gate (the race backstop), the row itself (its zones, override and
// the map's selection go with it by cascade), and the zone-set write
// hook.
func applyDeleteZoneSet(tx *sql.Tx, p *deleteZoneSetPayload) error {
	existing, err := deleteZoneSetGate(tx, p.ID)
	if err != nil {
		return err
	}
	before, err := captureZoneSetSnapshot(tx, existing.mapName)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM zone_sets WHERE id = ?`, p.ID); err != nil {
		return fmt.Errorf("couldn't delete the zone set: %w", err)
	}
	// The selection naming it goes with it (ON DELETE CASCADE), so the map falls
	// back to its extracted set — that map's effective set is what changed.
	if err := zoneSetChanged(tx, existing.mapName, before); err != nil {
		return err
	}
	return nil
}

// DeleteZoneSet removes a user set and its zones. The map's selection row (if it named this set)
// goes with it (ON DELETE CASCADE), so the map falls back. Extracted and plugin sets are refused.
//
// CLASS (step 2.8): Durable (plan 2.2), with deleteZoneSetGate inside
// the admission and again inside the apply — see SaveUserZoneSet.
// the call ends at the journal record's fsync for the same reason.
func (s *Store) DeleteZoneSet(id int64) error {
	p := &deleteZoneSetPayload{ID: id}
	return s.admit(admitLocks(zoneSetOpWrites, zoneSetSaveReads...), func() (writeback.Op, error) {
		if _, err := deleteZoneSetGate(fencedQuerier{s}, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("delete-zone-set", "couldn't delete the zone set", "",
			zoneSetOpWrites, p, applyDeleteZoneSet), nil
	})
}

// upsertExtractedZoneSetPayload is the extracted-set write's op payload:
// the map's zones, the id the allocator reserved for a create (plan 4.5
// item 2 — a re-extraction that finds the set already there skips it),
// and — filled by the apply — the set id it wrote. The live write is the
// extraction's (applyExtraction inside ApplyExtraction); this payload and
// its apply travel only through the journal now, so a record an older
// build appended still replays (kinds.go).
type upsertExtractedZoneSetPayload struct {
	MapName string
	Zones   []models.Zone
	NewID   int64
	ID      int64
}

// applyUpsertExtractedZoneSet runs the extracted-set write through the
// op's own transaction. The live write is the extraction's
// (upsertExtractedZoneSetTx inside applyExtraction); only the journal's
// replay reaches this apply now.
func applyUpsertExtractedZoneSet(tx *sql.Tx, p *upsertExtractedZoneSetPayload) error {
	id, err := upsertExtractedZoneSetTx(tx, p.MapName, p.Zones, p.NewID)
	if err != nil {
		return err
	}
	p.ID = id
	return nil
}

// upsertExtractedZoneSetTx is the extracted-set write's transactional
// body: applyExtraction runs it inside the extraction batch's
// transaction, beside the map's pack row. The map keeps ONE extracted
// set: its id is stable across re-extraction, and its zones are replaced
// in one transaction. The set is named for its map (the bare map id,
// "de_mirage": the origin chip already says it was extracted); when a user
// or plugin set already holds that name, the first free "<map> N" (N from
// 2) is used, so the name is deterministic for a given database. An
// existing extracted set is renamed to its map's name on the next
// extraction (its name follows the rule above, not its old label).
// Returns the set id. The map's name is checked by the caller (the pack
// write's official-map gate runs first). The practically unreachable
// name-exhaustion of freeExtractedName (999 sets already holding
// "<map> N") is a database state no run produces.
func upsertExtractedZoneSetTx(tx *sql.Tx, mapName string, zones []models.Zone, newID int64) (int64, error) {
	// Captured before the shipped zones are replaced (zoneSetChanged's contract): a
	// re-extraction that writes the same zones changes nothing and marks nothing behind.
	before, err := captureZoneSetSnapshot(tx, mapName)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	var id int64
	err = tx.QueryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted'`, mapName).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		name, err := freeExtractedName(tx, mapName, 0)
		if err != nil {
			return 0, err
		}
		res, err := tx.Exec(`INSERT INTO zone_sets (id, name, map, origin, plugin_id, created_at, updated_at)
			VALUES (?, ?, ?, 'extracted', '', ?, ?)`, idArg(newID), name, mapName, now, now)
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
	if err := zoneSetChanged(tx, mapName, before); err != nil {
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

// setActiveZoneSetGate is every refusal SetActiveZoneSet's write can
// raise — an unknown set, a set that belongs to another map — over an
// arbitrary read surface (inside the admission, again as the apply's
// first statement).
func setActiveZoneSetGate(q rowQuerier, mapName string, id int64) (zoneSetOrigin, error) {
	existing, err := getOriginMap(q, id)
	if err != nil {
		return zoneSetOrigin{}, err
	}
	if existing.mapName != mapName {
		return existing, fmt.Errorf("the zone set %q is for %s, not %s", existing.name, existing.mapName, mapName)
	}
	return existing, nil
}

// setActiveZoneSetPayload is SetActiveZoneSet's op payload.
type setActiveZoneSetPayload struct {
	MapName string
	ID      int64
}

// applySetActiveZoneSet makes set p.id the map's zone set through the op's
// own transaction: the gate (the race backstop), the selection row, and
// the zone-set write hook.
func applySetActiveZoneSet(tx *sql.Tx, p *setActiveZoneSetPayload) error {
	if _, err := setActiveZoneSetGate(tx, p.MapName, p.ID); err != nil {
		return err
	}
	before, err := captureZoneSetSnapshot(tx, p.MapName)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO map_zone_selection (map, zone_set_id) VALUES (?, ?)
		ON CONFLICT(map) DO UPDATE SET zone_set_id = excluded.zone_set_id`, p.MapName, p.ID); err != nil {
		return fmt.Errorf("couldn't set the zone set: %w", err)
	}
	if err := zoneSetChanged(tx, p.MapName, before); err != nil {
		return err
	}
	return nil
}

// SetActiveZoneSet makes set id the map's zone set. The set must be on that map.
//
// CLASS (step 2.8): Durable (plan 2.2), with setActiveZoneSetGate
// inside the admission and again inside the apply — see SaveUserZoneSet.
// the call ends at the journal record's fsync; the gate's two tables
// are the lock set.
func (s *Store) SetActiveZoneSet(mapName string, id int64) error {
	p := &setActiveZoneSetPayload{MapName: mapName, ID: id}
	return s.admit(admitLocks(zoneSetOpWrites, zoneSetSelectReads...), func() (writeback.Op, error) {
		if _, err := setActiveZoneSetGate(fencedQuerier{s}, mapName, id); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable("set-active-zone-set", "couldn't set the zone set", "",
			zoneSetOpWrites, p, applySetActiveZoneSet), nil
	})
}

// clearActiveZoneSetPayload is ClearActiveZoneSet's op payload.
type clearActiveZoneSetPayload struct {
	MapName string
}

// applyClearActiveZoneSet removes the map's selection through the op's own
// transaction and runs the zone-set write hook.
func applyClearActiveZoneSet(tx *sql.Tx, p *clearActiveZoneSetPayload) error {
	before, err := captureZoneSetSnapshot(tx, p.MapName)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM map_zone_selection WHERE map = ?`, p.MapName); err != nil {
		return fmt.Errorf("couldn't clear the zone set: %w", err)
	}
	if err := zoneSetChanged(tx, p.MapName, before); err != nil {
		return err
	}
	return nil
}

// ClearActiveZoneSet removes the map's selection: the map falls back to its extracted set.
// Durable (plan 2.2): its apply can only fail on I/O, so there is no
// refusal to lose — the call ends at the journal record's fsync
// (plan 7 Phase 7(e)) and the fence carries the write
// to every reader.
func (s *Store) ClearActiveZoneSet(mapName string) error {
	p := &clearActiveZoneSetPayload{MapName: mapName}
	return admitOp(s, "clear-active-zone-set", "couldn't clear the zone set", "",
		zoneSetOpWrites, p, applyClearActiveZoneSet)
}

// ActiveZoneSet resolves the map's zone set: its selection, else its extracted set, else none
// (ok false). The returned set carries its zones.
func (s *Store) ActiveZoneSet(mapName string) (models.ZoneSet, bool, error) {
	id, ok, err := activeZoneSetID(fencedQuerier{s}, mapName)
	if err != nil || !ok {
		return models.ZoneSet{}, false, err
	}
	set, err := s.GetZoneSet(id)
	if err != nil {
		return models.ZoneSet{}, false, err
	}
	return set, true, nil
}

// activeZoneSetID resolves WHICH set a map uses — its selection, else its extracted set,
// else none (ok false) — over the caller's connection, so the zone-set write hook can ask
// inside its own transaction. ActiveZoneSet is this plus the set's zones.
func activeZoneSetID(q zoneQueryer, mapName string) (int64, bool, error) {
	var id int64
	err := q.QueryRow(`SELECT zone_set_id FROM map_zone_selection WHERE map = ?`, mapName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = q.QueryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted'`, mapName).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
	}
	if err != nil {
		return 0, false, fmt.Errorf("couldn't read the zone set: %w", err)
	}
	return id, true, nil
}

// zoneSetFieldSep separates the fields of one zone row in the content hash, and
// zoneSetRowSep the rows: neither can appear in a stored value (they are JSON,
// labels and numbers), so the encoding is unambiguous.
const (
	zoneSetFieldSep = "\x1f"
	zoneSetRowSep   = "\x1e"
)

// effectiveZoneSetHash is the content hash of the map's effective zone set: exactly the
// zones a reader of that map resolves against right now (activeZoneSetID's rule, an
// edited extracted set reading its override's zones) — never zone_sets.updated_at, which
// a re-extraction bumps without touching an override and an override bumps without
// touching zone_sets. It is the zone-set input of the ZoneLinks fingerprint
// (match_derivation_stamps): two maps (or two moments) whose effective zones hash
// equal resolve every point to the same zone, so a match is re-linked only when
// the fingerprint it was stamped under differs. It runs over the caller's connection
// (the zone-set write hook hashes inside its own transaction); callers outside this
// package compose the same value from ActiveZoneSet + ZoneSetZonesHash.
func effectiveZoneSetHash(q zoneQueryer, mapName string) (string, error) {
	id, ok, err := activeZoneSetID(q, mapName)
	if err != nil {
		return "", err
	}
	if !ok {
		return ZoneSetZonesHash(nil)
	}
	// An edited extracted set reads its override's zones (getZoneSet's rule).
	set, err := getZoneSet(q, id)
	if err != nil {
		return "", err
	}
	return ZoneSetZonesHash(set.Zones)
}

// zoneSetContentHash digests the canonical encoding of a set's zones (hex sha256).
func zoneSetContentHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// encodeZoneSetZones is the canonical encoding of a set's zones: the nine stored
// fields of each row (name, label, outline, heights, hull planes, centroid) in
// position order, every field followed by zoneSetFieldSep and every row by
// zoneSetRowSep — the bytes zoneSetContentHash digests. THE one encoding: a set
// loaded from the database (effectiveZoneSetHash) and zones a caller already
// holds (ZoneSetZonesHash) hash through it, so the fingerprint stored beside a
// linkage and the fingerprint a later read compares it against can never
// disagree about one set's content. Heights and centroid are formatted from the
// loaded values (empty for NULL); the outline and hull are the stored JSON,
// which round-trips byte-identically.
//
// Fingerprints minted by the encoder this one replaced (before 5f4cb113) are
// structurally identical — the same nine fields and separators — and differ only
// for a zone whose stored label is empty. A stored linkage carrying such a
// fingerprint therefore mismatches once and re-links lazily the next time the
// match is analyzed: benign, not corruption, and nothing to migrate.
func encodeZoneSetZones(zones []models.Zone) ([]byte, error) {
	var buf []byte
	field := func(s string) {
		buf = append(buf, s...)
		buf = append(buf, zoneSetFieldSep...)
	}
	num := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'g', -1, 64)
	}
	for _, z := range zones {
		poly, err := json.Marshal(z.Polygon)
		if err != nil {
			return nil, fmt.Errorf("zone %q has an unencodable outline: %w", z.Name, err)
		}
		var planes string
		if len(z.Planes) > 0 {
			b, err := json.Marshal(z.Planes)
			if err != nil {
				return nil, fmt.Errorf("zone %q has an unencodable hull: %w", z.Name, err)
			}
			planes = string(b)
		}
		label := z.Label
		if label == "" {
			label = z.Name
		}
		field(z.Name)
		field(label)
		field(string(poly))
		field(num(z.ZMin))
		field(num(z.ZMax))
		field(planes)
		if z.Centroid != nil {
			field(num(&z.Centroid[0]))
			field(num(&z.Centroid[1]))
			field(num(&z.Centroid[2]))
		} else {
			field("")
			field("")
			field("")
		}
		buf = append(buf, zoneSetRowSep...)
	}
	return buf, nil
}

// ZoneSetZonesHash is the content hash of a set's zones a caller already holds —
// effectiveZoneSetHash's value computed without re-querying. The ZoneLinks
// fingerprint does not fold it in (a zone-set write deletes the stamps instead,
// markZoneLinksBehind), so this hash is the zone-set identity the effective-set
// comparison in zoneSetChanged reads.
func ZoneSetZonesHash(zones []models.Zone) (string, error) {
	content, err := encodeZoneSetZones(zones)
	if err != nil {
		return "", err
	}
	return zoneSetContentHash(content), nil
}

// zoneSetDefinitionHash is the content hash of the map's zone-set DEFINITION
// rows — every zone_sets row on the map with its shipped and override zones,
// and the map's map_zone_selection row: exactly the rows a metric reading the
// five definition tables sees (zoneSetDefinitionTables). Timestamps
// (created_at, updated_at) are excluded on purpose: they move on every write,
// and a write that left the definitions' content equal must mark nothing
// behind (a content-identical re-extraction). zoneSetChanged compares this
// beside the effective hash: an effective change always implies a definition
// change (the effective hash is a function of these rows), but a definition
// change does not imply an effective one — an unselected set saved or
// deleted, a selection cleared to the same fallback, a re-extraction while
// another set is selected — and those must still mark the definition readers
// behind (metric_gate's promise on these tables).
func zoneSetDefinitionHash(q zoneQueryer, mapName string) (string, error) {
	type setHdr struct {
		id     int64
		name   string
		origin string
		plugin string
	}
	// The headers first (one cursor, closed), so no cursor is open while a
	// zone read runs below.
	rows, err := q.Query(`SELECT id, name, origin, IFNULL(plugin_id, '')
		FROM zone_sets WHERE map = ? ORDER BY id`, mapName)
	if err != nil {
		return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
	}
	var hdrs []setHdr
	for rows.Next() {
		var h setHdr
		if err := rows.Scan(&h.id, &h.name, &h.origin, &h.plugin); err != nil {
			rows.Close()
			return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
		}
		hdrs = append(hdrs, h)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
	}
	var buf []byte
	field := func(s string) {
		buf = append(buf, s...)
		buf = append(buf, zoneSetFieldSep...)
	}
	for _, h := range hdrs {
		field(strconv.FormatInt(h.id, 10))
		field(h.name)
		field(h.origin)
		field(h.plugin)
		shipped, err := loadZoneRows(q, "zone_set_zones", h.id)
		if err != nil {
			return "", err
		}
		content, err := encodeZoneSetZones(shipped)
		if err != nil {
			return "", err
		}
		buf = append(buf, content...)
		// The override's existence is definition content of its own (a
		// restore deletes the row even when its zones equal the shipped
		// ones), distinct from an override holding no zones.
		var edited bool
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM zone_set_overrides WHERE set_id = ?)`, h.id).Scan(&edited); err != nil {
			return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
		}
		if edited {
			field("1")
			override, err := loadZoneRows(q, "zone_set_override_zones", h.id)
			if err != nil {
				return "", err
			}
			content, err := encodeZoneSetZones(override)
			if err != nil {
				return "", err
			}
			buf = append(buf, content...)
		} else {
			field("0")
		}
		buf = append(buf, zoneSetRowSep...)
	}
	var sel sql.NullInt64
	if err := q.QueryRow(`SELECT zone_set_id FROM map_zone_selection WHERE map = ?`, mapName).Scan(&sel); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("couldn't hash the zone set definitions: %w", err)
	}
	if sel.Valid {
		field(strconv.FormatInt(sel.Int64, 10))
	} else {
		field("")
	}
	return zoneSetContentHash(buf), nil
}

// zoneSetSnapshot is what a zone-set write captures BEFORE it writes
// (zoneSetChanged's contract): the map's effective hash (which set a reader
// resolves against right now) and its definition hash (which definition rows
// a metric reading the five definition tables sees). Both are captured at the
// top of the writing transaction.
type zoneSetSnapshot struct {
	effective  string
	definition string
}

// captureZoneSetSnapshot reads both halves of a map's zone-set state over the
// caller's connection: the before-value zoneSetChanged compares its after
// against.
func captureZoneSetSnapshot(q zoneQueryer, mapName string) (zoneSetSnapshot, error) {
	var sn zoneSetSnapshot
	var err error
	if sn.effective, err = effectiveZoneSetHash(q, mapName); err != nil {
		return sn, err
	}
	if sn.definition, err = zoneSetDefinitionHash(q, mapName); err != nil {
		return sn, err
	}
	return sn, nil
}

// zoneSetChanged is THE zone-set write hook: one mechanism, two consumers. Call it inside
// the transaction of ANY write that can change a map's zone definitions — save, select,
// restore, copy, delete, re-extraction, a plugin's bundle — with `before`, the map's
// zoneSetSnapshot captured at the top of that transaction, before the write. The two
// halves move independently:
//
//   - METRIC BUMP (the full set) ← the EFFECTIVE hash changed: the set every reader of
//     that map resolves against moved. The map's ZoneLinks stamps are DELETED
//     (markZoneLinksBehind): a match without its ZoneLinks stamp reads behind, and the
//     recompute batch re-links it (reads never write a linkage). Every zone-touching
//     metric goes behind through bumpRuleAffectedMetrics with zoneSetTouchedTables (the
//     linkages AND the definition tables).
//   - METRIC BUMP ONLY ← the DEFINITION hash changed while the effective set did not:
//     an unselected set saved or deleted, a selection cleared to the same fallback, a
//     re-extraction while another set is selected, an extracted-set rename. Nothing
//     re-links (no reader's effective set moved), but a metric reading zone_sets /
//     zone_set_zones / zone_set_overrides / zone_set_override_zones /
//     map_zone_selection now reads different rows and is marked behind with
//     zoneSetDefinitionTables — metric_gate promises that every write to those tables
//     marks their readers behind, and no other hook does it (zone writes are not match
//     writes). A metric reading event_zones alone is untouched by this half: its
//     linkages still resolve against the same effective set.
//   - A write that changed neither hash does nothing (a re-extraction of unchanged
//     zones marks nothing behind; timestamps are outside both hashes).
//
// An effective change always implies a definition change (the effective hash is a
// function of the definition rows), so the effective branch's bump is the full set —
// both halves stay correct.
//
// What "narrow" means here, precisely: the invalidation is narrow in the METRIC SET (only
// metrics whose touched set holds a zone table are roots, plus their metric_deps
// dependents — the career and map zone pools reach it only through those edges), but it is
// whole-metric in UNITS: the bump is to metrics.version, so every unit of those metrics
// reads behind — every other map's rows and every player's career rows, on maps no write
// touched, recompute to the same values on their next read. The map-scoped half is the stamp
// deletion above; the metric bump deliberately is not (marks are lazy freshness
// checks, and zone-set edits are
// rare — scoping the bump to units would add a second cascade path with its own bug
// surface; breadth pinned by TestZoneSetWriteMarksEveryMapAndPlayerBehind). Zone writes are
// not match writes, so markMatchWritesBehind never fires for them — this hook is that
// freshness hole's other half.
func zoneSetChanged(tx *sql.Tx, mapName string, before zoneSetSnapshot) error {
	after, err := captureZoneSetSnapshot(tx, mapName)
	if err != nil {
		return err
	}
	if after.effective != before.effective {
		if err := markZoneLinksBehind(tx, mapName); err != nil {
			return err
		}
		return bumpRuleAffectedMetrics(tx, zoneSetTouchedTables)
	}
	if after.definition != before.definition {
		return bumpRuleAffectedMetrics(tx, zoneSetDefinitionTables)
	}
	return nil
}

// markZoneLinksBehind deletes the ZoneLinks stamp of every match on mapName, so
// each reads behind (DerivationsCurrent / behindCond fail closed on a missing
// stamp) and the recompute batch (RecomputeAll) re-links it under the map's new
// effective zone set. The stored event_zones rows stay until that recompute
// replaces them. It runs in zoneSetChanged's transaction.
func markZoneLinksBehind(tx *sql.Tx, mapName string) error {
	if _, err := tx.Exec(`DELETE FROM match_derivation_stamps
		WHERE derivation = ? AND match_id IN (SELECT id FROM matches WHERE map = ?)`,
		ZoneLinksDerivation, mapName); err != nil {
		return fmt.Errorf("couldn't mark the zone linkages behind: %w", err)
	}
	return nil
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
