package store

// Profile read-model queries: the Sides card's per-round side splits and
// the history row's freeze-end start side. Each pins the decisions its
// doc comment states — no side/proximity/round guess ever produces a
// value.

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestGetPlayerHistoryStartSide: the history row carries BOTH sides —
// Side (player_stats.side, the final side models.WinFor needs) and
// StartSide (the first counted round's freeze-end sample) — and a match
// with no stored samples yields StartSide "" rather than a guess. It
// also carries W3a's metric-backed A half: the K/D/A triple's assists
// cell is a stored `match_assists` metric row (nil without one, the stored
// value with one), never the raw ps.assists select it replaced.
func TestGetPlayerHistoryStartSide(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/startside.dem", "sha-startside", 7)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-startside", time.Now())
	// Alice ENDS the match on t (players table) but OPENS counted round 1
	// on ct — the two facts must not overwrite each other.
	em.Players[0].Side = "t"
	em.PlayerStats[0].Side = "t"
	em.RoundSides = []models.RoundPlayerSide{
		{Round: 1, SteamID: "100", Side: "ct"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The library makes an accepted extraction ready; the history's
	// metric-backed cells come from the series read, which counts ready
	// matches only.
	if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}

	rows, err := s.GetPlayerHistory("100")
	if err != nil {
		t.Fatalf("GetPlayerHistory: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("history = %+v, want 1 row", rows)
	}
	if rows[0].Side != "t" {
		t.Errorf("side = %q, want the final side t", rows[0].Side)
	}
	if rows[0].StartSide != "ct" {
		t.Errorf("startSide = %q, want the first counted round's sample ct", rows[0].StartSide)
	}
	// The match cell is the score line, which names TEAMS: the row carries the
	// teams rows' clan names through the canonical teams join (alpha/beta in the
	// fixture), never a synthesized or guessed name.
	if rows[0].CTName != "alpha" || rows[0].TName != "beta" {
		t.Errorf("team names = %q/%q, want the teams rows' clan names alpha/beta", rows[0].CTName, rows[0].TName)
	}
	// Win is the stored match_won metric row, never a re-derivation: with no
	// stored row it is nil (a dash), not a guess from the final side.
	if rows[0].Win != nil {
		t.Errorf("win = %v with no stored match_won row, want nil", *rows[0].Win)
	}
	// The stored row is the answer: alice (final side t) lost this 1–0 match.
	insertSeedMetricValue(t, s, "match_won", "100", id, 0, true)
	rows, err = s.GetPlayerHistory("100")
	if err != nil || len(rows) != 1 {
		t.Fatalf("GetPlayerHistory after match_won: rows=%d err=%v", len(rows), err)
	}
	if rows[0].Win == nil || *rows[0].Win {
		t.Errorf("win = %v, want the stored match_won 0 (false)", rows[0].Win)
	}

	// W3a — the A half of the K/D/A triple is METRIC-backed: the raw
	// ps.assists select is gone, so with no stored `match_assists` row the cell
	// is the honest nil (*float64 → the profile's "—"), never the raw
	// integer it used to carry.
	if rows[0].Assists != nil {
		t.Errorf("assists = %v, want nil with no stored metric row (the profile's —)", *rows[0].Assists)
	}
	// …and the fill reads the stored row exactly like ADR/KAST do.
	seedFreshMetricValue(t, s, "match_assists", "100", id, 4)
	rows, err = s.GetPlayerHistory("100")
	if err != nil {
		t.Fatalf("GetPlayerHistory (after seeding assists): %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("history = %+v, want 1 row", rows)
	}
	if rows[0].Assists == nil || *rows[0].Assists != 4 {
		t.Errorf("assists = %v, want 4 (the stored `match_assists` metric row)", rows[0].Assists)
	}

	// No stored samples at all → StartSide stays "" (no guess). The copy
	// keeps the first save's queued payload untouched (ackOnly).
	em2 := *em
	em2.RoundSides = nil
	em2.Match.SHA256 = "sha-startside2"
	id2, err := s.CreateMatchRow("/d/startside2.dem", "sha-startside2", 7)
	if err != nil {
		t.Fatalf("CreateMatchRow #2: %v", err)
	}
	if err := s.SaveExtracted(id2, &em2); err != nil {
		t.Fatalf("SaveExtracted #2: %v", err)
	}
	rows, err = s.GetPlayerHistory("100")
	if err != nil {
		t.Fatalf("GetPlayerHistory: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("history = %+v, want 2 rows", rows)
	}
	for _, r := range rows {
		want := "ct"
		if r.MatchID == id2 {
			want = "" // the sample-less match must not inherit a side
		}
		if r.StartSide != want {
			t.Errorf("match %d startSide = %q, want %q", r.MatchID, r.StartSide, want)
		}
	}
}

// TestGetPlayerHistoryTeamNames: the history row's match cell names TEAMS
// with the display-name precedence — the clan name the extract recorded
// wins, else `team_<captain>` from team_captains (the ingest-time pick),
// else "" — the frontend's neutral Team 1/Team 2 (never a guess). The
// roster and the captain row land in one transaction (SaveExtracted), so
// the names never lag the roster.
func TestGetPlayerHistoryTeamNames(t *testing.T) {
	s := openMem(t)

	// (a) the clan name wins over the stored captain.
	clan := saveTestMatch(t, s, "/d/hist-clan.dem", "sha-hist-clan", time.Now())

	// (b) clan-less → `team_<captain>` per side (the pick: each final
	// side's lowest SteamID — 100 alice, 200 bob).
	idB, err := s.CreateMatchRow("/d/hist-captain.dem", "sha-hist-captain", 11)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	emB := testExtracted("sha-hist-captain", time.Now())
	emB.Teams[0].Name, emB.Teams[1].Name = "", ""
	emB.Players[0].Name, emB.Players[1].Name = "alice", "bob"
	if err := s.SaveExtracted(idB, emB); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(idB, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}

	// (c) clan-less with no roster rows at all → "" (the neutral fallback;
	// a match whose roster the extract never stored is never a guess).
	idC, err := s.CreateMatchRow("/d/hist-noroster.dem", "sha-hist-noroster", 12)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	emC := testExtracted("sha-hist-noroster", time.Now())
	emC.Teams[0].Name, emC.Teams[1].Name = "", ""
	emC.Players = nil
	if err := s.SaveExtracted(idC, emC); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(idC, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}

	rows, err := s.GetPlayerHistory("100")
	if err != nil {
		t.Fatalf("GetPlayerHistory: %v", err)
	}
	byID := map[int64]models.ProfileHistoryRow{}
	for _, r := range rows {
		byID[r.MatchID] = r
	}
	for _, tc := range []struct {
		id   int64
		name string
		ct   string
		t_   string
	}{
		{clan, "clan", "alpha", "beta"},
		{idB, "captain", "team_alice", "team_bob"},
		{idC, "no roster", "", ""},
	} {
		r, ok := byID[tc.id]
		if !ok {
			t.Fatalf("%s: match %d missing from the history", tc.name, tc.id)
		}
		if r.CTName != tc.ct || r.TName != tc.t_ {
			t.Errorf("%s: team names = %q/%q, want %q/%q", tc.name, r.CTName, r.TName, tc.ct, tc.t_)
		}
	}
}
