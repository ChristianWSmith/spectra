package metrics

import "testing"

// teammate_matches known answer, on the DESIGN 4.11 and 4.12 team fixture
// (teammate_metrics_test.go; subject S = teamSubject).
//
// Hand derivation. A match counts for a partner when S and that partner share
// a side in at least one round of the match. A match counts once, however many
// rounds it shares. Bots are never partners.
//
//	match 1: S ct every round (1-40). A ct in rounds 1-30 and t in 31-40, so A
//	         shares S's side in rounds 1-30: together in match 1.
//	         C, D t every round: never on S's side. Bot B excluded.
//	match 2: S t every round (1-30). A t in rounds 1-10 and ct in 11-30, so A
//	         shares S's side in rounds 1-10: together in match 2 (counted once,
//	         not once per round). C, D ct every round: never together.
//	match 3: S ct every round (1-10). A ct every round and E (human) ct every
//	         round: both together in match 3. C and bot Z are t: never together.
//
// Expected: A = 3 matches (1, 2, 3); E = 1 match (3). C and D have no row
// (they never shared a side with S), and the bot B and Z have no row.
func TestTeammateMatchesCountsSharedMatches(t *testing.T) {
	st := teamFixtureStore(t)
	wantTeamValues(t, "career_teammate_matches", runTeamSeed(t, st, "career_teammate_matches"), map[string]*float64{
		teamA: fp(3),
		teamE: fp(1),
	})
}
