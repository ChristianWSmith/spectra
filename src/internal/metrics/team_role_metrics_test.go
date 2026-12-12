package metrics

import "testing"

// teamRoleExtraSQL adds round 4 to the match round fixture: both teams bought force, ct won
// (an even round). With matchRoundExtraSQL's rounds 1 and 2 (round 3 has no classes, so it is
// in no role) each team holds one round in each role:
//
//	round  ct (team ct)   t (team t)     winner_team
//	1      eco  underdog  full favorite  t
//	2      force favorite eco underdog   ct
//	4      force even     force even     ct
//
// So ct: favorite 1 round won 1, underdog 1 won 0, even 1 won 1; t: favorite 1 won 1, underdog 1
// won 0, even 1 won 0.
const teamRoleExtraSQL = `
INSERT INTO rounds (match_id, number, winner, winner_team) VALUES (1, 4, 'ct', 'ct');
INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, 4, 'ct', 'force', 'ct'), (1, 4, 't', 'force', 't');
` + fixtureVerdictSQL

// TestTeamRoleMetrics pins the team-keyed favourite, underdog and even win rates and round counts
// (team_role_win_rate, team_role_rounds): subject = the team's final side, dim = role.
func TestTeamRoleMetrics(t *testing.T) {
	st := matchRoundStoreWith(t, teamRoleExtraSQL)
	rate := runMatchRoundMetric(t, st, "team_role_win_rate")
	checkMatchRoundValues(t, "team_role_win_rate", rate, map[string]any{
		"ct|favorite": 1.0,
		"ct|underdog": 0.0,
		"ct|even":     1.0,
		"t|favorite":  1.0,
		"t|underdog":  0.0,
		"t|even":      0.0,
	})
	rounds := runMatchRoundMetric(t, st, "team_role_rounds")
	checkMatchRoundValues(t, "team_role_rounds", rounds, map[string]any{
		"ct|favorite": int64(1),
		"ct|underdog": int64(1),
		"ct|even":     int64(1),
		"t|favorite":  int64(1),
		"t|underdog":  int64(1),
		"t|even":      int64(1),
	})
}
