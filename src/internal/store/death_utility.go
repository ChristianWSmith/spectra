package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// deathUtilityCols is the death_utility insert column list (the order the fill below binds).
const deathUtilityCols = `match_id, round, steam_id,
	flash_n, smoke_n, he_n, molotov_n, incendiary_n, decoy_n,
	flash_value, smoke_value, he_value, molotov_value, incendiary_value, decoy_value,
	util_value`

// ReplaceDeathUtilityTx swaps a match's death_utility rows in the caller's transaction
// (analytics' DeathUtility derivation writes them beside its stamp).
func ReplaceDeathUtilityTx(tx *sql.Tx, matchID int64, rows []models.DeathUtility) error {
	const op = "couldn't save the death utility"
	return replaceMatchRowsTx(tx, op, "death_utility", deathUtilityCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			args := []any{matchID, r.Round, r.SteamID}
			for _, c := range r.Counts {
				args = append(args, c)
			}
			for _, v := range r.Values {
				args = append(args, nullableInt(v))
			}
			args = append(args, nullableInt(r.Total))
			if _, err := stmt.Exec(args...); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// DeathInventory reads a match's death inventories (death_inventory, the raw facts the
// DeathUtility derivation reads), in primary-key order.
func (s *Store) DeathInventory(matchID int64) ([]models.DeathInventoryItem, error) {
	rows, err := s.query(`SELECT tick, round, steam_id, slot, kind, item, mag, reserve
		FROM death_inventory WHERE match_id = ? ORDER BY round, steam_id, slot`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the death inventories: %w", err)
	}
	defer rows.Close()
	var out []models.DeathInventoryItem
	for rows.Next() {
		var d models.DeathInventoryItem
		if err := rows.Scan(&d.Tick, &d.Round, &d.SteamID, &d.Slot, &d.Kind, &d.Item, &d.Mag, &d.Reserve); err != nil {
			return nil, fmt.Errorf("couldn't read the death inventories: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the death inventories: %w", err)
	}
	return out, nil
}

// ReplaceDeathUtility swaps a match's death_utility rows in one transaction (the write marks the
// metrics that read them behind, as every analysis write does).
func (s *Store) ReplaceDeathUtility(matchID int64, rows []models.DeathUtility) error {
	const op = "couldn't save the death utility"
	return s.replaceRows(op, "death_utility", matchID, rows, applyReplaceDeathUtility)
}

// applyReplaceDeathUtility runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceDeathUtility(tx *sql.Tx, p replaceRowsPayload[[]models.DeathUtility]) error {
	return ReplaceDeathUtilityTx(tx, p.matchID, p.rows)
}
