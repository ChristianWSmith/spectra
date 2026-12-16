package metrics

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The round-grain scoreline, kill total, credited kill count and side money
// mean (2026-11-28: the Match round detail reads them as metrics, never a view
// aggregate; 2026-12-14: the Rounds tab's Kills column and the report's Rounds
// table read round_counted_kills). Each statement runs through the sweep's own
// unit on the synthetic corpus and every stored (match, round) value is compared
// with an independent oracle written directly against the rounds, events and
// round_economy tables.

// roundTeamsSQL stamps every synthetic (round, side) with its team (rows the seed lacks are added): the team that finished CT
// keeps CT through round 12 and plays T from round 13 (the halftime swap), so the side and the
// team scores differ from round 13 on. The oracle below applies the same rule independently.
const roundTeamsSQL = `
-- rounds.winner_team (written by the TeamSides derivation in production) follows the same rule: the winning side's team.
UPDATE rounds SET winner_team = CASE WHEN winner = 'ct' THEN CASE WHEN number <= 12 THEN 'ct' ELSE 't' END WHEN winner = 't' THEN CASE WHEN number <= 12 THEN 't' ELSE 'ct' END ELSE '' END WHERE true;
INSERT INTO round_side_classes (match_id, round, side, class, team)
SELECT match_id, number, 'ct', '', CASE WHEN number <= 12 THEN 'ct' ELSE 't' END FROM rounds WHERE true
ON CONFLICT (match_id, round, side) DO UPDATE SET team = excluded.team;
INSERT INTO round_side_classes (match_id, round, side, class, team)
SELECT match_id, number, 't', '', CASE WHEN number <= 12 THEN 't' ELSE 'ct' END FROM rounds WHERE true
ON CONFLICT (match_id, round, side) DO UPDATE SET team = excluded.team;
`

