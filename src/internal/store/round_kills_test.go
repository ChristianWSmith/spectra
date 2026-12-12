package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestRoundKillsNullUnanalyzed pins the missing-is-null rule for a round's
// kill count: a match with no kill_credit rows (not analyzed) reports every
// round's Kills as nil (a dash), never 0, even though its rounds carry kill
// events.
func TestRoundKillsNullUnanalyzed(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/rk-null.dem", "sha-rk-null", time.Now())
	em := testExtracted("sha-rk-null", time.Now())
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", StartTick: 50, EndTick: 100},
		{Number: 2, Winner: "t", StartTick: 150, EndTick: 200},
	}
	em.Events = []models.Event{
		{Seq: 0, Tick: 60, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		{Seq: 1, Tick: 70, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rounds := mustRounds(t, s, id)
	if len(rounds) != 2 {
		t.Fatalf("GetRounds len = %d, want 2", len(rounds))
	}
	for _, r := range rounds {
		if r.Kills != nil {
			t.Errorf("round %d of an unanalyzed match: Kills = %d, want nil", r.Number, *r.Kills)
		}
	}
}

// TestRoundKillsAnalyzed pins the analyzed side: once a match has kill_credit
// rows, each round's Kills is its counted kills, and a round with none is a
// real 0 (a non-nil pointer), not a dash.
func TestRoundKillsAnalyzed(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/rk-an.dem", "sha-rk-an", time.Now())
	em := testExtracted("sha-rk-an", time.Now())
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", StartTick: 50, EndTick: 100},
		{Number: 2, Winner: "t", StartTick: 150, EndTick: 200},
	}
	em.Events = []models.Event{
		{Seq: 0, Tick: 60, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		{Seq: 1, Tick: 70, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		{Seq: 2, Tick: 160, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	insertKillCredit(t, s, id, 0, 1, 0, 1, 0, "")
	insertKillCredit(t, s, id, 1, 0, 0, 1, 0, "") // a kill event that earns no credit
	insertKillCredit(t, s, id, 2, 0, 0, 1, 0, "")

	rounds := mustRounds(t, s, id)
	if len(rounds) != 2 {
		t.Fatalf("GetRounds len = %d, want 2", len(rounds))
	}
	if r := rounds[0]; r.Kills == nil || *r.Kills != 1 {
		t.Errorf("round 1 Kills = %v, want 1", r.Kills)
	}
	if r := rounds[1]; r.Kills == nil || *r.Kills != 0 {
		t.Errorf("round 2 Kills = %v, want a stored 0", r.Kills)
	}
}
