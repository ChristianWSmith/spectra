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
//   D. history: K/D/A, ADR and KAST are match-bound reads of the player's rows;
//   E. the context picks the player: the same panels for another player show
//      that player's rows, or the honest empty text, never the other's rows;
//   L. utility (P7): the grouped career utility values, each in its format, a row
//      with no value the dash, and another player's rows never shown;
//   S. style (P3): the frequency and share rows, each in its format, an absent row
//      the dash, and another player's values never shown;
//   P6. economy: the round win rate, rounds and average equipment per buy class in class
//      order, an absent class the dash, and another player's values never shown.
//
// Run (from frontend/):  node test/profile-panels.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';

const A = '76561198000000001';
const B = '76561198000000002';

// jsdom ships no ResizeObserver: the trend's EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const h = await boot('profile-panels');
const { bindings, services, panels, mountComponent, dom } = h;
const { invalidate } = services;

// --- the scripted backend -----------------------------------------------------
const DEFS = [
  { id: 82, name: 'career_matches', title: 'Matches played', scope: 'profile', format: 'int', doc: 'career doc' },
  { id: 83, name: 'win_pct', title: 'Win %', scope: 'profile', format: 'percent', doc: '' },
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
  { id: 1, name: 'adr', title: 'ADR', scope: 'match', format: 'float1', doc: '' },
  { id: 2, name: 'kast', title: 'KAST%', scope: 'match', format: 'percent', doc: '' },
  { id: 3, name: 'kills', title: 'Kills', scope: 'match', format: 'int', doc: '' },
  { id: 4, name: 'deaths', title: 'Deaths', scope: 'match', format: 'int', doc: '' },
  { id: 5, name: 'assists', title: 'Assists', scope: 'match', format: 'int', doc: '' },
  { id: 6, name: 'match_kpr', title: 'Match kills per round', scope: 'match', format: 'float2', doc: '' },
  { id: 7, name: 'match_dpr', title: 'Match deaths per round', scope: 'match', format: 'float2', doc: '' },
  { id: 8, name: 'kd', title: 'K/D', scope: 'match', format: 'float2', doc: '' },
  { id: 9, name: 'match_won', title: 'Match won', scope: 'match', format: 'int', doc: '' },
  { id: 15, name: 'opening_success_rate', title: 'Opening success rate', scope: 'match', format: 'percent', doc: '' },
  { id: 108, name: 'match_clutch_win_rate', title: 'Clutch win % in match', scope: 'match', format: 'percent', doc: '' },
  { id: 10, name: 'side_rounds', title: 'Rounds', scope: 'profile', format: 'int', partition: 'side' },
  { id: 11, name: 'side_win_pct', title: 'Round win %', scope: 'profile', format: 'percent', partition: 'side' },
  { id: 12, name: 'side_adr', title: 'ADR', scope: 'profile', format: 'float1', partition: 'side' },
  { id: 13, name: 'side_kast', title: 'KAST%', scope: 'profile', format: 'percent', partition: 'side' },
  { id: 14, name: 'side_kd', title: 'K/D', scope: 'profile', format: 'float2', partition: 'side' },
  { id: 20, name: 'map_matches', title: 'Matches', scope: 'profile', format: 'int', partition: 'map' },
  { id: 21, name: 'map_wins', title: 'Wins', scope: 'profile', format: 'int', partition: 'map' },
  { id: 22, name: 'map_adr', title: 'ADR', scope: 'profile', format: 'float1', partition: 'map' },
  { id: 23, name: 'map_win_pct', title: 'Win %', scope: 'profile', format: 'percent', partition: 'map' },
  { id: 30, name: 'weapon_kills', title: 'Weapon kills', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 31, name: 'weapon_damage', title: 'Weapon damage', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 32, name: 'weapon_headshots', title: 'Weapon headshots', scope: 'profile', format: 'int', partition: 'weapon' },
  { id: 33, name: 'weapon_hit_location', title: 'Weapon hit locations', scope: 'profile', format: 'percent', doc: 'hit share per weapon' },
  { id: 100, name: 'aim_engagements', title: 'Engagements', scope: 'profile', format: 'int', doc: '' },
  { id: 101, name: 'aim_ttd_ms', title: 'Time to damage', scope: 'profile', format: 'int', doc: '' },
  { id: 102, name: 'aim_ttk_ms', title: 'Time to kill', scope: 'profile', format: 'int', doc: '' },
  { id: 103, name: 'aim_ttfs_ms', title: 'Time to first shot', scope: 'profile', format: 'int', doc: '' },
  { id: 104, name: 'aim_crosshair_median_deg', title: 'Crosshair placement (median)', scope: 'profile', format: 'float1', doc: '' },
  { id: 105, name: 'aim_accuracy', title: 'Accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 106, name: 'aim_head_accuracy', title: 'Head accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 107, name: 'aim_spray_accuracy', title: 'Spray accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 175, name: 'aim_spotted_accuracy', title: 'Spotted accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 176, name: 'aim_spotted_head_accuracy', title: 'Spotted head accuracy', scope: 'profile', format: 'percent', doc: '' },
  { id: 110, name: 'profile_window_mean_20', title: 'Mean over last 20 matches', scope: 'profile', format: 'float2', doc: '' },
  // P11 teammates and matchups (dim = partner or opponent steam id).
  { id: 120, name: 'teammate_win_with', title: 'Round win rate with a teammate', scope: 'profile', format: 'percent', doc: 'with formula' },
  { id: 121, name: 'teammate_win_without', title: 'Round win rate without a teammate', scope: 'profile', format: 'percent', doc: 'without formula' },
  { id: 125, name: 'teammate_matches', title: 'Matches together with a teammate', scope: 'profile', format: 'int', doc: 'matches doc' },
  { id: 122, name: 'matchup_kills', title: 'Kills of opponent', scope: 'profile', format: 'int', doc: 'kills doc' },
  { id: 123, name: 'matchup_deaths', title: 'Deaths to opponent', scope: 'profile', format: 'int', doc: 'deaths doc' },
  { id: 124, name: 'matchup_kd', title: 'Matchup K/D', scope: 'profile', format: 'float2', doc: 'kd doc' },
  { id: 126, name: 'matchup_matches', title: 'Matches against opponent', scope: 'profile', format: 'int', doc: 'matches doc' },
  // P13 records (all time, no partition; the value is the record).
  { id: 130, name: 'record_most_kills', title: 'Most kills in a match', scope: 'profile', format: 'int', doc: '' },
  { id: 131, name: 'record_highest_kd', title: 'Highest K/D in a match', scope: 'profile', format: 'float2', doc: '' },
  { id: 132, name: 'record_most_clutch_wins', title: 'Most clutch wins in a match', scope: 'profile', format: 'int', doc: '' },
  { id: 133, name: 'record_longest_win_streak', title: 'Longest win streak', scope: 'profile', format: 'int', doc: '' },
  { id: 134, name: 'record_opening_success', title: 'Highest opening success in a match', scope: 'profile', format: 'percent', doc: '' },
  // P13 match companions: value = the match id that sets each record (dim '').
  { id: 135, name: 'record_most_kills_match', title: 'Match: most kills', scope: 'profile', format: 'int', doc: '' },
  { id: 136, name: 'record_highest_kd_match', title: 'Match: highest K/D', scope: 'profile', format: 'int', doc: '' },
  { id: 137, name: 'record_most_clutch_wins_match', title: 'Match: most clutch wins', scope: 'profile', format: 'int', doc: '' },
  { id: 138, name: 'record_longest_win_streak_match', title: 'Match: longest win streak', scope: 'profile', format: 'int', doc: '' },
  { id: 139, name: 'record_opening_success_match', title: 'Match: highest opening success', scope: 'profile', format: 'int', doc: '' },
  // P4 openings: the career opener wins (profile), and the match-scope attempt and death rates.
  { id: 140, name: 'career_opener_wins', title: 'Opener wins', scope: 'profile', format: 'int', doc: 'opener doc' },
  { id: 141, name: 'opening_attempt_rate', title: 'Opening attempt rate', scope: 'match', format: 'percent', doc: '' },
  { id: 142, name: 'opening_death_rate', title: 'Opening death rate', scope: 'match', format: 'percent', doc: '' },
  // P5 clutches: the by-size situation count and win rate (profile, partition size).
  { id: 143, name: 'clutch_situations_by_size', title: 'Clutch situations by size', scope: 'profile', format: 'int', partition: 'size', doc: 'situations doc' },
  { id: 144, name: 'clutch_win_rate_by_size', title: 'Clutch win % by size', scope: 'profile', format: 'percent', partition: 'size', doc: 'win doc' },
  // P4 and P5 extension: the career opening rates (profile) and the losses by size (profile, partition size).
  { id: 145, name: 'career_opening_attempt_rate', title: 'Opening attempts per round', scope: 'profile', format: 'percent', doc: '' },
  { id: 146, name: 'career_opening_death_rate', title: 'Opening deaths per round', scope: 'profile', format: 'percent', doc: '' },
  { id: 147, name: 'career_traded_opening_death_rate', title: 'Traded opening death rate', scope: 'profile', format: 'percent', doc: '' },
  { id: 148, name: 'clutch_losses_by_size', title: 'Clutches lost by size', scope: 'profile', format: 'int', partition: 'size', doc: 'losses doc' },
  // P7 utility: the career utility metrics (profile scope, one value each).
  { id: 150, name: 'career_flash_success_rate', title: 'Flash success rate', scope: 'profile', format: 'percent', doc: 'flash doc' },
  { id: 151, name: 'career_enemies_blinded_per_flash', title: 'Enemies blinded per flash', scope: 'profile', format: 'float2', doc: '' },
  { id: 152, name: 'career_enemy_blind_time_per_flash', title: 'Enemy blind time per flash', scope: 'profile', format: 'float2', doc: '' },
  { id: 153, name: 'career_blind_kills', title: 'Blind kills', scope: 'profile', format: 'int', doc: '' },
  { id: 154, name: 'career_flash_assists', title: 'Flash assists', scope: 'profile', format: 'int', doc: '' },
  { id: 155, name: 'career_self_flashes', title: 'Self-flashes', scope: 'profile', format: 'int', doc: '' },
  { id: 182, name: 'career_team_flash_rate', title: 'Team flash rate', scope: 'profile', format: 'float2', doc: '' },
  { id: 156, name: 'career_he_damage_per_he', title: 'HE damage per HE', scope: 'profile', format: 'float1', doc: '' },
  { id: 157, name: 'career_utility_damage_per_round', title: 'Utility damage per round', scope: 'profile', format: 'float1', doc: '' },
  { id: 158, name: 'career_unused_utility_per_round', title: 'Unused utility per round', scope: 'profile', format: 'currency', doc: '' },
  { id: 159, name: 'career_flashes_thrown', title: 'Flashes thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 160, name: 'career_smokes_thrown', title: 'Smokes thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 161, name: 'career_he_thrown', title: 'HE thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 162, name: 'career_molotovs_thrown', title: 'Molotovs and incendiaries thrown', scope: 'profile', format: 'int', doc: '' },
  { id: 163, name: 'career_decoys_thrown', title: 'Decoys thrown', scope: 'profile', format: 'int', doc: '' },
  // P3 style: the share and frequency rows (opening attempts is id 145, read by P4).
  { id: 164, name: 'career_trade_involvement_per_round', title: 'Trade involvement per round', scope: 'profile', format: 'float2', doc: '' },
  { id: 173, name: 'career_trade_rate', title: 'Trade rate', scope: 'profile', format: 'percent', doc: '' },
  { id: 177, name: 'career_trade_opps', title: 'Trade opportunities', scope: 'profile', format: 'int', doc: '' },
  { id: 178, name: 'career_trade_kills', title: 'Trade kills', scope: 'profile', format: 'int', doc: '' },
  { id: 179, name: 'career_trade_attempt_rate', title: 'Trade attempt rate', scope: 'profile', format: 'percent', doc: '' },
  { id: 180, name: 'career_traded_deaths', title: 'Traded deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 181, name: 'career_trade_rate_deaths', title: 'Traded-death rate', scope: 'profile', format: 'percent', doc: '' },
  { id: 165, name: 'career_kill_after_death_share', title: 'Trade-kill share', scope: 'profile', format: 'percent', doc: '' },
  { id: 166, name: 'career_utility_enabled_kill_share', title: 'Utility-enabled kill share', scope: 'profile', format: 'percent', doc: '' },
  { id: 167, name: 'career_damage_share', title: 'Damage share', scope: 'profile', format: 'percent', doc: '' },
  { id: 168, name: 'career_assist_share', title: 'Assist share', scope: 'profile', format: 'percent', doc: '' },
  // P4 openings by side: the career opening attempts partitioned by side (dim = ct or t).
  { id: 169, name: 'career_opening_attempts_by_side', title: 'Career opening attempts by side', scope: 'profile', format: 'int', partition: 'side', doc: 'attempts by side doc' },
  // P6 economy: the round win rate per buy class (profile scope, dim = class).
  { id: 170, name: 'buy_class_win_rate', title: 'Round win rate by buy class', scope: 'profile', format: 'percent', partition: 'class', doc: 'buy class doc' },
  { id: 171, name: 'buy_class_rounds', title: 'Rounds by buy class', scope: 'profile', format: 'int', partition: 'class', doc: 'buy class rounds doc' },
  { id: 172, name: 'buy_class_avg_equip', title: 'Average equipment by buy class', scope: 'profile', format: 'currency', partition: 'class', doc: 'buy class equip doc' },
  // Surfaced metrics (PV-01 seeds): one definition each, the formats the stored catalog carries.
  { id: 230, name: 'side_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', partition: 'side', doc: 'side kpr doc' },
  { id: 231, name: 'side_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', partition: 'side', doc: 'side dpr doc' },
  { id: 232, name: 'side_apr', title: 'Assists per round', scope: 'profile', format: 'float2', partition: 'side', doc: '' },
  { id: 233, name: 'side_plus_minus', title: 'Plus-minus by side', scope: 'profile', format: 'int', partition: 'side', doc: '' },
  { id: 234, name: 'aim_crosshair_spread_deg', title: 'Crosshair placement (spread)', scope: 'profile', format: 'float1', doc: '' },
  { id: 235, name: 'counter_strafe_rate', title: 'Counter-strafing rate', scope: 'profile', format: 'percent', doc: 'counter doc' },
  { id: 236, name: 'aim_ttd_ms_by_weapon', title: 'Time to damage by weapon', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 237, name: 'aim_ttk_ms_by_weapon', title: 'Time to kill by weapon', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 238, name: 'weapon_shots', title: 'Weapon shots', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 239, name: 'weapon_hits', title: 'Weapon hits', scope: 'profile', format: 'int', partition: 'weapon', doc: '' },
  { id: 240, name: 'weapon_accuracy', title: 'Weapon accuracy', scope: 'profile', format: 'percent', partition: 'weapon', doc: '' },
  { id: 241, name: 'weapon_hs_pct', title: 'Weapon headshot %', scope: 'profile', format: 'percent', partition: 'weapon', doc: '' },
  { id: 242, name: 'career_opening_deaths_by_side', title: 'Career opening deaths by side', scope: 'profile', format: 'int', partition: 'side', doc: '' },
  { id: 243, name: 'career_apr', title: 'Assists per round', scope: 'profile', format: 'float2', doc: 'apr doc' },
  { id: 244, name: 'flashed_times', title: 'Times flashed', scope: 'profile', format: 'int', doc: '' },
  { id: 245, name: 'career_unused_utility_value_per_death', title: 'Unused utility per death', scope: 'profile', format: 'currency', doc: '' },
  { id: 246, name: 'untraded_deaths', title: 'Untraded deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 247, name: 'kill_conversion', title: 'Kill conversion %', scope: 'profile', format: 'percent', doc: '' },
  { id: 248, name: 'dmg_no_kill', title: 'Damage no kill', scope: 'profile', format: 'int', doc: '' },
  { id: 249, name: 'rounds_with_assist', title: 'Assist rounds', scope: 'profile', format: 'int', doc: '' },
  { id: 250, name: 'clutch_avg_size', title: 'Avg clutch size', scope: 'profile', format: 'float1', doc: '' },
  { id: 251, name: 'clutch_avg_hp', title: 'Avg clutch HP', scope: 'profile', format: 'float1', doc: '' },
  { id: 252, name: 'clutch_avg_equip', title: 'Avg clutch equip', scope: 'profile', format: 'currency', doc: '' },
  { id: 253, name: 'map_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 254, name: 'map_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 255, name: 'map_apr', title: 'Assists per round', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 256, name: 'map_kd', title: 'K/D', scope: 'profile', format: 'float2', partition: 'map', doc: '' },
  { id: 257, name: 'zone_kills', title: 'Zone kills', scope: 'profile', format: 'int', doc: '' },
  { id: 258, name: 'zone_deaths', title: 'Zone deaths', scope: 'profile', format: 'int', doc: '' },
  { id: 259, name: 'eco_force_win_rate', title: 'Eco and force win rate', scope: 'profile', format: 'percent', doc: '' },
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
  // P6 economy: player A has save, pistol, eco and full (no force row); player B has save and force.
  { metricId: 170, subjectKey: A, dim: 'save', value: 0.2, valueKey: '', n: 10 },
  { metricId: 170, subjectKey: A, dim: 'pistol', value: 0.5, valueKey: '', n: 2 },
  { metricId: 170, subjectKey: A, dim: 'eco', value: 0.4, valueKey: '', n: 5 },
  { metricId: 170, subjectKey: A, dim: 'full', value: 0.75, valueKey: '', n: 8 },
  { metricId: 170, subjectKey: B, dim: 'save', value: 0.99, valueKey: '', n: 99 },
  { metricId: 170, subjectKey: B, dim: 'force', value: 0.1, valueKey: '', n: 4 },
  // P6 economy counts and equipment: player A's rounds per class and average equipment; B's save and force.
  { metricId: 171, subjectKey: A, dim: 'save', value: 10, valueKey: '', n: 10 },
  { metricId: 171, subjectKey: A, dim: 'pistol', value: 2, valueKey: '', n: 2 },
  { metricId: 171, subjectKey: A, dim: 'eco', value: 5, valueKey: '', n: 5 },
  { metricId: 171, subjectKey: A, dim: 'full', value: 8, valueKey: '', n: 8 },
  { metricId: 171, subjectKey: B, dim: 'save', value: 99, valueKey: '', n: 99 },
  { metricId: 171, subjectKey: B, dim: 'force', value: 4, valueKey: '', n: 4 },
  { metricId: 172, subjectKey: A, dim: 'save', value: 1500, valueKey: '', n: 10 },
  { metricId: 172, subjectKey: A, dim: 'pistol', value: 700, valueKey: '', n: 2 },
  { metricId: 172, subjectKey: A, dim: 'eco', value: 1000, valueKey: '', n: 5 },
  { metricId: 172, subjectKey: A, dim: 'full', value: 3000, valueKey: '', n: 8 },
  { metricId: 172, subjectKey: B, dim: 'save', value: 800, valueKey: '', n: 99 },
  { metricId: 172, subjectKey: B, dim: 'force', value: 2200, valueKey: '', n: 4 },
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
  { metricId: 247, subjectKey: A, dim: '', value: 0.3, valueKey: '', n: 9 },
  { metricId: 248, subjectKey: A, dim: '', value: 800, valueKey: '', n: 9 },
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
  ...['match_kpr', 'match_dpr', 'kd', 'adr', 'match_won', 'kast', 'opening_success_rate'].map((dim) => ({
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
  { metricId: 120, subjectKey: A, dim: P_BEA, value: 0.6, valueKey: '', n: 10 },
  { metricId: 121, subjectKey: A, dim: P_BEA, value: 0.5, valueKey: '', n: 10 },
  { metricId: 120, subjectKey: A, dim: P_CAL, value: 0.4, valueKey: '', n: 8 },
  { metricId: 121, subjectKey: A, dim: P_CAL, value: 0.7, valueKey: '', n: 8 },
  { metricId: 120, subjectKey: A, dim: P_DEE, value: 0.5, valueKey: '', n: 4 },
  { metricId: 121, subjectKey: A, dim: P_ELI, value: 0.45, valueKey: '', n: 4 },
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
];

function script() {
  bindings.MetricsService.ListMetrics = () => Promise.resolve(DEFS);
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) =>
    Promise.resolve([...CAREER, ...EXTRA].filter((r) => ids.includes(r.metricId)));
  bindings.MetricsService.GetMetricValuesForMatch = (matchId, ids) =>
    Promise.resolve((MATCH_ROWS[matchId] || []).filter((r) => ids.includes(r.metricId)).map((r) => ({ ...r, matchId })));
  bindings.MetricsService.GetMetricComputeState = () => Promise.resolve(STATES);
  // The scoped read answers from the same states (every player reads them).
  bindings.MetricsService.GetMetricStates = (scope, id) => bindings.MetricsService.GetMetricComputeState(scope, id);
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
        { matchId: 1, extractedAt: '2026-03-03T10:00:00Z', map: 'de_mirage', win: true, side: 'ct', scoreCT: 13, scoreT: 8, startSide: 'ct', adr: 40, kastPct: 70 },
        { matchId: 2, extractedAt: '2026-03-01T10:00:00Z', map: 'de_cache', win: false, side: 't', scoreCT: 13, scoreT: 10, startSide: 't', adr: 35, kastPct: 60 },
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
const rowsOf = (root) => [...root.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
// A card panel's rows: each stat cell's label and value (the stat-grid pattern).
const cardsOf = (root) => [...root.querySelectorAll('.stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);

script();

console.log('A. summary cells (P1): six cells and the ADR spread cell, values, sample lines, all time, a behind chip');
{
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map((c) => text(c.children[1]));
  const samples = cells.map((c) => text(c.querySelector('.prof-sample')));
  check('eight P1 cells: the APR card beside the rates, and the ADR spread cell for the bound player', cells.length === 8, JSON.stringify(cells.map(text)));
  check('KPR and DPR share one cell, two values', values[0] === '0.75 / 0.62', values[0]);
  check('APR is its own card; K/D and ADR share a cell; the behind K/D is a chip, ADR its value', values[1] === '0.35' && !!cells[2].querySelector('.chip.status') && text(cells[2].querySelector('.chip.status')) === 'behind' && values[2].includes('37.2'), values[1]);
  check('the behind chip carries the design copy as the cell title', cells[2].getAttribute('title') === 'value not available yet — recompute pending', cells[2].getAttribute('title') || '');
  check('Win % renders the stored fraction as a percent, with wins of matches', values[3] === '50%' && samples[3] === '1 win of 2 matches', values[3] + ' | ' + samples[3]);
  check('KAST renders its percent; the match count is not repeated on the tile (PF-07)', values[4] === '70%' && !samples[4], values[4] + ' | ' + samples[4]);
  check('the match count is shown once, in the grid header', text(m.target.querySelector('.prof-grid-sample')) === '2 matches', text(m.target.querySelector('.prof-grid-sample')));
  check('opening success renders its percent, sample in openings', values[5] === '40%' && samples[5] === '5 openings', values[5] + ' | ' + samples[5]);
  check('clutch NULL is the dash, sample in clutches', values[6] === '—' && samples[6] === '0 clutches', values[6] + ' | ' + samples[6]);
  check('Career is all time (CR-112): no cell carries a baseline line and the panel has no basis line', m.target.querySelectorAll('.prof-baseline').length === 0 && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 160));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-career'], ctx(B));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map((c) => text(c.children[1]));
  check('the same panel for another player shows that player (ADR 80.0, 4 wins of 9 matches)', values[2].includes('80.0') && text(cells[3].querySelector('.prof-sample')) === '4 wins of 9 matches', JSON.stringify(values));
  check('a metric with no row for this player is the dash, never another player’s value', values[3] === '—' && values[4] === '—', JSON.stringify(values));
  m.cleanup();
}

console.log('B. trend (P2): the chart, the outcome strip, the window line and the honest note under ten matches');
{
  const m = await mountComponent(panels['profile-trend'], ctx(A));
  check('the chart mounts as an EChart figure with its summary', !!m.target.querySelector('figure.echart figcaption.summary'), text(m.target).slice(0, 160));
  const summary = text(m.target.querySelector('figcaption.summary'));
  check('the summary names the min and the max of the metric', summary.includes('35.0') && summary.includes('40.0'), summary);
  const strip = [...m.target.querySelectorAll('.prof-strip-cell')].map(text);
  check('the outcome strip: one cell per match, W then L (date order of the trend)', JSON.stringify(strip) === JSON.stringify(['W', 'L']), JSON.stringify(strip));
  check('a note says there are not enough matches for the rolling mean', text(m.target).includes('Not enough matches for a trend (2 of 10)'));
  check('View as table is offered', [...m.target.querySelectorAll('button')].some((b) => text(b) === 'View as table'));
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
  check('the trend read takes the scope window, map and side', calls.some((a) => a[1] === 'adr' && a[2] === '2' && a[3] === 'all' && a[4] === 'all'), JSON.stringify(calls));
  m.cleanup();
  bindings.ProfileService.GetCareerTrend = prev;
}
console.log('C. sides, maps and weapons: stored dim rows, zero shows as 0, NULL as the dash');
{
  const m = await mountComponent(panels['profile-sides'], ctx(A));
  const rows = rowsOf(m.target);
  check('CT row: rounds, win %, ADR, APR, KAST, K/D, KPR, DPR, +/- from the stored side rows', JSON.stringify(rows[0]) === JSON.stringify(['CT', '10', '25%', '41.0', '0.20', '60%', '1.25', '0.80', '0.50', '3']), JSON.stringify(rows[0]));
  check('T row: a NULL K/D is the dash, never 0', rows[1] && rows[1][6] === '—', JSON.stringify(rows[1]));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-maps'], ctx(A));
  const rows = rowsOf(m.target);
  check('maps sort by matches (de_mirage first) and show their stored cells: the stored win rate, not a win count', JSON.stringify(rows) === JSON.stringify([['de_mirage', '2', '1', '50%', '38.5', '0.70', '0.60', '0.30', '1.20'], ['de_cache', '1', '0', '0%', '0.0', '—', '—', '—', '—']]), JSON.stringify(rows));
  // The zone cards: one per stored zone dim, its kills as the value and its deaths underneath.
  const zoneCards = [...m.target.querySelectorAll('.prof-zones .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-zone-deaths'))]);
  check('zones: one card per stored zone, kills as the value and deaths beneath', JSON.stringify(zoneCards) === JSON.stringify([['A site', '14', 'Deaths 9'], ['B site', '6', 'Deaths 2']]), JSON.stringify(zoneCards));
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
  check('weapons sort by kills; a NULL damage is the dash, the thousands group', JSON.stringify(rows.map((r) => r.slice(0, 4))) === JSON.stringify([['ak47', '30', '4,200', '12'], ['awp', '5', '—', '2']]), JSON.stringify(rows));
  const heads = [...m.target.querySelectorAll('thead th')].map(text);
  check('the hit-location groups from the catalog after HS: the body groups only, no Generic or Unknown', JSON.stringify(heads.slice(8)) === JSON.stringify(['Head', 'Chest', 'Stomach', 'Left arm', 'Right arm', 'Left leg', 'Right leg']), JSON.stringify(heads));
  check('no Generic or Unknown toggle is offered (the groups are not surfaced)', m.target.querySelector('button.hit-toggle') === null, String(m.target.querySelector('button.hit-toggle')));
  check('every row has fifteen cells (weapon, seven metrics, seven groups)', rows.every((r) => r.length === 15), JSON.stringify(rows[0]));
  check('the shot columns: HS % and shots, hits and accuracy (ak47 24%, 120, 50, 40%; awp accuracy NULL is the dash)', JSON.stringify(rows[0].slice(3, 8)) === JSON.stringify(['12', '24%', '120', '50', '40%']) && JSON.stringify(rows[1].slice(3, 8)) === JSON.stringify(['2', '10%', '30', '12', '—']), JSON.stringify(rows.map((r) => r.slice(3, 8))));
  check('every hit-location share is a pie: one svg per share (the percent cells), its ring drawn', m.target.querySelectorAll('tbody svg.prof-pie').length === rows.flatMap((r) => r.slice(8)).filter((v) => v.endsWith('%')).length && m.target.querySelectorAll('tbody svg.prof-pie').length > 0 && m.target.querySelector('tbody svg.prof-pie circle.prof-pie-slice[stroke-dasharray]') !== null);

  check('a hit-location cell is the stored share as a percent (ak47 Head 25%, Chest 75%)', rows[0][8] === '25%' && rows[0][9] === '75%', JSON.stringify(rows[0]));
  check('a weapon with no row for a group is an empty circle, 0% (CR3-111: no dash for zeroes; awp has Head only: Head is 50%)', rows[1][8] === '50%' && rows[1].slice(9).every((c) => c === '0%'), JSON.stringify(rows[1]));
  // XC-05: the header sort orders the chosen rows (headers: Weapon, Kills, Damage, HS, then the hit groups).
  const weaponNames = () => rowsOf(m.target).map((r) => r[0]);
  const headSort = (i) => m.target.querySelectorAll('thead th')[i].getAttribute('aria-sort');
  check('weapons: the default order is kills descending, and the Kills header says so', JSON.stringify(weaponNames()) === JSON.stringify(['ak47', 'awp']) && headSort(1) === 'descending' && headSort(0) === 'none');
  clickEl(m.target.querySelectorAll('thead th button')[1]);
  await tick();
  check('weapons: a click on Kills flips it to ascending (awp, 5 kills, before ak47)', JSON.stringify(weaponNames()) === JSON.stringify(['awp', 'ak47']) && headSort(1) === 'ascending', JSON.stringify(weaponNames()));
  clickEl(m.target.querySelectorAll('thead th button')[0]);
  await tick();
  check('weapons: a click on Weapon sorts the names descending (awp before ak47)', JSON.stringify(weaponNames()) === JSON.stringify(['awp', 'ak47']) && headSort(0) === 'descending', JSON.stringify(weaponNames()));
  m.cleanup();
}

console.log('D. match history: K/D/A, ADR and KAST are match-bound reads');
{
  const m = await mountComponent(panels['profile-history'], ctx(A));
  const rows = [...m.target.querySelectorAll('tbody tr')];
  const cells = rows.map((tr) => [...tr.children].map(text));
  check('seven columns: the start side is in the score cell (PF-13)', cells[0] && cells[0].length === 7 && m.target.querySelectorAll('thead th').length === 7, JSON.stringify(cells[0]));
  check('row one: K/D/A from the match reads, the missing assists is a dash', cells[0] && cells[0][4] === '17/4/2', JSON.stringify(cells[0]));
  check('row one: ADR and KAST are the stored match values', cells[0] && cells[0][5] === '40.5' && cells[0][6] === '70%', JSON.stringify(cells[0]));
  check('row two: no assists row is a dash, the rest are stored', cells[1] && cells[1][4] === '3/9/—' && cells[1][5] === '35.0', JSON.stringify(cells[1]));
  check('the W/L and the start side come from the match record', cells[0] && cells[0][2] === 'W' && cells[1][2] === 'L' && cells[0][3].endsWith(' CT'), JSON.stringify(cells.map((c) => c[2])));
  // R-SCORE (XT-05): the score reads the player's team first, and the cell's
  // tooltip names the side the player finished on.
  const scoreTd = (i) => rows[i] && rows[i].children[3];
  check('R-SCORE: a T-finishing row reads the player team score first (10–13)', cells[1] && cells[1][3].startsWith('10–13'), JSON.stringify(cells[1]));
  check('R-SCORE: a CT-finishing row keeps the CT score first (13–8)', cells[0] && cells[0][3].startsWith('13–8'), JSON.stringify(cells[0]));
  check('R-SCORE: the score tooltip says the side the player finished on', scoreTd(0)?.title === 'Your team first: finished on CT' && scoreTd(1)?.title === 'Your team first: finished on T', JSON.stringify([scoreTd(0)?.title, scoreTd(1)?.title]));
  m.cleanup();
}

console.log('E. the context picks the player: another player gets their own rows or the honest empty text');
{
  // B's only side row is CT (99 rounds); A's rows (10 rounds) never show.
  const m = await mountComponent(panels['profile-sides'], ctx(B));
  const rows = rowsOf(m.target);
  check('the same panel for player B shows B’s CT row only', JSON.stringify(rows) === JSON.stringify([['CT', '99', '—', '—', '—', '—', '—', '—', '—', '—']]), JSON.stringify(rows));
  m.cleanup();
}
{
  // C has no rows at all: the honest empty text.
  const m = await mountComponent(panels['profile-sides'], ctx('76561198000000003'));
  check('a player with no side rows gets the honest empty text', text(m.target).includes('No CT/T breakdown yet.'), text(m.target).slice(0, 120));
  m.cleanup();
}

console.log('F. aim (P8): the aim_* values');
{
  const m = await mountComponent(panels['profile-aim'], ctx(A));
  const rows = cardsOf(m.target);
  check('the aim panel has no approximation notice and no All time text (CR3-110, CR3-161)', !text(m.target).includes("Engagements are approximated") && !/All time/.test(text(m.target)), text(m.target).slice(0, 160));
  check(
    'aim values show as cards: the stored value; a NULL is the dash',
    JSON.stringify(rows) === JSON.stringify([['Engagements', '12'], ['Time to damage', '350 ms'], ['Time to kill', '—'], ['Time to first shot', '412 ms'], ['Crosshair placement (median)', '3.5°'], ['Crosshair placement (spread)', '1.8°'], ['Accuracy', '25%'], ['Head accuracy', '40%'], ['Spray accuracy', '—'], ['Spotted accuracy', '20%'], ['Spotted head accuracy', '10%'], ['Counter-strafing rate', '60%']]),
    JSON.stringify(rows),
  );
  // The by-weapon values: one row per weapon that has a time (awp has none, so no row); the cells carry the unit.
  const byWeapon = [...m.target.querySelectorAll('table.prof-aim-weapons tbody tr')].map((tr) => [...tr.children].map(text));
  check('aim by weapon: one row per weapon with a time (ak47: 310 ms to damage, 420 ms to kill)', JSON.stringify(byWeapon) === JSON.stringify([['ak47', '310 ms', '420 ms']]), JSON.stringify(byWeapon));
  m.cleanup();
}

console.log('G. P1 sparklines: each cell draws its per-match metric, the last 20 of 25 fetched matches');
{
  trendSeries = TREND_25;
  invalidate();
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const sparks = cells.map((c) => [...c.querySelectorAll('svg.prof-spark')]);
  check('eight cells; the clutch cell draws one sparkline (match_clutch_win_rate)', cells.length === 8 && sparks[6].length === 1, JSON.stringify(sparks.map((s) => s.length)));
  check('KPR and DPR: two sparklines in the rates cell', sparks[0].length === 2, String(sparks[0].length));
  check('K/D and ADR: two sparklines in the K/D and ADR cell', sparks[2].length === 2, String(sparks[2].length));
  check('win rate, KAST and opening success: one sparkline each', [3, 4, 5].every((i) => sparks[i].length === 1), JSON.stringify([3, 4, 5].map((i) => sparks[i].length)));
  const drawn = sparks.flat();
  const pts = (s) => s.querySelector('polyline').getAttribute('points').trim().split(/\s+/);
  check('every sparkline draws one point per fetched match in its window: 20 of 25', drawn.length === 8 && drawn.every((s) => pts(s).length === 20 && s.getAttribute('data-points') === '20'), JSON.stringify(drawn.map((s) => pts(s).length)));
  // Values 0..24 in fetch order: the last 20 are 5..24, so the first drawn point is the window
  // minimum (y 30.00, the box's bottom) and the last is the window maximum (100.00,2.00).
  check('the window is the LAST 20: it starts at the sixth fetched value (5) and ends at 24', drawn.every((s) => pts(s)[0] === '0.00,30.00' && pts(s)[19] === '100.00,2.00'), pts(drawn[0])[0] + ' … ' + pts(drawn[0])[19]);
  check('each sparkline is 32 px tall', drawn.every((s) => s.getAttribute('viewBox') === '0 0 100 32'));
  // The window mean (14.5) is a dashed line at its place on the window's range: the window is
  // 5..24, so 14.5 sits at 30 - (9.5 / 19) * 28 = 16.00. Every sparkline with a mean row draws it.
  const meanLines = (s) => [...s.querySelectorAll('line.prof-mean')];
  check('a sparkline with a window-mean row draws one dashed line at the mean (y 16.00)', [0, 2, 3, 4, 5].every((i) => sparks[i].every((s) => meanLines(s).length === 1 && meanLines(s)[0].getAttribute('y1') === '16.00' && meanLines(s)[0].getAttribute('y2') === '16.00')) && meanLines(sparks[2][0]).length === 1 && drawn.filter((s) => meanLines(s).length === 1).length === 7, JSON.stringify(drawn.map((s) => meanLines(s).length)));
  check('a metric with no window-mean row draws no dashed line (the clutch sparkline)', meanLines(sparks[6][0]).length === 0);
  m.cleanup();
  trendSeries = TREND_2;
  invalidate();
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
    'teammate rows: one per partner, by name; matches together is the first column after the name, then with, without and the difference',
    JSON.stringify(teamRows) === JSON.stringify([
      ['bea', '10', '60%', '50%', '+10.0 pts'],
      ['cal', '8', '40%', '70%', '−30.0 pts'],
      ['dee', '4', '50%', '—', '—'],
      ['eli', '4', '—', '45%', '—'],
    ]),
    JSON.stringify(teamRows),
  );
  const diffCell = (i) => teamTable.querySelectorAll('tbody tr')[i].children[4];
  check('the difference is labelled: its title states the formula', diffCell(0).getAttribute('title') === 'Round win rate with minus without, in percentage points', diffCell(0).getAttribute('title') || '');
  check('a positive difference is favourable, a negative one unfavourable', !!diffCell(0).querySelector('.cmp-good') && !!diffCell(1).querySelector('.cmp-bad'));
  check('a missing side is a dash with no colour', !diffCell(2).querySelector('span'));
  check('a partner cell carries the steam id as its title, and the bot in the list is never shown', teamTable.querySelector('tbody td[title="' + P_BEA + '"]') !== null && !text(teamTable).includes('bot'));
  check('the teammates panel holds one table (the matchups moved to their own panel, PF-11)', m.target.querySelectorAll('table').length === 1);
  // XC-05: the default is matches together descending; a click on that header flips it.
  const partnerNames = () => [...teamTable.querySelectorAll('tbody tr')].map((tr) => text(tr.children[0]));
  check('teammates: the default order is matches together descending (bea, cal, then dee and eli)', JSON.stringify(partnerNames()) === JSON.stringify(['bea', 'cal', 'dee', 'eli']), JSON.stringify(partnerNames()));
  clickEl(teamTable.querySelectorAll('thead th button')[1]);
  await tick();
  check('teammates: a click on matches together flips it to ascending (dee, eli, cal, bea)', JSON.stringify(partnerNames()) === JSON.stringify(['dee', 'eli', 'cal', 'bea']), JSON.stringify(partnerNames()));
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

console.log('I2. matchups (PF-11): kills of, deaths to and K/D by opponent, on the Others tab (Opponents sub-tab)');
{
  const m = await mountComponent(panels['profile-matchups'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const oppTable = m.target.querySelector('table');
  const oppRows = [...oppTable.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check('matchup rows: matches faced, kills of opponent, deaths to opponent, K/D, by opponent name', JSON.stringify(oppRows) === JSON.stringify([['fox', '3', '5', '2', '2.50'], ['gus', '2', '3', '6', '0.50']]), JSON.stringify(oppRows));
  m.cleanup();
}

console.log('I3. matchups: the top 8 opponents by matches faced, and the show-more control lists them all');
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
  const m = await mountComponent(panels['profile-matchups'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const capTable = m.target.querySelector('table');
  const capNames = () => [...capTable.querySelectorAll('tbody tr')].map((tr) => text(tr.children[0]));
  const loadMore = () => m.target.querySelector('.prof-more button');
  const expectFirst = ['o10', 'o09', 'o08', 'o07', 'o06', 'o05', 'o04', 'o03', 'o02', 'o01'];
  check('matchups: the default order is matches faced, most first, and the first page is ten', JSON.stringify(capNames()) === JSON.stringify(expectFirst), JSON.stringify(capNames()));
  check('matchups: the button loads ten more, centred under the table, while opponents remain', loadMore() !== null && text(loadMore()) === 'Load 10 more' && m.target.querySelector('.prof-more').contains(loadMore()), loadMore() && text(loadMore()));
  clickEl(loadMore());
  await tick();
  check('matchups: a click lists the rest (12 rows) and the button goes', capNames().length === 12 && loadMore() === null, JSON.stringify(capNames()));
  clickEl(capTable.querySelectorAll('thead th button')[1]);
  await tick();
  check('matchups: a click on matches faced flips the rows shown to ascending (fox and gus last)', capNames()[0] === 'gus' && capNames()[1] === 'fox', JSON.stringify(capNames()));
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
bindings.handlers.GetMatch = (id) => (MATCH_STAMPS[id] ? { id, map: 'de_dust2', extractedAt: MATCH_STAMPS[id] } : null);
// The card's date is the locale date-time the existing formatter shows (fmtDate's options).
const shownDate = (iso) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
{
  const m = await mountComponent(panels['profile-records'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.prof-records .stat-cell')];
  const shown = cells.map((c) => [
    text(c.querySelector('.field-label')),
    text(c.querySelector('.stat-value')),
    text(c.querySelector('.prof-record-match')),
    text(c.querySelector('.prof-record-date')),
  ]);
  check(
    'five record cards: the metric title, the value, the match map and its import date',
    JSON.stringify(shown) === JSON.stringify([
      ['Most kills in a match', '17', 'de_dust2', shownDate(MATCH_STAMPS[7])],
      ['Highest K/D in a match', '3.50', 'de_dust2', shownDate(MATCH_STAMPS[8])],
      ['Most clutch wins in a match', '4', 'de_dust2', shownDate(MATCH_STAMPS[9])],
      ['Longest win streak', '9', 'de_dust2', shownDate(MATCH_STAMPS[10])],
      ['Highest opening success in a match', '60%', 'de_dust2', shownDate(MATCH_STAMPS[11])],
    ]),
    JSON.stringify(shown),
  );
  check('no holder caption and no all-time basis line on Records', !/Held by|All time/.test(text(m.target)) && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 120));
  const link = cells[0].querySelector('.prof-record-match button');
  check('the match map is a button that opens that match (the match id is its tooltip)', !!link && link.textContent === 'de_dust2' && link.title === 'Open match 7', link ? link.outerHTML : 'no button');
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-records'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.prof-records .stat-cell')];
  check('another player gets their own record, match and date; a missing record is the dash', text(cells[0].querySelector('.stat-value')) === '40' && !/Held by/.test(text(m.target)) && text(cells[0].querySelector('.prof-record-match')) === 'de_dust2' && text(cells[0].querySelector('.prof-record-date')) === shownDate(MATCH_STAMPS[12]) && text(cells[1].querySelector('.stat-value')) === '—' && text(cells[1].querySelector('.prof-record-match')) === '—' && text(cells[1].querySelector('.prof-record-date')) === '—', JSON.stringify(cells.map(text)));
  m.cleanup();
}

// K. openings (P4) and clutches (P5): the headline values, the per-match rates, and the
// by-size rows of the context's player (stub payloads above).
console.log('K. openings (P4) and clutches (P5): headline values, per-match rates, rows by size');
{
  const m = await mountComponent(panels['profile-openings'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const heads = [...m.target.querySelectorAll('h2')].map(text);
  check('openings: the two headings, the headline first', JSON.stringify(heads) === JSON.stringify(['Openings', 'Openings by match']), JSON.stringify(heads));
  const perMatch = m.target.querySelector('table');
  const headRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);
  check(
    'openings headline: opener wins 2, attempts 50%, deaths 25%, traded deaths 33.3% (the career rate and the count are the Career tiles, not repeated, PF-06), then the CT attempts 3 and the T attempts the dash',
    JSON.stringify(headRows) === JSON.stringify([
      ['Opener wins', '2'],
      ['Opening attempts per round', '50%'], ['Opening deaths per round', '25%'], ['Traded opening death rate', '33.3%'],
      ['Opening attempts, CT side', '3'], ['Opening deaths, CT side', '4'], ['Opening attempts, T side', '—'], ['Opening deaths, T side', '6'],
    ]),
    JSON.stringify(headRows),
  );
  const matchRows = [...perMatch.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check('per-match rates: each match row shows its map, attempt, success and death rate; a missing success is the dash', matchRows.length === 2 && matchRows[0].slice(1).join() === '25%,50%,25%' && matchRows[0][0].endsWith('de_mirage') && matchRows[1].slice(1).join() === '50%,—,50%' && matchRows[1][0].endsWith('de_cache'), JSON.stringify(matchRows));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-openings'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const headRows = [...m.target.querySelectorAll('.prof-cards .stat-cell .stat-value')].map((v) => text(v));
  check('openings for another player: no career rows of A, the dash', headRows.every((v) => v === '—'), JSON.stringify(headRows));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-clutches'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const avgRows = [...m.target.querySelectorAll('.prof-clutch-avg .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);
  check('clutch averages: size, HP and equipment as cards above the by-size cards, each in its own format', JSON.stringify(avgRows) === JSON.stringify([['Avg clutch size', '1.8'], ['Avg clutch HP', '45.0'], ['Avg clutch equip', '$2,100']]), JSON.stringify(avgRows));
  check('clutches: the sizes are cards, the situation list is its own table (the career clutch count and win rate are the Career tiles, PF-06)', m.target.querySelectorAll('.prof-cards .stat-cell').length === 5 && m.target.querySelectorAll('table').length === 0);
  const sizeRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), ...[...c.querySelectorAll('.prof-clutch-totals > span')].map(text)]);
  check(
    'by size: one row per size 1v1 to 1v5, situations, losses and win rate from the fetched rows; a size with no row is the dash',
    JSON.stringify(sizeRows) === JSON.stringify([
      ['1v1', '57.1%', 'Situations 7', 'Losses 2'],
      ['1v2', '33.3%', 'Situations 3', 'Losses 2'],
      ['1v3', 'None in this window', 'Situations 0', 'Losses 0'],
      ['1v4', '100%', 'Situations 1', 'Losses 0'],
      ['1v5', '—', 'Situations —', 'Losses —'],
    ]),
    JSON.stringify(sizeRows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-clutches'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const sizeRows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.stat-value')), ...[...c.querySelectorAll('.prof-clutch-totals > span')].map(text)]);
  check('clutches for another player: every size is the dash, never the other player’s rows', sizeRows.every((r) => r.every((v) => v.endsWith('—') || v === '—')), JSON.stringify(sizeRows));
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
      { matchId: 11, date: '2026-02-01', round: 3, size: 2, steamId: A, name: 'Alice', startTick: 200, endTick: 400, bombState: 'carried', hpLeft: 100, equip: 4000, won: true, killTicks: '[300,400]' },
      { matchId: 11, date: '2026-02-01', round: 7, size: 1, steamId: A, name: 'Alice', startTick: 300, endTick: 400, bombState: 'none', hpLeft: 0, equip: 3000, won: false, killTicks: 'null' },
      { matchId: 12, date: '2026-03-05', round: 2, size: 4, steamId: A, name: 'Alice', startTick: 50, endTick: 90, bombState: 'planted', hpLeft: 60, equip: 2500, won: true, killTicks: '[60]' },
    ] : []);
  const m = await mountComponent(panels['profile-clutches'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const list = m.target.querySelector('table');
  const listRows = list ? rowsOf(list) : [];
  check(
    'clutch list: one row per fetched clutch, in fetched order: match, date, round, size, outcome',
    JSON.stringify(listRows) === JSON.stringify([
      ['de_dust2', shownDate(MATCH_STAMPS[11]), '3', '1v2', 'Won'],
      ['de_dust2', shownDate(MATCH_STAMPS[11]), '7', '1v1', 'Lost'],
      ['de_dust2', shownDate(MATCH_STAMPS[12]), '2', '1v4', 'Won'],
    ]),
    JSON.stringify(listRows),
  );
  check('clutch list: the match id opens its match (a button)', !!list && list.querySelectorAll('tbody button').length === 3);
  m.cleanup();

  const none = await mountComponent(panels['profile-clutches'], ctx(B));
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
  const groups = [...m.target.querySelectorAll('section.prof-utility-group h3')].map(text);
  check('utility: three groups, Effect, Thrown, then Mistakes (the thrown counts surfaced by the user)', JSON.stringify(groups) === JSON.stringify(['Effect', 'Thrown', 'Mistakes']), JSON.stringify(groups));
  const rows = cardsOf(m.target);
  check(
    'utility cards: each value in its own format; a missing or NULL row is the dash; a real zero shows 0',
    JSON.stringify(rows) === JSON.stringify([
      ['Flashes thrown', '40'],
      ['Flash success rate', '50%'],
      ['Enemies blinded per flash', '1.50'],
      ['Enemy blind time per flash', '0.75'],
      ['Flash assists', '—'],
      ['Blind kills', '2'],
      ['Utility damage per round', '—'],
      ['HE damage per HE', '12.5'],
      ['Decoys thrown', '9'],
      ['HE thrown', '4'],
      ['Molotovs and incendiaries thrown', '6'],
      ['Smokes thrown', '12'],
      ['Self-flashes', '3'],
      ['Times flashed', '22'],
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
  const flashes = rows.find((r) => r[0] === 'Flashes thrown');
  check('utility for another player: their own flashes thrown, and no value of A', flashes && flashes[1] === '99' && rows.filter((r) => r[1] !== '—').length === 1, JSON.stringify(rows));
  m.cleanup();
}

// T. trades (CR-121): the Combat tab's Trades sub-tab reads the stored career trade metrics, as cards.
console.log('T. trades (CR-121): the career trade rate and involvement as cards, all time');
{
  const m = await mountComponent(panels['profile-trades'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('trades: the heading is Trades, with no All time text (CR3-161)', m.target.querySelector('h2')?.textContent.trim() === 'Trades' && !/All time/.test(text(m.target)), text(m.target).slice(0, 80));
  check(
    'trades cards: the career trade rate, involvement, and the career trade counts and rates, the stored values; a NULL rate is the dash',
    JSON.stringify(cardsOf(m.target)) === JSON.stringify([
      ['Trade rate', '50%'],
      ['Trade involvement per round', '0.80'],
      ['Trade opportunities', '40'],
      ['Trade kills', '12'],
      ['Trade attempt rate', '60%'],
      ['Traded deaths', '5'],
      ['Untraded deaths', '7'],
      ['Traded-death rate', '—'],
    ]),
    JSON.stringify(cardsOf(m.target)),
  );
  m.cleanup();
}

// S. style (P3): the frequencies per round and the shares of a stated total, in their own formats.
console.log('S. style (P3): frequencies and shares, own format, the dash for an absent row');
{
  const m = await mountComponent(panels['profile-style'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const groups = [...m.target.querySelectorAll('.prof-style-group h3')].map(text);
  check('style: the three groups, Frequencies, Shares, then Conversion and assists', JSON.stringify(groups) === JSON.stringify(['Frequencies', 'Shares', 'Conversion and assists']), JSON.stringify(groups));
  const rows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);
  check(
    'style rows (all time, no basis column): each value in its own format; the absent utility-enabled share is the dash; a real zero shows 0%',
    JSON.stringify(rows) === JSON.stringify([
      ['Opening attempts per round', '50%'],
      ['Trade involvement per round', '0.80'],
      ['Utility-enabled kill share', '—'],
      ['Damage share', '50%'],
      ['Assist share', '0%'],
      ['Kill conversion %', '30%'],
      ['Damage no kill', '800'],
      ['Assist rounds', '40'],
    ]),
    JSON.stringify(rows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-style'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value'))]);
  check(
    'style for another player: their own values, the dash where they have no row, and none of A’s values',
    JSON.stringify(rows.map((r) => r[1])) === JSON.stringify(['—', '2.00', '60%', '70%', '10%', '—', '—', '—']) && !JSON.stringify(rows).includes('50%') && !JSON.stringify(rows).includes('30%'),
    JSON.stringify(rows),
  );
  m.cleanup();
}

// N. style is all time (CR-131): no scope fetch, no baseline column; the panel reads the stored values only.
console.log('N. style all time: no baseline column, no basis text, the stored values only');
{
  const m = await mountComponent(panels['profile-style'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('style all time: no baseline or basis text and no basis line (the stored values only)', !/baseline|Per round|Share of own|Share of team/.test(text(m.target)) && !/All time/.test(text(m.target)) && !m.target.querySelector('.prof-basis'), text(m.target).slice(0, 160));
  check('style is cards, not a table: no table, eight cards (the kill-after-death share is gone)', m.target.querySelectorAll('table').length === 0 && m.target.querySelectorAll('.prof-cards .stat-cell').length === 8 && !/Kill-after-death/.test(text(m.target)), String(m.target.querySelectorAll('.prof-cards .stat-cell').length));
  m.cleanup();
}

// P6. economy: the round win rate, rounds and average equipment by buy class, in the order save, pistol, eco, force, full.
console.log('P6. economy (P6): the win rate, rounds and average equipment per buy class, the dash for an absent class');
{
  const m = await mountComponent(panels['profile-economy'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('economy is cards, no table; the average equipment is each class’s line, in currency', m.target.querySelectorAll('table').length === 0 && text(m.target).includes('Avg equipment $1,500') && !/All time/.test(text(m.target)), text(m.target).slice(0, 160));
  const rows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-clutch-totals'))]);
  check(
    'economy cards: save, pistol, eco, force, full in that order; the win rate ring and the rounds; the absent force card is the dash',
    JSON.stringify(rows) === JSON.stringify([
      ['Save', '20%', 'Rounds 10 Avg equipment $1,500'],
      ['Pistol', '50%', 'Rounds 2 Avg equipment $700'],
      ['Eco', '40%', 'Rounds 5 Avg equipment $1,000'],
      ['Force', '—', 'Rounds — Avg equipment —'],
      ['Full', '75%', 'Rounds 8 Avg equipment $3,000'],
      ['Eco and force win rate', '30%', ''],
    ]),
    JSON.stringify(rows),
  );
  check('economy: the heading is from the catalog', text(m.target.querySelector('h2')) === 'Round results by buy class', text(m.target.querySelector('h2')));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-economy'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = [...m.target.querySelectorAll('.prof-cards .stat-cell')].map((c) => [text(c.querySelector('.field-label')), text(c.querySelector('.stat-value')), text(c.querySelector('.prof-clutch-totals'))]);
  check(
    'economy for another player: their own classes, the dash where they have none, and none of A’s values',
    JSON.stringify(rows) === JSON.stringify([
      ['Save', '99%', 'Rounds 99 Avg equipment $800'],
      ['Pistol', '—', 'Rounds — Avg equipment —'],
      ['Eco', '—', 'Rounds — Avg equipment —'],
      ['Force', '10%', 'Rounds 4 Avg equipment $2,200'],
      ['Full', '—', 'Rounds — Avg equipment —'],
      ['Eco and force win rate', '—', ''],
    ]) && !['20%', '50%', '40%', '75%', '30%'].some((v) => JSON.stringify(rows).includes(v)),
    JSON.stringify(rows),
  );
  m.cleanup();
}

if (h.escaped.length) {
  failures++;
  console.log('  FAIL escaped errors: ' + h.escaped.map((e) => e && e.message).join(' | '));
}
// H. career is all time (CR-112): the live window-minus-baseline deltas are not drawn, even when served.
// The Trend is the only Profile panel that follows the scope.
console.log('H. career all time: served deltas are not drawn, no baseline or basis text');
{
  const prev = bindings.ProfileService.GetProfileScope;
  bindings.ProfileService.GetProfileScope = () =>
    Promise.resolve({ window: { matches: 2, winRate: 0.5 }, baseline: { matches: 2, winRate: 1 }, winRateDelta: -0.5, cellDeltas: { win_pct: -0.5, career_kast: -0.16667, career_opening_rate: 0.1, career_kpr: 0.95, career_dpr: -0.1, career_kd: 3, career_adr: 0, career_clutch_win_rate: 0.1 } });
  invalidate();
  const m = await mountComponent(panels['profile-career'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  check('career draws no baseline line and no basis line for the served deltas', m.target.querySelectorAll('.prof-baseline').length === 0 && !m.target.querySelector('.prof-basis') && !/vs your other matches|no baseline yet/.test(text(m.target)), text(m.target).slice(0, 200));
  m.cleanup();
  bindings.ProfileService.GetProfileScope = prev;
}
// I. the ADR spread cell: the stored sigma and spread share render as fetched, each in its own format.
console.log('I. ADR spread cell: career_adr_sigma and career_adr_spread_share render as fetched');
{
  const m = await mountComponent(panels['profile-career'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const cell = [...m.target.querySelectorAll('.stat-cell')].find((c) => text(c).includes('ADR spread'));
  check('the ADR spread cell is drawn', !!cell, cell ? text(cell) : 'no cell');
  const vals = cell ? [...cell.querySelectorAll('.prof-pair-sep')].length : -1;
  check('the ADR spread cell carries the sigma and the spread share (one separator)', vals === 1, String(vals));
  check('sigma renders as fetched in float1 (2.5)', !!cell && text(cell).includes('2.5'), cell ? text(cell) : '');
  check('spread share renders as fetched in percent (12.5%)', !!cell && text(cell).includes('12.5%'), cell ? text(cell) : '');
  m.cleanup();
}
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
dom.window.close();
process.exit(failures || h.escaped.length ? 1 : 0);
