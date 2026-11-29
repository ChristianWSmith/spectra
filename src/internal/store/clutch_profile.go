package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// profileClutchesSQL is the profile clutch list: the shared clutch CTE over
// the matches the player appears in (player_stats, extracted matches only, the
// profile match set), then one row per clutch in match order. The match order
// is the trend's (known patches ascending, unknown patch last, then
// extracted_at, then match id), then round and start_tick.
var profileClutchesSQL = `WITH ms AS (SELECT DISTINCT ps.match_id AS match_id FROM player_stats ps JOIN matches m ON m.id = ps.match_id WHERE ps.steam_id = :steam_id AND m.extracted_at IS NOT NULL AND ` + HumanOnlyBySteamID(":steam_id") + `), ` + ClutchSetFold("ms") + `
SELECT c.match_id, COALESCE(strftime('%Y-%m-%d', mt.extracted_at), '') AS date, c.round, c.size, c.steam_id, COALESCE(c.name, '') AS name, c.start_tick, c.end_tick, c.bomb_state, c.hp_left, c.equip, c.won, c.kill_ticks
FROM clutch c JOIN matches mt ON mt.id = c.match_id
WHERE c.steam_id = :steam_id
ORDER BY (mt.patch_version = 0) ASC, mt.patch_version ASC, mt.extracted_at ASC, mt.id ASC, c.round ASC, c.start_tick ASC`

// GetProfileClutches returns one player's 1vN clutches across every extracted
// match they appear in, in match order (see profileClutchesSQL). The clutch
// rules are the per-match ClutchRows rules (the same clutch CTE); nothing is
// stored. An unknown or clutch-less player yields an empty list.
func (s *Store) GetProfileClutches(steamID string) ([]models.ProfileClutch, error) {
	rows, err := s.db.Query(profileClutchesSQL, sql.Named("steam_id", steamID))
	if err != nil {
		return nil, fmt.Errorf("couldn't load the profile clutches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []models.ProfileClutch{}
	for rows.Next() {
		var r models.ProfileClutch
		var won int
		if err := rows.Scan(&r.MatchID, &r.Date, &r.Round, &r.Size, &r.SteamID, &r.Name, &r.StartTick, &r.EndTick,
			&r.BombState, &r.HPLeft, &r.Equip, &won, &r.KillTicks); err != nil {
			return nil, fmt.Errorf("couldn't load the profile clutches: %w", err)
		}
		r.Won = won != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the profile clutches: %w", err)
	}
	return out, nil
}
