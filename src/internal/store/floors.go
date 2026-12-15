package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/writeback"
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
	rows, err := s.query(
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

// saveFloorScanPayload is SaveFloorScan's op payload: one match's whole
// scan — every spot it confirmed and the hash that records it — owned by
// the op from enqueue on.
type saveFloorScanPayload struct {
	matchID int64
	hash    string
	spots   []FloorSpot
}

// applySaveFloorScan stores one match's scan in the op's own transaction:
// the spots first, then the scan record (plan 2.1 — the two are ONE op,
// because a persisted hash without its spots would stop the match from
// ever being rescanned).
func applySaveFloorScan(tx *sql.Tx, p *saveFloorScanPayload) error {
	if len(p.spots) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO floor_spots (map, x, y, z, match_id) VALUES (?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("couldn't save the floor scan: %w", err)
		}
		defer stmt.Close()
		for _, sp := range p.spots {
			if _, err := stmt.Exec(sp.Map, sp.X, sp.Y, sp.Z, sp.MatchID); err != nil {
				return fmt.Errorf("couldn't save the floor scan: %w", err)
			}
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO floor_scans (match_id, floor_hash) VALUES (?, ?)
		 ON CONFLICT(match_id) DO UPDATE SET floor_hash = excluded.floor_hash`, p.matchID, p.hash,
	); err != nil {
		return fmt.Errorf("couldn't save the floor scan: %w", err)
	}
	return nil
}

// SaveFloorScan stores one match's scan as ONE op: every spot the scan
// confirmed together with the floor-file hash that records it, in one
// transaction (plan 2.1: "spots and scan hash must be one op — a
// persisted hash without its spots would stop the match from ever being
// rescanned"). spots may be empty (a match with no position sidecar is
// recorded so it is not retried every start); the hash is always written.
//
// CLASS (step 2.8): Derived — the spots are re-learned from the match's
// position samples and the record only costs a rescan. Keyed by match,
// so a rescan of the same match supersedes a queued one and the newest
// scan wins wholesale. Write-back (plan 6.6): the enqueue does not wait;
// floorlearn fences its own scan writes before it builds the elevation
// document from them (FenceFloorScans, plan §4.4).
func (s *Store) SaveFloorScan(matchID int64, hash string, spots []FloorSpot) error {
	p := &saveFloorScanPayload{matchID: matchID, hash: hash, spots: spots}
	if _, err := s.enqueue(writeback.Derived(FloorScanOp,
		fmt.Sprintf("match:%d", matchID), []string{"floor_spots", "floor_scans"}, p, applySaveFloorScan)); err != nil {
		return fmt.Errorf("couldn't save the floor scan: %w", err)
	}
	return nil
}

// FloorScanHash returns the floor file hash a match was last scanned against.
// ok is false when the match has no scan record.
func (s *Store) FloorScanHash(matchID int64) (string, bool, error) {
	var h string
	err := s.queryRow(`SELECT floor_hash FROM floor_scans WHERE match_id = ?`, matchID).Scan(&h)
	if err == nil {
		return h, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, fmt.Errorf("couldn't read the floor scan record: %w", err)
}

// MatchesByMap lists every match id with its map, in id order.
func (s *Store) MatchesByMap() ([]MatchMap, error) {
	rows, err := s.query(`SELECT id, map FROM matches ORDER BY id`)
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

// setFloorElevationPayload is SetFloorElevation's op payload.
type setFloorElevationPayload struct {
	mapName string
	key     string
	doc     []byte
}

// applySetFloorElevation stores one map's elevation document under its
// key through the op's own transaction, replacing the map's previous
// document.
func applySetFloorElevation(tx *sql.Tx, p *setFloorElevationPayload) error {
	if _, err := tx.Exec(
		`INSERT INTO floor_elevations (map, elevation_key, doc) VALUES (?, ?, ?)
		 ON CONFLICT(map) DO UPDATE SET elevation_key = excluded.elevation_key, doc = excluded.doc`,
		p.mapName, p.key, p.doc,
	); err != nil {
		return fmt.Errorf("couldn't save the elevation document: %w", err)
	}
	return nil
}

// SetFloorElevation stores one map's elevation document under its key (floorlearn.ElevationKey),
// replacing the map's previous document. Derived (plan 2.1: the document is
// rebuilt from the learned floors). Keyed by map, so a queue of rebuilds
// collapses to the newest document — the latest one is the truth.
//
// Write-back (plan 6.6): the enqueue does not wait — the elevation read
// fences on floor_elevations — and the producer that builds the document
// fences its own floor-scan writes first (FenceFloorScans, plan §4.4), so
// a lost spots write stops the build instead of stamping a document that
// silently lacks them.
func (s *Store) SetFloorElevation(mapName, key string, doc []byte) error {
	p := &setFloorElevationPayload{mapName: mapName, key: key, doc: doc}
	if _, err := s.enqueue(writeback.Derived("couldn't save the elevation document",
		"map:"+mapName, []string{"floor_elevations"}, p, applySetFloorElevation)); err != nil {
		return fmt.Errorf("couldn't save the elevation document: %w", err)
	}
	return nil
}

// FloorElevation returns the stored elevation document of mapName when it was built under key;
// ok is false when none is stored or the stored one is for other inputs (behind).
func (s *Store) FloorElevation(mapName, key string) ([]byte, bool, error) {
	var doc []byte
	err := s.queryRow(`SELECT doc FROM floor_elevations WHERE map = ? AND elevation_key = ?`, mapName, key).Scan(&doc)
	if err == nil {
		return doc, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("couldn't read the elevation document: %w", err)
}
