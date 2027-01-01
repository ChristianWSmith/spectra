package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// metricColumnsContract is the coordination contract with
// platform_store.go (the plugin writer's INSERT list names these columns).
// The pragma order below IS the schema.sql column order — drift breaks
// the plugin writer's explicit INSERT list.
//
// NO-HISTORY ruling (stored-metrics owner ruling, 2026-11-13): definitions
// are ONE current row — this list must gain NO shadow/last-expression
// column, no history table's worth of copies. A future "keep the old
// expression" column (or any other definition-history column) is a
// CONTRACT VIOLATION and must fail this test; computed values keep only
// their current generation (metric_values), never definitions.
var metricColumnsContract = []string{
	"id", "name", "title", "short_name", "expr", "run_expr", "format", "doc", "origin",
	"plugin_id", "touched", "version", "created_at", "held", "enabled", "direction", "career_twin",
}

// schemaSeededBuiltins is the schema.sql seed's per-row contract: every
// builtin's scope, format and short_name (design §3.0's candidates→
// seeds table, grown by the 42-row inferred set — 67 match / 20
// profile after the 2026-11-17 plan §7 M3 re-pin (+2 match:
// dmg_no_kill, kill_conversion), the owner Option A extension
// (+16 match +6 profile raw count seeds, 2026-11-17) and the
// subject-axis addendum (+3 match +1 profile — plan §8 (M8/M4 rows),
// 2026-11-17: the first non-player subjects, pinned by
// nonPlayerSubjects below) and the identity addendum (+5 match,
// format=identity — plan §8 (M1 identity row), 2026-11-17: 92
// builtins / 72 match + 20 profile) and the partition addendum
// (+5 side +5 map profile rows — plan §8 (M5/M6 rows), 2026-11-17: 102
// builtins / 72 match + 30 profile) and the weapon addendum (+2
// profile, partition='weapon' — plan §8 (M7 row) behind the M7 gate,
// 2026-11-17: 104 builtins / 72 match + 32 profile) and the grammar
// addendum (+2 match — plan §8 (M8 rows), 2026-11-17: 106 builtins /
// 74 match + 32 profile, the two deferred M8 rows over the next()
// window and diff()) and the M7 weapon-damage flip (+1 profile —
// plan §8 (M7 row), 2026-11-18: 107 builtins / 74 match + 33 profile,
// the capped_dmg ingest stamp closed the gate and the damage column
// migrated) and the view-aggregate relocation addendum (+2 match,
// ME8 exception audit, 2026-11-18: 109 builtins / 76 match +
// 33 profile — the force card's team count pairs, cited to the
// view-aggregate rule) and the team-grenade total addendum (+1 match —
// team_util_nades, the Utility summary's Total row, 2026-12-01: 339
// builtins, the profile count unchanged); short_name is
// written only where a
// header is width-constrained, so trade_rate and most inferred rows
// ship ”). The
// fixture VALUES/exprs live in internal/metrics' fixture test; this map
// is the store-side pin that every row lands with the shape the seed
// declares.
var schemaSeededBuiltins = map[string]struct{ scope, format, shortName string }{
	// match scope (48) — trade_rate + the scoreboard/Combat conversions
	// (w13d added kda, the scoreboard's KDA conversion; plan §7 M3
	// added dmg_no_kill + kill_conversion).
	"match_trade_rate":           {"match", "percent", "Trade success %"},
	"match_trade_attempt_rate":   {"match", "percent", "Trade attempt %"},
	"match_trade_attempts":       {"match", "int", ""},
	"match_traded_deaths":        {"match", "int", "Traded deaths"},
	"match_opening_attempts":     {"match", "int", ""},
	"match_opening_attempt_pct":  {"match", "percent", "Attempt %"},
	"match_opening_success_rate": {"match", "percent", "Success %"},
	"match_opening_death_rate":   {"match", "percent", "Death %"},
	"match_adr":                  {"match", "float1", "ADR"},
	"match_entry_rate":           {"match", "percent", "Entry%"},
	"match_hs_pct":               {"match", "percent", "HS %"},
	"match_kast":                 {"match", "percent", "KAST %"},
	"match_kd":                   {"match", "float2", "K/D"},
	"match_trade_rate_deaths":    {"match", "percent", "Traded death %"},
	"match_kda":                  {"match", "float2", "KDA"},
	// profile scope (14) — the career set, inert until W3 switches the
	// profile surface to it.
	"career_adr":                 {"profile", "float1", "ADR"},
	"career_adr_sigma":           {"profile", "float1", "ADR σ"},
	"career_adr_spread_share":    {"profile", "percent", "ADR spread"},
	"career_avg_enemies_flashed": {"profile", "float1", "Flash"},
	"career_avg_util_damage":     {"profile", "float1", "Util"},
	"career_clutch_win_rate":     {"profile", "percent", "CW%"},
	"career_hs_pct":              {"profile", "percent", "HS%"},
	"career_kast":                {"profile", "percent", "KAST%"},
	"career_kd":                  {"profile", "float2", "K/D"},
	"career_trade_rate":          {"profile", "percent", "Trade%"},
	// 4.7 utility career rows (2026-11-29): the P7 Utility panel's career set.
	"career_flash_success_rate":             {"profile", "percent", ""},
	"career_enemies_blinded_per_flash":      {"profile", "float2", ""},
	"career_trade_attempt_rate":             {"profile", "percent", ""},
	"career_trade_rate_deaths":              {"profile", "percent", ""},
	"career_team_flash_rate":                {"profile", "float2", ""},
	"career_enemy_blind_time_per_flash":     {"profile", "float2", ""},
	"career_avg_flash_assists":              {"profile", "float1", ""},
	"career_he_damage_per_he":               {"profile", "float1", ""},
	"career_utility_damage_per_round":       {"profile", "float1", ""},
	"career_unused_utility_per_round":       {"profile", "currency", ""},
	"career_unused_utility_value_per_death": {"profile", "currency", ""},
	// inferred set — match scope (27): the stored per-match stats; only
	// the nine width-constrained scoreboard columns ship a short_name.
	"match_assists":          {"match", "int", "A"},
	"match_flash_assists":    {"match", "int", ""},
	"match_enemies_flashed":  {"match", "int", ""},
	"match_entry_kills":      {"match", "int", "Open K"},
	"match_entry_deaths":     {"match", "int", "Open D"},
	"match_entry_plus_minus": {"match", "int", "Open +/-"},
	"match_best_streak":      {"match", "int", "Streak"},
	"match_two_k":            {"match", "int", "2K"},
	"match_three_k":          {"match", "int", "3K"},
	"match_four_k":           {"match", "int", "4K"},
	"match_five_k":           {"match", "int", "5K"},
	"match_trade_kills":      {"match", "int", "Trade kills"},
	"match_clutches":         {"match", "int", ""},
	// 4.5 clutches by size and team clutch win rate (2026-11-28): match inputs, team rate, profile by size.
	"match_clutch_situations_by_size":  {"match", "int", ""},
	"match_clutch_wins_by_size":        {"match", "int", ""},
	"team_clutch_win_rate":             {"match", "percent", ""},
	"career_clutch_situations_by_size": {"profile", "int", ""},
	"match_opening_deaths":             {"match", "int", ""},
	"match_traded_opening_deaths":      {"match", "int", ""},
	"career_opening_attempt_pct":       {"profile", "percent", ""},
	"career_opening_death_rate":        {"profile", "percent", ""},
	"career_traded_opening_death_rate": {"profile", "percent", ""},
	"career_clutch_win_rate_by_size":   {"profile", "percent", ""},
	// 4.5 career clutch averages (2026-12-01): the match clutch size and equip totals are the
	// numerators; the career averages are pooled over every clutch (sum / clutches).
	"match_util_nades":    {"match", "int", ""},
	"match_util_dmg":      {"match", "int", "Util"},
	"match_util_flash_ms": {"match", "int", ""},
	// inferred set — profile scope (1).
	"career_clutches": {"profile", "int", ""},
	// inferred set — T2 (10): counts over the stored round/side labels.
	// addendum — the victim-side duel count (1, match) and the
	// opening-duel trio (3, profile).
	"career_opening_rate": {"profile", "percent", ""},
	"career_openings":     {"profile", "int", ""},
	// (the M3 combat-damage conversions, match_dmg_no_kill and
	// match_kill_conversion, retired 2026-12-14 — unsurfaced, like the
	// duplicate utility seeds retired the same day; friendly fire never
	// became a seed — owner ruling 2026-11-17, its fold pinned by
	// playercard.test.js)
	// addendum — the Option A count addendum (22: 16 match raw-count
	// rows + 6 profile) — owner Option A extension, 2026-11-17 (at that
	// re-pin: 83 builtins / 64 match + 19 profile). The
	// opening_kills/opening_deaths twins were retired with their
	// columns on 2026-11-18 (they duplicated entry_kills/entry_deaths —
	// one first-blood branch in extract); wins stays plan-owned (Phase 3's
	// `won` stamp); score stays unseeded (game-internal composite).
	"match_kills":               {"match", "int", "K"},
	"match_deaths":              {"match", "int", "D"},
	"match_mvps":                {"match", "int", "MVPs"},
	"match_total_damage":        {"match", "int", "DMG"},
	"match_headshots":           {"match", "int", ""},
	"match_damage_taken":        {"match", "int", ""},
	"match_rounds_played":       {"match", "int", ""},
	"match_flashed_times":       {"match", "int", ""},
	"match_bomb_plants":         {"match", "int", ""},
	"match_bomb_defuses":        {"match", "int", ""},
	"match_money_spent_total":   {"match", "int", ""},
	"career_matches":            {"profile", "int", ""},
	"team_buy_class_win_rate":   {"match", "percent", ""},
	"team_buy_class_rounds":     {"match", "int", ""},
	"team_buy_class_avg_equip":  {"match", "currency", ""},
	"team_role_win_rate":        {"match", "percent", ""},
	"team_role_rounds":          {"match", "int", ""},
	"team_role_wins":            {"match", "int", ""},
	"match_round_side_deaths":   {"match", "int", ""},
	"match_counter_strafe_rate": {"match", "percent", "Counter-strafe %"},
	// stage 1 of the Match Summary (2026-11-28): team comparison + plus-minus rows.
	"team_clutch_wins":       {"match", "int", "Clutches won"},
	"team_clutch_situations": {"match", "int", "Clutch situations"},
	"match_plus_minus":       {"match", "int", "+/-"},
	"match_kpr":              {"match", "float2", ""},
	"match_dpr":              {"match", "float2", ""},
	"match_apr":              {"match", "float2", ""},
	// stage 2 of the Match Summary: the utility-total team rows, match_team_kills
	// and the favourable-signed player z-scores (match_dpr_fz is the DPR
	// sign-flipped one). The stage's other team rows retired 2026-12-14 with
	// the deadscan display-root follow-up (no shipped surface read them).
	"team_round_util_damage":   {"match", "int", ""},
	"team_round_util_blind_ms": {"match", "int", ""},
	"team_round_smokes_thrown": {"match", "int", ""},
	"match_team_kills":         {"match", "int", ""},
	"match_kpr_z":              {"match", "float2", ""},
	"match_dpr_fz":             {"match", "float2", ""},
	"match_apr_z":              {"match", "float2", ""},
	"match_adr_z":              {"match", "float2", ""},
	"match_kast_z":             {"match", "float2", ""},
	"match_opening_success_z":  {"match", "float2", ""},
	"match_trade_rate_z":       {"match", "float2", ""},
	"match_clutch_wins_z":      {"match", "float2", ""},
	"career_win_pct":           {"profile", "percent", ""},
	// addendum — the M1 identity rows (5, match, format=identity) —
	// plan §8 (M1 identity row), 2026-11-17 (92 builtins / 72 match +
	// 20 profile): argmax over the M1 stat, subject pinned by
	// nonPlayerSubjects below.
	// addendum — the partition rows (10 + 2, profile, partition written
	// explicitly) — plan §8 (M5/M6 rows) and §8 (M7 row) behind the M7
	// gate, 2026-11-17 (104 builtins / 72 match + 32 profile): the
	// Sides, Maps and (kills/headshots) Weapons tables' stored twins,
	// every one player-subject with a side/map/weapon partition.
	"career_side_rounds":  {"profile", "int", ""},
	"career_side_win_pct": {"profile", "percent", ""},
	"career_side_adr":     {"profile", "float1", ""},
	"career_side_kast":    {"profile", "percent", ""},
	"career_side_kd":      {"profile", "float2", ""},
	"career_map_matches":  {"profile", "int", ""},
	"career_map_win_pct":  {"profile", "percent", ""},
	"career_map_adr":      {"profile", "float1", ""},
	"career_map_kd":       {"profile", "float2", ""},
	// map scope (1): the map-scoped count of ready matches per official map (:map_name).
	"map_matches": {"map", "int", ""},
	// map scope (8), 2026-12-09: the map statistics, each bound to :map_name only.
	"map_rounds":            {"map", "int", ""},
	"map_round_win_pct":     {"map", "percent", ""},
	"map_role_win_pct":      {"map", "percent", ""},
	"map_buy_class_win_pct": {"map", "percent", ""},
	"map_round_end_reasons": {"map", "percent", ""},
	"map_bomb_plant_sites":  {"map", "percent", ""},
	"map_bomb_defuse_pct":   {"map", "percent", ""},
	"map_avg_round_seconds": {"map", "float1", ""},
	"map_xvy_win_pct":       {"map", "percent", ""},
	// 4.1 per-round rates (2026-11-28): career, map and side variants of KPR, DPR and APR,
	// profile scope; the two match-scope assist helpers (map and side) feed the map and side APR.
	"match_map_assists":                  {"match", "int", ""},
	"match_side_assists":                 {"match", "int", ""},
	"career_kpr":                         {"profile", "float2", "KPR"},
	"career_dpr":                         {"profile", "float2", "DPR"},
	"career_trade_involvement_per_round": {"profile", "float2", ""},
	"career_trade_kill_share":            {"profile", "percent", ""},
	"career_utility_enabled_kill_share":  {"profile", "percent", ""},
	"career_map_kpr":                     {"profile", "float2", ""},
	"career_map_dpr":                     {"profile", "float2", ""},
	"career_map_apr":                     {"profile", "float2", ""},
	"career_side_kpr":                    {"profile", "float2", ""},
	"career_side_dpr":                    {"profile", "float2", ""},
	"career_side_apr":                    {"profile", "float2", ""},
	// 4.6 buy-class win rates (2026-11-28): per buy class, and the eco and force rate; profile scope.
	"career_buy_class_win_rate": {"profile", "percent", ""},
	"career_buy_class_rounds":   {"profile", "int", ""},
	"career_role_win_rate":      {"profile", "percent", ""},
	"career_role_rounds":        {"profile", "int", ""},
	// addendum — the M7 weapon rows (3, profile, partition='weapon') —
	// plan §8 (M7 row), 2026-11-17: the two columns the golden gate
	// proved exactly equal to the fold; the damage column escalated,
	// then FLIPPED 2026-11-18 — the capped_dmg ingest stamp closed the
	// gate (107 builtins / 74 match + 33 profile), so all three ship.
	"career_weapon_kills":        {"profile", "int", ""},
	"career_weapon_damage":       {"profile", "int", ""},
	"career_weapon_headshots":    {"profile", "int", ""},
	"career_weapon_hit_location": {"profile", "percent", ""},
	// 5.17 records (2026-11-28): four profile record rows (match_kd_gated retired 2026-11-30; the Highest K/D record reads match_kd).
	"career_record_most_kills":         {"profile", "int", ""},
	"career_record_highest_kd":         {"profile", "float2", ""},
	"career_record_most_clutch_wins":   {"profile", "int", ""},
	"career_record_longest_win_streak": {"profile", "int", ""},
	"career_record_opening_success":    {"profile", "percent", ""},
	// P13 match companions, restored (owner ruling, bug-profile-records-matches): value = the match id.
	"career_record_most_kills_match":         {"profile", "int", ""},
	"career_record_highest_kd_match":         {"profile", "int", ""},
	"career_record_most_clutch_wins_match":   {"profile", "int", ""},
	"career_record_longest_win_streak_match": {"profile", "int", ""},
	"career_record_opening_success_match":    {"profile", "int", ""},
	// 2026-11-29 (P13): the match companion of each record (value = the match id), profile scope.
	"career_profile_window_mean_20": {"profile", "float2", ""},
	// Lazy metrics phase 4 step 2: the profile window as a live-scope metric (scope profile, binds :steam_id).
	// Lazy metrics phase 4 steps 3-4: the profile window match set and the baseline set as live-scope metrics (scope profile, binds :steam_id, :window, :map, :side; the baseline also :baseline).
	"profile_window_matches": {"profile", "int", ""},
	// Lazy metrics phase 4 steps 5-6: the profile baseline delta cells as live-scope metrics (scope profile, binds :steam_id, :window, :map, :side, :baseline).
	// Lazy metrics phase 4 steps 7-8: the P3 style and P7 utility baseline delta cells as live-scope metrics (scope profile, binds :steam_id, :window, :map, :side, :baseline).
	// 4.15 round-events grid (2026-11-28), match scope: one row per player-round plus the max row.
	"match_round_events_grid": {"match", "int", ""},
	"match_round_score":       {"match", "int", ""},
	// profile (DESIGN 4.8 counter-strafing; reads the weapons table, NULL until the CS2 data is read)
	"career_counter_strafe_rate": {"profile", "percent", ""},
	// 4.11 teammate and 4.12 matchup seeds (2026-11-28), profile scope.
	"career_teammate_win_with":    {"profile", "percent", ""},
	"career_teammate_win_without": {"profile", "percent", ""},
	"career_teammate_matches":     {"profile", "int", ""},
	"career_matchup_kd":           {"profile", "float2", ""},
	"career_matchup_matches":      {"profile", "int", ""},
	"career_opponent_win_with":    {"profile", "percent", ""},
	"career_opponent_win_without": {"profile", "percent", ""},
	// 2026-12 Others: the match-based partner win rates (matches won with/without the partner), profile scope.
	"career_teammate_match_win_with":    {"profile", "percent", ""},
	"career_teammate_match_win_without": {"profile", "percent", ""},
	"career_opponent_match_win_with":    {"profile", "percent", ""},
	"career_opponent_match_win_without": {"profile", "percent", ""},
	// 4.7 utility (2026-11-28): the flash rows, HE per HE and utility damage per round (match scope).
	"match_flashes_thrown":             {"match", "int", ""},
	"match_smokes_thrown":              {"match", "int", ""},
	"match_he_thrown":                  {"match", "int", ""},
	"match_molotovs_thrown":            {"match", "int", ""},
	"match_decoys_thrown":              {"match", "int", ""},
	"match_flash_success_rate":         {"match", "percent", ""},
	"match_enemies_blinded_per_flash":  {"match", "float2", ""},
	"match_enemy_blind_time_per_flash": {"match", "float2", ""},
	"match_blind_kills":                {"match", "int", ""},
	"team_flashes":                     {"match", "int", ""},
	"team_flash_time":                  {"match", "int", ""},
	"match_he_damage_per_he":           {"match", "float1", ""},
	// 4.7 utility career inputs (2026-11-29): the per-match numerators the profile utility career rows pool.
	"match_flash_successes":         {"match", "int", ""},
	"match_enemies_blinded":         {"match", "int", ""},
	"match_enemy_blind_ms":          {"match", "int", ""},
	"match_he_damage":               {"match", "int", ""},
	"match_unused_smoke_total":      {"match", "currency", ""},
	"match_unused_he_total":         {"match", "currency", ""},
	"match_unused_molotov_total":    {"match", "currency", ""},
	"match_unused_incendiary_total": {"match", "currency", ""},
	"match_unused_decoy_total":      {"match", "currency", ""},
	"match_unused_utility_total":    {"match", "currency", ""},
	// addendum — the grammar rows (2, match) — plan §8 (M8 rows),
	// 2026-11-17 (106 builtins / 74 match + 32 profile at that point;
	// the 2026-11-18 M7 weapon-damage flip re-pins 107 / 74 + 33):
	// the two M8
	// rows Phase 4 deferred as inexpressible, over the next() round
	// window and the diff() row difference.
	// addendum — the raw-SQL fold seeds (33, match scope, subject=player
	// or match). Each row is pinned here like the
	// sugar seeds; the statements run through the raw dispatch (raw_seed_test.go).
	"match_raw_rounds_played":    {"match", "int", ""},
	"match_kills_by_weapon":      {"match", "int", ""},
	"raw_round_kills":            {"match", "int", ""},
	"raw_round_assists":          {"match", "int", ""},
	"raw_round_deaths":           {"match", "int", ""},
	"match_round_player_kills":   {"match", "int", ""},
	"match_round_player_assists": {"match", "int", ""},
	"match_round_player_deaths":  {"match", "int", ""},
	"raw_round_survived":         {"match", "int", ""},
	"raw_round_dmg":              {"match", "int", ""},
	"raw_round_util_dmg":         {"match", "int", ""},
	"raw_round_xvy":              {"match", "int", ""},
	"raw_round_econ_series":      {"match", "currency", ""},
	// addendum — round-grain scoreline and kill total (2026-11-28): the Match round
	// detail reads both by round; side subject for the score, match-wide for the kills.
	"raw_round_score_through": {"match", "int", ""},
	"raw_round_kills_total":   {"match", "int", ""},
	"round_counted_kills":     {"match", "int", ""},
	// addendum — round-grain deaths per player:
	// the Economy view reads it through the round read, keyed by the side.
	// per-match inputs of the per-player profile metrics (ruling 48): one
	// row per player per match, the splits carry the map/side/weapon dim.
	"match_won":                         {"match", "int", ""},
	"match_trade_opps":                  {"match", "int", "Opportunities"},
	"match_trade_mate_deaths":           {"match", "int", ""},
	"match_clutch_wins":                 {"match", "int", ""},
	"match_clutch_win_rate":             {"match", "percent", ""},
	"match_kast_flags":                  {"match", "int", ""},
	"match_rounds":                      {"match", "int", ""},
	"match_map_won":                     {"match", "int", ""},
	"match_map_rounds":                  {"match", "int", ""},
	"match_map_damage":                  {"match", "int", ""},
	"match_map_kills":                   {"match", "int", ""},
	"match_map_deaths":                  {"match", "int", ""},
	"match_side_rounds":                 {"match", "int", ""},
	"match_side_won":                    {"match", "int", ""},
	"match_side_kast":                   {"match", "int", ""},
	"match_side_kills":                  {"match", "int", ""},
	"match_side_deaths":                 {"match", "int", ""},
	"match_side_plus_minus":             {"match", "int", ""},
	"match_trade_involvement_per_round": {"match", "float2", "Trade involvement per round"},
	"match_side_dmg":                    {"match", "int", ""},
	"match_side_adr":                    {"match", "float1", ""},
	"match_side_kast_pct":               {"match", "percent", "KAST %"},
	"match_side_kd":                     {"match", "float2", "K/D"},
	"match_side_kda":                    {"match", "float2", "KDA"},
	"match_side_util_dmg":               {"match", "int", ""},
	"match_side_headshots":              {"match", "int", ""},
	"match_side_hs_pct":                 {"match", "percent", "HS %"},
	"match_side_two_k":                  {"match", "int", ""},
	"match_side_three_k":                {"match", "int", ""},
	"match_side_four_k":                 {"match", "int", ""},
	"match_side_five_k":                 {"match", "int", ""},
	"match_side_entry_kills":            {"match", "int", ""},
	"match_side_entry_deaths":           {"match", "int", ""},
	"match_side_entry_plus_minus":       {"match", "int", ""},
	"match_side_entry_rate":             {"match", "percent", "Entry%"},
	"match_side_trade_kills":            {"match", "int", ""},
	"match_side_best_streak":            {"match", "int", ""},
	"match_weapon_total_kills":          {"match", "int", ""},
	"match_weapon_total_headshots":      {"match", "int", ""},
	"match_weapon_total_damage":         {"match", "int", ""},
	"match_weapon_total_shots":          {"match", "int", ""},
	"match_weapon_total_hits":           {"match", "int", ""},
	"match_weapon_total_hs_pct":         {"match", "percent", "HS %"},
	"match_weapon_total_accuracy":       {"match", "percent", "Accuracy %"},
	"match_overview_score":              {"match", "float2", ""},
	"match_overview_fav":                {"match", "float2", ""},
	"match_weapon_kills":                {"match", "int", "Kills"},
	"match_weapon_headshots":            {"match", "int", "Headshots"},
	"match_weapon_damage":               {"match", "int", "Damage"},
	"match_weapon_shots":                {"match", "int", "Shots"},
	"match_weapon_hits":                 {"match", "int", "Hits"},
	"match_weapon_accuracy":             {"match", "percent", "Accuracy %"},
	"match_weapon_head_accuracy":        {"match", "percent", "Head accuracy %"},
	"match_weapon_hs_pct":               {"match", "percent", "HS %"},
	"career_weapon_shots":               {"profile", "int", ""},
	"career_weapon_hits":                {"profile", "int", ""},
	"career_weapon_accuracy":            {"profile", "percent", ""},
	"career_weapon_hs_pct":              {"profile", "percent", ""},
	"match_weapon_dpr":                  {"match", "float1", "Damage per round"},
	"match_kill_matrix":                 {"match", "int", ""},
	"match_killed_by_matrix":            {"match", "int", ""},
	// profile scope, DESIGN.md 4.8 aim rows (2026-11-28): all time, addressed per player.
	"career_aim_accuracy":              {"profile", "percent", ""},
	"career_aim_crosshair_median_deg":  {"profile", "float1", ""},
	"career_aim_crosshair_spread_deg":  {"profile", "float1", ""},
	"career_aim_head_accuracy":         {"profile", "percent", ""},
	"career_aim_spray_accuracy":        {"profile", "percent", ""},
	"career_aim_spotted_accuracy":      {"profile", "percent", ""},
	"career_aim_spotted_head_accuracy": {"profile", "percent", ""},
	// match scope, DESIGN.md 6.13 M11 aim rows (2026-11-29): one row per player of the match.
	"match_aim_accuracy":              {"match", "percent", "ACC. %"},
	"match_aim_crosshair_median_deg":  {"match", "float1", "Crosshair median"},
	"match_aim_engagements":           {"match", "int", "Engagements"},
	"match_aim_head_accuracy":         {"match", "percent", "Head accuracy %"},
	"match_aim_spray_accuracy":        {"match", "percent", "Spray accuracy %"},
	"match_aim_spotted_accuracy":      {"match", "percent", "SP. ACC. %"},
	"match_aim_spotted_head_accuracy": {"match", "percent", "Spotted head accuracy %"},
	"match_aim_ttd_ms":                {"match", "int", "TTD (ms)"},
	"match_aim_ttd_ms_by_weapon":      {"match", "int", "TTD (ms)"},
	"match_aim_ttk_ms_by_weapon":      {"match", "int", "TTK (ms)"},
	"match_aim_ttfs_ms":               {"match", "int", "TTFS (ms)"},
	"match_aim_ttk_ms":                {"match", "int", "TTK (ms)"},
	"career_aim_ttd_ms":               {"profile", "int", ""},
	"career_aim_ttfs_ms":              {"profile", "int", ""},
	"career_aim_ttk_ms":               {"profile", "int", ""},
	"career_aim_ttd_ms_by_weapon":     {"profile", "int", ""},
	"career_aim_ttk_ms_by_weapon":     {"profile", "int", ""},
	// duels and opening split (DESIGN.md 6.8 and 5.8, 2026-11-29).
	"match_pair_share":                {"match", "percent", ""},
	"match_opening_traded_death_rate": {"match", "percent", "Traded death %"},
	"match_opening_attempts_by_side":  {"match", "int", ""},
	"match_opening_deaths_by_side":    {"match", "int", ""},

	// zone statistics (15 kinds x match, career, map scope) — the heatmap kinds as zone metrics
	"career_zone_damage":         {"profile", "int", ""},
	"career_zone_deaths":         {"profile", "int", ""},
	"career_zone_decoy_det":      {"profile", "int", ""},
	"career_zone_decoy_thrown":   {"profile", "int", ""},
	"career_zone_flash_det":      {"profile", "int", ""},
	"career_zone_flash_thrown":   {"profile", "int", ""},
	"career_zone_he_det":         {"profile", "int", ""},
	"career_zone_he_thrown":      {"profile", "int", ""},
	"career_zone_kd":             {"profile", "float2", ""},
	"career_zone_kills":          {"profile", "int", ""},
	"career_zone_molotov_det":    {"profile", "int", ""},
	"career_zone_molotov_thrown": {"profile", "int", ""},
	"career_zone_presence":       {"profile", "int", ""},
	"career_zone_smoke_det":      {"profile", "int", ""},
	"career_zone_smoke_thrown":   {"profile", "int", ""},
	"match_zone_damage":          {"match", "int", ""},
	"match_zone_deaths":          {"match", "int", ""},
	"match_zone_decoy_det":       {"match", "int", ""},
	"match_zone_decoy_thrown":    {"match", "int", ""},
	"match_zone_flash_det":       {"match", "int", ""},
	"match_zone_flash_thrown":    {"match", "int", ""},
	"match_zone_he_det":          {"match", "int", ""},
	"match_zone_he_thrown":       {"match", "int", ""},
	"match_zone_kd":              {"match", "float2", ""},
	"match_zone_kills":           {"match", "int", ""},
	"match_zone_molotov_det":     {"match", "int", ""},
	"match_zone_molotov_thrown":  {"match", "int", ""},
	"match_zone_presence":        {"match", "int", ""},
	"match_zone_smoke_det":       {"match", "int", ""},
	"match_zone_smoke_thrown":    {"match", "int", ""},
	// the all-players zone statistics (15 kinds x match and map scope) —
	// the same heat kinds folded across players, humans only (profile
	// never needed one: career_zone_* is already single-subject)
	"map_zone_all_damage":           {"map", "int", ""},
	"map_zone_all_deaths":           {"map", "int", ""},
	"map_zone_all_decoy_det":        {"map", "int", ""},
	"map_zone_all_decoy_thrown":     {"map", "int", ""},
	"map_zone_all_flash_det":        {"map", "int", ""},
	"map_zone_all_flash_thrown":     {"map", "int", ""},
	"map_zone_all_he_det":           {"map", "int", ""},
	"map_zone_all_he_thrown":        {"map", "int", ""},
	"map_zone_all_kd":               {"map", "float2", ""},
	"map_zone_all_kills":            {"map", "int", ""},
	"map_zone_all_molotov_det":      {"map", "int", ""},
	"map_zone_all_molotov_thrown":   {"map", "int", ""},
	"map_zone_all_presence":         {"map", "int", ""},
	"map_zone_all_smoke_det":        {"map", "int", ""},
	"map_zone_all_smoke_thrown":     {"map", "int", ""},
	"match_zone_all_damage":         {"match", "int", ""},
	"match_zone_all_deaths":         {"match", "int", ""},
	"match_zone_all_decoy_det":      {"match", "int", ""},
	"match_zone_all_decoy_thrown":   {"match", "int", ""},
	"match_zone_all_flash_det":      {"match", "int", ""},
	"match_zone_all_flash_thrown":   {"match", "int", ""},
	"match_zone_all_he_det":         {"match", "int", ""},
	"match_zone_all_he_thrown":      {"match", "int", ""},
	"match_zone_all_kd":             {"match", "float2", ""},
	"match_zone_all_kills":          {"match", "int", ""},
	"match_zone_all_molotov_det":    {"match", "int", ""},
	"match_zone_all_molotov_thrown": {"match", "int", ""},
	"match_zone_all_presence":       {"match", "int", ""},
	"match_zone_all_smoke_det":      {"match", "int", ""},
	"match_zone_all_smoke_thrown":   {"match", "int", ""},
	// the communication family: the Match, Profile and Map Communication tabs and the sums behind them
	"match_comm_rounds":               {"match", "int", ""},
	"match_comm_rounds_ct":            {"match", "int", ""},
	"match_comm_rounds_t":             {"match", "int", ""},
	"match_comm_talk_seconds":         {"match", "float1", "TALK"},
	"match_comm_talk_ct_seconds":      {"match", "float1", ""},
	"match_comm_talk_t_seconds":       {"match", "float1", ""},
	"match_comm_team_talk_seconds":    {"match", "float1", ""},
	"match_comm_callouts":             {"match", "int", "CALLS"},
	"match_comm_callouts_over":        {"match", "int", ""},
	"match_comm_talk_per_round":       {"match", "float2", "TALK/RD"},
	"match_comm_talk_per_round_ct":    {"match", "float2", "CT TALK/RD"},
	"match_comm_talk_per_round_t":     {"match", "float2", "T TALK/RD"},
	"match_comm_share_of_team_talk":   {"match", "percent", "SHARE"},
	"match_comm_callouts_per_round":   {"match", "float2", "CALLS/RD"},
	"match_comm_callout_seconds":      {"match", "float1", "CALL LEN"},
	"match_comm_talk_over_teammates":  {"match", "percent", "OVER %"},
	"career_comm_talk_per_round":      {"profile", "float2", "TALK/RD"},
	"career_comm_talk_per_round_ct":   {"profile", "float2", ""},
	"career_comm_talk_per_round_t":    {"profile", "float2", ""},
	"career_comm_share_of_team_talk":  {"profile", "percent", "SHARE"},
	"career_comm_callouts_per_round":  {"profile", "float2", "CALLS/RD"},
	"career_comm_callout_seconds":     {"profile", "float1", "CALL LEN"},
	"career_comm_talk_over_teammates": {"profile", "percent", "OVER %"},
	"career_comm_readable_matches":    {"profile", "int", ""},
	"map_comm_talk_per_round":         {"map", "float2", "TALK/RD"},
	"map_comm_talk_per_round_ct":      {"map", "float2", ""},
	"map_comm_talk_per_round_t":       {"map", "float2", ""},
	"map_comm_callouts_per_round":     {"map", "float2", "CALLS/RD"},
	"map_comm_callout_seconds":        {"map", "float1", "CALL LEN"},
	"map_comm_talk_over_teammates":    {"map", "percent", "OVER %"},
	"map_comm_readable_matches":       {"map", "int", ""},
	"match_comm_zone_talk_seconds":    {"match", "float1", ""},
	"match_comm_zone_callouts":        {"match", "int", ""},
	"match_comm_event_talk_seconds":   {"match", "float1", ""},
	"career_comm_zone_talk_seconds":   {"profile", "float1", ""},
	"career_comm_zone_callouts":       {"profile", "int", ""},
	"career_comm_event_talk_seconds":  {"profile", "float1", ""},
	"map_comm_zone_talk_seconds":      {"map", "float1", ""},
	"map_comm_zone_callouts":          {"map", "int", ""},
	"map_comm_event_talk_seconds":     {"map", "float1", ""},
	// the freeze-time and after-death talk (a block of its own, so gofmt aligns it alone)
	"match_comm_freeze_talk_seconds":         {"match", "float1", "FRZ TALK"},
	"match_comm_after_death_talk_seconds":    {"match", "float1", "DEAD TALK"},
	"career_comm_freeze_talk_per_round":      {"profile", "float2", "FRZ TALK/RD"},
	"career_comm_after_death_talk_per_round": {"profile", "float2", "DEAD TALK/RD"},
	"map_comm_freeze_talk_per_round":         {"map", "float2", "FRZ TALK/RD"},
	"map_comm_after_death_talk_per_round":    {"map", "float2", "DEAD TALK/RD"},
}

