package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// deathDropsCols is the death_drops insert column list (the order the fill below binds).
const deathDropsCols = `match_id, seq, round, tick, steam_id, kind, item, mag, reserve, x, y, z`

// ReplaceDeathDropsTx swaps a match's death_drops rows in the caller's transaction
// (analytics' DeathDrops derivation writes them beside its stamp).
func ReplaceDeathDropsTx(tx *sql.Tx, matchID int64, rows []models.DeathDrop) error {
	const op = "couldn't save the death drops"
	return replaceMatchRowsTx(tx, op, "death_drops", deathDropsCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(matchID, r.Seq, r.Round, r.Tick, r.SteamID, r.Kind, r.Item,
				nullableInt(r.Mag), nullableInt(r.Reserve), nvl(r.X), nvl(r.Y), nvl(r.Z)); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceDeathDrops swaps a match's death_drops rows in one transaction.
func (s *Store) ReplaceDeathDrops(matchID int64, rows []models.DeathDrop) error {
	const op = "couldn't save the death drops"
	return s.replaceRows(op, "death_drops", matchID, rows, applyReplaceDeathDrops)
}

// applyReplaceDeathDrops runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceDeathDrops(tx *sql.Tx, p replaceRowsPayload[[]models.DeathDrop]) error {
	return ReplaceDeathDropsTx(tx, p.matchID, p.rows)
}

// GetKillHeldUtil returns each kill row's stored last-held utility (detail_json
// held_util, "" when the victim held none), keyed by events.seq. The kill payload
// is read narrowly here — EventRow carries no payload — for the DeathDrops derivation.
func (s *Store) GetKillHeldUtil(matchID int64) (map[int]string, error) {
	rows, err := s.query(`SELECT seq, COALESCE(json_extract(detail_json, '$.held_util'), '')
		FROM events WHERE match_id = ? AND kind = ? AND json_valid(detail_json)`, matchID, models.EventKill)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the kill held utility: %w", err)
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var seq int
		var held string
		if err := rows.Scan(&seq, &held); err != nil {
			return nil, fmt.Errorf("couldn't read the kill held utility: %w", err)
		}
		out[seq] = held
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the kill held utility: %w", err)
	}
	return out, nil
}
