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
	// Win follows the FINAL side (score 1–0: ct won, t lost).
	if rows[0].Win {
		t.Error("win = true for the t side of a 1–0 CT win, want false")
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

	// No stored samples at all → StartSide stays "" (no guess).
	em.RoundSides = nil
	em.Match.SHA256 = "sha-startside2"
	id2, err := s.CreateMatchRow("/d/startside2.dem", "sha-startside2", 7)
	if err != nil {
		t.Fatalf("CreateMatchRow #2: %v", err)
	}
	if err := s.SaveExtracted(id2, em); err != nil {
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
