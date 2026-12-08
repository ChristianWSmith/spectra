package integration_test

// M5 §2.1–2.2 acceptance composition (added file — existing fixtures stay
// untouched): the metric engine + read-only SQL console over one real
// store lifecycle: the baseline schema (metrics/saved_queries/query_history
// + plugins tables) → synthetic library seed → builtin metric previews →
// console session safety (multi-statement rejection, write rejection,
// timeout). No demo bytes: the corpus is internal/metrics'
// committed SQL seed.

import (
	"database/sql"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
)

func openSeededLibrary(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "m5.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("seed conn: %v", err)
	}
	if err := metrics.LoadSeed(db); err != nil {
		t.Fatalf("metrics.LoadSeed: %v", err)
	}
	_ = db.Close()
	return st
}

// TestBuiltinMetricsPreview: the one-hundred-four schema-seeded builtins
// (trade_rate + the dogfooding set + the inferred set + the plan §7 M3
// combat-damage addendum + the owner Option A count addendum + the
// subject-axis addendum — plan §8 (M8/M4 rows), 2026-11-17 re-pin + the
// identity addendum — plan §8 (M1 identity row), 2026-11-17 re-pin + the
// partition addendum — plan §8 (M5/M6 rows), 2026-11-17 re-pin + the
// weapon addendum — plan §8 (M7 row) behind the M7 gate, 2026-11-17
// re-pin) each compile and run on a fresh library — the
// DoD "demonstrably expressible" loop end to end.
// liveBuiltinBind matches a live-scope bind in a builtin statement.
var liveBuiltinBind = regexp.MustCompile(`:(window|map|side|baseline)\b`)

