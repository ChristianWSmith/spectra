package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// CommSegmentsDerivation is the derivation name of the talk segment rule: the stamp
// WriteDerivation writes beside comm_segments, and the table's producer in tableClasses.
// analytics registers it with its fingerprint (internal/commseg builds the rows).
const CommSegmentsDerivation = "CommSegments"

// ReplaceCommSegmentsTx replaces one match's talk segments inside the caller's transaction.
// The rows are the whole derivation output, so a reprocess or a stale rebuild replaces them
// wholesale.
func ReplaceCommSegmentsTx(tx *sql.Tx, matchID int64, segs []models.CommSegment) error {
	if _, err := tx.Exec(`DELETE FROM comm_segments WHERE match_id = ?`, matchID); err != nil {
		return fmt.Errorf("saving talk segments: %w", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO comm_segments (match_id, round, steam_id, start_tick, end_tick, chunk_count,
		pos_status, anchor_x, anchor_y, anchor_z, anchor_zone)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("saving talk segments: %w", err)
	}
	defer stmt.Close()
	for _, s := range segs {
		if _, err := stmt.Exec(matchID, s.Round, s.SteamID, s.StartTick, s.EndTick, s.ChunkCount,
			s.PosStatus, s.AnchorX, s.AnchorY, s.AnchorZ, s.AnchorZone); err != nil {
			return fmt.Errorf("saving talk segments: %w", err)
		}
	}
	return nil
}

// CommSegments returns one match's talk segments in stored order (round, start tick, speaker).
func (s *Store) CommSegments(matchID int64) ([]models.CommSegment, error) {
	rows, err := s.query(`SELECT round, steam_id, start_tick, end_tick, chunk_count,
		pos_status, anchor_x, anchor_y, anchor_z, anchor_zone
		FROM comm_segments WHERE match_id = ? ORDER BY round, start_tick, steam_id`, matchID)
	if err != nil {
		return nil, fmt.Errorf("reading talk segments: %w", err)
	}
	defer rows.Close()
	var out []models.CommSegment
	for rows.Next() {
		var c models.CommSegment
		if err := rows.Scan(&c.Round, &c.SteamID, &c.StartTick, &c.EndTick, &c.ChunkCount,
			&c.PosStatus, &c.AnchorX, &c.AnchorY, &c.AnchorZ, &c.AnchorZone); err != nil {
			return nil, fmt.Errorf("reading talk segments: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading talk segments: %w", err)
	}
	return out, nil
}

// markCommAnchorsBehind deletes the CommSegments stamp of every match on mapName, so the
// recompute batch rebuilds their talk segments and anchors under the map's current zone set
// and floor bands (the anchor zone is resolved against both, the same way ZoneLinks is).
// The zone-set write calls it when the effective set changes; the map-pack write calls it
// because the pack's layers are the floor bands the anchor resolves through.
func markCommAnchorsBehind(q queryExec, mapName string) error {
	if _, err := q.Exec(`DELETE FROM match_derivation_stamps
		WHERE derivation = ? AND match_id IN (SELECT id FROM matches WHERE map = ?)`,
		CommSegmentsDerivation, mapName); err != nil {
		return fmt.Errorf("couldn't mark the talk anchors behind: %w", err)
	}
	return nil
}
