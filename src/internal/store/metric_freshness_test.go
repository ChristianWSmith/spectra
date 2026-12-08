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
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	matchID := seedReadyMatch(t, s, "unknown-touched")
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "unknown_touched", Title: "unknown_touched",
		Expr: rawCountSQL("events", "match"), Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if err := s.InsertMetricValues(m.ID, m.Version, live, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 1},
	}); err != nil {
		t.Fatalf("InsertMetricValues: %v", err)
	}
	stampRun(t, s, m.ID, matchID, m.Version, live)
	if c := coverageOf(t, s, m.ID, live); !c.Behind || c.FreshRows != 1 {
		t.Fatalf("unknown touched = %+v, want behind with its row counted", c)
	}
	markTouched(t, s, m.ID)
	if c := coverageOf(t, s, m.ID, live); c.Behind {
		t.Fatalf("known touched = %+v, want fresh", c)
	}
}

// TestRawRunRecordsCoverTheirUnits: a raw run with zero rows is covered by
// its run record (fresh, no row), a version bump makes it behind, and a
// library-wide raw metric never reads behind after its own run.
func TestRawRunRecordsCoverTheirUnits(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "lib_raw", Title: "lib_raw", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE 1 = 0",
		Touched: []string{"events"},
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind {
		t.Fatalf("empty library = %+v, want not behind (no unit yet)", c)
	}
	seedReadyMatch(t, s, "lib-raw")
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Fatalf("never run on a ready library = %+v, want behind", c)
	}
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind || c.FreshRows != 0 {
		t.Fatalf("after a zero-row library run = %+v, want fresh with no rows", c)
	}
	if _, err := s.db.Exec(`UPDATE metrics SET version = version + 1 WHERE id = ?`, m.ID); err != nil {
		t.Fatalf("bump: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Fatalf("after a version bump = %+v, want behind", c)
	}
}