// oracleTeamScore is the team scoreline through round r of one match, from the rounds'
// winners and the halftime rule above: each winning side's team wins the round.
func oracleTeamScore(t *testing.T, st *store.Store, matchID int64, round int) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT number, winner FROM rounds WHERE match_id = ? AND number >= 1 AND number <= ? ORDER BY number`,
		[]any{matchID, round}, 100, 5000)
	if err != nil {
		t.Fatalf("oracle rounds (match %d round %d): %v", matchID, round, err)
	}
	want := map[string]float64{"ct": 0, "t": 0}
	for _, r := range res.Rows {
		n := int(toFloat(r[0]))
		w, _ := r[1].(string)
		if w != "ct" && w != "t" {
			continue
		}
		team := w
		if n > 12 {
			team = map[string]string{"ct": "t", "t": "ct"}[w]
		}
		want[team]++
	}
	return want
}

func TestRoundScoreThroughMatchesOracle(t *testing.T) {
	st := seededStoreWith(t, roundTeamsSQL)
	m, err := st.GetMetricByName("raw_round_score_through")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	stores, err := runRawMetric(t.Context(), st, m)
	if err := finishRawStores(t.Context(), st, stores, err); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	checked, swapped := 0, false
	for _, k := range keys {
		want := oracleTeamScore(t, st, k.MatchID, k.Round)
		stored, err := st.RunReadOnly(
			`SELECT subject_key, value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
			[]any{m.ID, k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("read stored (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		if len(stored.Rows) != 2 {
			t.Fatalf("match %d round %d: %d stored rows, want 2 (ct and t)", k.MatchID, k.Round, len(stored.Rows))
		}
		for _, r := range stored.Rows {
			team, _ := r[0].(string)
			if r[1] == nil {
				t.Errorf("match %d round %d team %s: NULL score, want %v", k.MatchID, k.Round, team, want[team])
				continue
			}
			if got := toFloat(r[1]); got != want[team] {
				t.Errorf("match %d round %d team %s: stored %v, oracle %v", k.MatchID, k.Round, team, got, want[team])
			}
		}
		if k.Round > 12 {
			side := oracleSideScore(t, st, k.MatchID, k.Round)
			if side["ct"] != want["ct"] {
				swapped = true
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the synthetic corpus has no ready rounds")
	}
	if !swapped {
		t.Fatal("the halftime swap never changed a team score: the fixture does not test the team rule")
	}
}

// oracleSideScore is the side scoreline through round r (the pre-team rule), used only to show
// that the fixture's halftime swap makes the team and side scores differ.
func oracleSideScore(t *testing.T, st *store.Store, matchID int64, round int) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT winner, COUNT(*) FROM rounds WHERE match_id = ? AND number >= 1 AND number <= ? GROUP BY winner`,
		[]any{matchID, round}, 10, 5000)
	if err != nil {
		t.Fatalf("side oracle (match %d round %d): %v", matchID, round, err)
	}
	want := map[string]float64{"ct": 0, "t": 0}
	for _, r := range res.Rows {
		if w, _ := r[0].(string); w == "ct" || w == "t" {
			want[w] = toFloat(r[1])
		}
	}
	return want
}

func TestRoundKillTotalMatchesOracle(t *testing.T) {
	st := seededStore(t)
	m, err := st.GetMetricByName("raw_round_kills_total")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	stores, err := runRawMetric(t.Context(), st, m)
	if err := finishRawStores(t.Context(), st, stores, err); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	checked := 0
	for _, k := range keys {
		orc, err := st.RunReadOnly(
			`SELECT COUNT(*) FROM events WHERE match_id = ? AND round = ? AND kind = 'kill'`,
			[]any{k.MatchID, k.Round}, 1, 5000)
		if err != nil {
			t.Fatalf("oracle (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		want := toFloat(orc.Rows[0][0])
		stored, err := st.RunReadOnly(
			`SELECT value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
			[]any{m.ID, k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("read stored (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		if len(stored.Rows) != 1 || stored.Rows[0][0] == nil {
			t.Fatalf("match %d round %d: stored rows %v, want one non-NULL total", k.MatchID, k.Round, stored.Rows)
		}
		if got := toFloat(stored.Rows[0][0]); got != want {
			t.Errorf("match %d round %d: stored kill total %v, oracle %v", k.MatchID, k.Round, got, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the synthetic corpus has no ready rounds")
	}
}

// runRoundCounted runs round_counted_kills over every ready round, force-run:
// the fixture's own credit write between the two phases below does not mark the
// stored rows behind the way a derivation write does, so SweepUnits would skip
// them on the second pass.
func runRoundCounted(t *testing.T, st *store.Store, m models.MetricRow) {
	t.Helper()
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	for _, k := range keys {
		if err := RunRaw(t.Context(), st, m.ID, m.Version, m.RunExpr, store.RawScope{MatchID: k.MatchID, Round: k.Round}); err != nil {
			t.Fatalf("RunRaw (match %d round %d): %v", k.MatchID, k.Round, err)
		}
	}
}

// storedRoundCount is the seed's stored value of one round of one match: the
// number of rows (one) and its value, nil when the round stored NULL.
func storedRoundCount(t *testing.T, st *store.Store, metricID, matchID int64, round int) (int, *float64) {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
		[]any{metricID, matchID, round}, 5, 5000)
	if err != nil {
		t.Fatalf("read stored (match %d round %d): %v", matchID, round, err)
	}
	if len(res.Rows) == 0 || res.Rows[0][0] == nil {
		return len(res.Rows), nil
	}
	v := toFloat(res.Rows[0][0])
	return len(res.Rows), &v
}

// oracleRoundCount is the per-round credited kill count the Rounds tab's
// SQL_ROUNDS column and the report's Rounds table printed before they read
// round_counted_kills (owner ruling 2026-12-14: a statistic is a metric, and
// the store's own copy went with the surfaces): the COUNT over events x
// kill_credit with counts_as_kill = 1, plus the guard that statement carried —
// a match with NO kill_credit rows (not analyzed) reports no count at all
// (nil), never a 0. Spelled out here so the metric stays pinned to the number
// it replaced instead of to itself.
func oracleRoundCount(t *testing.T, st *store.Store, matchID int64, round int) *float64 {
	t.Helper()
	credit, err := st.RunReadOnly(`SELECT COUNT(*) FROM kill_credit WHERE match_id = ?`, []any{matchID}, 1, 5000)
	if err != nil {
		t.Fatalf("oracle kill credit (match %d): %v", matchID, err)
	}
	if credit.Rows[0][0].(int64) == 0 {
		return nil // not analyzed: the old statement's CASE reported nothing
	}
	res, err := st.RunReadOnly(
		`SELECT COUNT(*) FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq
		 WHERE e.match_id = ? AND e.round = ? AND kc.counts_as_kill = 1`,
		[]any{matchID, round}, 1, 5000)
	if err != nil {
		t.Fatalf("oracle (match %d round %d): %v", matchID, round, err)
	}
	v := toFloat(res.Rows[0][0])
	return &v
}

// TestRoundCountedKillsMatchesOracle pins round_counted_kills to the number
// the Rounds tab's Kills column and the report's Rounds table printed before
// they read the metric (the store's own copy of that count retired with them).
// Both edges of the rule are pinned: a match with NO kill_credit rows (not
// analyzed) stores NULL for every round — a dash, never a 0 — and once credit
// exists each round's stored value is the oracle's count of the CREDITED kills
// (the same-side kill of round 1 is not one).
func TestRoundCountedKillsMatchesOracle(t *testing.T) {
	st := combatStore(t)
	em := &models.ExtractedMatch{
		Match:   models.Match{Map: "de_dust2", TickRate: 64},
		Players: []models.Player{{SteamID: "100", Name: "alice", Side: "ct"}, {SteamID: "200", Name: "bob", Side: "t"}, {SteamID: "300", Name: "carl", Side: "ct"}},
		Rounds:  []models.Round{{Number: 1, Winner: "ct", StartTick: 50, EndTick: 100}, {Number: 2, Winner: "t", StartTick: 150, EndTick: 200}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"}, {Round: 1, SteamID: "200", Side: "t"}, {Round: 1, SteamID: "300", Side: "ct"},
			{Round: 2, SteamID: "100", Side: "ct"}, {Round: 2, SteamID: "200", Side: "t"}, {Round: 2, SteamID: "300", Side: "ct"},
		},
		Events: []models.Event{
			{Seq: 0, Tick: 60, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"}, // cross-side: credited
			{Seq: 1, Tick: 70, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "300"}, // same side: no credit
			{Seq: 2, Tick: 160, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100"},
		},
	}
	id := saveCombatMatch(t, st, "sha-round-counted-kills", em)
	m, err := st.GetMetricByName("round_counted_kills")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}

	// Not analyzed: no kill_credit rows, so the seed stores NULL (the dash the
	// tab and the report draw) and the oracle reports no count either.
	runRoundCounted(t, st, m)
	rounds, err := st.GetRounds(id)
	if err != nil {
		t.Fatalf("GetRounds: %v", err)
	}
	if len(rounds) != 2 {
		t.Fatalf("GetRounds len = %d, want 2", len(rounds))
	}
	for _, r := range rounds {
		if got := oracleRoundCount(t, st, id, r.Number); got != nil {
			t.Errorf("round %d: the oracle counts %v before credit exists, want no count", r.Number, *got)
		}
		n, v := storedRoundCount(t, st, m.ID, id, r.Number)
		if n != 1 || v != nil {
			t.Errorf("round %d (not analyzed): %d stored rows, value %v, want one NULL row", r.Number, n, v)
		}
	}
	// The analysis axis (UnitFresh's stamps clause): a match with no derivation
	// stamps reads BEHIND for an analysis-dependent metric however often it
	// computes, so the tab's cell draws the pending marker until analysis lands
	// — never a number, and never the old subquery's fabricated 0.
	view, err := st.LoadUnitCoverage()
	if err != nil {
		t.Fatalf("LoadUnitCoverage: %v", err)
	}
	cover, err := view.ForMatch(id)
	if err != nil {
		t.Fatalf("ForMatch: %v", err)
	}
	fresh, err := st.MetricFreshForMatch(id)
	if err != nil {
		t.Fatalf("MetricFreshForMatch: %v", err)
	}
	seen := false
	for _, c := range cover {
		if c.MetricID != m.ID {
			continue
		}
		seen = true
		if !c.Behind {
			t.Error("an unanalyzed match's round unit reads fresh, want behind (the analysis stamps are absent)")
		}
		if fresh[m.ID] != 0 {
			t.Errorf("an unanalyzed match holds %d fresh rows, want 0 (the cell cannot show a number)", fresh[m.ID])
		}
	}
	if !seen {
		t.Fatal("the round unit has no coverage entry")
	}

	// Analyzed: the credit rows exist, so each round stores its CREDITED count —
	// the same number the surfaces printed before they read the metric.
	sides := map[int]map[string]string{}
	for _, rs := range em.RoundSides {
		if sides[rs.Round] == nil {
			sides[rs.Round] = map[string]string{}
		}
		sides[rs.Round][rs.SteamID] = rs.Side
	}
	if err := st.WriteDerivation(id, "KillCredit", "seed", analytics.KillCredit(em.Events, sides), store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	runRoundCounted(t, st, m)
	rounds, err = st.GetRounds(id)
	if err != nil {
		t.Fatalf("GetRounds: %v", err)
	}
	want := map[int]float64{1: 1, 2: 1} // round 1's same-side kill earns no credit
	for _, r := range rounds {
		orc := oracleRoundCount(t, st, id, r.Number)
		if orc == nil {
			t.Errorf("round %d: the oracle has no count after credit exists", r.Number)
			continue
		}
		n, v := storedRoundCount(t, st, m.ID, id, r.Number)
		if n != 1 || v == nil {
			t.Errorf("round %d: %d stored rows, value %v, want one counted value", r.Number, n, v)
			continue
		}
		if *v != want[r.Number] {
			t.Errorf("round %d: stored %v, hand count %v", r.Number, *v, want[r.Number])
		}
		if *v != *orc {
			t.Errorf("round %d: seed %v, oracle %v — the metric must print the number the surfaces printed", r.Number, *v, *orc)
		}
	}
}
