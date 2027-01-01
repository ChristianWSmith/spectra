package integration_test

// M5 §2.1–2.2 acceptance composition (added file — existing fixtures stay
// untouched): the metric engine + read-only SQL console over one real
// store lifecycle: the baseline schema (metrics/saved_queries/query_history
// + plugins tables) → synthetic library seed → builtin metric previews →
// console session safety (multi-statement rejection, write rejection,
// unbounded runs). No demo bytes: the corpus is internal/metrics'
// committed SQL seed.

import (
	"context"
	"database/sql"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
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
	seedLibraryKillCredit(t, st, db)
	_ = db.Close()
	stampSeededLibrary(t, st)
	return st
}

// stampSeededLibrary is the analyze stage's stamp for the seeded corpus: the
// live fingerprints are published, and every ready match is stamped with
// them (the seed SQL writes matches without stamps).
func stampSeededLibrary(t *testing.T, st *store.Store) {
	t.Helper()
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	fps, err := analytics.LiveFingerprints(in)
	if err != nil {
		t.Fatalf("LiveFingerprints: %v", err)
	}
	ids, err := st.ReadyMatchIDs()
	if err != nil {
		t.Fatalf("ReadyMatchIDs: %v", err)
	}
	for _, id := range ids {
		for d, fp := range fps {
			if err := st.WriteDerivation(id, d, fp, struct{}{}, store.Stamped[struct{}](nil)); err != nil {
				t.Fatalf("WriteDerivation(%d, %s): %v", id, d, err)
			}
		}
	}
}

