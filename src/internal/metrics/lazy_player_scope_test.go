package metrics

import "testing"

// TestLazyPlayerReadScopedToBoundPlayer: a career read bound to one steam id
// computes ONLY that player's unit. The other player's rows are never stored
// and never served, so a profile cell never computes the whole library.
func TestLazyPlayerReadScopedToBoundPlayer(t *testing.T) {
	st := seededStore(t)
	g := InstallReadGate(st)
	calls := countRuns(g)

	players, err := st.ReadyHumanSteamIDs()
	if err != nil {
		t.Fatalf("ReadyHumanSteamIDs: %v", err)
	}
	if len(players) < 2 {
		t.Fatalf("seed has %d ready humans, want at least 2", len(players))
	}
	bound, other := players[0], players[1]
	id := lazyDependentMetric(t, st, "lazy_player_games",
		"SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM player_stats WHERE steam_id = :steam_id",
		nil)

	rows, err := st.GetMetricValuesForPlayer(bound, []int64{id})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer(%s): %v", bound, err)
	}
	if len(rows) != 1 {
		t.Fatalf("player read served %d rows, want 1 (the bound player)", len(rows))
	}
	if rows[0].SubjectKey != bound {
		t.Errorf("served subject %q, want the bound player %q", rows[0].SubjectKey, bound)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("RunRaw calls = %d, want 1 (only the bound player's unit)", got)
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND match_id = 0 AND subject_key <> ?`, id, bound); n != "0" {
		t.Errorf("other players' career rows stored = %s, want 0", n)
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_values WHERE metric_id = ? AND match_id = 0 AND subject_key = ?`, id, other); n != "0" {
		t.Errorf("the other player's career row stored = %s, want 0", n)
	}
	if n := lazyCount(t, st, `SELECT COUNT(*) FROM metric_runs WHERE metric_id = ?`, id); n != "1" {
		t.Errorf("metric_runs rows = %s, want 1 (one unit computed)", n)
	}
}
