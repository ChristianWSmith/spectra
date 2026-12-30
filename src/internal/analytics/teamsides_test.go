package analytics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// teamSidesRounds builds n dense counted rounds with the given winners (sides).
func teamSidesRounds(winners []string) []RoundInfo {
	out := make([]RoundInfo, len(winners))
	for i, w := range winners {
		out[i] = RoundInfo{Number: i + 1, Winner: w}
	}
	return out
}

// TestTeamSidesWinnerTeams: the derivation stores the winner team of each round and of the
// match. One switch (after counted round 12, index 12) means the team that finishes CT started on
// T: before the switch side ct is the final-T team, after it side ct is the final-CT team. A round
// with no winner, and a tie, store an empty key.
func TestTeamSidesWinnerTeams(t *testing.T) {
	winners := make([]string, 14)
	for i := range winners {
		winners[i] = "ct"
	}
	winners[5] = "t"   // before the switch: side t is team t
	winners[12] = "ct" // after the switch: side ct is team t
	winners[13] = ""   // no winner
	rounds := teamSidesRounds(winners)

	ts := TeamSides(rounds, nil, nil, nil, 1, 7, 6, 24)
	if ts.Rows.MatchWinnerTeam != "ct" {
		t.Errorf("match winner_team = %q, want ct (7-6)", ts.Rows.MatchWinnerTeam)
	}
	want := []string{"t", "t", "t", "t", "t", "ct", "t", "t", "t", "t", "t", "t", "ct", ""}
	for i, r := range ts.Rows.RoundWinners {
		if r.Team != want[i] {
			t.Errorf("round %d winner_team = %q, want %q", r.Round, r.Team, want[i])
		}
	}
	if got := TeamSides(rounds, nil, nil, nil, 1, 3, 9, 24).Rows.MatchWinnerTeam; got != "t" {
		t.Errorf("match winner_team = %q, want t (3-9)", got)
	}
	if got := TeamSides(rounds, nil, nil, nil, 1, 6, 6, 24).Rows.MatchWinnerTeam; got != "" {
		t.Errorf("tied match winner_team = %q, want empty", got)
	}
}

// TestTeamSidesFlipsAndSideTeams: the switch indexes are the rules cadence (12, then 27, 30 …
// while overtime ties), and a side's team flips at each switch. A side with no recorded
// side, or a round no stored round carries, has no team.
func TestTeamSidesFlipsAndSideTeams(t *testing.T) {
	rounds := teamSidesRounds(make([]string, 24))
	ts := TeamSides(rounds, []models.RoundEconomyView{
		{Round: 1, Side: "ct"}, {Round: 13, Side: "ct"}, {Round: 99, Side: "ct"},
	}, nil, nil, 1, 13, 10, 24)
	if len(ts.Flips) != 1 || ts.Flips[0] != 12 {
		t.Fatalf("flips = %v, want [12]", ts.Flips)
	}
	if got := ts.SideTeam(1, "ct"); got != "t" {
		t.Errorf("round 1 ct team = %q, want t (the team that finished t)", got)
	}
	if got := ts.SideTeam(13, "ct"); got != "ct" {
		t.Errorf("round 13 ct team = %q, want ct", got)
	}
	if got := ts.SideTeam(1, ""); got != "" {
		t.Errorf("unknown side team = %q, want empty", got)
	}
	if got := ts.SideTeam(99, "ct"); got != "" {
		t.Errorf("round with no stored round team = %q, want empty", got)
	}
}

// TestTeamSidesUnknownRegulationDerivesNoTeams: with mp_maxrounds unknown (reg 0) the derivation
// places no switch and gives no side a team, rather than assuming the golden 24.
func TestTeamSidesUnknownRegulationDerivesNoTeams(t *testing.T) {
	rounds := teamSidesRounds(make([]string, 24))
	ts := TeamSides(rounds, []models.RoundEconomyView{{Round: 1, Side: "ct"}}, nil, nil, 1, 13, 10, 0)
	if len(ts.Flips) != 0 {
		t.Errorf("flips = %v, want none for an unknown regulation length", ts.Flips)
	}
	if got := ts.SideTeam(1, "ct"); got != "" {
		t.Errorf("round 1 ct team = %q, want empty (unknown, not guessed)", got)
	}
}