// seedLibraryKillCredit writes kill_credit for every seeded match with kill
// events, the way the analyze pass does: analytics.KillCredit over the match's
// live events and round sides. The seed inserts events by raw SQL, so without
// this the kill, death and assist reads see no credit at all.
func seedLibraryKillCredit(t *testing.T, st *store.Store, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT DISTINCT match_id FROM events WHERE kind = 'kill' ORDER BY match_id`)
	if err != nil {
		t.Fatalf("kill_credit matches: %v", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("kill_credit scan match: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("kill_credit close matches: %v", err)
	}
	for _, id := range ids {
		erows, err := db.Query(`SELECT seq, tick, round, kind, attacker, victim, assister, weapon, headshot, assisted_flash
			FROM events WHERE match_id = ? AND post_match = 0 ORDER BY seq`, id)
		if err != nil {
			t.Fatalf("kill_credit events: %v", err)
		}
		var evs []models.Event
		for erows.Next() {
			var e models.Event
			var headshot, flash int
			if err := erows.Scan(&e.Seq, &e.Tick, &e.Round, &e.Kind, &e.Attacker, &e.Victim, &e.Assister,
				&e.Weapon, &headshot, &flash); err != nil {
				t.Fatalf("kill_credit scan event: %v", err)
			}
			e.Headshot, e.AssistedFlash = headshot != 0, flash != 0
			evs = append(evs, e)
		}
		if err := erows.Close(); err != nil {
			t.Fatalf("kill_credit close events: %v", err)
		}
		sides, err := st.GetRoundPlayerSides(id)
		if err != nil {
			t.Fatalf("kill_credit sides: %v", err)
		}
		credits := analytics.KillCredit(evs, sides)
		if err := st.WriteDerivation(id, "KillCredit", "seed", credits, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
			t.Fatalf("kill_credit replace: %v", err)
		}
		if err := st.WriteDerivation(id, "DamageCredit", "seed", analytics.DamageCredit(evs, sides, credits), store.Stamped(store.ReplaceDamageCreditTx)); err != nil {
			t.Fatalf("damage_credit replace: %v", err)
		}
		rounds, err := st.GetRoundInfos(id)
		if err != nil {
			t.Fatalf("clutches rounds: %v", err)
		}
		players, err := st.GetPlayerRefs(id)
		if err != nil {
			t.Fatalf("clutches players: %v", err)
		}
		if err := st.WriteDerivation(id, "Clutches", "seed", analytics.Clutches(evs, credits, sides, rounds, players), store.Stamped(store.ReplaceClutchesTx)); err != nil {
			t.Fatalf("clutches replace: %v", err)
		}
		if err := st.WriteDerivation(id, "AliveCounts", "seed", analytics.AliveCounts(evs, credits, sides, rounds), store.Stamped(store.ReplaceAliveCountsTx)); err != nil {
			t.Fatalf("alive counts replace: %v", err)
		}
	}
	// The analyze stage also stamps each analyzed match's derivations; the
	// freshness reads (metric() over match values) need those stamps.
	for _, id := range ids {
		storetest.StampAnalyzed(t, st, id)
	}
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
		nil, 500, 5000,
	)
	if err != nil {
		t.Fatalf("list builtins: %v", err)
	}
	// 390 builtins (2026-12-30: + the six freeze-time and after-death talk metrics (2 match, 2 profile, 2 map, comm_sql.go); 2026-12-30: + the nine zone and event talk metrics (3 match, 3 profile, 3 map, comm_sql.go); 2026-12-30: + the 31 communication metrics (match_comm_*, career_comm_*, map_comm_*, comm_sql.go); 2026-12-21: + the four match-based partner win rates (d4d3eb2d) and the five _match companions restored (8a22643b)); 2026-12-14 round_counted_kills joins the round-grain seeds;
	// 2026-12-14 the deadscan display-root follow-up retired 21 team_*
	// seeds with no shipped reader; the deadscan dead-metric pass retired 107 seeds
	// with no shipped reader (and four retired duplicates earlier the same day)
	// (match_utility_weapon_damage, match_utility_damage,
	// match_dmg_no_kill, match_kill_conversion), then the duplicate
	// match_unused_utility_value the same day (byte-identical to
	// match_unused_utility_total; both career consumers repointed);
	// 2026-12-12 team_role_wins joins the team role rows; 2026-12-31 + the thirteen per-side scoreboard metrics.
	if len(res.Rows) != 403 {
		t.Fatalf("builtins = %d, want 403", len(res.Rows))
	}
	scopes := map[string]int{}
	// A seed over an EMPTY primary or an empty corpus table honestly
	// returns no rows at all: the clutchless corpus (the seven clutch
	// seeds) and the corpus's two unwritten analysis tables (the five
	// side_class seeds) produce no subject groups — a subject-grouped
	// statement over an empty table never fabricates a 0 row. Every
	// other seed has subjects to address.
	emptyOK := map[string]bool{
		"match_clutches": true, "match_clutch_win_rate": true,
		"career_clutches": true, "career_clutch_win_rate": true,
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
		// The fixture has no kill rounds to fold.
		// The corpus's kill_tags ticks do not match its event ticks, so the
		// weapon join finds no openings. Synthetic fixture covers the rule.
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
		// 2026-12-09: the corpus holds no pistol side classes and no bomb plants with a site, so
		// the map role, plant-site and defuse-share rows have no rows here. Their values are pinned on a
		// synthetic map in the metrics map statistics test (TestMapStatsRoundsAndWins).
		"map_role_win_pct": true, "map_bomb_plant_sites": true, "map_bomb_defuse_pct": true,
		// 2026-12-10: the corpus installs no zone set, so the zone-event linkages are absent and
		// every zone seed (15 heatmap kinds x match, career, map) honestly stores no rows. Their
		// populated values are pinned by the zone metrics compute test (golden demo + a second map).
		"match_zone_presence": true, "match_zone_kills": true, "match_zone_deaths": true,
		"match_zone_damage": true, "match_zone_kd": true, "match_zone_he_thrown": true,
		"match_zone_he_det": true, "match_zone_flash_thrown": true, "match_zone_flash_det": true,
		"match_zone_smoke_thrown": true, "match_zone_smoke_det": true, "match_zone_molotov_thrown": true,
		"match_zone_molotov_det": true, "match_zone_decoy_thrown": true, "match_zone_decoy_det": true,
		"career_zone_presence": true, "career_zone_kills": true, "career_zone_deaths": true,
		"career_zone_damage": true, "career_zone_kd": true, "career_zone_he_thrown": true,
		"career_zone_he_det": true, "career_zone_flash_thrown": true, "career_zone_flash_det": true,
		"career_zone_smoke_thrown": true, "career_zone_smoke_det": true, "career_zone_molotov_thrown": true,
		"career_zone_molotov_det": true, "career_zone_decoy_thrown": true, "career_zone_decoy_det": true,
		// The all-players zone statistics (Match + Maps) fold the same linkage
		// population the per-player seeds read, so the corpus's absent linkages
		// leave them with no rows too. Profile never got an all-players family —
		// career_zone_* is already single-subject.
		"match_zone_all_presence": true, "match_zone_all_kills": true, "match_zone_all_deaths": true,
		"match_zone_all_damage": true, "match_zone_all_kd": true, "match_zone_all_he_thrown": true,
		"match_zone_all_he_det": true, "match_zone_all_flash_thrown": true, "match_zone_all_flash_det": true,
		"match_zone_all_smoke_thrown": true, "match_zone_all_smoke_det": true,
		"match_zone_all_molotov_thrown": true, "match_zone_all_molotov_det": true,
		"match_zone_all_decoy_thrown": true, "match_zone_all_decoy_det": true,
		"map_zone_all_presence": true, "map_zone_all_kills": true, "map_zone_all_deaths": true,
		"map_zone_all_damage": true, "map_zone_all_kd": true, "map_zone_all_he_thrown": true,
		"map_zone_all_he_det": true, "map_zone_all_flash_thrown": true, "map_zone_all_flash_det": true,
		"map_zone_all_smoke_thrown": true, "map_zone_all_smoke_det": true,
		"map_zone_all_molotov_thrown": true, "map_zone_all_molotov_det": true,
		"map_zone_all_decoy_thrown": true, "map_zone_all_decoy_det": true,
		// 2026-12-12: the corpus rounds carry no winner_team, so the team role rows (favorite,
		// underdog, even: a round needs a winning team) have no rows here; the weapon totals have no
		// weapon_fire shots or hits on this corpus, so their accuracy, shots and hits rows have none either.
		"team_role_win_rate": true, "team_role_rounds": true, "team_role_wins": true,
		"match_weapon_total_shots": true, "match_weapon_total_hits": true, "match_weapon_total_accuracy": true,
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
			// statement that binds the steam id is a profile metric, one that
			// binds the map name is a map metric (the Maps pillar).
			scope := "match"
			for _, b := range g.Binds {
				switch strings.TrimPrefix(b, ":") {
				case "steam_id":
					scope = "profile"
				case "map_name":
					scope = "map"
				}
			}
			scopes[scope]++
			scopesToRun, err := metrics.RawScopes(st, g.Binds)
			if err != nil {
				t.Fatalf("scopes: %v", err)
			}
			for _, sc := range scopesToRun {
				if err := metrics.RunRaw(t.Context(), st, id, int(version), expr, sc); err != nil {
					t.Fatalf("run (scope %+v): %v", sc, err)
				}
			}
			res, err := st.RunReadOnly(`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{id}, 1, 5000)
			if err != nil {
				t.Fatalf("count stored rows: %v", err)
			}
			// The talk metrics read only matches whose voice is present, and this corpus records none.
			noVoice := strings.HasPrefix(name, "match_comm_") || strings.HasPrefix(name, "career_comm_") || strings.HasPrefix(name, "map_comm_")
			if n := res.Rows[0][0].(int64); n == 0 && !emptyOK[name] && !noVoice {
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
	// 2026-11-28: + the 5.17 records: match_kd_gated (match scope) and five profile record rows; match_kd_gated retired 2026-11-30 (its readers read match_kd).
	// 2026-11-28: + the 4.11 teammate_win_with/without and 4.12 matchup_kills/deaths/kd seeds, profile scope (teammate_win_diff retired to a view step, 2026-11-28).
	// 2026-11-28: + the 4.8 aim rows (nine, profile scope: subject = the player, all time).
	// 2026-11-28: + the 4.7 utility rows (10 new, match scope: they bind :match_id
	// and emit one value per player within the match; the seed-doc "addressed per
	// player" wording describes the subject key, not the scope).
	// 2026-12-09: + map_matches, the first map-scope builtin (binds :map_name).
	// 2026-12-09: + the eight map statistics (map_rounds, map_round_win_pct, map_role_win_pct,
	// map_buy_class_win_pct, map_round_end_reasons, map_bomb_plant_sites, map_avg_round_seconds,
	// map_xvy_win_pct): map scope, 371 builtins before defuse (372 after).
	// 2026-12-09: + map_bomb_defuse_pct (the ninth map statistic): map scope, 372 builtins in all.
	// 2026-12-10: + the 45 zone statistics (15 heatmap kinds x match, career and map scope).
	// + the 30 all-players zone statistics (15 heatmap kinds x match and map scope).
	// 2026-12-12: + the 13 match-views and economy metrics (match scope): the six economy and round-grid
	// metrics, the side ratios, the weapon totals and the overview score. 2026-12-12: + team_role_wins (match scope).
	// 2026-12-14: −4 retired duplicates, all match scope (match_utility_weapon_damage, match_utility_damage,
	// match_dmg_no_kill, match_kill_conversion). 2026-12-14, the deadscan dead-metric pass: −107 seeds with
	// no shipped reader (33 match, 33 profile, 15 map — the per-player map zone pools — and 26 with no
	// scope bind of their own): 226 match. 2026-12-14: −1 retired duplicate, match
	// scope (match_unused_utility_value — byte-identical to match_unused_utility_total):
	// 225 match.
	// 2026-12-14: + round_counted_kills, match scope (it binds :match_id and :round): 226 match.
	// 2026-12-14, the deadscan display-root follow-up: −21 team_* seeds with
	// no shipped reader, all match scope: 205 match.
	// 2026-12-21: + the five career_record_*_match companions restored (profile scope): 109 profile.
	// 2026-12-21: + the four match-based partner win rates (career_teammate/opponent_match_win_with/_without,
	// profile scope): 113 profile. The window-scope live row (profile_window_matches) is in neither split.
	// 2026-12-30: + the 31 communication metrics (16 match, 8 profile, 7 map).
	// 2026-12-30: + the nine zone and event talk metrics (3 match, 3 profile, 3 map).
	// 2026-12-31: + the thirteen per-side scoreboard metrics (13 match).
	if scopes["match"] != 239 || scopes["profile"] != 126 || scopes["map"] != 37 {
		t.Errorf("scope split = %d match / %d profile / %d map, want 239 / 126 / 37", scopes["match"], scopes["profile"], scopes["map"])
	}
}

// runRecorded is the console's run-then-record loop (the frontend makes the
// same two calls): Run, then RecordHistory with the run's own figures. Run
// writes no history itself, so runs counted by the history check go through here.
func runRecorded(s *query.Session, sqlText string) models.QueryResult {
	res := s.Run(context.Background(), sqlText)
	s.RecordHistory(sqlText, res.MS, res.RowCount, res.Err == "")
	return res
}

// TestConsoleSafety composes the console session against the same
// library: reads work, injection shapes die before execution, data stays
// intact and history records every run. The console runs unbounded — no
// row cap, no timeout — and is cancellable through the caller's context
// (the runaway-statement interrupt belongs to the bounded read API,
// store.RunReadOnly, and to the console's CancelQuery; neither is
// exercised here).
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
