package extract

import "testing"

// TestBuildStampsWinnerTeams: the ingest stamps the winner keys once. The
// match winner is the team that scored more (ct/t = the side each team
// finished on); a tie stamps ”. Each round's winner_team is the team
// behind the winning side through rules.TeamKeyAt. One switch (after
// counted round 12, index 12) means the team that finishes CT started on T:
// before the switch side ct is the final-T team, after it side ct is the
// final-CT team. A round with no winner stamps ”.
func TestBuildStampsWinnerTeams(t *testing.T) {
	build := func(winners []string, switches, ct, tt int) (string, []string) {
		a := newAgg()
		for i, w := range winners {
			a.rounds = append(a.rounds, roundInfo{number: i + 1, winner: w})
		}
		a.sideSwitches = switches
		a.ctTeam.score = ct
		a.tTeam.score = tt
		out := a.build()
		got := make([]string, len(out.Rounds))
		for i, r := range out.Rounds {
			got[i] = r.WinnerTeam
		}
		return out.Match.WinnerTeam, got
	}

	winners := make([]string, 14)
	for i := range winners {
		winners[i] = "ct"
	}
	winners[5] = "t"   // before the switch: side t is team t
	winners[12] = "ct" // after the switch: side ct is team t
	winners[13] = ""   // no winner
	matchWin, rounds := build(winners, 1, 7, 6)
	if matchWin != "ct" {
		t.Errorf("match winner_team = %q, want ct (7-6)", matchWin)
	}
	want := []string{"t", "t", "t", "t", "t", "ct", "t", "t", "t", "t", "t", "t", "ct", ""}
	for i := range want {
		if rounds[i] != want[i] {
			t.Errorf("round %d winner_team = %q, want %q", i+1, rounds[i], want[i])
		}
	}

	if matchWin, _ := build(winners, 1, 3, 9); matchWin != "t" {
		t.Errorf("match winner_team = %q, want t (3-9)", matchWin)
	}
	if matchWin, _ := build(winners, 1, 6, 6); matchWin != "" {
		t.Errorf("tied match winner_team = %q, want empty", matchWin)
	}
}
