package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Freshness at the store: unknown touched sets read
// behind, raw runs are covered by their run records, and the builtins'
// touched sets are derived at Open through the statement gate.

// TestUnknownTouchedReadsBehind: a metric whose touched set is unknown (”)
// is never fresh, even with rows stamped at the live versions. Once its set
// is known, the same rows read fresh.
func TestUnknownTouchedReadsBehind(t *testing.T) {
	s := mustOpenMemory(t)
	matchID := seedReadyMatch(t, s, "unknown-touched")
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "unknown_touched", Title: "unknown_touched",
		Expr: rawCountSQL("events", "match"), Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if err := s.InsertMetricValues(m.ID, m.Version, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 1},
	}); err != nil {
		t.Fatalf("InsertMetricValues: %v", err)
	}
	stampRun(t, s, m.ID, matchID, m.Version)
	if c := coverageOf(t, s, m.ID); !c.Behind || c.FreshRows != 1 {
		t.Fatalf("unknown touched = %+v, want behind with its row counted", c)
	}
	markTouched(t, s, m.ID)
	if c := coverageOf(t, s, m.ID); c.Behind {
		t.Fatalf("known touched = %+v, want fresh", c)
	}
}

// TestRawRunRecordsCoverTheirUnits: a raw run with zero rows is covered by
// its run record (fresh, no row), a version bump makes it behind, and a
// library-wide raw metric never reads behind after its own run.
func TestRawRunRecordsCoverTheirUnits(t *testing.T) {
	s := mustOpenMemory(t)
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "lib_raw", Title: "lib_raw", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE 1 = 0",
		Touched: []string{"events"},
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if c := coverageOf(t, s, m.ID); c.Behind {
		t.Fatalf("empty library = %+v, want not behind (no unit yet)", c)
	}
	seedReadyMatch(t, s, "lib-raw")
	if c := coverageOf(t, s, m.ID); !c.Behind {
		t.Fatalf("never run on a ready library = %+v, want behind", c)
	}
	// The status flip moved the library (only ready matches count), so the
	// metric's version moved with it: run at the version it now has.
	m, err = s.GetMetricByName("lib_raw")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, RawScope{}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID); c.Behind || c.FreshRows != 0 {
		t.Fatalf("after a zero-row library run = %+v, want fresh with no rows", c)
	}
	if _, err := s.db.Exec(`UPDATE metrics SET version = version + 1 WHERE id = ?`, m.ID); err != nil {
		t.Fatalf("bump: %v", err)
	}
	if c := coverageOf(t, s, m.ID); !c.Behind {
		t.Fatalf("after a version bump = %+v, want behind", c)
	}
}

// TestRawRoundScopeCoveredWhenMatchHasNoRounds: a ready match with no round
// rows contributes no round unit, so a round-grain raw metric reads no-data
// (fresh, no row) for it, not behind. A round that does exist needs its own
// run record.
func TestRawRoundScopeCoveredWhenMatchHasNoRounds(t *testing.T) {
	s := mustOpenMemory(t)
	bare := seedReadyMatch(t, s, "no-rounds")
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "round_raw", Title: "round_raw", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number = :round",
		Touched: []string{"rounds"},
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if c := coverageOf(t, s, m.ID); c.Behind {
		t.Fatalf("ready match with no rounds = %+v, want no-data (not behind)", c)
	}
	if _, err := s.db.Exec(`INSERT INTO rounds (match_id, number) VALUES (?, 1)`, bare); err != nil {
		t.Fatalf("insert round: %v", err)
	}
	if c := coverageOf(t, s, m.ID); !c.Behind {
		t.Fatalf("round with no run record = %+v, want behind", c)
	}
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, RawScope{MatchID: bare, Round: 1}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID); c.Behind {
		t.Fatalf("round after its run = %+v, want fresh", c)
	}
}

// TestBuiltinsDeriveTouchedAtOpen: every builtin is stored with the touched
// set the statement gate derives from its own SQL, the set is never empty
// (every builtin reads a table), and it is derived at Open, before any sweep.
func TestBuiltinsDeriveTouchedAtOpen(t *testing.T) {
	s := mustOpenMemory(t)
	all, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	n := 0
	for _, m := range all {
		if m.Origin != "builtin" {
			continue
		}
		n++
		if len(m.Touched) == 0 {
			t.Errorf("builtin %s has no touched set after Open", m.Name)
			continue
		}
		st, gerr := AnalyzeMetricSQL(m.RunExpr, nil)
		if gerr != nil {
			t.Errorf("builtin %s is refused by the gate: %s", m.Name, gerr.Message)
			continue
		}
		if !equalStrings(m.Touched, StoredTouched(st.Touched, len(st.Refs) > 0)) {
			t.Errorf("builtin %s touched = %v, gate derives %v", m.Name, m.Touched, st.Touched)
		}
	}
	if n != 403 { // 2026-12-31: + the thirteen per-side scoreboard metrics (match_side_util_dmg, match_side_headshots, match_side_hs_pct, match_side_two_k..five_k, match_side_entry_*, match_side_trade_kills, match_side_best_streak); 2026-12-30: + the six freeze-time and after-death talk metrics; 2026-12-30: + the 31 communication metrics (match_comm_*, career_comm_*, map_comm_*, comm_sql.go); 2026-12-21: + the four match-based partner win rates (career_teammate_match_win_with/_without, career_opponent_match_win_with/_without; the Others tables); 2026-12-14: + round_counted_kills (the round-grain credited kill count, the Rounds tab's Kills column and the report's); 2026-12-14: −21 team_* seeds retired by the deadscan display-root follow-up (18 had no production mention at all — team_hero_win_rate and team_opening_success_rate among them, two seeds that never shipped a reader; 3 — team_pistol_won, team_force_wins, team_force_rounds — were rooted only by the unconsumed "Force and pistol" card tooltip in the strings catalog); 2026-12-14: −1 retired duplicate (match_unused_utility_value — byte-identical to match_unused_utility_total, both career consumers repointed); −107 dead seeds retired by the deadscan dead-metric pass (test-only / dead-reference / docs-only bins, cmd/deadscan); 2026-12-14: −4 retired duplicates (match_utility_weapon_damage, match_utility_damage, match_dmg_no_kill, match_kill_conversion); 2026-12-12 (the stored pistol rule): + team_role_wins; 2026-12-09: + the eight map statistics; 2026-12-10: + the 45 zone statistics; + the 30 all-players zone statistics (Match + Maps); 2026-12-12: + 3 economy metrics (team_role_win_rate, team_role_rounds, match_round_side_deaths), + 3 round-grid metrics (match_round_player_kills/assists/deaths), + the match-views wave (match_side_adr, match_side_kast_pct, match_side_kd, match_side_kda, match_weapon_total_kills/headshots/damage/shots/hits/hs_pct/accuracy, match_overview_score, match_overview_fav)
		t.Fatalf("builtins = %d, want 403", n)
	}
	tr, err := s.GetMetricByName("match_trade_rate")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	// The bot guard is the is_bot_key predicate (a function of steam_id), so the
	// statement no longer reads the players table.
	// The trade kills are the trade_kill_tags rows (the analysis table the
	// trade_kill_tags seed counts), so the set names it beside the opps and
	// the roster reads.
	if !equalStrings(tr.Touched, []string{"match_trade_opps", "player_stats", "trade_kill_tags"}) {
		t.Fatalf("trade_rate touched = %v", tr.Touched)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mustOpenMemory(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
