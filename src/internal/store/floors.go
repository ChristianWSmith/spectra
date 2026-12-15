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

// addFloorSpotsPayload is AddFloorSpots's op payload: the spots of one
// scan chunk, owned by the op from enqueue on.
type addFloorSpotsPayload struct {
	spots []FloorSpot
}

// applyAddFloorSpots inserts one scan chunk's spots through the op's own
// transaction.
func applyAddFloorSpots(tx *sql.Tx, p *addFloorSpotsPayload) error {
	stmt, err := tx.Prepare(`INSERT INTO floor_spots (map, x, y, z, match_id) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("couldn't save the floor spots: %w", err)
	}
	defer stmt.Close()
	for _, sp := range p.spots {
		if _, err := stmt.Exec(sp.Map, sp.X, sp.Y, sp.Z, sp.MatchID); err != nil {
			return fmt.Errorf("couldn't save the floor spots: %w", err)
		}
	}
	return nil
}

// AddFloorSpots stores spots in one transaction.
//
// CLASS (step 2.8): Derived (plan 2.1 — the spots are re-learned from the
// match's position samples, so a pending write is safe to lose). Never
// keyed: every chunk APPENDS, so two pending chunks must both land and
// none may supersede another. Plan 2.1 asks for the spots and the scan
// hash to be ONE op ("a persisted hash without its spots would stop the
// match from ever being rescanned"); they stay two ops here because the
// pairing lives in the CALLER (floorlearn.scanMatch writes the spots,
// waits for that op to commit, and only then records the hash — it
// returns on a spots error without writing it), so the ordering rule
// holds. Merging them would need a store API the caller does not have,
// i.e. a change outside internal/store — flagged for the lead.
func (s *Store) AddFloorSpots(spots []FloorSpot) error {
	if len(spots) == 0 {
		return nil
	}
	p := &addFloorSpotsPayload{spots: spots}
	return s.runOp(writeback.Derived("couldn't save the floor spots", "",
		[]string{"floor_spots"}, p, applyAddFloorSpots))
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

// setFloorScanHashPayload is SetFloorScanHash's op payload.
type setFloorScanHashPayload struct {
	matchID int64
	hash    string
}

// applySetFloorScanHash records the floor file hash a match was last
// scanned against, through the op's own transaction.
func applySetFloorScanHash(tx *sql.Tx, p *setFloorScanHashPayload) error {
	if _, err := tx.Exec(
		`INSERT INTO floor_scans (match_id, floor_hash) VALUES (?, ?)
		 ON CONFLICT(match_id) DO UPDATE SET floor_hash = excluded.floor_hash`, p.matchID, p.hash,
	); err != nil {
		return fmt.Errorf("couldn't save the floor scan record: %w", err)
	}
	return nil
}

// SetFloorScanHash records that a match was scanned against the floor file
// with hash h. Derived (plan 2.1): a lost record only costs a rescan.
// Keyed by match, so a queue of scans collapses to the newest hash — the
// latest record is the truth and every replacement carries it.
func (s *Store) SetFloorScanHash(matchID int64, h string) error {
	p := &setFloorScanHashPayload{matchID: matchID, hash: h}
	return s.runOp(writeback.Derived("couldn't save the floor scan record",
		fmt.Sprintf("match:%d", matchID), []string{"floor_scans"}, p, applySetFloorScanHash))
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
func (s *Store) SetFloorElevation(mapName, key string, doc []byte) error {
	p := &setFloorElevationPayload{mapName: mapName, key: key, doc: doc}
	return s.runOp(writeback.Derived("couldn't save the elevation document",
		"map:"+mapName, []string{"floor_elevations"}, p, applySetFloorElevation))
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
