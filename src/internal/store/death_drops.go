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
	return s.inTx(op, func(tx *sql.Tx) error { return ReplaceDeathDropsTx(tx, matchID, rows) })
}

// GetDeathDrops reads a match's death_drops rows in (seq, kind) order.
func (s *Store) GetDeathDrops(matchID int64) ([]models.DeathDrop, error) {
	rows, err := s.db.Query(`SELECT seq, round, tick, steam_id, kind, item, mag, reserve, x, y, z
		FROM death_drops WHERE match_id = ? ORDER BY seq, kind`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the death drops: %w", err)
	}
	defer rows.Close()
	var out []models.DeathDrop
	for rows.Next() {
		var d models.DeathDrop
		var mag, reserve sql.NullInt64
		var x, y, z sql.NullFloat64
		if err := rows.Scan(&d.Seq, &d.Round, &d.Tick, &d.SteamID, &d.Kind, &d.Item, &mag, &reserve, &x, &y, &z); err != nil {
			return nil, fmt.Errorf("couldn't read the death drops: %w", err)
		}
		if mag.Valid {
			n := int(mag.Int64)
			d.Mag = &n
		}
		if reserve.Valid {
			n := int(reserve.Int64)
			d.Reserve = &n
		}
		if x.Valid {
			v := x.Float64
			d.X = &v
		}
		if y.Valid {
			v := y.Float64
			d.Y = &v
		}
		if z.Valid {
			v := z.Float64
			d.Z = &v
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the death drops: %w", err)
	}
	return out, nil
}

// GetKillHeldUtil returns each kill row's stored last-held utility (detail_json
// held_util, "" when the victim held none), keyed by events.seq. The kill payload
// is read narrowly here — EventRow carries no payload — for the DeathDrops derivation.
func (s *Store) GetKillHeldUtil(matchID int64) (map[int]string, error) {
	rows, err := s.db.Query(`SELECT seq, COALESCE(json_extract(detail_json, '$.held_util'), '')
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
