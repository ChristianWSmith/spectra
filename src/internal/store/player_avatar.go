package store

import (
	"fmt"
)

// AvatarSteamIDsDue returns the steam ids of a match's human players whose
// profile picture is due for a request: no request on record, or the last
// request was made at or before before (Unix seconds). Bots are excluded in
// SQL; the 64-bit id check is the caller's (internal/avatars).
func (s *Store) AvatarSteamIDsDue(matchID, before int64) ([]string, error) {
	rows, err := s.rdb().Query(
		`SELECT p.steam_id FROM players p
		  LEFT JOIN player_avatars pa ON pa.steam_id = p.steam_id
		 WHERE p.match_id = ? AND p.is_bot = 0
		   AND (pa.requested_at IS NULL OR pa.requested_at <= ?)
		 ORDER BY p.steam_id`,
		matchID, before,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't list the players' pictures: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't list the players' pictures: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't list the players' pictures: %w", err)
	}
	return ids, nil
}

// RecordAvatarRequest stores the time (Unix seconds) a player's profile
// picture was requested and the outcome ("ok" or "failed"). It is written on
// failure too, so a failing profile waits out the 24-hour window.
func (s *Store) RecordAvatarRequest(steamID string, at int64, status string) error {
	_, err := s.db.Exec(
		`INSERT INTO player_avatars (steam_id, requested_at, status) VALUES (?, ?, ?)
		 ON CONFLICT(steam_id) DO UPDATE SET requested_at = excluded.requested_at, status = excluded.status`,
		steamID, at, status,
	)
	if err != nil {
		return fmt.Errorf("couldn't record the picture request: %w", err)
	}
	return nil
}
