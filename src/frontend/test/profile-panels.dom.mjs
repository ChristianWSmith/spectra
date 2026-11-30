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
  { id: 165, name: 'career_kill_after_death_share', title: 'Kill-after-death share', scope: 'profile', format: 'percent', doc: '' },
  { id: 166, name: 'career_utility_enabled_kill_share', title: 'Utility-enabled kill share', scope: 'profile', format: 'percent', doc: '' },
  { id: 167, name: 'career_damage_share', title: 'Damage share', scope: 'profile', format: 'percent', doc: '' },
  { id: 168, name: 'career_assist_share', title: 'Assist share', scope: 'profile', format: 'percent', doc: '' },
  // P4 openings by side: the career opening attempts partitioned by side (dim = ct or t).
  { id: 169, name: 'career_opening_attempts_by_side', title: 'Career opening attempts by side', scope: 'profile', format: 'int', partition: 'side', doc: 'attempts by side doc' },
  // P6 economy: the round win rate per buy class (profile scope, dim = class).
  { id: 170, name: 'buy_class_win_rate', title: 'Round win rate by buy class', scope: 'profile', format: 'percent', partition: 'class', doc: 'buy class doc' },
  { id: 171, name: 'buy_class_rounds', title: 'Rounds by buy class', scope: 'profile', format: 'int', partition: 'class', doc: 'buy class rounds doc' },
  { id: 172, name: 'buy_class_avg_equip', title: 'Average equipment by buy class', scope: 'profile', format: 'currency', partition: 'class', doc: 'buy class equip doc' },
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
  { metricId: 100, subjectKey: B, dim: '', value: 3, valueKey: '', n: 3 },
  // P3 style: player A has every row but the utility-enabled share (absent: the dash), and
  // a real zero assist share; player B has other values and no opening attempts row.
  { metricId: 164, subjectKey: A, dim: '', value: 0.8, valueKey: '', n: 9 },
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
  { metricId: 155, subjectKey: A, dim: '', value: 0, valueKey: '', n: 8 },
  { metricId: 156, subjectKey: A, dim: '', value: 12.5, valueKey: '', n: 8 },
  { metricId: 157, subjectKey: A, dim: '', value: null, valueKey: '', n: 0 },
  { metricId: 158, subjectKey: A, dim: '', value: 3.2, valueKey: '', n: 8 },
  { metricId: 159, subjectKey: A, dim: '', value: 40, valueKey: '', n: 8 },
  { metricId: 160, subjectKey: A, dim: '', value: 12, valueKey: '', n: 8 },
  { metricId: 162, subjectKey: A, dim: '', value: 6, valueKey: '', n: 8 },
  { metricId: 163, subjectKey: A, dim: '', value: 9, valueKey: '', n: 8 },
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

