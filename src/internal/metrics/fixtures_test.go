package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// stampReadyAnalyzed is the analyze stage's stamp for fixtures that seed
// matches with raw SQL: a production import stamps analyzed_rule_version on
// every match before it flips it to ready, and every analysis-dependent
// freshness read (metricValueFreshCond, UnitFresh, AnalysisPending) gates on
// it — a fixture that leaves the column at 0/never reads every
// analysis-dependent match metric behind. Call it AFTER the seed inserts.
func stampReadyAnalyzed(t *testing.T, st *store.Store, db *sql.DB) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if _, err := db.Exec(`UPDATE matches SET analyzed_rule_version = ? WHERE status = 'ready'`,
		cfg.RuleVersion); err != nil {
		t.Fatalf("stamp analyzed matches: %v", err)
	}
}

// stampSeededMatches is stampReadyAnalyzed for a fixture that seeds matches
// through a seed path (its own short-lived connection, the way the seeder
// writes): call it after the seed, before the fixture returns.
func stampSeededMatches(t *testing.T, st *store.Store, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	stampReadyAnalyzed(t, st, db)
}

// stampMatchAnalyzed stamps ONE fixture match the way the analyze stage does.
func stampMatchAnalyzed(t *testing.T, st *store.Store, matchID int64) {
	t.Helper()
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := st.SetMatchRuleVersion(matchID, cfg.RuleVersion); err != nil {
		t.Fatalf("SetMatchRuleVersion: %v", err)
	}
}

// seededStore opens a file-backed store and loads the synthetic corpus
// (golden library fixture): a second short-lived write connection
// next to the store handle — WAL tolerates it. The metrics fixture,
// property and perf suites share it.
func seededStore(t *testing.T) *store.Store {
	t.Helper()
	return seededStoreWith(t, "")
}

// seededStoreWith is seededStore with extra SQL run after the seed loads (the round-team
// fixtures of round_score_test.go write round_side_classes rows this way).
func seededStoreWith(t *testing.T, extra string) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seed.db")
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
		t.Fatalf("open seed conn: %v", err)
	}
	if err := LoadSeed(db); err != nil {
		t.Fatalf("LoadSeed: %v", err)
	}
	// The corpus is a library of COMPLETED matches: the analyze stage stamps
	// analyzed_rule_version on every one of them (the seed SQL predates the
	// column), and every analysis-dependent freshness read gates on it. The
	// config row is insert-on-miss (GetConfig), so fall back to the default
	// generation the same way the store's own predicate does.
	if _, err := db.Exec(`UPDATE matches SET analyzed_rule_version =
		COALESCE((SELECT rule_version FROM analysis_config WHERE id = 1), ?)`,
		store.DefaultConfig.RuleVersion); err != nil {
		t.Fatalf("stamp seed analysis rule: %v", err)
	}
	if extra != "" {
		if _, err := db.Exec(extra); err != nil {
			t.Fatalf("seed extra: %v", err)
		}
	}
	_ = db.Close()
	return st
}