// TestMetricsSchemaFreshOpen: a fresh Open creates the M5 tables and
// seeds the ninety-two builtin metrics (the Option A extension, the
// subject-axis addendum and the identity addendum on top of the
// sixty-one re-pin — plan §8, 2026-11-17); a second Open re-applies the
// baseline as a no-op — the seed INSERT is idempotent, so no builtin
// rows are duplicated (and the 76 rows added after the original seed —
// the 42-row inferred set, w13d's kda, the M3 combat-damage pair, the
// owner Option A count addendum's 22, the subject-axis addendum's 4
// and the identity addendum's 5, 2026-11-17 — are exactly the ones an
// older seed reaches through the same OR IGNORE) —
// and the metrics column contract plus the
// builtin set still hold.
func TestMetricsSchemaFreshOpen(t *testing.T) {
	s, path := openFileStore(t)
	for _, table := range []string{"metrics", "metric_values", "metric_deps", "query_history", "saved_queries"} {
		var name string
		if err := s.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Fatalf("table %s missing on fresh Open: %v", table, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() {
		_ = s2.Close()
	})

	for _, table := range []string{"metrics", "metric_values", "metric_deps", "query_history", "saved_queries"} {
		var name string
		if err := s2.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Fatalf("table %s missing after reopen: %v", table, err)
		}
	}

	// Column contract (platform_store.go coordination).
	rows, err := s2.db.Query(`SELECT name FROM pragma_table_info('metrics')`)
	if err != nil {
		t.Fatalf("pragma_table_info: %v", err)
	}
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, n)
	}
	rows.Close()
	if len(got) != len(metricColumnsContract) {
		t.Fatalf("metrics columns = %v, want %v", got, metricColumnsContract)
	}
	for i, n := range got {
		if n != metricColumnsContract[i] {
			t.Errorf("metrics column %d = %q, want %q", i, n, metricColumnsContract[i])
		}
	}

	// The one-hundred-nine builtins, name + doc present — still exactly
	// one hundred nine AFTER the reopen, so the baseline's seed did not
	// duplicate rows (values validated by internal/metrics fixture
	// tests). Scope split
	// (76 match / 33 profile after the 2026-11-18 view-aggregate
	// relocation re-pin — ME8 exception audit; the M7 weapon-damage
	// flip had re-pinned 74 / 33, the grammar addendum
	// 74 / 32, the weapon addendum
	// 72 / 32, the partition addendum
	// re-pinned 72 / 30, the identity addendum
	// re-pinned 72 / 20, the subject-axis 67 / 20, Option A 64 / 19,
	// M3 48 / 13)
	// and short_name/format are PER-SEED asserts
	// (the old blanket "all match / all short_name empty" held only when
	// there was one row — design §3.4's pin table).
	list, err := s2.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	if len(list) != len(schemaSeededBuiltins) {
		t.Fatalf("builtin count after reopen = %d, want %d (no duplicate seed rows)",
			len(list), len(schemaSeededBuiltins))
	}
	want := map[string]bool{}
	for name := range schemaSeededBuiltins {
		want[name] = true
	}
	for _, m := range list {
		if m.Origin != "builtin" {
			t.Errorf("metric %q origin = %q, want builtin", m.Name, m.Origin)
		}
		seeded, ok := schemaSeededBuiltins[m.Name]
		if !ok {
			t.Errorf("unexpected builtin %q", m.Name)
			continue
		}
		if !want[m.Name] {
			t.Errorf("unexpected builtin %q", m.Name)
		}
		if m.Doc == "" {
			t.Errorf("builtin %q has empty doc", m.Name)
		}
		if m.ShortName != seeded.shortName {
			t.Errorf("builtin %q short_name = %q, want %q",
				m.Name, m.ShortName, seeded.shortName)
		}
		if m.Scope != seeded.scope {
			t.Errorf("builtin %q scope = %q, want %q (the seed writes the per-row scope — 73 match / 31 profile)",
				m.Name, m.Scope, seeded.scope)
		}
		if m.Format != seeded.format {
			t.Errorf("builtin %q format = %q, want %q", m.Name, m.Format, seeded.format)
		}
		if m.Version != 1 {
			t.Errorf("builtin %q version = %d, want 1 (the seed omits the column — DEFAULT 1)", m.Name, m.Version)
		}
		// Builtins run as raw SQL: the run form is one SELECT (the stored expr keeps its macros).
		if !strings.HasPrefix(m.RunExpr, "SELECT ") && !strings.HasPrefix(m.RunExpr, "WITH ") {
			t.Errorf("builtin %q run form %q is not a raw SELECT or WITH", m.Name, m.RunExpr)
		}
	}
}

