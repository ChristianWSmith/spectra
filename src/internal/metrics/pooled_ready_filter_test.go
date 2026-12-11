package metrics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Only ready matches count, in every pool (owner ruling). A match that leaves
// the ready pool — a reprocess that fails, a restart repair — keeps its
// extracted rows, so a pooled read without the ready predicate counts rows the
// map reads (map_matches / map_rounds) and the compute pool (ReadyMatchIDs*)
// exclude: two numbers on one screen that disagree, and a value that moves
// under an unrelated bump. These fixtures give one player one counted round in
// two ready matches of one official map, so every pooled read of that map and
// that player counts the same set of matches the reference reads do.
const pooledReadyFixtures = `
INSERT INTO matches (id, path, sha256, size, map, status) VALUES
 (910, '/seed/pool910.dem', 'pool910', 1, 'de_nuke', 'ready'),
 (911, '/seed/pool911.dem', 'pool911', 1, 'de_nuke', 'ready');
INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES
 (910, '76561198000000910', 'poolp', 0, 'ct'),
 (911, '76561198000000910', 'poolp', 0, 'ct');
INSERT INTO player_stats (match_id, steam_id, side, name, won, map) VALUES
 (910, '76561198000000910', 'ct', 'poolp', 1, 'de_nuke'),
 (911, '76561198000000910', 'ct', 'poolp', 1, 'de_nuke');
INSERT INTO rounds (match_id, number, winner, reason, start_tick, end_tick) VALUES
 (910, 1, 'ct', 'elimination', 0, 640),
 (911, 1, 'ct', 'elimination', 0, 640);
`

const (
	pooledReadyMatchA = 910
	pooledReadyMatchB = 911
	pooledReadyMap    = "de_nuke"
	pooledReadySteam  = "76561198000000910"
)

// pooledUpstreamExpr is the match-grain upstream every pooled reader below
// sums through metric('…'): one row per player of the bound match. It reads
// player_stats, an analysis table, so a rule edit reaches its rows (and,
// through metric_deps, its dependents) the way it reaches a real builtin.
const pooledUpstreamExpr = "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 AS value" +
	" FROM player_stats ps WHERE ps.match_id = :match_id"

// pooledScalar is one stored row's value, failing on a missing or NULL row: a
// pooled read that serves nothing (stranded behind) is a failure here, not a 0.
func pooledScalar(t *testing.T, rows []models.MetricValue, what string) float64 {
	t.Helper()
	if len(rows) != 1 {
		t.Fatalf("%s: served %d rows, want 1", what, len(rows))
	}
	if rows[0].Value == nil {
		t.Fatalf("%s: served a NULL value (behind, never recomputed)", what)
	}
	return *rows[0].Value
}

