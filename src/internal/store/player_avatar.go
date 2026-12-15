package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// AvatarSteamIDsDue returns the steam ids of a match's human players whose
// profile picture is due for a request: no request on record, or the last
// request was made at or before before (Unix seconds). Bots are excluded in
// SQL; the 64-bit id check is the caller's (internal/avatars).
func (s *Store) AvatarSteamIDsDue(matchID, before int64) ([]string, error) {
	rows, err := s.query(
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

// recordAvatarRequestPayload is RecordAvatarRequest's op payload.
type recordAvatarRequestPayload struct {
	steamID string
	at      int64
	status  string
}

// applyRecordAvatarRequest stores the request time and outcome through
// the op's own transaction.
func applyRecordAvatarRequest(tx *sql.Tx, p *recordAvatarRequestPayload) error {
	if _, err := tx.Exec(
		`INSERT INTO player_avatars (steam_id, requested_at, status) VALUES (?, ?, ?)
		 ON CONFLICT(steam_id) DO UPDATE SET requested_at = excluded.requested_at, status = excluded.status`,
		p.steamID, p.at, p.status,
	); err != nil {
		return fmt.Errorf("couldn't record the picture request: %w", err)
	}
	return nil
}

// RecordAvatarRequest stores the time (Unix seconds) a player's profile
// picture was requested and the outcome ("ok" or "failed"). It is written on
// failure too, so a failing profile waits out the 24-hour window.
//
// CLASS (step 2.8): Derived (plan 2.1 — a lost request just fetches the
// picture again). Keyed by player, so a queue of attempts for one player
// collapses to the newest stamp, which is the one the due-check reads.
//
// Write-back (plan 6.7): the enqueue does not wait for the commit — the
// due-check (AvatarSteamIDsDue) fences on player_avatars when it reads —
// and no producer reads the stamp back, so nothing else observes it.
func (s *Store) RecordAvatarRequest(steamID string, at int64, status string) error {
	p := &recordAvatarRequestPayload{steamID: steamID, at: at, status: status}
	if _, err := s.enqueue(writeback.Derived("couldn't record the picture request",
		"avatar:"+steamID, []string{"player_avatars"}, p, applyRecordAvatarRequest)); err != nil {
		return fmt.Errorf("couldn't record the picture request: %w", err)
	}
	return nil
}