// builtinSeed maps the TWO HUNDRED schema-seeded builtins
// (2026-11-28: + the DESIGN 4.15 round_events_grid seed; + the 4.1 and 4.6 rate rows, the 4.3 opening seeds, the 4.4 trade rows,
// (2026-11-28: + counter_strafe_rate (4.8); + the 4.1 and 4.6 rate rows, the 4.3 opening seeds, the 4.4 trade rows,
// builtinSeed maps the TWO HUNDRED AND FIVE schema-seeded builtins (2026-11-28: the four kill_tag_* rows retired; teammate_win_diff retired to a view step earlier that day; + the nine 4.8 aim rows, profile scope)
// (2026-11-28: + the 4.1 and 4.6 rate rows, the 4.3 opening seeds, the 4.4 trade rows,
// the 4.5 clutch rows, the 5.17 records; + the 4.7 unused_utility_at_death seed).
// matchup_kills/deaths/kd seeds; the 4.9 zone_kills/zone_deaths seeds retired 2026-12-08,
// replaced 2026-12-10 by the zone statistics — the 15 heatmap kinds x match, career and map,
// dim "map|zone_key") (schema.sql —
// name/expr/scope/subject/partition/format/short_name/denominator are
// LOCKED to the baseline seed by this table) onto their hand-computed
// seed expectations. (2026-11-17 re-pin of the FIFTY-NINE count: plan §7 M3
// / §8 adds the dmg_no_kill + kill_conversion match rows; the same
// day's owner Option A extension adds the 22-row count addendum —
// EIGHTY-THREE / 64 match + 19 profile — an owner amendment the
// plan's §8 does not list; the subject-axis addendum (plan §8 (M8/M4
// rows), 2026-11-17) then adds 4 rows with an explicit subject —
// EIGHTY-SEVEN / 67 match + 20 profile — reporting pistol_hold and
// avg_equip_gap among the plan's six rows NOT expressible in the
// grammar at that point; the identity addendum (plan §8 (M1 identity row),
// 2026-11-17) finally adds the five M1 top-card seeds — NINETY-TWO /
// 72 match + 20 profile — subject=match, format=identity; the
// partition addendum (plan §8 (M5/M6 rows), 2026-11-17) then adds the
// five side- and five map-partitioned profile seeds — ONE HUNDRED AND
// TWO / 72 match + 30 profile — partition written explicitly; the
// weapon addendum (plan §8 (M7 row), 2026-11-17) finally adds the two
// EXACT weapon columns — ONE HUNDRED AND FOUR / 72 match + 32 profile
// — the damage column escalated with the gate; the grammar addendum
// (plan §8 (M8 rows), 2026-11-17) then lands those two deferred M8
// rows — ONE HUNDRED AND SIX / 74 match + 32 profile — pistol_hold
// over the next() round window, avg_equip_gap over the diff() row
// difference; the M7 weapon-damage flip (plan §8 (M7 row), 2026-11-18)
// finally lands the third weapon column — ONE HUNDRED AND SEVEN /
// 74 match + 33 profile — the capped_dmg ingest stamp closed the gate
// and the damage column migrated; the view-aggregate relocation
// addendum (ME8 exception audit, 2026-11-18) then lands the force
// card's two team count rows — ONE HUNDRED AND NINE / 76 match +
// 33 profile — cited to the view-aggregate rule, not a plan row.)
// interpretation records how the seeded expression states
// the metric (never silently — the formula and any proxy/deviation
// live in the row's doc). Since the subject axis, every statement is
// grouped by the DECLARED subject's key — the player shape for the
// player rows (the groupBy parameter retired with W2), the match/team
// key for the addendum rows — and a partitioned row additionally
// splits by dim (wantDims pins which dim each row lands on; the
// partition column itself is locked alongside the expr above).
//
// The expectations are hand-computed over the committed corpus
// (testdata/seed.sql — 3 identical matches × 8 players × 24 rounds;
// formulas in its header): player_stats carries kills = 2i, deaths = i,
// headshots = i, total_damage = 100i, adr = 50+5i (the hand-written
// gradient only career_adr_sigma still reads — every ADR seed now
// recomputes from total_damage with the `rounds` denominator, owner
// rule 2026-11-16), rounds_played = 24 (map_adr's per-match divisor
// matches it — the corpus has no absent-round player), trade_kills = i
// per match for player i (1..8), match_trade_opps (opps = 10i, attempts = i,
// traded = i, mate_deaths = 2i per match for i ≤ 6), entry_kills = i per match (the
// 2026-11-18 swap that retired the identical opening_kills column —
// same values, so every opening-duel expectation kept its number),
// utility_damage / enemies_flashed are absent → 0, and every player has
// 72 player_round_stats rows with a 0.5 KAST mean (36 of 72), a 60.0
// side ADR (4320 damage / 72 rounds), 72 kills / 18 deaths (K/D 4)
// and a 36/72 round-win rate (the winners alternate ct/t by round
// parity, each player sits on ONE side all career — side_switches 0 —
// so each player has exactly ONE side dim row). The corpus has NO
// clutches and no player_round_stats surprises, which is what makes
// the N values (COUNT(*) behind each aggregate) exact.
// (2026-11-28: + raw_round_score_through and raw_round_kills_total, round-grain raw seeds: this table skips raw_% names, so they are locked by TestRawFoldSeeds (19 raw seeds), the metrics_store_test pins, and round_score_test.go's oracles.)
var builtinSeed = []struct {
	name           string
	expr           string
	scope          string
	subject        string // "" = player (the DDL default the player rows rely on)
	partition      string // "" = unpartitioned (the DDL default)
	format         string
	shortName      string
	interpretation string
	rows           int
	wantValues     []float64 // per subject, ORDER BY grp ASC (nil → wantAll)
	wantAll        float64
	wantLabels     string   // expected labels joined ("" = don't assert)
	wantDims       []string // per row, ORDER BY grp, dim (nil = don't assert)
}{
	{
		name: "career_weapon_shots", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_weapon_shots') GROUP BY dim`,
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "TODO",
		rows:           0,
	},
	{
		name: "career_weapon_hits", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_weapon_hits') GROUP BY dim`,
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "Corpus has no weapon_fire rows, and the counted-hit rule (aimShotFiredSQL) counts a hit only against a weapon_fire row at the same tick, so no hits count and no rows return. The former 180 AK-47 hits per player predate that rule (2026-12-01).",
		rows:           0,
	},
	{
		name: "career_weapon_accuracy", expr: `WITH s AS (SELECT dim, SUM(value) AS value FROM metric('match_weapon_shots') GROUP BY dim), h AS (SELECT dim, SUM(value) AS value FROM metric('match_weapon_hits') GROUP BY dim) SELECT :steam_id AS subject_key, s.dim AS dim, CASE WHEN s.value > 0 THEN 1.0 * COALESCE(h.value, 0) / s.value END AS value FROM s LEFT JOIN h ON h.dim = s.dim`,
		scope: "profile", partition: "weapon", format: "percent", shortName: "",
		interpretation: "TODO",
		rows:           0,
	},
	{
		name: "career_weapon_hs_pct", expr: `WITH k AS (SELECT dim, SUM(value) AS value FROM metric('match_weapon_kills') GROUP BY dim), hs AS (SELECT dim, SUM(value) AS value FROM metric('match_weapon_headshots') GROUP BY dim) SELECT :steam_id AS subject_key, k.dim AS dim, CASE WHEN k.value > 0 THEN 1.0 * COALESCE(hs.value, 0) / k.value END AS value FROM k LEFT JOIN hs ON hs.dim = k.dim`,
		scope: "profile", partition: "weapon", format: "percent", shortName: "",
		interpretation: "corpus: headshot share per weapon per player, NaN where the player has no kills with that weapon",
		rows:           24, wantValues: []float64{1, math.NaN(), 1, math.NaN(), 0, math.NaN(), math.NaN(), math.NaN(), 1, math.NaN(), 0, math.NaN(), 1, math.NaN(), 1, math.NaN(), 0, math.NaN(), math.NaN(), math.NaN(), 1, math.NaN(), 0, math.NaN()},
	},
	{
		name: "career_aim_ttd_ms_by_weapon", expr: `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND d.weapon <> 'World' ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' WHERE e.shooter = :steam_id AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))) SELECT :steam_id AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY fw`,
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "TODO",
		rows:           0,
	},
	{
		name: "career_aim_ttk_ms_by_weapon", expr: `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.attacker <> '' AND e.kind = 'kill' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon <> 'World' AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + 250 * t.rate / 1000.0 >= t.kt)) SELECT :steam_id AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY wp`,
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "TODO",
		rows:           0,
	},
	{
		name: "career_opening_deaths_by_side", expr: `SELECT :steam_id AS subject_key, d.dim AS dim, SUM(d.value) AS value FROM metric('match_opening_deaths_by_side') AS d GROUP BY d.dim`,
		scope: "profile", partition: "side", format: "int", shortName: "",
		interpretation: "corpus: 18 opening deaths on each side, one row per side and player with deaths",
		rows:           4, wantAll: 18,
	},
	{
		name: "match_trade_involvement_per_round", expr: `SELECT t.subject_key AS subject_key, '' AS dim, CASE WHEN r.value > 0 THEN 1.0 * (t.value + d.value) / r.value END AS value FROM metric('match_trade_kills') AS t JOIN metric('match_traded_deaths') AS d ON d.subject_key = t.subject_key JOIN metric('match_rounds') AS r ON r.subject_key = t.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = t.subject_key`,
		scope: "match", partition: "", format: "float2", shortName: "Trade involvement per round",
		interpretation: "TODO",
		rows:           0,
	},
	{
		name: "career_side_plus_minus", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_side_plus_minus') GROUP BY dim`,
		scope: "profile", partition: "side", format: "int", shortName: "",
		interpretation: "corpus: kills minus deaths is 0 on each side for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_unused_utility_value_per_death", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_unused_utility_value')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_deaths')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_unused_utility_value'))`,
		scope: "profile", partition: "", format: "currency", shortName: "",
		interpretation: "corpus: 0 for each of the eight humans, no unused utility at deaths",
		rows:           8, wantAll: 0,
	},
	{
		name:           "match_trade_rate",
		expr:           "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*ps.trade_kills / mto.opps AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope:          "match",
		format:         "percent",
		shortName:      "Trade success %",
		interpretation: "trade kills / trade opportunities, NULL with no opportunities (DESIGN 4.4 Trade success rate)",
		// join_test.go TestJoinedAcceptanceRatio's seed math: ratio =
		// 3i/30i = 0.1 for i ≤ 6; Grace's stored opps = 0 and Heidi's
		// absent row both surface as Value 0 beside N.
		rows: 8, wantValues: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0, 0},
		wantLabels: eightLabels,
	},
	{
		// D1: sum(total_damage) with the `rounds` DENOMINATOR = 300i/72
		// per player across the three identical matches — the divisor is
		// the rounds count, never the rounds the player played (owner
		// rule 2026-11-16), and at this run's library scope the career
		// denominator counts the subject's 72 player_round_stats rows —
		// numerically the 72 the old sum(rounds_played) totaled, so the
		// values did not move. The corpus's hand-written adr column is
		// an independent gradient (55…90) and is NOT this seed's oracle
		// — see scoreboard_equivalence_test.go).
		name: "match_adr", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.total_damage, 0) / NULLIF((SELECT COUNT(*) FROM rounds r WHERE r.match_id = ps.match_id), 0) AS value FROM player_stats ps LEFT JOIN (WITH dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)), fold AS (SELECT match_id, attacker AS steam_id, 'total_damage' AS f, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker) SELECT match_id, steam_id, SUM(CASE WHEN f = 'total_damage' THEN n END) AS total_damage FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float1", shortName: "ADR",
		interpretation: "damage per round of the match re-computed from raw inputs (extract's adr formula)",
		rows:           8,
		wantValues:     []float64{300.0 / 72, 600.0 / 72, 900.0 / 72, 1200.0 / 72, 1500.0 / 72, 1800.0 / 72, 2100.0 / 72, 2400.0 / 72}, wantLabels: eightLabels,
	},
	{
		// D7: entry_kills = i per match (the 2026-11-18 swap of the
		// retired opening_kills column); the preview runs at library
		// scope, so the value is the career 3i over the seed's `rounds`
		// denominator (72 career rounds) = i/24 per player.
		name: "match_entry_rate", expr: "SELECT player_stats.steam_id AS subject_key, '' AS dim, 1.0*player_stats.entry_kills / NULLIF((SELECT COUNT(*) FROM rounds WHERE match_id = player_stats.match_id), 0) AS value FROM player_stats WHERE player_stats.match_id = :match_id AND player_stats.steam_id <> '' AND NOT is_bot_key(player_stats.steam_id)",
		scope: "match", format: "percent", shortName: "Entry%",
		interpretation: "entry (first-blood) kills per round (corpus: career 3i / 72 rounds)",
		rows:           8,
		wantValues:     []float64{3.0 / 72, 6.0 / 72, 9.0 / 72, 12.0 / 72, 15.0 / 72, 18.0 / 72, 21.0 / 72, 24.0 / 72}, wantLabels: eightLabels,
	},
	{
		// D4: sum(headshots)/sum(kills) = 3i/6i = 0.5 for every player.
		name: "match_hs_pct", expr: "WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nagg AS (\nSELECT attacker AS steam_id, COUNT(*) AS n, SUM(headshot) AS hs FROM ek GROUP BY attacker\n)\nSELECT p.steam_id AS subject_key, '' AS dim, CASE WHEN agg.n > 0 THEN 1.0 * agg.hs / agg.n END AS value\nFROM players p\nLEFT JOIN agg ON agg.steam_id = p.steam_id\nWHERE p.match_id = :match_id AND p.steam_id <> '' AND NOT is_bot_key(p.steam_id)\nORDER BY p.steam_id",
		scope: "match", format: "percent", shortName: "HS %",
		interpretation: "headshot share of kills (corpus: headshots = kills/2 → 0.5)",
		rows:           8, wantAll: 0.5, wantLabels: eightLabels,
	},
	{
		// D6: AVG over the player's 72 player_round_stats rows — 36
		// KAST rounds each → 0.5, N = 72 (the source rows, not matches).
		name: "match_kast", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, steam_id AS grp, AVG(kast) AS v FROM player_round_stats WHERE player_round_stats.match_id = :match_id AND (steam_id <> '' AND NOT is_bot_key(player_round_stats.steam_id)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "percent", shortName: "KAST %",
		interpretation: "per-round KAST flag mean (36/72 per player)",
		rows:           8, wantAll: 0.5, wantLabels: eightLabels,
	},
	{
		// D5: sum(kills)/sum(deaths) = 6i/3i = 2 for every player (no
		// zero-death subject here — Q1's NULLIF edge is the doc note).
		name: "match_kd", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.kills, 0) / MAX(COALESCE(f.deaths, 0), 1) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT match_id, steam_id, SUM(CASE WHEN f = 'kills' THEN n END) AS kills, SUM(CASE WHEN f = 'deaths' THEN n END) AS deaths FROM (SELECT match_id, attacker AS steam_id, 'kills' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker UNION ALL SELECT match_id, victim AS steam_id, 'deaths' AS f, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY match_id, victim) GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float2", shortName: "K/D",
		interpretation: "kills per death (corpus: kills = 2×deaths → 2)",
		rows:           8, wantAll: 2, wantLabels: eightLabels,
	},
	{
		// w13d: the scoreboard's KDA conversion — the scalar max()
		// value form floors the denominator exactly like the Go
		// spelling GetScoreboard served ((kills+assists)/MAX(deaths,1)),
		// which scoreboard_equivalence_test.go pins as its oracle.
		// Corpus math: (2i + 0)/max(i, 1) = 2 (assists = 0, deaths = i
		// ≥ 1 — the zero-death floor has no subject here, so that edge
		// is the equivalence test's, with its own zero-death row).
		name: "match_kda", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*(COALESCE(f.kills, 0) + COALESCE(f.assists, 0)) / NULLIF(MAX(COALESCE(f.deaths, 0), 1), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)), ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side)) SELECT match_id, steam_id, SUM(CASE WHEN f = 'kills' THEN n END) AS kills, SUM(CASE WHEN f = 'deaths' THEN n END) AS deaths, SUM(CASE WHEN f = 'assists' THEN n END) AS assists FROM (SELECT match_id, attacker AS steam_id, 'kills' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker UNION ALL SELECT match_id, victim AS steam_id, 'deaths' AS f, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY match_id, victim UNION ALL SELECT match_id, assister AS steam_id, 'assists' AS f, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float2", shortName: "KDA",
		interpretation: "kills plus assists per floored death (corpus: kills = 2×deaths, assists = 0 → 2)",
		rows:           8, wantAll: 2, wantLabels: eightLabels,
	},
	{
		// Traded-death rate: sum(traded)/sum(mate_deaths) = 3i/6i = 0.5 for
		// i ≤ 6; Grace (mate_deaths 0) and Heidi (absent row) are NULL → 0.
		name: "match_trade_rate_deaths", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(mto.traded, 0) / NULLIF(mto.mate_deaths, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "percent", shortName: "Traded death %",
		interpretation: "the player's avenged deaths / the player's deaths with a teammate alive (corpus: 0.5 for i ≤ 6)",
		rows:           8, wantValues: []float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0, 0}, wantLabels: eightLabels,
	},
	{
		// D2: sum(total_damage) with the `rounds` DENOMINATOR at profile
		// scope = the POOLED micro-average 300i/72 (Σ damage ÷ Σ rounds
		// of the three identical matches). Owner rule 2026-11-16
		// superseded the mean-of-ratios ruling this row used to carry —
		// avg(adr) over the corpus's hand-written column gradient read
		// 50+5i, which is exactly why the expected values MOVED to the
		// pooled form. career_adr_sigma still reads stddev(adr): the
		// dispersion of per-match ADRs is unchanged by the ruling.
		name: "career_adr", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_total_damage')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_total_damage'))",
		scope: "profile", format: "float1", shortName: "ADR",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8,
		wantValues:     []float64{97.5, 97.5, 97.5, 97.5, 97.5, 97.5, 97.5, 97.5}, wantLabels: eightLabels,
	},
	{
		// D3: population σ over three IDENTICAL values → exactly 0
		// (the sqrt(max(…,0)) idiom clamps float noise).
		name: "career_adr_sigma", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(value) >= 2 THEN SQRT(MAX(AVG(value * value) - AVG(value) * AVG(value), 0)) END FROM metric('match_adr')) AS value",
		scope: "profile", format: "float1", shortName: "ADR σ",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0}, wantLabels: eightLabels,
	},
	{
		// Spread share: σ ÷ |mean| of the same per-match ADR. The corpus
		// repeats each player's match three times, so σ is 0 and the share
		// is 0 (the mean is positive). The NULL cases are in spread_stability_test.go.
		name: "career_adr_spread_share", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(value) >= 2 AND AVG(value) <> 0 THEN SQRT(MAX(AVG(value * value) - AVG(value) * AVG(value), 0)) / ABS(AVG(value)) END FROM metric('match_adr')) AS value",
		scope: "profile", format: "percent", shortName: "ADR spread",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0}, wantLabels: eightLabels,
	},
	{
		// D11: enemies_flashed absent from the corpus's INSERTs → 0.
		name: "career_avg_enemies_flashed", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN AVG(value) END FROM metric('match_enemies_flashed')) AS value",
		scope: "profile", format: "float1", shortName: "Flash",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{6.0, 6.0, 6.0, 6.0, 6.0, 6.0, 6.0, 6.0}, wantLabels: eightLabels,
	},
	{
		// D12: utility_damage absent from the corpus's INSERTs → 0.
		name: "career_avg_util_damage", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN AVG(value) END FROM metric('match_utility_weapon_damage')) AS value",
		scope: "profile", format: "float1", shortName: "Util",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0}, wantLabels: eightLabels,
	},
	{
		// D10 (re-pinned, backlog S10): the clutch alive count reads the
		// roster (round_player_sides) and the kill events, not a per-tick table.
		// The corpus has 72 clutches under that rule, all lost, so the
		// share is 0 over two subjects.
		name: "career_clutch_win_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_clutch_wins')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_clutches')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_clutches'))",
		scope: "profile", format: "percent", shortName: "CW%",
		interpretation: "share of the player's clutches won (corpus: 72 clutches, none won → 0)",
		rows:           2, wantAll: 0,
	},
	{
		// D4p: same pooled shape as hs_pct at profile scope (the corpus
		// is three identical matches, so pooled == per-match).
		name: "career_hs_pct", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_headshots')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')), 0) AS value",
		scope: "profile", format: "percent", shortName: "HS%",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{1.0, 0.0, 1.0, 0.0, 1.0, 0.0, 1.0, 0.0}, wantLabels: eightLabels,
	},
	{
		// D6p: all 72 career rows — same mean as the match seed here
		// (three identical matches), N the career row count.
		name: "career_kast", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kast_flags')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))",
		scope: "profile", format: "percent", shortName: "KAST%",
		interpretation: "career KAST mean over every stored round (0.5 — 36/72)",
		rows:           8, wantAll: 0.5, wantLabels: eightLabels,
	},
	{
		// D5p: pooled kills/deaths over the whole career — 2 (sums,
		// never a mean of ratios).
		name: "career_kd", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')) / MAX((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_deaths')), 1) AS value",
		scope: "profile", format: "float2", shortName: "K/D",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}, wantLabels: eightLabels,
	},
	{
		name: "career_trade_opps", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_opps')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_trade_opps'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career trade metric (corpus values pinned by the known-answer test)",
		rows:           8, wantValues: []float64{30, 60, 90, 120, 150, 180, 0, 0}, wantLabels: eightLabels,
	},
	{
		name: "career_trade_kills", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_kills')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_trade_kills'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career trade metric (corpus values pinned by the known-answer test)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24}, wantLabels: eightLabels,
	},
	{
		name: "career_trade_attempt_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_attempts')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_opps')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_trade_attempts'))",
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career trade metric (corpus values pinned by the known-answer test)",
		rows:           8, wantValues: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, math.NaN(), math.NaN()}, wantLabels: eightLabels,
	},
	{
		name: "career_traded_deaths", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_traded_deaths')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_traded_deaths'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career trade metric (corpus values pinned by the known-answer test)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 0, 0}, wantLabels: eightLabels,
	},
	{
		name: "career_trade_rate_deaths", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_traded_deaths')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_mate_deaths')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_traded_deaths'))",
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career trade metric (corpus values pinned by the known-answer test)",
		rows:           8, wantValues: []float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.5, math.NaN(), math.NaN()}, wantLabels: eightLabels,
	},
	{
		// D9: byte-identical expr to trade_rate at PROFILE scope — the
		// cross-scope ref ban forbids referencing the match seed, so the
		// join recomputes from the sources; same numbers here.
		name: "career_trade_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_kills')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_opps')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_trade_kills'))",
		scope: "profile", format: "percent", shortName: "Trade%",
		interpretation: "career trade opportunities ratio (recomputes the join — cross-scope ref ban)",
		rows:           8, wantValues: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, math.NaN(), math.NaN()},
		wantLabels: eightLabels,
	},
	// ---- inferred set, match scope (27). Corpus math (seed.sql header):
	// the per-match columns the corpus does NOT write default to 0, the
	// per-round flags are exact, and the N of a player_stats-backed seed
	// is the subject's 3 matches.
	{
		name: "match_assists", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.assists, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side)) SELECT match_id, assister AS steam_id, COUNT(*) AS assists FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "A",
		interpretation: "cross-team assist count (corpus records assists = 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_flash_assists", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), fa AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE COALESCE(fb.t_side, '') <> '' AND NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side) AND fb.victim <> '' AND fb.victim <> fb.thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(fa.n, 0) AS value FROM player_stats ps LEFT JOIN fa ON fa.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "kills by a teammate of an enemy the player's flash blinded, the kill within the 5 s window from detonation",
		rows:           0,
	},
	{
		name: "match_enemies_flashed", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.enemies_flashed, 0) AS value FROM player_stats ps LEFT JOIN (WITH bl AS (SELECT e.match_id, e.attacker, e.victim, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'enemies_flashed' AS f, COUNT(*) AS n FROM bl WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'enemies_flashed' THEN n END) AS enemies_flashed FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "blinded enemies (column absent from the corpus → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_entry_kills", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, ps.entry_kills AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Open K",
		interpretation: "first bloods (corpus: entry_kills = i per match × 3 matches = 3i — the 2026-11-18 swap of the retired opening_kills column)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24}, wantLabels: eightLabels,
	},
	{
		name: "match_entry_deaths", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, ps.entry_deaths AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Open D",
		interpretation: "first-blood victims (column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		// Open +/-: the corpus's opening deaths are 0, so it equals the opening kills (3i).
		name: "match_entry_plus_minus", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, ps.entry_kills - ps.entry_deaths AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Open +/-",
		interpretation: "Formula: sum(entry_kills) minus sum(entry_deaths) — opening kills minus opening deaths, addressed per player (no partition) — the scoreboard's Open +/- column, beside Open D.",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24}, wantLabels: eightLabels,
	},
	{
		name: "match_best_streak", expr: "SELECT player_stats.steam_id AS subject_key, '' AS dim, player_stats.best_streak AS value FROM player_stats WHERE player_stats.match_id = :match_id AND player_stats.steam_id <> '' AND NOT is_bot_key(player_stats.steam_id)",
		scope: "match", format: "int", shortName: "Streak",
		interpretation: "longest streak (column absent → 0); one player_stats row per subject-match, so max == the stored value",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_two_k", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.two_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'two_k' AS f, SUM(CASE WHEN c = 2 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'two_k' THEN n END) AS two_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "2K",
		interpretation: "rounds with exactly 2 kills (column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_three_k", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.three_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'three_k' AS f, SUM(CASE WHEN c = 3 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'three_k' THEN n END) AS three_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "3K",
		interpretation: "rounds with exactly 3 kills (column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_four_k", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.four_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'four_k' AS f, SUM(CASE WHEN c = 4 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'four_k' THEN n END) AS four_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "4K",
		interpretation: "rounds with exactly 4 kills (column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_five_k", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.five_k, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'five_k' AS f, SUM(CASE WHEN c >= 5 THEN 1 ELSE 0 END) AS n FROM ekr GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'five_k' THEN n END) AS five_k FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "5K",
		interpretation: "rounds with exactly 5 kills (column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		// The corpus writes assists = 0 in every player_round_stats row.
		name: "match_rounds_with_assist", expr: "SELECT prs.steam_id AS subject_key, '' AS dim, SUM(CASE WHEN COALESCE(f.assists, 0) > 0 THEN 1 ELSE 0 END) AS value FROM player_round_stats prs LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side)) SELECT match_id, round, assister AS steam_id, COUNT(*) AS assists FROM ak WHERE assisted_flash = 0 GROUP BY match_id, round, assister) f ON f.match_id = prs.match_id AND f.round = prs.round AND f.steam_id = prs.steam_id WHERE prs.match_id = :match_id AND prs.steam_id <> '' AND NOT is_bot_key(prs.steam_id) GROUP BY prs.steam_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "rounds with ≥1 assist (the KAST A component as a count — corpus: 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		// trade_kills = i per match for player i (1..8) → library 3i.
		name: "match_trade_kills", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, ps.trade_kills AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Trade kills",
		interpretation: "stored trade-kill count (corpus: 3i)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24},
		wantLabels: eightLabels,
	},
	{
		// Trade attempt rate: sum(attempts)/sum(opps) = 3i/30i = 0.1 for
		// i ≤ 6 (the gate: opps ≥ 10 on every match); Grace (opps 0) and
		// Heidi (absent row) are NULL → 0.
		name: "match_trade_attempt_rate", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(mto.attempts, 0) / mto.opps AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "percent", shortName: "Trade attempt %",
		interpretation: "trade attempts / trade opportunities, NULL with no opportunities (corpus: 0.1 for i ≤ 6)",
		rows:           8, wantValues: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0, 0},
		wantLabels: eightLabels,
	},
	{
		// Trade attempts: sum(attempts) = 3i for i ≤ 6 (attempts = i per
		// match); Grace 0, Heidi absent → 0.
		name: "match_trade_attempts", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(mto.attempts, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "trade opportunities in which the player damaged the killer (corpus: 3i for i ≤ 6)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 0, 0},
		wantLabels: eightLabels,
	},
	{
		// Traded deaths: sum(traded) = 3i for i ≤ 6 (traded = i per match).
		name: "match_traded_deaths", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(mto.traded, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Traded deaths",
		interpretation: "the player's deaths avenged by a teammate (corpus: 3i for i ≤ 6)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 0, 0},
		wantLabels: eightLabels,
	},
	{
		// The clutch family reads the roster rule (backlog S10). The corpus
		// has 72 clutches under it (none won); the match-scope seeds below are
		// run per match and not row-pinned here.
		name: "match_clutches", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT c.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "1vN attempt count (corpus: 72 clutches under the roster rule)",
		rows:           0,
	},
	{
		name: "match_clutch_avg_size", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT c.steam_id AS subject_key, '' AS dim, AVG(c.size) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id",
		scope: "match", format: "float1", shortName: "",
		interpretation: "mean clutch size (corpus: 72 clutches under the roster rule)",
		rows:           0,
	},
	{
		name: "match_clutch_avg_equip", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT c.steam_id AS subject_key, '' AS dim, AVG(c.equip) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id",
		scope: "match", format: "currency", shortName: "",
		interpretation: "mean held equipment value (corpus: 72 clutches under the roster rule)",
		rows:           0,
	},
	{
		// utility_events: 216 rows over 8 subjects (3 matches × 24
		// rounds × 1 detonation of each of 3 kinds ÷ 8) → 27 each.
		name: "match_util_nades", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, COUNT(*) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND (thrower <> '' AND NOT is_bot_key(utility_events.thrower)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "detonation count (corpus: 27 per subject)",
		rows:           8, wantAll: 27, wantLabels: eightLabels,
	},
	{
		name: "match_util_dmg", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, SUM(damage) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND (thrower <> '' AND NOT is_bot_key(utility_events.thrower)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "paired detonation damage (corpus: 180 per subject)",
		rows:           8, wantAll: 180, wantLabels: eightLabels,
	},
	{
		name: "match_util_flash_ms", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, thrower AS grp, SUM(flash_ms) AS v FROM utility_events WHERE utility_events.match_id = :match_id AND (thrower <> '' AND NOT is_bot_key(utility_events.thrower)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "paired blind milliseconds (corpus: 5400 per subject)",
		rows:           8, wantAll: 5400, wantLabels: eightLabels,
	},
	{
		// No weapon_drop events in the corpus → value 0; the subject's N
		// is its own event count (270/234 alternating) → not asserted.
		name: "match_weapon_drops", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, attacker AS grp, SUM(CASE WHEN (kind = 'weapon_drop') THEN 1 ELSE 0 END) AS v FROM events WHERE events.match_id = :match_id AND (attacker <> '' AND NOT is_bot_key(events.attacker)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "death-drop count (corpus: none recorded)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	// ---- inferred set, T2 (10): the corpus writes NEITHER LABEL nor
	// CLASS table (round_classifications / round_side_classes are
	// empty), so every label/class count is 0 over a LEFT JOIN that
	// keeps all 72 player-rounds (N). round_player_sides now ships
	// FILLED for every match (testdata/seed.sql — the side-split
	// oracle needs it), so the side_class_* primaries produce their
	// 8 groups per library-scope preview instead of no rows at all —
	// the value-acceptance rig with INSERTed class rows lives in
	// join_test.go TestJoinedClassificationValues.
	// ---- inferred set, profile scope (1).
	{
		name: "career_clutches", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_clutches')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_clutches'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career 1vN count (corpus: 36 clutches per player under the roster rule)",
		rows:           2, wantAll: 36,
	},
	// ---- addendum: the opening-duel trio (profile) + the victim-side
	// duel count (match).
	{
		// entry_kills = i per match (the 2026-11-18 swap of the
		// retired opening_kills column), entry_deaths absent → the
		// denominator equals the numerator, so the rate is exactly 1.
		// The exprs re-pointed opening_* → entry_* with these same
		// values — zero number movement.
		name: "career_opening_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_kills')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_kills')) + (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_deaths')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_entry_kills'))",
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career first-blood duel win share (corpus records no entry deaths → 1.0)",
		rows:           8, wantAll: 1, wantLabels: eightLabels,
	},
	{
		name: "career_openings", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_kills')) + (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_deaths')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_entry_kills'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career opening duels (corpus: 3i)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24},
		wantLabels: eightLabels,
	},
	{
		name: "career_opener_wins", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_entry_kills')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_entry_kills'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "career opening kills (corpus: 3i)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24},
		wantLabels: eightLabels,
	},
	{
		// addendum: the victim-side count — the SAME untraded rows read
		// through kill_tags_victim (subject b_steam). Every corpus
		// player appears as a victim (so 8 rows; 4 of them with value
		// 18, the other 4 with 0 — rows with no untraded duel, never a
		// missing row), and the per-subject N is that victim's own
		// kill tag rows (18/36 alternating) → not asserted.
		name: "match_untraded_deaths", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, b_steam AS grp, SUM(CASE WHEN (kind = 'untraded') THEN 1 ELSE 0 END) AS v FROM kill_tags AS kill_tags_victim WHERE kill_tags_victim.match_id = :match_id AND (b_steam <> '' AND NOT is_bot_key(kill_tags_victim.b_steam)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "unanswered deaths (b_steam side; corpus: 0,18,0,18,18,0,18,0)",
		rows:           8, wantValues: []float64{0, 18, 0, 18, 18, 0, 18, 0},
		wantLabels: eightLabels,
	},
	// ---- addendum: the M3 combat-damage conversions (match) —
	// plan §7 M3/§8, the 2026-11-17 re-pin (EIGHTY-THREE builtins /
	// 64 match + 19 profile after the same day's owner Option A
	// count-addendum extension).
	{
		// The corpus's damage and kill rows never share a tick (kills
		// at round*3000+{0..40}, damage at +{100..119}), so NOTHING
		// converts: every damage point is unconverted damage. Per
		// subject the corpus deals 9900 damage over the three
		// identical matches (3 × 3300: each player holds each damage
		// position three times). The corpus's events carry no
		// same_side stamp (DEFAULT 0 = enemy/unknown), so the wave-B
		// enemy gate changes nothing here — 9900 stands. N (the
		// subject's own event rows — the kill/blind distribution is
		// not uniform across subjects) is deliberately not asserted
		// not asserted, like untraded_deaths above; the ME0 value
		// semantics pin in combat_equivalence_test.go.
		name:  "match_dmg_no_kill",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT events.match_id AS mid, events.attacker AS grp, SUM(CASE WHEN ((events.kind = 'damage' AND events.post_match = 0) AND (NOT EXISTS (SELECT 1 FROM events AS x0 WHERE x0.match_id = events.match_id AND x0.kind = 'kill' AND x0.post_match = 0 AND x0.tick = events.tick AND x0.attacker = events.attacker AND x0.victim = events.victim)) AND (NOT (COALESCE(pa.side, '') <> '' AND COALESCE(pa.side, '') = COALESCE(pv.side, '')))) THEN events.dmg END) AS v FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND (events.attacker <> '' AND NOT is_bot_key(events.attacker)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "int", shortName: "",
		interpretation: "enemy damage that never converted into a kill (corpus: no shared tick → all damage, 9900)",
		rows:           8, wantAll: 9900, wantLabels: eightLabels,
	},
	{
		// Same corpus truth from the other side: the converted half
		// sums to 0 for everyone, so the ratio is exactly 0 (a real
		// 0 beside N — the denominator never vanishes). The wave-B
		// enemy gate sits in BOTH halves of the ratio and is a no-op
		// on this side-less corpus (every row stamps DEFAULT 0).
		// The interesting conversion semantics (same-tick actor pair)
		// are pinned in combat_equivalence_test.go against the
		// retired SQL's gated values.
		name:  "match_kill_conversion",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT events.match_id AS mid, events.attacker AS grp, 1.0*(SUM(CASE WHEN ((events.kind = 'damage' AND events.post_match = 0) AND EXISTS (SELECT 1 FROM events AS x0 WHERE x0.match_id = events.match_id AND x0.kind = 'kill' AND x0.post_match = 0 AND x0.tick = events.tick AND x0.attacker = events.attacker AND x0.victim = events.victim) AND (NOT (COALESCE(pa.side, '') <> '' AND COALESCE(pa.side, '') = COALESCE(pv.side, '')))) THEN events.dmg END)) / NULLIF((SUM(CASE WHEN ((events.kind = 'damage' AND events.post_match = 0) AND (NOT (COALESCE(pa.side, '') <> '' AND COALESCE(pa.side, '') = COALESCE(pv.side, '')))) THEN events.dmg END)), 0) AS v FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND (events.attacker <> '' AND NOT is_bot_key(events.attacker)) GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", format: "percent", shortName: "",
		interpretation: "share of this player's enemy damage that converts into kills (corpus: 0 — no shared tick)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	// ---- addendum: the Option A count addendum (16 match + 6 profile
	// rows) — owner Option A extension, 2026-11-17 (EIGHTY-THREE
	// builtins / 64 match + 19 profile; the plan's §8 does not list
	// these — an owner amendment). Corpus math: player_stats carries
	// kills = 2i, deaths = i, headshots = i, mvps = 1, total_damage =
	// 100i, damage_taken = 50i, rounds_played = 24, money_spent_total =
	// 150000 per match per player; teamkills/suicides/shots/hits/
	// flashed_times/bomb_plants/bomb_defuses/utility_damage are absent
	// → 0 (schema DEFAULT), every sum N = the 3 player_stats rows.
	{
		name: "match_kills", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.kills, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT match_id, attacker AS steam_id, COUNT(*) AS kills FROM ek GROUP BY match_id, attacker) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "K",
		interpretation: "kill count (corpus: 6i over the three identical matches)",
		rows:           8, wantValues: []float64{6, 12, 18, 24, 30, 36, 42, 48}, wantLabels: eightLabels,
	},
	{
		name: "match_deaths", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.deaths, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT match_id, victim AS steam_id, COUNT(*) AS deaths FROM k WHERE victim <> '' GROUP BY match_id, victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "D",
		interpretation: "death count (corpus: 3i)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24}, wantLabels: eightLabels,
	},
	{
		name: "match_mvps", expr: "SELECT player_stats.steam_id AS subject_key, '' AS dim, player_stats.mvps AS value FROM player_stats WHERE player_stats.match_id = :match_id AND player_stats.steam_id <> '' AND NOT is_bot_key(player_stats.steam_id)",
		scope: "match", format: "int", shortName: "MVPs",
		interpretation: "MVP award count (corpus: 1 per match → 3)",
		rows:           8, wantAll: 3, wantLabels: eightLabels,
	},
	{
		name: "match_total_damage", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.total_damage, 0) AS value FROM player_stats ps LEFT JOIN (WITH dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'total_damage' AS f, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'total_damage' THEN n END) AS total_damage FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "DMG",
		interpretation: "damage dealt (corpus: 300i)",
		rows:           8, wantValues: []float64{300, 600, 900, 1200, 1500, 1800, 2100, 2400}, wantLabels: eightLabels,
	},
	{
		name: "match_utility_weapon_damage", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.utility_damage, 0) AS value FROM player_stats ps LEFT JOIN (WITH dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'utility_damage' AS f, SUM(CASE WHEN weapon IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') THEN capped_dmg ELSE 0 END) AS n FROM edmg GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'utility_damage' THEN n END) AS utility_damage FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "Util",
		interpretation: "scoreboard Util total (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_headshots", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.headshots, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT match_id, attacker AS steam_id, SUM(headshot) AS headshots FROM ek GROUP BY match_id, attacker) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "headshot kills (corpus: 3i)",
		rows:           8, wantValues: []float64{3, 6, 9, 12, 15, 18, 21, 24}, wantLabels: eightLabels,
	},
	{
		name: "match_teamkills", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.teamkills, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'kills' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker\n    UNION ALL SELECT match_id, attacker AS steam_id, 'teamkills' AS f, COUNT(*) AS n FROM k WHERE attacker <> '' AND attacker <> victim AND COALESCE(a_side, '') <> '' AND a_side = v_side GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'kills' THEN n END) AS kills, SUM(CASE WHEN f = 'teamkills' THEN n END) AS teamkills FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "team-kill count (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_damage_taken", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.damage_taken, 0) AS value FROM player_stats ps LEFT JOIN (WITH dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, victim AS steam_id, 'damage_taken' AS f, SUM(CASE WHEN json_valid(detail_json) THEN CAST(json_extract(detail_json, '$.damageTaken') AS INTEGER) END) AS n FROM dmg WHERE victim <> '' GROUP BY match_id, victim\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'damage_taken' THEN n END) AS damage_taken FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "damage absorbed (corpus: 150i)",
		rows:           8, wantValues: []float64{150, 300, 450, 600, 750, 900, 1050, 1200}, wantLabels: eightLabels,
	},
	{
		name: "match_shots", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.shots, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (\n    SELECT match_id, attacker AS steam_id, 'shots' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0 GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'shots' THEN n END) AS shots FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "shots fired (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_hits", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.hits, 0) AS value FROM player_stats ps LEFT JOIN (WITH dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'hits' AS f, COUNT(*) AS n FROM edmg GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'hits' THEN n END) AS hits FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "shots that connected (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_rounds_played", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.rounds_played, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (\n    SELECT match_id, steam_id, 'rounds_played' AS f, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'rounds_played' THEN n END) AS rounds_played FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "rounds the player appeared in (corpus: 24 per match → 72)",
		rows:           8, wantAll: 72, wantLabels: eightLabels,
	},
	{
		name: "match_flashed_times", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.flashed_times, 0) AS value FROM player_stats ps LEFT JOIN (WITH bl AS (SELECT e.match_id, e.attacker, e.victim, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0),\nfold AS (\n    SELECT match_id, victim AS steam_id, 'flashed_times' AS f, COUNT(*) AS n FROM bl WHERE victim <> '' GROUP BY match_id, victim\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'flashed_times' THEN n END) AS flashed_times FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "times blinded (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_bomb_plants", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.bomb_plants, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (\n    SELECT match_id, attacker AS steam_id, 'bomb_plants' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = 'bomb_plant' AND e.post_match = 0 GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'bomb_plants' THEN n END) AS bomb_plants FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "bomb plants (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_bomb_defuses", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.bomb_defuses, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (\n    SELECT match_id, attacker AS steam_id, 'bomb_defuses' AS f, COUNT(*) AS n FROM events e WHERE e.match_id = :match_id AND e.kind = 'bomb_defuse' AND e.post_match = 0 GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'bomb_defuses' THEN n END) AS bomb_defuses FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "bomb defuses (corpus: column absent → 0)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	{
		name: "match_money_spent_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.money_spent_total, 0) AS value FROM player_stats ps LEFT JOIN (WITH fold AS (\n    SELECT match_id, steam_id, 'money_spent_total' AS f, SUM(spent) AS n FROM round_player_money WHERE match_id = :match_id GROUP BY match_id, steam_id\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'money_spent_total' THEN n END) AS money_spent_total FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "money spent (corpus: 150000 per match → 450000)",
		rows:           8, wantAll: 450000, wantLabels: eightLabels,
	},
	{
		name: "career_kills", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')) AS value",
		scope: "profile", format: "int", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{72.0, 36.0, 36.0, 36.0, 72.0, 36.0, 36.0, 36.0}, wantLabels: eightLabels,
	},
	{
		name: "career_deaths", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_deaths')) AS value",
		scope: "profile", format: "int", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{72.0, 36.0, 36.0, 36.0, 72.0, 36.0, 36.0, 36.0}, wantLabels: eightLabels,
	},
	{
		name: "career_assists", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_assists')) AS value",
		scope: "profile", format: "int", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0}, wantLabels: eightLabels,
	},
	{
		name: "career_total_damage", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_total_damage')) AS value",
		scope: "profile", format: "int", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{7020.0, 7020.0, 7020.0, 7020.0, 7020.0, 7020.0, 7020.0, 7020.0}, wantLabels: eightLabels,
	},
	{
		name: "career_matches", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM metric('match_won')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_won'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "matches the player appears in (corpus: 3)",
		rows:           8, wantAll: 3, wantLabels: eightLabels,
	},
	// ---- subject-axis addendum (plan §8 (M8/M4 rows), 2026-11-17):
	// the first non-player rows — subject WRITTEN, values hand-computed
	// over the corpus team stamps (sides never switch, so team = side).
	{
		// The Economy card's lost-equip total (its Formula title) over
		// the joined sources: every corpus round is decided (winner
		// alternates by parity), loser side equip 2000 after a CT win
		// (odd rounds ×12) and 2500 after a T win (even ×12):
		// 12×2000 + 12×2500 = 54000 per match; N is the GROUP's rows —
		// every economy row of the match (24 rounds × 2 sides = 48) —
		// the filter shapes the value, never N (one spelling).
		name:  "match_lost_equip",
		expr:  "SELECT '' AS subject_key, '' AS dim, v AS value FROM (SELECT round_economy.match_id AS mid, round_economy.match_id AS grp, SUM(CASE WHEN (((rounds.winner != '') AND (round_economy.side != rounds.winner)) AND (round_economy.team != '')) THEN round_economy.equip_value END) AS v FROM round_economy LEFT JOIN rounds ON round_economy.match_id = rounds.match_id AND round_economy.round = rounds.number WHERE round_economy.match_id = :match_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "match", format: "currency", shortName: "",
		interpretation: "freeze-end money lost by the losing side over decided, team-known rounds — the card total, addressed per match (over the joined sources)",
		rows:           3, wantAll: 54000, wantLabels: "1,2,3",
	},
	{
		// The Economy card's per-team force half: team ct wins only
		// round 3 of its three force rounds (1/3), team t wins rounds 2
		// and 4 (2/3); match 1 carries no class rows (join_test's
		// classification rig owns that match's analysis tables) — two
		// matches × two teams, N = the team's classified rounds.
		name:  "team_force_win_rate",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = 'force') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = 'force') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "force-buy rounds won ÷ that team's own force rounds — the card's per-team force rate (over the joined sources)",
		rows:           4, wantValues: []float64{1.0 / 3, 2.0 / 3, 1.0 / 3, 2.0 / 3}, wantLabels: "ct,t,ct,t",
	},
	{
		// Buy-class team win rate (CR-043): the team_force_win_rate definition for the pistol class.
		name:  "team_pistol_win_rate",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = 'pistol') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = 'pistol') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "pistol-buy rounds won ÷ that team's own pistol-buy rounds — per-team pistol win rate (over the joined sources)",
		rows:           0,
	},
	{
		// Buy-class team win rate (CR-043): the team_force_win_rate definition for the eco class.
		name:  "team_eco_win_rate",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = 'eco') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = 'eco') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "eco-buy rounds won ÷ that team's own eco-buy rounds — per-team eco win rate (over the joined sources)",
		rows:           0,
	},
	{
		// Buy-class team win rate (CR-043): the team_force_win_rate definition for the full class.
		name:  "team_full_win_rate",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = 'full') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = 'full') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "full-buy rounds won ÷ that team's own full-buy rounds — per-team full buy win rate (over the joined sources)",
		rows:           0,
	},
	{
		// Buy-class team win rate (CR-043): the team_force_win_rate definition for the hero class.
		name:  "team_hero_win_rate",
		expr:  "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class = 'hero') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class = 'hero') THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "hero-buy rounds won ÷ that team's own hero-buy rounds — per-team hero buy win rate (over the joined sources)",
		rows:           0,
	},
	{
		name: "team_buy_class_win_rate", expr: `WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '' AND rsc.class <> '' AND rsc.team <> '' AND rd.winner <> '') SELECT pc.team AS subject_key, pc.cls AS dim, 1.0 * SUM(pc.won) / COUNT(*) AS value FROM pc GROUP BY pc.team, pc.cls`,
		scope: "match", subject: "team", partition: "class", format: "percent", shortName: "",
		interpretation: "Buy class win % — rounds won ÷ rounds played in each buy class by that team (dim = class), over the joined sources.",
		rows:           0,
	},
	{
		name: "team_buy_class_rounds", expr: `WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '' AND rsc.class <> '' AND rsc.team <> '') SELECT pc.team AS subject_key, pc.cls AS dim, COUNT(*) AS value FROM pc GROUP BY pc.team, pc.cls`,
		scope: "match", subject: "team", partition: "class", format: "int", shortName: "",
		interpretation: "Rounds by buy class — rounds with a recorded winner that team played in each class (dim = class), over the joined sources.",
		rows:           0,
	},
	{
		name: "team_buy_class_avg_equip", expr: `WITH pc AS (SELECT rsc.team AS team, rsc.class AS cls, CASE WHEN rd.winner = rsc.side THEN 1 ELSE 0 END AS won, re.equip_value AS equip FROM round_side_classes AS rsc JOIN rounds AS rd ON rd.match_id = rsc.match_id AND rd.number = rsc.round LEFT JOIN round_economy AS re ON re.match_id = rsc.match_id AND re.round = rsc.round AND re.side = rsc.side WHERE rsc.match_id = :match_id AND rsc.side <> '' AND rsc.class <> '' AND rsc.team <> '' AND rd.winner <> '') SELECT pc.team AS subject_key, pc.cls AS dim, AVG(pc.equip) AS value FROM pc GROUP BY pc.team, pc.cls`,
		scope: "match", subject: "team", partition: "class", format: "currency", shortName: "",
		interpretation: "Average equipment by buy class — the mean round_economy equipment of that team side in each class (dim = class), over the joined sources.",
		rows:           0,
	},
	{
		name: "match_counter_strafe_rate", expr: matchCounterStrafeExpr,
		scope: "match", format: "percent", shortName: "Counter-strafe %",
		interpretation: "Per player per match: shots fired below the counter-strafe threshold over shots fired with a sampled speed and a known weapon (over the joined sources).",
		rows:           0,
	},
	{
		// The profile Win% card's ratio over the won stamp: the corpus
		// matches are all 12-12 ties (won = 0 — a tie is not a win,
		// models.WinFor), so every career row is 0/3.
		name: "career_win_pct", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_won')) / NULLIF((SELECT COUNT(*) FROM metric('match_won')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_won'))",
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career wins ÷ matches played — the profile Win% card's stored twin (ties are no wins → 0 over the tied corpus)",
		rows:           8, wantAll: 0, wantLabels: eightLabels,
	},
	// ---- identity addendum (plan §8 (M1 identity row), 2026-11-17):
	// the five M1 top-card seeds — subject=match, format=identity, rows
	// = 3 (one identity per match), N = 8 (the pool the argmax chose
	// from — every player_stats row of the match), labels = the
	// WINNER's name per match. Corpus math (seed.sql): kills = 2i and
	// adr = 50+5i rise with i, so Heidi (i=8) leads both outright
	// (16 kills / 90 ADR); utility_damage is absent (= 0) and mvps is
	// 1 for every player, so those two TIE across
	// all eight and the deterministic tie-break (player key ASC) names
	// Alice (…001), while entry_kills = i (the 2026-11-18 swap of the
	// retired opening_kills column) has Heidi leading at 8. The
	// engine-side pins (emission, refusal set,
	// filtered pool, empty pool) live in argmax_test.go.
	{
		name: "match_top_fragger", expr: "SELECT '' AS subject_key, '' AS dim, v AS value, idkey AS idkey FROM (SELECT mid, grp, idkey, v FROM (SELECT match_id AS mid, match_id AS grp, steam_id AS idkey, kills AS v, ROW_NUMBER() OVER (PARTITION BY match_id ORDER BY kills DESC, steam_id ASC) AS rn FROM (SELECT ps.match_id, ps.steam_id, ps.side, ps.name, ps.mvps, ps.score, ps.entry_kills, ps.entry_deaths, ps.trade_kills, ps.best_streak, ps.team, ps.won, ps.map, COALESCE(f.kills, 0) AS kills\n  FROM player_stats ps\n  LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0),\nek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)),\nfold AS (\n    SELECT match_id, attacker AS steam_id, 'kills' AS f, COUNT(*) AS n FROM ek GROUP BY match_id, attacker\n  )\n  SELECT match_id, steam_id, SUM(CASE WHEN f = 'kills' THEN n END) AS kills FROM fold GROUP BY match_id, steam_id) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id\n  WHERE ps.match_id = :match_id) player_stats WHERE player_stats.match_id = :match_id AND (player_stats.steam_id <> '' AND NOT is_bot_key(player_stats.steam_id))) WHERE rn = 1 ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "match", format: "identity", shortName: "",
		interpretation: "the match's leading fragger by stored kills (corpus: Heidi, 16 kills, over the 8-player pool)",
		rows:           3, wantValues: []float64{16, 16, 16}, wantLabels: "Heidi,Heidi,Heidi",
	},
	// ---- partition addendum (plan §8 (M5/M6 rows), 2026-11-17): the
	// five side- and five map-partitioned profile seeds. The corpus
	// fills every stamp (testdata/seed.sql extension): each player sits
	// on ONE side all career (side_switches 0 — players 1-4 ct, 5-8 t),
	// so each side seed yields ONE dim row per player (N = their 72
	// rounds), while every player meets all THREE maps (one match each
	// — de_dust2 < de_inferno < de_mirage by dim ASC), so each map
	// seed yields three rows per player (N = 1 match). The corpus
	// matches are 12-12 ties, so every win cell is 0 (models.WinFor).
	{
		name: "career_side_rounds", expr: "SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_side_rounds') GROUP BY dim",
		scope: "profile", partition: "side", format: "int", shortName: "",
		interpretation: "rounds played on the player's side (all 72 career rounds sit on one side)",
		rows:           8, wantAll: 72, wantLabels: eightLabels,
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		// 36 of the player's 72 rounds were won by their side (winners
		// alternate by round parity) → 0.5.
		name: "career_side_win_pct", expr: "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / NULLIF(d.s, 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_won') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) d ON d.dim = n.dim",
		scope: "profile", partition: "side", format: "percent", shortName: "",
		interpretation: "rounds won on the side ÷ rounds played on it (36/72)",
		rows:           8, wantAll: 0.5, wantLabels: eightLabels,
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		// 4320 damage over 72 rounds = 60.0 — the pooled side ADR the
		// Sides card's ADR cell showed (SUM(dmg)/COUNT(*), never a mean
		// of per-match values).
		name: "career_side_adr", expr: "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / NULLIF(d.s, 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_dmg') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) d ON d.dim = n.dim",
		scope: "profile", partition: "side", format: "float1", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{97.5, 97.5, 97.5, 97.5, 97.5, 97.5, 97.5, 97.5}, wantLabels: eightLabels,
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		// 36 KAST rounds of 72 → 0.5 (the percent fraction the display
		// scales ×100 — the seed.sql header's 0.5 KAST mean).
		name: "career_side_kast", expr: "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / NULLIF(d.s, 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_kast') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) d ON d.dim = n.dim",
		scope: "profile", partition: "side", format: "percent", shortName: "",
		interpretation: "share of the side's rounds with a K, A, T or S (36/72)",
		rows:           8, wantAll: 0.5, wantLabels: eightLabels,
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		// 72 kills / 18 deaths — the floored denominator the Sides
		// card used (kills / max(deaths, 1)); the corpus's 18 deaths
		// never hit the floor, the seed's max() pins the spelling.
		name: "career_side_kd", expr: "SELECT :steam_id AS subject_key, k.dim AS dim, 1.0 * k.s / NULLIF(MAX(d.s, 1), 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_kills') GROUP BY dim) k JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_deaths') GROUP BY dim) d ON d.dim = k.dim",
		scope: "profile", partition: "side", format: "float2", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           8, wantValues: []float64{1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}, wantLabels: eightLabels,
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		name: "career_map_matches", expr: "SELECT :steam_id AS subject_key, dim AS dim, COUNT(*) AS value FROM metric('match_map_won') GROUP BY dim",
		scope: "profile", partition: "map", format: "int", shortName: "",
		interpretation: "matches played on the map (one match per map in the corpus)",
		rows:           24, wantAll: 1, wantDims: threeMapDims,
	},
	{
		name: "career_map_win_pct", expr: "SELECT :steam_id AS subject_key, dim AS dim, 1.0 * SUM(value) / NULLIF(COUNT(*), 0) AS value FROM metric('match_map_won') GROUP BY dim",
		scope: "profile", partition: "map", format: "percent", shortName: "",
		interpretation: "matches won ÷ played on the map (tied corpus → 0/1)",
		rows:           24, wantAll: 0, wantDims: threeMapDims,
	},
	{
		// The Maps card's pooled micro-average: Σ damage over the map's
		// matches ÷ their counted rounds — 100i damage / 24 rounds per
		// player (the `rounds` denominator, dim-scoped by emitDenom to
		// the map's matches — never a mean of per-match ADRs).
		name: "career_map_adr", expr: "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / NULLIF(d.s, 0) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_map_damage') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('match_map_rounds') GROUP BY dim) d ON d.dim = n.dim",
		scope: "profile", partition: "map", format: "float1", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           24, wantValues: mapADRValues, wantDims: threeMapDims,
	},
	{
		// kills = 2i, deaths = i per match → 2i/i = 2 on every map.
		name: "career_map_kd", expr: "SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * n.s / MAX(d.s, 1) AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_map_kills') GROUP BY dim) n JOIN (SELECT dim, SUM(value) AS s FROM metric('match_map_deaths') GROUP BY dim) d ON d.dim = n.dim",
		scope: "profile", partition: "map", format: "float2", shortName: "",
		interpretation: "event-derived over the corpus events (the retired player_stats literal is not the truth)",
		rows:           24, wantValues: []float64{1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}, wantDims: threeMapDims,
	},
	// ---- weapon addendum (plan §8 (M7 row) behind the M7 gate,
	// 2026-11-17): the two columns the golden gate proved EXACTLY equal
	// to the fold. Corpus structure: every player fires one kill weapon
	// per round-half mirrored across teams (alice/eve ak47+usp,
	// bob/frank awp, carol/grace m4a1, dave/heidi deagle — 12 kills per
	// match per group × 3), every player ALSO carries a flashbang group
	// (blind/damage events only → 0 kills beside N — the group is real,
	// the filter counted nothing), and the headshot flag lands on the
	// ak47/usp/m4a1 kills only (awp/deagle none). N varies per group
	// (that group's event rows — 216/180/36/18 here), so these entries
	// pin values + dims + labels and leave N to the group structure.
	{
		name: "career_weapon_kills", expr: "SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_weapon_kills') GROUP BY dim",
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "enemy kills per weapon (12 per match per kill group × 3; flashbang groups carry 0 kills)",
		rows:           24, wantValues: []float64{36.0, 0.0, 36.0, 0.0, 36.0, 0.0, 0.0, 0.0, 36.0, 0.0, 36.0, 0.0, 36.0, 0.0, 36.0, 0.0, 36.0, 0.0, 0.0, 0.0, 36.0, 0.0, 36.0, 0.0}, wantLabels: "Alice,Alice,Alice,Bob,Bob,Bob,Carol,Carol,Carol,Dave,Dave,Dave,Eve,Eve,Eve,Frank,Frank,Frank,Grace,Grace,Grace,Heidi,Heidi,Heidi",
		wantDims: []string{"ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang", "ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang"},
	},
	{
		name: "career_weapon_headshots", expr: "SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_weapon_headshots') GROUP BY dim",
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "enemy headshot kills per weapon (ak47/usp/m4a1 headshot, awp/deagle none in the corpus)",
		rows:           24, wantValues: []float64{36.0, 0.0, 36.0, 0.0, 0.0, 0.0, 0.0, 0.0, 36.0, 0.0, 0.0, 0.0, 36.0, 0.0, 36.0, 0.0, 0.0, 0.0, 0.0, 0.0, 36.0, 0.0, 0.0, 0.0}, wantLabels: "Alice,Alice,Alice,Bob,Bob,Bob,Carol,Carol,Carol,Dave,Dave,Dave,Eve,Eve,Eve,Frank,Frank,Frank,Grace,Grace,Grace,Heidi,Heidi,Heidi",
		wantDims: []string{"ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang", "ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang"},
	},
	{
		name: "career_weapon_hit_location", expr: `WITH hw AS (SELECT e.weapon AS weapon, e.hitgroup AS hitgroup FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND e.weapon <> 'World' AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), wg AS (SELECT weapon, hitgroup, COUNT(*) AS n FROM hw GROUP BY weapon, hitgroup) SELECT :steam_id AS subject_key, weapon || ' · ' || hitgroup AS dim, 1.0 * n / SUM(n) OVER (PARTITION BY weapon) AS value FROM wg`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "corpus damage rows carry no hitgroup, so each player has one (weapon, '') share of 1",
		rows:           8, wantAll: 1.0,
	},
	// ---- M7 weapon-damage flip (plan §8 (M7 row), 2026-11-18): the
	// third weapon column, exact after the capped_dmg ingest stamp
	// closed the gate (Δ4509 = HP-cap 4330 + known-side team 164 +
	// post-match 15). Corpus math (testdata/seed.sql — every damage
	// row now stamps capped_dmg): the cap replay per round (victim HP
	// starts 100, credit = min(dmg, HP), HP -= dmg) turns Σ raw 79200
	// into Σ credit 56160; the pattern is symmetric across the roster,
	// so every player's career ak47 credit is 3 × 2340 = 7020 and the
	// non-ak47 dims (kill/blind weapons, no damage rows) carry 0 beside
	// N. Same group structure as weapon_kills — identical dims/labels.
	{
		name: "career_weapon_damage", expr: "SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric('match_weapon_damage') GROUP BY dim",
		scope: "profile", partition: "weapon", format: "int", shortName: "",
		interpretation: "enemy HP-capped damage per weapon (ak47 7020 per player career — 3 matches × 2340; raw Σ 79200 caps to 56160)",
		rows:           24, wantValues: []float64{7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN(), 7020.0, math.NaN(), math.NaN()}, wantLabels: "Alice,Alice,Alice,Bob,Bob,Bob,Carol,Carol,Carol,Dave,Dave,Dave,Eve,Eve,Eve,Frank,Frank,Frank,Grace,Grace,Grace,Heidi,Heidi,Heidi",
		wantDims: []string{"ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang", "ak47", "flashbang", "usp", "ak47", "awp", "flashbang", "ak47", "flashbang", "m4a1", "ak47", "deagle", "flashbang"},
	},
	{
		name: "career_teammate_win_with", expr: `WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' WHERE me.steam_id = :steam_id AND me.side <> '' AND r.winner <> ''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS partner, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, 1.0 * wt.w / wt.n AS value FROM wt CROSS JOIN tot`,
		scope: "profile", partition: "partner", format: "percent", shortName: "",
		interpretation: "round-level partner rows: the subject's round win rate with each partner (72 rounds, 36 won, so 0.5; bots are never partners)",
		rows:           24, wantValues: []float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5},
		wantDims: []string{"76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007"},
	},
	{
		name: "career_teammate_win_without", expr: `WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' WHERE me.steam_id = :steam_id AND me.side <> '' AND r.winner <> ''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS partner, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, 1.0 * (tot.w - wt.w) / (tot.n - wt.n) AS value FROM wt CROSS JOIN tot`,
		scope: "profile", partition: "partner", format: "percent", shortName: "",
		interpretation: "round-level partner rows: every corpus partner shares the subject's side for all 72 rounds, so no round is without a partner and each value is NULL (bots are never partners)",
		rows:           24, wantValues: []float64{math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN()},
		wantDims: []string{"76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007"},
	},
	{
		name: "career_teammate_matches", expr: `WITH pr AS (SELECT DISTINCT me.match_id AS mid, me.round AS rnd, me.side AS side FROM round_player_sides AS me JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' WHERE me.steam_id = :steam_id AND me.side <> ''), wt AS (SELECT o.steam_id AS partner, COUNT(DISTINCT pr.mid) AS n FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side = pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.partner AS dim, wt.n AS value FROM wt`,
		scope: "profile", partition: "partner", format: "int", shortName: "",
		interpretation: "match-level partner rows: the subject shares a side with each corpus partner in all 3 matches, so each value is 3 (bots are never partners)",
		rows:           24, wantValues: []float64{3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0},
		wantDims: []string{"76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007"},
	},
	{
		name: "career_matchup_kills", expr: `WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim) SELECT :steam_id AS subject_key, ek.victim AS dim, COUNT(*) AS value FROM ek WHERE ek.attacker = :steam_id AND ek.a_side <> '' AND ek.v_side <> '' AND ek.a_side <> ek.v_side AND EXISTS (SELECT 1 FROM players AS pl WHERE pl.match_id = ek.match_id AND pl.steam_id = ek.victim AND pl.is_bot = 0) GROUP BY ek.victim`,
		scope: "profile", partition: "opponent", format: "int", shortName: "",
		interpretation: "opponent rows per player (humans only); one row per opponent with at least one kill",
		rows:           8, wantValues: []float64{72.0, 36.0, 36.0, 36.0, 72.0, 36.0, 36.0, 36.0},
		wantDims: []string{"76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004"},
	},
	{
		name: "career_matchup_deaths", expr: `WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim) SELECT :steam_id AS subject_key, ek.attacker AS dim, COUNT(*) AS value FROM ek WHERE ek.victim = :steam_id AND ek.a_side <> '' AND ek.v_side <> '' AND ek.a_side <> ek.v_side AND EXISTS (SELECT 1 FROM players AS pl WHERE pl.match_id = ek.match_id AND pl.steam_id = ek.attacker AND pl.is_bot = 0) GROUP BY ek.attacker`,
		scope: "profile", partition: "opponent", format: "int", shortName: "",
		interpretation: "opponent rows per player (humans only); one row per opponent with at least one kill",
		rows:           8, wantValues: []float64{72.0, 36.0, 36.0, 36.0, 72.0, 36.0, 36.0, 36.0},
		wantDims: []string{"76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004"},
	},
	{
		name: "career_matchup_kd", expr: `WITH ek AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim), mt AS (SELECT o.steam_id AS opp, me.match_id AS mid, me.round AS rnd FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND m.status = 'ready' JOIN round_player_sides AS o ON o.match_id = me.match_id AND o.round = me.round AND o.side <> '' AND o.side <> me.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 WHERE me.steam_id = :steam_id AND me.side <> ''), ms AS (SELECT opp, COUNT(DISTINCT mid) AS matches, COUNT(*) AS rounds FROM mt GROUP BY opp), kc AS (SELECT ek.victim AS opp, COUNT(*) AS n FROM ek WHERE ek.attacker = :steam_id AND ek.a_side <> '' AND ek.v_side <> '' AND ek.a_side <> ek.v_side GROUP BY ek.victim), dc AS (SELECT ek.attacker AS opp, COUNT(*) AS n FROM ek WHERE ek.victim = :steam_id AND ek.a_side <> '' AND ek.v_side <> '' AND ek.a_side <> ek.v_side GROUP BY ek.attacker) SELECT :steam_id AS subject_key, ms.opp AS dim, 1.0 * COALESCE(kc.n, 0) / MAX(COALESCE(dc.n, 0), 1) AS value FROM ms LEFT JOIN kc ON kc.opp = ms.opp LEFT JOIN dc ON dc.opp = ms.opp`,
		scope: "profile", partition: "opponent", format: "float2", shortName: "",
		interpretation: "opponent rows per player (humans only); NULL with no meeting rounds",
		rows:           32, wantValues: []float64{1.0, 0, 0, 0, 0, 1.0, 0, 0, 0, 0, 1.0, 0, 0, 0, 0, 1.0, 1.0, 0, 0, 0, 0, 1.0, 0, 0, 0, 0, 1.0, 0, 0, 0, 0, 1.0},
		wantDims: []string{"76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004"},
	},
	{
		// 4.12 matches faced: the distinct matches in which the opponent was on the other side of the subject in some round.
		name: "career_matchup_matches", expr: `WITH mt AS (SELECT o.steam_id AS opp, me.match_id AS mid FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND m.status = 'ready' JOIN round_player_sides AS o ON o.match_id = me.match_id AND o.round = me.round AND o.side <> '' AND o.side <> me.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 WHERE me.steam_id = :steam_id AND me.side <> '') SELECT :steam_id AS subject_key, opp AS dim, COUNT(DISTINCT mid) AS value FROM mt GROUP BY opp`,
		scope: "profile", partition: "opponent", format: "int", shortName: "",
		interpretation: "opponent rows per player (humans only); one row per opponent met in a round on opposing sides",
		rows:           32, wantValues: []float64{3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0, 3.0},
		wantDims: []string{"76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000005", "76561198000000006", "76561198000000007", "76561198000000008", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004", "76561198000000001", "76561198000000002", "76561198000000003", "76561198000000004"},
	},
	// ---- 4.5 clutch seeds (2026-11-28): by size, and the team clutch win rate.
	{
		name: "match_clutch_situations_by_size", expr: store.ClutchCTE + " " + `SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, COUNT(*) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id, c.size`,
		scope: "match", partition: "size", format: "int", shortName: "",
		interpretation: "4.5 clutch match-scope input or team rate: checked per match by the synthetic clutch tests (clutch_size_metrics_test.go)",
		rows:           0,
	},
	{
		name: "match_clutch_wins_by_size", expr: store.ClutchCTE + " " + `SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, SUM(c.won) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id, c.size`,
		scope: "match", partition: "size", format: "int", shortName: "",
		interpretation: "4.5 clutch match-scope input or team rate: checked per match by the synthetic clutch tests (clutch_size_metrics_test.go)",
		rows:           0,
	},
	{
		name: "team_clutch_win_rate", expr: store.ClutchCTE + " " + `SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT rps.match_id AS mid, rsc.team AS grp, 1.0 * SUM(c.won) / COUNT(*) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '' GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id`,
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "4.5 clutch match-scope input or team rate: checked per match by the synthetic clutch tests (clutch_size_metrics_test.go)",
		rows:           0,
	},
	{
		name: "career_clutch_situations_by_size", expr: `SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric('match_clutch_situations_by_size') GROUP BY dim`,
		scope: "profile", partition: "size", format: "int", shortName: "",
		interpretation: "4.5 clutch situations by size on the golden corpus: players 4 and 8 each have 36 size-4 (1v4) situations",
		rows:           2, wantValues: []float64{36, 36}, wantDims: []string{"4", "4"},
	},
	{
		name: "career_clutch_win_rate_by_size", expr: `WITH s AS (SELECT dim AS dim, SUM(value) AS n FROM metric('match_clutch_situations_by_size') GROUP BY dim), w AS (SELECT dim AS dim, SUM(value) AS won FROM metric('match_clutch_wins_by_size') GROUP BY dim) SELECT :steam_id AS subject_key, s.dim AS dim, 1.0 * COALESCE(w.won, 0) / s.n AS value FROM s LEFT JOIN w ON w.dim = s.dim`,
		scope: "profile", partition: "size", format: "percent", shortName: "",
		interpretation: "4.5 clutch win rate by size on the golden corpus: the 36 size-4 situations of players 4 and 8 were all lost",
		rows:           2, wantAll: 0, wantDims: []string{"4", "4"},
	},
	// ---- openings and clutch losses (2026-11-29): the clutch losses by size and the career opening rates.
	{
		name: "match_clutch_losses_by_size", expr: store.ClutchCTE + " " + `SELECT c.steam_id AS subject_key, CAST(c.size AS TEXT) AS dim, SUM(CASE WHEN c.won = 0 THEN 1 ELSE 0 END) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id, c.size`,
		scope: "match", partition: "size", format: "int", shortName: "",
		interpretation: "match-scope clutch losses by size: checked per match by the synthetic clutch tests (openings_clutch_losses_test.go)",
		rows:           0,
	},
	{
		name: "career_clutch_losses_by_size", expr: `SELECT :steam_id AS subject_key, dim AS dim, SUM(value) AS value FROM metric('match_clutch_losses_by_size') GROUP BY dim`,
		scope: "profile", partition: "size", format: "int", shortName: "",
		interpretation: "clutches lost by size on the golden corpus: players 4 and 8 each lost their 36 size-4 situations",
		rows:           2, wantValues: []float64{36, 36}, wantDims: []string{"4", "4"},
	},
	{
		name: "match_opening_deaths", expr: `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') SELECT ps.steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM op WHERE op.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)`,
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "match-scope opening deaths: checked per match by the synthetic opening tests (openings_clutch_losses_test.go)",
		rows:           0,
	},
	{
		name: "match_traded_opening_deaths", expr: `WITH tod AS (SELECT o.b_steam AS victim FROM kill_tags o JOIN kill_tags t ON t.match_id = o.match_id AND t.round = o.round AND t.tick = o.tick AND t.a_steam = o.a_steam AND t.b_steam = o.b_steam AND t.kind = 'traded' WHERE o.match_id = :match_id AND o.kind = 'opening' AND o.a_steam <> '' AND o.b_steam <> '') SELECT ps.steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM tod WHERE tod.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)`,
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "match-scope traded opening deaths: checked per match by the synthetic opening tests (openings_clutch_losses_test.go)",
		rows:           0,
	},
	{
		name: "career_opening_attempt_pct", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_opening_attempts')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career opening attempts per round on the synthetic corpus: 0.25 for each of the eight humans (one opening engagement every four rounds)",
		rows:           8, wantAll: 0.25, wantLabels: eightLabels,
	},
	{
		name: "career_opening_death_rate", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_opening_deaths')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career opening deaths per round on the synthetic corpus: 0.25 for players 2, 4, 5 and 7 (one opening death every four rounds), 0 for 1, 3, 6 and 8",
		rows:           8, wantValues: []float64{0, 0.25, 0, 0.25, 0.25, 0, 0.25, 0}, wantLabels: eightLabels,
	},
	{
		name: "career_traded_opening_death_rate", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_traded_opening_deaths')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_opening_deaths')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_opening_deaths'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "career traded opening deaths on the synthetic corpus: NULL for players 1, 3, 6 and 8 (no opening deaths), 0 for 2, 4, 5 and 7 (none answered)",
		rows:           8, wantValues: []float64{math.NaN(), 0, math.NaN(), 0, 0, math.NaN(), 0, math.NaN()}, wantLabels: eightLabels,
	},
	// ---- profile utility career (2026-11-29): the P7 Utility panel's career rows and their per-match count inputs.
	{
		name: "match_flash_successes", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), sc AS (SELECT thrower AS steam_id, COUNT(DISTINCT fseq) AS n FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower AND floor_ok = 1 GROUP BY thrower) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(sc.n, 0) AS value FROM player_stats ps LEFT JOIN sc ON sc.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Flash successes: 2 of the 10 flashes thrown by F on the utility fixture",
		rows:           0,
	},
	{
		name: "match_enemies_blinded", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), eb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, victim, btick FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower AND floor_ok = 1) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(eb.n, 0) AS value FROM player_stats ps LEFT JOIN eb ON eb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Enemy blinds of 0.3 s or more by F on the utility fixture: 4",
		rows:           0,
	},
	{
		name: "match_enemy_blind_ms", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), bt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(bt.ms, 0) AS value FROM player_stats ps LEFT JOIN bt ON bt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Enemy blind time by F on the utility fixture: 15270 ms",
		rows:           0,
	},
	{
		name: "match_he_damage", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(ht.dmg, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind = 'he' GROUP BY thrower) ht ON ht.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "HE damage by F on the utility fixture: 40",
		rows:           0,
	},
	{
		name: "match_utility_damage", expr: "WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 LEFT JOIN round_player_sides sa ON sa.match_id = d.match_id AND sa.round = d.round AND sa.steam_id = d.attacker LEFT JOIN round_player_sides sv ON sv.match_id = d.match_id AND sv.round = d.round AND sv.steam_id = d.victim WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND ((ue.kind = 'he' AND d.weapon = 'HE Grenade') OR (ue.kind = 'molotov' AND d.weapon IN ('Molotov', 'Incendiary Grenade')) OR (ue.kind = 'flash' AND d.weapon = 'Flashbang') OR (ue.kind = 'smoke' AND d.weapon = 'Smoke Grenade') OR (ue.kind = 'decoy' AND d.weapon = 'Decoy Grenade')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN ('he', 'molotov') GROUP BY thrower) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0) AS value FROM player_stats ps LEFT JOIN pst ON pst.steam_id = ps.steam_id LEFT JOIN enr ON enr.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Utility damage by F on the utility fixture: 41 (HE 40 + en-route 1)",
		rows:           0,
	},
	{
		name: "match_unused_utility_value", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN 'Flashbang' THEN 200 WHEN 'Smoke Grenade' THEN 300 WHEN 'HE Grenade' THEN 300 WHEN 'Molotov' THEN 400 WHEN 'Incendiary Grenade' THEN 500 WHEN 'Decoy Grenade' THEN 50 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "list value of utility held at each death; the thrown fixture (utility_thrown_test.go) is the known answer",
		rows:           0,
	},
	{
		name: "match_unused_smoke_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Smoke Grenade' THEN 300 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list price of Smoke Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "match_unused_he_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'HE Grenade' THEN 300 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list price of HE Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "match_unused_molotov_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Molotov' THEN 400 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list price of Molotov held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "match_unused_incendiary_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Incendiary Grenade' THEN 500 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list price of Incendiary Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "match_unused_decoy_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Decoy Grenade' THEN 50 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list price of Decoy Grenade held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "match_unused_utility_total", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.util, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN 'Flashbang' THEN 200 WHEN 'Smoke Grenade' THEN 300 WHEN 'HE Grenade' THEN 300 WHEN 'Molotov' THEN 400 WHEN 'Incendiary Grenade' THEN 500 WHEN 'Decoy Grenade' THEN 50 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: sum of the list prices of utility held at each counted death across the match (a total, not an average); 0 with no deaths; lower is better. addressed per player.",
		rows:           0,
	},
	{
		name: "career_flash_success_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flash_successes')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flashes_thrown')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flashes_thrown'))",
		scope: "profile", format: "percent", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_team_flash_rate", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('team_flashes')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flashes_thrown')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flashes_thrown'))",
		scope: "profile", format: "float2", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_enemies_blinded_per_flash", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_enemies_blinded')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flashes_thrown')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flashes_thrown'))",
		scope: "profile", format: "float2", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_enemy_blind_time_per_flash", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_enemy_blind_ms')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flashes_thrown')), 0) / 1000.0 AS value WHERE EXISTS (SELECT 1 FROM metric('match_flashes_thrown'))",
		scope: "profile", format: "float2", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_blind_kills", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_blind_kills')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_blind_kills'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_flash_assists", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flash_assists')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flash_assists'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_self_flashes", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_self_flashes')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_self_flashes'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_he_damage_per_he", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_he_damage')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_he_thrown')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_he_thrown'))",
		scope: "profile", format: "float1", shortName: "",
		interpretation: "20 damage per HE for each of the eight humans",
		rows:           8, wantAll: 20,
	},
	{
		name: "career_utility_damage_per_round", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_utility_damage')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))",
		scope: "profile", format: "float1", shortName: "",
		interpretation: "2.5 utility damage per round for each of the eight humans",
		rows:           8, wantAll: 2.5,
	},
	{
		name: "career_unused_utility_per_round", expr: "SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_unused_utility_value')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))",
		scope: "profile", format: "currency", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_flashes_thrown", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flashes_thrown')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flashes_thrown'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "9 flashes thrown by each of the eight humans",
		rows:           8, wantAll: 9,
	},
	{
		name: "career_smokes_thrown", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_smokes_thrown')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_smokes_thrown'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "9 smokes thrown by each of the eight humans",
		rows:           8, wantAll: 9,
	},
	{
		name: "career_he_thrown", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_he_thrown')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_he_thrown'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "9 HE thrown by each of the eight humans",
		rows:           8, wantAll: 9,
	},
	{
		name: "career_molotovs_thrown", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_molotovs_thrown')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_molotovs_thrown'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_decoys_thrown", expr: "SELECT :steam_id AS subject_key, '' AS dim, (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_decoys_thrown')) AS value WHERE EXISTS (SELECT 1 FROM metric('match_decoys_thrown'))",
		scope: "profile", format: "int", shortName: "",
		interpretation: "0 for each of the eight humans",
		rows:           8, wantAll: 0,
	},
	// ---- grammar addendum (plan §8 (M8 rows), 2026-11-17): the two
	// M8 rows Phase 4 reported NOT expressible, now over the next()
	// round window and the diff() row difference. Corpus math
	// (testdata/seed.sql): the shared corpus writes NEITHER
	// classification rows (see the T2 note above — join_test's rig owns
	// match 1's labels) NOR consecutive same-side wins (winners
	// alternate by parity), so pistol_hold's two counts are 0/0 → the
	// honest empty-set 0 beside N (24 rounds of the group), and
	// avg_equip_gap is (12 × +500) + (12 × −500) over the 24 decided
	// rounds → exactly 0 (equip 2500 ct / 2000 t every round: +500 on
	// each odd CT win, −500 on each even T win — a non-directional
	// subtraction would read +500 here, so the orientation is pinned).
	// The DISCRIMINATING hand-computed cases (a HELD pistol round, an
	// upset round the loser's fatter buy loses, an undecided round the
	// card skips) live in econ_equivalence_test.go's dedicated fixture
	// — the alternation and the empty label table make them
	// structurally unreachable on the shared corpus.
	// ---- view-aggregate relocation addendum (ME8 exception audit,
	// 2026-11-18): the force card's per-team count pairs — the last
	// view-computed card numbers, relocated onto seeds under the
	// view-aggregate rule's third clause (the discriminating shapes —
	// a side switch, both teams force-buying, an analyzed zero-force
	// match, the unanalyzed absence — live in econ_equivalence_test.go).
	// Corpus math (testdata/seed.sql): force class rows on matches 2-3
	// only (rounds 2-4 both sides; match 1 carries NONE, so it produces
	// no group and no row — the honest empty, never a fabricated 0);
	// ct wins only round 3 of its three force rounds (1), t wins rounds
	// 2 and 4 (2); N is the team's class rows behind the value (3),
	// never the filtered force rows.
	{
		name: "team_force_wins", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, SUM(CASE WHEN ((round_side_classes.class = 'force') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "force rounds that team won (corpus matches 2-3: ct 1, t 2; match 1 unanalyzed → no row)",
		rows:           4, wantValues: []float64{1, 2, 1, 2}, wantLabels: "ct,t,ct,t",
	},
	{
		name: "team_force_rounds", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT match_id AS mid, team AS grp, SUM(CASE WHEN (class = 'force') THEN 1 ELSE 0 END) AS v FROM round_side_classes WHERE round_side_classes.match_id = :match_id AND (team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "that team's own force-buy rounds (corpus matches 2-3: 3 each — every class row there is force)",
		rows:           4, wantValues: []float64{3, 3, 3, 3}, wantLabels: "ct,t,ct,t",
	},
	{
		name: "match_won", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, ps.won AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "Per player per match: won (1 win, 0 otherwise). Input of the career Win % and Matches.",
		rows:           0,
	},
	{
		name: "match_trade_mate_deaths", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(mto.mate_deaths, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "per player per match: the deaths with a living teammate (match_trade_opps.mate_deaths, 0 with no row)",
		rows:           8, wantAll: 0,
	},
	{
		name: "match_trade_opps", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(mto.opps, 0) AS value FROM player_stats ps LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "", format: "int", shortName: "Opportunities",
		interpretation: "Per player per match: trade opportunities (match_trade_opps.opps, 0 with no row).",
		rows:           0,
	},
	{
		name: "match_clutch_wins", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT c.steam_id AS subject_key, '' AS dim, SUM(c.won) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id",
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "Per player per match: clutches won. Numerator of the career Clutch win %.",
		rows:           0,
	},
	{
		name: "match_clutch_win_rate", expr: store.ClutchCTE + " " + `SELECT c.steam_id AS subject_key, '' AS dim, 1.0 * SUM(c.won) / NULLIF(COUNT(*), 0) AS value FROM clutch c WHERE c.steam_id <> '' AND NOT is_bot_key(c.steam_id) GROUP BY c.steam_id`,
		scope: "match", partition: "", format: "percent", shortName: "",
		interpretation: "Per player per match: clutches won ÷ clutch situations, NULL with none. Input of the Clutch win % sparkline on the Profile P1 cell.",
		rows:           0,
	},
	{
		name: "match_kast_flags", expr: "SELECT r.steam_id AS subject_key, '' AS dim, SUM(r.kast) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id",
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "Per player per match: rounds with KAST. Numerator of career KAST%.",
		rows:           0,
	},
	{
		name: "match_rounds", expr: "SELECT r.steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id",
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "Per player per match: stored round rows. Denominator of career ADR and KAST%.",
		rows:           0,
	},
	{
		name: "match_map_won", expr: "SELECT ps.steam_id AS subject_key, ps.map AS dim, ps.won AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "map", format: "int", shortName: "",
		interpretation: "Per player per match, dim = map: won. Input of the career map splits.",
		rows:           0,
	},
	{
		name: "match_map_rounds", expr: "SELECT ps.steam_id AS subject_key, ps.map AS dim, (SELECT COUNT(*) FROM player_round_stats d WHERE d.match_id = ps.match_id AND d.steam_id = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "map", format: "int", shortName: "",
		interpretation: "Per player per match, dim = map: stored round rows. Denominator of career map ADR.",
		rows:           0,
	},
	{
		name: "match_map_damage", expr: "SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric('match_total_damage') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "map", format: "int", shortName: "",
		interpretation: "Per player per match, dim = map: total_damage read through metric. Numerator of career map ADR.",
		rows:           0,
	},
	{
		name: "match_map_kills", expr: "SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric('match_kills') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "map", format: "int", shortName: "",
		interpretation: "Per player per match, dim = map: kills read through metric. Numerator of career map K/D.",
		rows:           0,
	},
	{
		name: "match_map_deaths", expr: "SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric('match_deaths') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", partition: "map", format: "int", shortName: "",
		interpretation: "Per player per match, dim = map: deaths read through metric. Denominator of career map K/D.",
		rows:           0,
	},
	{
		name: "match_side_rounds", expr: "SELECT r.steam_id AS subject_key, r.side AS dim, COUNT(*) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: rounds played. Denominator of the career side splits.",
		rows:           0,
	},
	{
		name: "match_side_won", expr: "SELECT r.steam_id AS subject_key, r.side AS dim, SUM(CASE WHEN r.side <> '' AND r.side = rd.winner THEN 1 ELSE 0 END) AS value FROM player_round_stats r LEFT JOIN rounds rd ON rd.match_id = r.match_id AND rd.number = r.round WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: rounds won on that side.",
		rows:           0,
	},
	{
		name: "match_side_kast", expr: "SELECT r.steam_id AS subject_key, r.side AS dim, SUM(r.kast) AS value FROM player_round_stats r WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: KAST rounds on that side.",
		rows:           0,
	},
	{
		name: "match_side_kills", expr: "WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) GROUP BY round, attacker) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: enemy kills in the rounds played on that side.",
		rows:           0,
	},
	{
		// Plus-minus by side: kills minus deaths in the rounds the player played on each side.
		name: "match_side_plus_minus", expr: "WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), kd AS (SELECT round, attacker AS steam_id, 1 AS s FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) UNION ALL SELECT round, victim AS steam_id, -1 AS s FROM k WHERE victim <> '') SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.s, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, steam_id, SUM(s) AS s FROM kd GROUP BY round, steam_id) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: kills minus deaths in the rounds played on that side.",
		rows:           0,
	},
	{
		name: "match_side_deaths", expr: "WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY round, victim) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: deaths in the rounds played on that side.",
		rows:           0,
	},
	{
		name: "match_side_dmg", expr: "WITH edmg AS (SELECT e.round, e.attacker, e.capped_dmg, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0 AND e.attacker <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), f AS (SELECT round, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY round, attacker) SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side",
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: HP-capped damage dealt in the rounds played on that side (ruling 49).",
		rows:           0,
	},
	{
		name: "match_weapon_kills", expr: "SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN ((events.kind = 'kill' AND events.post_match = 0) AND (events.attacker != events.victim)) THEN 1 ELSE 0 END) AS value FROM events WHERE events.match_id = :match_id AND events.attacker <> '' AND NOT is_bot_key(events.attacker) AND events.weapon <> 'World' GROUP BY events.attacker, events.weapon",
		scope: "match", partition: "weapon", format: "int", shortName: "Kills",
		interpretation: "Per player per match, dim = weapon: enemy kills with that weapon.",
		rows:           0,
	},
	{
		name:  "match_opening_attempts",
		expr:  `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') SELECT ps.steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)`,
		scope: "match", partition: "", format: "int", shortName: "",
		interpretation: "per player per match: opening_attempts (see the schema row doc)",
		rows:           0,
	},
	{
		name:  "match_opening_attempt_pct",
		expr:  `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) / NULLIF((SELECT COUNT(*) FROM rounds WHERE rounds.match_id = :match_id), 0) AS value FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)`,
		scope: "match", partition: "", format: "percent", shortName: "Attempt %",
		interpretation: "per player per match: opening_attempt_pct (see the schema row doc)",
		rows:           0,
	},
	{
		name:  "match_opening_success_rate",
		expr:  `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') , att AS (SELECT ps.steam_id AS sid, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS n, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id) AS w FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)) SELECT sid AS subject_key, '' AS dim, 1.0 * w / n AS value FROM att`,
		scope: "match", partition: "", format: "percent", shortName: "Success %",
		interpretation: "per player per match: opening_success_rate (see the schema row doc)",
		rows:           0,
	},
	{
		name:  "match_opening_death_rate",
		expr:  `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') , att AS (SELECT ps.steam_id AS sid, (SELECT COUNT(*) FROM op WHERE op.killer = ps.steam_id OR op.victim = ps.steam_id) AS n, (SELECT COUNT(*) FROM op WHERE op.victim = ps.steam_id) AS d FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)) SELECT sid AS subject_key, '' AS dim, CASE WHEN n > 0 THEN 1.0 * d / n END AS value FROM att`,
		scope: "match", partition: "", format: "percent", shortName: "Death %",
		interpretation: "per player per match: opening_death_rate (see the schema row doc)",
		rows:           0,
	},
	{
		name:  "match_opening_most_killed",
		expr:  `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') , oc AS (SELECT killer, victim AS opp, COUNT(*) AS n FROM op GROUP BY killer, victim), top AS (SELECT killer, MAX(n) AS m FROM oc GROUP BY killer) SELECT oc.killer AS subject_key, oc.opp AS dim, oc.n AS value FROM oc JOIN top ON top.killer = oc.killer AND oc.n = top.m WHERE oc.killer <> '' AND NOT is_bot_key(oc.killer)`,
		scope: "match", partition: "opponent", format: "int", shortName: "",
		interpretation: "per player per match: opening_most_killed (see the schema row doc)",
		rows:           0,
	},
	{
		name: "match_opening_best_weapon", expr: `WITH ok AS (SELECT k.seq AS seq, k.a_steam AS killer, e.weapon AS weapon FROM kill_tags AS k JOIN events AS e ON e.match_id = k.match_id AND e.tick = k.tick AND e.attacker = k.a_steam AND e.victim = k.b_steam AND e.kind = 'kill' WHERE k.match_id = :match_id AND k.kind = 'opening' AND k.a_steam <> '' AND k.b_steam <> ''), wc AS (SELECT killer, weapon, COUNT(DISTINCT seq) AS n FROM ok WHERE weapon <> '' AND weapon <> 'World' GROUP BY killer, weapon), top AS (SELECT killer, MAX(n) AS m FROM wc GROUP BY killer) SELECT wc.killer AS subject_key, wc.weapon AS dim, wc.n AS value FROM wc JOIN top ON top.killer = wc.killer AND wc.n = top.m WHERE wc.killer <> '' AND NOT is_bot_key(wc.killer)`,
		scope: "match", partition: "weapon", format: "int", shortName: "",
		interpretation: "per player per match: opening_best_weapon (see the schema row doc)",
		rows:           0,
	},
	{
		name: "match_weapon_headshots", expr: "SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN (((events.kind = 'kill' AND events.post_match = 0) AND (events.attacker != events.victim)) AND (events.headshot = 1)) THEN 1 ELSE 0 END) AS value FROM events WHERE events.match_id = :match_id AND events.attacker <> '' AND NOT is_bot_key(events.attacker) AND events.weapon <> 'World' GROUP BY events.attacker, events.weapon",
		scope: "match", partition: "weapon", format: "int", shortName: "Headshots",
		interpretation: "Per player per match, dim = weapon: enemy headshot kills with that weapon.",
		rows:           0,
	},
	{
		name: "match_weapon_damage", expr: "SELECT events.attacker AS subject_key, events.weapon AS dim, SUM(CASE WHEN ((events.kind = 'damage' AND events.post_match = 0) AND (events.attacker != events.victim) AND (NOT (COALESCE(pa.side, '') <> '' AND COALESCE(pa.side, '') = COALESCE(pv.side, '')))) THEN events.capped_dmg END) AS value FROM events LEFT JOIN round_player_sides AS pa ON pa.match_id = events.match_id AND pa.round = events.round AND pa.steam_id = events.attacker LEFT JOIN round_player_sides AS pv ON pv.match_id = events.match_id AND pv.round = events.round AND pv.steam_id = events.victim WHERE events.match_id = :match_id AND events.attacker <> '' AND NOT is_bot_key(events.attacker) AND events.weapon <> 'World' GROUP BY events.attacker, events.weapon",
		scope: "match", partition: "weapon", format: "int", shortName: "Damage",
		interpretation: "Per player per match, dim = weapon: capped enemy damage with that weapon.",
		rows:           0,
	},
	{
		name: "match_weapon_shots", expr: `SELECT events.attacker AS subject_key, events.weapon AS dim, COUNT(*) AS value FROM events WHERE events.match_id = :match_id AND events.kind = 'weapon_fire' AND events.post_match = 0 AND events.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND events.attacker <> '' AND NOT is_bot_key(events.attacker) AND events.weapon <> 'World' GROUP BY events.attacker, events.weapon`,
		scope: "match", partition: "weapon", format: "int", shortName: "Shots",
		interpretation: "Per player per match, dim = weapon: weapon fire with that weapon, grenade throws excluded.",
		rows:           0,
	},
	{
		name: "match_weapon_hits", expr: `WITH hx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon) SELECT hx.sh AS subject_key, hx.weapon AS dim, COUNT(*) AS value FROM hx WHERE hx.sh <> '' AND NOT is_bot_key(hx.sh) AND hx.weapon <> 'World' GROUP BY hx.sh, hx.weapon`,
		scope: "match", partition: "weapon", format: "int", shortName: "Hits",
		interpretation: "Per player per match, dim = weapon: counted weapon hits with that weapon, utility and team damage excluded.",
		rows:           0,
	},
	{
		name: "match_weapon_accuracy", expr: `WITH s AS (SELECT subject_key, dim, value FROM metric('match_weapon_shots')), h AS (SELECT subject_key, dim, value FROM metric('match_weapon_hits')) SELECT s.subject_key AS subject_key, s.dim AS dim, CASE WHEN s.value > 0 THEN 1.0 * COALESCE(h.value, 0) / s.value END AS value FROM s LEFT JOIN h ON h.subject_key = s.subject_key AND h.dim = s.dim WHERE :match_id > 0`,
		scope: "match", partition: "weapon", format: "percent", shortName: "Accuracy %",
		interpretation: "Per player per match, dim = weapon: hits / shots with that weapon, NULL when shots = 0.",
		rows:           0,
	},
	{
		name: "match_weapon_hs_pct", expr: `WITH k AS (SELECT subject_key, dim, value FROM metric('match_weapon_kills')), hs AS (SELECT subject_key, dim, value FROM metric('match_weapon_headshots')) SELECT k.subject_key AS subject_key, k.dim AS dim, CASE WHEN k.value > 0 THEN 1.0 * COALESCE(hs.value, 0) / k.value END AS value FROM k LEFT JOIN hs ON hs.subject_key = k.subject_key AND hs.dim = k.dim WHERE :match_id > 0`,
		scope: "match", partition: "weapon", format: "percent", shortName: "HS %",
		interpretation: "Per player per match, dim = weapon: headshot kills / kills with that weapon, NULL when kills = 0.",
		rows:           0,
	},
	{
		name: "match_weapon_dpr", expr: `WITH r AS (SELECT subject_key, value FROM metric('match_rounds_played')), d AS (SELECT subject_key, dim, value FROM metric('match_weapon_damage')) SELECT d.subject_key AS subject_key, d.dim AS dim, CASE WHEN r.value > 0 THEN 1.0 * d.value / r.value END AS value FROM d JOIN r ON r.subject_key = d.subject_key WHERE :match_id > 0`,
		scope: "match", partition: "weapon", format: "float1", shortName: "Damage per round",
		interpretation: "Per player per match, dim = weapon: HP-capped damage with that weapon / rounds played, NULL when rounds = 0.",
		rows:           0,
	},
	{
		name: "match_kill_matrix", expr: `WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT ek.attacker AS subject_key, ek.victim AS dim, COUNT(*) AS value FROM ek WHERE ek.attacker <> '' AND NOT is_bot_key(ek.attacker) GROUP BY ek.attacker, ek.victim`,
		scope: "match", partition: "victim", format: "int", shortName: "",
		interpretation: "Per player per match, dim = victim steam id: counted kills this player made on that victim.",
		rows:           0,
	},
	{
		name: "match_killed_by_matrix", expr: `WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT ek.victim AS subject_key, ek.attacker AS dim, COUNT(*) AS value FROM ek WHERE ek.victim <> '' AND NOT is_bot_key(ek.victim) GROUP BY ek.victim, ek.attacker`,
		scope: "match", partition: "killer", format: "int", shortName: "",
		interpretation: "Per player per match, dim = killer steam id: counted kills by that killer on this player.",
		rows:           0,
	},
	{
		name: "match_smokes_thrown", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'smoke' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Formula: count(utility_events) of kind smoke — smoke detonations thrown by the player. addressed per player.",
	},
	{
		name: "match_he_thrown", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'he' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Formula: count(utility_events) of kind he — HE detonations thrown by the player. addressed per player.",
	},
	{
		name: "match_molotovs_thrown", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'molotov' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Formula: count(utility_events) of kind molotov — molotov and incendiary detonations thrown by the player (one stored kind). addressed per player.",
	},
	{
		name: "match_decoys_thrown", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'decoy' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "Formula: count(utility_events) of kind decoy — decoy detonations thrown by the player. addressed per player.",
	},
	{
		name: "match_unused_smoke_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Smoke Grenade' THEN 300 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: list price of Smoke Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.",
	},
	{
		name: "match_unused_he_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'HE Grenade' THEN 300 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: list price of HE Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.",
	},
	{
		name: "match_unused_molotov_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Molotov' THEN 400 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: list price of Molotov held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.",
	},
	{
		name: "match_unused_incendiary_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Incendiary Grenade' THEN 500 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: list price of Incendiary Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.",
	},
	{
		name: "match_unused_decoy_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE WHEN item = 'Decoy Grenade' THEN 50 ELSE 0 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "Formula: list price of Decoy Grenade held at each death ÷ deaths; NULL with no deaths; lower is better. addressed per player.",
	},
	{
		name: "match_flashes_thrown", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(f.n, 0) AS value FROM player_stats ps LEFT JOIN (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'flash' GROUP BY thrower) f ON f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "detonated flashes thrown by the player (the flash-row denominator)",
		rows:           0,
	},
	{
		name: "match_flash_success_rate", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), sc AS (SELECT thrower AS steam_id, COUNT(DISTINCT fseq) AS n FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower AND floor_ok = 1 GROUP BY thrower) SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(sc.n, 0) / ft.n AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN sc ON sc.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "percent", shortName: "",
		interpretation: "flashes blinding an enemy for 0.3 s or more ÷ flashes thrown; NULL with no flashes thrown",
		rows:           0,
	},
	{
		name: "match_enemies_blinded_per_flash", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), eb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, victim, btick FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower AND floor_ok = 1) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(eb.n, 0) / NULLIF(ft.n, 0) AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN eb ON eb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float2", shortName: "",
		interpretation: "enemy blinds of 0.3 s or more ÷ flashes thrown, each blind once",
		rows:           0,
	},
	{
		name: "match_enemy_blind_time_per_flash", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), ft AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM fl GROUP BY thrower), bt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND victim <> '' AND victim <> thrower GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(bt.ms, 0) / 1000.0 / NULLIF(ft.n, 0) AS value FROM player_stats ps LEFT JOIN ft ON ft.steam_id = ps.steam_id LEFT JOIN bt ON bt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float2", shortName: "",
		interpretation: "per-enemy-per-flash blind time capped at 4.87 s, summed in seconds ÷ flashes thrown",
		rows:           0,
	},
	{
		name: "match_blind_kills", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), bk AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side) AND fb.victim <> '' AND fb.victim <> fb.thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(bk.n, 0) AS value FROM player_stats ps LEFT JOIN bk ON bk.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "kills of enemies the player blinded, the kill within the 5 s window from detonation",
		rows:           0,
	},
	{
		name: "team_flashes", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), tb AS (SELECT DISTINCT thrower AS steam_id, victim, btick, dur FROM fb WHERE victim <> '' AND victim <> thrower AND COALESCE(a_side, '') <> '' AND a_side = v_side AND floor_ok = 1), tf AS (SELECT steam_id, COUNT(*) AS n FROM tb GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(tf.n, 0) AS value FROM player_stats ps LEFT JOIN tf ON tf.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "teammate blinds of 0.3 s or more caused by the player's flashes",
		rows:           0,
	},
	{
		name: "team_flash_time", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), tt AS (SELECT steam_id, SUM(d) AS ms FROM (SELECT thrower AS steam_id, CASE WHEN SUM(dur) > MAX(cap_ms) THEN MAX(cap_ms) ELSE SUM(dur) END AS d FROM fb WHERE victim <> '' AND victim <> thrower AND COALESCE(a_side, '') <> '' AND a_side = v_side GROUP BY thrower, fseq, victim) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(tt.ms, 0) AS value FROM player_stats ps LEFT JOIN tt ON tt.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "teammate blind time caused by the player's flashes, per teammate per flash capped at 4.87 s, in ms",
		rows:           0,
	},
	{
		name: "match_self_flashes", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), sb AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT thrower AS steam_id, btick FROM fb WHERE victim = thrower) GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(sb.n, 0) AS value FROM player_stats ps LEFT JOIN sb ON sb.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "int", shortName: "",
		interpretation: "the player's own flashes that blinded the player",
		rows:           0,
	},
	{
		name: "match_he_damage_per_he", expr: "WITH ht AS (SELECT thrower AS steam_id, COUNT(*) AS n, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind = 'he' GROUP BY thrower) SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * ht.dmg / ht.n AS value FROM player_stats ps LEFT JOIN ht ON ht.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float1", shortName: "",
		interpretation: "HE damage to enemies ÷ HE detonations; NULL with no HE detonations",
		rows:           0,
	},
	{
		name: "match_utility_damage_per_round", expr: "WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 LEFT JOIN round_player_sides sa ON sa.match_id = d.match_id AND sa.round = d.round AND sa.steam_id = d.attacker LEFT JOIN round_player_sides sv ON sv.match_id = d.match_id AND sv.round = d.round AND sv.steam_id = d.victim WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND ((ue.kind = 'he' AND d.weapon = 'HE Grenade') OR (ue.kind = 'molotov' AND d.weapon IN ('Molotov', 'Incendiary Grenade')) OR (ue.kind = 'flash' AND d.weapon = 'Flashbang') OR (ue.kind = 'smoke' AND d.weapon = 'Smoke Grenade') OR (ue.kind = 'decoy' AND d.weapon = 'Decoy Grenade')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN ('he', 'molotov') GROUP BY thrower), rp AS (SELECT steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY steam_id) SELECT ps.steam_id AS subject_key, '' AS dim, CASE WHEN COALESCE(rp.n, 0) > 0 THEN 1.0 * (COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0)) / rp.n END AS value FROM player_stats ps LEFT JOIN rp ON rp.steam_id = ps.steam_id LEFT JOIN pst ON pst.steam_id = ps.steam_id LEFT JOIN enr ON enr.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "float1", shortName: "",
		interpretation: "HE, molotov and incendiary damage plus en-route hits ÷ rounds played",
		rows:           0,
	},
	{
		name: "match_unused_utility_at_death", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0*COALESCE(f.util, 0) / NULLIF(COALESCE(f.deaths, 0), 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT k.match_id, k.victim AS steam_id, COUNT(*) AS deaths, SUM(COALESCE(u.price, 0)) AS util FROM k LEFT JOIN (SELECT match_id, round, steam_id, SUM(CASE item WHEN 'Flashbang' THEN 200 WHEN 'Smoke Grenade' THEN 300 WHEN 'HE Grenade' THEN 300 WHEN 'Molotov' THEN 400 WHEN 'Incendiary Grenade' THEN 500 WHEN 'Decoy Grenade' THEN 50 END) AS price FROM death_inventory WHERE match_id = :match_id AND kind = 'util' GROUP BY match_id, round, steam_id) u ON u.match_id = k.match_id AND u.round = k.round AND u.steam_id = k.victim WHERE k.victim <> '' GROUP BY k.match_id, k.victim) f ON f.match_id = ps.match_id AND f.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", format: "currency", shortName: "",
		interpretation: "list prices of the utility items held at each death ÷ deaths; NULL with no deaths",
		rows:           0,
	},
	{
		name: "match_map_assists", expr: `SELECT m.subject_key AS subject_key, ps.map AS dim, m.value AS value FROM metric('match_assists') m JOIN player_stats ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)`,
		scope: "match", format: "int", shortName: "",
		partition: "map",
		rows:      0,
	},
	{
		name: "match_side_assists", expr: `WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side)) SELECT r.steam_id AS subject_key, r.side AS dim, SUM(COALESCE(f.n, 0)) AS value FROM player_round_stats r LEFT JOIN (SELECT round, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY round, assister) f ON f.round = r.round AND f.steam_id = r.steam_id WHERE r.match_id = :match_id AND r.steam_id <> '' AND NOT is_bot_key(r.steam_id) GROUP BY r.steam_id, r.side`,
		scope: "match", format: "int", shortName: "",
		partition: "side",
		rows:      0,
	},
	{
		name: "career_kpr", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "float2", shortName: "KPR",
		rows: 8, wantValues: []float64{1.0, 0.5, 0.5, 0.5, 1.0, 0.5, 0.5, 0.5},
	},
	{
		name: "career_dpr", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_deaths')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "float2", shortName: "DPR",
		rows: 8, wantValues: []float64{1.0, 0.5, 0.5, 0.5, 1.0, 0.5, 0.5, 0.5},
	},
	{
		name: "career_apr", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_assists')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "float2", shortName: "APR",
		rows: 8, wantValues: []float64{0, 0, 0, 0, 0, 0, 0, 0},
	},
	{
		name: "career_map_kpr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_map_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_map_kills') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "map",
		rows:      24, wantValues: []float64{1.0, 1.0, 1.0, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 1.0, 1.0, 1.0, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5},
		wantDims: []string{"de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage"},
	},
	{
		name: "career_map_dpr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_map_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_map_deaths') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "map",
		rows:      24, wantValues: []float64{1.0, 1.0, 1.0, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 1.0, 1.0, 1.0, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5},
		wantDims: []string{"de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage"},
	},
	{
		name: "career_map_apr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_map_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_map_assists') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "map",
		rows:      24, wantValues: []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		wantDims: []string{"de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage", "de_dust2", "de_inferno", "de_mirage"},
	},
	{
		name: "career_side_kpr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_kills') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "side",
		rows:      8, wantValues: []float64{1.0, 0.5, 0.5, 0.5, 1.0, 0.5, 0.5, 0.5},
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		name: "career_side_dpr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_deaths') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "side",
		rows:      8, wantValues: []float64{1.0, 0.5, 0.5, 0.5, 1.0, 0.5, 0.5, 0.5},
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		name: "career_side_apr", expr: `SELECT :steam_id AS subject_key, n.dim AS dim, 1.0 * COALESCE(k.s, 0) / n.s AS value FROM (SELECT dim, SUM(value) AS s FROM metric('match_side_rounds') GROUP BY dim) n LEFT JOIN (SELECT dim, SUM(value) AS s FROM metric('match_side_assists') GROUP BY dim) k ON k.dim = n.dim`,
		scope: "profile", format: "float2", shortName: "",
		partition: "side",
		rows:      8, wantValues: []float64{0, 0, 0, 0, 0, 0, 0, 0},
		wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		name: "career_buy_class_win_rate", expr: `WITH pr AS (SELECT rsc.class AS cls, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND m.status = 'ready' JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.class <> '') SELECT :steam_id AS subject_key, pr.cls AS dim, 1.0 * SUM(pr.won) / COUNT(*) AS value FROM pr GROUP BY pr.cls`,
		scope: "profile", format: "percent", shortName: "",
		partition: "class",
		rows:      8, wantValues: []float64{1.0 / 3, 1.0 / 3, 1.0 / 3, 1.0 / 3, 2.0 / 3, 2.0 / 3, 2.0 / 3, 2.0 / 3},
		wantDims: []string{"force", "force", "force", "force", "force", "force", "force", "force"},
	},
	{
		name: "career_eco_force_win_rate", expr: `WITH pr AS (SELECT rsc.class AS cls, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND m.status = 'ready' JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.class <> '') SELECT :steam_id AS subject_key, '' AS dim, 1.0 * SUM(pr.won) / COUNT(*) AS value FROM pr WHERE pr.cls IN ('eco', 'force')`,
		scope: "profile", format: "percent", shortName: "",
		rows: 8, wantValues: []float64{1.0 / 3.0, 1.0 / 3.0, 1.0 / 3.0, 1.0 / 3.0, 2.0 / 3.0, 2.0 / 3.0, 2.0 / 3.0, 2.0 / 3.0},
	},
	{
		name: "career_buy_class_rounds", expr: `WITH pr AS (SELECT rsc.class AS cls FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND m.status = 'ready' JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rsc.class <> '') SELECT :steam_id AS subject_key, pr.cls AS dim, COUNT(*) AS value FROM pr GROUP BY pr.cls`,
		scope: "profile", format: "int", shortName: "",
		partition: "class",
		// Each of the eight players holds six force rounds (matches 2 and 3, rounds 2-4), all with a winner.
		rows: 8, wantValues: []float64{6, 6, 6, 6, 6, 6, 6, 6},
		wantDims: []string{"force", "force", "force", "force", "force", "force", "force", "force"},
	},
	{
		name: "career_buy_class_avg_equip", expr: `WITH pr AS (SELECT rsc.class AS cls, re.equip_value AS equip FROM round_player_sides AS me JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side LEFT JOIN round_economy AS re ON re.match_id = me.match_id AND re.round = me.round AND re.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.class <> '') SELECT :steam_id AS subject_key, pr.cls AS dim, AVG(pr.equip) AS value FROM pr GROUP BY pr.cls`,
		scope: "profile", format: "currency", shortName: "",
		partition: "class",
		// ct players see equip 2500 and t players 2000 in every seeded round (round_economy).
		rows: 8, wantValues: []float64{2500, 2500, 2500, 2500, 2000, 2000, 2000, 2000},
		wantDims: []string{"force", "force", "force", "force", "force", "force", "force", "force"},
	},
	{
		name: "career_record_most_kills", expr: `SELECT :steam_id AS subject_key, '' AS dim, (SELECT MAX(value) FROM metric('match_kills')) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "max kills over the player's matches (all time)",
		rows:           8,
		wantValues:     []float64{24, 12, 12, 12, 24, 12, 12, 12}, // per player: max of the three per-match kill counts (career kills 72/36 over 3 matches)
	},
	{
		name: "career_record_highest_kd", expr: `SELECT :steam_id AS subject_key, '' AS dim, (SELECT MAX(value) FROM metric('match_kd')) AS value`,
		scope: "profile", format: "float2", shortName: "",
		interpretation: "max per-match K/D over matches with at least 10 rounds (all time)",
		rows:           8,
		wantAll:        1, // every player: each match K/D is 1 (career K/D 1.0, all matches qualify)
	},
	{
		name: "career_record_most_clutch_wins", expr: `SELECT :steam_id AS subject_key, '' AS dim, (SELECT MAX(value) FROM metric('match_clutch_wins')) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "max clutches won in one match (all time)",
		rows:           8,
		wantValues:     []float64{math.NaN(), math.NaN(), math.NaN(), 0, math.NaN(), math.NaN(), math.NaN(), 0}, // NULL with no clutch rows; 0 where the player had clutches but won none
	},
	{
		name: "career_record_longest_win_streak", expr: `WITH ord AS (SELECT ps.won AS won, ROW_NUMBER() OVER (ORDER BY (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id) AS rn FROM player_stats ps JOIN matches mt ON mt.id = ps.match_id AND mt.status = 'ready' WHERE ps.steam_id = :steam_id), grp AS (SELECT won, rn - ROW_NUMBER() OVER (PARTITION BY won ORDER BY rn) AS g FROM ord), st AS (SELECT COUNT(*) AS n FROM grp WHERE won = 1 GROUP BY g) SELECT :steam_id AS subject_key, '' AS dim, (SELECT MAX(n) FROM st) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "longest run of consecutive won matches, patch then import order (all time)",
		rows:           8,
		wantAll:        math.NaN(), // no corpus match is won (win_pct 0 for every player), so the streak is NULL
	},
	{
		name: "career_profile_window_mean_20", expr: `WITH r AS (SELECT 'match_kpr' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_kpr') UNION ALL SELECT 'match_dpr' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_dpr') UNION ALL SELECT 'match_kd' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_kd') UNION ALL SELECT 'match_adr' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_adr') UNION ALL SELECT 'match_won' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_won') UNION ALL SELECT 'match_kast' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_kast') UNION ALL SELECT 'match_opening_success_rate' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_opening_success_rate') UNION ALL SELECT 'match_clutch_win_rate' AS name, subject_key, value, match_id, patch_version, extracted_at FROM metric('match_clutch_win_rate')), ranked AS (SELECT name, value, ROW_NUMBER() OVER (PARTITION BY name ORDER BY (patch_version = 0) DESC, patch_version DESC, extracted_at DESC, match_id DESC) AS rn FROM r WHERE subject_key = :steam_id AND match_id > 0 AND value IS NOT NULL AND extracted_at IS NOT NULL) SELECT :steam_id AS subject_key, name AS dim, AVG(value) AS value FROM ranked WHERE rn <= 20 GROUP BY name`,
		scope: "profile", format: "float2", shortName: "",
		interpretation: "mean of the last 20 per-match values of each sparkline metric in patch order, unranked NULLs, per player",
		// The corpus's three matches carry identical per-match values for each
		// player, so the mean over the window equals that value. Rows are per
		// player (1..8), dims sorted; the clutch row exists only for players 4
		// and 8 (the two with stored clutch rows, value 0).
		rows:       58,
		wantValues: []float64{97.5, 1, 0.5, 1, 1, 1, 0, 97.5, 0.5, 0.5, 1, 0.5, 0, 0, 97.5, 0.5, 0.5, 1, 0.5, 1, 0, 97.5, 0, 0.5, 0.5, 1, 0.5, 0, 0, 97.5, 1, 0.5, 1, 1, 0, 0, 97.5, 0.5, 0.5, 1, 0.5, 1, 0, 97.5, 0.5, 0.5, 1, 0.5, 0, 0, 97.5, 0, 0.5, 0.5, 1, 0.5, 1, 0},
		wantDims:   []string{"match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_clutch_win_rate", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won", "match_adr", "match_clutch_win_rate", "match_dpr", "match_kast", "match_kd", "match_kpr", "match_opening_success_rate", "match_won"},
	},
	{
		name: "career_record_opening_success", expr: `WITH op AS (SELECT match_id AS mid, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kind = 'opening' AND a_steam <> '' AND b_steam <> ''), pm AS (SELECT (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND (op.killer = ps.steam_id OR op.victim = ps.steam_id)) AS n, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND op.killer = ps.steam_id) AS w FROM player_stats ps JOIN matches mt ON mt.id = ps.match_id AND mt.status = 'ready' WHERE ps.steam_id = :steam_id) SELECT :steam_id AS subject_key, '' AS dim, (SELECT MAX(1.0 * w / n) FROM pm) AS value`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "max per-match opening success over matches with at least 5 opening attempts in that match (all time)",
		rows:           8,
		wantValues:     []float64{1, 0, 1, 0, 0, 1, 0, 1}, // per player (steam_id ASC): each has 6 openings per match, all won (1) or all lost (0), so the best match is 1 or 0; hand-checked against testdata/seed.sql
	},
	{
		name: "career_record_most_kills_match", expr: `WITH w AS (SELECT m.match_id AS mid FROM metric('match_kills') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '' AS dim, (SELECT mid FROM w) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "the match id of the match that sets record_most_kills, ties to the earliest match (patch, then import, then id)",
		rows:           8,
		wantValues:     []float64{1, 1, 1, 1, 1, 1, 1, 1}, // per player: the match id of the record kills (ties to match 1, the earliest in the record order)
	},
	{
		name: "career_record_highest_kd_match", expr: `WITH w AS (SELECT m.match_id AS mid FROM metric('match_kd') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '' AS dim, (SELECT mid FROM w) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "the match id of the match that sets record_highest_kd, ties to the earliest match (patch, then import, then id)",
		rows:           8,
		wantValues:     []float64{1, 1, 1, 1, 1, 1, 1, 1}, // per player: the match id of the record K/D
	},
	{
		name: "career_record_most_clutch_wins_match", expr: `WITH w AS (SELECT m.match_id AS mid FROM metric('match_clutch_wins') AS m JOIN matches mt ON mt.id = m.match_id WHERE m.value IS NOT NULL ORDER BY m.value DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '' AS dim, (SELECT mid FROM w) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "the match id of the match that sets record_most_clutch_wins, ties to the earliest match (patch, then import, then id)",
		rows:           8,
		wantValues:     []float64{math.NaN(), math.NaN(), math.NaN(), 1, math.NaN(), math.NaN(), math.NaN(), 1}, // NULL with no clutch rows; match 1 where the record is 0 (ties to the earliest match)
	},
	{
		name: "career_record_longest_win_streak_match", expr: `WITH ord AS (SELECT ps.won AS won, mt.id AS mid, ROW_NUMBER() OVER (ORDER BY (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id) AS rn FROM player_stats ps JOIN matches mt ON mt.id = ps.match_id AND mt.status = 'ready' WHERE ps.steam_id = :steam_id), grp AS (SELECT won, mid, rn, rn - ROW_NUMBER() OVER (PARTITION BY won ORDER BY rn) AS g FROM ord), st AS (SELECT g, COUNT(*) AS n, MAX(rn) AS endrn FROM grp WHERE won = 1 GROUP BY g), w AS (SELECT grp.mid AS mid FROM st JOIN grp ON grp.rn = st.endrn ORDER BY st.n DESC, st.endrn LIMIT 1) SELECT :steam_id AS subject_key, '' AS dim, (SELECT mid FROM w) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "the match id of the last match of the longest win streak (earliest run on ties)",
		rows:           8,
		wantAll:        math.NaN(), // NULL: no corpus match is won, so there is no run
	},
	{
		name: "career_record_opening_success_match", expr: `WITH op AS (SELECT match_id AS mid, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kind = 'opening' AND a_steam <> '' AND b_steam <> ''), pm AS (SELECT ps.match_id AS mid, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND (op.killer = ps.steam_id OR op.victim = ps.steam_id)) AS n, (SELECT COUNT(*) FROM op WHERE op.mid = ps.match_id AND op.killer = ps.steam_id) AS w FROM player_stats ps WHERE ps.steam_id = :steam_id), w AS (SELECT pm.mid AS mid FROM pm JOIN matches mt ON mt.id = pm.mid AND mt.status = 'ready' WHERE pm.n > 0 ORDER BY 1.0 * pm.w / pm.n DESC, (mt.patch_version = 0), mt.patch_version, COALESCE(mt.extracted_at, mt.imported_at), mt.id LIMIT 1) SELECT :steam_id AS subject_key, '' AS dim, (SELECT mid FROM w) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "the match id of the match that sets record_opening_success, ties to the earliest match (patch, then import, then id)",
		rows:           8,
		wantValues:     []float64{1, 1, 1, 1, 1, 1, 1, 1}, // per player: the match id of the record opening success (ties to match 1)
	},
	{
		name: "match_round_events_grid", expr: `WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)), dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'damage' AND e.post_match = 0), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)), kl AS (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY round, attacker), ra AS (SELECT round, assister AS steam_id, COUNT(*) AS n FROM k WHERE assister <> '' AND assister <> victim AND assisted_flash = 0 AND fake = 0 AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side) GROUP BY round, assister), de AS (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY round, victim), dm AS (SELECT round, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY round, attacker), grid AS (SELECT prs.round AS round, prs.steam_id AS steam_id, COALESCE(dm.n, 0) AS dmg, COALESCE(kl.n, 0) AS kills, COALESCE(ra.n, 0) AS assists, COALESCE(de.n, 0) AS deaths FROM player_round_stats prs JOIN players p ON p.match_id = prs.match_id AND p.steam_id = prs.steam_id AND p.is_bot = 0 LEFT JOIN dm ON dm.round = prs.round AND dm.steam_id = prs.steam_id LEFT JOIN kl ON kl.round = prs.round AND kl.steam_id = prs.steam_id LEFT JOIN ra ON ra.round = prs.round AND ra.steam_id = prs.steam_id LEFT JOIN de ON de.round = prs.round AND de.steam_id = prs.steam_id WHERE prs.match_id = :match_id) SELECT steam_id AS subject_key, CAST(round AS TEXT) AS dim, dmg AS value, kills, assists, deaths FROM grid UNION ALL SELECT '' AS subject_key, 'max' AS dim, MAX(dmg) AS value, NULL AS kills, NULL AS assists, NULL AS deaths FROM grid`,
		scope: "match", format: "int", shortName: "",
		interpretation: "per player per round: capped damage (value), kills, assists and deaths in row_json; dim = round; absent rounds emit no row; dim max = the match peak (DESIGN 4.15)",
	},
	{
		// Counter-strafing (DESIGN 4.8). The corpus has no weapons rows (the weapons table
		// is filled only from a local CS2 install), so no shot has a threshold: NULL per player.
		name: "career_counter_strafe_rate", expr: counterStrafeExpr,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "shots fired below 0.34 × the weapon's max run speed ÷ shots with speed and a known weapon; NULL with no weapons rows (corpus has none)",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_accuracy", expr: `WITH hx AS (SELECT e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sx AS (SELECT e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade')), h AS (SELECT COUNT(*) AS n FROM hx), s AS (SELECT COUNT(*) AS n FROM sx) SELECT :steam_id AS subject_key, '' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "counted weapon hits ÷ weapon shots fired (grenades excluded), profile, all time",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_crosshair_median_deg", expr: `WITH ca AS (SELECT e.id AS eid, degrees(acos(MAX(-1.0, MIN(1.0, (cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * cos((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * sin((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) - sin((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)) / NULLIF(sqrt((CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)), 0))))) AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE e.shooter = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))), r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL) SELECT :steam_id AS subject_key, '' AS dim, AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2)`,
		scope: "profile", format: "float1", shortName: "",
		interpretation: "median crosshair angle at engaged sightings, degrees (all time)",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_crosshair_spread_deg", expr: `WITH ca AS (SELECT e.id AS eid, degrees(acos(MAX(-1.0, MIN(1.0, (cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * cos((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * sin((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) - sin((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)) / NULLIF(sqrt((CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)), 0))))) AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE e.shooter = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))), r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL), q AS (SELECT (SELECT a FROM r WHERE rn = (25 * n + 99) / 100) AS q1, (SELECT a FROM r WHERE rn = (75 * n + 99) / 100) AS q3 FROM (SELECT MAX(tot) AS n FROM r)) SELECT :steam_id AS subject_key, '' AS dim, q3 - q1 AS value FROM q`,
		scope: "profile", format: "float1", shortName: "",
		interpretation: "interquartile range of the engaged crosshair angles, degrees (all time)",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_engagements", expr: `SELECT :steam_id AS subject_key, '' AS dim, (SELECT COUNT(*) FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' WHERE e.shooter = :steam_id AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))) AS value`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "encounters where the player damaged the enemy or fired within 2 s of the sighting",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_aim_head_accuracy", expr: `WITH hx AS (SELECT e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), h AS (SELECT COUNT(*) AS n, SUM(hx.head) AS hs FROM hx) SELECT :steam_id AS subject_key, '' AS dim, CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "headshot hits ÷ counted weapon hits (all time). The corpus has no weapon_fire rows, so no hit counts and each player reads NULL (2026-12-01)",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_spray_accuracy", expr: `WITH hx AS (SELECT e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sx AS (SELECT e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade')), gx AS (SELECT match_id, round, tick, seq, tr, CASE WHEN LAG(tick) OVER (PARTITION BY match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY match_id, round ORDER BY tick, seq) >= 1000 * COALESCE(NULLIF(tr, 0), 64) / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), rx AS (SELECT match_id, round, tick, seq, SUM(nr) OVER (PARTITION BY match_id, round ORDER BY tick, seq) AS rid FROM gx), bx AS (SELECT match_id, round, tick, seq, COUNT(*) OVER (PARTITION BY match_id, round, rid) AS n FROM rx), sb AS (SELECT match_id, round, tick, seq FROM bx WHERE n >= 4), hb AS (SELECT COUNT(*) AS n FROM hx JOIN sb ON sb.match_id = hx.match_id AND sb.tick = hx.tick), nb AS (SELECT COUNT(*) AS n FROM sb) SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT n FROM hb) / (SELECT n FROM nb) AS value`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "hits ÷ shots inside bursts of at least 4 shots under 1 s apart, NULL with no burst shots",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_spotted_accuracy", expr: `WITH sph AS (SELECT e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sps AS (SELECT e.match_id AS match_id FROM events AS e WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)), h AS (SELECT COUNT(*) AS n FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) SELECT :steam_id AS subject_key, '' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "Spotted accuracy: counted weapon hits inside the player's encounter windows over weapon shots fired inside them, per player",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_spotted_head_accuracy", expr: `WITH sph AS (SELECT e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sps AS (SELECT e.match_id AS match_id FROM events AS e WHERE e.attacker = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE status = 'ready') AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)), h AS (SELECT SUM(sph.head) AS hs FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) SELECT :steam_id AS subject_key, '' AS dim, CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * COALESCE((SELECT hs FROM h), 0) / (SELECT n FROM s) END AS value`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "Spotted head accuracy: headshot hits inside the player's encounter windows over weapon shots fired inside them, per player",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "match_aim_spotted_accuracy", expr: `WITH sph AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sps AS (SELECT e.attacker AS sh, e.match_id AS match_id FROM events AS e WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)), h AS (SELECT sh, COUNT(*) AS n FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE s.sh <> '' AND NOT is_bot_key(s.sh)`,
		scope: "match", format: "percent", shortName: "SP. ACC. %",
		interpretation: "counted weapon hits inside encounter windows over weapon shots fired inside them, in this match, per player",
	},
	{
		name: "match_aim_spotted_head_accuracy", expr: `WITH sph AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sps AS (SELECT e.attacker AS sh, e.match_id AS match_id FROM events AS e WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)), h AS (SELECT sh, SUM(sph.head) AS hs FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.hs, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE s.sh <> '' AND NOT is_bot_key(s.sh)`,
		scope: "match", format: "percent", shortName: "Spotted head accuracy %",
		interpretation: "headshot hits inside encounter windows over weapon shots fired inside them, in this match, per player",
	},
	{
		name: "career_aim_ttd_ms", expr: `WITH t AS (SELECT e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' WHERE e.shooter = :steam_id AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))) SELECT :steam_id AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "mean ms from sighting to the first damage on that enemy, engaged encounters with damage",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_ttfs_ms", expr: `WITH fs AS (SELECT e.id AS eid, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.shooter = :steam_id AND e.shooter <> '' AND degrees(acos(MAX(-1.0, MIN(1.0, (cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * cos((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * sin((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) - sin((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)) / NULLIF(sqrt((CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)), 0))))) <= 10 GROUP BY e.id, e.start_tick, m.tick_rate) SELECT :steam_id AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM fs`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "mean ms from sighting to the first shot within 10 degrees of the head, within 2 s",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "career_aim_ttk_ms", expr: `WITH k AS (SELECT e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id AND m.status = 'ready' LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.attacker = :steam_id AND e.attacker <> '' AND e.kind = 'kill' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), t AS (SELECT k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = :steam_id AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = :steam_id AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + 250 * t.rate / 1000.0 >= t.kt)) SELECT :steam_id AS subject_key, '' AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c`,
		scope: "profile", format: "int", shortName: "",
		interpretation: "mean ms from first prior damage to kill",
		rows:           8, wantAll: math.NaN(),
	},
	{
		name: "match_aim_accuracy", expr: `WITH hx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade')), h AS (SELECT sh, COUNT(*) AS n FROM hx GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sx GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE s.sh <> '' AND NOT is_bot_key(s.sh)`,
		scope: "match", format: "percent", shortName: "ACC. %",
		interpretation: "counted weapon hits over weapon shots fired in this match, per player",
	},
	{
		name: "match_aim_crosshair_median_deg", expr: `WITH ca AS (SELECT e.id AS eid, e.shooter AS sh, degrees(acos(MAX(-1.0, MIN(1.0, (cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * cos((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * sin((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) - sin((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)) / NULLIF(sqrt((CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)), 0))))) AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE e.match_id = :match_id AND e.shooter <> '' AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))), r AS (SELECT sh, a, ROW_NUMBER() OVER (PARTITION BY sh ORDER BY a) AS rn, COUNT(*) OVER (PARTITION BY sh) AS tot FROM ca WHERE a IS NOT NULL) SELECT sh AS subject_key, '' AS dim, AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2) AND r.sh <> '' AND NOT is_bot_key(r.sh) GROUP BY sh`,
		scope: "match", format: "float1", shortName: "Crosshair median",
		interpretation: "median degrees from view to the enemy head at sightings in this match, per player",
	},
	{
		name: "match_aim_engagements", expr: `SELECT e.shooter AS subject_key, '' AS dim, COUNT(*) AS value FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND e.shooter <> '' AND NOT is_bot_key(e.shooter) AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0)) GROUP BY e.shooter`,
		scope: "match", format: "int", shortName: "Engagements",
		interpretation: "encounters in this match where the player damaged the enemy or fired within 2 s, per player",
	},
	{
		name: "match_aim_head_accuracy", expr: `WITH hx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), h AS (SELECT sh, COUNT(*) AS n, SUM(hx.head) AS hs FROM hx GROUP BY sh) SELECT sh AS subject_key, '' AS dim, CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h WHERE h.sh <> '' AND NOT is_bot_key(h.sh)`,
		scope: "match", format: "percent", shortName: "Head accuracy %",
		interpretation: "headshot share of counted weapon hits in this match, per player",
	},
	{
		name: "match_aim_spray_accuracy", expr: `WITH hx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon), sx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade')), gx AS (SELECT sh, match_id, round, tick, seq, tr, CASE WHEN LAG(tick) OVER (PARTITION BY sh, match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY sh, match_id, round ORDER BY tick, seq) >= 1000 * COALESCE(NULLIF(tr, 0), 64) / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), rx AS (SELECT sh, match_id, round, tick, seq, SUM(nr) OVER (PARTITION BY sh, match_id, round ORDER BY tick, seq) AS rid FROM gx), bx AS (SELECT sh, match_id, round, tick, seq, COUNT(*) OVER (PARTITION BY sh, match_id, round, rid) AS n FROM rx), sb AS (SELECT sh, match_id, round, tick, seq FROM bx WHERE n >= 4), hb AS (SELECT hx.sh AS sh, COUNT(*) AS n FROM hx JOIN sb ON sb.sh = hx.sh AND sb.match_id = hx.match_id AND sb.tick = hx.tick GROUP BY hx.sh), nb AS (SELECT sh, COUNT(*) AS n FROM sb GROUP BY sh) SELECT nb.sh AS subject_key, '' AS dim, 1.0 * COALESCE(hb.n, 0) / nb.n AS value FROM nb LEFT JOIN hb ON hb.sh = nb.sh WHERE nb.sh <> '' AND NOT is_bot_key(nb.sh)`,
		scope: "match", format: "percent", shortName: "Spray accuracy %",
		interpretation: "hits on burst shots over burst shots in this match, per player",
	},
	{
		name: "match_aim_ttd_ms", expr: `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND e.shooter <> '' AND NOT is_bot_key(e.shooter) AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh`,
		scope: "match", format: "int", shortName: "TTD (ms)",
		interpretation: "mean ms from sighting to first damage on that enemy in this match, per player",
	},
	{
		name: "match_aim_ttfs_ms", expr: `WITH fs AS (SELECT e.id AS eid, e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.match_id = :match_id AND e.shooter <> '' AND e.shooter <> '' AND NOT is_bot_key(e.shooter) AND degrees(acos(MAX(-1.0, MIN(1.0, (cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * cos((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + cos((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * sin((CASE WHEN w.p1 = e.shooter THEN s.p1_yaw ELSE s.p2_yaw END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) - sin((CASE WHEN w.p1 = e.shooter THEN s.p1_pitch ELSE s.p2_pitch END * pi() / 180.0)) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)) / NULLIF(sqrt((CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_x ELSE s.p1_eye_x END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_x ELSE s.p2_eye_x END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_y ELSE s.p1_eye_y END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_y ELSE s.p2_eye_y END) + (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END) * (CASE WHEN w.p1 = e.shooter THEN s.p2_eye_z ELSE s.p1_eye_z END - CASE WHEN w.p1 = e.shooter THEN s.p1_eye_z ELSE s.p2_eye_z END)), 0))))) <= 10 GROUP BY e.id, e.shooter, e.start_tick, m.tick_rate) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM fs GROUP BY sh`,
		scope: "match", format: "int", shortName: "TTFS (ms)",
		interpretation: "mean ms from sighting to first qualifying shot in this match, per player",
	},
	{
		name: "match_aim_ttk_ms", expr: `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.attacker <> '' AND NOT is_bot_key(e.attacker) AND e.kind = 'kill' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + 250 * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh`,
		scope: "match", format: "int", shortName: "TTK (ms)",
		interpretation: "mean ms from first prior damage to kill in this match, per player",
	},
	{
		name: "match_aim_ttd_ms_by_weapon", expr: `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND d.weapon <> 'World' ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND e.shooter <> '' AND NOT is_bot_key(e.shooter) AND (EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + 2000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0))) SELECT sh AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh, fw`,
		scope: "match", partition: "weapon", format: "int", shortName: "TTD (ms)",
		interpretation: "mean ms from sighting to first damage in this match, per player and weapon of that first damage",
	},
	{
		name: "match_aim_ttk_ms_by_weapon", expr: `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.attacker <> '' AND NOT is_bot_key(e.attacker) AND e.kind = 'kill' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon <> 'World' AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), 64) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + 250 * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh, wp`,
		scope: "match", partition: "weapon", format: "int", shortName: "TTK (ms)",
		interpretation: "mean ms from first prior damage to kill in this match, per player and kill weapon",
	},
	{
		name: "team_pistol_won", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, SUM(CASE WHEN ((round_side_classes.class = 'pistol') AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: count(round_side_classes rows joined to rounds WHERE class = pistol AND winner = side) — pistol rounds that team won, addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_eco_force_win_rate", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT round_side_classes.match_id AS mid, round_side_classes.team AS grp, 1.0*(SUM(CASE WHEN ((round_side_classes.class IN ('eco', 'force')) AND (rounds.winner = round_side_classes.side)) THEN 1 ELSE 0 END)) / NULLIF((SUM(CASE WHEN (round_side_classes.class IN ('eco', 'force')) THEN 1 ELSE 0 END)), 0) AS v FROM round_side_classes LEFT JOIN rounds ON round_side_classes.match_id = rounds.match_id AND round_side_classes.round = rounds.number WHERE round_side_classes.match_id = :match_id AND (round_side_classes.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "Formula: rounds won on eco or force sides ÷ rounds played on them, addressed per team (no partition), over the joined sources — a percent; the force-only rate is team_force_win_rate.",
	},
	{
		name: "team_clutch_wins", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT rps.match_id AS mid, rsc.team AS grp, SUM(c.won) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '' GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "Clutches won",
		interpretation: "Formula: sum(clutches.won) over the team players 1vN situations, addressed per team (no partition), over the joined sources — the numerator of team_clutch_win_rate.",
	},
	{
		name: "team_clutch_situations", expr: "WITH kt AS (SELECT DISTINCT match_id, round, tick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> ''),\nsd AS (SELECT 'ct' AS side UNION ALL SELECT 't'),\nalv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k WHERE k.match_id = kt.match_id AND k.round = kt.round AND k.kind = 'kill' AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),\ncnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd),\ncand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),\nstarts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),\ndeaths AS (SELECT match_id, round, victim AS solo, MIN(tick) AS dtick FROM events WHERE match_id = :match_id AND kind = 'kill' AND victim <> '' GROUP BY match_id, round, victim),\nwont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),\nended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),\nclutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' ELSE 'none' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev WHERE ev.match_id = e.match_id AND ev.round = e.round AND ev.kind = 'kill' AND ev.attacker = e.solo AND ev.victim <> '' AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= e.end_tick)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT rps.match_id AS mid, rsc.team AS grp, COUNT(*) AS v FROM clutch AS c JOIN round_player_sides AS rps ON rps.match_id = :match_id AND rps.round = c.round AND rps.steam_id = c.steam_id JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rsc.team <> '' GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "Clutch situations",
		interpretation: "Formula: count(clutches) over the team players 1vN situations, addressed per team (no partition), over the joined sources — the denominator of team_clutch_win_rate.",
	},
	{
		name: "team_bomb_plants", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT rsc.match_id AS mid, rsc.team AS grp, SUM((SELECT COUNT(*) FROM events AS e JOIN round_player_sides AS rps ON rps.match_id = e.match_id AND rps.round = e.round AND rps.steam_id = e.attacker WHERE e.match_id = rsc.match_id AND e.round = rsc.round AND e.kind = 'bomb_plant' AND e.post_match = 0 AND rps.side = rsc.side)) AS v FROM round_side_classes AS rsc WHERE rsc.match_id = :match_id AND (rsc.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: count(events WHERE kind = bomb_plant, attacker on that side) — bombs that team planted, addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_bomb_defuses", expr: "SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT rsc.match_id AS mid, rsc.team AS grp, SUM((SELECT COUNT(*) FROM events AS e JOIN round_player_sides AS rps ON rps.match_id = e.match_id AND rps.round = e.round AND rps.steam_id = e.attacker WHERE e.match_id = rsc.match_id AND e.round = rsc.round AND e.kind = 'bomb_defuse' AND e.post_match = 0 AND rps.side = rsc.side)) AS v FROM round_side_classes AS rsc WHERE rsc.match_id = :match_id AND (rsc.team <> '') GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: count(events WHERE kind = bomb_defuse, attacker on that side) — bombs that team defused, addressed per team (no partition), over the joined sources.",
	},
	{
		name: "match_plus_minus", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, COALESCE(k.n, 0) - COALESCE(d.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker) k ON k.match_id = ps.match_id AND k.steam_id = ps.steam_id LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT match_id, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY match_id, victim) d ON d.match_id = ps.match_id AND d.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", subject: "", format: "int", shortName: "+/-",
		interpretation: "Formula: sum(kills) minus sum(deaths) — kills this player earned minus deaths this player suffered in the match, addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_kpr", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(k.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)) SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker) k ON k.match_id = ps.match_id AND k.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: sum(kills) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — kills per round, NULL when the player has no rounds.",
	},
	{
		name: "match_dpr", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(d.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0) SELECT match_id, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY match_id, victim) d ON d.match_id = ps.match_id AND d.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: sum(deaths) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — deaths per round, NULL when the player has no rounds.",
	},
	{
		name: "match_apr", expr: "SELECT ps.steam_id AS subject_key, '' AS dim, 1.0 * COALESCE(a.n, 0) / NULLIF(r.n, 0) AS value FROM player_stats ps LEFT JOIN (WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side) AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side)) SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister) a ON a.match_id = ps.match_id AND a.steam_id = ps.steam_id LEFT JOIN (SELECT match_id, steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY match_id, steam_id) r ON r.match_id = ps.match_id AND r.steam_id = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: sum(assists) ÷ count(rounds played) in the match, addressed per player (no partition), over the joined sources — cross-team assists per round, NULL when the player has no rounds.",
	}, {
		name: "match_adr_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_adr') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a ADR value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_apr_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_apr') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a assists per round value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_clutch_wins_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_clutch_wins') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a clutches won value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_dpr_fz", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_dpr') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (mu.m - b.x) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (mean - x) ÷ population sd over the match's players, so low deaths per round is high; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_kast_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_kast') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a KAST% value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_kpr_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_kpr') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a kills per round value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_opening_success_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_opening_success_rate') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a opening success rate value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "match_trade_rate_z", expr: "WITH b AS (SELECT m.subject_key AS sid, m.value AS x FROM metric('match_trade_rate') AS m JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key WHERE m.value IS NOT NULL), mu AS (SELECT AVG(x) AS m FROM b), sd AS (SELECT SQRT(AVG((b.x - mu.m) * (b.x - mu.m))) AS s FROM b, mu) SELECT b.sid AS subject_key, '' AS dim, CASE WHEN sd.s > 1e-9 THEN (b.x - mu.m) / sd.s END AS value FROM b, mu, sd",
		scope: "match", subject: "", format: "float2", shortName: "",
		interpretation: "Formula: (x - mean) ÷ population sd over the match's players with a trade success rate value; NULL when sd is 0. addressed per player (no partition), over the joined sources.",
	},
	{
		name: "team_round_util_damage", expr: "WITH tu AS (SELECT rps.round AS round, rsc.team AS team, SUM(ue.damage) AS v FROM utility_events AS ue JOIN round_player_sides AS rps ON rps.match_id = ue.match_id AND rps.round = ue.round AND rps.steam_id = ue.thrower JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE ue.match_id = :match_id AND rsc.team <> '' AND ue.thrower <> '' AND NOT is_bot_key(ue.thrower) GROUP BY rps.round, rsc.team) SELECT rsc.team AS subject_key, CAST(rsc.round AS TEXT) AS dim, COALESCE(tu.v, 0) AS value FROM round_side_classes AS rsc LEFT JOIN tu ON tu.round = rsc.round AND tu.team = rsc.team WHERE rsc.match_id = :match_id AND rsc.team <> ''",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(utility_events.damage) of the grenades the team's players threw in the round, humans only — addressed per team, dim = round. A round with no throws is 0.",
	},
	{
		name: "team_round_util_blind_ms", expr: "WITH tu AS (SELECT rps.round AS round, rsc.team AS team, SUM(ue.flash_ms) AS v FROM utility_events AS ue JOIN round_player_sides AS rps ON rps.match_id = ue.match_id AND rps.round = ue.round AND rps.steam_id = ue.thrower JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE ue.match_id = :match_id AND rsc.team <> '' AND ue.thrower <> '' AND NOT is_bot_key(ue.thrower) GROUP BY rps.round, rsc.team) SELECT rsc.team AS subject_key, CAST(rsc.round AS TEXT) AS dim, COALESCE(tu.v, 0) AS value FROM round_side_classes AS rsc LEFT JOIN tu ON tu.round = rsc.round AND tu.team = rsc.team WHERE rsc.match_id = :match_id AND rsc.team <> ''",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(utility_events.flash_ms) of the flashes the team's players threw in the round, every blind counted (friendly too), humans only — addressed per team, dim = round. No flashes: 0.",
	},
	{
		name: "team_round_smokes_thrown", expr: "WITH tu AS (SELECT rps.round AS round, rsc.team AS team, SUM(CASE WHEN ue.kind = 'smoke' THEN 1 ELSE 0 END) AS v FROM utility_events AS ue JOIN round_player_sides AS rps ON rps.match_id = ue.match_id AND rps.round = ue.round AND rps.steam_id = ue.thrower JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE ue.match_id = :match_id AND rsc.team <> '' AND ue.thrower <> '' AND NOT is_bot_key(ue.thrower) GROUP BY rps.round, rsc.team) SELECT rsc.team AS subject_key, CAST(rsc.round AS TEXT) AS dim, COALESCE(tu.v, 0) AS value FROM round_side_classes AS rsc LEFT JOIN tu ON tu.round = rsc.round AND tu.team = rsc.team WHERE rsc.match_id = :match_id AND rsc.team <> ''",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: count(utility_events of kind smoke) the team's players threw in the round, humans only — addressed per team, dim = round (subject = the team's final side). A round with no smokes is 0.",
	},
	{
		name: "team_smokes_thrown", expr: "WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'smoke' GROUP BY thrower) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(count of utility_events of kind smoke) over the team players (the smokes_thrown counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_he_thrown", expr: "WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'he' GROUP BY thrower) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(count of utility_events of kind he) over the team players (the he_thrown counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_molotovs_thrown", expr: "WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'molotov' GROUP BY thrower) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(count of utility_events of kind molotov) over the team players (the molotovs_thrown counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_decoys_thrown", expr: "WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id AND kind = 'decoy' GROUP BY thrower) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(count of utility_events of kind decoy) over the team players (the decoys_thrown counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_util_nades", expr: `WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)), th AS (SELECT thrower AS steam_id, COUNT(*) AS n FROM utility_events WHERE match_id = :match_id GROUP BY thrower) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(th.n, 0)) AS v FROM pt LEFT JOIN th ON th.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id`,
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(count of utility_events, every kind — flashes included) over the team players (the match_util_nades counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_flash_assists", expr: "WITH fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + 5000 * COALESCE(NULLIF(m.tick_rate, 0), 64) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'blind' AND e.post_match = 0), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= 300 THEN 1 ELSE 0 END AS floor_ok, 4870 AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend), kk AS (SELECT e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0 AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)), fa AS (SELECT steam_id, COUNT(*) AS n FROM (SELECT DISTINCT fb.thrower AS steam_id, kk.tick AS tick, kk.victim AS victim FROM fb JOIN kk ON kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend WHERE COALESCE(fb.t_side, '') <> '' AND NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side) AND fb.victim <> '' AND fb.victim <> fb.thrower) GROUP BY steam_id), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM(COALESCE(fa.n, 0)) AS v FROM pt LEFT JOIN fa ON fa.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: sum(flash_assists) over the team players (the flash_assists counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_opening_kills", expr: "WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> ''), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id)) AS v FROM pt GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "int", shortName: "",
		interpretation: "Formula: count(kill_tags rows WHERE kind = opening) by the opening killer, summed over the team players, addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_opening_success_rate", expr: "WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> ''), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, 1.0 * SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id)) / NULLIF(SUM((SELECT COUNT(*) FROM op WHERE op.killer = pt.steam_id OR op.victim = pt.steam_id)), 0) AS v FROM pt GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "Formula: team opening kills ÷ team opening attempts, summed over the team players (the opening_success_rate counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_trade_rate", expr: "WITH pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, 1.0 * SUM(ps.trade_kills) / NULLIF(SUM(mto.opps), 0) AS v FROM pt JOIN player_stats AS ps ON ps.match_id = pt.match_id AND ps.steam_id = pt.steam_id LEFT JOIN match_trade_opps AS mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "percent", shortName: "",
		interpretation: "Formula: sum(trade_kills) ÷ sum(match_trade_opps.opps) over the team players (the trade_rate counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "team_utility_damage_per_round", expr: "WITH enr AS (SELECT ue.thrower AS steam_id, SUM(d.capped_dmg) AS dmg FROM utility_events AS ue JOIN events AS d ON d.match_id = ue.match_id AND d.round = ue.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = ue.thrower AND d.attacker <> d.victim AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 LEFT JOIN round_player_sides sa ON sa.match_id = d.match_id AND sa.round = d.round AND sa.steam_id = d.attacker LEFT JOIN round_player_sides sv ON sv.match_id = d.match_id AND sv.round = d.round AND sv.steam_id = d.victim WHERE ue.match_id = :match_id AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND ((ue.kind = 'he' AND d.weapon = 'HE Grenade') OR (ue.kind = 'molotov' AND d.weapon IN ('Molotov', 'Incendiary Grenade')) OR (ue.kind = 'flash' AND d.weapon = 'Flashbang') OR (ue.kind = 'smoke' AND d.weapon = 'Smoke Grenade') OR (ue.kind = 'decoy' AND d.weapon = 'Decoy Grenade')) GROUP BY ue.thrower), pst AS (SELECT thrower AS steam_id, SUM(damage) AS dmg FROM utility_events WHERE match_id = :match_id AND kind IN ('he', 'molotov') GROUP BY thrower), rp AS (SELECT steam_id, COUNT(*) AS n FROM round_player_sides WHERE match_id = :match_id GROUP BY steam_id), pt AS (SELECT DISTINCT rps.match_id AS match_id, rps.steam_id AS steam_id, rsc.team AS team FROM round_player_sides AS rps JOIN round_side_classes AS rsc ON rsc.match_id = rps.match_id AND rsc.round = rps.round AND rsc.side = rps.side WHERE rps.match_id = :match_id AND rsc.team <> '' AND rps.steam_id <> '' AND NOT is_bot_key(rps.steam_id)) SELECT grp AS subject_key, '' AS dim, v AS value FROM (SELECT pt.match_id AS mid, pt.team AS grp, 1.0 * SUM(COALESCE(pst.dmg, 0) + COALESCE(enr.dmg, 0)) / NULLIF(MAX((SELECT COUNT(DISTINCT rp.round) FROM round_player_sides AS rp JOIN pt AS p2 ON p2.steam_id = rp.steam_id AND p2.match_id = rp.match_id WHERE rp.match_id = pt.match_id AND p2.team = pt.team)), 0) AS v FROM pt LEFT JOIN pst ON pst.steam_id = pt.steam_id LEFT JOIN enr ON enr.steam_id = pt.steam_id GROUP BY mid, grp ORDER BY mid, grp) WHERE mid = :match_id",
		scope: "match", subject: "team", format: "float1", shortName: "",
		interpretation: "Formula: sum(utility damage) of the team players ÷ rounds the team played (the utility_damage_per_round counting), addressed per team (no partition), over the joined sources.",
	},
	{
		name: "career_trade_involvement_per_round", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * ((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_trade_kills')) + (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_traded_deaths'))) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_rounds')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_rounds'))`,
		scope: "profile", format: "float2", shortName: "",
		interpretation: "corpus: (trade kills + traded deaths) over 72 rounds per player; trade kills and traded deaths follow the seed's per-player index",
		rows:           8, wantValues: []float64{1.0 / 12, 1.0 / 6, 1.0 / 4, 1.0 / 3, 5.0 / 12, 1.0 / 2, 7.0 / 24, 1.0 / 3},
	},
	{
		name: "career_kill_after_death_share", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT COUNT(*) FROM (SELECT DISTINCT kt.match_id, kt.tick, kt.a_steam, kt.b_steam FROM kill_tags kt JOIN matches AS m ON m.id = kt.match_id AND m.status = 'ready' WHERE kt.kind = 'trade' AND kt.a_steam = :steam_id)) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_kills')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_kills'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "corpus: DISTINCT trade-tagged kills over kills per player, addressed per player — the numerator counts each trade kill once however many deaths it answered (kill_tags kind=trade, distinct match/tick/a/b), so it can never top the kill denominator",
		rows:           8, wantValues: []float64{0, 1.0 / 2, 0, 1.0 / 2, 1.0 / 4, 0, 1.0 / 2, 0},
	},
	{
		name: "career_utility_enabled_kill_share", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * ((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flash_assists')) + (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_blind_kills'))) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_team_kills')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_team_kills'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "corpus: the player_stats team key is unset, so every team total is NULL and the share is NULL",
		rows:           8, wantValues: []float64{math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN()},
	},
	{
		name: "career_damage_share", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_total_damage')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_team_damage')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_total_damage'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "corpus: the player_stats team key is unset, so every team total is NULL and the share is NULL",
		rows:           8, wantValues: []float64{math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN()},
	},
	{
		name: "career_assist_share", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_assists')) / NULLIF((SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_team_assists')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_assists'))`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "corpus: the player_stats team key is unset, so every team total is NULL and the share is NULL",
		rows:           8, wantValues: []float64{math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN(), math.NaN()},
	},
	{
		name: "match_team_kills", expr: `WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric('match_kills') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id) GROUP BY ps.steam_id`,
		scope: "match", format: "int", shortName: "",
		interpretation: "match-scope team total over the team key; the corpus has no team key, so the values are NULL and the rows are checked through the known-answer test",
	},
	{
		name: "match_team_damage", expr: `WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric('match_total_damage') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id) GROUP BY ps.steam_id`,
		scope: "match", format: "int", shortName: "",
		interpretation: "match-scope team total over the team key; the corpus has no team key, so the values are NULL and the rows are checked through the known-answer test",
	},
	{
		name: "match_team_assists", expr: `WITH kv AS (SELECT m.subject_key AS steam_id, m.value AS v FROM metric('match_assists') AS m JOIN player_stats AS p ON p.match_id = :match_id AND p.steam_id = m.subject_key) SELECT ps.steam_id AS subject_key, '' AS dim, SUM(kv.v) AS value FROM player_stats AS ps LEFT JOIN player_stats AS t ON t.match_id = ps.match_id AND t.team = ps.team AND ps.team <> '' LEFT JOIN kv ON kv.steam_id = t.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id) GROUP BY ps.steam_id`,
		scope: "match", format: "int", shortName: "",
		interpretation: "match-scope team total over the team key; the corpus has no team key, so the values are NULL and the rows are checked through the known-answer test",
	},
	{
		name: "match_pair_share", expr: `SELECT m.subject_key AS subject_key, m.dim AS dim, CASE WHEN d.value > 0 THEN 1.0 * m.value / d.value END AS value FROM metric('match_killed_by_matrix') AS m JOIN metric('match_deaths') AS d ON d.subject_key = m.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = m.subject_key`,
		scope: "match", partition: "killer", format: "percent", shortName: "",
		interpretation: "Per player per match, dim = killer steam id: this player share of deaths that came from that killer (kills by killer over deaths), NULL with no deaths.",
		rows:           0,
	},
	{
		name: "match_opening_traded_death_rate", expr: `SELECT t.subject_key AS subject_key, '' AS dim, CASE WHEN d.value > 0 THEN 1.0 * t.value / d.value END AS value FROM metric('match_traded_opening_deaths') AS t JOIN metric('match_opening_deaths') AS d ON d.subject_key = t.subject_key JOIN player_stats AS ps ON ps.match_id = :match_id AND ps.steam_id = t.subject_key`,
		scope: "match", partition: "", format: "percent", shortName: "Traded death %",
		interpretation: "Per player per match: traded opening deaths over opening deaths, NULL with no opening deaths.",
		rows:           0,
	},
	{
		name: "match_most_died_to_opening", expr: `WITH op AS (SELECT a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') , oc AS (SELECT victim, killer AS opp, COUNT(*) AS n FROM op GROUP BY victim, killer), top AS (SELECT victim, MAX(n) AS m FROM oc GROUP BY victim) SELECT oc.victim AS subject_key, oc.opp AS dim, oc.n AS value FROM oc JOIN top ON top.victim = oc.victim AND oc.n = top.m WHERE oc.victim <> '' AND NOT is_bot_key(oc.victim)`,
		scope: "match", partition: "killer", format: "int", shortName: "",
		interpretation: "Per player per match, dim = killer steam id: the killer with the most opening deaths to this player, ties all get a row.",
		rows:           0,
	},
	{
		name: "match_opening_attempts_by_side", expr: `WITH op AS (SELECT round, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') SELECT ps.steam_id AS subject_key, rps.side AS dim, COUNT(*) AS value FROM player_stats ps JOIN round_player_sides rps ON rps.match_id = ps.match_id AND rps.steam_id = ps.steam_id JOIN op ON op.round = rps.round AND (op.killer = ps.steam_id OR op.victim = ps.steam_id) WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id) GROUP BY ps.steam_id, rps.side`,
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: opening attempts (killer or victim) in rounds the player was on that side.",
		rows:           0,
	},
	{
		name: "match_opening_deaths_by_side", expr: `WITH op AS (SELECT round, a_steam AS killer, b_steam AS victim FROM kill_tags WHERE kill_tags.match_id = :match_id AND kind = 'opening' AND a_steam <> '' AND b_steam <> '') SELECT ps.steam_id AS subject_key, rps.side AS dim, COUNT(*) AS value FROM player_stats ps JOIN round_player_sides rps ON rps.match_id = ps.match_id AND rps.steam_id = ps.steam_id JOIN op ON op.round = rps.round AND op.victim = ps.steam_id WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id) GROUP BY ps.steam_id, rps.side`,
		scope: "match", partition: "side", format: "int", shortName: "",
		interpretation: "Per player per match, dim = side: opening deaths in rounds the player was on that side.",
		rows:           0,
	},
	{
		name: "career_opening_attempts_by_side", expr: `SELECT :steam_id AS subject_key, a.dim AS dim, SUM(a.value) AS value FROM metric('match_opening_attempts_by_side') AS a GROUP BY a.dim`,
		scope: "profile", partition: "side", format: "int", shortName: "",
		interpretation: "career opening attempts by side on the synthetic corpus, observed: 18 per player, players 1-4 on ct and 5-8 on t (the side split of the run, checked against the one-side corpus)",
		rows:           8, wantValues: []float64{18, 18, 18, 18, 18, 18, 18, 18}, wantDims: []string{"ct", "ct", "ct", "ct", "t", "t", "t", "t"},
	},
	{
		name: "match_round_kill_diff", expr: `WITH k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, (e.victim <> '' AND e.attacker = e.victim AND e.weapon = 'World' AND dc.attacker IS NOT NULL) AS fake, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE match_id = :match_id AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim LEFT JOIN round_player_sides ss ON ss.match_id = e.match_id AND ss.round = e.round AND ss.steam_id = e.assister WHERE e.match_id = :match_id AND e.kind = 'kill' AND e.post_match = 0), ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND NOT (COALESCE(a_side, '') <> '' AND a_side = v_side)), kl AS (SELECT round, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY round, attacker), de AS (SELECT round, victim AS steam_id, COUNT(*) AS n FROM k WHERE victim <> '' GROUP BY round, victim), kd AS (SELECT prs.round AS round, prs.steam_id AS steam_id, COALESCE(kl.n, 0) - COALESCE(de.n, 0) AS diff FROM player_round_stats prs JOIN players p ON p.match_id = prs.match_id AND p.steam_id = prs.steam_id AND p.is_bot = 0 LEFT JOIN kl ON kl.round = prs.round AND kl.steam_id = prs.steam_id LEFT JOIN de ON de.round = prs.round AND de.steam_id = prs.steam_id WHERE prs.match_id = :match_id) SELECT steam_id AS subject_key, CAST(round AS TEXT) AS dim, SUM(diff) OVER (PARTITION BY steam_id ORDER BY round) AS value FROM kd`,
		scope: "match", subject: "player", partition: "round", format: "int", shortName: "",
		interpretation: "Per player per match, dim = round: running kills less deaths.",
		rows:           0,
	},
	{
		name: "match_round_score", expr: `WITH sd AS (SELECT 'ct' AS side UNION ALL SELECT 't'), rt AS (SELECT w.number AS number, w.wteam AS wteam, CASE WHEN w.winner IN ('ct', 't') AND (w.wteam IS NULL OR w.wteam NOT IN ('ct', 't')) THEN 1 ELSE 0 END AS unk FROM (SELECT rd.number AS number, rd.winner AS winner, (SELECT rsc.team FROM round_side_classes AS rsc WHERE rsc.match_id = rd.match_id AND rsc.round = rd.number AND rsc.side = rd.winner) AS wteam FROM rounds AS rd WHERE rd.match_id = :match_id AND rd.number >= 1) AS w) SELECT sd.side AS subject_key, CAST(rt.number AS TEXT) AS dim, CASE WHEN SUM(rt.unk) OVER (PARTITION BY sd.side ORDER BY rt.number) > 0 THEN NULL ELSE SUM(CASE WHEN rt.wteam = sd.side THEN 1 ELSE 0 END) OVER (PARTITION BY sd.side ORDER BY rt.number) END AS value FROM sd CROSS JOIN rt`,
		scope: "match", subject: "match", partition: "round", format: "int", shortName: "",
		interpretation: "Per team per match, dim = round: the team's running total of counted round wins (NULL once a round's winner has no known team).",
		rows:           0,
	},
	{
		name: "career_avg_flash_assists", expr: `SELECT :steam_id AS subject_key, '' AS dim, 1.0 * (SELECT CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END FROM metric('match_flash_assists')) / NULLIF((SELECT COUNT(*) FROM metric('match_won')), 0) AS value WHERE EXISTS (SELECT 1 FROM metric('match_flash_assists'))`,
		scope: "profile", format: "float1", shortName: "",
		interpretation: "Corpus snapshot: the corpus has no flash assists, so each of the eight players reads 0.",
		rows:           8, wantAll: 0,
	},
	{
		name: "career_opponent_win_with", expr: `WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' WHERE me.steam_id = :steam_id AND me.side <> '' AND r.winner <> ''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS opp, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side <> '' AND o.side <> pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.opp AS dim, 1.0 * wt.w / wt.n AS value FROM wt CROSS JOIN tot`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "Corpus snapshot: 32 rows, one per player and opponent (humans only); the round win rate with the opponent on the other side is 0.5 in each.",
		rows:           32, wantAll: 0.5,
	},
	{
		name: "career_opponent_win_without", expr: `WITH pr AS (SELECT me.match_id AS mid, me.round AS rnd, me.side AS side, CASE WHEN r.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS r ON r.match_id = me.match_id AND r.number = me.round JOIN matches AS mt ON mt.id = me.match_id AND mt.status = 'ready' WHERE me.steam_id = :steam_id AND me.side <> '' AND r.winner <> ''), tot AS (SELECT COUNT(*) AS n, COALESCE(SUM(pr.won), 0) AS w FROM pr), wt AS (SELECT o.steam_id AS opp, COUNT(*) AS n, SUM(pr.won) AS w FROM pr JOIN round_player_sides AS o ON o.match_id = pr.mid AND o.round = pr.rnd AND o.side <> '' AND o.side <> pr.side AND o.steam_id <> :steam_id JOIN players AS pl ON pl.match_id = o.match_id AND pl.steam_id = o.steam_id AND pl.is_bot = 0 GROUP BY o.steam_id) SELECT :steam_id AS subject_key, wt.opp AS dim, 1.0 * (tot.w - wt.w) / (tot.n - wt.n) AS value FROM wt CROSS JOIN tot`,
		scope: "profile", format: "percent", shortName: "",
		interpretation: "Corpus snapshot: 32 rows, one per player and opponent; there are no rounds without the opponent on the other side, so each is NULL.",
		rows:           32, wantAll: math.NaN(),
	},
	{
		name: "match_weapon_head_accuracy", expr: `WITH hx AS (SELECT e.attacker AS sh, e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker LEFT JOIN round_player_sides sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim WHERE e.match_id = :match_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN ('HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade') AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side) AND EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon) GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon) SELECT hx.sh AS subject_key, hx.weapon AS dim, 1.0 * SUM(hx.head) / COUNT(*) AS value FROM hx WHERE hx.sh <> '' AND NOT is_bot_key(hx.sh) AND hx.weapon <> 'World' GROUP BY hx.sh, hx.weapon`,
		scope: "match", partition: "weapon", format: "percent", shortName: "Head accuracy %",
		interpretation: "Per player per match, dim = weapon: shots with a counted hit to the head over shots with a counted hit. Match-scope: the save gate and run are proven here, the values by the aim equivalence suites.",
		rows:           0, wantAll: 0,
	},
	{
		name: "map_matches", expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready' AND map = :map_name",
		scope: "map", subject: "map", format: "int", shortName: "",
	}, {name: "map_rounds", expr: mapStatExpr["map_rounds"], scope: "map", subject: "map", format: "int", shortName: ""},
	{name: "map_round_win_pct", expr: mapStatExpr["map_round_win_pct"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_role_win_pct", expr: mapStatExpr["map_role_win_pct"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_buy_class_win_pct", expr: mapStatExpr["map_buy_class_win_pct"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_round_end_reasons", expr: mapStatExpr["map_round_end_reasons"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_bomb_plant_sites", expr: mapStatExpr["map_bomb_plant_sites"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_bomb_defuse_pct", expr: mapStatExpr["map_bomb_defuse_pct"], scope: "map", subject: "map", format: "percent", shortName: ""},
	{name: "map_avg_round_seconds", expr: mapStatExpr["map_avg_round_seconds"], scope: "map", subject: "map", format: "float1", shortName: ""},
	{name: "map_xvy_win_pct", expr: mapStatExpr["map_xvy_win_pct"], scope: "map", subject: "map", format: "percent", shortName: ""},

	// Zone statistics: the heatmap kinds as zone metrics (15 kinds x match, career, map).
	// The corpus installs no zone set, so every zone linkage is absent and every row count is 0.
	{name: "career_zone_damage", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_damage') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_deaths", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_deaths') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_decoy_det", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_decoy_det') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_decoy_thrown", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_decoy_thrown') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_flash_det", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_flash_det') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_flash_thrown", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_flash_thrown') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_he_det", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_he_det') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_he_thrown", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_he_thrown') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_kd", expr: `WITH k AS (SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_kills') GROUP BY dim), d AS (SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_deaths') GROUP BY dim) , dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim`, scope: "profile", format: "float2", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_kills", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_kills') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_molotov_det", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_molotov_det') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_molotov_thrown", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_molotov_thrown') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_presence", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_presence') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_smoke_det", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_smoke_det') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "career_zone_smoke_thrown", expr: `SELECT :steam_id AS subject_key, dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_smoke_thrown') GROUP BY dim`, scope: "profile", format: "int", shortName: "",
		interpretation: "The pool reads the match-grain rows the corpus never produced (no zone linkages), so no rows return.",
		rows:           0},
	{name: "map_zone_damage", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_damage') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_deaths", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_deaths') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_decoy_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_decoy_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_decoy_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_decoy_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_flash_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_flash_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_flash_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_flash_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_he_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_he_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_he_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_he_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_kd", expr: `WITH k AS (SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_kills') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim), d AS (SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_deaths') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim) , dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim`, scope: "map", format: "float2", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_kills", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_kills') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_molotov_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_molotov_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_molotov_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_molotov_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_presence", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_presence') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_smoke_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_smoke_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "map_zone_smoke_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_smoke_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone compute test.",
		rows:           0},
	{name: "match_zone_damage", expr: `SELECT e.victim AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'damage' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY e.victim, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_deaths", expr: `SELECT e.victim AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY e.victim, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_decoy_det", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Decoy Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_decoy_thrown", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Decoy Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_flash_det", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Flashbang') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_flash_thrown", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Flashbang') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_he_det", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('HE Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_he_thrown", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('HE Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_kd", expr: `WITH k AS (SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)), d AS (SELECT e.victim AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY e.victim, m.map || '|' || CAST(ez.zone_key AS TEXT)) , dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim`, scope: "match", format: "float2", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_kills", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_molotov_det", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Molotov', 'Incendiary Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_molotov_thrown", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Molotov', 'Incendiary Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_presence", expr: `WITH p AS (SELECT m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.attacker AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) UNION ALL SELECT m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.victim AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim)) SELECT p.party AS subject_key, p.dim AS dim, COUNT(*) AS value FROM p GROUP BY p.party, p.dim`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_smoke_det", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Smoke Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	{name: "match_zone_smoke_thrown", expr: `SELECT e.attacker AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Smoke Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY e.attacker, m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the match count returns no rows; the zone compute test proves the populated case.",
		rows:           0},
	// The all-players zone statistics (Match + Maps): the same heat kinds folded
	// across players, humans only. The match rows read the linkages with the player
	// out of the grouping; the map rows pool those folded rows through metric().
	{name: "map_zone_all_damage", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_damage') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_deaths", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_deaths') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_decoy_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_decoy_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_decoy_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_decoy_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_flash_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_flash_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_flash_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_flash_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_he_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_he_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_he_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_he_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_kd", expr: `WITH k AS (SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_kills') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim), d AS (SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_deaths') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim) , dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim`, scope: "map", subject: "zone", format: "float2", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_kills", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_kills') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_molotov_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_molotov_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_molotov_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_molotov_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_presence", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_presence') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_smoke_det", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_smoke_det') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "map_zone_all_smoke_thrown", expr: `SELECT r.subject_key AS subject_key, r.dim AS dim, CASE WHEN COUNT(*) = COUNT(value) THEN SUM(value) END AS value FROM metric('match_zone_all_smoke_thrown') AS r WHERE :map_name <> '' GROUP BY r.subject_key, r.dim`, scope: "map", subject: "zone", format: "int", shortName: "",
		interpretation: "Map-scoped rows return after the save gate here; their values are pinned by the zone aggregate test.",
		rows:           0},
	{name: "match_zone_all_damage", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'damage' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_deaths", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_decoy_det", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Decoy Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_decoy_thrown", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Decoy Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_flash_det", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Flashbang') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_flash_thrown", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Flashbang') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_he_det", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('HE Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_he_thrown", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('HE Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_kd", expr: `WITH k AS (SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)), d AS (SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)) , dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d) SELECT dims.subject_key AS subject_key, dims.dim AS dim, CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value FROM dims LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim`, scope: "match", subject: "zone", format: "float2", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_kills", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'kill' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_molotov_det", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Molotov', 'Incendiary Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_molotov_thrown", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Molotov', 'Incendiary Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_presence", expr: `WITH p AS (SELECT m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.attacker AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) UNION ALL SELECT m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.victim AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'victim' AND ez.zone_key IS NOT NULL AND e.victim <> '' AND NOT is_bot_key(e.victim)) SELECT '' AS subject_key, p.dim AS dim, COUNT(*) AS value FROM p GROUP BY p.dim`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_smoke_det", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade' AND e.weapon IN ('Smoke Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
	{name: "match_zone_all_smoke_thrown", expr: `SELECT '' AS subject_key, m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, COUNT(*) AS value FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id WHERE ez.match_id = :match_id AND ez.src = 'event' AND ez.role = 'attacker' AND e.kind = 'grenade_throw' AND e.weapon IN ('Smoke Grenade') AND ez.zone_key IS NOT NULL AND e.attacker <> '' AND NOT is_bot_key(e.attacker) GROUP BY m.map || '|' || CAST(ez.zone_key AS TEXT)`, scope: "match", subject: "zone", format: "int", shortName: "",
		interpretation: "The synthetic corpus carries no zone-event linkages (it installs no zone set), so the all-players count returns no rows; the zone aggregate test proves the populated case.",
		rows:           0},
}

// counterStrafeRaw is the counter_strafe_rate statement in its macro form (the schema
// seed text, quotes undoubled); counterStrafeExpr is its expanded form, the expr the
// seed stores.
const counterStrafeRaw = `WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon FROM events AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.kind = 'weapon_fire' AND e.attacker = :steam_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = :steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = :steam_id OR w.p2 = :steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.weapon), judged AS (SELECT spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) SELECT :steam_id AS subject_key, '' AS dim, 1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged`

// matchCounterStrafeRaw is the match_counter_strafe_rate statement in its macro form (the schema seed text,
// quotes undoubled); matchCounterStrafeExpr is its expanded form, the run_expr the seed stores.
const matchCounterStrafeRaw = `WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon, e.attacker AS steam_id FROM events AS e WHERE e.kind = 'weapon_fire' AND e.match_id = :match_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.steam_id AS steam_id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = ev.steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = ev.steam_id OR w.p2 = ev.steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.steam_id, ev.weapon), judged AS (SELECT spd.steam_id AS steam_id, spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) SELECT judged.steam_id AS subject_key, '' AS dim, 1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged WHERE {{HUMAN:judged.steam_id}} GROUP BY judged.steam_id`

var matchCounterStrafeExpr = func() string {
	e, err := store.ExpandMetricMacros(matchCounterStrafeRaw)
	if err != nil {
		panic(err)
	}
	return e
}()

var counterStrafeExpr = func() string {
	e, err := store.ExpandMetricMacros(counterStrafeRaw)
	if err != nil {
		panic(err)
	}
	return e
}()

// eightLabels is the corpus roster in subject (steam_id) ASC order —
// every grouped preview's label expectation.
const eightLabels = "Alice,Bob,Carol,Dave,Eve,Frank,Grace,Heidi"

// threeMapDims is the map partition's row order for EIGHT players (dim
// ASC per subject: de_dust2, de_inferno, de_mirage — the corpus plays
// each map once), the wantDims expectation of every map seed row.
var threeMapDims = []string{
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
	"de_dust2", "de_inferno", "de_mirage",
}

// mapADRValues is the map_adr fixture: player i's pooled per-map ADR —
// 100i damage ÷ 24 counted rounds, once per map (players 1..8, three
// dims each).
var mapADRValues = []float64{
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
	97.5,
}

// TestBuiltinSeedMetrics is the acceptance test: the schema-seeded
// builtins must (a) exist with seeded expr + subject-addressed doc
// matching this table, (b) compile, (c) return the hand-computed seed
// values with labels and sample sizes, and (d) carry formula
// documentation.
func TestBuiltinSeedMetrics(t *testing.T) {
	st := seededStore(t)

	// (a) Lock the schema-seeded builtin rows to this table. The
	// group_by column no longer exists (stored-metrics W1) and the
	// groupBy parameter retired with W2: the lock is scope + format +
	// short_name + the subject-addressed doc, per the schema.sql
	// coordination-contract header. The doc reword moves WITH this lock
	// (schema.sql's seed doc is prose-only — no DDL structure change):
	// the retired "grouped by player" phrasing must be gone and the
	// subject-addressed one present — "addressed per player" for every
	// seed, with the join wording ("over the joined sources") required
	// of exactly the multi-source exprs (the criterion that partitions
	// the two phrasings).
	res, err := st.RunReadOnly(
		// The F2 raw fold seeds (raw_*) are locked by TestRawFoldSeeds, not this table;
		// the clutch raw seed (PLAN item 19) is not a sugar row either, and neither is the
		// xvy raw seed (restored 2026-11-30; its known answers are TestXvYRosterRule).
		// match_kills_by_weapon and match_raw_rounds_played were raw fold seeds renamed to
		// the match scope (2026-11-30, PV-07): no fixture row here; their values are
		// covered by the scoreboard and analytics store tests. career_role_* are locked by
		// TestRoleWinRates.
		`SELECT name, run_expr, doc, format, short_name FROM metrics WHERE origin = 'builtin' AND name NOT LIKE 'raw\_%' ESCAPE '\' AND name NOT IN ('raw_round_clutch', 'raw_round_xvy', 'match_kills_by_weapon', 'match_raw_rounds_played', 'career_role_win_rate', 'career_role_rounds') ORDER BY name`,
		nil, 500, 5000,
	)
	if err != nil {
		t.Fatalf("read builtins: %v", err)
	}
	// There is no scope, subject or partition column (dogfood/PLAN.md ruling
	// 51): the scope is derived from each statement's binds and checked here.
	type seedRow struct{ expr, doc, format, shortName string }
	got := map[string]seedRow{}
	for _, r := range res.Rows {
		if liveBuiltinBind.MatchString(r[1].(string)) {
			// Live-scope builtins are read through ReadLiveMetricRows and pinned
			// by the profile equality tests, not seeded here (see the preview test).
			continue
		}
		got[r[0].(string)] = seedRow{
			expr: r[1].(string), doc: r[2].(string), format: r[3].(string), shortName: r[4].(string),
		}
	}
	if len(got) != len(builtinSeed) {
		t.Errorf("builtin count = %d, want %d", len(got), len(builtinSeed))
	}
	for _, f := range builtinSeed {
		row, ok := got[f.name]
		if !ok {
			t.Errorf("builtin %q missing from the schema seed", f.name)
			continue
		}
		wantSubject := f.subject
		if wantSubject == "" {
			wantSubject = "player" // the DDL default every player row relies on
		}
		if row.expr != f.expr {
			t.Errorf("builtin %q seeded expr = %q, want %q", f.name, row.expr, f.expr)
		}
		if got := store.ScopeOfExpr(row.expr); got != f.scope {
			t.Errorf("builtin %q derives scope %q from its binds, want %q", f.name, got, f.scope)
		}
		if row.format != f.format {
			t.Errorf("builtin %q format = %q, want %q", f.name, row.format, f.format)
		}
		if row.shortName != f.shortName {
			t.Errorf("builtin %q short_name = %q, want %q", f.name, row.shortName, f.shortName)
		}
		if row.doc == "" {
			t.Errorf("builtin %q has empty doc (every metric documents its formula)", f.name)
		}
		if strings.Contains(row.doc, "grouped by player") {
			t.Errorf("builtin %q doc still carries the retired groupBy phrasing: %s", f.name, row.doc)
		}
		if want := "addressed per " + wantSubject; !strings.Contains(row.doc, want) {
			t.Errorf("builtin %q doc missing %q (the subject-addressed phrasing): %s", f.name, want, row.doc)
		}
	}

	// (b)+(c)+(d) compile → run → assert values, sample sizes, labels.
	// Every seed is raw SQL (ruling 22). Its stored result is the reserved
	// columns only: no N, no label. A profile seed runs library-wide, so its
	// rows are the fixture's rows. A match seed stores one row set per match
	// (there is no library-wide view of a match-scoped statement), so it is
	// checked here by running at every corpus match; its values are proven
	// per match by the equivalence suites.
	matchIDs := []int64{}
	ids, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 100, 5000)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	for _, r := range ids.Rows {
		matchIDs = append(matchIDs, r[0].(int64))
	}
	for _, f := range builtinSeed {
		t.Run(f.name, func(t *testing.T) {
			if _, perr, err := CheckRawSave(st, f.expr); err != nil || perr != nil {
				t.Fatalf("save gate: perr=%v err=%v", perr, err)
			}
			if f.scope == "map" {
				// Map-scoped builtins run per official map, not per match or
				// player; their values are pinned by TestMapMetricSavesAndReadsPerMap.
				return
			}
			if f.scope != "profile" {
				if len(metricRefNames(f.expr)) > 0 {
					// A statement that reads metric() runs through the production
					// path, which rewrites the reference to the stored values.
					storeMatchChain(t, st, f.expr, matchIDs)
					storeMatchMetric(t, st, f.name, matchIDs)
					return
				}
				// The gate reads the expanded statement (the run form), as the production run does.
				runExpr, err := store.ExpandMetricMacros(f.expr)
				if err != nil {
					t.Fatalf("expand %q: %v", f.name, err)
				}
				for _, id := range matchIDs {
					rawPreviewRows(t, st, runExpr, "match:"+itoa(id))
				}
				return
			}
			var rows []store.RawMetricRow
			if strings.Contains(f.expr, ":steam_id") || len(metricRefNames(f.expr)) > 0 {
				// The per-match and per-player values it reads are stored first, through the production run.
				storeSteamChain(t, st, f.expr, matchIDs)
				// A career statement runs once per player: one row each, the eight corpus humans.
				for i := 1; i <= 8; i++ {
					rows = append(rows, rawPreviewSteamRows(t, st, f.expr, fmt.Sprintf("7656119800000000%d", i))...)
				}
			} else {
				rows = rawPreviewRows(t, st, f.expr, "")
			}
			if len(rows) != f.rows {
				t.Fatalf("rows = %d, want %d (%+v)", len(rows), f.rows, rows)
			}
			for i, r := range rows {
				want := f.wantAll
				if f.wantValues != nil {
					want = f.wantValues[i]
				}
				got := rawValue(r)
				if math.IsNaN(want) != math.IsNaN(got) || (!math.IsNaN(got) && got != want) {
					t.Errorf("row %d value = %v, want %v", i, got, want)
				}
				if f.wantDims != nil && r.Dim != f.wantDims[i] {
					t.Errorf("row %d dim = %q, want %q", i, r.Dim, f.wantDims[i])
				}
			}
		})
	}
}