// TestPooledReferencesCountOnlyReadyMatches: a pooled map read and a pooled
// career read built on a metric('…') reference count exactly the matches
// map_matches and map_rounds count. Flipping a match out of ready removes it
// from all of them at once; a whole bump (a rule edit) leaves the value where
// it was instead of moving it; a match that is being reprocessed stays out
// until it finishes, and counts again when it is ready.
func TestPooledReferencesCountOnlyReadyMatches(t *testing.T) {
	st := seededStoreWith(t, pooledReadyFixtures)
	InstallReadGate(st)
	stampMatchAnalyzed(t, st, pooledReadyMatchA)
	stampMatchAnalyzed(t, st, pooledReadyMatchB)

	lazyDependentMetric(t, st, "pooled_ready_match_rows", pooledUpstreamExpr, nil)
	deps := []string{"pooled_ready_match_rows"}
	mapSum := lazyDependentMetric(t, st, "pooled_ready_map_sum",
		"SELECT '' AS subject_key, '' AS dim, SUM(value) AS value FROM metric('pooled_ready_match_rows') WHERE :map_name <> ''", deps)
	mapCount := lazyDependentMetric(t, st, "pooled_ready_map_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM metric('pooled_ready_match_rows') WHERE :map_name <> ''", deps)
	careerSum := lazyDependentMetric(t, st, "pooled_ready_career_sum",
		"SELECT :steam_id AS subject_key, '' AS dim, SUM(value) AS value FROM metric('pooled_ready_match_rows')", deps)
	mapMatches := lazyMetricID(t, st, "map_matches")
	mapRounds := lazyMetricID(t, st, "map_rounds")

	readMap := func(id int64, name string) float64 {
		t.Helper()
		rows, err := st.GetMetricValuesForMap(pooledReadyMap, []int64{id})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForMap: %v", name, err)
		}
		return pooledScalar(t, rows, name)
	}
	readCareer := func(id int64, name string) float64 {
		t.Helper()
		rows, err := st.GetMetricValuesForPlayer(pooledReadySteam, []int64{id})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForPlayer: %v", name, err)
		}
		return pooledScalar(t, rows, name)
	}
	// The four pooled reads plus the two ready-only reference reads of the
	// same map: one number, or the screen disagrees with itself.
	assertAll := func(stage string, want float64) {
		t.Helper()
		for _, c := range []struct {
			name string
			got  float64
		}{
			{"pooled_ready_map_sum", readMap(mapSum, "pooled_ready_map_sum")},
			{"pooled_ready_map_count", readMap(mapCount, "pooled_ready_map_count")},
			{"pooled_ready_career_sum", readCareer(careerSum, "pooled_ready_career_sum")},
			{"map_matches", readMap(mapMatches, "map_matches")},
			{"map_rounds", readMap(mapRounds, "map_rounds")},
		} {
			if c.got != want {
				t.Errorf("%s: %s = %v, want %v", stage, c.name, c.got, want)
			}
		}
	}

	// Both matches ready: every pool counts both (the over-filter guard — the
	// ready predicate must not exclude a match that belongs).
	assertAll("both matches ready", 2)

	// The match leaves the ready pool; its rows stay. Every pooled read drops
	// it at once, in step with map_matches and map_rounds.
	if err := st.SetMatchStatus(pooledReadyMatchB, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	assertAll("one match failed", 1)

	// The whole bump: a rule edit marks the upstream's rows (an analysis
	// table) and, through metric_deps, the pooled readers behind. The
	// non-ready match's upstream unit is never enumerated for recompute (the
	// compute pool is ready-only), so the reference would serve a stale or
	// NULL row for it — the pooled value must not move, and must not be left
	// behind either.
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := st.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	cfg.TradeWindowS = cfg.TradeWindowS + 1
	cfg.RuleVersion = cfg.RuleVersion + 1
	if _, _, err := st.SetConfig(cfg, loadouts); err != nil {
		t.Fatalf("SetConfig (rule edit): %v", err)
	}
	// The rule edit's analysis re-run re-stamps the READY match only; a match
	// outside the ready pool is never re-analyzed, so its unit stays behind —
	// which is exactly why its rows must be filtered out rather than served.
	stampMatchAnalyzed(t, st, pooledReadyMatchA)
	assertAll("after a rule edit", 1)
	upRow, err := st.GetMetricByName("pooled_ready_match_rows")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	if fresh, err := st.UnitFresh(upRow.ID, upRow.Version, []string{"player_stats"},
		cfg.RuleVersion, store.RawScope{MatchID: pooledReadyMatchB}); err != nil {
		t.Fatalf("UnitFresh: %v", err)
	} else if fresh {
		t.Errorf("the failed match's upstream unit recomputed; the compute pool is ready-only")
	}

	// The accepted cost, stated: a match being reprocessed disappears from
	// career and map pools until it finishes.
	if err := st.SetMatchStatus(pooledReadyMatchB, models.StatusParsing, ""); err != nil {
		t.Fatalf("SetMatchStatus(parsing): %v", err)
	}
	assertAll("one match reprocessing", 1)

	// …and counts again the moment it is ready: the predicate excludes
	// nothing that belongs.
	stampMatchAnalyzed(t, st, pooledReadyMatchB)
	if err := st.SetMatchStatus(pooledReadyMatchB, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	assertAll("the match finished", 2)
}

// A RAW pooled seed — a career statement that folds match-keyed tables itself,
// with no metric('…') fold for refScopeSQL to filter — carries the predicate
// itself ({{READY_COND:alias}}). This fixture gives one player one round per
// match, both sides fully bought (role "even"), one round won and one lost, so
// career_role_win_rate reads 1 ÷ 2 = 0.5 over the two ready matches and
// career_role_rounds reads 2.
const rawPoolReadyFixtures = `
INSERT INTO matches (id, path, sha256, size, map, status) VALUES
 (920, '/seed/pool920.dem', 'pool920', 1, 'de_nuke', 'ready'),
 (921, '/seed/pool921.dem', 'pool921', 1, 'de_nuke', 'ready');
INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES
 (920, '76561198000000920', 'poolp', 0, 'ct'),
 (921, '76561198000000920', 'poolp', 0, 'ct');
INSERT INTO player_stats (match_id, steam_id, side, name, won, map) VALUES
 (920, '76561198000000920', 'ct', 'poolp', 1, 'de_nuke'),
 (921, '76561198000000920', 'ct', 'poolp', 0, 'de_nuke');
INSERT INTO rounds (match_id, number, winner, reason, start_tick, end_tick) VALUES
 (920, 1, 'ct', 'elimination', 0, 640),
 (921, 1, 't', 'elimination', 0, 640);
INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES
 (920, 1, '76561198000000920', 'ct'),
 (921, 1, '76561198000000920', 'ct');
INSERT INTO round_side_classes (match_id, round, side, class, why, team) VALUES
 (920, 1, 'ct', 'full', '', 'ct'), (920, 1, 't', 'full', '', 't'),
 (921, 1, 'ct', 'full', '', 'ct'), (921, 1, 't', 'full', '', 't');
`

const rawPoolReadySteam = "76561198000000920"

// rawPoolTeammateFixtures extends rawPoolReadyFixtures for the `_without`
// ratio: a third ready match the player WON, and a partner (Q) present only
// in the FIRST match. The player's rounds are then 920 won, 921 lost, 922
// won — and the rounds WITHOUT Q are 921 (lost) plus 922 (won) = 0.5, which
// becomes just 922 = 1.0 when 921 leaves the ready pool. Q must not cover
// every remaining round: `(tot.w − wt.w) ÷ (tot.n − wt.n)` is NULL when the
// partner is in all of them, which would test nothing.
const rawPoolTeammateFixtures = `
INSERT INTO matches (id, path, sha256, size, map, status) VALUES
 (922, '/seed/pool922.dem', 'pool922', 1, 'de_nuke', 'ready');
INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES
 (920, '76561198000000921', 'poolq', 0, 'ct');
INSERT INTO rounds (match_id, number, winner, reason, start_tick, end_tick) VALUES
 (922, 1, 'ct', 'elimination', 0, 640);
INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES
 (920, 1, '76561198000000921', 'ct'),
 (922, 1, '76561198000000920', 'ct');
`

// TestRawPooledCareerSeedsCountOnlyReadyMatches: a career seed that pools over
// match-keyed raw tables counts exactly the matches map_matches counts. The
// ratio seed is the sharp case — career_role_win_rate's numerator (rounds
// won) and denominator (rounds played) are both rows of the same CTE, so the
// predicate has to move them TOGETHER: 1 ÷ 2 over two ready matches becomes
// 1 ÷ 1 when the lost match leaves the pool (a filtered numerator over an
// unfiltered denominator would leave it at 0.5; an unfiltered numerator over
// a filtered denominator would read 0).
func TestRawPooledCareerSeedsCountOnlyReadyMatches(t *testing.T) {
	st := seededStoreWith(t, rawPoolReadyFixtures)
	InstallReadGate(st)
	stampMatchAnalyzed(t, st, 920)
	stampMatchAnalyzed(t, st, 921)

	roundsID := lazyMetricID(t, st, "career_role_rounds")
	winRateID := lazyMetricID(t, st, "career_role_win_rate")

	read := func(id int64, name string) float64 {
		t.Helper()
		rows, err := st.GetMetricValuesForPlayer(rawPoolReadySteam, []int64{id})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForPlayer: %v", name, err)
		}
		return pooledScalar(t, rows, name)
	}
	assertBoth := func(stage string, wantRounds, wantRate float64) {
		t.Helper()
		if got := read(roundsID, "career_role_rounds"); got != wantRounds {
			t.Errorf("%s: career_role_rounds = %v, want %v", stage, got, wantRounds)
		}
		if got := read(winRateID, "career_role_win_rate"); got != wantRate {
			t.Errorf("%s: career_role_win_rate = %v, want %v (numerator and denominator together)", stage, got, wantRate)
		}
	}

	// Both matches ready: the over-filter guard — the predicate excludes
	// nothing that belongs (2 rounds, 1 won ÷ 2 played).
	assertBoth("both matches ready", 2, 0.5)

	// The lost match leaves the ready pool; its rows stay. Both the count and
	// the rate drop to the one remaining round — and the rate rises to 1.0,
	// which only happens if numerator and denominator moved together.
	if err := st.SetMatchStatus(921, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	assertBoth("one match failed", 1, 1.0)

	// …and both count again the moment it is ready.
	stampMatchAnalyzed(t, st, 921)
	if err := st.SetMatchStatus(921, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	assertBoth("the match finished", 2, 0.5)

	// The `_without` shape — (tot.w − wt.w) ÷ (tot.n − wt.n) — is the
	// sharpest ratio: numerator and denominator are two sides of one
	// fraction, so a pool that moves only one of them reads 0.5 where the
	// truth is 1.0 (and a denominator left behind divides by a stale count).
	// Its fixture gives the player three rounds (920 won, 921 lost, 922
	// won) with a partner present only in 920: rounds WITHOUT the partner
	// are 921 + 922 = 1 won of 2 (0.5), and become 922 alone = 1 of 1
	// (1.0) when the lost match leaves the pool — a value that only moves
	// if tot and wt moved together.
	st2 := seededStoreWith(t, rawPoolReadyFixtures+rawPoolTeammateFixtures)
	InstallReadGate(st2)
	stampMatchAnalyzed(t, st2, 920)
	stampMatchAnalyzed(t, st2, 921)
	stampMatchAnalyzed(t, st2, 922)
	withoutID := lazyMetricID(t, st2, "career_teammate_win_without")
	readWithout := func(stage string) float64 {
		t.Helper()
		rows, err := st2.GetMetricValuesForPlayer(rawPoolReadySteam, []int64{withoutID})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForPlayer: %v", stage, err)
		}
		return pooledScalar(t, rows, "career_teammate_win_without")
	}
	if got := readWithout("both matches ready"); got != 0.5 {
		t.Errorf("career_teammate_win_without (all ready) = %v, want 0.5", got)
	}
	if err := st2.SetMatchStatus(921, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	if got := readWithout("one match failed"); got != 1.0 {
		t.Errorf("career_teammate_win_without (one match failed) = %v, want 1.0 — numerator and denominator together", got)
	}
	stampMatchAnalyzed(t, st2, 921)
	if err := st2.SetMatchStatus(921, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	if got := readWithout("the match finished"); got != 0.5 {
		t.Errorf("career_teammate_win_without (back to ready) = %v, want 0.5 — the predicate excludes nothing that belongs", got)
	}
}

// A career unit whose player has NO ready match left must still recompute
// when the metric already holds rows for that subject. The gate enumerates a
// player's ready matches and, with none, has no unit to compute — so a row
// the status flip marked behind would serve the pending state until that
// player's NEXT ready match. Rows that exist mean the subject was computed
// once while a match was ready; the recompute moves them to the pool's
// honest answer instead of leaving them behind forever. A subject that never
// computed and has no ready match still gets no unit: there is nothing to
// move.
func TestCareerUnitRecomputesAfterLastReadyMatchLeaves(t *testing.T) {
	st := seededStoreWith(t, rawPoolReadyFixtures)
	InstallReadGate(st)
	stampMatchAnalyzed(t, st, 920)
	stampMatchAnalyzed(t, st, 921)
	count := lazyDependentMetric(t, st, "career_player_rows",
		"SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM players WHERE steam_id = :steam_id", nil)
	read := func(stage string) {
		t.Helper()
		rows, err := st.GetMetricValuesForPlayer(rawPoolReadySteam, []int64{count})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForPlayer: %v", stage, err)
		}
		if len(rows) != 1 {
			t.Fatalf("%s: served %d rows, want 1", stage, len(rows))
		}
	}
	fresh := func(stage string) bool {
		t.Helper()
		m, err := st.GetMetricByName("career_player_rows")
		if err != nil {
			t.Fatalf("%s: GetMetricByName: %v", stage, err)
		}
		cfg, err := st.GetConfig()
		if err != nil {
			t.Fatalf("%s: GetConfig: %v", stage, err)
		}
		ok, err := st.UnitFresh(m.ID, m.Version, m.Touched, cfg.RuleVersion,
			store.RawScope{SteamID: rawPoolReadySteam})
		if err != nil {
			t.Fatalf("%s: UnitFresh: %v", stage, err)
		}
		return ok
	}

	read("both matches ready")
	if !fresh("both matches ready") {
		t.Fatalf("the first read left the career unit behind, want fresh")
	}
	// Both of the player's matches leave the ready pool: the flip marks the
	// career row behind, and no ready match remains to enumerate as a unit.
	if err := st.SetMatchStatus(920, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(920): %v", err)
	}
	if err := st.SetMatchStatus(921, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(921): %v", err)
	}
	if fresh("after the flips, before the read") {
		t.Fatalf("the flips did not mark the career row behind; the pin would prove nothing")
	}
	// The read must recompute it: with rows already stored for this subject,
	// the unit exists even though the ready pool is empty.
	read("zero ready matches")
	if !fresh("zero ready matches") {
		t.Errorf("the career unit stayed behind with no ready match; it never clears")
	}
}
