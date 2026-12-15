package store

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// BlindFlash is one blind event's recorded flash length as the replay reads it
// (events.seq key, duration in ms).
type BlindFlash struct {
	Seq int
	Ms  int
}

// ExtractedGenericEvents returns the generic_events rows SaveExtracted writes, in
// insertion (rowid) order: RowID is the 1-based position.
func ExtractedGenericEvents(em *models.ExtractedMatch) []models.GenericEvent {
	out := make([]models.GenericEvent, 0, len(em.GenericEvents))
	for i, g := range em.GenericEvents {
		out = append(out, models.GenericEvent{
			RowID: int64(i + 1), Name: scrub(g.Name), Tick: g.Tick,
			Round: g.Round, PayloadJSON: scrub(g.PayloadJSON),
		})
	}
	return out
}

// ExtractedChatRows returns the chat rows SaveExtracted writes in the order
// GetChat reads them (tick, then insertion order); ID is the 1-based position.
func ExtractedChatRows(em *models.ExtractedMatch) []models.ChatRow {
	out := make([]models.ChatRow, 0, len(em.Chat))
	for i, c := range em.Chat {
		out = append(out, models.ChatRow{
			ID: int64(i + 1), Tick: c.Tick, Round: c.Round, SteamID: scrub(c.SteamID),
			Name: scrub(c.Name), Text: scrub(c.Text), Kind: scrub(c.Kind), Channel: scrub(c.Channel),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tick < out[j].Tick })
	return out
}

// ExtractedSoundRows returns the sound_events rows SaveExtracted writes in the
// order the table reads them (tick, then insertion order).
func ExtractedSoundRows(em *models.ExtractedMatch) []models.SoundEvent {
	out := make([]models.SoundEvent, 0, len(em.SoundEvents))
	for _, se := range em.SoundEvents {
		out = append(out, models.SoundEvent{
			Tick: se.Tick, Round: se.Round, SteamID: scrub(se.SteamID),
			Kind: scrub(se.Kind), Material: scrub(se.Material), TeamPrefix: scrub(se.TeamPrefix), SOSName: scrub(se.SOSName),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tick < out[j].Tick })
	return out
}

// ExtractedBlindFlashes returns the blind events whose detail_json carries a
// numeric flashDurationMs, in seq order — the rows GetBlindFlashDurations
// reports with a value. The duration is truncated to an integer as SQLite's
// CAST does; a blind without a valid JSON number is left out.
func ExtractedBlindFlashes(em *models.ExtractedMatch) []BlindFlash {
	var out []BlindFlash
	for i, e := range em.Events {
		if e.Kind != models.EventBlind {
			continue
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(scrub(e.DetailJSON)), &payload); err != nil {
			continue
		}
		raw, ok := payload["flashDurationMs"]
		if !ok {
			continue
		}
		var num float64
		if err := json.Unmarshal(raw, &num); err != nil {
			continue
		}
		out = append(out, BlindFlash{Seq: i, Ms: int(num)})
	}
	return out
}

// ChatRounds reads the chat table's stored round per row, keyed by the chat id
// events.json carries (the 1-based position in the match). The round column is
// the ATTRIBUTED round once analysis has run (RoundAttribution moves the
// boundary rows to the next stored round); until then it is the round the
// import observed, which is what events.json holds. The analysis producer
// (library.RewriteReplayRounds) patches the document with these values.
func (s *Store) ChatRounds(matchID int64) (map[int64]int, error) {
	rows, err := s.rdb().Query(`SELECT id, round FROM chat WHERE match_id = ?`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the chat rounds: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]int)
	for rows.Next() {
		var id int64
		var round int
		if err := rows.Scan(&id, &round); err != nil {
			return nil, fmt.Errorf("couldn't read the chat rounds: %w", err)
		}
		out[id] = round
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the chat rounds: %w", err)
	}
	return out, nil
}

// SoundRounds reads the sound_events table's stored round per row, in the order
// the sounds document is written (tick, then insertion — the order
// ExtractedSoundRows produces and the golden pins against `ORDER BY tick,
// rowid`): sounds.json's rows carry no id, so its patch aligns by position.
// The round column is the ATTRIBUTED round once analysis has run (see
// ChatRounds).
func (s *Store) SoundRounds(matchID int64) ([]int, error) {
	rows, err := s.rdb().Query(`SELECT round FROM sound_events WHERE match_id = ? ORDER BY tick, rowid`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the sound rounds: %w", err)
	}
	defer rows.Close()
	out := make([]int, 0, 64)
	for rows.Next() {
		var round int
		if err := rows.Scan(&round); err != nil {
			return nil, fmt.Errorf("couldn't read the sound rounds: %w", err)
		}
		out = append(out, round)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the sound rounds: %w", err)
	}
	return out, nil
}

// GenericRounds reads the generic_events table's stored round per row, keyed by
// the row id generic.json stores: the position among the match's rows, which is
// the table's insertion order (the writer assigned it the same way,
// store.ExtractedGenericEvents' RowID). The round column is the ATTRIBUTED
// round once analysis has run (see ChatRounds).
func (s *Store) GenericRounds(matchID int64) (map[int64]int, error) {
	rows, err := s.rdb().Query(`SELECT round FROM generic_events WHERE match_id = ? ORDER BY rowid`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the generic rounds: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]int)
	var position int64
	for rows.Next() {
		var round int
		if err := rows.Scan(&round); err != nil {
			return nil, fmt.Errorf("couldn't read the generic rounds: %w", err)
		}
		position++
		out[position] = round
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the generic rounds: %w", err)
	}
	return out, nil
}