func TestBuiltinMetricsPreview(t *testing.T) {
	st := openSeededLibrary(t)
	// Ruling 48: a career or metric() statement reads stored per-match values,
	// so the sweep runs first (the production order: per-match, then career).
	if err := eagertest.All(t.Context(), st); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	// group_by is gone from the DDL (stored-metrics W1) and the groupBy
	// parameter with the W2 grammar wave: the row is locked by scope and
	// every preview is subject-addressed by the engine (one row per
	// player the statement produced).
	res, err := st.RunReadOnly(
		`SELECT name, run_expr, id, version FROM metrics WHERE origin = 'builtin' ORDER BY name`,
		nil, 400, 5000,
	)
	if err != nil {
		t.Fatalf("list builtins: %v", err)
	}
	if len(res.Rows) != 369 {
		t.Fatalf("builtins = %d, want 369 (369 = 372 less the 3 clutch HP seeds match_clutch_avg_hp, match_clutch_hp_sum and career_clutch_avg_hp, removed 2026-12-08; 372 = 371 + team_hero_win_rate, 2026-12-06; 371 = 366 + the 5 phase 4 step 9 P1 set-form cells profile_kpr_delta, profile_dpr_delta, profile_kd_delta, profile_adr_delta and profile_clutch_win_delta; 366 = 351 + the 15 phase 4 steps 7-8 style and utility cells; 351 = 347 + the 4 phase 4 steps 5-6 profile delta metrics; the pin read 344 while main 76e6d065 holds 347, so it was stale before this change; 349 less career_mvps, career_map_wins, match_suicides, team_adr, raw_round_duration_s, removed 2026-12-01; was: (+ career_opponent_win_with and career_opponent_win_without, 2026-12-01; 347 at main; + match_weapon_head_accuracy, 2026-12-01; 346 before it; 345 at main with team_util_nades and career_avg_flash_assists, 2026-12-01; 344 before them; + the 3 career clutch averages and 3 match clutch sums, 2026-12-01; career_zone_kd and career_zone_share, 2026-11-30; match_kd_gated retired 2026-11-30; 337 was 336 plus match_kd_gated; clutch_win_rate merged into match_clutch_win_rate 2026-11-30; 338 was 337 plus xvy, restored 2026-11-30 as the XvY family name; 337 was 336 plus match_counter_strafe_rate 2026-11-30; 336 was 333 plus the 3 team buy-class seeds 2026-11-30; 333 was 358 less the 25 rows retired 2026-11-30; 358 was 348 + the 10 seeds of 2026-11-30: 9 profile and match_trade_involvement_per_round; 342 + the 5 career trade rows and match_trade_mate_deaths, 2026-11-30; career_team_flash_rate the pin read 331 at HEAD while 337 were seeded; 331 = 328 + the three team buy-class win rates, 2026-11-30; the pin was 325 while 326 were seeded; 325 + the 2 per-weapon match aim seeds, 2026-11-29; 323 + the 1 teammate_matches profile seed, 2026-11-29; 320 + the 2 buy-class seeds, 2026-11-29; 315 + the 5 record match companions, 2026-11-29; 311 + the 4 match zone seeds, 2026-11-29; 310 + career_adr_spread_share, 2026-11-29; 302 + the 8 match aim seeds, 2026-11-29; 296 + the 6 match round score, kill difference and buy-class seeds, 2026-11-29; 290 + the 6 duels and opening split seeds, 2026-11-29; 282 + the 8 P3 style seeds, 2026-11-29; 262 + the 20 utility career seeds, 2026-11-29; 255 + the 7 openings and clutch losses seeds; 248 + the 7 match weapon and duel seeds; 235 + the 13 utility seeds; 234 + profile_window_mean_20)", len(res.Rows))
	}
	scopes := map[string]int{}
	// A seed over an EMPTY primary or an empty corpus table honestly
	// returns no rows at all: the clutchless corpus (the seven clutch
	// seeds) and the corpus's two unwritten analysis tables (the five
	// side_class seeds) produce no subject groups — a subject-grouped
	// statement over an empty table never fabricates a 0 row. Every
	// other seed has subjects to address.
	emptyOK := map[string]bool{
		"match_clutches": true, "match_clutch_win_rate": true, "match_clutch_avg_size": true,
		"match_clutch_avg_equip": true,
		"career_clutches":        true, "career_clutch_win_rate": true,
		"career_clutch_avg_size": true, "career_clutch_avg_equip": true,
		"match_clutch_size_sum": true, "match_clutch_equip_sum": true,
		"match_clutch_wins": true,
		// The corpus holds no encounter windows, so the match aim rows (DESIGN.md 6.13) have no
		// rows. Their values are proven on synthetic matches in the store known-answer test.
		"match_aim_engagements": true, "match_aim_ttd_ms": true, "match_aim_ttk_ms": true,
		"match_aim_ttfs_ms": true, "match_aim_crosshair_median_deg": true, "match_aim_accuracy": true,
		"match_aim_head_accuracy": true, "match_aim_spray_accuracy": true,
		// The spotted match rows (CR3-081) need encounter windows too, so the corpus has none.
		"match_aim_spotted_accuracy": true, "match_aim_spotted_head_accuracy": true,
		// The per-weapon aim rows (M11) have no rows on this corpus for the same reason.
		"match_aim_ttd_ms_by_weapon": true, "match_aim_ttk_ms_by_weapon": true,
		// The profile per-weapon aim rows group by weapon, so an empty corpus stores no row
		// (the ungrouped aim_ttd_ms and aim_ttk_ms store one NULL row, which is why they pass).
		"career_aim_ttd_ms_by_weapon": true, "career_aim_ttk_ms_by_weapon": true,
		// The fixture has no player_ticks or kill rounds to fold.
		"raw_round_clutch": true,
		// The corpus's kill_tags ticks do not match its event ticks, so the
		// weapon join finds no openings. Synthetic fixture covers the rule.
		"match_opening_best_weapon": true,
		// The corpus holds no weapon_fire events, so the per-weapon shot
		// count and the accuracy over it (hits / shots) have no rows.
		"match_weapon_shots": true, "match_weapon_accuracy": true,
		"career_weapon_shots": true, "career_weapon_accuracy": true,
		// The match counter-strafe row groups by player and guards with HUMAN over the
		// weapon_fire events, which the corpus lacks, so it has no subject groups. Its value
		// is proven on a synthetic match (store weapons_test: match_counter_strafe_rate = 20/30).
		"match_counter_strafe_rate": true,
		// The corpus has no weapon_fire events, and hits now need a fire row (T38: the
		// shot-level hx CTE). The hit rows have no rows on this corpus; their values are
		// proven on synthetic matches in the aim and weapons known-answer tests.
		"match_weapon_hits": true, "career_weapon_hits": true,
		// The head-accuracy row reads the same shot-level hx CTE (T38), so it has no rows here
		// either. Its value is proven on synthetic matches in the aim known-answer test.
		"match_weapon_head_accuracy": true,
	}
	for _, r := range res.Rows {
		name, expr := r[0].(string), r[1].(string)
		id, version := r[2].(int64), r[3].(int64)
		t.Run(name, func(t *testing.T) {
			// A live-scope builtin binds :window, :map, :side or :baseline. The
			// save gate refuses those binds by design (a stored row is not keyed
			// by them), and the profile live-scope metrics are read through
			// ReadLiveMetricRows instead. They are covered by the metrics-package
			// equality tests, so this loop skips them.
			if liveBuiltinBind.MatchString(expr) {
				t.Skip("live-scope builtin: read through ReadLiveMetricRows, covered by the metrics equality tests")
			}
			// Builtins are raw SQL (ruling 22). They run through the raw
			// path: the save gate, then one RunRaw per scope the statement's
			// binds select, then the stored rows.
			g, perr, err := metrics.CheckRawSave(st, expr)
			if perr != nil || err != nil {
				t.Fatalf("save gate: %v %v", perr, err)
			}
			// Scope is derived from the binds now (no scope column): a
			// statement that binds the steam id is a profile metric.
			scope := "match"
			for _, b := range g.Binds {
				if strings.TrimPrefix(b, ":") == "steam_id" {
					scope = "profile"
				}
			}
			scopes[scope]++
			scopesToRun, err := metrics.RawScopes(st, g.Binds)
			if err != nil {
				t.Fatalf("scopes: %v", err)
			}
			for _, sc := range scopesToRun {
				if err := metrics.RunRaw(t.Context(), st, id, int(version), 0, expr, sc); err != nil {
					t.Fatalf("run (scope %+v): %v", sc, err)
				}
			}
			res, err := st.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{id}, 1, 5000)
			if err != nil {
				t.Fatalf("count stored rows: %v", err)
			}
			if n := res.Rows[0][0].(int64); n == 0 && !emptyOK[name] {
				t.Fatalf("raw run stored no rows")
			}
		})
	}
	// The scope split is part of the seed contract: 76 match / 33 (+ 33 F2 match)
	// profile (w13d's kda row, the plan §7 M3 combat pair, the Option A
	// count addendum's 16 raw-count rows, the subject-axis
	// addendum's 3 economy rows, the identity addendum's 5 M1 rows,
	// the grammar addendum's 2 M8 rows and the view-aggregate
	// relocation addendum's 2 force-count rows are match scope; the
	// partition addendum's 10 side/map rows and the
	// M7 weapon addendum's 3 rows are profile — the 2026-11-17/18
	// re-pins, plan §8 (M8/M4 rows), §8 (M1 identity row), §8 (M5/M6
	// rows), §8 (M7 row), §8 (M8 rows) and the ME8 exception audit).
	// + 33 raw fold seeds (F2), all match scope.
	// 2026-11-28: + the 4.9 zone_kills and zone_deaths seeds, profile scope.
	// 2026-11-28: + the 5.17 records: match_kd_gated (match scope) and five profile record rows; match_kd_gated retired 2026-11-30 (its readers read match_kd).
	// 2026-11-28: + the 4.11 teammate_win_with/without and 4.12 matchup_kills/deaths/kd seeds, profile scope (teammate_win_diff retired to a view step, 2026-11-28).
	// 2026-11-28: + the 4.8 aim rows (nine, profile scope: subject = the player, all time).
	// 2026-11-29: + the 4 match zone seeds (match_zone_kills, match_zone_deaths, match_zone_kd, match_zone_share), match scope.
	// 2026-11-28: + the 4.7 utility rows (10 new, match scope: they bind :match_id
	// and emit one value per player within the match; the seed-doc "addressed per
	// player" wording describes the subject key, not the scope).
	if scopes["match"] != 216 || scopes["profile"] != 126 {
		t.Errorf("scope split = %d match / %d profile, want 216 / 126 (216 = 218 less match_clutch_avg_hp and match_clutch_hp_sum, 127 less career_clutch_avg_hp, removed 2026-12-08; 218 = 217 + team_hero_win_rate, match scope, 2026-12-06; was 220 / 129 before the 2026-12-01 truly-unused removal: match_suicides, team_adr, raw_round_duration_s; career_mvps, career_map_wins; + career_opponent_win_with and career_opponent_win_without, profile scope, 2026-12-01; 220 / 127 at main; + match_weapon_head_accuracy and team_util_nades, match scope, and career_avg_flash_assists, profile scope, 2026-12-01; + the 3 match clutch sums, match scope, and the 3 career clutch averages, profile scope, 2026-12-01; career_zone_kd and career_zone_share, 2026-11-30; match_kd_gated retired 2026-11-30; 216 was 215 plus match_kd_gated; clutch_win_rate merged 2026-11-30; 217 was 216 plus xvy, restored 2026-11-30; 216 was 215 plus match_counter_strafe_rate 2026-11-30; 215 was 212 plus the 3 team buy-class match rows 2026-11-30; 212 was 237 less the 25 match rows retired 2026-11-30; 237 was 236 / 112 before the 10 seeds of 2026-11-30; 107 = 106 + career_team_flash_rate; + 5 career trade rows, 2026-11-30; the pin read 227 / 104 at HEAD while 233 / 104 were seeded; 227 = 222 + the five match seeds of 2026-11-30: entry_plus_minus, match_side_plus_minus and the three team buy-class win rates; the profile pin was 103 while 104 were seeded; 220 + the 2 per-weapon match aim seeds, 2026-11-29; 102 + the 1 teammate_matches profile seed, 2026-11-29; 100 + the 2 buy-class profile seeds, 2026-11-29; 95 + the 5 record match companions, 2026-11-29; 216 + the 4 match zone seeds, 2026-11-29; 94 + career_adr_spread_share, 2026-11-29; 208 + the 8 match aim seeds, 2026-11-29; 202 + the 6 match round score, kill difference and buy-class seeds, 2026-11-29; 197 + the 5 duels and opening split match rows, 2026-11-29; 93 + the 1 profile side row; 194 + the 3 P3 team totals; 88 + the 5 P3 career rows; 188 + the 6 match utility career inputs; 74 + the 14 profile utility career rows, 2026-11-29; 181 + the 3 match and 4 profile openings and clutch losses seeds; 178 + the 7 match weapon and duel seeds; 165 + the 13 utility seeds; 69 + profile_window_mean_20)", scopes["match"], scopes["profile"])
	}
}

