package store

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the sound_events read surface: the player sounds
// (footsteps/lands/jumps/fall damage) the extractor stored from
// CMsgSosStartSoundEvent (extract.sos.go). The writer is SaveExtracted
// (lifecycle.go, batch insert beside every other child table).

// GetSoundEvents returns one match's player-sound rows in (tick, insertion)
// order inside an INCLUSIVE tick window: `tick >= fromTick AND tick <= toTick`.
// Either bound <= 0 is OPEN on that side — the repo's "0 = open bound"
// convention (the same rule store.queryEvents applies to RoundFrom/RoundTo),
// so (0, 0) reads the whole match. Kind/steamId filtering is deliberately
// NOT part of this query: every read is match-bounded
// (idx_sound_events_match_tick), and the frontend wave filters the returned
// window client-side. An unknown match simply yields no rows — the header
// reads (GetMatch/GetRounds) are the ones that return ErrNotFound.
func (s *Store) GetSoundEvents(matchID int64, fromTick, toTick int) ([]models.SoundEvent, error) {
	q := `SELECT ` + soundEventsCols + ` FROM sound_events WHERE match_id = ?`
	args := []any{matchID}
	if fromTick > 0 {
		q += ` AND tick >= ?`
		args = append(args, fromTick)
	}
	if toTick > 0 {
		q += ` AND tick <= ?`
		args = append(args, toTick)
	}
	// rowid keeps ties (same tick) in insertion order — deterministic reads.
	q += ` ORDER BY tick, rowid`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the sound events: %w", err)
	}
	defer rows.Close()
	var out []models.SoundEvent
	for rows.Next() {
		var se models.SoundEvent
		if err := rows.Scan(&se.Tick, &se.Round, &se.SteamID, &se.Kind, &se.Material, &se.TeamPrefix, &se.SOSName); err != nil {
			return nil, fmt.Errorf("couldn't load the sound events: %w", err)
		}
		se.MatchID = matchID
		out = append(out, se)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the sound events: %w", err)
	}
	return out, nil
}