console.log('A. summary cells (P1): six cells and the ADR spread cell, values, sample lines, the baseline line, a behind chip');
{
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map((c) => text(c.children[1]));
  const samples = cells.map((c) => text(c.querySelector('.prof-sample')));
  check('six P1 cells and the ADR spread cell for the bound player', cells.length === 7, JSON.stringify(cells.map(text)));
  check('KPR and DPR share one cell, two values', values[0] === '0.75 / 0.62', values[0]);
  check('K/D and ADR share a cell; the behind K/D is a chip, ADR its value', !!cells[1].querySelector('.chip.status') && text(cells[1].querySelector('.chip.status')) === 'behind' && values[1].includes('37.2'), values[1]);
  check('the behind chip carries the design copy as the cell title', cells[1].getAttribute('title') === 'value not available yet — recompute pending', cells[1].getAttribute('title') || '');
  check('Win % renders the stored fraction as a percent, with wins of matches', values[2] === '50%' && samples[2] === '1 win of 2 matches', values[2] + ' | ' + samples[2]);
  check('KAST renders its percent; the match count is not repeated on the tile (PF-07)', values[3] === '70%' && !samples[3], values[3] + ' | ' + samples[3]);
  check('the match count is shown once, in the grid header', text(m.target.querySelector('.prof-grid-sample')) === '2 matches', text(m.target.querySelector('.prof-grid-sample')));
  check('opening success renders its percent, sample in openings', values[4] === '40%' && samples[4] === '5 openings', values[4] + ' | ' + samples[4]);
  check('clutch NULL is the dash, sample in clutches', values[5] === '—' && samples[5] === '0 clutches', values[5] + ' | ' + samples[5]);
  check('every cell but Win carries the no-baseline line (no live delta is fetched); Win is compared in ProfileComparison (PF-07)', cells.every((c, i) => (i === 2 ? !c.querySelector('.prof-baseline') : text(c.querySelector('.prof-baseline')) === 'no baseline yet')));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-career'], ctx(B));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const values = cells.map((c) => text(c.children[1]));
  check('the same panel for another player shows that player (ADR 80.0, 4 wins of 9 matches)', values[1].includes('80.0') && text(cells[2].querySelector('.prof-sample')) === '4 wins of 9 matches', JSON.stringify(values));
  check('a metric with no row for this player is the dash, never another player’s value', values[2] === '—' && values[3] === '—', JSON.stringify(values));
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

console.log('C. sides, maps and weapons: stored dim rows, zero shows as 0, NULL as the dash');
{
  const m = await mountComponent(panels['profile-sides'], ctx(A));
  const rows = rowsOf(m.target);
  check('CT row: rounds, win %, ADR, KAST, K/D from the stored side rows', JSON.stringify(rows[0]) === JSON.stringify(['CT', '10', '25%', '41.0', '60%', '1.25']), JSON.stringify(rows[0]));
  check('T row: a NULL K/D is the dash, never 0', rows[1] && rows[1][5] === '—', JSON.stringify(rows[1]));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-maps'], ctx(A));
  const rows = rowsOf(m.target);
  check('maps sort by matches (de_mirage first) and show their stored cells', JSON.stringify(rows) === JSON.stringify([['de_mirage', '2', '1', '38.5'], ['de_cache', '1', '0', '0.0']]), JSON.stringify(rows));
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
  check('the hit-location groups from the catalog after HS: the body groups only, no Generic or Unknown', JSON.stringify(heads.slice(4)) === JSON.stringify(['Head', 'Chest', 'Stomach', 'Left arm', 'Right arm', 'Left leg', 'Right leg']), JSON.stringify(heads));
  check('no Generic or Unknown toggle is offered (the groups are not surfaced)', m.target.querySelector('button.hit-toggle') === null, String(m.target.querySelector('button.hit-toggle')));
  check('every row has eleven cells (weapon, three metrics, seven groups)', rows.every((r) => r.length === 11), JSON.stringify(rows[0]));
  check('every hit-location share is a pie: one svg per share (the percent cells), its ring drawn', m.target.querySelectorAll('tbody svg.prof-pie').length === rows.flat().filter((v) => v.endsWith('%')).length && m.target.querySelectorAll('tbody svg.prof-pie').length > 0 && m.target.querySelector('tbody svg.prof-pie circle.prof-pie-slice[stroke-dasharray]') !== null);

  check('a hit-location cell is the stored share as a percent (ak47 Head 25%, Chest 75%)', rows[0][4] === '25%' && rows[0][5] === '75%', JSON.stringify(rows[0]));
  check('a weapon with no row for a group is a dash (awp has Head only: Chest is —, Head is 50%)', rows[1][4] === '50%' && rows[1][5] === '—' && rows[1].slice(4).every((c, i) => i === 0 || c === '—'), JSON.stringify(rows[1]));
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
  check('the same panel for player B shows B’s CT row only', JSON.stringify(rows) === JSON.stringify([['CT', '99', '—', '—', '—', '—']]), JSON.stringify(rows));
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
  check('the aim panel carries the one standing approximation notice', text(m.target).includes("Engagements are approximated from the game's team-shared visibility flag."), text(m.target).slice(0, 160));
  check(
    'aim values show as cards: the stored value; a NULL is the dash',
    JSON.stringify(rows) === JSON.stringify([['Engagements', '12'], ['Time to damage', '350'], ['Time to kill', '—'], ['Time to first shot', '412'], ['Crosshair placement (median)', '3.5'], ['Accuracy', '25%'], ['Head accuracy', '40%'], ['Spray accuracy', '—']]),
    JSON.stringify(rows),
  );
  m.cleanup();
}

console.log('G. P1 sparklines: each cell draws its per-match metric, the last 20 of 25 fetched matches');
{
  trendSeries = TREND_25;
  invalidate();
  const m = await mountComponent(panels['profile-career'], ctx(A));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const sparks = cells.map((c) => [...c.querySelectorAll('svg.prof-spark')]);
  check('seven cells; the clutch cell draws one sparkline (match_clutch_win_rate)', cells.length === 7 && sparks[5].length === 1, JSON.stringify(sparks.map((s) => s.length)));
  check('KPR and DPR: two sparklines in the rates cell', sparks[0].length === 2, String(sparks[0].length));
  check('K/D and ADR: two sparklines in the K/D and ADR cell', sparks[1].length === 2, String(sparks[1].length));
  check('win rate, KAST and opening success: one sparkline each', [2, 3, 4].every((i) => sparks[i].length === 1), JSON.stringify([2, 3, 4].map((i) => sparks[i].length)));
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
  check('a sparkline with a window-mean row draws one dashed line at the mean (y 16.00)', [0, 1, 2, 3, 4].every((i) => sparks[i].every((s) => meanLines(s).length === 1 && meanLines(s)[0].getAttribute('y1') === '16.00' && meanLines(s)[0].getAttribute('y2') === '16.00')) && meanLines(sparks[1][0]).length === 1 && drawn.filter((s) => meanLines(s).length === 1).length === 7, JSON.stringify(drawn.map((s) => meanLines(s).length)));
  check('a metric with no window-mean row draws no dashed line (the clutch sparkline)', meanLines(sparks[5][0]).length === 0);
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
    'teammate rows: one per partner, by name; with, without, the difference and matches together, both sides shown',
    JSON.stringify(teamRows) === JSON.stringify([
      ['bea', '60%', '50%', '+10.0 pts', '10'],
      ['cal', '40%', '70%', '−30.0 pts', '8'],
      ['dee', '50%', '—', '—', '4'],
      ['eli', '—', '45%', '—', '4'],
    ]),
    JSON.stringify(teamRows),
  );
  const diffCell = (i) => teamTable.querySelectorAll('tbody tr')[i].children[3];
  check('the difference is labelled: its title states the formula', diffCell(0).getAttribute('title') === 'Round win rate with minus without, in percentage points', diffCell(0).getAttribute('title') || '');
  check('a positive difference is favourable, a negative one unfavourable', !!diffCell(0).querySelector('.cmp-good') && !!diffCell(1).querySelector('.cmp-bad'));
  check('a missing side is a dash with no colour', !diffCell(2).querySelector('span'));
  check('a partner cell carries the steam id as its title, and the bot in the list is never shown', teamTable.querySelector('tbody td[title="' + P_BEA + '"]') !== null && !text(teamTable).includes('bot'));
  check('the teammates panel holds one table (the matchups moved to their own panel, PF-11)', m.target.querySelectorAll('table').length === 1);
  // XC-05: the default is matches together descending; a click on that header flips it.
  const partnerNames = () => [...teamTable.querySelectorAll('tbody tr')].map((tr) => text(tr.children[0]));
  check('teammates: the default order is matches together descending (bea, cal, then dee and eli)', JSON.stringify(partnerNames()) === JSON.stringify(['bea', 'cal', 'dee', 'eli']), JSON.stringify(partnerNames()));
  clickEl(teamTable.querySelectorAll('thead th button')[4]);
  await tick();
  check('teammates: a click on matches together flips it to ascending (dee, eli, cal, bea)', JSON.stringify(partnerNames()) === JSON.stringify(['dee', 'eli', 'cal', 'bea']), JSON.stringify(partnerNames()));
  m.cleanup();
}