// TestMetricDirectionRoundTrip pins direction as a SAVED catalog field, not a
// schema-only stamp: a create stores the side the caller chose (an empty one
// lands as neutral), an edit writes the new side, and an edit that carries NO
// direction keeps the stored one — a payload that never sent the field can
// never wipe a stored "lower" to the empty string. The built-in side of the
// rule (a builtin edit keeps the direction it ships with) is pinned at the
// service, TestSaveMetricDirection.
func TestMetricDirectionRoundTrip(t *testing.T) {
	s := openMem(t)
	const expr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"

	created, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "dir_lower", Title: "Dir lower", Expr: expr, Origin: "user", Direction: "lower",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(create): %v", err)
	}
	if created.Direction != "lower" {
		t.Fatalf("created direction = %q, want lower (the caller's catalog word round-trips)", created.Direction)
	}

	// No direction in the payload: the stored side stands.
	kept, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: created.ID, Name: "dir_lower", Title: "Renamed", Expr: expr, Origin: "user",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(update): %v", err)
	}
	if kept.Direction != "lower" || kept.Title != "Renamed" {
		t.Fatalf("kept = %+v, want the stored lower direction beside the new title", kept)
	}

	// A direction the payload DOES carry is written.
	moved, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: created.ID, Name: "dir_lower", Title: "Renamed", Expr: expr, Origin: "user", Direction: "higher",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(direction change): %v", err)
	}
	if moved.Direction != "higher" {
		t.Fatalf("moved direction = %q, want higher", moved.Direction)
	}

	// A create with no direction lands on the column's neutral default word.
	fresh, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "dir_neutral", Title: "Dir neutral", Expr: expr, Origin: "user",
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(create, no direction): %v", err)
	}
	if fresh.Direction != "neutral" {
		t.Fatalf("fresh direction = %q, want neutral (never '')", fresh.Direction)
	}
}