// runRecorded is the console's run-then-record loop (the frontend makes the
// same two calls): Run, then RecordHistory with the run's own figures. Run
// writes no history itself, so runs counted by the history check go through here.
func runRecorded(s *query.Session, sqlText string) models.QueryResult {
	res := s.Run(sqlText, 0, 0)
	s.RecordHistory(sqlText, res.MS, res.RowCount, res.Err == "")
	return res
}

// TestConsoleSafety composes the console session against the same
// library: reads work, injection shapes die before execution, data stays
// intact, history records every run, and the timeout interrupts.
func TestConsoleSafety(t *testing.T) {
	st := openSeededLibrary(t)
	s := query.New(st)

	// Read path.
	res := runRecorded(s, `SELECT COUNT(*) FROM events`)
	if res.Err != "" || res.RowCount != 1 || res.Rows[0][0].(int64) != 1944 {
		t.Fatalf("read = %+v err %q, want scalar 1944", res, res.Err)
	}

	// Injection shape: second statement must be rejected BEFORE execution.
	res = runRecorded(s, `SELECT 1; DROP TABLE matches`)
	if !strings.Contains(res.Err, "single statement") {
		t.Fatalf("multi-statement err = %q", res.Err)
	}
	if n := runRecorded(s, `SELECT COUNT(*) FROM matches`); n.Err != "" || n.Rows[0][0].(int64) != 3 {
		t.Fatalf("matches table after injection attempt: %+v", n)
	}

	// Write shapes: rejected + tables intact.
	for _, q := range []string{
		"DELETE FROM events",
		"DROP TABLE rounds",
		"INSERT INTO saved_queries (name, sql, created_at) VALUES ('pwn','x',CURRENT_TIMESTAMP)",
	} {
		if r := runRecorded(s, q); r.Err == "" {
			t.Errorf("write accepted: %q", q)
		}
	}
	if n := runRecorded(s, `SELECT COUNT(*) FROM events`); n.Rows[0][0].(int64) != 1944 {
		t.Errorf("events count changed: %v", n.Rows[0][0])
	}
	// saved_queries untouched by the rejected INSERT (write handle owns it).
	if r := runRecorded(s, `SELECT COUNT(*) FROM saved_queries`); r.Err != "" || r.Rows[0][0].(int64) != 0 {
		t.Fatalf("saved_queries after rejected INSERT: %+v", r)
	}

	// History: every run above logged — count: initial read, injection,
	// post-injection count, 3 write rejections, events re-count,
	// saved_queries count = 8 entries, 4 of them failed.
	hist, err := st.ListQueryHistory(0)
	if err != nil || len(hist) != 8 {
		t.Fatalf("history = %d (err %v), want 8 entries", len(hist), err)
	}
	failed := 0
	for _, h := range hist {
		if !h.OK {
			failed++
		}
	}
	if failed != 4 {
		t.Errorf("failed history entries = %d, want 4", failed)
	}

	// Timeout interrupts a runaway statement.
	start := time.Now()
	r := s.Run(`WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c) SELECT COUNT(*) FROM c`, 0, 300)
	el := time.Since(start)
	if !strings.Contains(r.Err, "timeout") || el > 1300*time.Millisecond {
		t.Fatalf("bomb: err %q after %s", r.Err, el)
	}

	// Schema browser has notes on known tables.
	tbls, err := s.Schema()
	if err != nil || len(tbls) == 0 {
		t.Fatalf("schema: %v (%d tables)", err, len(tbls))
	}
	found := false
	for _, tb := range tbls {
		if tb.Name == "events" && tb.Note != "" {
			found = true
		}
	}
	if !found {
		t.Error("events table note missing from schema")
	}
}