console.log('I2. matchups (PF-11): kills of, deaths to and K/D by opponent, in the Combat tab');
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
  // the shared fixture: twelve opponents, and only the top 8 by matches faced show by default.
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
  const showToggle = () => m.target.querySelector('button.hit-toggle');
  const expectTop = ['o03', 'o04', 'o05', 'o06', 'o07', 'o08', 'o09', 'o10'];
  check('matchups cap: the default view shows 8 rows, the top eight by matches faced, in name order', JSON.stringify(capNames()) === JSON.stringify(expectTop), JSON.stringify(capNames()));
  check('matchups cap: the show-more control names the full count and is collapsed', showToggle() !== null && text(showToggle()) === 'Show all 12 opponents' && showToggle().getAttribute('aria-expanded') === 'false', showToggle() && text(showToggle()));
  clickEl(showToggle());
  await tick();
  check('matchups cap: show-more lists every opponent (12 rows) and the control flips to show top', capNames().length === 12 && text(showToggle()) === 'Show top 8' && showToggle().getAttribute('aria-expanded') === 'true', JSON.stringify(capNames()));
  clickEl(capTable.querySelectorAll('thead th button')[1]);
  await tick();
  check('matchups cap: a click on matches faced sorts the shown rows descending (o10 first, then o09)', capNames()[0] === 'o10' && capNames()[1] === 'o09', JSON.stringify(capNames()));
  clickEl(showToggle());
  await tick();
  check('matchups cap: collapsing again keeps the top eight by matches faced', JSON.stringify(capNames()) === JSON.stringify(['o10', 'o09', 'o08', 'o07', 'o06', 'o05', 'o04', 'o03']), JSON.stringify(capNames()));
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
bindings.handlers.GetMatch = (id) => (MATCH_STAMPS[id] ? { id, extractedAt: MATCH_STAMPS[id] } : null);
// The card's date is the locale date-time the existing formatter shows (fmtDate's options).
const shownDate = (iso) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
{
  const m = await mountComponent(panels['profile-records'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('li.prof-record')];
  const shown = cells.map((c) => [
    text(c.querySelector('.prof-record-label')),
    text(c.querySelector('.prof-record-value')),
    text(c.querySelector('.prof-record-match')),
    text(c.querySelector('.prof-record-date')),
  ]);
  check(
    'five record cards: the metric title, the value, the match id and its import date; the holder is the caption, once',
    JSON.stringify(shown) === JSON.stringify([
      ['Most kills in a match', '17', '7', shownDate(MATCH_STAMPS[7])],
      ['Highest K/D in a match', '3.50', '8', shownDate(MATCH_STAMPS[8])],
      ['Most clutch wins in a match', '4', '9', shownDate(MATCH_STAMPS[9])],
      ['Longest win streak', '9', '10', shownDate(MATCH_STAMPS[10])],
      ['Highest opening success in a match', '60%', '11', shownDate(MATCH_STAMPS[11])],
    ]),
    JSON.stringify(shown),
  );
  check('the holder is shown once, as the Records caption', text(m.target.querySelector('.prof-records-holder')) === 'Held by amy' && !m.target.querySelector('.prof-record-holder'));
  const link = cells[0].querySelector('.prof-record-match button');
  check('the match id is a button that opens that match', !!link && link.textContent === '7' && link.title === 'Open match 7', link ? link.outerHTML : 'no button');
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-records'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('li.prof-record')];
  check('another player gets their own record, holder, match and date; a missing record is the dash', text(cells[0].querySelector('.prof-record-value')) === '40' && text(m.target.querySelector('.prof-records-holder')) === 'Held by zoe' && text(cells[0].querySelector('.prof-record-match')) === '12' && text(cells[0].querySelector('.prof-record-date')) === shownDate(MATCH_STAMPS[12]) && text(cells[1].querySelector('.prof-record-value')) === '—' && text(cells[1].querySelector('.prof-record-match')) === '—' && text(cells[1].querySelector('.prof-record-date')) === '—', JSON.stringify(cells.map(text)));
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
  const [headline, perMatch] = [...m.target.querySelectorAll('table')];
  const headRows = [...headline.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check(
    'openings headline: opener wins 2, attempts 50%, deaths 25%, traded deaths 33.3% (the career rate and the count are the Career tiles, not repeated, PF-06), then the CT attempts 3 and the T attempts the dash',
    JSON.stringify(headRows) === JSON.stringify([
      ['Opener wins', '2'],
      ['Opening attempts per round', '50%'], ['Opening deaths per round', '25%'], ['Traded opening death rate', '33.3%'],
      ['Opening attempts, CT side', '3'], ['Opening attempts, T side', '—'],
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
  const headRows = [...m.target.querySelectorAll('table')[0].querySelectorAll('tbody tr')].map((tr) => text(tr.children[1]));
  check('openings for another player: no career rows of A, the dash', headRows.every((v) => v === '—'), JSON.stringify(headRows));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-clutches'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const [bySize] = [...m.target.querySelectorAll('table')];
  check('clutches: no headline table (the career clutch count and win rate are the Career tiles, PF-06)', m.target.querySelectorAll('table').length === 1);
  const sizeRows = [...bySize.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check(
    'by size: one row per size 1v1 to 1v5, situations, losses and win rate from the fetched rows; a size with no row is the dash',
    JSON.stringify(sizeRows) === JSON.stringify([
      ['1v1', '7', '2', '57.1%'],
      ['1v2', '3', '2', '33.3%'],
      ['1v3', '0', '0', 'None in this window'],
      ['1v4', '1', '0', '100%'],
      ['1v5', '—', '—', '—'],
    ]),
    JSON.stringify(sizeRows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-clutches'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const [bySize] = [...m.target.querySelectorAll('table')];
  const sizeRows = [...bySize.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check('clutches for another player: every size is the dash, never the other player’s rows', sizeRows.every((r) => r.slice(1).every((v) => v === '—')), JSON.stringify(sizeRows));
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
  const list = m.target.querySelectorAll('table')[1];
  const listRows = list ? rowsOf(list) : [];
  check(
    'clutch list: one row per fetched clutch, in fetched order: match, date, round, size, outcome',
    JSON.stringify(listRows) === JSON.stringify([
      ['11', '2026-02-01', '3', '1v2', 'Won'],
      ['11', '2026-02-01', '7', '1v1', 'Lost'],
      ['12', '2026-03-05', '2', '1v4', 'Won'],
    ]),
    JSON.stringify(listRows),
  );
  check('clutch list: the match id opens its match (a button)', !!list && list.querySelectorAll('tbody button').length === 3);
  m.cleanup();

  const none = await mountComponent(panels['profile-clutches'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  check(
    'clutch list: a player with no clutches shows the empty note, no list table',
    none.target.querySelectorAll('table').length === 1 && none.target.textContent.includes('No clutches in this player’s matches yet.'),
    text(none.target),
  );
  none.cleanup();
  bindings.ProfileService.GetProfileClutches = prevList;
  invalidate();
}

// L. utility (P7): the grouped career values of the context's player, each in its format.
console.log('L. utility (P7): grouped career values, own format, the dash for a missing row');
{
  const m = await mountComponent(panels['profile-utility'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const table = m.target.querySelector('table');
  const groups = [...table.querySelectorAll('th[scope="colgroup"]')].map(text);
  check('utility: the four groups in DESIGN order, labelled from the catalog', JSON.stringify(groups) === JSON.stringify(['Effect', 'Cost to team', 'Waste', 'Thrown']), JSON.stringify(groups));
  const rows = [...table.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).map((tr) => [...tr.children].map(text));
  check(
    'utility rows: each value in its own format; a missing or NULL row is the dash; a real zero shows 0; no live delta reads no baseline yet',
    JSON.stringify(rows) === JSON.stringify([
      ['Flashes thrown', '40', 'no baseline yet'],
      ['Flash success rate', '50%', 'no baseline yet'],
      ['Enemies blinded per flash', '1.50', 'no baseline yet'],
      ['Enemy blind time per flash', '0.75', 'no baseline yet'],
      ['Flash assists', '—', 'no baseline yet'],
      ['Blind kills', '2', 'no baseline yet'],
      ['Utility damage per round', '—', 'no baseline yet'],
      ['HE damage per HE', '12.5', 'no baseline yet'],
      ['Self-flashes', '0', 'no baseline yet'],
      ['Unused utility per round', '$3', 'no baseline yet'],
      ['Smokes thrown', '12', 'no baseline yet'],
      ['HE thrown', '—', 'no baseline yet'],
      ['Molotovs and incendiaries thrown', '6', 'no baseline yet'],
      ['Decoys thrown', '9', 'no baseline yet'],
    ]),
    JSON.stringify(rows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-utility'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = [...m.target.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).map((tr) => [...tr.children].map(text));
  const flashes = rows.find((r) => r[0] === 'Flashes thrown');
  check('utility for another player: their own flashes thrown, and no value of A', flashes && flashes[1] === '99' && rows.filter((r) => r[1] !== '—').length === 1, JSON.stringify(rows));
  m.cleanup();
}

// M. utility baselines (P7): the fetched window-minus-baseline values of the utility rows, signed
// in each row's format and coloured by its direction; a row with no delta reads "no baseline yet".
console.log('M. utility baselines: fetched deltas in the baseline column, signed, coloured by direction');
{
  const prev = bindings.ProfileService.GetProfileScope;
  bindings.ProfileService.GetProfileScope = () =>
    Promise.resolve({ window: { matches: 1, winRate: null }, baseline: { matches: 1, winRate: null }, winRateDelta: null, cellDeltas: { career_flash_success_rate: 0.8, career_enemies_blinded_per_flash: 1.6, career_enemy_blind_time_per_flash: 6.108, career_utility_damage_per_round: 0, career_flash_assists: -1, career_blind_kills: 0, career_self_flashes: 0 } });
  invalidate();
  const m = await mountComponent(panels['profile-utility'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const table = m.target.querySelector('table');
  const rows = [...table.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).map((tr) => tr.children[tr.children.length - 1]);
  const at = (title) => rows[[...table.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).findIndex((tr) => tr.children[0].textContent === title)];
  check('flash success rate baseline: +80 pts, favourable', text(at('Flash success rate')) === '+80 pts' && !!at('Flash success rate').querySelector('.cmp-good'), text(at('Flash success rate')));
  check('enemies blinded per flash baseline: +1.60, favourable', text(at('Enemies blinded per flash')) === '+1.60' && !!at('Enemies blinded per flash').querySelector('.cmp-good'), text(at('Enemies blinded per flash')));
  check('enemy blind time per flash baseline: +6.11 (two decimals)', text(at('Enemy blind time per flash')) === '+6.11', text(at('Enemy blind time per flash')));
  check('flash assists baseline: -1, unfavourable (higher is better)', text(at('Flash assists')) === '-1' && !!at('Flash assists').querySelector('.cmp-bad'), text(at('Flash assists')));
  check('utility damage per round: a zero delta reads 0.0 with no colour', text(at('Utility damage per round')) === '0.0' && !at('Utility damage per round').querySelector('span[class^="cmp-"]'), text(at('Utility damage per round')));
  check('blind kills: a zero delta reads 0 with no colour', text(at('Blind kills')) === '0' && !at('Blind kills').querySelector('span[class^="cmp-"]'), text(at('Blind kills')));
  check('a row with no delta (HE damage per HE) reads no baseline yet', text(at('HE damage per HE')) === 'no baseline yet', text(at('HE damage per HE')));
  check('a thrown count (no P7 delta) reads no baseline yet', text(at('Smokes thrown')) === 'no baseline yet', text(at('Smokes thrown')));
  m.cleanup();
  bindings.ProfileService.GetProfileScope = prev;
  invalidate();
}

// S. style (P3): the frequencies per round and the shares of a stated total, in their own formats.
console.log('S. style (P3): frequencies and shares, own format, the dash for an absent row');
{
  const m = await mountComponent(panels['profile-style'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const table = m.target.querySelector('table');
  const groups = [...table.querySelectorAll('th[scope="colgroup"]')].map(text);
  check('style: the two DESIGN groups, labelled from the catalog', JSON.stringify(groups) === JSON.stringify(['Frequencies', 'Shares']), JSON.stringify(groups));
  const rows = [...table.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).map((tr) => [...tr.children].map(text));
  check(
    'style rows: each value in its own format; the absent utility-enabled share is the dash; a real zero shows 0%',
    JSON.stringify(rows) === JSON.stringify([
      ['Opening attempts per round Per round', '50%', 'no baseline yet'],
      ['Trade involvement per round Per round', '0.80', 'no baseline yet'],
      ['Kill-after-death share Share of own kills', '30%', 'no baseline yet'],
      ['Utility-enabled kill share Share of team kills', '—', 'no baseline yet'],
      ['Damage share Share of team damage to enemies', '50%', 'no baseline yet'],
      ['Assist share Share of team assists', '0%', 'no baseline yet'],
    ]),
    JSON.stringify(rows),
  );
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-style'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = [...m.target.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td')).map((tr) => [...tr.children].map(text));
  check(
    'style for another player: their own values, the dash where they have no row, and none of A’s values',
    JSON.stringify(rows.map((r) => r[1])) === JSON.stringify(['—', '2.00', '90%', '60%', '70%', '10%']) && !JSON.stringify(rows).includes('50%') && !JSON.stringify(rows).includes('30%'),
    JSON.stringify(rows),
  );
  m.cleanup();
}

// N. style baselines (P3): the fetched window-minus-baseline values of the style rows, signed
// in each row's format and coloured by direction (higher is better); a row with no delta reads "no baseline yet".
console.log('N. style baselines: fetched deltas in the baseline column, signed, coloured by direction');
{
  const prev = bindings.ProfileService.GetProfileScope;
  bindings.ProfileService.GetProfileScope = () =>
    Promise.resolve({ window: { matches: 1, winRate: null }, baseline: { matches: 1, winRate: null }, winRateDelta: null, cellDeltas: { career_opening_attempt_rate: 0.1, career_trade_involvement_per_round: -0.5, career_kill_after_death_share: 0, career_damage_share: -0.2, career_assist_share: 0.05 } });
  invalidate();
  const m = await mountComponent(panels['profile-style'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const table = m.target.querySelector('table');
  const trs = [...table.querySelectorAll('tbody tr')].filter((tr) => tr.querySelector('td'));
  // The metric cell holds the name and its basis (PF-09); the baseline is the last cell.
  const at = (title) => trs[trs.findIndex((tr) => tr.children[0].textContent.startsWith(title))].children[2];
  check('opening attempts baseline: +10 pts, favourable', text(at('Opening attempts per round')) === '+10 pts' && !!at('Opening attempts per round').querySelector('.cmp-good'), text(at('Opening attempts per round')));
  check('trade involvement baseline: -0.50, unfavourable (higher is better)', text(at('Trade involvement per round')) === '-0.50' && !!at('Trade involvement per round').querySelector('.cmp-bad'), text(at('Trade involvement per round')));
  check('kill-after-death baseline: a zero delta reads 0 with no colour', text(at('Kill-after-death share')) === '0' && !at('Kill-after-death share').querySelector('span[class^="cmp-"]'), text(at('Kill-after-death share')));
  check('damage share baseline: -20 pts, unfavourable', text(at('Damage share')) === '-20 pts' && !!at('Damage share').querySelector('.cmp-bad'), text(at('Damage share')));
  check('assist share baseline: +5 pts, favourable', text(at('Assist share')) === '+5 pts' && !!at('Assist share').querySelector('.cmp-good'), text(at('Assist share')));
  check('utility-enabled share with no delta reads no baseline yet', text(at('Utility-enabled kill share')) === 'no baseline yet', text(at('Utility-enabled kill share')));
  m.cleanup();
  bindings.ProfileService.GetProfileScope = prev;
  invalidate();
}

// P6. economy: the round win rate, rounds and average equipment by buy class, in the order save, pistol, eco, force, full.
console.log('P6. economy (P6): the win rate, rounds and average equipment per buy class, the dash for an absent class');
{
  const m = await mountComponent(panels['profile-economy'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const table = m.target.querySelector('table');
  const rows = [...table.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check(
    'economy rows: save, pistol, eco, force, full in that order; the absent force row is the dash',
    JSON.stringify(rows) === JSON.stringify([
      ['Save', '20%', '10', '$1,500'],
      ['Pistol', '50%', '2', '$700'],
      ['Eco', '40%', '5', '$1,000'],
      ['Force', '—', '—', '—'],
      ['Full', '75%', '8', '$3,000'],
    ]),
    JSON.stringify(rows),
  );
  check('economy: the heading is from the catalog', text(m.target.querySelector('h2')) === 'Round results by buy class', text(m.target.querySelector('h2')));
  m.cleanup();
}
{
  const m = await mountComponent(panels['profile-economy'], ctx(B));
  await new Promise((r) => setTimeout(r, 0));
  const rows = [...m.target.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map(text));
  check(
    'economy for another player: their own classes, the dash where they have none, and none of A’s values',
    JSON.stringify(rows) === JSON.stringify([
      ['Save', '99%', '99', '$800'],
      ['Pistol', '—', '—', '—'],
      ['Eco', '—', '—', '—'],
      ['Force', '10%', '4', '$2,200'],
      ['Full', '—', '—', '—'],
    ]) && !['20%', '50%', '40%', '75%', '$1,500', '$700', '$1,000', '$3,000'].some((v) => JSON.stringify(rows).includes(v)),
    JSON.stringify(rows),
  );
  m.cleanup();
}

if (h.escaped.length) {
  failures++;
  console.log('  FAIL escaped errors: ' + h.escaped.map((e) => e && e.message).join(' | '));
}
// H. the cell baseline lines: the live window-minus-baseline values (getProfileScope's cellDeltas)
// draw the signed delta and the basis, coloured by the cell's declared direction; a cell with
// no live delta reads "no baseline yet". The mocked deltas for the set-form cells are the
// known answers of profile_cells_test.go (TestLiveProfileSetFoldCells).
console.log('H. cell baselines: fetched deltas, signed, coloured by direction; no delta reads no baseline yet');
{
  const prev = bindings.ProfileService.GetProfileScope;
  bindings.ProfileService.GetProfileScope = () =>
    Promise.resolve({ window: { matches: 2, winRate: 0.5 }, baseline: { matches: 2, winRate: 1 }, winRateDelta: -0.5, cellDeltas: { win_pct: -0.5, career_kast: -0.16667, career_opening_rate: 0.1, career_kpr: 0.95, career_dpr: -0.1, career_kd: 3, career_adr: 0, career_clutch_win_rate: 0.1 } });
  invalidate();
  const m = await mountComponent(panels['profile-career'], ctx(A));
  await new Promise((r) => setTimeout(r, 0));
  const cells = [...m.target.querySelectorAll('.stat-cell')];
  const base = (i) => cells[i].querySelector('.prof-baseline');
  check('win % tile carries no baseline line: its delta is the comparison row above (PF-07)', !base(2) || !base(2).textContent.trim(), text(base(2)));
  check('KAST baseline: a fall is unfavourable (-17 pts)', text(base(3)) === '-17 pts vs your other matches' && !!base(3).querySelector('.cmp-bad'), text(base(3)));
  check('opening baseline: a rise is favourable (+10 pts)', text(base(4)) === '+10 pts vs your other matches' && !!base(4).querySelector('.cmp-good'), text(base(4)));
  // The set-form cells (KPR, DPR, K/D, ADR, clutch win %): the deltas of the clutch
  // fixture's known answers (profile_cells_test.go TestLiveProfileSetFoldCells).
  check('KPR and DPR baseline: +0.95 and -0.10 (both favourable: KPR rises, DPR falls)', text(base(0)) === '+0.95 / -0.10 vs your other matches' && base(0).querySelectorAll('.cmp-good').length === 2, text(base(0)));
  check('K/D and ADR baseline: +3.00 and 0.0', text(base(1)) === '+3.00 / 0.0 vs your other matches', text(base(1)));
  check('clutch win % baseline: +10 pts, favourable', text(base(5)) === '+10 pts vs your other matches' && !!base(5).querySelector('.cmp-good'), text(base(5)));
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