// TestBuiltinDirectionCatalog pins the schema's direction UPDATE block (the
// catalog's side each seeded builtin favours) — the block has no other pin, so
// these are the representative rows of the owner's 2026-12-14 rulings: the
// skill/outcome stats carry a side, the activity-volume counts are neutral
// ("direction marks serve skill/outcome stats, not how much a player did"),
// and the three career utility twins carry the side their docs claim.
func TestBuiltinDirectionCatalog(t *testing.T) {
	s := openMem(t)
	got := map[string]string{}
	for _, m := range mustList(t, s) {
		got[m.Name] = m.Direction
	}
	want := map[string]string{
		// a side, both ways
		"match_kills":      "higher",
		"match_deaths":     "lower",
		"match_trade_rate": "higher",
		// activity volume: neutral (they left the higher list), and the
		// reset at Open is what clears an existing row's old stamp
		"match_he_thrown":       "neutral",
		"match_molotovs_thrown": "neutral",
		"match_decoys_thrown":   "neutral",
		"match_util_nades":      "neutral",
		// never stamped: the flash counts stay neutral
		"match_flashes_thrown":  "neutral",
		"match_enemies_flashed": "neutral",
		// career utility twins: the side their docs claim ("lower is better")
		"career_team_flash_rate":                "lower",
		"career_unused_utility_value_per_death": "lower",
		"career_unused_utility_per_round":       "lower",
	}
	for name, w := range want {
		d, ok := got[name]
		if !ok {
			t.Errorf("%s: missing from the catalog", name)
			continue
		}
		if d != w {
			t.Errorf("%s direction = %q, want %q", name, d, w)
		}
	}
}

