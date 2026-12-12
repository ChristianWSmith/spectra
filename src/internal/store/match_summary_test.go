package store

import (
	"errors"
	"testing"
	"time"
)

// TestGetMatchSummaryMatchesList: GetMatchSummary must return EXACTLY the
// row ListMatches returns for that id (same projection, same joins) — the
// single-match read exists so callers stop listing the whole library.
func TestGetMatchSummaryMatchesList(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/sum.dem", "sha-summary", time.Now())

	list, err := s.ListMatches("", "", false)
	if err != nil {
		t.Fatalf("ListMatches: %v", err)
	}
	var fromList bool
	for _, m := range list {
		if m.ID != id {
			continue
		}
		fromList = true
		one, err := s.GetMatchSummary(id)
		if err != nil {
			t.Fatalf("GetMatchSummary: %v", err)
		}
		if one.ID != m.ID || one.Path != m.Path || one.Map != m.Map || one.Size != m.Size ||
			one.ScoreCT != m.ScoreCT || one.ScoreT != m.ScoreT || one.CTName != m.CTName ||
			one.TName != m.TName || one.RealRounds != m.RealRounds || one.DurationS != m.DurationS ||
			one.Status != m.Status || one.Error != m.Error || one.SHA256 != m.SHA256 ||
			!one.ExtractedAt.Equal(m.ExtractedAt) {
			t.Errorf("GetMatchSummary = %+v\n            list row = %+v", one, m)
		}
	}
	if !fromList {
		t.Fatal("fixture match missing from ListMatches")
	}
	if _, err := s.GetMatchSummary(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetMatchSummary(missing) err = %v, want ErrNotFound", err)
	}
}

// TestGetTeamNamesMatchesList: the two names come from the same teams join
// ListMatches uses (empty strings when the extract recorded none).
func TestGetTeamNamesMatchesList(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/teams.dem", "sha-team-names", time.Now())

	list, err := s.ListMatches("", "", false)
	if err != nil {
		t.Fatalf("ListMatches: %v", err)
	}
	for _, m := range list {
		if m.ID != id {
			continue
		}
		ct, tn, err := s.GetTeamNames(id)
		if err != nil {
			t.Fatalf("GetTeamNames: %v", err)
		}
		if ct != m.CTName || tn != m.TName {
			t.Errorf("GetTeamNames = %q/%q, list row = %q/%q", ct, tn, m.CTName, m.TName)
		}
	}
	if _, _, err := s.GetTeamNames(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetTeamNames(missing) err = %v, want ErrNotFound", err)
	}
}

// TestGetMatchTeamNames: the match header's display names — the clan name
// the extract recorded wins, else `team_<captain>` from team_captains (the
// ingest-time pick), else "" — the caller's neutral Team 1/Team 2 (never a
// guess). GetTeamNames stays the RAW clan read underneath it, so a caller
// that wants the clan alone still gets it.
func TestGetMatchTeamNames(t *testing.T) {
	s := openMem(t)

	// Clan recorded → the clan name, and the raw read agrees.
	clan := saveTestMatch(t, s, "/d/match-names.dem", "sha-match-names", time.Now())
	m, err := s.GetMatch(clan)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.CTName != "alpha" || m.TName != "beta" {
		t.Errorf("GetMatch (clan) = %q/%q, want alpha/beta", m.CTName, m.TName)
	}
	if ct, tn, err := s.GetTeamNames(clan); err != nil || ct != "alpha" || tn != "beta" {
		t.Errorf("GetTeamNames = %q/%q, %v; want alpha/beta (the raw clan read)", ct, tn, err)
	}

	// Clan-less → `team_<captain>` per side; the raw clan read stays "".
	idB, err := s.CreateMatchRow("/d/match-captain.dem", "sha-match-captain", 21)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-match-captain", time.Now())
	em.Teams[0].Name, em.Teams[1].Name = "", ""
	em.Players[0].Name, em.Players[1].Name = "alice", "bob"
	if err := s.SaveExtracted(idB, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	mB, err := s.GetMatch(idB)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if mB.CTName != "team_alice" || mB.TName != "team_bob" {
		t.Errorf("GetMatch (captain) = %q/%q, want team_alice/team_bob", mB.CTName, mB.TName)
	}
	if ct, tn, err := s.GetTeamNames(idB); err != nil || ct != "" || tn != "" {
		t.Errorf("GetTeamNames = %q/%q, %v; want the raw clan read empty", ct, tn, err)
	}

	// Never extracted → no clan, no captains: "" on both sides, no error.
	idC, err := s.CreateMatchRow("/d/match-bare.dem", "sha-match-bare", 22)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	mC, err := s.GetMatch(idC)
	if err != nil {
		t.Fatalf("GetMatch (bare): %v", err)
	}
	if mC.CTName != "" || mC.TName != "" {
		t.Errorf("GetMatch (bare) = %q/%q, want empty (the neutral fallback)", mC.CTName, mC.TName)
	}
}