// TestRawRoundScopeCoveredWhenMatchHasNoRounds: a ready match with no round
// rows contributes no round unit, so a round-grain raw metric reads no-data
// (fresh, no row) for it, not behind. A round that does exist needs its own
// run record.
func TestRawRoundScopeCoveredWhenMatchHasNoRounds(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	bare := seedReadyMatch(t, s, "no-rounds")
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "round_raw", Title: "round_raw", Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number = :round",
		Touched: []string{"rounds"},
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind {
		t.Fatalf("ready match with no rounds = %+v, want no-data (not behind)", c)
	}
	if _, err := s.db.Exec(`INSERT INTO rounds (match_id, number) VALUES (?, 1)`, bare); err != nil {
		t.Fatalf("insert round: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); !c.Behind {
		t.Fatalf("round with no run record = %+v, want behind", c)
	}
	if err := s.ReplaceRawMetricValues(m.ID, m.Version, live, RawScope{MatchID: bare, Round: 1}, nil); err != nil {
		t.Fatalf("ReplaceRawMetricValues: %v", err)
	}
	if c := coverageOf(t, s, m.ID, live); c.Behind {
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
	if n != 364 {
		t.Fatalf("builtins = %d, want 364 (364 = 361 + the 3 team-by-round utility seeds team_round_util_damage, team_round_util_blind_ms and team_round_smokes_thrown, 2026-12-08; 361 = 364 less the 3 clutch HP builtins, 2026-12-08; 364 = 372 less the 8 zone builtins, retired with the map zone feed; 372 = 371 + team_hero_win_rate, the hero twin of the team_{pistol,eco,force,full}_win_rate family, 2026-12-06; 371 = 366 + the 5 phase 4 step 9 P1 set-form cells profile_kpr_delta, profile_dpr_delta, profile_kd_delta, profile_adr_delta and profile_clutch_win_delta; 366 = 351 + the 15 phase 4 steps 7-8 cells: profile_style_{trade_involvement_per_round,kill_after_death_share,utility_enabled_kill_share,damage_share,assist_share,opening_attempt_pct} and profile_utility_{flash_success_rate,enemies_blinded_per_flash,enemy_blind_time_per_flash,he_damage_per_he,utility_damage_per_round,unused_utility_per_round,blind_kills,flash_assists,self_flashes}; 351 = 347 + profile_winrate_delta, profile_winrate_notable, profile_kast_delta and profile_opening_delta, phase 4 steps 5-6; 347 = 345 + profile_window_matches and profile_baseline_winrate, phase 4 steps 3-4; 345 = 344 + profile_window_winrate, phase 4 step 2; 349 less career_mvps, career_map_wins, match_suicides, team_adr, raw_round_duration_s, removed 2026-12-01; was: (+ career_opponent_win_with and career_opponent_win_without, 2026-12-01; 347 at main; + match_weapon_head_accuracy, 2026-12-01; 345 at main; + team_util_nades, 2026-12-01; 344 at main 136901e6, which the pin read as 338; + career_avg_flash_assists, 2026-12-01; +career_zone_kd and career_zone_share, 2026-11-30; match_kd_gated retired 2026-11-30; 337 was 336 + match_kd_gated; clutch_win_rate merged into match_clutch_win_rate, 2026-11-30; 338 was 337 + xvy, restored 2026-11-30 as the XvY family name; 337 = 336 + match_counter_strafe_rate, 2026-11-30; 336 = 333 + the 3 team buy-class seeds of 2026-11-30: team_buy_class_win_rate, team_buy_class_rounds, team_buy_class_avg_equip; 333 = 358 − the 25 rows retired 2026-11-30: match_buy_class_{avg_equip,rounds,round_wins,win_rate}, entry_opens, most_util, most_mvps, best_adr, pistol_hold, avg_equip_gap, pistol_rounds, alive_count, round_label_{eco,force,full,save}, side_class_{eco,force,full,pistol,save}, missed_trades, rounds_traded, team_rounds_won, team_lost_equip; 358 was 348 + the 10 Profile and match seeds of 2026-11-30: weapon_shots, weapon_hits, weapon_accuracy, weapon_hs_pct, aim_ttd_ms_by_weapon, aim_ttk_ms_by_weapon, career_opening_deaths_by_side, match_trade_involvement_per_round, side_plus_minus, career_unused_utility_value_per_death; 342 + the 5 career trade rows and match_trade_mate_deaths, 2026-11-30; career_team_flash_rate the pin read 331 at HEAD while 337 were seeded; 331 was 328 + team_pistol_win_rate, team_eco_win_rate and team_full_win_rate, 2026-11-30; 327 + match_side_plus_minus, 2026-11-30; 326 + entry_plus_minus, 2026-11-30; the pin was 325 while 326 were seeded; 325 + the 2 per-weapon match aim seeds, 2026-11-29; 323 + the 1 teammate_matches profile seed, 2026-11-29; 320 + the 2 buy-class seeds, 2026-11-29; 315 + the 5 record match companions, 2026-11-29; 311 + the 4 match zone seeds, 2026-11-29; 310 + career_adr_spread_share, 2026-11-29; 302 + the 8 match aim seeds, 2026-11-29; 296 + the 6 match round score, kill difference and buy-class seeds, 2026-11-29; 290 + the 6 duels and opening split seeds, 2026-11-29: 5 match rows and 1 profile row; 282 + the 8 P3 style seeds, 2026-11-29: 5 profile career rows and 3 match team totals; 262 + the 20 utility career seeds: 14 profile career rows and 6 match inputs, 2026-11-29; 255 + the 7 openings and clutch losses seeds: match clutch losses, match opening deaths, match traded opening deaths, clutch losses by size, career opening attempt, death and traded death rates; 248 + the 7 match weapon and duel seeds: shots, hits, accuracy, hs_pct, dpr, kill matrix, killed-by matrix; 235 + the 13 utility seeds: 4 thrown, 5 unused-at-death by kind, 4 team footers; 234 + profile_window_mean_20; 234 = 233 + match_clutch_win_rate; 219 + 14 stage-2 rows: 6 team metrics and 8 player z-score metrics)", n)
	}
	tr, err := s.GetMetricByName("match_trade_rate")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	// The bot guard is the is_bot_key predicate (a function of steam_id), so the
	// statement no longer reads the players table.
	if !equalStrings(tr.Touched, []string{"match_trade_opps", "player_stats"}) {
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