// TestMetricCRUD covers create/list ordering/uniqueness/update
// protection/delete protection — the API surface metricservice wraps.
func TestMetricCRUD(t *testing.T) {
	s := openMem(t)

	created, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: "my_rate", Title: "My rate", ShortName: "MR", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events",
		Format: "int", Doc: "d", Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if created.ID == 0 || created.CreatedAt.IsZero() {
		t.Fatalf("created row = %+v, want id + created_at set", created)
	}
	if created.ShortName != "MR" {
		t.Fatalf("created short_name = %q, want %q (round-trip through the new column)", created.ShortName, "MR")
	}
	if created.Scope != "match" {
		t.Fatalf("created scope = %q, want %q (derived from the expr's binds: no :steam_id)", created.Scope, "match")
	}
	if created.Version != 1 {
		t.Fatalf("created version = %d, want 1 (INSERT omits the column — DEFAULT 1)", created.Version)
	}

	// Uniqueness across ALL origins: colliding with a builtin is rejected
	// with the friendly message (SaveMetric's builtin-collision rule).
	if _, err := s.SaveMetricWithDeps(models.MetricRow{Name: "match_trade_rate", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id", Origin: "user"}, nil, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("builtin-name collision err = %v, want friendly uniqueness error", err)
	}
	if _, err := s.SaveMetricWithDeps(models.MetricRow{Name: "my_rate", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user"}, nil, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("duplicate-name err = %v, want friendly uniqueness error", err)
	}

	// List: builtins first (all one-hundred-four schema-seeded rows), then
	// user rows.
	all, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	if len(all) != len(schemaSeededBuiltins)+1 {
		t.Fatalf("list len = %d, want %d (all builtins + my_rate)", len(all), len(schemaSeededBuiltins)+1)
	}
	for i, m := range all[:len(schemaSeededBuiltins)] {
		if m.Origin != "builtin" {
			t.Fatalf("list position %d = %s/%s, want the builtin group first", i, m.Origin, m.Name)
		}
	}
	if last := all[len(all)-1]; last.Name != "my_rate" || last.Origin != "user" {
		t.Fatalf("list order wrong: last = %s/%s, want user/my_rate", last.Origin, last.Name)
	}

	// Update user metric (scope is written through; version is NOT bumped
	// by the store in W1 — the semantic-edit bump lands with the
	// save-side cascade wave).
	updated, err := s.SaveMetricWithDeps(models.MetricRow{
		ID: created.ID, Name: "my_rate", Title: "Renamed", ShortName: "MR2", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id",
		Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	if updated.Title != "Renamed" || updated.Expr != "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id" || updated.ShortName != "MR2" {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Scope != "match" {
		t.Fatalf("updated scope = %q, want match (UPDATE writes scope through)", updated.Scope)
	}
	if updated.Version != 1 {
		t.Fatalf("updated version = %d, want 1 (no bump on update in W1)", updated.Version)
	}

	// Builtin + plugin rows are immutable through Update/Delete.
	var builtinID int64
	for _, m := range all {
		if m.Origin == "builtin" {
			builtinID = m.ID
			break
		}
	}
	if _, err := s.SaveMetricWithDeps(models.MetricRow{ID: builtinID, Name: "x", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"}, nil, false); err == nil || !strings.Contains(err.Error(), "cannot be modified") {
		t.Errorf("builtin update err = %v, want immutability error", err)
	}
	if err := s.DeleteMetric(builtinID); err == nil || !strings.Contains(err.Error(), "can't be deleted") {
		t.Errorf("builtin delete err = %v, want protection error", err)
	}
	if err := s.ReplacePluginMetrics("p1", []PluginMetricDef{{Name: "plug_a", Title: "A", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"}}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
	var pluginMetric models.MetricRow
	for _, m := range mustList(t, s) {
		if m.Origin == "plugin" {
			pluginMetric = m
		}
	}
	if pluginMetric.ID == 0 {
		t.Fatal("plugin metric row missing from ListMetrics")
	}
	if pluginMetric.ShortName != "" {
		t.Errorf("plugin metric short_name = %q, want empty (ReplacePluginMetrics omits the column — DEFAULT '')", pluginMetric.ShortName)
	}
	if pluginMetric.Scope != "match" {
		t.Errorf("plugin metric scope = %q, want match (derived from the expr's binds)", pluginMetric.Scope)
	}
	if pluginMetric.Version != 1 {
		t.Errorf("plugin metric version = %d, want 1 (the INSERT omits the column — DEFAULT 1)", pluginMetric.Version)
	}
	if _, err := s.SaveMetricWithDeps(models.MetricRow{ID: pluginMetric.ID, Name: "hijack", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"}, nil, false); err == nil || !strings.Contains(err.Error(), "cannot be modified") {
		t.Errorf("plugin update err = %v, want immutability error", err)
	}
	// Plugin rows ARE deletable via the generic path (host re-seeds on enable).
	if err := s.DeleteMetric(pluginMetric.ID); err != nil {
		t.Errorf("plugin delete: %v", err)
	}

	// Delete user metric; unknown id → ErrNotFound.
	if err := s.DeleteMetric(created.ID); err != nil {
		t.Fatalf("DeleteMetric: %v", err)
	}
	if _, err := s.GetMetric(created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetMetric after delete = %v, want ErrNotFound", err)
	}
	if err := s.DeleteMetric(999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteMetric(unknown) = %v, want ErrNotFound", err)
	}
	if err := s.DeleteMetric(builtinID); err == nil {
		t.Error("builtin still deletable after user delete")
	}
}

func mustList(t *testing.T, s *Store) []models.MetricRow {
	t.Helper()
	rows, err := s.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	return rows
}

// --- ListMetricsPage (the Builder list's keyset "Load more" window) ---------

// seedUserMetric creates a user metric (title defaults to the name) and
// returns its id.
func seedUserMetric(t *testing.T, s *Store, name, title string) int64 {
	t.Helper()
	if title == "" {
		title = name
	}
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: title, Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m.ID
}

// metricRowsRef reads the unbounded ListMetrics list — the reference
// every window walk is compared against (same canonical order).
func metricRowsRef(t *testing.T, s *Store) []models.MetricRow {
	t.Helper()
	return mustList(t, s)
}

// metricIDs is the rows' ids in order.
func metricIDs(rows []models.MetricRow) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, m := range rows {
		ids = append(ids, m.ID)
	}
	return ids
}

// walkMetricPage drains every window from afterID for query under the
// origin/scope/denominator/format filters, returning each window's row
// count and the concatenated rows in order. Fails on a runaway loop (a
// cursor that never advances would spin).
func walkMetricPage(t *testing.T, s *Store, query string, originFilter string, formatFilter string, afterID int64, limit int) (sizes []int, rows []models.MetricRow) {
	t.Helper()
	seen := 0
	for {
		page, err := s.ListMetricsPage(query, originFilter, formatFilter, afterID, limit)
		if err != nil {
			t.Fatalf("ListMetricsPage(query=%q, origin=%q, format=%q, after=%d): %v", query, originFilter, formatFilter, afterID, err)
		}
		sizes = append(sizes, len(page.Rows))
		rows = append(rows, page.Rows...)
		if !page.HasNext {
			return sizes, rows
		}
		if len(page.Rows) == 0 {
			t.Fatalf("window after=%d reported HasNext with no rows", afterID)
		}
		afterID = page.Rows[len(page.Rows)-1].ID
		if seen++; seen > 1000 {
			t.Fatalf("paging did not terminate after 1000 windows")
		}
	}
}

// originRank mirrors metricOriginRank for the contiguity assertion.
func originRank(origin string) int {
	switch origin {
	case "builtin":
		return 0
	case "user":
		return 1
	default:
		return 2
	}
}

// filterMetricRef is ListMetricsPage's search predicate as the Go-side
// reference (LIKE over name/title, ASCII case-insensitive) — the filtered
// list every filtered walk is compared against.
func filterMetricRef(rows []models.MetricRow, query string) []models.MetricRow {
	q := strings.ToLower(query)
	var out []models.MetricRow
	for _, m := range rows {
		if strings.Contains(strings.ToLower(m.Name), q) || strings.Contains(strings.ToLower(m.Title), q) {
			out = append(out, m)
		}
	}
	return out
}

// TestListMetricsPageWindowsTileListOrder: 342 definitions (109
// schema-seeded builtins + 230 user + 3 plugin — the 109 is the
// 2026-11-18 view-aggregate relocation, ME8 exception audit; the M7
// weapon-damage flip had pinned 107) must
// tile into 100-row windows (the last one may be partial) that concatenate to ListMetrics' exact order, every
// id exactly once, with each origin group CONTIGUOUS across window
// boundaries — the Builder renders its Builtins/Yours/Plugins headers
// from those runs, so a boundary splitting a group must not reorder rows.
func TestListMetricsPageWindowsTileListOrder(t *testing.T) {
	s := openMem(t)
	for i := range 230 {
		seedUserMetric(t, s, fmt.Sprintf("u%03d_metric", i), "")
	}
	if err := s.ReplacePluginMetrics("p1", []PluginMetricDef{
		{Name: "plug_a", Title: "Plugin A", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
		{Name: "plug_b", Title: "Plugin B", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
		{Name: "plug_c", Title: "Plugin C", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
	}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}

	ref := metricRowsRef(t, s)
	if len(ref) != 636 { // 403 builtins (2026-12-31: + the thirteen per-side scoreboard metrics; 390 builtins (2026-12-30: + the six freeze-time and after-death talk metrics; 2026-12-30: + the nine zone and event talk metrics; 2026-12-21: + the four match-based partner win rates; 2026-12-14: −21 team_* seeds with no shipped reader, retired by the deadscan display-root follow-up — the team label construction built display text and rooted nothing; −1 retired duplicate (match_unused_utility_value — byte-identical to match_unused_utility_total, both career consumers repointed); −107 dead seeds retired by the deadscan dead-metric pass, then −4 retired duplicates; 2026-12-12: + team_role_wins; 2026-12-10: + the 45 zone statistics; + the 30 all-players zone statistics; 2026-12-12: + the economy, round-grid and match-views metrics) + 230 user + 3 plugin
		t.Fatalf("reference list = %d rows, want 636 (403 builtins + 230 user + 3 plugin)", len(ref))
	}
	sizes, got := walkMetricPage(t, s, "", "", "", 0, ListMetricsPageSize)
	// 636 rows, so the windows are 100 x6 + 36 (the last window starts at 600).
	if len(sizes) != 7 || sizes[0] != 100 || sizes[1] != 100 || sizes[2] != 100 || sizes[3] != 100 || sizes[4] != 100 || sizes[5] != 100 || sizes[6] != 36 {
		t.Errorf("window sizes = %v, want [100 100 100 100 100 100 36] (636 rows; the last window starts at 600)", sizes)
	}
	if !sameIDs(metricIDs(got), metricIDs(ref)) {
		t.Errorf("paged ids diverge from the ListMetrics reference order")
	}
	seen := map[int64]int{}
	for _, m := range got {
		seen[m.ID]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("id %d appeared %d times across windows", id, n)
		}
	}

	// Group-ordered walk: ranks never decrease, so each origin is exactly
	// one contiguous run (the view's header suppression rule).
	prev := -1
	for _, m := range got {
		r := originRank(m.Origin)
		if r < prev {
			t.Fatalf("origin %q (id %d) reopened an earlier group — the walk must stay group-ordered", m.Origin, m.ID)
		}
		prev = r
	}
}

// TestListMetricsPageWindowBoundaries pins the exact boundary: with the
// partition addendum the builtin group ALONE exceeds one window (plan
// §8 (M5/M6 rows), 2026-11-17 re-pin — 102 seeds), so "exactly fills a
// window" now comes from the MINE partition (100 user rows) with HasNext
// false (the limit+1 probe found no row), 101 rows splits 100/1 with
// HasNext flipping correctly, and limit 0 selects the default window
// size even when the unfiltered list holds more.
func TestListMetricsPageWindowBoundaries(t *testing.T) {
	s := openMem(t)
	for i := range 100 {
		seedUserMetric(t, s, fmt.Sprintf("b%03d", i), "")
	}

	// limit 0 → the default window size (100 rows), never "all rows":
	// 248 builtins + 100 users exist, the window still stops at 100.
	page, err := s.ListMetricsPage("", "", "", 0, 0)
	if err != nil {
		t.Fatalf("ListMetricsPage: %v", err)
	}
	if len(page.Rows) != 100 || !page.HasNext {
		t.Errorf("limit 0 over 336 rows → %d rows, HasNext=%v; want 100, true", len(page.Rows), page.HasNext)
	}

	// Exactly one window: the mine partition totals 100 rows.
	page, err = s.ListMetricsPage("", "user,plugin", "", 0, 0)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine): %v", err)
	}
	if len(page.Rows) != 100 || page.HasNext {
		t.Errorf("100 mine rows → %d rows, HasNext=%v; want 100, false", len(page.Rows), page.HasNext)
	}

	// The 101st mine row: the first window now reports a successor.
	seedUserMetric(t, s, "b100", "")
	ref := metricIDs(originFilterMetricRef(metricRowsRef(t, s), "user,plugin"))
	if len(ref) != 101 {
		t.Fatalf("mine reference = %d rows, want 101", len(ref))
	}
	first, err := s.ListMetricsPage("", "user,plugin", "", 0, ListMetricsPageSize)
	if err != nil {
		t.Fatalf("ListMetricsPage(first): %v", err)
	}
	if len(first.Rows) != 100 || !first.HasNext {
		t.Fatalf("101 mine rows → first window %d rows, HasNext=%v; want 100, true", len(first.Rows), first.HasNext)
	}
	if !sameIDs(metricIDs(first.Rows), ref[:100]) {
		t.Errorf("first window = %v…, want the first 100 mine ids", metricIDs(first.Rows)[:3])
	}
	cursor := first.Rows[len(first.Rows)-1].ID
	second, err := s.ListMetricsPage("", "user,plugin", "", cursor, ListMetricsPageSize)
	if err != nil {
		t.Fatalf("ListMetricsPage(second): %v", err)
	}
	if len(second.Rows) != 1 || second.HasNext {
		t.Errorf("101 mine rows → second window %d rows, HasNext=%v; want 1, false", len(second.Rows), second.HasNext)
	}
	if !sameIDs(metricIDs(second.Rows), ref[100:]) {
		t.Errorf("second window = %v, want the final mine id %v", metricIDs(second.Rows), ref[100:])
	}
}

// TestListMetricsPageCursorPositions covers a cursor into the middle of
// the list, a cursor at the very last row (empty window, HasNext false,
// non-nil rows — never an error), and a cursor row that no longer exists
// (ErrNotFound, never a silently mis-placed page).
func TestListMetricsPageCursorPositions(t *testing.T) {
	s := openMem(t)
	for i := range 250 {
		seedUserMetric(t, s, fmt.Sprintf("c%03d", i), "")
	}
	ref := metricIDs(metricRowsRef(t, s)) // 463 builtins + 250 users

	// Cursor leaving exactly the last 500 rows in order: the store caps a
	// window at 500 rows, so the remainder must fit under the cap.
	cursor := len(ref) - 501 // the 500 rows after it fill one window exactly
	page, err := s.ListMetricsPage("", "", "", ref[cursor], 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(mid): %v", err)
	}
	if len(page.Rows) != 500 || page.HasNext {
		t.Errorf("mid cursor → %d rows, HasNext=%v; want 500, false", len(page.Rows), page.HasNext)
	}
	if !sameIDs(metricIDs(page.Rows), ref[cursor+1:]) {
		t.Errorf("mid cursor rows = %v…, want the 500 ids after the cursor", metricIDs(page.Rows)[:3])
	}

	// Cursor at the last row → an empty window, no successor.
	last := ref[len(ref)-1]
	page, err = s.ListMetricsPage("", "", "", last, 200)
	if err != nil {
		t.Fatalf("ListMetricsPage(end): %v", err)
	}
	if len(page.Rows) != 0 || page.HasNext {
		t.Errorf("end cursor → %d rows, HasNext=%v; want 0, false", len(page.Rows), page.HasNext)
	}
	if page.Rows == nil {
		t.Error("empty window rows = nil, want an empty (non-nil) slice for the JSON []")
	}

	// A cursor row that was deleted → ErrNotFound.
	if _, err := s.ListMetricsPage("", "", "", 999999, 200); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing cursor err = %v, want store.ErrNotFound", err)
	}
}

// TestListMetricsPageSearch pins the server-side filter: a
// case-insensitive LIKE over name AND title (the store.ListPlayers
// spelling), applied in the SAME WHERE as the cursor so a filtered walk
// tiles the filtered reference exactly; an empty query is the unfiltered
// list, and a query matching nothing is an empty non-nil window.
func TestListMetricsPageSearch(t *testing.T) {
	s := openMem(t)
	seedUserMetric(t, s, "kd_ratio", "K/D ratio")
	seedUserMetric(t, s, "adr_per_round", "ADR per round")
	seedUserMetric(t, s, "win_rate", "Win rate")
	if err := s.ReplacePluginMetrics("p1", []PluginMetricDef{
		{Name: "plug_kd", Title: "Plugin K/D", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
	}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
	ref := metricRowsRef(t, s)

	// Name substring, ASCII case-insensitive: "adr" and "ADR" hit the SAME nine
	// rows — the eight builtins whose name/title carries the substring (career_adr,
	// career_adr_sigma, career_adr_spread_share, career_map_adr, career_side_adr,
	// match_adr, match_adr_z, match_side_adr (the 2026-12 match-views wave, title
	// "ADR by side"); profile_adr_delta retired with the deadscan dead-metric pass
	// (2026-12-14) — plus the user's adr_per_round — in the canonical group order
	// (builtins name-ASC, then user).
	for _, q := range []string{"adr", "ADR"} {
		page, err := s.ListMetricsPage(q, "", "", 0, 100)
		if err != nil {
			t.Fatalf("ListMetricsPage(%q): %v", q, err)
		}
		if len(page.Rows) != 9 || page.HasNext {
			t.Errorf("query %q → %d rows (HasNext=%v), want 9 (8 builtins + adr_per_round)",
				q, len(page.Rows), page.HasNext)
			continue
		}
		if page.Rows[0].Name != "career_adr" {
			t.Errorf("query %q first row = %q, want the builtin career_adr (builtins sort first, name ASC)", q, page.Rows[0].Name)
		}
		if want := metricIDs(filterMetricRef(ref, q)); !sameIDs(metricIDs(page.Rows), want) {
			t.Errorf("query %q ids = %v, want the filtered reference %v", q, metricIDs(page.Rows), want)
		}
	}
	// The prefixed form matches by name only: match_adr and its z-score twin.
	if page, err := s.ListMetricsPage("match_adr", "", "", 0, 100); err != nil {
		t.Fatalf("ListMetricsPage(match_adr): %v", err)
	} else if len(page.Rows) != 2 || page.Rows[0].Name != "match_adr" || page.Rows[1].Name != "match_adr_z" {
		t.Errorf("query match_adr → %v, want [match_adr match_adr_z]", metricIDs(page.Rows))
	}

	// Title-only substring: "K/D" appears in no name, but in twelve
	// titles — the four K/D builtins (career_kd, kd, side_kd, map_kd —
	// name-ASC), the 4.12 matchup_kd builtin ("Matchup K/D", 2026-11-28),
	// the 5.17 record_highest_kd
	// ("Highest K/D in a match") builtins, the P13 match companion
	// record_highest_kd_match ("Match: highest K/D", restored 2026-12-21), the
	// user's "K/D ratio" then the plugin's "Plugin K/D" (the canonical group
	// order still holds). The map zone K/D pool retired with the deadscan
	// dead-metric pass (2026-12-14), so the zone K/D pair (match, career —
	// 2026-12-10) is what the zone family adds now.
	// The 2026-12 match-views wave adds match_side_kd ("K/D by side") — one
	// more title; match_side_kda ("KDA by side") does not contain "K/D".
	page, err := s.ListMetricsPage("K/D", "", "", 0, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(K/D): %v", err)
	}
	if got := metricIDs(page.Rows); len(got) != 14 || page.HasNext {
		t.Fatalf("title query → %d rows (HasNext=%v), want 14 (the zone K/D builtins, all-players included, record_highest_kd_match, and match_side_kd)", len(got), page.HasNext)
	} else if want := metricIDs(filterMetricRef(ref, "K/D")); !sameIDs(got, want) {
		t.Errorf("title query ids = %v, want %v", got, want)
	}

	// The filtered walk (windows of 1) tiles the filtered reference
	// exactly — the cursor resolves inside the filtered set too.
	sizes, walked := walkMetricPage(t, s, "k/d", "", "", 0, 1)
	want := filterMetricRef(ref, "k/d")
	if len(sizes) != len(want) {
		t.Errorf("filtered walk = %d windows for %d matches, want one window per match", len(sizes), len(want))
	}
	if !sameIDs(metricIDs(walked), metricIDs(want)) {
		t.Errorf("filtered walk ids = %v, want %v", metricIDs(walked), metricIDs(want))
	}

	// No match: an empty (non-nil) window, no successor.
	page, err = s.ListMetricsPage("zz_no_such_metric", "", "", 0, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(no match): %v", err)
	}
	if len(page.Rows) != 0 || page.HasNext {
		t.Errorf("no-match query → %d rows (HasNext=%v), want 0, false", len(page.Rows), page.HasNext)
	}
	if page.Rows == nil {
		t.Error("no-match window rows = nil, want an empty (non-nil) slice for the JSON []")
	}

	// Empty query = the whole unfiltered list.
	page, err = s.ListMetricsPage("", "", "", 0, 1000)
	if err != nil {
		t.Fatalf("ListMetricsPage(empty): %v", err)
	}
	if !sameIDs(metricIDs(page.Rows), metricIDs(ref)) {
		t.Errorf("empty-query window = %v…, want the full reference order", metricIDs(page.Rows)[:3])
	}
}

// originFilterMetricRef applies ListMetricsPage's origin filter as the
// Go-side reference — the SAME subset semantics the SQL spells ("" =
// all, "none" = empty, anything else the canonical comma-subset of
// builtin/user/plugin — a row passes iff its origin is one of the
// tokens) — derived here independently of the store's WHERE builder, so
// every filtered walk below is compared against a list the test computed
// for itself.
func originFilterMetricRef(rows []models.MetricRow, filter string) []models.MetricRow {
	switch filter {
	case "":
		return rows
	case "none":
		return []models.MetricRow{}
	}
	tokens := strings.Split(filter, ",")
	var out []models.MetricRow
	for _, m := range rows {
		for _, tok := range tokens {
			if m.Origin == tok {
				out = append(out, m)
				break
			}
		}
	}
	return out
}

// TestListMetricsPageOriginFilter pins the origin SUBSET filter —
// the server-side predicate behind the Builder's Built-in / Custom /
// Plugin checkboxes: each filter value selects exactly its checked set
// (a client-side filter over a page window would be wrong, so the
// subset is asserted over KEYSET WINDOWS too), "none" (all boxes off)
// is a legal empty read with a non-nil window, and an unknown word —
// the retired complement "mine" included — is rejected before any SQL.
func TestListMetricsPageOriginFilter(t *testing.T) {
	s := openMem(t)
	for i := range 5 {
		seedUserMetric(t, s, fmt.Sprintf("u%d_metric", i), "")
	}
	if err := s.ReplacePluginMetrics("p1", []PluginMetricDef{
		{Name: "plug_a", Title: "Plugin A", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
		{Name: "plug_b", Title: "Plugin B", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
	}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
	ref := metricRowsRef(t, s) // 403 builtins + 5 user + 2 plugin
	if len(ref) != 410 {
		t.Fatalf("reference = %d rows, want 410 (403 builtins + 5 user + 2 plugin)", len(ref))
	}

	// Every filter value in ONE window: exactly its checked set, in the
	// canonical order, with no successor beyond it — every one of the
	// three boxes' eight states.
	for _, filter := range []string{"", "builtin", "user", "plugin", "builtin,user", "builtin,plugin", "user,plugin", "none"} {
		want := originFilterMetricRef(ref, filter)
		page, err := s.ListMetricsPage("", filter, "", 0, 500) // 500: every row (454 now) fits one window
		if err != nil {
			t.Fatalf("ListMetricsPage(origin=%q): %v", filter, err)
		}
		if !sameIDs(metricIDs(page.Rows), metricIDs(want)) {
			t.Errorf("origin=%q window = %v, want the partition ids %v", filter, metricIDs(page.Rows), metricIDs(want))
		}
		if page.HasNext {
			t.Errorf("origin=%q reported HasNext for its %d rows in one window", filter, len(want))
		}
		if filter == "none" && page.Rows == nil {
			t.Error("both-off window rows = nil, want an empty (non-nil) slice for the JSON []")
		}
	}

	// The subset holds ACROSS keyset windows: "user,plugin" in windows
	// of 2 tiles the non-builtin reference exactly — sizes, order, no
	// duplicates — and no builtin row ever leaks into the window.
	sizes, got := walkMetricPage(t, s, "", "user,plugin", "", 0, 2)
	wantMine := originFilterMetricRef(ref, "user,plugin") // 7 rows → [2 2 2 1]
	if len(sizes) != 4 || sizes[0] != 2 || sizes[1] != 2 || sizes[2] != 2 || sizes[3] != 1 {
		t.Errorf("user,plugin window sizes = %v, want [2 2 2 1]", sizes)
	}
	if !sameIDs(metricIDs(got), metricIDs(wantMine)) {
		t.Errorf("user,plugin walk ids = %v, want %v", metricIDs(got), metricIDs(wantMine))
	}
	for _, m := range got {
		if m.Origin == "builtin" {
			t.Errorf("builtin %q leaked into a user,plugin window", m.Name)
		}
	}

	// Unknown filter value: rejected before any SQL (no window). The
	// retired complement word "mine" is an unknown token now (the
	// vocabulary is exactly the three origins' subsets), and a
	// known-but-reordered subset is non-canonical, like format's.
	for _, word := range []string{"everything", "mine", "plugin,user"} {
		if _, err := s.ListMetricsPage("", word, "", 0, 100); err == nil ||
			!strings.Contains(err.Error(), fmt.Sprintf(`unknown origin filter %q`, word)) {
			t.Errorf("origin=%q err = %v, want the friendly pre-SQL rejection", word, err)
		}
	}
}

// TestListMetricsPageOriginFilterSearchAndCursor pins the filter
// COMPOSING with the search (both ride the SAME WHERE — a query that
// matches a builtin AND a user row is partitioned, never unioned) and
// with the cursor (a cursor row OUTSIDE the filtered set still resolves
// to its stored key, so a walk starting from it continues exactly; the
// Builder itself resets to cursor 0 on every toggle).
func TestListMetricsPageOriginFilterSearchAndCursor(t *testing.T) {
	s := openMem(t)
	seedUserMetric(t, s, "my_clutch_wins", "My team clutches won")
	seedUserMetric(t, s, "adr_per_round", "ADR per round")
	ref := metricRowsRef(t, s) // the shipped builtins (incl. team_clutch_wins) + 2 users

	// "team clutches" matches the builtin team_clutch_wins title ("Team
	// clutches won") and the user's title — one term spanning both sides of
	// the partition. The stored team_clutch_situations is titled "Team clutch
	// situations" and team_clutch_win_rate "Team clutch win %", so neither is
	// hit (the term is the plural). The fixture's team_trade_rate retired
	// 2026-12-14 with the deadscan display-root follow-up, which is what moved
	// this pin off the trade pair.
	hit := filterMetricRef(ref, "team clutches")
	if len(hit) != 2 {
		t.Fatalf(`query fixture: "team clutches" matched %d rows, want 2 (1 builtin + user)`, len(hit))
	}
	for _, tc := range []struct {
		filter string
		want   int
	}{
		{"", 2}, {"builtin", 1}, {"user,plugin", 1}, {"user", 1}, {"plugin", 0}, {"none", 0},
	} {
		page, err := s.ListMetricsPage("team clutches", tc.filter, "", 0, 100)
		if err != nil {
			t.Fatalf("ListMetricsPage(q, origin=%q): %v", tc.filter, err)
		}
		want := originFilterMetricRef(hit, tc.filter)
		if len(page.Rows) != tc.want || !sameIDs(metricIDs(page.Rows), metricIDs(want)) {
			t.Errorf("q+origin=%q → %d rows (%v), want %d (%v)",
				tc.filter, len(page.Rows), metricIDs(page.Rows), tc.want, metricIDs(want))
		}
	}
	// Case-insensitive on BOTH sides: an upper-case term partitions the
	// same way (SQLite LIKE's ASCII folding).
	page, err := s.ListMetricsPage("TEAM CLUTCHES", "user,plugin", "", 0, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(upper, mine): %v", err)
	}
	if wantIDs := metricIDs(originFilterMetricRef(hit, "user,plugin")); !sameIDs(metricIDs(page.Rows), wantIDs) {
		t.Errorf("upper-case q+mine = %v, want %v", metricIDs(page.Rows), wantIDs)
	}

	// The composed filtered walk (windows of 1) tiles the composed
	// reference exactly — filter AND search inside one WHERE.
	sizes, walked := walkMetricPage(t, s, "team clutches", "user,plugin", "", 0, 1)
	want := originFilterMetricRef(hit, "user,plugin")
	if len(sizes) != len(want) {
		t.Errorf("composed walk = %d windows for %d matches, want one window per match", len(sizes), len(want))
	}
	if !sameIDs(metricIDs(walked), metricIDs(want)) {
		t.Errorf("composed walk ids = %v, want %v", metricIDs(walked), metricIDs(want))
	}

	// CURSOR outside the filtered set: the builtin row is the cursor of
	// a "user,plugin" walk — it resolves to its stored (rank, name) and every
	// mine row sorts after it, so the walk returns the whole mine side
	// (never an error, never the builtin itself).
	var builtinID int64
	for _, m := range ref {
		if m.Origin == "builtin" {
			builtinID = m.ID
		}
	}
	page, err = s.ListMetricsPage("", "user,plugin", "", builtinID, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine, builtin cursor): %v", err)
	}
	if !sameIDs(metricIDs(page.Rows), metricIDs(originFilterMetricRef(ref, "user,plugin"))) {
		t.Errorf("mine walk from a builtin cursor = %v, want the whole mine side", metricIDs(page.Rows))
	}

	// A cursor on the FIRST mine row continues after it (the mid-list
	// cursor, mine side): only the row that follows survives.
	mine := originFilterMetricRef(ref, "user,plugin")
	page, err = s.ListMetricsPage("", "user,plugin", "", mine[0].ID, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine, mid cursor): %v", err)
	}
	if !sameIDs(metricIDs(page.Rows), metricIDs(mine[1:])) {
		t.Errorf("mine walk after %d = %v, want %v", mine[0].ID, metricIDs(page.Rows), metricIDs(mine[1:]))
	}
}

// --- the Type group's format filter -----------------------------------------

// seedTypedMetric creates a user metric carrying a format and a
// denominator together (format "auto" spelled as the column's ” —
// metricFormatTokens' vocabulary) — the fixture builder for the format
// filter's partition and composition tests.
func seedTypedMetric(t *testing.T, s *Store, name, format string) int64 {
	t.Helper()
	if format == "auto" {
		format = ""
	}
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Origin: "user",
		Format: format,
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m.ID
}

// formatFilterMetricRef applies ListMetricsPage's format filter as the
// Go-side reference — the SAME subset the SQL spells ("" = every
// format, "none" = the empty set, otherwise the checked tokens with
// "auto" naming the ” rows) — derived here independently of the
// store's WHERE builder (the originFilterMetricRef pattern).
func formatFilterMetricRef(rows []models.MetricRow, filter string) []models.MetricRow {
	switch filter {
	case "none":
		return []models.MetricRow{}
	case "":
		return rows
	default:
		want := map[string]bool{}
		for _, tok := range strings.Split(filter, ",") {
			want[tok] = true
		}
		var out []models.MetricRow
		for _, m := range rows {
			tok := m.Format
			if tok == "" {
				tok = "auto"
			}
			if want[tok] {
				out = append(out, m)
			}
		}
		return out
	}
}

// TestListMetricsPageFormatFilter pins the Type group's format subset —
// the server-side predicate behind the Builder's seven format checkboxes:
// each word selects exactly its subset of the format column (a
// client-side filter over a page window would drop rows at the window
// edges, so the subset is asserted over KEYSET WINDOWS too), the
// canonical vocabulary and subset order are the store's (an unknown
// token, an empty segment, a duplicate or a reordered word is rejected
// before any SQL), "auto" is the ” bucket (never a literal 'auto'
// string), all-on and the full seven-token subset cover the SAME
// offered rows (identity joined the vocabulary — metrics Phase 7,
// 2026-11-18: the Builder Type group's Identity box; the seeds'
// format=identity rows are filterable like every other), and "none"
// (every box off) is
// a legal empty read with a non-nil
// window — the origin/scope shape, not the denominator rule's.
func TestListMetricsPageFormatFilter(t *testing.T) {
	s := openMem(t)
	// One seeded row per format token beside the schema-seeded builtins
	// (percent/float1/float2) — reachability is derived from the
	// reference below, never pinned to a count (W1's reseeds grow the
	// catalog without touching this test).
	for _, tok := range []string{"auto", "int", "float1", "float2", "percent", "currency", "identity"} {
		seedTypedMetric(t, s, "fmt_"+tok, tok)
	}
	ref := metricRowsRef(t, s)

	// The vocabulary itself: THE canonical enum order every accepted
	// subset word is composed in (the rejections below depend on it).
	if got, want := strings.Join(metricFormatTokens, ","), "auto,int,float1,float2,percent,currency,identity"; got != want {
		t.Fatalf("metricFormatTokens = %q, want %q", got, want)
	}
	// Every token has at least one row, so no word below is vacuous.
	for _, tok := range metricFormatTokens {
		if len(formatFilterMetricRef(ref, tok)) == 0 {
			t.Fatalf("fixture has no %s row (reference = %d rows)", tok, len(ref))
		}
	}

	// Every filter word in ONE window: exactly its subset, in the
	// canonical order, no successor beyond it.
	for _, w := range []string{
		"", "none",
		"auto", "int", "float1", "float2", "percent", "currency",
		"auto,int", "auto,percent", "float1,percent,currency",
		"auto,int,float1,float2,percent,currency",
	} {
		want := formatFilterMetricRef(ref, w)
		page, err := s.ListMetricsPage("", "", w, 0, 500)
		if err != nil {
			t.Fatalf("ListMetricsPage(format=%q): %v", w, err)
		}
		if !sameIDs(metricIDs(page.Rows), metricIDs(want)) {
			t.Errorf("format=%q window = %v, want the subset ids %v", w, metricIDs(page.Rows), metricIDs(want))
		}
		if page.HasNext {
			t.Errorf("format=%q reported HasNext for its %d rows in one window", w, len(want))
		}
		if w == "none" && page.Rows == nil {
			t.Error("all-off window rows = nil, want an empty (non-nil) slice for the JSON []")
		}
	}

	// ALL-ON == THE SEVEN OFFERED TOKENS (identity joined the Type
	// group — metrics Phase 7, 2026-11-18): no predicate and the full
	// seven-token subset select the same window — the whole reference
	// (the popover's all-checked word is "", so this is what makes the
	// default first render unfiltered).
	allOn, err := s.ListMetricsPage("", "", "", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(format=): %v", err)
	}
	allSeven, err := s.ListMetricsPage("", "", "auto,int,float1,float2,percent,currency,identity", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(format=all seven): %v", err)
	}
	if !sameIDs(metricIDs(allOn.Rows), metricIDs(allSeven.Rows)) {
		t.Errorf("all-on window = %v, want the full seven-token subset %v", metricIDs(allOn.Rows), metricIDs(allSeven.Rows))
	}
	if !sameIDs(metricIDs(allOn.Rows), metricIDs(ref)) {
		t.Errorf("all-on window = %v…, want the whole reference order", metricIDs(allOn.Rows)[:min(3, len(allOn.Rows))])
	}
	// ONE BOX OFF (Identity): the six-token word drops exactly the
	// identity rows — before Phase 7 these rows were unreachable by
	// any accepted word at all.
	sixOff, err := s.ListMetricsPage("", "", "auto,int,float1,float2,percent,currency", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(format six): %v", err)
	}
	wantSix := make([]models.MetricRow, 0, len(allOn.Rows))
	identityRows := 0
	for _, m := range allOn.Rows {
		if m.Format == "identity" {
			identityRows++
			continue
		}
		wantSix = append(wantSix, m)
	}
	if identityRows == 0 {
		t.Fatal("the fixture carries no identity-format row (the M1 seeds or fmt_identity)")
	}
	if !sameIDs(metricIDs(sixOff.Rows), metricIDs(wantSix)) {
		t.Errorf("six-token window = %v, want the non-identity ids %v", metricIDs(sixOff.Rows), metricIDs(wantSix))
	}
	// The OFFERED vocabulary (every accepted token): every row sits in
	// it since identity landed — the filter covers the whole catalog.
	offered := func(m models.MetricRow) bool {
		tok := m.Format
		if tok == "" {
			tok = "auto"
		}
		return slices.Contains(metricFormatTokens, tok)
	}
	offeredRows := make([]models.MetricRow, 0, len(allOn.Rows))
	for _, m := range allOn.Rows {
		if offered(m) {
			offeredRows = append(offeredRows, m)
		}
	}
	if !sameIDs(metricIDs(offeredRows), metricIDs(allOn.Rows)) {
		t.Errorf("offered-format rows = %v…, want every all-on row (identity is offered now)", metricIDs(offeredRows)[:min(3, len(offeredRows))])
	}

	// THE AUTO BUCKET: the "auto" word selects exactly the '' rows (the
	// format column's empty value), and a word WITHOUT "auto" drops
	// every one of them.
	auto, err := s.ListMetricsPage("", "", "auto", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(format=auto): %v", err)
	}
	if len(auto.Rows) == 0 {
		t.Fatal("auto window is empty — the fixture carries no ''-format row")
	}
	for _, m := range auto.Rows {
		if m.Format != "" {
			t.Errorf("auto bucket kept %s (format %q) — it must be the '' rows", m.Name, m.Format)
		}
	}
	withoutAuto, err := s.ListMetricsPage("", "", "int,float1,float2,percent,currency", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(format without auto): %v", err)
	}
	for _, m := range withoutAuto.Rows {
		if m.Format == "" {
			t.Errorf("word without auto kept the ''-format row %s", m.Name)
		}
	}

	// SUBSET MATH: the seven single-token windows are DISJOINT and
	// together cover every row (each row carries exactly one format,
	// identity included since metrics Phase 7), so the
	// subset filter is a partition of the whole catalog.
	var tiled []int64
	seen := map[int64]int{}
	for _, tok := range metricFormatTokens {
		page, err := s.ListMetricsPage("", "", tok, 0, 500)
		if err != nil {
			t.Fatalf("ListMetricsPage(format=%q): %v", tok, err)
		}
		for _, id := range metricIDs(page.Rows) {
			seen[id]++
		}
		tiled = append(tiled, metricIDs(page.Rows)...)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("id %d appeared in %d single-token windows, want exactly 1", id, n)
		}
	}
	wantIDs := metricIDs(offeredRows)
	slices.Sort(tiled)
	slices.Sort(wantIDs)
	if !slices.Equal(tiled, wantIDs) {
		t.Errorf("single-token windows cover %d ids, want the offered reference (%d)", len(tiled), len(wantIDs))
	}

	// The partition holds ACROSS keyset windows: "percent" in windows of
	// 3 tiles the percent reference exactly — sizes, order, no
	// duplicates, and no other-format row ever leaks in.
	wantPercent := formatFilterMetricRef(ref, "percent")
	sizes, got := walkMetricPage(t, s, "", "", "percent", 0, 3)
	if len(sizes) != (len(wantPercent)+2)/3 {
		t.Errorf("percent window sizes = %v (%d windows), want %d windows of 3 over %d rows",
			sizes, len(sizes), (len(wantPercent)+2)/3, len(wantPercent))
	}
	if !sameIDs(metricIDs(got), metricIDs(wantPercent)) {
		t.Errorf("percent walk ids = %v, want %v", metricIDs(got), metricIDs(wantPercent))
	}
	for _, m := range got {
		if m.Format != "percent" {
			t.Errorf("%s (format %q) leaked into a percent window", m.Name, m.Format)
		}
	}

	// A cursor OUTSIDE the format subset (a float1 builtin's id on a
	// percent-only walk) still resolves to its stored key, so the walk
	// continues from that row's position exactly — membership is the
	// predicate's business, never the cursor's.
	var float1ID int64
	for _, m := range ref {
		if m.Format == "float1" {
			float1ID = m.ID
			break
		}
	}
	if float1ID == 0 {
		t.Fatal("fixture carries no float1 row for the outside-cursor case")
	}
	idx := slices.IndexFunc(ref, func(m models.MetricRow) bool { return m.ID == float1ID })
	page, err := s.ListMetricsPage("", "", "percent", float1ID, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(percent, float1 cursor): %v", err)
	}
	wantAfter := formatFilterMetricRef(ref[idx+1:], "percent")
	if !sameIDs(metricIDs(page.Rows), metricIDs(wantAfter)) {
		t.Errorf("percent walk from an outside cursor = %v, want %v", metricIDs(page.Rows), metricIDs(wantAfter))
	}

	// Unknown token / unknown word shape: rejected before any SQL (no
	// window), with the origin/scope/denominator rejection copy. The
	// list covers a bogus token, case, whitespace, empty segments,
	// duplicates and a known-but-REORDERED word (canonical means order).
	for _, w := range []string{
		"huge", "Int", " auto", "AUTO",
		"auto,", ",int", "int,", "int,,float1",
		"auto,auto", "int,auto", "percent,int", "auto,int,",
		"none,auto",
	} {
		if _, err := s.ListMetricsPage("", "", w, 0, 100); err == nil ||
			!strings.Contains(err.Error(), fmt.Sprintf("unknown format filter %q", w)) {
			t.Errorf("format filter %q: err = %v, want the friendly pre-SQL rejection", w, err)
		}
	}
}

// TestListMetricsPageFormatFilterComposes pins the format subset riding
// the SAME WHERE as the other three pairs AND the search: every
// combination in one window equals the reference list filtered
// independently by each predicate (a union, a client-side slice or a
// dropped arg would diverge), a format-composed search still narrows in
// ONE call, and the composed walk tiles the composed list under the
// keyset cursor.
func TestListMetricsPageFormatFilterComposes(t *testing.T) {
	s := openMem(t)
	seedTypedMetric(t, s, "mine_auto_rounds", "auto")
	seedTypedMetric(t, s, "mine_int_match", "int")
	seedTypedMetric(t, s, "mine_pct_profile", "percent")
	seedTypedMetric(t, s, "trade_auto", "auto")
	seedTypedMetric(t, s, "trade_pct", "percent")
	if err := s.ReplacePluginMetrics("p1", []PluginMetricDef{
		{Name: "plug_auto", Title: "Plugin auto", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events"},
	}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
	ref := metricRowsRef(t, s)

	combos := []struct {
		origin, format string
	}{
		{"", ""},
		{"user,plugin", "auto,int"},
		{"user,plugin", "auto"},
		{"", "percent"},
		{"user,plugin", "float1"},
		{"none", "auto"},
		{"user,plugin", "none"},
		{"builtin", "percent"},
		{"user,plugin", "auto,int,float1,float2,percent,currency"},
		{"", "auto,percent"},
	}
	for _, tc := range combos {
		want := formatFilterMetricRef(originFilterMetricRef(ref, tc.origin), tc.format)
		page, err := s.ListMetricsPage("", tc.origin, tc.format, 0, 500)
		if err != nil {
			t.Fatalf("ListMetricsPage(origin=%q, format=%q): %v", tc.origin, tc.format, err)
		}
		if !sameIDs(metricIDs(page.Rows), metricIDs(want)) {
			t.Errorf("(origin=%q, format=%q) → %v, want %v",
				tc.origin, tc.format, metricIDs(page.Rows), metricIDs(want))
		}
		if tc.format == "none" && page.Rows == nil {
			t.Errorf("(…, format=none) window rows = nil, want an empty (non-nil) slice")
		}
	}

	// SEARCH composes with the format subset (one term spanning both
	// sides of the auto/percent split), case-insensitively.
	hit := filterMetricRef(ref, "trade")
	if len(hit) < 2 {
		t.Fatalf(`query fixture: "trade" matched %d rows, want at least 2`, len(hit))
	}
	want := formatFilterMetricRef(originFilterMetricRef(hit, "user,plugin"), "auto,percent")
	if len(want) == 0 {
		t.Fatal("composed fixture matched nothing — the composition assertion would be vacuous")
	}
	page, err := s.ListMetricsPage("TRADE", "user,plugin", "auto,percent", 0, 500)
	if err != nil {
		t.Fatalf("ListMetricsPage(TRADE, mine, format=auto,percent): %v", err)
	}
	if !sameIDs(metricIDs(page.Rows), metricIDs(want)) {
		t.Errorf("composed search+format window = %v, want %v", metricIDs(page.Rows), metricIDs(want))
	}

	// The composed walk (windows of 1) tiles the composed reference
	// exactly — four narrowings inside one WHERE, cursor included.
	sizes, walked := walkMetricPage(t, s, "trade", "user,plugin", "auto,percent", 0, 1)
	if len(sizes) != len(want) {
		t.Errorf("composed walk = %d windows for %d matches, want one window per match", len(sizes), len(want))
	}
	if !sameIDs(metricIDs(walked), metricIDs(want)) {
		t.Errorf("composed walk ids = %v, want %v", metricIDs(walked), metricIDs(want))
	}

	// Every pair off AND every format box off: an empty, non-nil window
	// — the empty set spelled by both shapes at once.
	page, err = s.ListMetricsPage("", "none", "none", 0, 100)
	if err != nil {
		t.Fatalf("ListMetricsPage(all filters none): %v", err)
	}
	if len(page.Rows) != 0 || page.HasNext || page.Rows == nil {
		t.Errorf("all filters none → %d rows (HasNext=%v, nil=%v), want 0, false, non-nil",
			len(page.Rows), page.HasNext, page.Rows == nil)
	}
}
