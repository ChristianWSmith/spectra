package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// voiceRows counts the match_voice rows of one match (fenced read).
func voiceRows(t *testing.T, s *Store, id int64) int {
	t.Helper()
	var n int
	if err := s.queryRow(`SELECT COUNT(*) FROM match_voice WHERE match_id = ?`, id).Scan(&n); err != nil {
		t.Fatalf("count match_voice: %v", err)
	}
	return n
}

// TestMatchVoiceStatusLifecycle pins the presence row: the three states round-trip, a match
// with no row reads as unknown (never absent), a reprocess replaces the row, and deleting
// the match data removes it.
func TestMatchVoiceStatusLifecycle(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/demos/voice.dem", "sha-voice", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	at := time.Now().Truncate(time.Microsecond)

	// Before any save: no row, which the reader reports as unknown.
	v, err := s.MatchVoice(id)
	if err != nil {
		t.Fatalf("MatchVoice before save: %v", err)
	}
	if v.Status != models.VoiceUnknown || voiceRows(t, s, id) != 0 {
		t.Fatalf("no row: status %q, rows %d; want unknown and no row", v.Status, voiceRows(t, s, id))
	}

	cases := []models.VoiceProvenance{
		{Status: models.VoicePresent, VoiceMessages: 1200, Chunks: 1100, Speakers: 10, Casters: 2},
		{Status: models.VoiceAbsent},
		{Status: models.VoiceUnknown},
	}
	for _, want := range cases {
		em := testExtracted("sha-voice", at)
		em.Voice = want
		if err := s.SaveExtracted(id, em); err != nil {
			t.Fatalf("SaveExtracted(%s): %v", want.Status, err)
		}
		got, err := s.MatchVoice(id)
		if err != nil {
			t.Fatalf("MatchVoice: %v", err)
		}
		if got != want {
			t.Fatalf("MatchVoice = %+v, want %+v", got, want)
		}
		if n := voiceRows(t, s, id); n != 1 {
			t.Fatalf("rows after save = %d, want exactly one", n)
		}
	}

	// A save without provenance (a hand-built extract output) writes no row.
	em := testExtracted("sha-voice", at)
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted without provenance: %v", err)
	}
	if n := voiceRows(t, s, id); n != 0 {
		t.Fatalf("rows after a save with no provenance = %d, want 0", n)
	}
	if v, _ := s.MatchVoice(id); v.Status != models.VoiceUnknown {
		t.Fatalf("status with no row = %q, want unknown", v.Status)
	}

	// Delete removes the presence row with the rest of the match data.
	em.Voice = models.VoiceProvenance{Status: models.VoicePresent, VoiceMessages: 3, Chunks: 2, Speakers: 1}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if n := voiceRows(t, s, id); n != 0 {
		t.Fatalf("rows after delete = %d, want 0", n)
	}
}
