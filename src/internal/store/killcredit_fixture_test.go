package store

import "testing"

// insertKillCredit writes one kill_credit row by hand for a store-internal fixture.
// The store package cannot call analytics.KillCredit (analytics imports store), so
// each fixture states the flags its kill events earn under the rule (killCreditOf):
// counts/team/death/leaver are 0 or 1, assist is "" or "plain" or "flash".
func insertKillCredit(t *testing.T, s *Store, matchID int64, seq, counts, team, death, leaver int, assist string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, seq, counts, team, death, leaver, assist); err != nil {
		t.Fatalf("seed kill_credit seq %d: %v", seq, err)
	}
}
