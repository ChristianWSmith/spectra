package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGetScoreboardMissingMetricIsNil pins that a player with no fresh stored
// value for a scoreboard metric gets nil (JSON null, a dash on every surface),
// never 0, and that a player with a value keeps it. The kills sort puts the
// nil row last in both directions.
func TestGetScoreboardMissingMetricIsNil(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/null-board.dem", "sha-null-board", time.Now())
	em := testExtracted("sha-null-board", time.Now())
	em.Players = []models.Player{
		{SteamID: "100", Name: "alice", Side: "ct"},
		{SteamID: "200", Name: "bob", Side: "t"},
	}
	em.PlayerStats = []models.PlayerStats{
		{SteamID: "100", Name: "alice", Side: "ct"},
		{SteamID: "200", Name: "bob", Side: "t"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// alice has a fresh kills and ADR value; bob has no stored value at all.
	insertSeedMetricValue(t, s, "match_kills", "100", id, 7, true)
	insertSeedMetricValue(t, s, "match_adr", "100", id, 81.5, true)

	for _, desc := range []bool{true, false} {
		board, err := s.GetScoreboard(id, "match_kills", desc)
		if err != nil {
			t.Fatalf("GetScoreboard(desc=%v): %v", desc, err)
		}
		if len(board) != 2 {
			t.Fatalf("rows = %d, want 2", len(board))
		}
		if board[0].SteamID != "100" || board[1].SteamID != "200" {
			t.Fatalf("desc=%v order = %q,%q; want alice then bob (nil kills last)", desc, board[0].SteamID, board[1].SteamID)
		}
		alice, bob := board[0], board[1]
		if alice.Kills == nil || *alice.Kills != 7 {
			t.Errorf("alice kills = %v, want 7", alice.Kills)
		}
		if alice.ADR == nil || *alice.ADR != 81.5 {
			t.Errorf("alice adr = %v, want 81.5", alice.ADR)
		}
		if bob.Kills != nil || bob.Deaths != nil || bob.Assists != nil || bob.ADR != nil ||
			bob.TotalDamage != nil || bob.UtilityDamage != nil || bob.RoundsPlayed != nil {
			t.Errorf("bob's missing metrics must be nil, got %+v", bob)
		}
	}
}
