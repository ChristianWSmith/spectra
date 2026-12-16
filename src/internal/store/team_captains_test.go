package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Team captains (team_captains): the ingest-time pick that fills the table
// (the ONE synthesis spelling) and the invariant that a match's captain row
// lands WITH the roster it reads — the `team_<player>` names need both.

// TestSynthCaptains: the representative is the lowest SteamID of each
// FINAL side's players (name as the tie-break, so row order never
// matters), a bot never captains, a sideless player counts for no side,
// and a side with no human yields "" — never a guess.
func TestSynthCaptains(t *testing.T) {
	players := []models.Player{
		{SteamID: "B00", Name: "zed", Side: "t"},
		{SteamID: "A01", Name: "lowix", Side: "ct"},
		{SteamID: "A00", Name: "kRaSnaL", Side: "ct"},
		{SteamID: "099", Name: "bot", Side: "ct", IsBot: true}, // lower id than any human: still never picked
		{SteamID: "C00", Name: "sideless", Side: ""},
	}
	a, b := synthCaptains(players)
	if a != "A00" || b != "B00" {
		t.Fatalf("synthCaptains = %q / %q, want A00 / B00", a, b)
	}
	// Input order must not matter (the extract's roster order is not a contract).
	reordered := []models.Player{players[4], players[3], players[2], players[1], players[0]}
	if a2, b2 := synthCaptains(reordered); a2 != a || b2 != b {
		t.Errorf("synthCaptains reordered = %q / %q, want %q / %q", a2, b2, a, b)
	}
	// No roster at all → the empty pair (the reads keep their neutral fallback).
	if a3, b3 := synthCaptains(nil); a3 != "" || b3 != "" {
		t.Errorf("synthCaptains(nil) = %q / %q, want empty", a3, b3)
	}
	// A side whose players are all bots records no captain.
	bots := []models.Player{{SteamID: "099", Name: "bot", Side: "ct", IsBot: true}}
	if a4, _ := synthCaptains(bots); a4 != "" {
		t.Errorf("synthCaptains(bots only) = %q, want empty (a bot never captains)", a4)
	}
}

// TestSaveExtractedWritesTeamCaptains: the captain row is written by the
// extraction itself, from the roster just written (same transaction), and
// a reprocess replaces it with the new roster's pick — so a captain row is
// never readable without its roster. An extract with no roster writes no
// row (the reads keep their neutral fallback).
func TestSaveExtractedWritesTeamCaptains(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/captains.dem", "sha-captains", 9)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-captains", time.Now())
	em.Teams[0].Name = "" // clan-less: the captain is the only name source
	em.Teams[1].Name = ""
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	a, b, ok := teamCaptainsRow(t, s, id)
	if !ok || a != "100" || b != "200" {
		t.Fatalf("team_captains = (%q, %q, %v), want (100, 200, true)", a, b, ok)
	}
	// The roster the names resolve through landed with it (one transaction).
	var players int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM players WHERE match_id = ?`, id).Scan(&players); err != nil {
		t.Fatalf("players count: %v", err)
	}
	if players != 2 {
		t.Errorf("players rows = %d, want 2 (the roster the captains read)", players)
	}

	// A reprocess replaces the row with the new roster's pick (childTables
	// clears it in the same transaction that rewrites the roster).
	em2 := testExtracted("sha-captains", time.Now())
	em2.Teams[0].Name = ""
	em2.Teams[1].Name = ""
	em2.Players = []models.Player{
		{SteamID: "300", Name: "carol", Side: "ct", FinalStatePresent: true},
		{SteamID: "400", Name: "dave", Side: "t", FinalStatePresent: true},
	}
	em2.PlayerStats = []models.PlayerStats{
		{SteamID: "300", Side: "ct", Name: "carol"},
		{SteamID: "400", Side: "t", Name: "dave"},
	}
	if err := s.SaveExtracted(id, em2); err != nil {
		t.Fatalf("SaveExtracted (reprocess): %v", err)
	}
	if a, b, _ := teamCaptainsRow(t, s, id); a != "300" || b != "400" {
		t.Errorf("team_captains after reprocess = %q / %q, want 300 / 400", a, b)
	}

	// No roster → no captain row (nothing to name a team after).
	empty := testExtracted("sha-captains", time.Now())
	empty.Players = nil
	empty.PlayerStats = nil
	if err := s.SaveExtracted(id, empty); err != nil {
		t.Fatalf("SaveExtracted (no roster): %v", err)
	}
	if _, _, ok := teamCaptainsRow(t, s, id); ok {
		t.Error("team_captains row present for a roster-less extract, want none")
	}
}

// teamCaptainsRow reads one match's stored captains (ok = a row exists).
func teamCaptainsRow(t *testing.T, s *Store, matchID int64) (a, b string, ok bool) {
	t.Helper()
	// Raw read: settle the ackOnly save that wrote the row (admit.go).
	settlePendingOps(t, s)
	var ra, rb string
	err := s.db.QueryRow(
		`SELECT captain_a_steam_id, captain_b_steam_id FROM team_captains WHERE match_id = ?`, matchID,
	).Scan(&ra, &rb)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false
	}
	if err != nil {
		t.Fatalf("team_captains read: %v", err)
	}
	return ra, rb, true
}
