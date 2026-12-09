package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ReadyMatchMap is one ready match's map-facing columns: the raw header map
// name (group it with models.MapID), its counted rounds (real_rounds, the
// library's rounds convention) and the import/extract stamps.
type ReadyMatchMap struct {
	ID          int64
	Map         string
	RealRounds  int
	ImportedAt  sql.NullTime
	ExtractedAt sql.NullTime
}

// ReadyMatchMaps lists the map columns of every ready match, ascending by id.
func (s *Store) ReadyMatchMaps() ([]ReadyMatchMap, error) {
	rows, err := s.db.Query(`SELECT id, map, real_rounds, imported_at, extracted_at
		FROM matches WHERE status = 'ready' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
	}
	defer rows.Close()
	var out []ReadyMatchMap
	for rows.Next() {
		var r ReadyMatchMap
		if err := rows.Scan(&r.ID, &r.Map, &r.RealRounds, &r.ImportedAt, &r.ExtractedAt); err != nil {
			return nil, fmt.Errorf("couldn't list the ready matches: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadyMatchIDsForMap returns the ids, ascending, of the ready matches whose
// map folds to mapID under models.MapID: a workshop copy ("workshop/<id>/de_x")
// is part of the plain map "de_x". An unknown map is an empty list.
func (s *Store) ReadyMatchIDsForMap(mapID string) ([]int64, error) {
	rows, err := s.ReadyMatchMaps()
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, r := range rows {
		if models.MapID(r.Map) == mapID {
			out = append(out, r.ID)
		}
	}
	return out, nil
}
