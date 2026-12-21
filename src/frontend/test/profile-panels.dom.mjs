import './compile-worker-node.mjs';
// jsdom driver for the Profile panels as builtin components. Each panel mounts in a real
// ComponentFrame with a FIXED context ({ matchId: null, steamId, round: null })
// and the real read services over the scripted Wails stub. The checks read the
// rendered values:
//   A. career cards: the default profile set, one metric() read each, values
//      formatted in the component, a NULL-free dash, and a behind chip;
//   B. trend: the sparkline caption carries the trend's min and max;
//   C. sides, maps and weapons: each cell is the player's stored dim row, a
//      zero shows as 0 and a NULL shows as the dash (ruling 23);
//   D. history: K/D, ADR and KAST are match-bound reads of the player's rows;
//   E. the context picks the player: the same panels for another player show
//      that player's rows, or the honest empty text, never the other's rows;
//   L. utility (P7): the grouped career utility values, each in its format, a row
//      with no value the dash, and another player's rows never shown;
//   S. style (P3): the frequency and share rows, each in its format, an absent row
//      the dash, and another player's values never shown;
//   P6. economy: the round win rate and rounds per buy class in class order (pistol,
//      eco, hero, force, full), an absent class the yellow no-data dot, and another
//      player's values never shown.
//
// Run (from frontend/):  node test/profile-panels.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

const A = '76561198000000001';
const B = '76561198000000002';

// jsdom ships no ResizeObserver: the trend's EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const h = await boot('profile-panels');
const { bindings, services, panels, mountComponent, mountPanels, dom } = h;
const { invalidate } = services;

