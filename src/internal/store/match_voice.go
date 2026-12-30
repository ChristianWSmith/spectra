package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// MatchVoice returns one match's voice presence fact. A match with no
// match_voice row (imported before the table existed) reads as
// models.VoiceUnknown with zero counts: unknown, never absent.
func (s *Store) MatchVoice(matchID int64) (models.VoiceProvenance, error) {
	var v models.VoiceProvenance
	err := s.queryRow(
		`SELECT status, voice_messages, chunks, speakers, casters FROM match_voice WHERE match_id = ?`,
		matchID,
	).Scan(&v.Status, &v.VoiceMessages, &v.Chunks, &v.Speakers, &v.Casters)
	if errors.Is(err, sql.ErrNoRows) {
		return models.VoiceProvenance{Status: models.VoiceUnknown}, nil
	}
	if err != nil {
		return models.VoiceProvenance{}, fmt.Errorf("reading the match's voice status: %w", err)
	}
	return v, nil
}
