package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// ReadyMatchMap is one ready match's map-facing columns: the raw header map
// name (matches.map, exact), its patch_version (0 = unknown), its counted
// rounds (real_rounds, the library's rounds convention) and the import /
// extract stamps.
type ReadyMatchMap struct {
	ID           int64
	Map          string
	PatchVersion int
	RealRounds   int
	ImportedAt   sql.NullTime
	ExtractedAt  sql.NullTime
}

// ReadyMatchMaps lists the map columns of every ready match, ascending by id.
// Rows are not filtered by map: the caller decides which maps count (the
// maps pillar keeps only mappack.IsMapName names).
func (s *Store) ReadyMatchMaps() ([]ReadyMatchMap, error) {
	rows, err := s.query(`SELECT id, map, patch_version, real_rounds, imported_at, extracted_at
		FROM matches WHERE status = 'ready' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
	}
	defer rows.Close()
	var out []ReadyMatchMap
	for rows.Next() {
		var r ReadyMatchMap
		if err := rows.Scan(&r.ID, &r.Map, &r.PatchVersion, &r.RealRounds, &r.ImportedAt, &r.ExtractedAt); err != nil {
			return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadyMatchIDsForMap returns the ids, ascending, of the ready matches whose
// matches.map is exactly mapID (served by idx_matches_map). An id that fails
// mappack.IsMapName is an empty list without a query: only official defuse
// maps have a match set, and a workshop path such as "workshop/<id>/de_x" is
// a different map name, not a copy of de_x. An unknown map is also empty.
func (s *Store) ReadyMatchIDsForMap(mapID string) ([]int64, error) {
	return readyMatchIDsForMap(fencedQuerier{s}, mapID)
}

// readyMatchForMapSQL is ReadyMatchIDsForMap's statement: the pool a map
// unit enumerates (see readyMatchForPlayerSQL).
const readyMatchForMapSQL = `SELECT id FROM matches WHERE status = 'ready' AND map = ? ORDER BY id`

// readyMatchIDsForMap is ReadyMatchIDsForMap on any read surface, so the
// stamp's pool check can run inside the store's transaction.
func readyMatchIDsForMap(q rowQuerier, mapID string) ([]int64, error) {
	if !mappack.IsMapName(mapID) {
		return nil, nil
	}
	rows, err := q.Query(readyMatchForMapSQL, mapID)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the matches of %s: %w", mapID, err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the matches of %s: %w", mapID, err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