// TestSyntheticCorpusCounts pins the seed row counts the property tests
// and the fixture math rely on (formulas in testdata/seed.sql header).
func TestSyntheticCorpusCounts(t *testing.T) {
	st := seededStore(t)
	for table, want := range map[string]int{
		"matches": 3, "players": 24, "player_stats": 24, "rounds": 72,
		"events": 1944, "player_round_stats": 576, "round_economy": 144,
		"kill_tags": 216, "utility_events": 216,
		"chat": 12,
		// Subject-axis seed inputs: force class rows for matches 2-3
		// only (match 1 belongs to join_test's classification rig).
		"round_side_classes": 12,
		// Join fixtures: 3 matches × 7 rows (opps = 10i for i ≤ 6,
		// Grace stored-zero; Heidi absent — seed.sql header).
		"match_trade_opps": 21,
	} {
		res, err := st.RunReadOnly("SELECT COUNT(*) FROM "+table, nil, 1, 5000)
		if err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n := int(res.Rows[0][0].(int64)); n != want {
			t.Errorf("%s rows = %d, want %d", table, n, want)
		}
	}
}

// rawPreviewSteamRows runs a career statement (one that binds :steam_id) for
// one player and returns its rows, through the same gate and result reader
// as rawPreviewRows.
func rawPreviewSteamRows(t *testing.T, st *store.Store, expr, steam string) []store.RawMetricRow {
	t.Helper()
	rs := store.RawScope{SteamID: steam}
	g, gperr, err := GateSQL(expr, rawExists(st), rawSuppliedFor(rs))
	if err != nil {
		t.Fatalf("gate %q: %v", expr, err)
	}
	if gperr != nil {
		t.Fatalf("gate %q (steam %q): %s", expr, steam, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		if b == rawBindSteam {
			args = append(args, sql.Named("steam_id", steam))
		}
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	res, err := st.QueryMetric(t.Context(), rewriteRawRefs(expr, g, cfg.RuleVersion), args)
	if err != nil {
		t.Fatalf("run %q (steam %q): %v", expr, steam, err)
	}
	rows, err := rawResultRows(res)
	if err != nil {
		t.Fatalf("result %q (steam %q): %v", expr, steam, err)
	}
	return rows
}

var metricRefRE = regexp.MustCompile(`metric\('([a-z0-9_]+)'\)`)

// metricRefNames lists the metric('name') references in an expression, in order.
func metricRefNames(expr string) []string {
	var out []string
	for _, m := range metricRefRE.FindAllStringSubmatch(expr, -1) {
		out = append(out, m[1])
	}
	return out
}

// storeMatchMetric runs one match-scope builtin for each match through the
// production raw run, so its stored per-match values exist for metric() reads.
func storeMatchMetric(t *testing.T, st *store.Store, name string, matchIDs []int64) {
	t.Helper()
	def, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	for _, id := range matchIDs {
		if err := RunRaw(t.Context(), st, def.ID, def.Version, cfg.RuleVersion, def.RunExpr, store.RawScope{MatchID: id}); err != nil {
			t.Fatalf("RunRaw(%s, match %d): %v", name, id, err)
		}
	}
}

// storeMatchChain stores, in dependency order, every match-scope metric the
// statement reads through metric(), and the metrics those read in turn, so a
// per-player statement sees fresh per-match values (the sweep's topological
// order, applied by hand).
func storeMatchChain(t *testing.T, st *store.Store, expr string, matchIDs []int64) {
	t.Helper()
	seen := map[string]bool{}
	var visit func(e string)
	visit = func(e string) {
		for _, name := range metricRefNames(e) {
			if seen[name] {
				continue
			}
			seen[name] = true
			def, err := st.GetMetricByName(name)
			if err != nil {
				t.Fatalf("GetMetricByName(%s): %v", name, err)
			}
			visit(def.RunExpr)
			storeMatchMetric(t, st, name, matchIDs)
		}
	}
	visit(expr)
}

// storeSteamChain is storeMatchChain for a career statement: a reference to a
// profile-scope metric is stored once per corpus human (its player values), a
// match-scope one per match, in dependency order.
func storeSteamChain(t *testing.T, st *store.Store, expr string, matchIDs []int64) {
	t.Helper()
	seen := map[string]bool{}
	var visit func(e string)
	visit = func(e string) {
		for _, name := range metricRefNames(e) {
			if seen[name] {
				continue
			}
			seen[name] = true
			def, err := st.GetMetricByName(name)
			if err != nil {
				t.Fatalf("GetMetricByName(%s): %v", name, err)
			}
			visit(def.RunExpr)
			if store.ScopeOfExpr(def.RunExpr) != "profile" {
				storeMatchMetric(t, st, name, matchIDs)
				continue
			}
			cfg, err := st.GetConfig()
			if err != nil {
				t.Fatalf("GetConfig: %v", err)
			}
			for i := 1; i <= 8; i++ {
				steam := fmt.Sprintf("7656119800000000%d", i)
				if err := RunRaw(t.Context(), st, def.ID, def.Version, cfg.RuleVersion, def.RunExpr, store.RawScope{SteamID: steam}); err != nil {
					t.Fatalf("RunRaw(%s, steam %s): %v", name, steam, err)
				}
			}
		}
	}
	visit(expr)
}

// corpusMatchIDs lists the corpus match ids in ascending order.
func corpusMatchIDs(t *testing.T, st *store.Store) []int64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 100, 5000)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	var out []int64
	for _, r := range res.Rows {
		out = append(out, r[0].(int64))
	}
	return out
}

// careerRows runs one per-player statement for each of the eight corpus
// humans, after the per-match values it reads are stored, and returns the
// rows the stored career read would serve (a player with no row keeps none).
func careerRows(t *testing.T, st *store.Store, expr string) []store.RawMetricRow {
	t.Helper()
	storeMatchChain(t, st, expr, corpusMatchIDs(t, st))
	var rows []store.RawMetricRow
	for i := 1; i <= 8; i++ {
		rows = append(rows, rawPreviewSteamRows(t, st, expr, fmt.Sprintf("7656119800000000%d", i))...)
	}
	return rows
}

// careerPreview is careerRows keyed by subject, for a statement with no dim.
func careerPreview(t *testing.T, st *store.Store, expr string) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, r := range careerRows(t, st, expr) {
		out[r.SubjectKey] = rawValue(r)
	}
	return out
}
