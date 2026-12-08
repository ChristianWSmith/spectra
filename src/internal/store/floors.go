package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// FloorSpot is one confirmed standing place on a map: the column centre and
// the height a player stood at (schema.sql floor_spots). It names a place,
// never a floor id.
type FloorSpot struct {
	Map     string
	X, Y, Z float64
	MatchID int64
}

// MatchMap is a match id with the map it was played on.
type MatchMap struct {
	ID  int64
	Map string
}

// FloorSpots returns every stored spot of one map, in insertion order.
func (s *Store) FloorSpots(mapName string) ([]FloorSpot, error) {
	rows, err := s.db.Query(
		`SELECT map, x, y, z, match_id FROM floor_spots WHERE map = ? ORDER BY rowid`, mapName)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the floor spots: %w", err)
	}
	defer rows.Close()
	var out []FloorSpot
	for rows.Next() {
		var sp FloorSpot
		if err := rows.Scan(&sp.Map, &sp.X, &sp.Y, &sp.Z, &sp.MatchID); err != nil {
			return nil, fmt.Errorf("couldn't read the floor spots: %w", err)
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// AddFloorSpots stores spots in one transaction.
func (s *Store) AddFloorSpots(spots []FloorSpot) error {
	if len(spots) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't save the floor spots: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`INSERT INTO floor_spots (map, x, y, z, match_id) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("couldn't save the floor spots: %w", err)
	}
	defer stmt.Close()
	for _, sp := range spots {
		if _, err := stmt.Exec(sp.Map, sp.X, sp.Y, sp.Z, sp.MatchID); err != nil {
			return fmt.Errorf("couldn't save the floor spots: %w", err)
		}
	}
	return tx.Commit()
}

// FloorScanHash returns the floor file hash a match was last scanned against.
// ok is false when the match has no scan record.
func (s *Store) FloorScanHash(matchID int64) (string, bool, error) {
	var h string
	err := s.db.QueryRow(`SELECT floor_hash FROM floor_scans WHERE match_id = ?`, matchID).Scan(&h)
	if err == nil {
		return h, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, fmt.Errorf("couldn't read the floor scan record: %w", err)
}

// SetFloorScanHash records that a match was scanned against the floor file
// with hash h.
func (s *Store) SetFloorScanHash(matchID int64, h string) error {
	_, err := s.db.Exec(
		`INSERT INTO floor_scans (match_id, floor_hash) VALUES (?, ?)
		 ON CONFLICT(match_id) DO UPDATE SET floor_hash = excluded.floor_hash`, matchID, h)
	if err != nil {
		return fmt.Errorf("couldn't save the floor scan record: %w", err)
	}
	return nil
}

// MatchesByMap lists every match id with its map, in id order.
func (s *Store) MatchesByMap() ([]MatchMap, error) {
	rows, err := s.db.Query(`SELECT id, map FROM matches ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the matches: %w", err)
	}
	defer rows.Close()
	var out []MatchMap
	for rows.Next() {
		var m MatchMap
		if err := rows.Scan(&m.ID, &m.Map); err != nil {
			return nil, fmt.Errorf("couldn't list the matches: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