// --- the scripted backend -----------------------------------------------------
const DEFS = [
  { id: 82, name: 'career_matches', title: 'Matches played', scope: 'profile', format: 'int', doc: 'career doc' },
  { id: 83, name: 'career_win_pct', title: 'Win %', scope: 'profile', format: 'percent', doc: '' },
  { id: 84, name: 'career_adr', title: 'ADR', scope: 'profile', format: 'float1', doc: '' },
  { id: 85, name: 'career_kd', title: 'K/D', scope: 'profile', format: 'float2', doc: '' },
  { id: 86, name: 'career_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', doc: '' },
  { id: 87, name: 'career_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', doc: '' },
  { id: 88, name: 'career_kast', title: 'KAST%', scope: 'profile', format: 'percent', doc: '' },
  { id: 89, name: 'career_opening_rate', title: 'Opening kill tags', scope: 'profile', format: 'percent', doc: '' },
  { id: 90, name: 'career_openings', title: 'Openings', scope: 'profile', format: 'int', doc: '' },
  { id: 91, name: 'career_clutch_win_rate', title: 'Clutch win %', scope: 'profile', format: 'percent', doc: '' },
  { id: 92, name: 'career_clutches', title: 'Clutches', scope: 'profile', format: 'int', doc: '' },
  { id: 93, name: 'career_adr_sigma', title: 'ADR σ', scope: 'profile', format: 'float1', doc: '' },
  { id: 94, name: 'career_adr_spread_share', title: 'ADR spread', scope: 'profile', format: 'percent', doc: '' },
  { id: 1, name: 'match_adr', title: 'ADR', scope: 'match', format: 'float1', doc: '' },
  { id: 2, name: 'match_kast', title: 'KAST%', scope: 'match', format: 'percent', doc: '' },
  { id: 3, name: 'match_kills', title: 'Kills', scope: 'match', format: 'int', doc: '' },
  { id: 4, name: 'match_deaths', title: 'Deaths', scope: 'match', format: 'int', doc: '' },
  { id: 5, name: 'match_assists', title: 'Assists', scope: 'match', format: 'int', doc: '' },
  { id: 6, name: 'match_kpr', title: 'Match kills per round', scope: 'match', format: 'float2', doc: '' },
  { id: 7, name: 'match_dpr', title: 'Match deaths per round', scope: 'match', format: 'float2', doc: '' },
  { id: 8, name: 'match_kd', title: 'K/D', scope: 'match', format: 'float2', doc: '' },
  { id: 9, name: 'match_won', title: 'Match won', scope: 'match', format: 'int', doc: '' },
  { id: 15, name: 'match_opening_success_rate', title: 'Opening success %', scope: 'match', format: 'percent', doc: '' },
  { id: 108, name: 'match_clutch_win_rate', title: 'Clutch win % in match', scope: 'match', format: 'percent', doc: '' },
  { id: 10, name: 'career_side_rounds', title: 'Rounds', scope: 'profile', format: 'int', partition: 'side' },
  { id: 11, name: 'career_side_win_pct', title: 'Round win %', scope: 'profile', format: 'percent', partition: 'side' },
  { id: 12, name: 'career_side_adr', title: 'ADR', scope: 'profile', format: 'float1', partition: 'side' },
  { id: 13, name: 'career_side_kast', title: 'KAST%', scope: 'profile', format: 'percent', partition: 'side' },
  { id: 14, name: 'career_side_kd', title: 'K/D', scope: 'profile', format: 'float2', partition: 'side' },
  { id: 20, name: 'career_map_matches', title: 'Matches', scope: 'profile', format: 'int', partition: 'map' },
  { id: 22, name: 'career_map_adr', title: 'ADR', scope: 'profile', format: 'float1', partition: 'map' },
  { id: 23, name: 'career_map_win_pct', title: 'Win %', scope: 'profile', format: 'percent', partition: 'map' },
  { id: 30, name: 'career_weapon_kills', title: 'Weapon kills', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 31, name: 'career_weapon_damage', title: 'Weapon damage', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 32, name: 'career_weapon_headshots', title: 'Weapon headshots', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 33, name: 'career_weapon_hit_location', title: 'Weapon hit locations', scope: 'profile', format: 'percent', doc: 'hit share per weapon' },
  { id: 100, name: 'career_aim_engagements', title: 'Engagements', scope: 'profile', format: 'int', doc: '' },
  { id: 101, name: 'career_aim_ttd_ms', title: 'Time to damage', scope: 'profile', format: 'int', doc: '' },
  { id: 102, name: 'career_aim_ttk_ms', title: 'Time to kill', scope: 'profile', format: 'int', doc: '' },
  { id: 103, name: 'career_aim_ttfs_ms', title: 'Time to first shot', scope: 'profile', format: 'int', doc: '' },
  { id: 104, name: 'career_aim_crosshair_median_deg', title: 'Crosshair placement (median)', scope: 'profile', format: 'float1', doc: '' },
  { id: 105, name: 'career_aim_accuracy', title: 'Accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 106, name: 'career_aim_head_accuracy', title: 'Head accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 107, name: 'career_aim_spray_accuracy', title: 'Spray accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 175, name: 'career_aim_spotted_accuracy', title: 'Spotted accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 176, name: 'career_aim_spotted_head_accuracy', title: 'Spotted head accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 110, name: 'career_profile_window_mean_20', title: 'Mean over last 20 matches', scope: 'profile', format: 'float2', doc: '' },
  // P11 teammates and matchups (dim = partner or opponent steam id). The pair metrics
  // carry the catalog direction the schema's UPDATE at Open seeds (the diff tone reads it).
  { id: 120, name: 'career_teammate_win_with', title: 'Round win % with a teammate', scope: 'profile', format: 'percent', doc: 'with formula', direction: 'higher' },
  { id: 121, name: 'career_teammate_win_without', title: 'Round win % without a teammate', scope: 'profile', format: 'percent', doc: 'without formula' },
  { id: 183, name: 'career_teammate_match_win_with', title: 'Match win % with a teammate', scope: 'profile', format: 'percent', doc: 'match with formula', direction: 'higher' },
  { id: 184, name: 'career_teammate_match_win_without', title: 'Match win % without a teammate', scope: 'profile', format: 'percent', doc: 'match without formula' },
  { id: 125, name: 'career_teammate_matches', title: 'Matches together with a teammate', scope: 'profile', format: 'int', doc: 'matches doc' },
  { id: 122, name: 'career_matchup_kills', title: 'Kills of opponent', scope: 'profile', format: 'int', doc: 'kills doc' },
  { id: 123, name: 'career_matchup_deaths', title: 'Deaths to opponent', scope: 'profile', format: 'int', doc: 'deaths doc' },
  { id: 124, name: 'career_matchup_kd', title: 'Matchup K/D', scope: 'profile', format: 'float2', doc: 'kd doc' },
  { id: 126, name: 'career_matchup_matches', title: 'Matches against opponent', scope: 'profile', format: 'int', doc: 'matches doc' },
  { id: 127, name: 'career_opponent_win_with', title: 'Round win % against an opponent', scope: 'profile', format: 'percent', doc: 'opponent with formula', direction: 'higher' },
  { id: 128, name: 'career_opponent_win_without', title: 'Round win % without an opponent', scope: 'profile', format: 'percent', doc: 'opponent without formula' },
  { id: 185, name: 'career_opponent_match_win_with', title: 'Match win % against an opponent', scope: 'profile', format: 'percent', doc: 'match opponent with formula', direction: 'higher' },
  { id: 186, name: 'career_opponent_match_win_without', title: 'Match win % without an opponent', scope: 'profile', format: 'percent', doc: 'match opponent without formula' },
  // P13 records (all time, no partition; the value is the record).
  { id: 130, name: 'career_record_most_kills', title: 'Most kills in a match', scope: 'profile', format: 'int', doc: '' },
  { id: 131, name: 'career_record_highest_kd', title: 'Highest K/D in a match', scope: 'profile', format: 'float2', doc: '' },
  { id: 132, name: 'career_record_most_clutch_wins', title: 'Most clutch wins in a match', scope: 'profile', format: 'int', doc: '' },
  { id: 133, name: 'career_record_longest_win_streak', title: 'Longest win streak', scope: 'profile', format: 'int', doc: '' },
  { id: 134, name: 'career_record_opening_success', title: 'Highest opening success in a match', scope: 'profile', format: 'percent', doc: '' },
  // P13 match companions: value = the match id that sets each record (dim '').
  { id: 135, name: 'career_record_most_kills_match', title: 'Match: most kills', scope: 'profile', format: 'int', doc: '' },
  { id: 136, name: 'career_record_highest_kd_match', title: 'Match: highest K/D', scope: 'profile', format: 'int', doc: '' },
  { id: 137, name: 'career_record_most_clutch_wins_match', title: 'Match: most clutch wins', scope: 'profile', format: 'int', doc: '' },
  { id: 138, name: 'career_record_longest_win_streak_match', title: 'Match: longest win streak', scope: 'profile', format: 'int', doc: '' },
  { id: 139, name: 'career_record_opening_success_match', title: 'Match: highest opening success', scope: 'profile', format: 'int', doc: '' },
  // P4 openings: the career opener wins (profile), and the match-scope attempt and death rates.
  { id: 140, name: 'career_opener_wins', title: 'Opener wins', scope: 'profile', format: 'int', doc: 'opener doc' },
  { id: 141, name: 'match_opening_attempt_pct', title: 'Opening attempt %', scope: 'match', format: 'percent', doc: '' },
  { id: 142, name: 'match_opening_death_rate', title: 'Opening death %', scope: 'match', format: 'percent', doc: '' },
  // P5 clutches: the by-size situation count and win rate (profile, partition size).
  { id: 143, name: 'career_clutch_situations_by_size', title: 'Clutch situations by size', scope: 'profile', format: 'int', partition: 'size', doc: 'situations doc' },
  { id: 144, name: 'career_clutch_win_rate_by_size', title: 'Clutch win % by size', scope: 'profile', format: 'percent', partition: 'size', doc: 'win doc' },
  // P4 and P5 extension: the career opening rates (profile) and the losses by size (profile, partition size).
  { id: 145, name: 'career_opening_attempt_pct', title: 'Opening attempts %', scope: 'profile', format: 'percent', doc: '' },
  { id: 146, name: 'career_opening_death_rate', title: 'Opening deaths per round', scope: 'profile', format: 'percent', doc: '' },
  { id: 147, name: 'career_traded_opening_death_rate', title: 'Traded opening death %', scope: 'profile', format: 'percent', doc: '' },
  { id: 148, name: 'career_clutch_losses_by_size', title: 'Clutches lost by size', scope: 'profile', format: 'int', partition: 'size', doc: 'losses doc' },
  // P7 utility: the career utility metrics (profile scope, one value each).
  { id: 150, name: 'career_flash_success_rate', title: 'Flash success %', scope: 'profile', format: 'percent', doc: 'flash doc' },
  { id: 151, name: 'career_enemies_blinded_per_flash', title: 'Enemies blinded per flash', scope: 'profile', format: 'float2', doc: '' },
  { id: 152, name: 'career_enemy_blind_time_per_flash', title: 'Enemy blind time per flash', scope: 'profile', format: 'float2', doc: '' },
  { id: 153, name: 'career_blind_kills', title: 'Blind kills', scope: 'profile', format: 'int', doc: '' },
  { id: 154, name: 'career_flash_assists', title: 'Flash assists', scope: 'profile', format: 'int', doc: '' },
  { id: 155, name: 'career_self_flashes', title: 'Self-flashes', scope: 'profile', format: 'int', doc: '' },
  { id: 182, name: 'career_team_flash_rate', title: 'Team flash rate', scope: 'profile', format: 'float2', doc: '' },
  { id: 292, name: 'career_avg_enemies_flashed', title: 'Avg enemies flashed', scope: 'profile', format: 'float1', doc: '' },
  { id: 300, name: 'career_avg_flash_assists', title: 'Average flash assists', scope: 'profile', format: 'float1', doc: '' },
  { id: 293, name: 'career_avg_util_damage', title: 'Avg util damage', scope: 'profile', format: 'float1', doc: '' },
  { id: 156, name: 'career_he_damage_per_he', title: 'HE damage per HE', scope: 'profile', format: 'float1', doc: '' },
  { id: 157, name: 'career_utility_damage_per_round', title: 'Utility damage per round', scope: 'profile', format: 'float1', doc: '' },
  { id: 158, name: 'career_unused_utility_per_round', title: 'Unused utility per round', scope: 'profile', format: 'currency', doc: '' },
  { id: 159, name: 'career_flashes_thrown', title: 'Flashes thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 160, name: 'career_smokes_thrown', title: 'Smokes thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 161, name: 'career_he_thrown', title: 'HE thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 162, name: 'career_molotovs_thrown', title: 'Fire thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 163, name: 'career_decoys_thrown', title: 'Decoys thrown', scope: 'profile', format: 'int', doc: '' },
  // P3 style: the share and frequency rows (opening attempts is id 145, read by P4).
  { id: 164, name: 'career_trade_involvement_per_round', title: 'Trade involvement per round', scope: 'profile', format: 'float2', doc: '' },
  { id: 173, name: 'career_trade_rate', title: 'Trade %', scope: 'profile', format: 'percent', doc: '' },
  { id: 177, name: 'career_trade_opps', title: 'Trade opportunities', scope: 'profile', format: 'int', doc: '' },
  { id: 178, name: 'career_trade_kills', title: 'Trade kills', scope: 'profile', format: 'int', doc: '' },
  { id: 179, name: 'career_trade_attempt_rate', title: 'Trade attempt %', scope: 'profile', format: 'percent', doc: '' },
  { id: 180, name: 'career_traded_deaths', title: 'Traded deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 181, name: 'career_trade_rate_deaths', title: 'Traded-death %', scope: 'profile', format: 'percent', doc: '' },
  { id: 165, name: 'career_trade_kill_share', title: 'Trade-kill share', scope: 'profile', format: 'percent', doc: '' },
  { id: 166, name: 'career_utility_enabled_kill_share', title: 'Utility-enabled kill share', scope: 'profile', format: 'percent', doc: '' },
  { id: 167, name: 'career_damage_share', title: 'Damage share', scope: 'profile', format: 'percent', doc: '' },
  { id: 168, name: 'career_assist_share', title: 'Assist share', scope: 'profile', format: 'percent', doc: '' },
  // P4 openings by side: the career opening attempts partitioned by side (dim = ct or t).
  { id: 169, name: 'career_opening_attempts_by_side', title: 'Career opening attempts by side', scope: 'profile', format: 'int', partition: 'side', doc: 'attempts by side doc' },
  // P6 economy: the round win rate per buy class (profile scope, dim = class).
  { id: 170, name: 'career_buy_class_win_rate', title: 'Round win % by buy class', scope: 'profile', format: 'percent', partition: 'class', doc: 'buy class doc' },
  { id: 171, name: 'career_buy_class_rounds', title: 'Rounds by buy class', scope: 'profile', format: 'int', partition: 'class', doc: 'buy class rounds doc' },
  { id: 172, name: 'career_buy_class_avg_equip', title: 'Average equipment by buy class', scope: 'profile', format: 'currency', partition: 'class', doc: 'buy class equip doc' },
  // P6 economy roles: the round win rate and rounds by favourite, underdog and even (dim = role).
  { id: 301, name: 'career_role_win_rate', title: 'Round win % by favourite, underdog and even', scope: 'profile', format: 'percent', partition: 'role', doc: 'role win doc' },
  { id: 302, name: 'career_role_rounds', title: 'Rounds by favourite, underdog and even', scope: 'profile', format: 'int', partition: 'role', doc: 'role rounds doc' },
  // Surfaced metrics (PV-01 seeds): one definition each, the formats the stored catalog carries.
  { id: 230, name: 'career_side_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', partition: 'side', doc: 'side kpr doc' },
  { id: 231, name: 'career_side_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', partition: 'side', doc: 'side dpr doc' },
  { id: 232, name: 'career_side_apr', title: 'Assists per round', scope: 'profile', format: 'float2', partition: 'side', doc: '' },
  { id: 233, name: 'career_side_plus_minus', title: 'Plus-minus by side', scope: 'profile', format: 'int', partition: 'side', doc: '' },
  { id: 234, name: 'career_aim_crosshair_spread_deg', title: 'Crosshair placement (spread)', scope: 'profile', format: 'float1', doc: '' },
  { id: 235, name: 'career_counter_strafe_rate', title: 'Counter-strafing %', scope: 'profile', format: 'percent', doc: 'counter doc' },
  { id: 236, name: 'career_aim_ttd_ms_by_weapon', title: 'Time to damage by weapon', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 237, name: 'career_aim_ttk_ms_by_weapon', title: 'Time to kill by weapon', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 238, name: 'career_weapon_shots', title: 'Weapon shots', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 239, name: 'career_weapon_hits', title: 'Weapon hits', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 240, name: 'career_weapon_accuracy', title: 'Weapon accuracy', scope: 'profile', format: 'percent', partition: 'weapon', doc: '' },
  { id: 241, name: 'career_weapon_hs_pct', title: 'Weapon headshot %', scope: 'profile', format: 'percent', partition: 'weapon', doc: '' },
  { id: 242, name: 'career_opening_deaths_by_side', title: 'Career opening deaths by side', scope: 'profile', format: 'int', partition: 'side', doc: '' },
  { id: 243, name: 'career_apr', title: 'Assists per round', scope: 'profile', format: 'float2', doc: 'apr doc' },
  { id: 244, name: 'match_flashed_times', title: 'Times flashed', scope: 'profile', format: 'int', doc: '' },
  { id: 245, name: 'career_unused_utility_value_per_death', title: 'Unused utility per death', scope: 'profile', format: 'currency', doc: '' },
  { id: 246, name: 'match_untraded_deaths', title: 'Untraded deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 249, name: 'match_rounds_with_assist', title: 'Assist rounds', scope: 'profile', format: 'int', doc: '' },
  { id: 253, name: 'career_map_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 254, name: 'career_map_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 255, name: 'career_map_apr', title: 'Assists per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 256, name: 'career_map_kd', title: 'K/D', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 257, name: 'career_zone_kills', title: 'Zone kills', scope: 'profile', format: 'int', doc: '' },
  { id: 258, name: 'career_zone_deaths', title: 'Zone deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 290, name: 'career_zone_kd', title: 'Zone K/D', scope: 'profile', format: 'float2', doc: '' },
  { id: 291, name: 'career_zone_share', title: 'Zone share of events', scope: 'profile', format: 'percent', doc: '' },
  { id: 259, name: 'career_eco_force_win_rate', title: 'Eco and force win %', scope: 'profile', format: 'percent', doc: '' },
];

// Career rows (match_id 0) for both players; the panels see only the bound
// player's rows, because metric() filters by subject. Player B's rows would
// show up in A's cards if the context were ignored.
const CAREER = [
  { metricId: 82, subjectKey: A, dim: '', value: 2, valueKey: '', n: 2 },
  { metricId: 82, subjectKey: B, dim: '', value: 9, valueKey: '', n: 9 },
  { metricId: 83, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 2 },
  { metricId: 84, subjectKey: A, dim: '', value: 37.2, valueKey: '', n: 2 },
  { metricId: 84, subjectKey: B, dim: '', value: 80, valueKey: '', n: 9 },
  // P1 cells: KPR, DPR, KAST, openings and clutches for A (clutch win rate NULL).
  { metricId: 86, subjectKey: A, dim: '', value: 0.75, valueKey: '', n: 2 },
  { metricId: 87, subjectKey: A, dim: '', value: 0.62, valueKey: '', n: 2 },
  { metricId: 88, subjectKey: A, dim: '', value: 0.7, valueKey: '', n: 2 },
  { metricId: 89, subjectKey: A, dim: '', value: 0.4, valueKey: '', n: 5 },
  { metricId: 90, subjectKey: A, dim: '', value: 5, valueKey: '', n: 5 },
  { metricId: 91, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 92, subjectKey: A, dim: '', value: 0, valueKey: '', n: 0 },
  // ADR spread (DESIGN 4.13) for A: the stored sigma and its share of the mean.
  { metricId: 93, subjectKey: A, dim: '', value: 2.5, valueKey: '', n: 2 },
  { metricId: 94, subjectKey: A, dim: '', value: 0.125, valueKey: '', n: 2 },
  // Sides: CT has a fresh row for every seed; T has a NULL K/D (ruling 23).
  { metricId: 10, subjectKey: A, dim: 'ct', value: 10, valueKey: '', n: 10 },
  { metricId: 10, subjectKey: A, dim: 't', value: 12, valueKey: '', n: 12 },
  { metricId: 11, subjectKey: A, dim: 'ct', value: 0.25, valueKey: '', n: 10 },
  { metricId: 11, subjectKey: A, dim: 't', value: 0.5, valueKey: '', n: 12 },
  { metricId: 12, subjectKey: A, dim: 'ct', value: 41, valueKey: '', n: 10 },
  { metricId: 12, subjectKey: A, dim: 't', value: 39, valueKey: '', n: 12 },
  { metricId: 13, subjectKey: A, dim: 'ct', value: 0.6, valueKey: '', n: 10 },
  { metricId: 13, subjectKey: A, dim: 't', value: 0.55, valueKey: '', n: 12 },
  { metricId: 14, subjectKey: A, dim: 'ct', value: 1.25, valueKey: '', n: 10 },
  { metricId: 14, subjectKey: A, dim: 't', value: null, valueKey: '', n: 12 },
  { metricId: 10, subjectKey: B, dim: 'ct', value: 99, valueKey: '', n: 99 },
  // Maps: de_mirage has a row, de_cache has a ZERO ADR (a real zero, not a NULL).
  { metricId: 20, subjectKey: A, dim: 'de_mirage', value: 2, valueKey: '', n: 2 },
  { metricId: 20, subjectKey: A, dim: 'de_cache', value: 1, valueKey: '', n: 1 },
  { metricId: 21, subjectKey: A, dim: 'de_mirage', value: 1, valueKey: '', n: 2 },
  { metricId: 21, subjectKey: A, dim: 'de_cache', value: 0, valueKey: '', n: 1 },
  { metricId: 22, subjectKey: A, dim: 'de_mirage', value: 38.5, valueKey: '', n: 2 },
  { metricId: 22, subjectKey: A, dim: 'de_cache', value: 0, valueKey: '', n: 1 },
  { metricId: 23, subjectKey: A, dim: 'de_mirage', value: 0.5, valueKey: '', n: 2 },
  { metricId: 23, subjectKey: A, dim: 'de_cache', value: 0, valueKey: '', n: 1 },
  // Weapons: the AWP's damage is NULL (a dash), its kills are 5.
  { metricId: 30, subjectKey: A, dim: 'ak47', value: 30, valueKey: '', n: 30 },
  { metricId: 31, subjectKey: A, dim: 'ak47', value: 4200, valueKey: '', n: 30 },
  { metricId: 32, subjectKey: A, dim: 'ak47', value: 12, valueKey: '', n: 30 },
  { metricId: 30, subjectKey: A, dim: 'awp', value: 5, valueKey: '', n: 5 },
  { metricId: 31, subjectKey: A, dim: 'awp', value: null, valueKey: '', n: 5 },
  { metricId: 32, subjectKey: A, dim: 'awp', value: 2, valueKey: '', n: 5 },
  // Hit locations (share per weapon and group): ak47 has Head and Chest; awp has Head only.
  { metricId: 33, subjectKey: A, dim: 'ak47 · Head', value: 0.25, valueKey: '', n: 30 },
  { metricId: 33, subjectKey: A, dim: 'ak47 · Chest', value: 0.75, valueKey: '', n: 30 },
  { metricId: 33, subjectKey: A, dim: 'awp · Head', value: 0.5, valueKey: '', n: 5 },
  // Aim (P8): the aim_* values for players A and B.
  { metricId: 100, subjectKey: A, dim: '', value: 12, valueKey: '', n: 12 },
  { metricId: 101, subjectKey: A, dim: '', value: 350, valueKey: '', n: 9 },
  { metricId: 102, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 103, subjectKey: A, dim: '', value: 412, valueKey: '', n: 9 },
  { metricId: 104, subjectKey: A, dim: '', value: 3.5, valueKey: '', n: 12 },
  { metricId: 105, subjectKey: A, dim: '', value: 0.25, valueKey: '', n: 12 },
  { metricId: 106, subjectKey: A, dim: '', value: 0.4, valueKey: '', n: 12 },
  { metricId: 107, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 175, subjectKey: A, dim: '', value: 0.2, valueKey: '', n: 10 },
  { metricId: 176, subjectKey: A, dim: '', value: 0.1, valueKey: '', n: 10 },
  { metricId: 100, subjectKey: B, dim: '', value: 3, valueKey: '', n: 3 },
  // P3 style: player A has every row but the utility-enabled share (absent: the dash), and
  // a real zero assist share; player B has other values and no opening attempts row.
  { metricId: 164, subjectKey: A, dim: '', value: 0.8, valueKey: '', n: 9 },
  { metricId: 173, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 9 },
  { metricId: 177, subjectKey: A, dim: '', value: 40, valueKey: '', n: 9 },
  { metricId: 178, subjectKey: A, dim: '', value: 12, valueKey: '', n: 9 },
  { metricId: 179, subjectKey: A, dim: '', value: 0.6, valueKey: '', n: 9 },
  { metricId: 180, subjectKey: A, dim: '', value: 5, valueKey: '', n: 9 },
  { metricId: 181, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 165, subjectKey: A, dim: '', value: 0.3, valueKey: '', n: 9 },
  { metricId: 167, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 9 },
  { metricId: 168, subjectKey: A, dim: '', value: 0, valueKey: '', n: 9 },
  { metricId: 164, subjectKey: B, dim: '', value: 2, valueKey: '', n: 9 },
  { metricId: 165, subjectKey: B, dim: '', value: 0.9, valueKey: '', n: 9 },
  { metricId: 166, subjectKey: B, dim: '', value: 0.6, valueKey: '', n: 9 },
  { metricId: 167, subjectKey: B, dim: '', value: 0.7, valueKey: '', n: 9 },
  { metricId: 168, subjectKey: B, dim: '', value: 0.1, valueKey: '', n: 9 },
  // P6 economy: player A has pistol, eco and full (no force row); player B has force.
  { metricId: 170, subjectKey: A, dim: 'pistol', value: 0.5, valueKey: '', n: 2 },
  { metricId: 170, subjectKey: A, dim: 'eco', value: 0.4, valueKey: '', n: 5 },
  { metricId: 170, subjectKey: A, dim: 'full', value: 0.75, valueKey: '', n: 8 },
  { metricId: 170, subjectKey: B, dim: 'force', value: 0.1, valueKey: '', n: 4 },
  // P6 economy counts and equipment: player A's rounds per class and average equipment; B's force.
  { metricId: 171, subjectKey: A, dim: 'pistol', value: 2, valueKey: '', n: 2 },
  { metricId: 171, subjectKey: A, dim: 'eco', value: 5, valueKey: '', n: 5 },
  { metricId: 171, subjectKey: A, dim: 'full', value: 8, valueKey: '', n: 8 },
  { metricId: 171, subjectKey: B, dim: 'force', value: 4, valueKey: '', n: 4 },
  { metricId: 172, subjectKey: A, dim: 'pistol', value: 700, valueKey: '', n: 2 },
  { metricId: 172, subjectKey: A, dim: 'eco', value: 1000, valueKey: '', n: 5 },
  { metricId: 172, subjectKey: A, dim: 'full', value: 3000, valueKey: '', n: 8 },
  { metricId: 172, subjectKey: B, dim: 'force', value: 2200, valueKey: '', n: 4 },
  // P6 economy roles: player A has favourite and underdog rounds, no even row (the dash).
  { metricId: 301, subjectKey: A, dim: 'favorite', value: 0.5, valueKey: '', n: 4 },
  { metricId: 301, subjectKey: A, dim: 'underdog', value: 0.25, valueKey: '', n: 4 },
  { metricId: 302, subjectKey: A, dim: 'favorite', value: 4, valueKey: '', n: 4 },
  { metricId: 302, subjectKey: A, dim: 'underdog', value: 4, valueKey: '', n: 4 },
  // Surfaced metrics: player A's stored values for the new panel cells (B has none).
  { metricId: 230, subjectKey: A, dim: 'ct', value: 0.8, valueKey: '', n: 10 },
  { metricId: 230, subjectKey: A, dim: 't', value: 0.6, valueKey: '', n: 12 },
  { metricId: 231, subjectKey: A, dim: 'ct', value: 0.5, valueKey: '', n: 10 },
  { metricId: 231, subjectKey: A, dim: 't', value: 0.7, valueKey: '', n: 12 },
  { metricId: 232, subjectKey: A, dim: 'ct', value: 0.2, valueKey: '', n: 10 },
  { metricId: 232, subjectKey: A, dim: 't', value: 0.1, valueKey: '', n: 12 },
  { metricId: 233, subjectKey: A, dim: 'ct', value: 3, valueKey: '', n: 10 },
  { metricId: 233, subjectKey: A, dim: 't', value: -2, valueKey: '', n: 12 },
  { metricId: 234, subjectKey: A, dim: '', value: 1.8, valueKey: '', n: 12 },
  { metricId: 235, subjectKey: A, dim: '', value: 0.6, valueKey: '', n: 40 },
  { metricId: 236, subjectKey: A, dim: 'ak47', value: 310, valueKey: '', n: 20 },
  { metricId: 237, subjectKey: A, dim: 'ak47', value: 420, valueKey: '', n: 20 },
  // The World pseudo-weapon: a stored weapon row for it must never become a
  // table row (isWorldWeapon) — the fixture carries one to pin the filter.
  { metricId: 30, subjectKey: A, dim: 'World', value: 0, valueKey: '', n: 1 },
  { metricId: 236, subjectKey: A, dim: 'World', value: 999, valueKey: '', n: 1 },
  { metricId: 237, subjectKey: A, dim: 'World', value: 999, valueKey: '', n: 1 },
  { metricId: 238, subjectKey: A, dim: 'ak47', value: 120, valueKey: '', n: 30 },
  { metricId: 238, subjectKey: A, dim: 'awp', value: 30, valueKey: '', n: 5 },
  { metricId: 239, subjectKey: A, dim: 'ak47', value: 50, valueKey: '', n: 30 },
  { metricId: 239, subjectKey: A, dim: 'awp', value: 12, valueKey: '', n: 5 },
  { metricId: 240, subjectKey: A, dim: 'ak47', value: 0.4, valueKey: '', n: 30 },
  { metricId: 240, subjectKey: A, dim: 'awp', value: null, valueKey: '', n: 0 },
  { metricId: 241, subjectKey: A, dim: 'ak47', value: 0.24, valueKey: '', n: 30 },
  { metricId: 241, subjectKey: A, dim: 'awp', value: 0.1, valueKey: '', n: 5 },
  { metricId: 242, subjectKey: A, dim: 'ct', value: 4, valueKey: '', n: 10 },
  { metricId: 242, subjectKey: A, dim: 't', value: 6, valueKey: '', n: 12 },
  { metricId: 243, subjectKey: A, dim: '', value: 0.35, valueKey: '', n: 9 },
  { metricId: 244, subjectKey: A, dim: '', value: 22, valueKey: '', n: 9 },
  { metricId: 245, subjectKey: A, dim: '', value: 45, valueKey: '', n: 9 },
  { metricId: 246, subjectKey: A, dim: '', value: 7, valueKey: '', n: 9 },
  { metricId: 249, subjectKey: A, dim: '', value: 40, valueKey: '', n: 9 },
  { metricId: 250, subjectKey: A, dim: '', value: 1.8, valueKey: '', n: 9 },
  { metricId: 251, subjectKey: A, dim: '', value: 45, valueKey: '', n: 9 },
  { metricId: 252, subjectKey: A, dim: '', value: 2100, valueKey: '', n: 9 },
  { metricId: 253, subjectKey: A, dim: 'de_mirage', value: 0.7, valueKey: '', n: 2 },
  { metricId: 254, subjectKey: A, dim: 'de_mirage', value: 0.6, valueKey: '', n: 2 },
  { metricId: 255, subjectKey: A, dim: 'de_mirage', value: 0.3, valueKey: '', n: 2 },
  { metricId: 256, subjectKey: A, dim: 'de_mirage', value: 1.2, valueKey: '', n: 2 },
  { metricId: 257, subjectKey: A, dim: 'A site', value: 14, valueKey: '', n: 9 },
  { metricId: 257, subjectKey: A, dim: 'B site', value: 6, valueKey: '', n: 9 },
  { metricId: 258, subjectKey: A, dim: 'A site', value: 9, valueKey: '', n: 9 },
  { metricId: 258, subjectKey: A, dim: 'B site', value: 2, valueKey: '', n: 9 },
  { metricId: 259, subjectKey: A, dim: '', value: 0.3, valueKey: '', n: 4 },
  // Window means (G): one row per sparkline metric except the clutch metric, which has none.
  ...['match_kpr', 'match_dpr', 'match_kd', 'match_adr', 'match_won', 'match_kast', 'match_opening_success_rate'].map((dim) => ({
    metricId: 110, subjectKey: A, dim, value: 14.5, valueKey: '', n: 20,
  })),
];

// Match rows for the history: player A's stored per-match values.
const MATCH_ROWS = {
  1: [
    { metricId: 3, subjectKey: A, dim: '', value: 17, valueKey: '', n: 1 },
    { metricId: 4, subjectKey: A, dim: '', value: 4, valueKey: '', n: 1 },
    { metricId: 5, subjectKey: A, dim: '', value: 2, valueKey: '', n: 1 },
    { metricId: 1, subjectKey: A, dim: '', value: 40.5, valueKey: '', n: 1 },
    { metricId: 8, subjectKey: A, dim: '', value: 4.25, valueKey: '', n: 1 },
    { metricId: 2, subjectKey: A, dim: '', value: 0.7, valueKey: '', n: 1 },
    { metricId: 141, subjectKey: A, dim: '', value: 0.25, valueKey: '', n: 1 },
    { metricId: 15, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 1 },
    { metricId: 142, subjectKey: A, dim: '', value: 0.25, valueKey: '', n: 1 },
  ],
  2: [
    { metricId: 3, subjectKey: A, dim: '', value: 3, valueKey: '', n: 1 },
    { metricId: 4, subjectKey: A, dim: '', value: 9, valueKey: '', n: 1 },
    { metricId: 1, subjectKey: A, dim: '', value: 35, valueKey: '', n: 1 },
    { metricId: 2, subjectKey: A, dim: '', value: 0.6, valueKey: '', n: 1 },
    { metricId: 141, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 1 },
    { metricId: 142, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 1 },
  ],
};

// Compute states: everything fresh, except K/D, which is BEHIND with no rows
// (a behind metric with stored rows reads as fresh; no rows is the chip).
const STATES = DEFS.map((d) => ({ metricId: d.id, state: d.id === 85 ? 'behind' : 'fresh', error: '' }));

// The series read (GetCareerTrend) answers every metric with this series: the
// P2 trend's two matches by default, and the 25-match series for section G.
const TREND_2 = [
  { matchId: 1, seq: 0, value: 35, patch: 14089, extractedAt: '2025-07-28T09:00:00Z' },
  { matchId: 2, seq: 1, value: 40, patch: 14113, extractedAt: '2026-03-01T10:00:00Z' },
];
const TREND_25 = Array.from({ length: 25 }, (_, i) => ({
  matchId: i + 1,
  seq: i,
  value: i,
  patch: 14089,
  extractedAt: `2026-03-${String(i + 1).padStart(2, '0')}T10:00:00Z`,
}));
let trendSeries = TREND_2;

// P11 and P13 rows. Partners and opponents are listed by name from ListPlayers; a
// partner with only one side of the split has no row on the other side.
const P_BEA = '76561198000000011';
const P_CAL = '76561198000000012';
const P_DEE = '76561198000000013';
const P_ELI = '76561198000000014';
const O_FOX = '76561198000000021';
const O_GUS = '76561198000000022';
const EXTRA = [
  { metricId: 183, subjectKey: A, dim: P_BEA, value: 0.6, valueKey: '', n: 10 },
  { metricId: 184, subjectKey: A, dim: P_BEA, value: 0.5, valueKey: '', n: 10 },
  { metricId: 183, subjectKey: A, dim: P_CAL, value: 0.4, valueKey: '', n: 8 },
  { metricId: 184, subjectKey: A, dim: P_CAL, value: 0.7, valueKey: '', n: 8 },
  { metricId: 183, subjectKey: A, dim: P_DEE, value: 0.5, valueKey: '', n: 4 },
  { metricId: 184, subjectKey: A, dim: P_ELI, value: 0.45, valueKey: '', n: 4 },
  { metricId: 125, subjectKey: A, dim: P_BEA, value: 10, valueKey: '', n: 10 },
  { metricId: 125, subjectKey: A, dim: P_CAL, value: 8, valueKey: '', n: 8 },
  { metricId: 125, subjectKey: A, dim: P_DEE, value: 4, valueKey: '', n: 4 },
  { metricId: 125, subjectKey: A, dim: P_ELI, value: 4, valueKey: '', n: 4 },
  { metricId: 122, subjectKey: A, dim: O_FOX, value: 5, valueKey: '', n: 3 },
  { metricId: 123, subjectKey: A, dim: O_FOX, value: 2, valueKey: '', n: 3 },
  { metricId: 124, subjectKey: A, dim: O_FOX, value: 2.5, valueKey: '', n: 3 },
  { metricId: 122, subjectKey: A, dim: O_GUS, value: 3, valueKey: '', n: 2 },
  { metricId: 123, subjectKey: A, dim: O_GUS, value: 6, valueKey: '', n: 2 },
  { metricId: 124, subjectKey: A, dim: O_GUS, value: 0.5, valueKey: '', n: 2 },
  { metricId: 126, subjectKey: A, dim: O_FOX, value: 3, valueKey: '', n: 3 },
  { metricId: 126, subjectKey: A, dim: O_GUS, value: 2, valueKey: '', n: 2 },
  { metricId: 185, subjectKey: A, dim: O_FOX, value: 0.6, valueKey: '', n: 3 },
  { metricId: 186, subjectKey: A, dim: O_FOX, value: 0.5, valueKey: '', n: 3 },
  { metricId: 185, subjectKey: A, dim: O_GUS, value: 0.2, valueKey: '', n: 2 },
  { metricId: 186, subjectKey: A, dim: O_GUS, value: 0.7, valueKey: '', n: 2 },
  // Records for A; B has its own most-kills record only.
  { metricId: 130, subjectKey: A, dim: '', value: 17, valueKey: '', n: 40 },
  { metricId: 131, subjectKey: A, dim: '', value: 3.5, valueKey: '', n: 40 },
  { metricId: 132, subjectKey: A, dim: '', value: 4, valueKey: '', n: 40 },
  { metricId: 133, subjectKey: A, dim: '', value: 9, valueKey: '', n: 40 },
  { metricId: 134, subjectKey: A, dim: '', value: 0.6, valueKey: '', n: 40 },
  { metricId: 130, subjectKey: B, dim: '', value: 40, valueKey: '', n: 9 },
  { metricId: 135, subjectKey: A, dim: '', value: 7, valueKey: '', n: 40 },
  { metricId: 136, subjectKey: A, dim: '', value: 8, valueKey: '', n: 40 },
  { metricId: 137, subjectKey: A, dim: '', value: 9, valueKey: '', n: 40 },
  { metricId: 138, subjectKey: A, dim: '', value: 10, valueKey: '', n: 40 },
  { metricId: 139, subjectKey: A, dim: '', value: 11, valueKey: '', n: 40 },
  { metricId: 135, subjectKey: B, dim: '', value: 12, valueKey: '', n: 9 },
  // P4 and P5 career values for A: opener wins; situations by size (1 to 4; 5 has no row,
  // 3 has a zero count and a NULL rate); the win rates of the sizes with situations.
  { metricId: 140, subjectKey: A, dim: '', value: 2, valueKey: '', n: 5 },
  { metricId: 143, subjectKey: A, dim: '1', value: 7, valueKey: '', n: 7 },
  { metricId: 143, subjectKey: A, dim: '2', value: 3, valueKey: '', n: 3 },
  { metricId: 143, subjectKey: A, dim: '3', value: 0, valueKey: '', n: 0 },
  { metricId: 143, subjectKey: A, dim: '4', value: 1, valueKey: '', n: 1 },
  { metricId: 144, subjectKey: A, dim: '1', value: 4 / 7, valueKey: '', n: 7 },
  { metricId: 144, subjectKey: A, dim: '2', value: 1 / 3, valueKey: '', n: 3 },
  { metricId: 144, subjectKey: A, dim: '3', value: null, valueKey: '', n: 0 },
  { metricId: 144, subjectKey: A, dim: '4', value: 1, valueKey: '', n: 1 },
  // The openings rates for A (1/3 is a stored fraction shown as 33.3%); the losses by size are
  // stored values, read as they are: 1v1 has 2 losses (7 situations, 4 wins, so a derived
  // count would read 3). 1v5 has no row.
  { metricId: 145, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 5 },
  { metricId: 146, subjectKey: A, dim: '', value: 0.25, valueKey: '', n: 5 },
  // The career opening attempts by side for A: CT has a row (3), T has no row (the dash).
  { metricId: 169, subjectKey: A, dim: 'ct', value: 3, valueKey: '', n: 3 },
  { metricId: 147, subjectKey: A, dim: '', value: 1 / 3, valueKey: '', n: 3 },
  { metricId: 148, subjectKey: A, dim: '1', value: 2, valueKey: '', n: 7 },
  { metricId: 148, subjectKey: A, dim: '2', value: 2, valueKey: '', n: 3 },
  { metricId: 148, subjectKey: A, dim: '3', value: 0, valueKey: '', n: 0 },
  { metricId: 148, subjectKey: A, dim: '4', value: 0, valueKey: '', n: 1 },
  // P7 utility for A: 154 (flash assists) has no row (the dash); 157 is a NULL value (the dash);
  // 161 (HE thrown) has no row; 155 is a real zero. B has flashes thrown only (99), never shown for A.
  { metricId: 150, subjectKey: A, dim: '', value: 0.5, valueKey: '', n: 8 },
  { metricId: 151, subjectKey: A, dim: '', value: 1.5, valueKey: '', n: 8 },
  { metricId: 152, subjectKey: A, dim: '', value: 0.75, valueKey: '', n: 8 },
  { metricId: 153, subjectKey: A, dim: '', value: 2, valueKey: '', n: 8 },
  { metricId: 182, subjectKey: A, dim: '', value: 0, valueKey: '', n: 8 },
  { metricId: 292, subjectKey: A, dim: '', value: 1.5, valueKey: '', n: 8 },
  { metricId: 300, subjectKey: A, dim: '', value: 2.5, valueKey: '', n: 8 },
  { metricId: 293, subjectKey: A, dim: '', value: 22.5, valueKey: '', n: 8 },
  { metricId: 156, subjectKey: A, dim: '', value: 12.5, valueKey: '', n: 8 },
  { metricId: 157, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 158, subjectKey: A, dim: '', value: 3.2, valueKey: '', n: 8 },
  { metricId: 159, subjectKey: A, dim: '', value: 40, valueKey: '', n: 8 },
  { metricId: 160, subjectKey: A, dim: '', value: 12, valueKey: '', n: 8 },
  { metricId: 162, subjectKey: A, dim: '', value: 6, valueKey: '', n: 8 },
  { metricId: 163, subjectKey: A, dim: '', value: 9, valueKey: '', n: 8 },
  // Utility surfaced in P-V: the HE thrown, the self-flashes, the times flashed and the unused value per death.
  { metricId: 161, subjectKey: A, dim: '', value: 4, valueKey: '', n: 8 },
  { metricId: 155, subjectKey: A, dim: '', value: 3, valueKey: '', n: 8 },
  { metricId: 244, subjectKey: A, dim: '', value: 22, valueKey: '', n: 9 },
  { metricId: 245, subjectKey: A, dim: '', value: 45, valueKey: '', n: 9 },
  { metricId: 159, subjectKey: B, dim: '', value: 99, valueKey: '', n: 9 },
  // Q. the career zone rows are partitioned by 'map|zone': de_mirage and de_dust2 both have an
  // 'A Site' zone with different values; the table of one selected map never shows the other's.
  { metricId: 290, subjectKey: A, dim: 'de_mirage|A Site', value: 1.5, valueKey: '', n: 4 },
  { metricId: 290, subjectKey: A, dim: 'de_mirage|Mid', value: 0.75, valueKey: '', n: 4 },
  { metricId: 290, subjectKey: A, dim: 'de_dust2|A Site', value: 0.5, valueKey: '', n: 4 },
  { metricId: 290, subjectKey: B, dim: 'de_mirage|A Site', value: 3, valueKey: '', n: 4 },
  { metricId: 291, subjectKey: A, dim: 'de_mirage|A Site', value: 0.25, valueKey: '', n: 4 },
  { metricId: 291, subjectKey: A, dim: 'de_mirage|Mid', value: 0.4, valueKey: '', n: 4 },
  { metricId: 291, subjectKey: A, dim: 'de_dust2|A Site', value: 0.6, valueKey: '', n: 4 },
  { metricId: 291, subjectKey: B, dim: 'de_mirage|A Site', value: 0.9, valueKey: '', n: 4 },
];

function script() {
  bindings.MetricsService.ListMetrics = () => Promise.resolve(DEFS);
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) =>
    Promise.resolve([...CAREER, ...EXTRA].filter((r) => ids.includes(r.metricId)));
  // The drainer reads players and states in one batch call per pass (services.js player and state; one entry per
  // requested steam id and metric id, one per requested unit). These bridges answer the batch from the single-read
  // scripts above, as profiles.dom.mjs does, so a held single read still gates the views.
  bindings.MetricsService.GetMetricValuesForPlayerBatch = async (steamIDs, ids) => {
    const out = [];
    for (const steamId of steamIDs) {
      const rows = (await bindings.MetricsService.GetMetricValuesForPlayer(steamId, ids)) || [];
      for (const metricId of ids) {
        out.push({ steamId, metricId, values: rows.filter((r) => r.metricId === metricId && (r.subjectKey ?? steamId) === steamId), error: '' });
      }
    }
    return out;
  };
  bindings.MetricsService.GetMetricStatesBatch = async (units) => {
    const out = [];
    for (const u of units) {
      const states = (await bindings.MetricsService.GetMetricComputeState(u.scope, u.id)) || [];
      out.push({ scope: u.scope, id: String(u.id), states });
    }
    return out;
  };
  bindings.MetricsService.GetMetricValuesForMatch = (matchId, ids) =>
    Promise.resolve((MATCH_ROWS[matchId] || []).filter((r) => ids.includes(r.metricId)).map((r) => ({ ...r, matchId })));
  bindings.MetricsService.GetMetricComputeState = () => Promise.resolve(STATES);
  // History reads every match's stored values in ONE series read (S13); it is
  // scripted from the same match rows, so both reads agree.
  bindings.MetricsService.GetMetricSeries = (steam, ids) =>
    Promise.resolve(
      Object.entries(MATCH_ROWS).flatMap(([mid, rows]) =>
        rows.filter((r) => ids.includes(r.metricId)).map((r) => ({ metricId: r.metricId, matchId: Number(mid), value: r.value, n: r.n })),
      ),
    );
  bindings.ProfileService.GetProfile = (sid) =>
    Promise.resolve({
      steamId: sid,
      name: sid === A ? 'amy' : 'zoe',
      wins: sid === A ? 1 : 4,
      history: [
        { matchId: 1, extractedAt: '2026-03-03T10:00:00Z', map: 'de_mirage', ctName: 'alpha', tName: 'beta', win: true, side: 'ct', scoreCT: 13, scoreT: 8, startSide: 'ct', adr: 40, kastPct: 70 },
        { matchId: 2, extractedAt: '2026-03-01T10:00:00Z', map: 'de_cache', ctName: 'alpha', tName: 'beta', win: false, side: 't', scoreCT: 13, scoreT: 10, startSide: 't', adr: 35, kastPct: 60 },
      ],
    });
  bindings.ProfileService.GetCareerTrend = () => Promise.resolve(trendSeries);
  invalidate();
}

// --- checks -------------------------------------------------------------------
let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const ctx = (steamId) => ({ matchId: null, steamId, round: null });
const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const clickEl = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
const tick = () => new Promise((r) => setTimeout(r, 0));
// A player read is one batch call per drain pass (metricvaluedrainer.js runPlayers: its metric ids in chunks of
// BATCH_CHUNK), and a career cell also waits on its state read, which the drainer issues after that pass. So the
// held calls release in the order they are issued, each followed by a settle, rather than one read at a time.
const releaseInOrder = async (held) => {
  while (held.length) {
    held.shift().go();
    await h.settle(20);
  }
};
const rowsOf = (root) => [...root.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
// The import date the match-standard date cell shows (fmtDate's locale date-time).
const shownDate = (iso) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
// A card panel's rows: each stat cell's label and value (the stat-grid pattern).
// A rate cell draws its value as a ring: the shown value is the ring's label (its text is the aria-label's value).
const shownOf = (c) => {
  const ring = c.querySelector('.prof-ring');
  return ring ? ring.getAttribute('aria-label').split(': ').pop() : text(c.children[1]);
};
const cardsOf = (root) => [...root.querySelectorAll('.stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);

script();

console.log('A. summary cells (P1): eight cells, the ADR sigma on the ADR card, values, sample lines, all time, a behind grey dot');
{
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map(shownOf);
  const samples = cells.map((c) => text(c.querySelector('.prof-sample')));
  check('eight P1 cards: KPR, DPR, K/D, ADR (with its spread), win, KAST, opening, clutch', cells.length === 8, JSON.stringify(cells.map(text)));
  check('KPR and DPR are separate cards, one value each', values[0] === '0.75' && values[1] === '0.62', values.slice(0, 2).join(' | '));
  check('K/D is its own card: the behind K/D is the grey pending dot, no chip, no dash (owner ruling: behind with nothing stored)', !cells[2].querySelector('.chip.status') && !!cells[2].querySelector('.pending-dot:not(.pending-dot-nodata)') && values[2] === '', values[2]);
  check('the card is titled with the metric name only', text(cells[3].querySelector('.field-label')) === 'ADR', text(cells[3].querySelector('.field-label')));
  check('ADR shows its value, the sigma symbol, then the sigma value', values[3] === '37.2 σ 2.5', values[3]);
  check('the behind K/D has no no-data copy: the pending cell carries no title', !cells[2].querySelector('[title="no data for this player"]'), cells[2].getAttribute('title') || '');
  check('Win % renders the stored fraction as a percent, with no wins count (rates only)', values[4] === '50%' && !samples[4], values[4] + ' | ' + samples[4]);
  check('KAST renders its percent; the match count is not repeated on the tile (PF-07)', values[5] === '70%' && !samples[5], values[5] + ' | ' + samples[5]);
  check('no match count in the grid header (R1: a count is not shown)', !m.target.querySelector('.prof-grid-sample'), text(m.target.querySelector('.prof-grid-sample')));
  check('opening success renders its percent, sample in openings', values[6] === '40%' && samples[6] === '5 openings', values[6] + ' | ' + samples[6]);
  check('clutch NULL is the yellow no-data dot (no dash, owner ruling), sample in clutches', !!cells[7].querySelector('.pending-dot-nodata') && values[7] === '' && samples[7] === '0 clutches', values[7] + ' | ' + samples[7]);
  check('Career is all time (CR-112): no cell carries a baseline line and the panel has no basis line', m.target.querySelectorAll('.prof-baseline').length === 0 && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 160));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-career'], ctx(B));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map(shownOf);
  check('the same panel for another player shows that player (ADR 80.0, no wins count)', values[3] === '80.0' && !cells[4].querySelector('.prof-sample'), JSON.stringify(values));
  check('a metric with no row for this player is the yellow no-data dot, never another player’s value', !!cells[4].querySelector('.pending-dot-nodata') && !!cells[5].querySelector('.pending-dot-nodata') && values[4] === '' && values[5] === '', JSON.stringify(values));
  check('a sigma with no row for this player is omitted: ADR shows no sigma symbol', !cells[3].querySelector('.prof-sigma-sep'), text(cells[3]));
  m.cleanup();
}

console.log('A2. career cells fill in as each read arrives: the first render is every cell pending, the page is not held, values replace the markers one at a time');
{
  // Every career read waits on its own controllable promise: the mount draws the cells at once, and a release
  // resolves one metric's read (the real binding answers it), so the cells fill in as the reads arrive.
  const original = bindings.MetricsService.GetMetricValuesForPlayer;
  const held = [];
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) =>
    new Promise((resolve) => held.push({ ids, go: () => resolve(original(steam, ids)) }));
  invalidate();
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = () => [...m.target.querySelectorAll('.stat-cell')];
  const dots = () => m.target.querySelectorAll('.pending-dot').length;
  check('first render: the eight cells are drawn while the first read batch is still in flight', cells().length === 8 && held.length >= 1, cells().length + ' cells, ' + held.length + ' reads');
  check('first render: every value is a pending marker (ADR and its sigma included: 9 markers), no dash, no chip', dots() === 9 && !m.target.querySelector('.chip.status') && !cells().some((c) => text(c.children[1]) === '—'), dots() + ' markers');
  check('first render: the pending marker is the grey dot in each value cell (role img, labelled loading)', cells()[0].querySelector('.pending-dot').getAttribute('aria-label') === 'loading' && cells()[0].querySelector('.pending-dot').getAttribute('role') === 'img');
  check('first render: the panel is not held behind the spinner (no busy box)', !m.target.querySelector('.load-busy'), String(m.target.querySelector('.load-busy')?.className));
  // Release the held batches in order: the cells fill as their passes land, and the rest of the markers settle.
  await releaseInOrder(held);
  // Once every read has landed, K/D is behind with nothing stored (the grey pending dot) and clutches has no row (the yellow no-data dot).
  const values = cells().map(shownOf);
  check('all reads arrive: only the behind K/D (grey) and the no-data clutch (yellow) dots remain', dots() === 2 && !!cells()[2].querySelector('.pending-dot:not(.pending-dot-nodata)') && !!cells()[7].querySelector('.pending-dot-nodata'), dots() + ' markers');
  check('the final values match the one-batch draw: KPR, DPR, ADR with its sigma, the rates as rings', values[0] === '0.75' && values[1] === '0.62' && values[3] === '37.2 σ 2.5' && values[4] === '50%' && values[5] === '70%' && values[6] === '40%', JSON.stringify(values));
  check('the sample lines arrive with their counts (openings, clutches)', text(cells()[6].querySelector('.prof-sample')) === '5 openings' && text(cells()[7].querySelector('.prof-sample')) === '0 clutches');
  m.cleanup();
  bindings.MetricsService.GetMetricValuesForPlayer = original;
  invalidate();
}

console.log('A3. split table (aim) draws at once: the speed cards and the by-weapon headers first, each seed fills its cells as it arrives');
{
  // Every seed read waits on its own controllable promise (as A2): the table draws its labels and headers at once,
  // each value cell is a pending marker, and a release resolves one seed so its cells fill in while the rest wait.
  // The Speed sub-tab's shape (the aim split): the three speed cards above the by-weapon times — the cards mount
  // with `stats="speed"`, so only their three metrics are read here.
  const original = bindings.MetricsService.GetMetricValuesForPlayer;
  const held = [];
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) =>
    new Promise((resolve) => held.push({ ids, go: () => resolve(original(steam, ids)) }));
  invalidate();
  const m = await mountPanels([panels['profile-aim'], panels['profile-aim-byweapon']], ctx(A), { stats: 'speed' });
  const dots = () => m.target.querySelectorAll('.pending-dot').length;
  const idOfMetric = (n) => DEFS.find((d) => d.name === n).id;
  check('A3 first render: the three speed-card values are pending markers while their reads are in flight', dots() === 3, dots() + ' markers, ' + held.length + ' reads');
  check('A3 first render: the by-weapon table draws its three headers before any weapon row', m.target.querySelectorAll('table.prof-aim-weapons thead th').length === 3 && m.target.querySelectorAll('table.prof-aim-weapons tbody tr').length === 0, String(m.target.querySelectorAll('table.prof-aim-weapons thead th').length));
  check('A3 first render: the page is not held (no busy box)', !m.target.querySelector('.load-busy'), String(m.target.querySelector('.load-busy')?.className));
  check('A3 first render: no dash or chip while the reads are in flight', !m.target.querySelector('.chip.status') && !/—/.test(text(m.target.querySelector('.prof-aim'))));
  await releaseInOrder(held);
  // A seed with no row for this player is the yellow no-data dot, not a pending marker: the grey pending dots are what remain in flight.
  check('A3 all seeds arrive: no pending marker remains (a seed with no row is the yellow dot)', m.target.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length === 0, dots() + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  // The one-batch draw of the same panel (no hold) is the reference: the streamed table must match it exactly.
  bindings.MetricsService.GetMetricValuesForPlayer = original;
  invalidate();
  const batch = await mountPanels([panels['profile-aim'], panels['profile-aim-byweapon']], ctx(A), { stats: 'speed' });
  check('A3 the final values match the one-batch draw', text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
}

console.log('A4. a split table with rows from its reads (maps) shows no empty row while its reads are in flight');
{
  // The maps rows come from the reads: until they arrive the table is its headers alone, not the "no maps" row.
  const original = bindings.MetricsService.GetMetricValuesForPlayer;
  const held = [];
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) =>
    new Promise((resolve) => held.push({ ids, go: () => resolve(original(steam, ids)) }));
  invalidate();
  const m = await mountComponent(panels['profile-maps'], ctx(A));
  check('A4 while the map reads are in flight: the headers are drawn and no empty row is', m.target.querySelectorAll('thead th').length > 0 && m.target.querySelectorAll('tbody tr').length === 0, String(m.target.querySelectorAll('tbody tr').length));
  await releaseInOrder(held);
  check('A4 once the reads settle: the two maps are the rows, as in section C', rowsOf(m.target).length === 2, String(rowsOf(m.target).length));
  m.cleanup();
  bindings.MetricsService.GetMetricValuesForPlayer = original;
  invalidate();
}

console.log('B. trend (P2): the chart, the outcome strip, the window line and the honest note under ten matches');
{
  const m = await mountComponent(panels['profile-trend'], ctx(A));
  check('the chart mounts as an EChart figure with its summary', !!m.target.querySelector('figure.echart figcaption.summary'), text(m.target).slice(0, 160));
  const summary = text(m.target.querySelector('figcaption.summary'));
  check('the summary names the min and the max of the metric', summary.includes('35.0') && summary.includes('40.0'), summary);
  const strip = [...m.target.querySelectorAll('.prof-strip-cell')].map(text);
  check('the outcome strip: one cell per match, W then L (date order of the trend)', JSON.stringify(strip) === JSON.stringify(['W', 'L']), JSON.stringify(strip));
  check('a note says there are not enough matches for the rolling mean', text(m.target).includes('Not enough matches for a trend yet'));
  check('the chart has no "View as table" toggle (removed with T20, T24, T46)', ![...m.target.querySelectorAll('button')].some((b) => text(b) === 'View as table') && !m.target.querySelector('.table-toggle'));
  m.cleanup();
}

console.log('B2. trend scope (CR-112): the series read takes the Profile scope window, map and side');
{
  const prev = bindings.ProfileService.GetCareerTrend;
  const calls = [];
  bindings.ProfileService.GetCareerTrend = (...args) => {
    calls.push(args);
    return Promise.resolve(trendSeries);
  };
  invalidate();
  const m = await mountComponent(panels['profile-trend'], ctx(A), { scope: { window: '2', map: 'all', side: 'all' } });
  await tick();
  check('the trend read takes the scope window, map and side', calls.some((a) => a[1] === 'match_adr' && a[2] === '2' && a[3] === 'all' && a[4] === 'all'), JSON.stringify(calls));
  m.cleanup();
  bindings.ProfileService.GetCareerTrend = prev;
}
console.log('C. sides, maps and weapons: stored dim rows, zero shows as 0, NULL as the dash');
{
  const m = await mountComponent(panels['profile-sides'], ctx(A));
  const rows = rowsOf(m.target);
  check('CT row: rounds, win %, ADR, APR, KAST, K/D, KPR, DPR from the stored side rows (no +/-)', JSON.stringify(rows[0]) === JSON.stringify(['CT', '10', '25%', '41.0', '0.20', '60%', '1.25', '0.80', '0.50']), JSON.stringify(rows[0]));
  check('T row: a NULL K/D is the yellow no-data dot, never 0 (no dash for a metric state)', rows[1] && rows[1][6] === '' && !!m.target.querySelectorAll('tbody tr')[1].children[6].querySelector('.pending-dot-nodata'), JSON.stringify(rows[1]));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-maps'], ctx(A));
  const rows = rowsOf(m.target);
  check('maps sort by matches (de_mirage first) and show their stored cells: the stored win rate, no win count', JSON.stringify(rows) === JSON.stringify([['de_mirage', '2', '50%', '38.5', '0.70', '0.60', '0.30', '1.20'], ['de_cache', '1', '0%', '0.0', '', '', '', '']]), JSON.stringify(rows));
  // The zone kills and deaths are counts: no zone cards.
  check('no zone cards: the zone kills and deaths are counts and are not shown', m.target.querySelector('.prof-zones') === null && !/Zones/.test(text(m.target)), text(m.target).slice(0, 80));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-weapons'], ctx(A));
  // A hit-location cell is a pie: its share is the svg's aria-label ("Head: 25%"); other cells are text.
  const pieOf = (td) => {
    const svg = td.querySelector('svg.prof-pie');
    return svg ? svg.getAttribute('aria-label').split(': ')[1] : text(td);
  };
  const weaponRows = (root) => [...root.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(pieOf));
  const rows = weaponRows(m.target);
  check('weapons: the top rows by the stored counts, showing the HS % and accuracy rates (a NULL accuracy is the yellow no-data dot)', JSON.stringify(rows.map((r) => r.slice(0, 3))) === JSON.stringify([['ak47', '24%', '40%'], ['awp', '10%', '']]), JSON.stringify(rows.map((r) => r.slice(0, 3))));
  const heads = [...m.target.querySelectorAll('thead th')].map(text);
  check('the hit-location groups from the catalog after HS %, Accuracy %: the body groups only, no Generic or Unknown', JSON.stringify(heads.slice(3)) === JSON.stringify(['Head', 'Chest', 'Stomach', 'Left arm', 'Right arm', 'Left leg', 'Right leg']), JSON.stringify(heads));
  check('no Generic or Unknown toggle is offered (the groups are not surfaced)', m.target.querySelector('button.hit-toggle') === null, String(m.target.querySelector('button.hit-toggle')));
  check('every row has ten cells (weapon, two rates, seven groups)', rows.every((r) => r.length === 10), JSON.stringify(rows[0]));
  check('every hit-location share is a pie: one svg per share (the group cells), its ring drawn', m.target.querySelectorAll('tbody svg.prof-pie').length === rows.flatMap((r) => r.slice(3)).filter((v) => v.endsWith('%')).length && m.target.querySelectorAll('tbody svg.prof-pie').length > 0 && m.target.querySelector('tbody svg.prof-pie circle.prof-pie-slice[stroke-dasharray]') !== null);
  check('a hit-location cell is the stored share as a percent (ak47 Head 25%, Chest 75%)', rows[0][3] === '25%' && rows[0][4] === '75%', JSON.stringify(rows[0]));
  check('a weapon with no row for a group is the yellow no-data dot, not a 0% circle (dd642210: the pie fabricates no zero; awp has Head only: Head is 50%)', rows[1][3] === '50%' && rows[1].slice(4).every((c) => c === '') && [...m.target.querySelectorAll('tbody tr')[1].children].slice(4).every((td) => !!td.querySelector('.pending-dot-nodata')), JSON.stringify(rows[1]));
  // XC-05: the header sort orders the chosen rows (headers: Weapon, HS %, Accuracy %, then the hit groups).
  const weaponNames = () => rowsOf(m.target).map((r) => r[0]);
  const headSort = (i) => m.target.querySelectorAll('thead th')[i].getAttribute('aria-sort');
  check('weapons: the default order is the top-rows rule (kills descending, the counts are not shown), no header marked', JSON.stringify(weaponNames()) === JSON.stringify(['ak47', 'awp']) && headSort(0) === 'none' && headSort(1) === 'none');
  // The World pseudo-weapon is in the fixture (a stored row for A): the
  // weapon table never renders it (isWorldWeapon).
  check('a World row in the fixture never becomes a weapon row', !weaponNames().includes('World'), JSON.stringify(weaponNames()));
  clickEl(m.target.querySelectorAll('thead th button')[1]);
  await tick();
  check('weapons: a click on HS % sorts it descending (ak47 24% before awp 10%)', JSON.stringify(weaponNames()) === JSON.stringify(['ak47', 'awp']) && headSort(1) === 'descending', JSON.stringify(weaponNames()));
  clickEl(m.target.querySelectorAll('thead th button')[1]);
  await tick();
  check('weapons: a second click on HS % flips it to ascending (awp before ak47)', JSON.stringify(weaponNames()) === JSON.stringify(['awp', 'ak47']) && headSort(1) === 'ascending', JSON.stringify(weaponNames()));
  clickEl(m.target.querySelectorAll('thead th button')[0]);
  await tick();
  check('weapons: a click on Weapon sorts the names ascending, the column default (ak47 before awp)', JSON.stringify(weaponNames()) === JSON.stringify(['ak47', 'awp']) && headSort(0) === 'ascending', JSON.stringify(weaponNames()));
  m.cleanup();
}

console.log('D. match history: the match-standard leading cells, then K/D/A, ADR and KAST match-bound reads');
{
  const m = await mountComponent(panels['profile-history'], ctx(A));
  const rows = [...m.target.querySelectorAll('tbody tr')];
  const cells = rows.map((tr) => [...tr.children].map(text));
  check('six columns: the three leading match-standard cells (score line, map, import date) then K/D, ADR, KAST',
    cells[0] && cells[0].length === 6 && m.target.querySelectorAll('thead th').length === 6 &&
      [...m.target.querySelectorAll('thead th')].map(text).join('|') === 'Match|Map|Imported|K/D|ADR|KAST %',
    JSON.stringify(cells[0]) + ' / ' + [...m.target.querySelectorAll('thead th')].map(text).join('|'));
  check('row one: the match cell is the score line, the map cell that map, the date cell the import date',
    cells[0] && cells[0][0] === 'alpha 13–8 beta' && cells[0][1] === 'de_mirage' &&
      cells[0][2] === shownDate('2026-03-03T10:00:00Z'), JSON.stringify(cells[0]));
  check('the map cell is the map page link (its tooltip names the map)',
    !!rows[0].children[1].querySelector('button') &&
      rows[0].children[1].querySelector('button').getAttribute('title') === 'Open de_mirage',
    rows[0].children[1].innerHTML.slice(0, 120));
  check('row one: K/D is the stored match_kd rate (no kills, deaths or assists halves)', cells[0] && cells[0][3] === '4.25', JSON.stringify(cells[0]));
  check('row one: ADR and KAST are the stored match values', cells[0] && cells[0][4] === '40.5' && cells[0][5] === '70%', JSON.stringify(cells[0]));
  check('row two: no match_kd row is the yellow no-data dot (no dash), the rest are stored', cells[1] && cells[1][3] === '' && !!rows[1].children[3].querySelector('.pending-dot-nodata') && cells[1][4] === '35.0', JSON.stringify(cells[1]));
  check('row two: its own score line, map and import date (the standard is per row)',
    cells[1] && cells[1][0] === 'alpha 13–10 beta' && cells[1][1] === 'de_cache' &&
      cells[1][2] === shownDate('2026-03-01T10:00:00Z'), JSON.stringify(cells[1]));
  m.cleanup();
}

console.log('E. the context picks the player: another player gets their own rows or the honest empty text');
{
  // B's only side row is CT (99 rounds); A's rows (10 rounds) never show.
  const m = await mountComponent(panels['profile-sides'], ctx(B));
  const rows = rowsOf(m.target);
  check('the same panel for player B shows B’s CT row only: every metric B has no row for is the yellow no-data dot', JSON.stringify(rows) === JSON.stringify([['CT', '99', '', '', '', '', '', '', '']]) && m.target.querySelectorAll('tbody tr')[0].querySelectorAll('.pending-dot-nodata').length === 7, JSON.stringify(rows));
  m.cleanup();
}
{
  // C has no rows at all: the honest empty text.
  const m = await mountComponent(panels['profile-sides'], ctx('76561198000000003'));
  check('a player with no side rows gets the honest empty text', text(m.target).includes('No CT/T breakdown yet.'), text(m.target).slice(0, 120));
  m.cleanup();
}

console.log('F. aim (P8): the aim_* cards by sub-tab — speed above the by-weapon times, accuracy above the weapons table');
{
  const m = await mountPanels([panels['profile-aim'], panels['profile-aim-byweapon']], ctx(A), { stats: 'speed' });
  const rows = cardsOf(m.target);
  check('the aim panel has no approximation notice and no All time text (CR3-110, CR3-161)', !text(m.target).includes("Engagements are approximated") && !/All time/.test(text(m.target)), text(m.target).slice(0, 160));
  check(
    'the Speed cards show as cards: the stored value; a NULL is the yellow no-data dot',
    JSON.stringify(rows) === JSON.stringify([['Time to damage', '350 ms'], ['Time to kill', ''], ['Time to first shot', '412 ms']]) && m.target.querySelectorAll('.stat-cell .pending-dot-nodata').length === 1,
    JSON.stringify(rows),
  );
  // The pile's own centred heading: the sub-tab's name, spelled by the nav too
  // (the owner's card-pile heading requirement, 2026-12-12).
  check('F: the Speed pile carries its centred heading (Speed)', JSON.stringify([...m.target.querySelectorAll('.card-pile-head')].map(text)) === JSON.stringify(['Speed']), JSON.stringify([...m.target.querySelectorAll('.card-pile-head')].map(text)));
  // The by-weapon values: one row per weapon that has a time (awp has none, so no row); the cells carry the unit.
  const byWeapon = [...m.target.querySelectorAll('table.prof-aim-weapons tbody tr')].map((tr) => [...tr.children].map(text));
  check('aim by weapon: one row per weapon with a time (ak47: 310 ms to damage, 420 ms to kill)', JSON.stringify(byWeapon) === JSON.stringify([['ak47', '310 ms', '420 ms']]), JSON.stringify(byWeapon));
  // The World pseudo-weapon is in the fixture (a stored by-weapon row for A):
  // the by-weapon table never renders it (isWorldWeapon).
  check('aim by weapon: a World row in the fixture never renders', byWeapon.every((r) => r[0] !== 'World'), JSON.stringify(byWeapon));
  m.cleanup();
}
{
  // The Accuracy sub-tab's own cards (the aim split): the precision and placement set
  // plus the counter-strafe rate (an accuracy card, owner, 2026-12-12), the crosshair
  // card's two values on one card. Spray accuracy is no longer shown (the metric
  // exists; the pile does not carry it), and it held this fixture's only NULL — so
  // every card here renders its stored value and no yellow dot appears.
  const m = await mountComponent(panels['profile-aim'], ctx(A), { stats: 'accuracy' });
  const rows = cardsOf(m.target);
  check(
    'the Accuracy cards show as cards: crosshair placement, accuracy, head accuracy, spotted accuracy, spotted head accuracy, counter-strafing',
    JSON.stringify(rows) === JSON.stringify([['Crosshair placement', '3.5°σ 1.8°'], ['Accuracy', '25%'], ['Head accuracy', '40%'], ['Spotted accuracy', '20%'], ['Spotted head accuracy', '10%'], ['Counter-strafing %', '60%']]) &&
      m.target.querySelectorAll('.stat-cell .pending-dot-nodata').length === 0,
    JSON.stringify(rows),
  );
  check('F: the Accuracy pile carries its centred heading (Accuracy)', JSON.stringify([...m.target.querySelectorAll('.card-pile-head')].map(text)) === JSON.stringify(['Accuracy']), JSON.stringify([...m.target.querySelectorAll('.card-pile-head')].map(text)));
  m.cleanup();
}

console.log('G. P1 cards draw no sparklines');
{
  const m = await mountComponent(panels['profile-career'], ctx(A));
  check('eight cards and no sparkline in any card', m.target.querySelectorAll('.stat-cell').length === 8 &&m.target.querySelectorAll('svg.prof-spark').length === 0, String(m.target.querySelectorAll('svg').length));
  m.cleanup();
}

console.log('I. teammates (P11): with and without per partner, the labelled difference, names from the player list');
{
  bindings.ProfileService.ListPlayers = () =>
    Promise.resolve([
      { steamId: P_BEA, name: 'bea', matches: 10 },
      { steamId: P_CAL, name: 'cal', matches: 8 },
      { steamId: P_DEE, name: 'dee', matches: 4 },
      { steamId: P_ELI, name: 'eli', matches: 4 },
      { steamId: O_FOX, name: 'fox', matches: 3 },
      { steamId: O_GUS, name: 'gus', matches: 2 },
      { steamId: '76561198000000099', name: 'bot', matches: 1, isBot: true },
    ]);
  invalidate();
  const m = await mountComponent(panels['profile-teammates'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const teamTable = m.target.querySelector('table');
  const teamRows = [...teamTable.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check(
    'teammate rows: one per partner, by name, then with, without and the difference (no matches-together count)',
    JSON.stringify(teamRows) === JSON.stringify([
      ['bea', '60%', '50%', '+10.0 pts'],
      ['cal', '40%', '70%', '−30.0 pts'],
      ['dee', '50%', '', ''],
      ['eli', '', '45%', ''],
    ]),
    JSON.stringify(teamRows),
  );
  const diffCell = (i) => teamTable.querySelectorAll('tbody tr')[i].children[3];
  check('the difference is labelled: its title states the formula', diffCell(0).getAttribute('title') === 'Match win % with minus without, in percentage points', diffCell(0).getAttribute('title') || '');
  check('a positive difference is favourable, a negative one unfavourable', !!diffCell(0).querySelector('.cmp-good') && !!diffCell(1).querySelector('.cmp-bad'));
  check('a missing side is the yellow no-data dot with no colour', !!diffCell(2).querySelector('.pending-dot-nodata') && !diffCell(2).querySelector('.cmp-good, .cmp-bad'));
  check('a partner cell carries the steam id as its title, and the bot in the list is never shown', teamTable.querySelector('tbody td[title="' + P_BEA + '"]') !== null && !text(teamTable).includes('bot'));
  check('the teammates panel holds one table (the matchups moved to their own panel, PF-11)', m.target.querySelectorAll('table').length === 1);
  // XC-05: the default is matches together descending; a click on that header flips it.
  const partnerNames = () => [...teamTable.querySelectorAll('tbody tr')].map((tr) => text(tr.children[0]));
  check('teammates: the default order is matches together descending (bea, cal, then dee and eli)', JSON.stringify(partnerNames()) === JSON.stringify(['bea', 'cal', 'dee', 'eli']), JSON.stringify(partnerNames()));
  clickEl(teamTable.querySelectorAll('thead th button')[1]);
  await tick();
  check('teammates: a click on the with column sorts the partners by it, highest first (bea 60%, dee 50%, cal 40%, eli last)', JSON.stringify(partnerNames()) === JSON.stringify(['bea', 'dee', 'cal', 'eli']), JSON.stringify(partnerNames()));
  m.cleanup();
}
{
  // Paging (CR-132): twelve more partners (16 in all) show ten at a time, the load button centred under the table.
  const TM_IDS = Array.from({ length: 12 }, (_, i) => '76561198000000' + String(200 + i));
  const prevExtra = EXTRA.length;
  TM_IDS.forEach((sid, i) => EXTRA.push({ metricId: 125, subjectKey: A, dim: sid, value: i + 1, valueKey: '', n: i + 1 }));
  invalidate();
  const m = await mountComponent(panels['profile-teammates'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const pageRows = () => m.target.querySelectorAll('table tbody tr').length;
  const more = () => m.target.querySelector('.prof-more button');
  check('teammates paging: ten partners show first, with a load button naming the next ten', pageRows() === 10 && more() !== null && text(more()) === 'Load 10 more', pageRows() + ' ' + (more() && text(more())));
  clickEl(more());
  await tick();
  check('teammates paging: the load button adds the rest (16 rows), then goes', pageRows() === 16 && more() === null, String(pageRows()));
  m.cleanup();
  EXTRA.splice(prevExtra);
  invalidate();
}

console.log('I2. opponents: K/D by opponent, on the Playstyle tab (Opponents sub-tab)');
{
  const m = await mountComponent(panels['profile-opponents'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const oppTable = m.target.querySelector('table');
  const oppRows = [...oppTable.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check('opponent rows: by name, then K/D, the round win rate with and without, and the difference (the matches faced and the kill and death totals are not shown)', JSON.stringify(oppRows) === JSON.stringify([['fox', '2.50', '60%', '50%', '+10.0 pts'], ['gus', '0.50', '20%', '70%', '−50.0 pts']]), JSON.stringify(oppRows));
  m.cleanup();
}

console.log('I3. opponents: the top 8 opponents by matches faced, and the show-more control lists them all');
{
  // Ten new opponents met in 4..13 matches (o01 in four, o10 in thirteen), with fox (3) and gus (2) from
  // the shared fixture: twelve opponents. The table pages ten, most matches faced first (CR-133).
  const CAP_IDS = Array.from({ length: 10 }, (_, i) => '76561198000000' + String(100 + i));
  const prevList = bindings.ProfileService.ListPlayers;
  const prevExtra = EXTRA.length;
  bindings.ProfileService.ListPlayers = () =>
    Promise.resolve([
      ...CAP_IDS.map((sid, i) => ({ steamId: sid, name: 'o' + String(i + 1).padStart(2, '0'), matches: i + 4 })),
      { steamId: O_FOX, name: 'fox', matches: 3 },
      { steamId: O_GUS, name: 'gus', matches: 2 },
    ]);
  CAP_IDS.forEach((sid, i) => EXTRA.push({ metricId: 126, subjectKey: A, dim: sid, value: i + 4, valueKey: '', n: i + 4 }));
  invalidate();
  const m = await mountComponent(panels['profile-opponents'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const capTable = m.target.querySelector('table');
  const capNames = () => [...capTable.querySelectorAll('tbody tr')].map((tr) => text(tr.children[0]));
  const loadMore = () => m.target.querySelector('.prof-more button');
  const expectFirst = ['o10', 'o09', 'o08', 'o07', 'o06', 'o05', 'o04', 'o03', 'o02', 'o01'];
  check('opponents: the default order is matches faced, most first, and the first page is ten', JSON.stringify(capNames()) === JSON.stringify(expectFirst), JSON.stringify(capNames()));
  check('opponents: the button loads ten more, centred under the table, while opponents remain', loadMore() !== null && text(loadMore()) === 'Load 10 more' && m.target.querySelector('.prof-more').contains(loadMore()), loadMore() && text(loadMore()));
  clickEl(loadMore());
  await tick();
  check('opponents: a click lists the rest (12 rows) and the button goes', capNames().length === 12 && loadMore() === null, JSON.stringify(capNames()));
  clickEl(capTable.querySelectorAll('thead th button')[1]);
  await tick();
  check('opponents: a click on the opponent column sorts the rows shown by name (fox, gus, then the rest)', capNames()[0] === 'fox' && capNames()[1] === 'gus', JSON.stringify(capNames()));
  m.cleanup();
  EXTRA.splice(prevExtra);
  bindings.ProfileService.ListPlayers = prevList;
  invalidate();
}


console.log('J. records (P13): the five records, each with the holder, the value, the match and its import date');
// The import date of each named match: the card's date reads the match row (getMatch).
const MATCH_STAMPS = {
  7: '2026-11-01T12:00:00Z', 8: '2026-11-02T12:00:00Z', 9: '2026-11-03T12:00:00Z',
  10: '2026-11-04T12:00:00Z', 11: '2026-11-05T12:00:00Z', 12: '2026-11-12T12:00:00Z',
};
bindings.handlers.GetMatch = (id) =>
  MATCH_STAMPS[id] ? { id, map: 'de_dust2', extractedAt: MATCH_STAMPS[id], ctName: 'alpha', tName: 'beta', scoreCT: 13, scoreT: 9 } : null;
// The batch twin: one row per named match that exists (the Go skip rule).
bindings.handlers.GetMatches = (ids) => ids.map((id) => bindings.handlers.GetMatch(id)).filter(Boolean);
{
  const m = await mountComponent(panels['profile-records'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.prof-records .stat-cell')];
  const shown = cells.map((c) => [
    text(c.querySelector('.field-label')),
    text(c.querySelector('.stat-value')),
    text(c.querySelector('.prof-record-match')),
    text(c.querySelector('.prof-record-map')),
    text(c.querySelector('.prof-record-date')),
  ]);
  check(
    'five record cards: the metric title, the value, then the score line, the map link and the import date (one line each)',
    JSON.stringify(shown) === JSON.stringify([
      ['Most kills in a match', '17', 'alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[7])],
      ['Highest K/D in a match', '3.50', 'alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[8])],
      ['Most clutch wins in a match', '4', 'alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[9])],
      ['Longest win streak', '9', 'alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[10])],
      ['Highest opening success in a match', '60%', 'alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[11])],
    ]),
    JSON.stringify(shown),
  );
  check('no holder caption and no all-time basis line on Records', !/Held by|All time/.test(text(m.target)) && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 120));
  const link = cells[0].querySelector('.prof-record-match button');
  check('the score line is a button that opens that match (the match id is its tooltip)', !!link && link.textContent === 'alpha 13–9 beta' && link.title === 'Open match 7', link ? link.outerHTML : 'no button');
  const mapLink = cells[0].querySelector('.prof-record-map button');
  check('the map line is a button that opens that map’s page (its tooltip names the map)', !!mapLink && mapLink.textContent === 'de_dust2' && mapLink.title === 'Open de_dust2', mapLink ? mapLink.outerHTML : 'no button');
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-records'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.prof-records .stat-cell')];
  check('another player gets their own record, match and date; a missing record is the yellow no-data dot, with no match or date', text(cells[0].querySelector('.stat-value')) === '40' && !/Held by/.test(text(m.target)) && text(cells[0].querySelector('.prof-record-match')) === 'alpha 13–9 beta' && text(cells[0].querySelector('.prof-record-map')) === 'de_dust2' && text(cells[0].querySelector('.prof-record-date')) === shownDate(MATCH_STAMPS[12]) && text(cells[1].querySelector('.stat-value')) === '' && cells[1].querySelectorAll('.pending-dot-nodata').length === 2 && text(cells[1].querySelector('.prof-record-match')) === '' && text(cells[1].querySelector('.prof-record-date')) === '', JSON.stringify(cells.map(text)));
  m.cleanup();
}

// K. openings (P4) and clutches (P5): the headline values, the per-match rates, and the
// by-size rows of the context's player (stub payloads above).
console.log('K. openings (P4) and clutches (P5): headline values, per-match rates, rows by size');
{
  const m = await mountPanels([panels['profile-openings'], panels['profile-openings-bymatch']], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const heads = [...m.target.querySelectorAll('h2')].map(text);
  // The headline pile carries its own centred heading (the owner's card-pile
  // heading requirement, 2026-12-12): "Openings", the content's name — the same
  // string the Combat tab's Openings sub-tab spells. The by-match table keeps
  // the heading it needs — "Openings by match" is not the sub-tab's label.
  check('openings: the headline pile carries its heading (Openings); the table keeps its own', JSON.stringify(heads) === JSON.stringify(['Openings', 'Openings by match']), JSON.stringify(heads));
  const perMatch = m.target.querySelector('table');
  const headRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);
  check(
    'openings headline: the rates only, attempts 50%, deaths 25%, traded deaths 33.3% (the opener wins and the side counts are totals, not shown)',
    JSON.stringify(headRows) === JSON.stringify([
      ['Opening attempts %', '50%'], ['Opening deaths per round', '25%'], ['Traded opening death %', '33.3%'],
    ]),
    JSON.stringify(headRows),
  );
  const matchRows = [...perMatch.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check('per-match rates: each match row leads with the score line, map and import date, then attempt, success and death rate; a missing success is the yellow no-data dot',
    matchRows.length === 2 && matchRows[0].slice(3).join() === '25%,50%,25%' && matchRows[0][0] === 'alpha 13–8 beta' &&
      matchRows[0][1] === 'de_mirage' && matchRows[1].slice(3).join() === '50%,,50%' && matchRows[1][1] === 'de_cache' &&
      !!perMatch.querySelectorAll('tbody tr')[1].children[4].querySelector('.pending-dot-nodata'), JSON.stringify(matchRows));
  m.cleanup();
}
{
  const m = await mountPanels([panels['profile-openings'], panels['profile-openings-bymatch']], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const headRows = [...m.target.querySelectorAll('.prof-cards .stat-cell .stat-value')].map((v) => text(v));
  check('openings for another player: no career rows of A, the yellow no-data dots', headRows.every((v) => v === '') && m.target.querySelectorAll('.prof-cards .pending-dot-nodata').length === 3, JSON.stringify(headRows));
  m.cleanup();
}
{
  const m = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('clutches: the sizes are cards, the situation list is its own table (the career clutch count and win rate are the Career tiles, PF-06)', m.target.querySelectorAll('.prof-cards .stat-cell').length === 5 && m.target.querySelectorAll('table').length === 0);
  const sizeRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), ...[...c.querySelectorAll('.prof-clutch-totals > span')].map(text)]);
  check(
    'by size: one row per size 1v1 to 1v5, the win rate and its situations (the denominator) from the fetched rows; a size with no row is the dash; no losses total',
    JSON.stringify(sizeRows) === JSON.stringify([
      ['1v1', '57.1%', 'Situations 7'],
      ['1v2', '33.3%', 'Situations 3'],
      ['1v3', 'None in this window', 'Situations 0'],
      ['1v4', '100%', 'Situations 1'],
      ['1v5', '', 'Situations'],
    ]),
    JSON.stringify(sizeRows),
  );
  m.cleanup();
}
{
  const m = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const sizeRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.stat-value')), ...[...c.querySelectorAll('.prof-clutch-totals > span')].map(text)]);
  check('clutches for another player: every size and its situation count is the yellow no-data dot, never the other player’s rows', sizeRows.every((r) => r[0] === '' && r[1] === 'Situations') && m.target.querySelectorAll('.prof-cards .pending-dot-nodata').length === 10, JSON.stringify(sizeRows));
  m.cleanup();
}

// K2. clutch situation list (P5): one row per fetched clutch, in the order fetched; a
// player with no clutches shows the catalog's empty note.
console.log('K2. clutch situation list: one row per fetched clutch; no clutches shows the empty note');
{
  const prevList = bindings.ProfileService.GetProfileClutches;
  invalidate(); // the K reads above cached the default (null) answer for these args
  bindings.ProfileService.GetProfileClutches = (sid) =>
    Promise.resolve(sid === A ? [
      { matchId: 11, date: '2026-02-01', round: 3, size: 2, steamId: A, name: 'Alice', startTick: 200, endTick: 400, bombState: 'carried', equip: 4000, won: true, killTicks: '[300,400]' },
      { matchId: 11, date: '2026-02-01', round: 7, size: 1, steamId: A, name: 'Alice', startTick: 300, endTick: 400, bombState: 'none', equip: 3000, won: false, killTicks: 'null' },
      { matchId: 12, date: '2026-03-05', round: 2, size: 4, steamId: A, name: 'Alice', startTick: 50, endTick: 90, bombState: 'planted', equip: 2500, won: true, killTicks: '[60]' },
    ] : []);
  const m = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const list = m.target.querySelector('table');
  const listRows = list ? rowsOf(list) : [];
  check(
    'clutch list: one row per fetched clutch, in fetched order: score line, map, import date, round, size, outcome',
    JSON.stringify(listRows) === JSON.stringify([
      ['alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[11]), '3', '1v2', 'won'],
      ['alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[12]), '2', '1v4', 'won'],
    ]),
    JSON.stringify(listRows),
  );
  check('clutch list: the default filter is won only (the lost clutch is hidden until the lost toggle is on)', [...m.target.querySelectorAll('.comb-kind')].map((b) => b.getAttribute('aria-pressed')).join() === 'true,false', JSON.stringify([...m.target.querySelectorAll('.comb-kind')].map((b) => b.getAttribute('aria-pressed'))));
  check('clutch list: each map cell links that map’s page (a button), and each row stays clickable to open its match',
    !!list && list.querySelectorAll('tbody .mc-map button').length === 2 &&
      [...list.querySelectorAll('tbody .mc-map button')].every((b) => b.title === 'Open de_dust2') &&
      [...list.querySelectorAll('tbody tr')].every((tr) => tr.classList.contains('clickable')),
    String(list && list.querySelectorAll('tbody button').length));
  m.target.querySelectorAll('.comb-kind')[1].click();
  await new Promise((r) => setTimeout(r, 0));
  const bothRows = m.target.querySelector('table') ? rowsOf(m.target.querySelector('table')) : [];
  check(
    'clutch list: the lost toggle lists the lost clutch too, in fetched order, with the lost chip',
    JSON.stringify(bothRows) === JSON.stringify([
      ['alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[11]), '3', '1v2', 'won'],
      ['alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[11]), '7', '1v1', 'lost'],
      ['alpha 13–9 beta', 'de_dust2', shownDate(MATCH_STAMPS[12]), '2', '1v4', 'won'],
    ]),
    JSON.stringify(bothRows),
  );
  m.cleanup();

  const none = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  check(
    'clutch list: a player with no clutches shows the empty note, no list table',
    none.target.querySelectorAll('table').length === 0 && none.target.textContent.includes('No clutches in this player’s matches yet.'),
    text(none.target),
  );
  none.cleanup();
  bindings.ProfileService.GetProfileClutches = prevList;
  invalidate();
}

// L. utility (P7): the grouped career values of the context's player, each in its format.
console.log('L. utility (P7): grouped career values as cards, own format, the dash for a missing row, all time');
{
  const m = await mountComponent(panels['profile-utility'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const groups = [...m.target.querySelectorAll('section.prof-utility-group .card-pile-head')].map(text);
  check('utility: two groups, Effect then Mistakes; no Thrown group (CR3-112)', JSON.stringify(groups) === JSON.stringify(['Effect', 'Mistakes']), JSON.stringify(groups));
  const rows = cardsOf(m.target);
  check(
    'utility cards: the rates and per-round values, each in its own format; a missing or NULL row is the yellow no-data dot; a real zero shows 0; no counts',
    JSON.stringify(rows) === JSON.stringify([
      ['Flash success %', '50%'],
      ['Enemies blinded per flash', '1.50'],
      ['Enemy blind time per flash', '0.75'],
      ['Avg enemies flashed', '1.5'],
      ['Average flash assists', '2.5'],
      ['Avg util damage', '22.5'],
      ['Utility damage per round', ''],
      ['HE damage per HE', '12.5'],
      ['Utility-enabled kill share', ''],
      ['Team flash rate', '0.00'],
      ['Unused utility per round', '$3'],
      ['Unused utility per death', '$45'],
    ]),
    JSON.stringify(rows),
  );
  check('utility is all time: no baseline column, no baseline text, no basis line (the stored values only)', !/baseline/i.test(text(m.target)) && !/All time/.test(text(m.target)) && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 120));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-utility'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = cardsOf(m.target);
  check('utility for another player: the rates are the yellow no-data dot (B has only a count, which is not shown), B’s own utility-enabled kill share is 60%, and no value of A', rows.length === 12 && rows.every((r) => r[0] === 'Utility-enabled kill share' ? r[1] === '60%' : r[1] === ''), JSON.stringify(rows));
  m.cleanup();
}

// T. trades (CR-121): the Combat tab's Trades sub-tab reads the stored career trade metrics, as cards.
console.log('T. trades (CR-121): the career trade rate and involvement as cards, all time');
{
  const m = await mountComponent(panels['profile-trades'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('trades: the card pile draws no heading of its own (the Combat tab’s Trades sub-tab is the name), with no All time text (CR3-161)', !m.target.querySelector('.prof-trades .card-pile-head') && !/All time/.test(text(m.target)), text(m.target).slice(0, 80));
  check(
    'trades cards: the five career trade rates (trade-kill share beside the trade rate), no trade opportunities card (a count, not on the trade rate card); a NULL rate is the yellow no-data dot',
    JSON.stringify(cardsOf(m.target)) === JSON.stringify([
      ['Trade %', '50%'],
      ['Trade-kill share', '30%'],
      ['Trade involvement per round', '0.80'],
      ['Trade attempt %', '60%'],
      ['Traded-death %', ''],
    ]),
    JSON.stringify(cardsOf(m.target)),
  );
  m.cleanup();
}

// P6. economy: the round win rate and rounds by buy class, in the five-class order
// pistol, eco, hero, force, full (econ.js BUY_CLASSES; the hero class joined the buy
// classes end-to-end, so a class the fixture has no rows for is the no-data state).
console.log('P6. economy (P6): the win rate and rounds per buy class, the no-data dot for an absent class');
{
  const m = await mountComponent(panels['profile-economy'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('economy is cards, no table; no average equipment line (T60)', m.target.querySelectorAll('table').length === 0 && !text(m.target).includes('Avg equipment') && !/All time/.test(text(m.target)), text(m.target).slice(0, 160));
  const cells = [...m.target.querySelectorAll('.prof-cards .stat-cell')];
  const rows = cells.map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-clutch-totals'))]);
  // The fixture stores A's win rate and rounds for pistol, eco and full only (CAREER metric 170/171:
  // no hero row, no force row), so hero and force are the no-data cards — in the five-class order.
  check(
    'economy cards: pistol, eco, hero, force, full in that order; the win rate ring and the rounds; the hero and force cards (no fixture rows) are the yellow no-data dot; no eco and force card (T59)',
    JSON.stringify(rows) === JSON.stringify([
      ['Pistol', '50%', 'Rounds 2'],
      ['Eco', '40%', 'Rounds 5'],
      ['Hero', '', 'Rounds'],
      ['Force', '', 'Rounds'],
      ['Full', '75%', 'Rounds 8'],
    ]),
    JSON.stringify(rows),
  );
  check(
    'economy: the two classes A has no rows for draw the yellow no-data dot (never a fabricated 0%), the three with rows do not',
    !!cells[2].querySelector('.pending-dot-nodata') && !!cells[3].querySelector('.pending-dot-nodata') &&
      cells.slice(0, 5).filter((c, i) => i !== 2 && i !== 3).every((c) => !c.querySelector('.pending-dot-nodata')),
    JSON.stringify(cells.map((c) => c.querySelector('.pending-dot-nodata') ? 'dot' : text(c.querySelector('.stat-value')))),
  );
  const pileHeads = [...m.target.querySelectorAll('.card-pile-head')].map(text);
  check('economy: both card piles carry their heading', JSON.stringify(pileHeads) === JSON.stringify(['Round results by buy class', 'Round results by role']), JSON.stringify(pileHeads));
  const roleRows = [...m.target.querySelectorAll('.prof-role-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-clutch-totals'))]);
  // Favorite and underdog rates from the stored role rows; the even role has no row, so it is the no-data dot.
  check(
    'economy role cards: favourite, underdog and even, in that order; the even card is the no-data dot, never 0%',
    JSON.stringify(roleRows) === JSON.stringify([
      ['Favorite', '50%', 'Rounds 4'],
      ['Underdog', '25%', 'Rounds 4'],
      ['Even', '', 'Rounds'],
    ]) && !!m.target.querySelectorAll('.prof-role-cards .stat-cell')[2].querySelector('.pending-dot-nodata'),
    JSON.stringify(roleRows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-economy'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.prof-cards .stat-cell')];
  const rows = cells.map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-clutch-totals'))]);
  // The fixture stores B's force row only (CAREER metric 170/171 dim 'force'), so the other
  // four classes — hero included — are the no-data state; A's rows never show (subject filter).
  check(
    'economy for another player: their own class (force), the yellow no-data dot in the other four classes, and none of A’s values',
    JSON.stringify(rows) === JSON.stringify([
      ['Pistol', '', 'Rounds'],
      ['Eco', '', 'Rounds'],
      ['Hero', '', 'Rounds'],
      ['Force', '10%', 'Rounds 4'],
      ['Full', '', 'Rounds'],
    ]) && !['50%', '40%', '75%', '30%'].some((v) => JSON.stringify(rows).includes(v)),
    JSON.stringify(rows),
  );
  check(
    'economy for another player: the four classes B has no rows for are the yellow no-data dot each, and the force card has none',
    cells.filter((c, i) => i !== 3).every((c) => !!c.querySelector('.pending-dot-nodata')) && !cells[3].querySelector('.pending-dot-nodata'),
    JSON.stringify(cells.map((c) => c.querySelector('.pending-dot-nodata') ? 'dot' : text(c.querySelector('.stat-value')))),
  );
  m.cleanup();
}

if (h.escaped.length) {
  failures++;
  console.log('  FAIL escaped errors: ' + h.escaped.map((e) => e && e.message).join(' | '));
}
// H. career is all time (CR-112): its text is the same under the default Profile scope and a non-default
// one (window, map, side), while the Trend, the only Profile panel that follows the scope, changes.
console.log('H. career all time: same text under the default and a non-default scope; the trend text differs');
{
  const defaultScope = { window: '30', map: 'all', side: 'all' };
  const urlScope = { window: '10', map: 'de_mirage', side: 't' };
  const textAt = async (name, scope) => {
    const m = await mountComponent(panels[name], ctx(A), { scope });
    await tick();
    const t = text(m.target);
    m.cleanup();
    return t;
  };
  const careerDefault = await textAt('profile-career', defaultScope);
  const careerUrl = await textAt('profile-career', urlScope);
  check('career text is drawn (the comparison is not of empty output)', careerDefault.length > 0, careerDefault.slice(0, 120));
  check('career text is the same under the default and the non-default scope', careerDefault === careerUrl, careerUrl.slice(0, 160));
  const trendDefault = await textAt('profile-trend', defaultScope);
  const trendUrl = await textAt('profile-trend', urlScope);
  check('trend text differs under the non-default scope (it follows the scope)', trendDefault !== trendUrl, trendUrl.slice(0, 160));
}
// Q. positioning (career): T52, the Profile card draws the zones on the radar like the Match card
// (no zone table). The zone K/D is painted on the canvas, so the DOM check is the absence of the table.
// T53: the map select is the first field of the card's control group. T54: the radar frame is reserved.
console.log('Q. positioning: no zone table (zones on the radar), the map select in the control group, the radar frame reserved');
{
  const META = {
    radar: { file: 'radar.png', width: 1024, height: 1024 },
    transform: { pos_x: -1000, pos_y: 1000, scale: 2 },
    places: [
      { name: 'a_site', label: 'A Site', centroid: [-500, 500, 0], footprint: [[-600, 400], [-400, 400], [-400, 600], [-600, 600]] },
      { name: 'a_site', label: 'A Site', centroid: [-300, 500, 0], footprint: [[-320, 400], [-280, 400], [-280, 600], [-320, 600]] },
      { name: 'mid', label: 'Mid', centroid: [0, 0, 0], footprint: [[-100, -100], [100, -100], [100, 100], [-100, 100]] },
    ],
  };
  const realFetch = globalThis.fetch;
  const realImage = globalThis.Image;
  globalThis.Image = class {
    set src(v) {
      this._src = v;
    }
    get src() {
      return this._src;
    }
    decode() {
      return Promise.resolve(this);
    }
  };
  globalThis.fetch = async (url) =>
    String(url).endsWith('/meta.json') ? { ok: true, json: async () => META } : { ok: false };
  bindings.handlers.ListMapNames = () => ['de_dust2', 'de_mirage'];
  invalidate();
  const m = await mountComponent(panels['profile-positioning'], ctx(A));
  const pickMap = async (name) => {
    for (let i = 0; i < 30 && !m.target.querySelector(`#prof-pos-map option[value="${name}"]`); i++) await new Promise((r) => setTimeout(r, 10));
    const sel = m.target.querySelector('#prof-pos-map');
    sel.value = name;
    sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
    for (let i = 0; i < 30; i++) await new Promise((r) => setTimeout(r, 10));
  };
  check('Q: T54: before a map is picked the radar frame is already drawn (reserved)', !!m.target.querySelector('.heat-radar-reserve'), text(m.target).slice(0, 160));
  check('Q: T53: the map select sits in the heatmap control group', !!m.target.querySelector('.heat-controls #prof-pos-map'));
  // The floor/zones row is wrapped like the Team/Player row (HeatmapCard's
  // {#if showLayers || showMap}): before a map is picked there is no pack (no
  // floors) and the zones toggle is a map's own, so the empty row must not take
  // a gap in the controls box. Only the Kind/Side row is left standing here —
  // Team/Player and the round range are off on this card too.
  check(
    'Q: the floor/zones row is absent before a map is picked (one .heat-row: Kind and Side)',
    m.target.querySelectorAll('.heat-row').length === 1 &&
      !m.target.querySelector('#heat-zones') &&
      !m.target.querySelector('#heat-floor'),
    m.target.querySelectorAll('.heat-row').length + ' rows',
  );
  await pickMap('de_mirage');
  // Same row, once its condition holds: a picked map shows the zones toggle
  // (single-floor fixture pack → still no floor select), so the row exists.
  const zoneRow = m.target.querySelector('#heat-zones')?.closest('.heat-row');
  check(
    'Q: once a map is picked the floor/zones row is present (the zones toggle sits in it)',
    !!zoneRow && m.target.querySelectorAll('.heat-row').length === 2,
    m.target.querySelectorAll('.heat-row').length + ' rows',
  );
  // Zones are OFF by default on every heatmap surface (owner, 2026-12-12): the
  // Profile card, mounted fresh, reads its toggle unchecked — the overlay is a
  // viewing choice the user makes, never the opening state.
  check(
    'Q: the zones toggle reads OFF on the freshly mounted Profile card',
    m.target.querySelector('#heat-zones')?.checked === false,
    String(m.target.querySelector('#heat-zones')?.checked),
  );
  check('Q: T52: no zone table on the Profile card (zones are on the radar)', !m.target.querySelector('.heat-zone-table'));
  check('Q: T54: the reserved frame is replaced by the radar once a map is picked', !m.target.querySelector('.heat-radar-reserve') && !!m.target.querySelector('.heat-canvas-wrap'));
  await pickMap('de_dust2');
  check('Q: T52: still no zone table under de_dust2', !m.target.querySelector('.heat-zone-table'));
  check('Q: no pick-a-player hint on the Profile (the bound player is the zone subject)', !/Choose a player/.test(text(m.target)), text(m.target).slice(0, 120));
  // The Profile card lists the events of a region (listScope): with a raster on screen, a drag draws
  // the box and opens the list popup, which reads GetCareerHeatmapEvents for the box.
  const realRect = dom.window.HTMLCanvasElement.prototype.getBoundingClientRect;
  bindings.ProfileService.GetCareerHeatmap = () =>
    Promise.resolve({ kind: 'kd', w: 4, h: 4, max: 5, samples: 100, pad: 450, minX: -50, maxX: 50, minY: -50, maxY: 50, cells: Array.from({ length: 16 }, (_, i) => (i === 5 ? 5 : 0)) });
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = () => ({ left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200, x: 0, y: 0 });
  m.target.querySelector('.heat-generate').dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  for (let i = 0; i < 30; i++) await new Promise((r) => setTimeout(r, 10));
  check('Q: the profile card generates a raster (Clear is shown)', !!m.target.querySelector('.heat-clear'));
  const pcv = m.target.querySelector('canvas.heat-canvas');
  pcv.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, clientX: 20, clientY: 20 }));
  let listArgs = null;
  bindings.ProfileService.GetCareerHeatmapEvents = (...args) => {
    listArgs = args;
    return Promise.resolve({ rows: [], total: 0, truncated: false, limit: 500 });
  };
  pcv.dispatchEvent(new dom.window.MouseEvent('pointermove', { bubbles: true, clientX: 150, clientY: 150 }));
  pcv.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, clientX: 150, clientY: 150 }));
  for (let i = 0; i < 20; i++) await new Promise((r) => setTimeout(r, 10));
  check('Q: profile card: a drag draws the box', !!m.target.querySelector('.heat-selbox') || !!listArgs, text(m.target).slice(0, 120));
  check('Q: profile card: a drag lists the events of the box (career scope, the generating filter)',
    !!listArgs && listArgs[0] === A && listArgs[2] === 'de_dust2' && listArgs[4] === 'kd' && listArgs[6] && listArgs[6].minX <= listArgs[6].maxX,
    JSON.stringify(listArgs && listArgs.slice(0, 7)));
  check('Q: profile card: the popup shows the empty selection', text(document.body).includes('no events inside this selection'), text(document.body).slice(0, 160));
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = realRect;
  m.cleanup();
  globalThis.fetch = realFetch;
  globalThis.Image = realImage;
}

// --- AV. the player's picture beside the profile name: a circle when stored, nothing when not ---
console.log('AV. profile picture in the profile header');
{
  const { mount: mountAv, unmount: unmountAv } = await import('svelte');
  const AV = await import(pathToFileURL(h.bundle(resolve('src/lib/avatars.svelte.js'))).href);
  const PP = await import(pathToFileURL(h.bundle(resolve('src/lib/views/PlayerProfile.svelte'))).href);
  const realFetchAv = globalThis.fetch;
  const manifestFetch = (manifest) => async (url) =>
    String(url).endsWith('/api/avatars/manifest.json') ? { ok: true, json: async () => manifest } : { ok: false };
  const mountProfile = async () => {
    const target = document.createElement('div');
    document.body.appendChild(target);
    const instance = mountAv(PP.default, { target, props: { steamId: A, query: {}, nav: () => {} } });
    for (let i = 0; i < 20 && !target.querySelector('h1.prof-name'); i++) await new Promise((r) => setTimeout(r, 20));
    await new Promise((r) => setTimeout(r, 60));
    return { target, cleanup: () => { unmountAv(instance); target.remove(); } };
  };
  globalThis.fetch = manifestFetch({ [A]: `/api/avatars/${A}.png` });
  await AV.refreshAvatars();
  let m = await mountProfile();
  const hdr = m.target.querySelector('.prof-head');
  const avs = [...(hdr?.querySelectorAll('img.player-avatar') ?? [])];
  const name = hdr?.querySelector('h1.prof-name');
  check('AV: the profile header shows the stored picture as an img with the circle class',
    avs.length === 1 && avs[0].getAttribute('src') === `/api/avatars/${A}.png`, String(avs.length));
  check('AV: the picture sits directly before the player name in the header',
    avs.length === 1 && !!name && avs[0].nextElementSibling === name, text(hdr).slice(0, 120));
  m.cleanup();
  globalThis.fetch = manifestFetch({});
  await AV.refreshAvatars();
  m = await mountProfile();
  check('AV: with no stored picture the header shows the name and no img',
    !!m.target.querySelector('h1.prof-name') && m.target.querySelectorAll('img.player-avatar').length === 0, text(m.target).slice(0, 120));
  m.cleanup();
  globalThis.fetch = realFetchAv;
}

// C. the remaining panels draw at once: a read is held on its own promise, the frame draws with pending markers
// and no busy frame, and each value replaces its marker as its read resolves. A held answer is released in order.
// A release lets the held calls go and passes the later calls of the same read through: the drainer issues a
// batch's next chunk only after the previous one lands, so a held call can follow a released one.
function holdReads(owner, method) {
  const original = owner[method];
  const held = [];
  let released = false;
  owner[method] = (...args) =>
    released ? original(...args) : new Promise((resolve, reject) => held.push(() => original(...args).then(resolve, reject)));
  invalidate();
  return {
    release() {
      released = true;
      for (const go of held.splice(0)) go();
    },
    restore() {
      owner[method] = original;
      invalidate();
    },
  };
}
// A marker in flight is a pending dot; the yellow no-data dot (pending-dot-nodata) is the settled state of a read with nothing stored.
const dotsIn = (root) => root.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length;
const busy = (root) => !!root.querySelector('.load-busy');
const emptyRow = (root) => !!root.querySelector('tbody td[colspan]');

console.log('C1. match history: the headers draw at once, each match row fills in its stored cells as its read arrives');
{
  const profile = holdReads(bindings.ProfileService, 'GetProfile');
  const series = holdReads(bindings.MetricsService, 'GetMetricSeries');
  const m = await mountComponent(panels['profile-history'], ctx(A));
  check('C1 profile held: the six headers are drawn, no body row, no empty row, no busy frame', m.target.querySelectorAll('thead th').length === 6 && m.target.querySelectorAll('tbody tr').length === 0 && !emptyRow(m.target) && !busy(m.target), text(m.target).slice(0, 80));
  profile.release();
  await h.settle(40);
  check('C1 profile arrived: one row per match; its three stored cells are pending markers while the match reads are in flight', m.target.querySelectorAll('tbody tr').length === 2 && dotsIn(m.target) === 6, m.target.querySelectorAll('tbody tr').length + ' rows, ' + dotsIn(m.target) + ' markers');
  check('C1 no busy frame while the match reads are in flight', !busy(m.target));
  series.release();
  await h.settle(60);
  check('C1 the match reads arrive: no marker remains', dotsIn(m.target) === 0, dotsIn(m.target) + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  profile.restore();
  series.restore();
  const batch = await mountComponent(panels['profile-history'], ctx(A));
  check('C1 the final table matches the one-batch draw', text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
}

console.log('C2. openings: the headline cards and the per-match rates each fill in as their own read arrives');
{
  const values = holdReads(bindings.MetricsService, 'GetMetricValuesForPlayer');
  const profile = holdReads(bindings.ProfileService, 'GetProfile');
  const series = holdReads(bindings.MetricsService, 'GetMetricSeries');
  const m = await mountPanels([panels['profile-openings'], panels['profile-openings-bymatch']], ctx(A));
  check('C2 reads held: the headline cards are pending markers, no table row, no empty row, no busy frame', m.target.querySelectorAll('.stat-cell').length === 3 && dotsIn(m.target) === 3 && m.target.querySelectorAll('tbody tr').length === 0 && !emptyRow(m.target) && !busy(m.target), dotsIn(m.target) + ' markers');
  values.release();
  await h.settle(40);
  // The cells' state words queue behind the newest read (the held profile read): newest-wins across kinds
  // (metricvaluedrainer.js header), so the headline markers stay until that read lands.
  check('C2 headline values wait on the newest read: the three markers stay while the held profile read is the newest, the table waits on it too', dotsIn(m.target) === 3 && m.target.querySelectorAll('tbody tr').length === 0 && !emptyRow(m.target), dotsIn(m.target) + ' markers');
  profile.release();
  await h.settle(40);
  check('C2 profile arrived: one row per match, each rate a pending marker until its read lands', m.target.querySelectorAll('tbody tr').length === 2 && dotsIn(m.target) === 6, m.target.querySelectorAll('tbody tr').length + ' rows, ' + dotsIn(m.target) + ' markers');
  series.release();
  await h.settle(60);
  check('C2 match reads arrive: no marker remains and no busy frame', dotsIn(m.target) === 0 && !busy(m.target), dotsIn(m.target) + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  values.restore();
  profile.restore();
  series.restore();
  const batch = await mountPanels([panels['profile-openings'], panels['profile-openings-bymatch']], ctx(A));
  check('C2 the final panel matches the one-batch draw', text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
}

console.log('C3. clutches: the situation list and each match row fill in as their reads arrive');
{
  // The list fixture is set first, so the hold wraps it (a hold set before a fixture would be overwritten).
  const prevList = bindings.ProfileService.GetProfileClutches;
  bindings.ProfileService.GetProfileClutches = (sid) =>
    Promise.resolve(sid === A ? [
      { matchId: 11, date: '2026-02-01', round: 3, size: 2, steamId: A, name: 'Alice', startTick: 200, endTick: 400, bombState: 'carried', equip: 4000, won: true, killTicks: '[300,400]' },
      { matchId: 12, date: '2026-03-05', round: 2, size: 4, steamId: A, name: 'Alice', startTick: 50, endTick: 90, bombState: 'planted', equip: 2500, won: true, killTicks: '[60]' },
    ] : []);
  const list = holdReads(bindings.ProfileService, 'GetProfileClutches');
  const matchRead = holdReads(bindings.MatchService, 'GetMatches');
  invalidate();
  const m = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(A));
  check('C3 list held: no list table, no empty note (the list is pending), no busy frame', m.target.querySelectorAll('table').length === 0 && !m.target.textContent.includes('No clutches') && !busy(m.target), text(m.target).slice(-80));
  list.release();
  await h.settle(40);
  // Each row's three standard cells (score line, map, date) are pending markers until its match read lands; the cards wait on the newest read too.
  check('C3 list arrived: two rows, each standard cell a pending marker until its match reads', m.target.querySelectorAll('table tbody tr').length === 2 && m.target.querySelectorAll('table tbody .pending-dot:not(.pending-dot-nodata)').length === 6, m.target.querySelectorAll('table tbody tr').length + ' rows, ' + dotsIn(m.target) + ' markers');
  matchRead.release();
  await h.settle(60);
  check('C3 match reads arrive: no marker remains, the rows show the match maps', dotsIn(m.target) === 0 && rowsOf(m.target).length === 2, dotsIn(m.target) + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  list.restore(); // back to the fixture: the one-batch draw below reads the same list
  matchRead.restore();
  const batch = await mountPanels([panels['profile-clutches'], panels['profile-clutches-situations']], ctx(A));
  check('C3 the final panel matches the one-batch draw', text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
  bindings.ProfileService.GetProfileClutches = prevList;
  invalidate();
}

console.log('C4. records: each card value and its match fill in as their reads arrive');
{
  const values = holdReads(bindings.MetricsService, 'GetMetricValuesForPlayer');
  const matchRead = holdReads(bindings.MatchService, 'GetMatches');
  const m = await mountComponent(panels['profile-records'], ctx(A));
  check('C4 values held: the five cards are drawn with pending markers and no busy frame', m.target.querySelectorAll('.stat-cell').length === 5 && dotsIn(m.target) > 0 && !busy(m.target), dotsIn(m.target) + ' markers');
  values.release();
  await h.settle(40);
  check('C4 values arrived, match reads held: the match of each card is a pending marker, no busy frame', dotsIn(m.target) > 0 && !busy(m.target), dotsIn(m.target) + ' markers');
  matchRead.release();
  await h.settle(60);
  check('C4 match reads arrive: no marker remains', dotsIn(m.target) === 0, dotsIn(m.target) + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  values.restore();
  matchRead.restore();
  const batch = await mountComponent(panels['profile-records'], ctx(A));
  check('C4 the final panel matches the one-batch draw', text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
}

console.log('C5. trend: the chart area is a pending marker until the trend read lands; no busy frame');
{
  const trend = holdReads(bindings.ProfileService, 'GetCareerTrend');
  const m = await mountComponent(panels['profile-trend'], ctx(A));
  check('C5 trend held: the chart area is the pending marker, no strip, no busy frame', !!m.target.querySelector('.prof-trend-pending .pending-dot') && m.target.querySelectorAll('.prof-strip-cell').length === 0 && !busy(m.target), text(m.target).slice(0, 80));
  trend.release();
  await h.settle(60);
  check('C5 trend arrived: the marker is gone and the outcome strip is drawn', !m.target.querySelector('.prof-trend-pending') && m.target.querySelectorAll('.prof-strip-cell').length > 0, String(m.target.querySelectorAll('.prof-strip-cell').length));
  m.cleanup();
  trend.restore();
}

console.log('C6. opponents and teammates: the rows draw from their reads; each name is a pending marker until the player list lands');
for (const name of ['profile-opponents', 'profile-teammates']) {
  const values = holdReads(bindings.MetricsService, 'GetMetricValuesForPlayer');
  const players = holdReads(bindings.ProfileService, 'ListPlayers');
  const m = await mountComponent(panels[name], ctx(A));
  check(`C6 ${name}: the table draws its headers with no row and no empty row while its reads are held, no busy frame`, m.target.querySelectorAll('thead th').length > 0 && m.target.querySelectorAll('tbody tr').length === 0 && !emptyRow(m.target) && !busy(m.target), name);
  values.release();
  await h.settle(40);
  const rows = m.target.querySelectorAll('tbody tr').length;
  // The rows wait on the newest read (the held player list): newest-wins across kinds (metricvaluedrainer.js header).
  check(`C6 ${name}: the rows wait on the newest read: the held player list holds them back, no empty row`, rows === 0 && !emptyRow(m.target), rows + ' rows, ' + dotsIn(m.target) + ' markers');
  players.release();
  await h.settle(60);
  check(`C6 ${name}: the player list arrives: the rows are drawn, no marker remains and no busy frame`, m.target.querySelectorAll('tbody tr').length > 0 && dotsIn(m.target) === 0 && !busy(m.target), dotsIn(m.target) + ' markers');
  m.cleanup();
  values.restore();
  players.restore();
}

console.log('C7. utility, trades and economy: the cards draw with pending markers until their stored reads land; no busy frame');
for (const name of ['profile-utility', 'profile-trades', 'profile-economy']) {
  const values = holdReads(bindings.MetricsService, 'GetMetricValuesForPlayer');
  const m = await mountComponent(panels[name], ctx(A));
  check(`C7 ${name}: held reads draw pending markers and no busy frame`, dotsIn(m.target) > 0 && !busy(m.target), dotsIn(m.target) + ' markers');
  values.release();
  await h.settle(60);
  check(`C7 ${name}: the values arrive, no marker remains`, dotsIn(m.target) === 0, dotsIn(m.target) + ' markers');
  const streamed = text(m.target);
  m.cleanup();
  values.restore();
  const batch = await mountComponent(panels[name], ctx(A));
  check(`C7 ${name}: the final panel matches the one-batch draw`, text(batch.target) === streamed, streamed.slice(0, 120));
  batch.cleanup();
}

console.log('C8. positioning: the map control is drawn while the map list is held, and lists the maps when it lands; no busy frame');
{
  const maps = holdReads(bindings.LibraryService, 'ListMapNames');
  const m = await mountComponent(panels['profile-positioning'], ctx(A));
  check('C8 map list held: the map select is drawn with its unset option only, no busy frame', !!m.target.querySelector('#prof-pos-map') && m.target.querySelectorAll('#prof-pos-map option').length === 1 && !busy(m.target), String(m.target.querySelectorAll('#prof-pos-map option').length));
  maps.release();
  await h.settle(60);
  check('C8 map list arrives: the select lists the maps', m.target.querySelectorAll('#prof-pos-map option').length > 1, String(m.target.querySelectorAll('#prof-pos-map option').length));
  m.cleanup();
  maps.restore();
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
dom.window.close();
process.exit(failures || h.escaped.length ? 1 : 0);
