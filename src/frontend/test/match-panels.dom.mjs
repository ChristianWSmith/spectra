import { freshCache } from './copy-closure.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Match view's panels: each panel mounts through the real
// ComponentFrame, compiles from its source, and reads through the real read
// API. The read services are a fixture (one match, six human players and one bot),
// so every rendered value here is one this file can compute by hand:
//   A. the overview shows the top-player cards, ranked by the summed favourable z-scores;
//   B. the rosters split the players by side, with their K, D, A and ADR;
//   C. the scoreboard shows the default columns in the default order, a dash
//      where a stored value is missing, and 0 where the value is zero;
//   D4. the plus-minus column shows a signed stub value per player, and each
//      column's best value carries the best mark (a tie marks every tied row);
//      a positive plus-minus is coloured favourable, a negative one unfavourable,
//      and zero is neutral;
//   D. a header click sorts on that column, and clicks chain: a new header
//      sorts on top of the keys already sorted, which break its ties;
//   D2. every sortable header, in sequence, gives the chained order;
//   D3. every metric header carries its formula as its tooltip;
//   E. a scoreboard row is not clickable: a click opens nothing, and the row
//      carries no focus stop or clickable mark (the name link still opens the profile);
//   F. a panel mounted with another match's context reads only that match;
//   H. a metric that is calculating or failed shows its state word, never a
//      number, and a failure carries the engine's error as its title;
//   K. the Combat tab's trades table: one row per player in team blocks, the best marks, no team footer (CR-054);
//   L. the Combat tab's weapons table: grouped by team, then player (each player a summary that expands to its weapons), the best marks within each weapon;
//   M. the Combat tab's duels: the openings table, and the kill matrix alone (the stored totals), with no view toggle (CR-051);
//   O. the Aim tab's table: one row per player, the stored aim values, the lower-is-better marks (lowest), the per-weapon sub-table,
//      the higher-is-better marks (highest), no mark on engagements, a dash where a value is absent, and the
//      approximation notice shown once;
//   R. the Rounds tab's round-events grid: one row per player, one column per round, the stored damage and round counts, a dash where absent;
//   N. the scoreboard's team blocks (CT, T, no side, each with its stored score) and its filters: the side
//      and one player; a filter orders or hides fetched rows and never re-reads; the best marks are the match's.
//
// Run (from frontend/):  node test/match-panels.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { reachesSvelte } from './bundle-reach.mjs';
import { existsSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { installEsmDirHook } from './esm-dir-hook.mjs';
import { aliasHelpers } from './helpers-alias.mjs';

installEsmDirHook();

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
  // Builtin panels reach .svelte files through plain .js modules (builtins/
  // panels.js imports the Profile panels), which the bundle above does not
  // rewrite: compile any .svelte module that node loads directly.
  load(url, context, nextLoad) {
    if (url.endsWith('.svelte')) {
      const filename = fileURLToPath(url);
      const source = compile(readFileSync(filename, 'utf8'), { filename, generate: 'client', css: 'injected', runes: true }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'localStorage',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, { value: dom.window[k], configurable: true, writable: true });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

const escaped = [];
process.on('uncaughtException', (e) => {
  escaped.push('uncaught: ' + (e && e.message));
  console.log('UNCAUGHT ' + (e && e.message));
});
process.on('unhandledRejection', (e) => {
  escaped.push('rejection: ' + (e && e.message));
  console.log('UNCAUGHT rejection ' + (e && e.message));
});

// --- bundling (as component-context.dom.mjs) --------------------------------
const cacheDir = freshCache('match-panels');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map();
let seq = 0;
// Svelte files compile; .js files are rewritten so that any .svelte or .js they
// import (builtins/panels.js imports the profile panels) is bundled too.
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte') || target.endsWith('.svelte.js') || (target.endsWith('.js') && !target.includes('/generated/') && reachesSvelte(target))) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  writeFileSync(out, absPath.endsWith('.svelte') ? compile(src, { filename: absPath, generate: 'client' }).js.code
    : /\.svelte\.js$/.test(absPath) ? compileModule(src, { filename: absPath, generate: 'client' }).js.code : src);
  return out;
}
const harnessBundle = bundle(resolve('test/match-panels.harness.svelte'));

const { mount, unmount, flushSync } = await import('svelte');
const S = await import(pathToFileURL(resolve('src/lib/strings/index.js')).href);
// The Match panels are Svelte builtins: their sources are the .svelte files, and
// their helper imports resolve from the panels' own directory.
const MATCH_DIR = 'src/lib/builtins/match';
const readPanel = (f) => readFileSync(resolve(MATCH_DIR, f), 'utf8');
const panels = {
  OVERVIEW_SOURCE: readPanel('MatchOverview.svelte'),
  ROSTERS_SOURCE: readPanel('MatchRosters.svelte'),
  SCOREBOARD_SOURCE: readPanel('MatchScoreboard.svelte'),
  ROUNDS_SOURCE: readPanel('MatchRounds.svelte'),
};
const AIM_SOURCE = readPanel('MatchAimEncounters.svelte');
// The Weapons subtab is its own content group (MatchAimWeapons.svelte).
const WEAPON_SOURCE = readPanel('MatchAimWeapons.svelte');
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;

// --- the fixture: match 7 ------------------------------------------------------
// Steam ids: Alpha, Bravo, Alice (CT); Charlie, Delta (T); Echo (no side); Bot (a bot,
// never listed). Alpha and Charlie tie on kills, so the name order decides. Alice is on
// team Alpha (final side CT) but switched sides at round 13: she played rounds 1 to 12 on T
// and rounds 13 to 24 on CT, so her row sits in Alpha's block under every Side filter.
const ALPHA = '76561190000000001';
const BRAVO = '76561190000000002';
const CHARLIE = '76561190000000003';
const DELTA = '76561190000000004';
const ECHO = '76561190000000005';
const ALICE = '76561190000000006';
const BOT = '76561190000000009';

const PLAYERS = [
  { steam: ALPHA, name: 'Alpha', side: 'ct', score: 31, is_bot: 0 },
  { steam: BRAVO, name: 'Bravo', side: 'ct', score: 12, is_bot: 0 },
  { steam: ALICE, name: 'Alice', side: 'ct', score: 8, is_bot: 0 },
  { steam: CHARLIE, name: 'Charlie', side: 't', score: 25, is_bot: 0 },
  { steam: DELTA, name: 'Delta', side: 't', score: 7, is_bot: 0 },
  { steam: ECHO, name: 'Echo', side: '', score: 0, is_bot: 0 },
  { steam: BOT, name: 'Bot', side: 't', score: 9, is_bot: 1 },
];

// Per-player stored values (metric name → value). Echo has no trade kill rows.
const STATS = {
  [ALICE]: { match_kills: 4, match_deaths: 11, match_plus_minus: -1, match_assists: 2, match_adr: 18.3, match_total_damage: 440, match_util_dmg: 60, match_mvps: 0, match_entry_rate: 0.1, match_entry_kills: 0, match_entry_deaths: 1, match_entry_plus_minus: -1, match_kast: 0.46, match_hs_pct: 0.25, match_kd: 0.36, match_kda: 0.55, match_two_k: 0, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 0, match_best_streak: 1, match_teamkills: 0, match_rounds_with_assist: 3, match_untraded_deaths: 9, match_damage_taken: 380, match_money_spent_total: 14000, match_bomb_plants: 0, match_bomb_defuses: 0 },
  [ALPHA]:{ match_kills: 20, match_deaths: 10, match_plus_minus: 10, match_assists: 3, match_adr: 90.5, match_total_damage: 1800, match_util_dmg: 150, match_mvps: 2, match_entry_rate: 0.5, match_entry_kills: 4, match_entry_deaths: 1, match_entry_plus_minus: 3, match_kast: 0.75, match_hs_pct: 0.5, match_kd: 2, match_kda: 2.3, match_two_k: 2, match_three_k: 1, match_four_k: 0, match_five_k: 0, match_trade_kills: 2, match_best_streak: 3, match_teamkills: 0, match_rounds_with_assist: 9, match_untraded_deaths: 4, match_damage_taken: 1500, match_money_spent_total: 22000, match_bomb_plants: 2, match_bomb_defuses: 1 },
  [BRAVO]: { match_kills: 12, match_deaths: 14, match_plus_minus: -2, match_assists: 1, match_adr: 64.2, match_total_damage: 1100, match_util_dmg: 1200, match_mvps: 0, match_entry_rate: 0, match_entry_kills: 0, match_entry_deaths: 2, match_entry_plus_minus: -2, match_kast: 0.6, match_hs_pct: 0.25, match_kd: 0.86, match_kda: 0.93, match_two_k: 1, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 0, match_best_streak: 1, match_teamkills: 1, match_rounds_with_assist: 4, match_untraded_deaths: 10, match_damage_taken: 900, match_money_spent_total: 18000, match_bomb_plants: 0, match_bomb_defuses: 1 },
  [CHARLIE]: { match_kills: 20, match_deaths: 15, match_plus_minus: 5, match_assists: 4, match_adr: 80, match_total_damage: 1500, match_util_dmg: 300, match_mvps: 1, match_entry_rate: 0.25, match_entry_kills: 1, match_entry_deaths: 3, match_entry_plus_minus: -2, match_kast: 0.7, match_hs_pct: 0.4, match_kd: 1.33, match_kda: 1.6, match_two_k: 3, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 1, match_best_streak: 2, match_teamkills: 0, match_rounds_with_assist: 8, match_untraded_deaths: 6, match_damage_taken: 1200, match_money_spent_total: 19000, match_bomb_plants: 1, match_bomb_defuses: 0 },
  [DELTA]: { match_kills: 5, match_deaths: 16, match_plus_minus: -11, match_assists: 0, match_adr: 30, match_total_damage: 500, match_util_dmg: 40, match_mvps: 0, match_entry_rate: 0.1, match_entry_kills: 0, match_entry_deaths: 1, match_entry_plus_minus: -1, match_kast: 0.4, match_hs_pct: 0, match_kd: 0.31, match_kda: 0.31, match_two_k: 0, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 0, match_best_streak: 0, match_teamkills: 0, match_rounds_with_assist: 2, match_untraded_deaths: 13, match_damage_taken: 600, match_money_spent_total: 9000, match_bomb_plants: 0, match_bomb_defuses: 0 },
  [ECHO]: { match_kills: 3, match_deaths: 4, match_plus_minus: 0, match_assists: 0, match_adr: 10, match_total_damage: 200, match_util_dmg: 0, match_mvps: 0, match_entry_rate: 0, match_entry_kills: 0, match_entry_deaths: 0, match_entry_plus_minus: 0, match_kast: 0.2, match_hs_pct: 0, match_kd: 0.75, match_kda: 0.75, match_two_k: 0, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_best_streak: 0, match_teamkills: 0, match_rounds_with_assist: 1, match_untraded_deaths: 2, match_damage_taken: 150, match_money_spent_total: 3000, match_bomb_plants: 0, match_bomb_defuses: 0 },
};

// The M8 utility summary's stored values (the match-scope utility metrics). Echo has no
// flash_success_rate row (a dash), and Delta's unused values are all zero.
const UTIL = {
  [ALPHA]: { match_flashes_thrown: 5, match_smokes_thrown: 4, match_he_thrown: 1, match_molotovs_thrown: 2, match_decoys_thrown: 0, match_flash_success_rate: 0.6, match_enemies_blinded_per_flash: 1.4, match_enemy_blind_time_per_flash: 1.25, match_blind_kills: 1, match_flash_assists: 2, match_utility_damage_per_round: 12.5, match_he_damage_per_he: 30, match_unused_smoke_total: 0, match_unused_he_total: 300, match_unused_molotov_total: 0, match_unused_incendiary_total: 0, match_unused_decoy_total: 50, match_unused_utility_total: 350, team_flashes: 4, team_flash_time: 400 },
  [BRAVO]: { match_flashes_thrown: 7, match_smokes_thrown: 1, match_he_thrown: 3, match_molotovs_thrown: 0, match_decoys_thrown: 2, match_flash_success_rate: 0.3, match_enemies_blinded_per_flash: 0.5, match_enemy_blind_time_per_flash: 0.75, match_blind_kills: 0, match_flash_assists: 0, match_utility_damage_per_round: 20, match_he_damage_per_he: 45.5, match_unused_smoke_total: 300, match_unused_he_total: 0, match_unused_molotov_total: 400, match_unused_incendiary_total: 0, match_unused_decoy_total: 0, match_unused_utility_total: 700, team_flashes: 5, team_flash_time: 350 },
  [CHARLIE]: { match_flashes_thrown: 3, match_smokes_thrown: 2, match_he_thrown: 2, match_molotovs_thrown: 1, match_decoys_thrown: 1, match_flash_success_rate: 0.5, match_enemies_blinded_per_flash: 1, match_enemy_blind_time_per_flash: 2, match_blind_kills: 2, match_flash_assists: 1, match_utility_damage_per_round: 8, match_he_damage_per_he: 12, match_unused_smoke_total: 0, match_unused_he_total: 300, match_unused_molotov_total: 0, match_unused_incendiary_total: 500, match_unused_decoy_total: 0, match_unused_utility_total: 800, team_flashes: 2, team_flash_time: 300 },
  [DELTA]: { match_flashes_thrown: 0, match_smokes_thrown: 0, match_he_thrown: 0, match_molotovs_thrown: 0, match_decoys_thrown: 0, match_unused_smoke_total: 0, match_unused_he_total: 0, match_unused_molotov_total: 0, match_unused_incendiary_total: 0, match_unused_decoy_total: 0, match_unused_utility_total: 0, team_flashes: 1, team_flash_time: 120 },
  [ECHO]: { match_flashes_thrown: 0, match_smokes_thrown: 0, match_he_thrown: 0, match_molotovs_thrown: 0, match_decoys_thrown: 0 },
};
// The per-death unused utility values (the utility summary's per-death columns): Charlie holds no smoke at death.
const UTIL_DEATH = {
  [ALPHA]: { match_unused_smoke_at_death: 25 },
  [BRAVO]: { match_unused_smoke_at_death: 50 },
  [CHARLIE]: { match_unused_smoke_at_death: 0 },
};
const UTIL_NAMES = [...new Set([...Object.values(UTIL), ...Object.values(UTIL_DEATH)].flatMap((u) => Object.keys(u)))];
// The M7 trades table's stored match-scope values (trade kills are in STATS). Delta has no trade
// opportunity, so its rates are not stored (a dash). Echo has no trade row at all (dashes).
const TRADE = {
  [ALPHA]: { match_trade_opps: 4, match_trade_rate: 0.5, match_trade_attempt_rate: 0.75, match_traded_deaths: 1, match_trade_rate_deaths: 0.5, match_trade_involvement_per_round: 0.25 },
  [BRAVO]: { match_trade_opps: 3, match_trade_rate: 0, match_trade_attempt_rate: 0.25, match_traded_deaths: 0, match_trade_rate_deaths: 0, match_trade_involvement_per_round: 0 },
  [CHARLIE]: { match_trade_opps: 4, match_trade_rate: 0.25, match_trade_attempt_rate: 0.5, match_traded_deaths: 2, match_trade_rate_deaths: 0.4, match_trade_involvement_per_round: 0.3 },
  [DELTA]: { match_trade_opps: 0, match_traded_deaths: 0 },
};
// The M11 aim table's stored match-scope values (the aim metrics are per player). Delta has no
// time-to-damage row (a dash). Echo has no aim row at all (dashes in every column).
const AIM = {
  [ALPHA]: { match_aim_engagements: 6, match_aim_ttd_ms: 350, match_aim_ttk_ms: 900, match_aim_ttfs_ms: 400, match_aim_crosshair_median_deg: 4.5, match_counter_strafe_rate: 0.6, match_aim_accuracy: 0.4, match_aim_spray_accuracy: 0.5, match_aim_spotted_accuracy: 0.45, match_aim_spotted_head_accuracy: 0.5, match_aim_head_accuracy: 0.5 },
  [BRAVO]: { match_aim_engagements: 4, match_aim_ttd_ms: 420, match_aim_ttk_ms: 980, match_aim_ttfs_ms: 380, match_aim_crosshair_median_deg: 6, match_counter_strafe_rate: 0.5, match_aim_accuracy: 0.3, match_aim_spray_accuracy: 0.25, match_aim_spotted_accuracy: 0.3, match_aim_spotted_head_accuracy: 0.25, match_aim_head_accuracy: 0.25 },
  [CHARLIE]: { match_aim_engagements: 5, match_aim_ttd_ms: 300, match_aim_ttk_ms: 850, match_aim_ttfs_ms: 410, match_aim_crosshair_median_deg: 3.2, match_counter_strafe_rate: 0.45, match_aim_accuracy: 0.35, match_aim_spray_accuracy: 0.5, match_aim_spotted_accuracy: 0.3, match_aim_spotted_head_accuracy: 0.4, match_aim_head_accuracy: 0.4 },
  [DELTA]: { match_aim_engagements: 3, match_aim_ttk_ms: 960, match_aim_ttfs_ms: 500, match_aim_crosshair_median_deg: 8, match_counter_strafe_rate: 0.2, match_aim_accuracy: 0.1, match_aim_spray_accuracy: 0.1, match_aim_spotted_accuracy: 0.2, match_aim_spotted_head_accuracy: 0, match_aim_head_accuracy: 0 },
};
const AIM_FORMATS = {
  match_aim_engagements: 'int', match_aim_ttd_ms: 'int', match_aim_ttk_ms: 'int', match_aim_ttfs_ms: 'int',
  match_aim_crosshair_median_deg: 'float1', match_aim_accuracy: 'percent', match_aim_spray_accuracy: 'percent', match_aim_spotted_accuracy: 'percent', match_aim_spotted_head_accuracy: 'percent', match_aim_head_accuracy: 'percent',
  match_aim_ttd_ms_by_weapon: 'int', match_aim_ttk_ms_by_weapon: 'int', match_counter_strafe_rate: 'percent',
};
const AIM_NAMES = Object.keys(AIM_FORMATS);
// The M11 per-weapon time columns (the dim is the weapon). A (weapon, player) with no stored value is a dash;
// Charlie has no AK-47 time to kill and Alpha has no AWP time to kill. Lowest per column: Charlie (250) and Delta (700).
const AIM_WEAPON = {
  'AK-47': {
    [ALPHA]: { match_aim_ttd_ms_by_weapon: 300, match_aim_ttk_ms_by_weapon: 900 },
    [BRAVO]: { match_aim_ttd_ms_by_weapon: 420, match_aim_ttk_ms_by_weapon: 980 },
    [CHARLIE]: { match_aim_ttd_ms_by_weapon: 250 },
  },
  AWP: {
    [ALPHA]: { match_aim_ttd_ms_by_weapon: 500 },
    [DELTA]: { match_aim_ttk_ms_by_weapon: 700 },
  },
  // The World pseudo-weapon: a stored by-weapon row for it must never reach
  // the table (isWorldWeapon) — the fixture carries one to pin the filter.
  World: {
    [ALPHA]: { match_aim_ttd_ms_by_weapon: 999, match_aim_ttk_ms_by_weapon: 999 },
  },
};
const TRADE_NAMES = [...new Set(Object.values(TRADE).flatMap((t) => Object.keys(t)))];
// The M10 weapons: the match-scope metrics partitioned by weapon (the dim). A player with no stored
// value for a metric (Delta's AWP hs_pct) reads as a dash. Shots tie on 40 (Alpha and Charlie, AK-47).
const WEAPON = {
  'AK-47': {
    [ALPHA]: { match_weapon_kills: 5, match_weapon_headshots: 2, match_weapon_damage: 600, match_weapon_shots: 40, match_weapon_hits: 18, match_weapon_accuracy: 0.45, match_weapon_hs_pct: 0.4, match_weapon_dpr: 40, match_weapon_head_accuracy: 0.2 },
    [BRAVO]: { match_weapon_kills: 2, match_weapon_headshots: 1, match_weapon_damage: 300, match_weapon_shots: 30, match_weapon_hits: 9, match_weapon_accuracy: 0.3, match_weapon_hs_pct: 0.5, match_weapon_dpr: 20, match_weapon_head_accuracy: 0.5 },
    [CHARLIE]: { match_weapon_kills: 4, match_weapon_headshots: 3, match_weapon_damage: 420, match_weapon_shots: 40, match_weapon_hits: 12, match_weapon_accuracy: 0.3, match_weapon_hs_pct: 0.75, match_weapon_dpr: 28, match_weapon_head_accuracy: 0.6 },
  },
  AWP: {
    [ALPHA]: { match_weapon_kills: 2, match_weapon_headshots: 2, match_weapon_damage: 200, match_weapon_shots: 6, match_weapon_hits: 3, match_weapon_accuracy: 0.5, match_weapon_hs_pct: 1, match_weapon_dpr: 13.5, match_weapon_head_accuracy: 0.5 },
    [DELTA]: { match_weapon_kills: 1, match_weapon_headshots: 0, match_weapon_damage: 90, match_weapon_shots: 5, match_weapon_hits: 1, match_weapon_accuracy: 0.2, match_weapon_dpr: 18 },
  },
  // A knife swung with no damage is left out; one that did damage stays.
  Knife: {
    [DELTA]: { match_weapon_shots: 9 },
    [BRAVO]: { match_weapon_shots: 4, match_weapon_hits: 1, match_weapon_damage: 40 },
  },
  // CR3-072: a weapon with only zeros for the player (no shots, kills or damage) is a blank row, left out of the expansion.
  'Desert Eagle': {
    [DELTA]: { match_weapon_kills: 0, match_weapon_headshots: 0, match_weapon_damage: 0, match_weapon_shots: 0, match_weapon_hits: 0 },
  },
  // The World pseudo-weapon: a stored row for it must never reach the table —
  // neither an expansion row nor a summary total (isWorldWeapon). The fixture
  // carries one to pin the filter mechanically.
  World: {
    [ALPHA]: { match_weapon_kills: 1, match_weapon_damage: 50 },
  },
};
const WEAPON_NAMES = [...new Set(Object.values(WEAPON).flatMap((w) => Object.values(w).flatMap((v) => Object.keys(v))))];
// The M6 duels: the openings (the rates per player, the most-killed opponent and the best weapon per
// player, both partitioned by dim) and the kill matrix. KILLS is the stored (killer, victim, count) data;
// the killed-by matrix is its mirror. The stored kills and deaths are not the sums of these cells (a
// partial matrix), so the totals in the panel are checked against the stored values, not the cells.
const OPEN_RATES = {
  [ALPHA]: { match_opening_attempt_pct: 0.5, match_opening_success_rate: 0.6, match_opening_death_rate: 0.25 },
  [BRAVO]: { match_opening_attempt_pct: 0.25, match_opening_success_rate: 0, match_opening_death_rate: 0.5 },
  [CHARLIE]: { match_opening_attempt_pct: 0.4, match_opening_success_rate: 0.5, match_opening_death_rate: 0.25 },
};
const OPEN_MOST_KILLED = { [ALPHA]: [[CHARLIE, 2]], [CHARLIE]: [[ALPHA, 1], [DELTA, 1]] };
const OPEN_BEST_WEAPON = { [ALPHA]: [['AK-47', 2]], [CHARLIE]: [['AK-47', 1]] };
const KILLS = {
  [ALPHA]: { [BRAVO]: 3, [CHARLIE]: 2, [DELTA]: 4 },
  [BRAVO]: { [ALPHA]: 1, [CHARLIE]: 5 },
  [CHARLIE]: { [ALPHA]: 2, [BRAVO]: 6, [DELTA]: 3 },
  [DELTA]: { [ALPHA]: 1 },
  [ECHO]: { [ALPHA]: 3 },
};
const KILLED_BY = {};
for (const [killer, row] of Object.entries(KILLS)) {
  for (const [victim, n] of Object.entries(row)) {
    KILLED_BY[victim] ??= {};
    KILLED_BY[victim][killer] = n;
  }
}
// The stored M6 values the duels panel reads beyond the first set: the traded opening death rate, the
// most-died-to opponent, the openings by side (dim = ct or t) and the pair share (subject = victim, dim = killer).
const OPEN_TRADED = { [ALPHA]: 0.5, [BRAVO]: 0 };
const OPEN_MOST_DIED_TO = { [ALPHA]: [[CHARLIE, 1], [DELTA, 1]], [BRAVO]: [[ALPHA, 1]], [CHARLIE]: [[BRAVO, 2]] };
const SIDE_ATTEMPTS = { [ALPHA]: { ct: 3, t: 2 }, [BRAVO]: { ct: 1 }, [CHARLIE]: { t: 4 } };
const SIDE_DEATHS = { [ALPHA]: { ct: 1 }, [BRAVO]: { ct: 2, t: 2 }, [CHARLIE]: { ct: 1 } };
// The stored pair share, not derived from the killed-by counts: a victim's deaths from each killer.
const PAIR_SHARE = { [ALPHA]: { [BRAVO]: 0.5, [CHARLIE]: 0.25 }, [BRAVO]: { [ALPHA]: 1 } };
const DUEL_NAMES = [
  'match_opening_attempt_pct', 'match_opening_success_rate', 'match_opening_death_rate', 'match_opening_most_killed', 'match_opening_best_weapon',
  'match_kill_matrix', 'match_killed_by_matrix',
  'match_opening_traded_death_rate', 'match_most_died_to_opening', 'match_opening_attempts_by_side',
  'match_opening_deaths_by_side', 'match_pair_share',
];

// The metric catalog the read API resolves names through.
const DEF_NAMES = [
  'match_kills', 'match_deaths', 'match_assists', 'match_adr', 'match_total_damage', 'match_util_dmg', 'match_mvps', 'match_entry_kills', 'match_entry_deaths', 'match_entry_plus_minus',
  'match_kast', 'match_hs_pct', 'match_kd', 'match_kda', 'match_plus_minus', 'match_two_k', 'match_three_k', 'match_four_k', 'match_five_k', 'match_trade_kills', 'match_best_streak', 'match_entry_rate',
  'match_teamkills', 'match_rounds_with_assist', 'match_untraded_deaths',
  'match_damage_taken', 'match_money_spent_total', 'match_bomb_plants', 'match_bomb_defuses',
  'match_top_fragger',
  'match_kpr', 'match_kpr_z', 'match_kast_z',
  'match_side_kills', 'match_side_deaths', 'match_side_assists', 'match_side_dmg', 'match_side_kast', 'match_side_rounds', 'match_side_plus_minus', 'match_side_won',
  'match_side_adr', 'match_side_kast_pct', 'match_side_kd', 'match_side_kda',
  'match_side_util_dmg', 'match_side_headshots', 'match_side_hs_pct', 'match_side_two_k', 'match_side_three_k', 'match_side_four_k', 'match_side_five_k',
  'match_side_entry_kills', 'match_side_entry_deaths', 'match_side_entry_plus_minus', 'match_side_entry_rate', 'match_side_trade_kills', 'match_side_best_streak',
  'match_weapon_total_kills', 'match_weapon_total_headshots', 'match_weapon_total_damage', 'match_weapon_total_shots', 'match_weapon_total_hits', 'match_weapon_total_hs_pct', 'match_weapon_total_accuracy',
  'match_overview_score', 'match_overview_fav',
  ...UTIL_NAMES,
  ...TRADE_NAMES,
  ...WEAPON_NAMES, ...DUEL_NAMES, ...AIM_NAMES,
  'match_round_events_grid', 'match_round_player_kills', 'match_round_player_assists', 'match_round_player_deaths',
  // The Rounds tab's Kills column reads it one unit per round; this fixture stores no round-grain
  // rows, so the cell draws the dash (the same honest empty every stored read gives it).
  'round_counted_kills',
  // The economy panel (EconCards, in the pre-mounted hidden tabs) reads these buy-class metrics by name.
  'team_buy_class_win_rate', 'team_buy_class_rounds', 'team_buy_class_avg_equip',
  'team_role_win_rate', 'team_role_rounds',
];
// Each metric carries its formula as its doc (the header tooltip reads it).
// The catalog's label fields mirror the schema seeds: a scoreboard or roster header reads its shortName, and a trade
// header with none reads its title.
const SEED_SHORT = {
  match_kills: 'K', match_deaths: 'D', match_assists: 'A', match_adr: 'ADR', match_total_damage: 'DMG', match_util_dmg: 'Util',
  match_kd: 'K/D', match_kda: 'KDA', match_entry_rate: 'Entry%', match_entry_kills: 'Open K', match_entry_deaths: 'Open D', match_entry_plus_minus: 'Open +/-',
  match_trade_kills: 'Trade kills', match_best_streak: 'Streak', match_two_k: '2K', match_three_k: '3K', match_four_k: '4K', match_five_k: '5K',
  match_kast: 'KAST %', match_hs_pct: 'HS %', match_plus_minus: '+/-', match_trade_opps: 'Opportunities',
  match_trade_rate_deaths: 'Traded death %', match_trade_involvement_per_round: 'Trade involvement per round',
  match_trade_rate: 'Trade success %', match_trade_attempt_rate: 'Trade attempt %', match_traded_deaths: 'Traded deaths',
  match_aim_engagements: 'Engagements', match_aim_ttd_ms: 'TTD (ms)', match_aim_ttk_ms: 'TTK (ms)', match_aim_ttfs_ms: 'TTFS (ms)',
  match_aim_crosshair_median_deg: 'Crosshair median', match_aim_accuracy: 'ACC. %', match_counter_strafe_rate: 'Counter-strafe %',
  match_aim_spray_accuracy: 'Spray accuracy %', match_aim_spotted_accuracy: 'SP. ACC. %', match_aim_spotted_head_accuracy: 'Spotted head accuracy %',
  match_aim_head_accuracy: 'Head accuracy %', match_aim_ttd_ms_by_weapon: 'TTD (ms)', match_aim_ttk_ms_by_weapon: 'TTK (ms)',
  match_weapon_damage: 'Damage', match_weapon_dpr: 'Damage per round', match_weapon_kills: 'Kills', match_weapon_headshots: 'Headshots',
  match_weapon_hs_pct: 'HS %', match_weapon_shots: 'Shots', match_weapon_hits: 'Hits', match_weapon_accuracy: 'Accuracy %',
  match_weapon_head_accuracy: 'Head accuracy %', match_opening_attempt_pct: 'Attempt %', match_opening_success_rate: 'Success %',
  match_opening_death_rate: 'Death %', match_opening_traded_death_rate: 'Traded death %', team_clutch_wins: 'Clutches won',
  team_clutch_situations: 'Clutch situations',
};
const SEED_TITLE = { match_trade_rate: 'Trade success %', match_trade_attempt_rate: 'Trade attempt %', match_traded_deaths: 'Traded deaths' };
// The catalog direction (metrics.direction, the schema seeds): the best marks and the tone read it.
// Mirrors schema.sql's direction UPDATEs at Open: activity-volume rows (HE / fire / decoys / nades
// thrown) are neutral — direction marks skill/outcome stats, not how much a player threw.
const LOWER_DIRECTION = new Set(['match_deaths', 'match_entry_deaths', 'match_aim_ttd_ms', 'match_aim_ttk_ms', 'match_aim_ttfs_ms',
  'match_aim_crosshair_median_deg', 'match_aim_ttd_ms_by_weapon', 'match_aim_ttk_ms_by_weapon', 'match_unused_smoke_total',
  'match_unused_he_total', 'match_unused_molotov_total', 'match_unused_incendiary_total', 'match_unused_decoy_total',
  'match_unused_utility_total', 'match_flashed_times', 'team_flashes', 'team_flash_time']);
const HIGHER_DIRECTION = new Set(['match_kills', 'match_assists', 'match_total_damage', 'match_adr',
  'match_kast', 'match_hs_pct', 'match_kd', 'match_kda', 'match_plus_minus', 'match_two_k', 'match_three_k', 'match_four_k', 'match_five_k',
  'match_entry_rate', 'match_entry_kills', 'match_entry_plus_minus', 'match_trade_kills', 'match_best_streak', 'match_aim_head_accuracy',
  'match_trade_rate', 'match_aim_accuracy', 'match_counter_strafe_rate', 'match_aim_spray_accuracy', 'match_aim_spotted_accuracy',
  'match_aim_spotted_head_accuracy', 'match_weapon_damage', 'match_weapon_dpr', 'match_weapon_kills', 'match_weapon_headshots',
  'match_weapon_hs_pct', 'match_weapon_shots', 'match_weapon_hits', 'match_weapon_accuracy', 'match_weapon_head_accuracy',
  'match_flash_success_rate',
  'match_enemies_blinded_per_flash', 'match_enemy_blind_time_per_flash', 'match_blind_kills', 'match_flash_assists',
  'match_he_damage_per_he', 'match_util_dmg', 'match_util_flash_ms']);
const directionOf = (name) => (LOWER_DIRECTION.has(name) ? 'lower' : HIGHER_DIRECTION.has(name) ? 'higher' : 'neutral');
const DEFS = DEF_NAMES.map((name, i) => ({ id: i + 1, name, title: SEED_TITLE[name] ?? name, shortName: SEED_SHORT[name] ?? '', doc: `Formula of ${name}`, format: AIM_FORMATS[name], direction: directionOf(name) }));
const idOf = (name) => DEFS.find((d) => d.name === name).id;

const IDENTITY = {
  match_top_fragger: { key: ALPHA, value: 20 },
};

const VALUES = [];
for (const [steam, stats] of Object.entries(STATS)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [name, { key, value }] of Object.entries(IDENTITY)) {
  VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: '', dim: '', value, valueKey: key });
}

for (const [steam, stats] of Object.entries(UTIL)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [steam, stats] of Object.entries(UTIL_DEATH)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [steam, stats] of Object.entries(AIM)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [weapon, players] of Object.entries(AIM_WEAPON)) {
  for (const [steam, stats] of Object.entries(players)) {
    for (const [name, value] of Object.entries(stats)) {
      VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: weapon, value, valueKey: '' });
    }
  }
}
for (const [steam, stats] of Object.entries(TRADE)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
// The per-side stored values (CR-021): each player's rounds, kills, deaths, assists, damage, KAST rounds and
// plus-minus on the side they played (dim = ct or t). The side split is stored on its own, not the sum of the
// match totals above. Bravo has no CT KAST row (a dash under CT). Echo has no round on either side, so the
// Side filter does not list Echo. Alice switched sides: 12 rounds on T (her T values) and 12 on CT (her
// CT values); her match totals are the sums of the two (kills 2+2, deaths 5+6, damage 200+240).
const SIDE = {
  [ALPHA]: { ct: { match_side_rounds: 10, match_side_won: 6, match_side_kills: 14, match_side_deaths: 5, match_side_assists: 2, match_side_dmg: 1000, match_side_kast: 7, match_side_plus_minus: 9, match_side_util_dmg: 300 } },
  [BRAVO]: { ct: { match_side_rounds: 10, match_side_won: 4, match_side_kills: 6, match_side_deaths: 10, match_side_assists: 1, match_side_dmg: 500, match_side_plus_minus: -4, match_side_util_dmg: 120 } },
  [ALICE]: {
    t: { match_side_rounds: 12, match_side_won: 5, match_side_kills: 2, match_side_deaths: 5, match_side_assists: 1, match_side_dmg: 200, match_side_kast: 5, match_side_plus_minus: -1 },
    ct: { match_side_rounds: 12, match_side_won: 7, match_side_kills: 2, match_side_deaths: 6, match_side_assists: 1, match_side_dmg: 240, match_side_kast: 6, match_side_plus_minus: 0 },
  },
  [CHARLIE]: { t: { match_side_rounds: 8, match_side_won: 6, match_side_kills: 12, match_side_deaths: 4, match_side_assists: 3, match_side_dmg: 960, match_side_kast: 6, match_side_plus_minus: 8 } },
  [DELTA]: { t: { match_side_rounds: 8, match_side_won: 2, match_side_kills: 3, match_side_deaths: 12, match_side_assists: 0, match_side_dmg: 240, match_side_kast: 2, match_side_plus_minus: -9 } },
};
// The stored side ratios, as the engine computes them from the inputs above: ADR and KAST% over the side's
// rounds (KAST% only where a KAST row exists), K/D and KDA over max(deaths, 1).
const sideRatios = (s) => {
  const out = {};
  const r = s.match_side_rounds;
  if (s.match_side_dmg !== undefined) out.match_side_adr = s.match_side_dmg / r;
  if (s.match_side_kast !== undefined) out.match_side_kast_pct = s.match_side_kast / r;
  const d = Math.max(s.match_side_deaths, 1);
  out.match_side_kd = s.match_side_kills / d;
  out.match_side_kda = (s.match_side_kills + s.match_side_assists) / d;
  return out;
};
for (const [steam, sides] of Object.entries(SIDE)) {
  for (const [side, stats] of Object.entries(sides)) {
    for (const [name, value] of Object.entries({ ...stats, ...sideRatios(stats) })) VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: side, value, valueKey: '' });
  }
}

// The top-player cards' stored values (R-Z): the kpr and kast the favourable z-scores are on, for the bar's lobby scale.
const TOP_STATS = {
  [ALPHA]: { match_kpr: 0.9, match_kpr_z: 1.5, match_kast_z: 0.5 },
  [BRAVO]: { match_kpr: 0.4, match_kpr_z: -0.8 },
  [CHARLIE]: { match_kpr: 0.6, match_kpr_z: -0.3, match_kast_z: 1.0 },
};
for (const [steam, stats] of Object.entries(TOP_STATS)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
// The top-player score and favourable stats, derived from the z-scores above as the stored metrics are:
// match_overview_score is the sum of the z-scores a player has; match_overview_fav keeps each z above zero (dim = the z metric).
const OVERVIEW_Z = ['match_kpr_z', 'match_dpr_fz', 'match_apr_z', 'match_adr_z', 'match_kast_z', 'match_opening_success_z', 'match_trade_rate_z', 'match_clutch_wins_z'];
for (const [steam, stats] of Object.entries(TOP_STATS)) {
  const zs = OVERVIEW_Z.filter((n) => stats[n] !== undefined);
  if (zs.length) VALUES.push({ matchId: 7, metricId: idOf('match_overview_score'), subjectKey: steam, dim: '', value: zs.reduce((a, n) => a + stats[n], 0), valueKey: '' });
  for (const n of zs) if (stats[n] > 0) VALUES.push({ matchId: 7, metricId: idOf('match_overview_fav'), subjectKey: steam, dim: n, value: stats[n], valueKey: '' });
}

// The weapon and duel values (the dim is the weapon, or the opponent or victim's steam id).
for (const [weapon, players] of Object.entries(WEAPON)) {
  for (const [steam, stats] of Object.entries(players)) {
    for (const [name, value] of Object.entries(stats)) {
      VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: weapon, value, valueKey: '' });
    }
  }
}
// The player-level weapon totals (the summary cells, match_weapon_total_*): the sums of the per-weapon rows
// with the World pseudo-weapon left out, as the stored metric never has its row; the rates are over the
// weapons with kills (hs %) or shots (accuracy), as the stored metric gates them. The idle-knife gate is
// the stored knife name, the same one the seed macro and the view spell (models.KnifeWeapon).
const { isKnifeWeapon } = await import(pathToFileURL(resolve('src/lib/weapontypes.js')).href);
const WEAPON_TOTALS = {};
for (const [weapon, players] of Object.entries(WEAPON)) {
  if (weapon === 'World') continue;
  const knife = isKnifeWeapon(weapon);
  for (const [steam, stats] of Object.entries(players)) {
    // An idle knife (no damage) is hidden by the view and left out of the stored totals.
    if (knife && (stats.match_weapon_damage ?? 0) <= 0) continue;
    const t = (WEAPON_TOTALS[steam] ??= {});
    for (const k of ['kills', 'headshots', 'damage', 'shots', 'hits']) {
      const v = stats[`match_weapon_${k}`];
      if (v !== undefined) t[k] = (t[k] ?? 0) + v;
    }
    if ((stats.match_weapon_kills ?? 0) > 0) {
      t.hsDen = (t.hsDen ?? 0) + stats.match_weapon_kills;
      t.hsNum = (t.hsNum ?? 0) + (stats.match_weapon_headshots ?? 0);
    }
    if ((stats.match_weapon_shots ?? 0) > 0) {
      t.accDen = (t.accDen ?? 0) + stats.match_weapon_shots;
      t.accNum = (t.accNum ?? 0) + (stats.match_weapon_hits ?? 0);
    }
  }
}
for (const [steam, t] of Object.entries(WEAPON_TOTALS)) {
  const put = (name, value) => VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  for (const k of ['kills', 'headshots', 'damage', 'shots', 'hits']) if (t[k] !== undefined) put(`match_weapon_total_${k}`, t[k]);
  if (t.hsDen > 0) put('match_weapon_total_hs_pct', t.hsNum / t.hsDen);
  if (t.accDen > 0) put('match_weapon_total_accuracy', t.accNum / t.accDen);
}
for (const [steam, stats] of Object.entries(OPEN_RATES)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [steam, list] of Object.entries(OPEN_MOST_KILLED)) {
  for (const [victim, value] of list) VALUES.push({ matchId: 7, metricId: idOf('match_opening_most_killed'), subjectKey: steam, dim: victim, value, valueKey: '' });
}
for (const [steam, list] of Object.entries(OPEN_BEST_WEAPON)) {
  for (const [weapon, value] of list) VALUES.push({ matchId: 7, metricId: idOf('match_opening_best_weapon'), subjectKey: steam, dim: weapon, value, valueKey: '' });
}
for (const [killer, row] of Object.entries(KILLS)) {
  for (const [victim, n] of Object.entries(row)) VALUES.push({ matchId: 7, metricId: idOf('match_kill_matrix'), subjectKey: killer, dim: victim, value: n, valueKey: '' });
}
for (const [steam, value] of Object.entries(OPEN_TRADED)) VALUES.push({ matchId: 7, metricId: idOf('match_opening_traded_death_rate'), subjectKey: steam, dim: '', value, valueKey: '' });
for (const [steam, list] of Object.entries(OPEN_MOST_DIED_TO)) {
  for (const [killer, value] of list) VALUES.push({ matchId: 7, metricId: idOf('match_most_died_to_opening'), subjectKey: steam, dim: killer, value, valueKey: '' });
}
for (const [steam, sides] of Object.entries(SIDE_ATTEMPTS)) {
  for (const [side, value] of Object.entries(sides)) VALUES.push({ matchId: 7, metricId: idOf('match_opening_attempts_by_side'), subjectKey: steam, dim: side, value, valueKey: '' });
}
for (const [steam, sides] of Object.entries(SIDE_DEATHS)) {
  for (const [side, value] of Object.entries(sides)) VALUES.push({ matchId: 7, metricId: idOf('match_opening_deaths_by_side'), subjectKey: steam, dim: side, value, valueKey: '' });
}
for (const [victim, row] of Object.entries(PAIR_SHARE)) {
  for (const [killer, value] of Object.entries(row)) VALUES.push({ matchId: 7, metricId: idOf('match_pair_share'), subjectKey: victim, dim: killer, value, valueKey: '' });
}
for (const [victim, row] of Object.entries(KILLED_BY)) {
  for (const [killer, n] of Object.entries(row)) VALUES.push({ matchId: 7, metricId: idOf('match_killed_by_matrix'), subjectKey: victim, dim: killer, value: n, valueKey: '' });
}

const TEAMS = { 7: [['ct', 'Alpha Squad'], ['t', '']] };
const SWITCHES = { 7: 0 };
// The stored team scores: the CT side's and the T side's.
// R. the round-events grid (DESIGN 4.15): the stored grid rows (subject = player, dim = round, value = capped damage) and the
// round-grain counts (kills, assists, deaths) per round. Delta has no grid row in round 2, and rounds 2 and 3 have no counts.
const GRID_DMG = {
  1: { [ALPHA]: 80, [BRAVO]: 40, [CHARLIE]: 60, [DELTA]: 0, [ECHO]: 20 },
  2: { [ALPHA]: 50, [BRAVO]: 30, [CHARLIE]: 70, [ECHO]: 10 },
  3: { [ALPHA]: 0, [BRAVO]: 90, [CHARLIE]: 10, [DELTA]: 30, [ECHO]: 0 },
};
const GRID_COUNTS = {
  match_round_player_kills: { 1: { [ALPHA]: 2, [BRAVO]: 0, [CHARLIE]: 1, [DELTA]: 0, [ECHO]: 0 } },
  match_round_player_assists: { 1: { [ALPHA]: 0, [BRAVO]: 1, [CHARLIE]: 0, [DELTA]: 0, [ECHO]: 0 } },
  match_round_player_deaths: { 1: { [ALPHA]: 1, [BRAVO]: 1, [CHARLIE]: 2, [DELTA]: 1, [ECHO]: 0 } },
};
for (const [round, row] of Object.entries(GRID_DMG)) {
  for (const [steam, value] of Object.entries(row)) VALUES.push({ matchId: 7, metricId: idOf('match_round_events_grid'), subjectKey: steam, dim: round, value, valueKey: '' });
}
VALUES.push({ matchId: 7, metricId: idOf('match_round_events_grid'), subjectKey: '', dim: 'max', value: 90, valueKey: '' });
// The match-grain counts: one row per player per round (dim = round), read once per match.
for (const [name, rounds] of Object.entries(GRID_COUNTS)) {
  for (const [round, row] of Object.entries(rounds)) {
    for (const [steam, value] of Object.entries(row)) VALUES.push({ matchId: 7, metricId: idOf(name), subjectKey: steam, dim: round, value, valueKey: '' });
  }
}

const SCORES = { 7: [16, 9] };

// The component queries the panels run, answered for the matches the
// fixture holds (a match with no rows answers no rows).
function answer(sql) {
  const matchId = Number((/match_id = (\d+)/.exec(sql) || [])[1]);
  if (/FROM player_stats/.test(sql)) {
    const rows = PLAYERS.filter((p) => p.is_bot === 0 && matchId === 7).map((p) => [
      p.steam,
      p.name,
      p.side,
      p.score,
    ]);
    const kills = (steam) => STATS[steam].match_kills;
    rows.sort((a, b) => kills(b[0]) - kills(a[0]) || (a[1] < b[1] ? -1 : a[1] > b[1] ? 1 : 0));
    return { columns: ['steam_id', 'name', 'side', 'score'], rows };
  }
  if (/FROM teams/.test(sql)) return { columns: ['side', 'name'], rows: (TEAMS[matchId] || []).map((r) => [...r]) };
  if (/score_ct, score_t FROM matches/.test(sql)) {
    const id = Number((/ id = (\d+)/.exec(sql) || [])[1]);
    return { columns: ['score_ct', 'score_t'], rows: id in SCORES ? [SCORES[id]] : [] };
  }
  // The rounds read (SQL_ROUNDS): number, winner, reason, duration, site, mvp, names,
  // start and end tick — no kill count (the Kills column reads the round_counted_kills
  // metric, whose rows this fixture does not store: the cell draws the dash).
  if (/FROM rounds r/.test(sql)) {
    const span = (n) => [n, 'A', 'Bomb defused', 1, 'B', '', '', '', '', '', 1000 * n, 1000 * n + 500, ''];
    return { columns: [], rows: matchId === 7 ? [1, 2, 3].map(span) : [] };
  }
  if (/side_switches FROM matches/.test(sql)) {
    return { columns: ['side_switches'], rows: matchId in SWITCHES ? [[SWITCHES[matchId]]] : [] };
  }
  return { err: 'the fixture does not answer: ' + sql };
}

const reads = {
  listMetrics: async () => DEFS,
  getMetricValuesForMatch: async (matchId, ids) => VALUES.filter((v) => v.matchId === matchId && ids.includes(v.metricId)),
  getMetricValuesForPlayer: async () => [],
  getMetricValuesForRound: async () => [],
  getMetricComputeState: async () => [],
  getMetricStates: async () => [],
  componentQuery: async (sql) => answer(sql),
};

// jsdom ships no ResizeObserver: the Positioning radar (HeatmapLayer, through the heatmap card) may bind one on mount.
// The radar layer paints on a canvas; jsdom has none, so a null context (its draw path skips the paint).
dom.window.HTMLCanvasElement.prototype.getContext = () => null;
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

// --- helpers -------------------------------------------------------------------
const sleep = async (ms = 30) => {
  await new Promise((r) => setTimeout(r, ms));
  await compileIdle();
};
const settle = async (rounds = 10) => {
  for (let i = 0; i < rounds; i++) {
    await sleep(25);
    flushSync();
  }
};
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let target = null;
let instances = [];
const navCalls = [];
const unmountAll = () => {
  for (const inst of instances) unmount(inst);
  instances = [];
  if (target) target.remove();
  target = null;
};
const mountFrame = (source, context, props, readsOverride) =>
  mount(Harness, { target, props: { source, context, props, reads: readsOverride, nav: (h) => navCalls.push(h), builtinDir: MATCH_DIR } });
const mountPanel = async ({ source, context, props = {}, reads: readsOverride = reads }) => {
  unmountAll();
  navCalls.length = 0;
  target = document.createElement('div');
  document.body.appendChild(target);
  instances = [mountFrame(source, context, props, readsOverride)];
  await settle();
  return target;
};
// mountPanels mounts several panel sources in their own frames inside ONE target: the
// shape a tab composer stacks them in (the Match → Overview tab: the top-player cards
// and the rosters as sibling panels).
const mountPanels = async ({ sources, context, props = {}, reads: readsOverride = reads }) => {
  unmountAll();
  navCalls.length = 0;
  target = document.createElement('div');
  document.body.appendChild(target);
  instances = sources.map((source) => mountFrame(source, context, props, readsOverride));
  await settle();
  return target;
};

// A cell that is only a Slot dot reads as its state: the yellow dot is 'no-data dot', the red one 'failed dot'.
// The pending marker: a grey dot. The yellow no-data and red failed dots are not pending.
const PENDING_DOT = '.pending-dot:not(.pending-dot-nodata):not(.pending-dot-failed)';
const text = (el) => {
  if (!el) return '';
  const t = el.textContent.replace(/\s+/g, ' ').trim();
  if (t === '' && el.querySelector('.pending-dot-nodata')) return 'no-data dot';
  if (t === '' && el.querySelector('.pending-dot-failed')) return 'failed dot';
  return t;
};
// The rows of a table: each row's cell texts.
const tableRows = (root) =>
  [...root.querySelectorAll('tbody tr:not(.team-head)')].map((tr) => [...tr.children].map((td) => text(td)));
const headers = (root) => [...root.querySelectorAll('thead th')].map((th) => text(th));

const MATCH = { matchId: 7, steamId: null, round: null };
const BACK = { back: 'match/7/scoreboard' };

// --- A. the overview cards -------------------------------------------------------
console.log('A. overview cards (match 7)');
let root = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: MATCH, props: BACK });
const cardName = (c) => {
  const head = c.querySelector('.match-summary-card-head');
  return text(head).replace(text(head.querySelector('.match-summary-team')), '').trim();
};
const favsOf = (c) => [...c.querySelectorAll('.match-summary-favs li')].map((li) => text(li));
const cards = [...root.querySelectorAll('.match-summary-card')];
check('five top-player cards: the players with a z-score, ranked by the sum of their favourable z-scores (Alpha 2.0, Charlie 0.7, Bravo -0.8)',
  cards.map(cardName).join('|') === 'Alpha|Charlie|Bravo', cards.map(cardName).join('|'));
check('every card has the same two metric rows (a missing one is an empty row)',
  cards.every((c) => c.querySelectorAll('.match-summary-favs li').length === 2), cards.map((c) => favsOf(c).length).join('|'));
check('Alpha: the two favourable metrics with the largest z, with their stored values',
  favsOf(cards[0])[0].endsWith('0.90') && favsOf(cards[0])[1].endsWith('75%'), JSON.stringify(favsOf(cards[0])));
check('Charlie: one favourable metric; the second row is empty (kpr z -0.3 is not favourable)',
  favsOf(cards[1])[0].endsWith('70%') && favsOf(cards[1])[1] === '', JSON.stringify(favsOf(cards[1])));
check('Bravo: no favourable metric, so both rows are empty', favsOf(cards[2]).every((t) => t === ''), JSON.stringify(favsOf(cards[2])));
check('the old standout stat cards are gone', root.querySelectorAll('.stat-cell').length === 0);

// --- B. rosters -----------------------------------------------------------------
console.log('B. rosters (match 7)');
root = await mountPanel({ source: panels.ROSTERS_SOURCE, context: MATCH, props: BACK });
const heads = [...root.querySelectorAll('h2')].map((h) => text(h));
check('the CT roster is named by the demo clan name', heads.includes('Alpha Squad roster'), heads.join('|'));
check('the T roster is named by the synthesized team name', heads.includes('team_Charlie roster'), heads.join('|'));
check('the other players get an Other table', heads.includes('Other'), heads.join('|'));
const tables = [...root.querySelectorAll('table')];
check('the roster columns: the player, then K, D, A and ADR', JSON.stringify(headers(root)) === JSON.stringify(['Player', 'K', 'D', 'A', 'ADR', 'Player', 'K', 'D', 'A', 'ADR', 'Player', 'K', 'D', 'A', 'ADR']),
  JSON.stringify(headers(root)));
check('CT: Alpha, Bravo, then Alice (a side switch), with their stored K, D, A and ADR', JSON.stringify(tableRows(tables[0])) === JSON.stringify([['Alpha', '20', '10', '3', '90.5'], ['Bravo', '12', '14', '1', '64.2'], ['Alice', '4', '11', '2', '18.3']]), JSON.stringify(tableRows(tables[0])));
check('T: Charlie then Delta, with their stored values', JSON.stringify(tableRows(tables[1])) === JSON.stringify([['Charlie', '20', '15', '4', '80.0'], ['Delta', '5', '16', '0', '30.0']]), JSON.stringify(tableRows(tables[1])));
check('Other: Echo, and the bot is not listed', JSON.stringify(tableRows(tables[2])) === JSON.stringify([['Echo', '3', '4', '0', '10.0']]), JSON.stringify(tableRows(tables[2])));

// --- C. scoreboard: default layout -------------------------------------------------
console.log('C. scoreboard, default layout (match 7)');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const hs = headers(root);
// No column toggles: every column is shown, in its order. The Columns control is gone.
check('every column shown by default, in the order: name, K, D, A, DMG, Util, ADR, KAST, HS, K/D, KDA, +/-, 2K-5K, Entry%, Open K, Open D, Open +/-, Trade, Streak',
  JSON.stringify(hs) === JSON.stringify(['Name', 'K', 'D', 'A', 'DMG', 'Util', 'ADR', 'KAST %', 'HS %', 'K/D', 'KDA', '+/-', '2K', '3K', '4K', '5K', 'Entry%', 'Open K', 'Open D', 'Open +/-', 'Trade', 'Streak']),
  JSON.stringify(hs));
check('no Columns control is drawn', root.querySelector('.scoreboard-columns') === null);
let rows = tableRows(root);
check('Entry%: the stored entry rate as a percent, a zero is a value (Alpha 50%, Bravo 0%), in the column after 5K',
  rows.find((r) => r[0] === 'Alpha')[hs.indexOf('Entry%')] === '50%' && rows.find((r) => r[0] === 'Bravo')[hs.indexOf('Entry%')] === '0%' && hs.indexOf('Entry%') === 16,
  JSON.stringify(rows.find((r) => r[0] === 'Alpha')));
check('one row per human player in team blocks (CT, T, no side), kills first in a block, the bot left out',
  rows.map((r) => r[0]).join('|') === 'Alpha|Bravo|Alice|Charlie|Delta|Echo', rows.map((r) => r[0]).join('|'));
const alpha = rows[0];
check('Alpha row: the stored values',
  alpha[hs.indexOf('K')] === '20' && alpha[hs.indexOf('A')] === '3' && alpha[hs.indexOf('DMG')] === '1,800' && alpha[hs.indexOf('KAST %')] === '75%',
  JSON.stringify(alpha));
check('the team is the block header, not a column: the T block is named by the synthesized team',
  [...root.querySelectorAll('tbody.team-block tr.team-head')].map((tr) => text(tr))[1].startsWith('team_Charlie'),
  [...root.querySelectorAll('tbody.team-block tr.team-head')].map((tr) => text(tr)).join('|'));
check('the name cell carries the team colour class by final side (the team colour lives on the name)', !!root.querySelector('tbody tr td.name-cell.team-a'));
check('no per-row team chip is drawn', root.querySelector('tbody tr td .chip') === null);
check('a metric that was hidden before (K/D, KDA, 4K, Trade) is shown: a stored value, a zero, the no-data dot for a missing one',
  rows[0][hs.indexOf('K/D')] === '2.00' && rows[0][hs.indexOf('KDA')] === '2.30' && rows[0][hs.indexOf('4K')] === '0' && rows[5][hs.indexOf('Trade')] === 'no-data dot',
  JSON.stringify(rows[0]) + ' ' + JSON.stringify(rows[5]));

check('Open +/-: each stored value as a plain int (no plus sign), Alpha 3, Bravo -2, Alice -1, Charlie -2, Delta -1, Echo 0',
  rows.map((r) => r[hs.indexOf('Open +/-')]).join('|') === '3|-2|-1|-2|-1|0', rows.map((r) => r[hs.indexOf('Open +/-')]).join('|'));

// --- D. sorting by a header ---------------------------------------------------------
console.log('D. header sort');
const deathsHead = [...root.querySelectorAll('thead th button')].find((b) => text(b) === 'D');
click(deathsHead);
await settle(6);
rows = tableRows(root);
check('sorting by deaths puts the most deaths first inside each team block', rows.map((r) => r[0]).join('|') === 'Bravo|Alice|Alpha|Delta|Charlie|Echo', rows.map((r) => r[0]).join('|'));
click([...root.querySelectorAll('thead th button')].find((b) => text(b) === 'D'));
await settle(6);
rows = tableRows(root);
check('a second click reverses the order inside each block (the no-side block stays last)', rows.map((r) => r[0]).join('|') === 'Alpha|Alice|Bravo|Charlie|Delta|Echo', rows.map((r) => r[0]).join('|'));

// D2. the chain: each click on a new header sorts on top of the ones before it.
// Fixture kills: Alpha 20, Charlie 20, Bravo 12, Alice 4, Delta 5, Echo 3 (Alpha and
// Charlie tie); open kills: Alpha 4, Charlie 1, Bravo/Delta/Echo 0; sides:
// Alpha/Bravo/Alice ct, Charlie/Delta t, Echo none. The blocks fix the team order;
// the chain orders the rows inside each block.
console.log('D2. chained header sort');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const clickHeader =(label) => click([...root.querySelectorAll('thead th button')].find((b) => text(b) === label));
const order = () => tableRows(root).map((r) => r[0]).join('|');
const CHAIN = [
  ['start: kills, name breaks the tie', null, 'Alpha|Bravo|Alice|Charlie|Delta|Echo'],
  ['Name (descending) on top', 'Name', 'Bravo|Alpha|Alice|Delta|Charlie|Echo'],
  ['Open K on top: Name order breaks the zero ties', 'Open K', 'Alpha|Bravo|Alice|Charlie|Delta|Echo'],
  ['Open K again reverses the newest key only', 'Open K', 'Bravo|Alice|Alpha|Delta|Charlie|Echo'],
];
for (const [what, label, want] of CHAIN) {
  if (label) {
    clickHeader(label);
    await settle(6);
  }
  check('chain ' + what, order() === want, order() + ' (want ' + want + ')');
}
const sortedMarks = [...root.querySelectorAll('thead th[aria-sort]')].filter((th) => th.getAttribute('aria-sort') !== 'none');
check('only the newest key carries a sort mark', sortedMarks.length === 1 && text(sortedMarks[0].querySelector('button')) === 'Open K', sortedMarks.length);

// --- D3. the formula tooltips ------------------------------------------------------
console.log('D3. header formula tooltips');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const ths = [...root.querySelectorAll('thead th')];
// The sort headers say what a click does (SortTh's default); a metric header adds the formula.
check('Name says what a click does, and carries no formula', ths[0].title.startsWith('Sort by '), ths[0].title);
const metricThs = ths.slice(1);
check('every shown metric header has its formula as its tooltip',
  metricThs.length === 21 && metricThs.every((th) => /^Formula of [a-z_]+$/.test(th.title)),
  metricThs.map((th) => th.title).join('|'));
const dHead = ths.find((th) => text(th) === 'D');
check('the D header names the deaths formula', dHead && dHead.title === 'Formula of match_deaths', dHead && dHead.title);

// --- D4. plus-minus and the best-in-column marks --------------------------------
// Stub plus-minus: Alpha +10, Bravo -2, Alice -1, Charlie +5, Delta -11, Echo 0. Best marks:
// K highest (Alpha and Charlie tie at 20); D lowest (Echo, 4); A highest (Charlie, 4);
// +/- highest (Alpha); Trade highest (Alpha, 2; Echo's dash is not a value).
console.log('D4. plus-minus column and best-in-column marks');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const colOf = (label) => headers(root).indexOf(label);
const pmCol = colOf('+/-');
rows = tableRows(root);
check('plus-minus shows each stored value, signed',
  rows.map((r) => r[0] + ':' + r[pmCol]).join('|') === 'Alpha:+10|Bravo:-2|Alice:-1|Charlie:+5|Delta:-11|Echo:0',
  rows.map((r) => r[0] + ':' + r[pmCol]).join('|'));
const bestOfCol = (label) => [...root.querySelectorAll('tbody tr:not(.team-head)')]
  .filter((tr) => tr.children[colOf(label)].classList.contains('best'))
  .map((tr) => text(tr.children[0])).join('|');
check('K: the highest is marked, and the tie marks both tied rows (Alpha, Charlie)', bestOfCol('K') === 'Alpha|Charlie', bestOfCol('K'));
check('D: the lowest is marked, since deaths is lower-is-better (Echo)', bestOfCol('D') === 'Echo', bestOfCol('D'));
check('A: the highest is marked (Charlie)', bestOfCol('A') === 'Charlie', bestOfCol('A'));
check('+/-: the highest is marked (Alpha)', bestOfCol('+/-') === 'Alpha', bestOfCol('+/-'));
// The sign colour: a class chosen from the stored sign. Positive is favourable, negative unfavourable, zero neutral.
const signOf = (name) => {
  const tr = [...root.querySelectorAll('tbody tr:not(.team-head)')].find((r) => text(r.children[0]) === name);
  const c = tr.children[pmCol];
  return c.classList.contains('cmp-good') ? 'good' : c.classList.contains('cmp-bad') ? 'bad' : 'neutral';
};
check('+/-: a positive value takes the favourable colour (Alpha, Charlie)', signOf('Alpha') === 'good' && signOf('Charlie') === 'good',
  [signOf('Alpha'), signOf('Charlie')].join('|'));
check('+/-: a negative value takes the unfavourable colour (Bravo, Delta)', signOf('Bravo') === 'bad' && signOf('Delta') === 'bad',
  [signOf('Bravo'), signOf('Delta')].join('|'));
check('+/-: zero is neutral (Echo)', signOf('Echo') === 'neutral', signOf('Echo'));
check('the sign colour is on the plus-minus column only: the kills cell carries neither colour',
  [...root.querySelectorAll('tbody tr:not(.team-head)')].every((tr) => !tr.children[colOf('K')].classList.contains('cmp-good') && !tr.children[colOf('K')].classList.contains('cmp-bad')));
check('Trade: the highest stored value is marked; a dash is not a value (Alpha)', bestOfCol('Trade') === 'Alpha', bestOfCol('Trade'));
const alphaK = [...root.querySelectorAll('tbody tr:not(.team-head)')][0].children[colOf('K')];
check('a best cell carries its mark as its tooltip', alphaK.title === 'Best in this column', alphaK.title);

// --- E. a scoreboard row is not clickable ---------------------------------------------
console.log('E. row click');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const firstRow = root.querySelector('tbody tr:not(.team-head)');
click(firstRow);
await settle(4);
check('a row click opens nothing', navCalls.length === 0, JSON.stringify(navCalls));
check('a scoreboard row has no focus stop and no clickable mark',
  firstRow.getAttribute('tabindex') === null && !firstRow.classList.contains('clickable'),
  `tabindex=${firstRow.getAttribute('tabindex')} class=${firstRow.className}`);
const nameBtn = firstRow.querySelector('button.name-link');
click(nameBtn);
await settle(4);
check('the name button opens the profile',
  navCalls.length === 1 && navCalls[0] === '/player/' + ALPHA, JSON.stringify(navCalls));

// --- F. another match's context ----------------------------------------------------
console.log('F. context binds the match');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: BACK });
check('a match with no stored rows shows no rows', tableRows(root).length === 0, JSON.stringify(tableRows(root)));
root = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: BACK });
check('a match with no stored values shows no cards', root.querySelectorAll('.match-summary-card').length === 0);

// --- H. the metric states: calculating and failed --------------------------------------
console.log('H. metric states (match 7)');
const MATCH_STATES = [
  { metricId: idOf('match_kills'), state: 'processing', error: '' },
  { metricId: idOf('match_adr'), state: 'failed', error: 'adr engine error' },
];
const stateReads = {
  ...reads,
  getMetricComputeState: async () => MATCH_STATES,
  getMetricStates: async () => MATCH_STATES,
};
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK, reads: stateReads });
rows = tableRows(root);
const kIdx = headers(root).indexOf('K');
const adrIdx = headers(root).indexOf('ADR');
const kCells = [...root.querySelectorAll(`tbody tr td:nth-child(${kIdx + 1})`)];
check('a metric being calculated draws no state word: the grey pending dot in every row (owner ruling: yellow is only nothing-to-compute)',
  kCells.length === rows.length && kCells.every((td) => !!td.querySelector(PENDING_DOT)), JSON.stringify(rows.map((r) => r[kIdx])));
const failedCells = [...root.querySelectorAll(`tbody tr td:nth-child(${adrIdx + 1})`)];
check('a failed metric header names the failure in its tooltip',
  root.querySelectorAll('thead th')[adrIdx].title === 'Formula of match_adr — couldn’t calculate: adr engine error',
  root.querySelectorAll('thead th')[adrIdx].title);
check('a failed metric shows the red failed dot, with the engine error as its title',
  failedCells.length === 6 && failedCells.every((td) => !!td.querySelector('.pending-dot-failed') && td.title === 'adr engine error'),
  failedCells.map((td) => text(td) + '|' + td.title).join(' '));

// --- I. the match view reads its own match's state -----------------------------------
console.log('I. per-match state (the library word says behind, this match is fresh)');
const perMatchReads = {
  ...reads,
  getMetricComputeState: async () => [{ metricId: idOf('match_kills'), state: 'behind', error: '' }],
  getMetricStates: async () => [{ metricId: idOf('match_kills'), state: 'fresh', error: '' }],
};
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK, reads: perMatchReads });
rows = tableRows(root);
check('the library-wide behind word does not reach this match: its stored values show',
  rows.length > 0 && rows.every((r) => r[3] !== 'Out of date' && /^\d/.test(r[3])), JSON.stringify(rows.map((r) => r[3])));

// --- N. team blocks and filters (DESIGN 6.5) -------------------------------------------
console.log('N. team blocks and filters (match 7)');
let queryCount = 0;
const countedReads = {
  ...reads,
  componentQuery: async (sql) => {
    queryCount++;
    return answer(sql);
  },
};
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK, reads: countedReads });
const readsAtMount = queryCount;
const blockHeads = () => [...root.querySelectorAll('tbody.team-block tr.team-head')].map((tr) => text(tr));
const blockRows = () => [...root.querySelectorAll('tbody.team-block')]
  .map((tb) => [...tb.querySelectorAll('tr:not(.team-head)')].map((tr) => text(tr.children[0])).join('|'));
const filterSelects = () => [...root.querySelectorAll('.scoreboard-filters select')];
const choose = async (sel, value) => {
  sel.value = value;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle(6);
};
const markedOn = (label) => bestOfCol(label);
check('one block per team, CT, T, then no side, each with its name and stored score',
  JSON.stringify(blockHeads()) === JSON.stringify(['Alpha Squad 16', 'team_Charlie 9', 'Other']), JSON.stringify(blockHeads()));
check('each block holds its players, kills first inside the block',
  JSON.stringify(blockRows()) === JSON.stringify(['Alpha|Bravo|Alice', 'Charlie|Delta', 'Echo']), JSON.stringify(blockRows()));
const sideSel = () => filterSelects()[0];
await choose(sideSel(), 't');
check('the T filter keeps both team blocks: Alice (her T rounds) in Alpha\'s block, the T players in team_Charlie\'s',
  JSON.stringify(blockRows()) === JSON.stringify(['Alice', 'Charlie|Delta']) && blockHeads().length === 2, JSON.stringify(blockRows()));
check('the best marks follow the shown T values: Charlie has the most T kills (12), so the mark is his', markedOn('K') === 'Charlie', markedOn('K'));
check('the Player selector is gone: one Side filter only', filterSelects().length === 1);
await choose(sideSel(), 'ct');
check('the CT filter shows only the CT block', JSON.stringify(blockRows()) === JSON.stringify(['Alpha|Bravo|Alice']), JSON.stringify(blockRows()));
check('the CT filter keeps the CT team block whole with its team name', JSON.stringify(blockHeads()) === JSON.stringify(['Alpha Squad 16']), JSON.stringify(blockHeads()));
await choose(sideSel(), 'both');
check('the Both filter shows every block again', JSON.stringify(blockRows()) === JSON.stringify(['Alpha|Bravo|Alice', 'Charlie|Delta', 'Echo']), JSON.stringify(blockRows()));
check('the filters never re-read the match (no query after the mount)', queryCount === readsAtMount, queryCount + ' vs ' + readsAtMount);

// --- N2. the Side filter shows each player's values for that side (CR-021) -----------
console.log('N2. the Side filter reads the per-side values');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const sideSelN2 = () => filterSelects()[0];
const colText = (r, label) => r[headers(root).indexOf(label)];
const byName = (rowsArr, label) => rowsArr.map((r) => r[0] + ':' + colText(r, label)).join('|');
check('the Side filter keeps its label', text(root.querySelector('.scoreboard-filters label')).startsWith('Side'), text(root.querySelector('.scoreboard-filters label')));
await choose(sideSelN2(), 'ct');
let sideRows = tableRows(root);
check('CT: the rows are the players with CT rounds, Alpha, Bravo and Alice (Echo has none)', sideRows.map((r) => r[0]).join('|') === 'Alpha|Bravo|Alice', sideRows.map((r) => r[0]).join('|'));
check('CT: kills, deaths, assists and damage are the CT sums',
  byName(sideRows, 'K') === 'Alpha:14|Bravo:6|Alice:2' && byName(sideRows, 'D') === 'Alpha:5|Bravo:10|Alice:6' &&
  byName(sideRows, 'A') === 'Alpha:2|Bravo:1|Alice:1' && byName(sideRows, 'DMG') === 'Alpha:1,000|Bravo:500|Alice:240',
  [byName(sideRows, 'K'), byName(sideRows, 'D'), byName(sideRows, 'A'), byName(sideRows, 'DMG')].join(' / '));
check('CT: ADR, KAST % and K/D are the CT ratios; Bravo has no CT KAST row, so a dash',
  byName(sideRows, 'ADR') === 'Alpha:100.0|Bravo:50.0|Alice:20.0' && byName(sideRows, 'KAST %') === 'Alpha:70%|Bravo:no-data dot|Alice:50%' && byName(sideRows, 'K/D') === 'Alpha:2.80|Bravo:0.60|Alice:0.33',
  [byName(sideRows, 'ADR'), byName(sideRows, 'KAST %'), byName(sideRows, 'K/D')].join(' / '));
check('CT: KDA and +/- are the CT values, the plus-minus signed',
  byName(sideRows, 'KDA') === 'Alpha:3.20|Bravo:0.70|Alice:0.50' && byName(sideRows, '+/-') === 'Alpha:+9|Bravo:-4|Alice:0',
  [byName(sideRows, 'KDA'), byName(sideRows, '+/-')].join(' / '));
// Util is stored per side (Alice has no CT util row, so a dash); HS %, Open K, Open +/- and Trade have no stored CT row here, so a dash.
check('CT: Util is the CT utility damage, a dash where no CT row is stored',
  byName(sideRows, 'Util') === 'Alpha:300|Bravo:120|Alice:no-data dot', byName(sideRows, 'Util'));
check('CT: the columns with no stored CT row (HS %, Open K, Open +/-, Trade, Streak) are the no-data dot',
  ['HS %', 'Open K', 'Open +/-', 'Trade', 'Streak'].every((l) => sideRows.every((r) => colText(r, l) === 'no-data dot')));
check('CT: the best marks follow the CT values (Alpha: most kills, fewest deaths)', bestOfCol('K') === 'Alpha' && bestOfCol('D') === 'Alpha', bestOfCol('K') + ' / ' + bestOfCol('D'));
await choose(sideSelN2(), 't');
sideRows = tableRows(root);
check('T: the rows are the players with T rounds, Alice, Charlie and Delta', sideRows.map((r) => r[0]).join('|') === 'Alice|Charlie|Delta', sideRows.map((r) => r[0]).join('|'));
check('T: kills, deaths, damage, ADR, KAST % and K/D are the T values',
  byName(sideRows, 'K') === 'Alice:2|Charlie:12|Delta:3' && byName(sideRows, 'D') === 'Alice:5|Charlie:4|Delta:12' && byName(sideRows, 'DMG') === 'Alice:200|Charlie:960|Delta:240' &&
  byName(sideRows, 'ADR') === 'Alice:16.7|Charlie:120.0|Delta:30.0' && byName(sideRows, 'KAST %') === 'Alice:41.7%|Charlie:75%|Delta:25%' && byName(sideRows, 'K/D') === 'Alice:0.40|Charlie:3.00|Delta:0.25',
  [byName(sideRows, 'K'), byName(sideRows, 'D'), byName(sideRows, 'ADR'), byName(sideRows, 'KAST %'), byName(sideRows, 'K/D')].join(' / '));
check('T: KDA and +/- are the T values; Open +/- is the no-data dot',
  byName(sideRows, 'KDA') === 'Alice:0.60|Charlie:3.75|Delta:0.25' && byName(sideRows, '+/-') === 'Alice:-1|Charlie:+8|Delta:-9' && sideRows.every((r) => colText(r, 'Open +/-') === 'no-data dot'),
  [byName(sideRows, 'KDA'), byName(sideRows, '+/-')].join(' / '));
check('T: the best marks follow the T values (Charlie: most kills, fewest deaths)', bestOfCol('K') === 'Charlie' && bestOfCol('D') === 'Charlie', bestOfCol('K') + ' / ' + bestOfCol('D'));
await choose(sideSelN2(), 'both');
check('Both: the match totals come back (Alpha 20, Bravo 12, Alice 4, Charlie 20, Delta 5, Echo 3 kills)',
  byName(tableRows(root), 'K') === 'Alpha:20|Bravo:12|Alice:4|Charlie:20|Delta:5|Echo:3', byName(tableRows(root), 'K'));

// --- N3. a player who switched sides stays in her team's block under every Side filter -------------
// Alice is on team Alpha (final side CT) but played rounds 1 to 12 on T and rounds 13 to 24 on CT. Her row sits in
// Alpha's block (the CT block, by the roster team) under every Side filter, with the values of the side the filter shows.
console.log('N3. a side switch keeps the player in her team block');
root = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK });
const sideTeamBlocks = () => [...root.querySelectorAll('tbody.team-block')].map((tb) => ({
  head: text(tb.querySelector('tr.team-head')),
  rows: [...tb.querySelectorAll('tr:not(.team-head)')].map((tr) => [...tr.children].map((td) => text(td))),
}));
const blockSummary = () => sideTeamBlocks().map((b) => [b.head, b.rows.map((r) => r[0]).join('|')]);
const aliceRow = () => sideTeamBlocks().flatMap((b) => b.rows).find((r) => r[0] === 'Alice');
const aliceBlockHead = () => sideTeamBlocks().find((b) => b.rows.some((r) => r[0] === 'Alice'))?.head ?? '';
const aliceValues = (labels) => labels.map((l) => l + ':' + (aliceRow() ? aliceRow()[headers(root).indexOf(l)] : 'none')).join(' ');
const sideSelN3 = () => filterSelects()[0];
check('Both: Alice is in Alpha\'s block, the blocks CT, T, no side, with the match totals',
  JSON.stringify(blockSummary()) === JSON.stringify([['Alpha Squad 16', 'Alpha|Bravo|Alice'], ['team_Charlie 9', 'Charlie|Delta'], ['Other', 'Echo']]) &&
  aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']) === 'K:4 D:11 A:2 DMG:440 ADR:18.3 KAST %:46% K/D:0.36 KDA:0.55 +/-:-1',
  JSON.stringify(blockSummary()) + ' ' + aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']));
await choose(sideSelN3(), 't');
check('T: Alice stays in Alpha\'s block (not team_Charlie\'s), and both team blocks are kept in order',
  JSON.stringify(blockSummary()) === JSON.stringify([['Alpha Squad 16', 'Alice'], ['team_Charlie 9', 'Charlie|Delta']]),
  JSON.stringify(blockSummary()));
check('T: Alice\'s row is her T-round values, not her CT or match values',
  aliceBlockHead() === 'Alpha Squad 16' && aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']) === 'K:2 D:5 A:1 DMG:200 ADR:16.7 KAST %:41.7% K/D:0.40 KDA:0.60 +/-:-1',
  aliceBlockHead() + ' ' + aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']));
await choose(sideSelN3(), 'ct');
check('CT: Alice is in Alpha\'s block with her CT-round values; the T block has no CT player, so it is not drawn',
  JSON.stringify(blockSummary()) === JSON.stringify([['Alpha Squad 16', 'Alpha|Bravo|Alice']]) && aliceBlockHead() === 'Alpha Squad 16',
  JSON.stringify(blockSummary()));
check('CT: Alice\'s row is her CT-round values, not her T or match values',
  aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']) === 'K:2 D:6 A:1 DMG:240 ADR:20.0 KAST %:50% K/D:0.33 KDA:0.50 +/-:0',
  aliceValues(['K', 'D', 'A', 'DMG', 'ADR', 'KAST %', 'K/D', 'KDA', '+/-']));
await choose(sideSelN3(), 'both');
check('Both again: the block layout and Alice\'s match totals come back',
  JSON.stringify(blockSummary()) === JSON.stringify([['Alpha Squad 16', 'Alpha|Bravo|Alice'], ['team_Charlie 9', 'Charlie|Delta'], ['Other', 'Echo']]) &&
  aliceValues(['K', 'D', 'DMG']) === 'K:4 D:11 DMG:440', aliceValues(['K', 'D', 'DMG']));

// --- G. the strings every panel shows come from the same table --------------------
console.log('G. panel registry');
check('the four panels are Svelte builtins in builtins/match', Object.keys(panels).length === 4 && ['MatchOverview', 'MatchRosters', 'MatchScoreboard', 'MatchRounds'].every((n) => existsSync(resolve(MATCH_DIR, n + '.svelte'))));
check('the Match view’s roster heading suffix is the catalog’s', S.match.rosterSuffix === 'roster');

// --- H. loading: a panel whose read is in flight keeps its root and shows the throbber -----
console.log('H. loading state');
const held = [];
const pendingReads = { ...reads, componentQuery: () => new Promise((r) => held.push(r)) };
root = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: MATCH, props: BACK, reads: pendingReads });
// The panel holds its cards (each a loading shell): the cards are the containers that show the spinner,
// the frame around them does not.
// (Progressive: the cards draw at once with their pending markers, and no card is held behind a spinner.)
check('while the read is in flight, the five cards draw with pending markers and none is busy',
  root.querySelectorAll('.match-summary-card').length === 5 && root.querySelectorAll('.match-summary-card-pending .pending-dot').length === 5 &&
  !root.querySelector('.load-busy'), String(root.querySelectorAll('.match-summary-card-pending .pending-dot').length));
held.forEach((r) => r({ columns: [], rows: [] }));
await settle();
check('once the read settles, the root is no longer busy',
  !root.querySelector('.match-overview').classList.contains('load-busy'));

// --- I. a pure composer never shows the busy state; its child does ----------------------
console.log('I. composer');
const composerSrc = `<script>
  let { spectra, context } = $props();
</script>
<div class="comp-root"><spectra.Child name="match-overview" props={{ back: '' }} /></div>`;
const heldReads = [];
const busyComposerReads = { ...reads, componentQuery: () => new Promise((r) => heldReads.push(r)) };
root = await mountPanel({ source: composerSrc, context: MATCH, props: {}, reads: busyComposerReads });
await settle();
const compRoot = root.querySelector('.frame-panel');
const childRoot = root.querySelector('.match-overview').closest('.frame-panel');
check('a pure composer is not busy (no busy class, aria-busy not true) while its child reads',
  !!compRoot && !compRoot.classList.contains('load-busy') && compRoot.getAttribute('aria-busy') !== 'true');
check('the child that reads draws its cards with pending markers, not a spinner (it is not busy)', !!childRoot && childRoot.querySelectorAll('.match-summary-card .pending-dot').length === 5 && !childRoot.querySelector('.load-busy'));
heldReads.forEach((r) => r({ columns: [], rows: [] }));

// --- J. the M8 utility summary: one column per player (CT, then T, then no side), one row per metric,
// the best marks, and no team totals (UtilSummary.svelte's own comment) -------
console.log('J. utility summary (match 7)');
const UTIL_SOURCE = readFileSync(resolve('src/lib/builtins/util/UtilSummary.svelte'), 'utf8');
const fmt = await import(pathToFileURL(resolve('src/lib/fmt.js')).href);
root = await mountPanel({ source: UTIL_SOURCE, context: MATCH, props: BACK });
// The player columns: the second header row, after the Name column.
const playerHeads = [...root.querySelectorAll('thead tr:nth-child(2) th')].map((th) => text(th));
check('one column per human player: CT, then T, then the player with no side (the bot left out)',
  playerHeads.join('|') === 'Alice|Alpha|Bravo|Charlie|Delta|Echo', playerHeads.join('|'));
// The first header row: the Name column, then one block per team, each spanning its players.
const teamHeads = [...root.querySelectorAll('thead tr:first-child th')].map((th) => [text(th), th.colSpan]);
check('the team blocks: CT (Alice, Alpha, Bravo), T (Charlie, Delta), no side (Echo)',
  JSON.stringify(teamHeads) === JSON.stringify([['Name', 1], ['Alpha Squad', 3], ['team_Charlie', 2], ['Other', 1]]), JSON.stringify(teamHeads));
const groupHeads = [...root.querySelectorAll('tbody tr.group-head th')].map((th) => text(th));
check('the metric groups in order: Thrown, Effect and Waste at death', JSON.stringify(groupHeads) === JSON.stringify(['Thrown', 'Effect', 'Waste at death']), groupHeads.join('|'));
const UTIL_COLS = ['Flashes thrown', 'Smokes thrown', 'HE thrown', 'Fire thrown', 'Decoys thrown', 'Grenades thrown',
  'Flash success %', 'Enemies blinded per flash', 'Enemy blind time per flash (s)', 'Blind kills', 'Flash assists',
  'HE damage per HE', 'Utility damage dealt', 'Blind time (ms)', 'Times flashed', 'Unused smoke at death', 'Unused HE at death', 'Unused molotov at death',
  'Unused incendiary at death', 'Unused decoy at death', 'Unused utility at death'];
// The per-player teammate blind rows (team_flashes and team_flash_time, addressed per player) sit after Times flashed.
UTIL_COLS.splice(UTIL_COLS.indexOf('Times flashed') + 1, 0, 'Teammates blinded', 'Teammate blind time (ms)');
// Each metric row: its label in the first cell, then one cell per player column.
const metricRows = [...root.querySelectorAll('tbody tr:not(.group-head):not(.team-total)')];
const metricLabels = metricRows.map((tr) => text(tr.children[0]));
check('the thrown, effect and waste rows are in the table, in order', JSON.stringify(metricLabels) === JSON.stringify(UTIL_COLS), metricLabels.join('|'));
const rowOf = (label) => metricRows.find((tr) => text(tr.children[0]) === label);
const cellOf = (name, label) => {
  const tr = rowOf(label);
  return tr ? text(tr.children[playerHeads.indexOf(name) + 1]) : undefined;
};
check('Alpha: the thrown counts are the stored counts',
  cellOf('Alpha', 'Flashes thrown') === '5' && cellOf('Alpha', 'Smokes thrown') === '4' && cellOf('Alpha', 'Fire thrown') === '2',
  JSON.stringify(cellOf('Alpha', 'Flashes thrown')));
check('Alpha: the effect values are formatted by their kind',
  cellOf('Alpha', 'Flash success %') === '60%' && cellOf('Alpha', 'Enemies blinded per flash') === '1.40',
  cellOf('Alpha', 'Flash success %'));
check('Alpha: the unused value is a currency value', cellOf('Alpha', 'Unused utility at death') === fmt.fmtMetric(350, 'currency'), cellOf('Alpha', 'Unused utility at death'));
check('Echo: a missing stored value is a dash', cellOf('Echo', 'Flash success %') === 'no-data dot' && cellOf('Echo', 'Unused smoke at death') === 'no-data dot',
  cellOf('Echo', 'Flash success %'));
check('the per-death unused rows are removed: no "value per death" row in the table',
  metricLabels.every((l) => !/value per death$/.test(l)),
  metricLabels.filter((l) => /value per death$/.test(l)).join('|'));
// No team total rows: the per-player teammate blind rows replace the Effect team footer.
const totalRows = [...root.querySelectorAll('tbody tr.team-total')].map((tr) => [...tr.children].map((td) => text(td)));
check('no team total rows: every row is per player (the Thrown total and the team flash rows are gone)',
  JSON.stringify(totalRows) === JSON.stringify([]), JSON.stringify(totalRows));
const bestUtil = (label) => playerHeads
  .filter((name, i) => rowOf(label).children[i + 1].classList.contains('best'))
  .join('|');
check('Flashes thrown: the highest is marked (Bravo, 7)', bestUtil('Flashes thrown') === 'Bravo', bestUtil('Flashes thrown'));
check('Smokes thrown: the highest is marked (Alpha, 4)', bestUtil('Smokes thrown') === 'Alpha', bestUtil('Smokes thrown'));
check('Unused smoke at death: the lowest is marked, and the tie marks every tied row (Alpha, Charlie, Delta)', bestUtil('Unused smoke at death') === 'Alpha|Charlie|Delta', bestUtil('Unused smoke at death'));
check('Unused utility at death: the lowest is marked (Delta, 0)', bestUtil('Unused utility at death') === 'Delta', bestUtil('Unused utility at death'));
check('Enemy blind time per flash: the highest is marked (Charlie, 2)', bestUtil('Enemy blind time per flash (s)') === 'Charlie', bestUtil('Enemy blind time per flash (s)'));
check('Teammates blinded: the lowest is marked (Delta, 1)', bestUtil('Teammates blinded') === 'Delta', bestUtil('Teammates blinded'));
check('Teammate blind time: the lowest is marked (Delta, 120)', bestUtil('Teammate blind time (ms)') === 'Delta', bestUtil('Teammate blind time (ms)'));
check('Alpha: the per-player teammate blind values', cellOf('Alpha', 'Teammates blinded') === '4' && cellOf('Alpha', 'Teammate blind time (ms)') === '400',
  cellOf('Alpha', 'Teammates blinded') + '/' + cellOf('Alpha', 'Teammate blind time (ms)'));

// --- K. the M7 trades table: one row per player in team blocks, the best marks, no team footer (CR-054) --------
console.log('K. trades table (match 7)');
const TRADES_SOURCE = readFileSync(resolve('src/lib/builtins/match/CombatTrades.svelte'), 'utf8');
root = await mountPanel({ source: TRADES_SOURCE, context: MATCH, props: BACK });
rows = tableRows(root);
check('one row per human player: CT, then T, then the player with no side (the bot left out)',
  rows.map((r) => r[0]).join('|') === 'Alice|Alpha|Bravo|Charlie|Delta|Echo', rows.map((r) => r[0]).join('|'));
const TRADE_COLS = ['Opportunities', 'Trade kills', 'Trade success %', 'Trade attempt %', 'Traded deaths', 'Traded death %', 'Trade involvement per round'];
const tradeHeads = headers(root);
check('the trade columns are in the table, in order after Name',
  JSON.stringify(tradeHeads) === JSON.stringify(['Name', ...TRADE_COLS]), tradeHeads.join('|'));
const tc = (label) => TRADE_COLS.indexOf(label) + 1;
const tradeCell = (name, label) => (rows.find((r) => r[0] === name) || [])[tc(label)];
check('Alpha: the stored counts and rates, formatted by their kind',
  tradeCell('Alpha', 'Opportunities') === '4' && tradeCell('Alpha', 'Trade kills') === '2'
  && tradeCell('Alpha', 'Trade success %') === '50%' && tradeCell('Alpha', 'Trade attempt %') === '75%'
  && tradeCell('Alpha', 'Traded deaths') === '1' && tradeCell('Alpha', 'Traded death %') === '50%'
  && tradeCell('Alpha', 'Trade involvement per round') === '0.25', JSON.stringify(rows[0]));
check('Bravo: a stored zero is a value, not a dash (0 trade success, 0 traded-death rate)',
  tradeCell('Bravo', 'Trade success %') === '0%' && tradeCell('Bravo', 'Traded death %') === '0%' && tradeCell('Bravo', 'Trade kills') === '0',
  JSON.stringify(rows[1]));
check('Delta: no opportunities leaves the rates as dashes',
  tradeCell('Delta', 'Trade success %') === 'no-data dot' && tradeCell('Delta', 'Trade attempt %') === 'no-data dot' && tradeCell('Delta', 'Traded death %') === 'no-data dot',
  JSON.stringify(rows[3]));
check('Echo: no trade row at all is a dash in every trade column', TRADE_COLS.every((l) => tradeCell('Echo', l) === 'no-data dot'), JSON.stringify(rows[4]));
check('Delta: no stored involvement is a dash; Bravo: a stored zero reads 0.00',
  tradeCell('Delta', 'Trade involvement per round') === 'no-data dot' && tradeCell('Bravo', 'Trade involvement per round') === '0.00',
  JSON.stringify([rows[1], rows[3]]));
check('CR-054: no team footer under the trades table',
  root.querySelectorAll('table tfoot').length === 0,
  String(root.querySelectorAll('table tfoot').length));
const bestTrade = (label) => [...root.querySelectorAll('tbody tr:not(.team-head)')]
  .filter((tr) => tr.children[tc(label)].classList.contains('best'))
  .map((tr) => text(tr.children[0])).join('|');
check('Trade kills: the highest is marked (Alpha, 2)', bestTrade('Trade kills') === 'Alpha', bestTrade('Trade kills'));
check('Trade success: the highest is marked (Alpha, 50%)', bestTrade('Trade success %') === 'Alpha', bestTrade('Trade success %'));
check('the columns with no favourable direction carry no best mark (opportunities, attempt rate, traded deaths, traded-death rate)',
  ['Opportunities', 'Trade attempt %', 'Traded deaths', 'Traded death %', 'Trade involvement per round'].every((l) => bestTrade(l) === ''),
  ['Opportunities', 'Trade attempt %', 'Traded deaths', 'Traded death %', 'Trade involvement per round'].map(bestTrade).join('|'));
check('exactly two best marks in the table', root.querySelectorAll('tbody td.best').length === 2, String(root.querySelectorAll('tbody td.best').length));
check('the team blocks stay: CT and T headers name the teams', root.querySelectorAll('tbody.team-block tr.team-head').length === 3, String(root.querySelectorAll('tbody.team-block tr.team-head').length));

// --- L. the weapons table (CR3-070: the Weapons tab merged into the Aim tab's Weapons sub-tab, MatchAimWeapons.svelte):
// team, then player (a summary per player that expands to its weapons), the best marks within each weapon
console.log('L. weapons table (match 7)');
root = await mountPanel({ source: WEAPON_SOURCE, context: MATCH, props: { ...BACK } });
const WEAPON_COLS = ['Damage', 'Damage per round', 'Kills', 'Headshots', 'HS %', 'Shots', 'Hits', 'Accuracy %', 'Head accuracy %', 'TTD (ms)', 'TTK (ms)'];
check('the weapon columns are in the table, in order after Name',
  JSON.stringify(headers(root)) === JSON.stringify(['Name', ...WEAPON_COLS]), headers(root).join('|'));
const weaponTeamHeads = () => [...root.querySelectorAll('tbody.weapon-team-block tr.team-head')].map((tr) => text(tr));
const summaryRows = () => [...root.querySelectorAll('tbody tr.player-row')].map((tr) => [...tr.children].map((td) => text(td)));
const weaponRowsAll = () => [...root.querySelectorAll('tbody tr.weapon-row')];
check('one team block per side, each headed by its team name (Alpha Squad, then team_Charlie)',
  JSON.stringify(weaponTeamHeads()) === JSON.stringify(['Alpha Squad', 'team_Charlie']), JSON.stringify(weaponTeamHeads()));
// Each player line is the canonical expandable row (rowexpand.js): a clickable,
// focusable row with aria-expanded, ONE player open at a time — clicking the row
// expands it and collapses the player above; the name's ProfileLink is a control
// and is ignored by the row handler. Collapsed by default, so no weapon rows.
// The summary totals the counts over the player's weapons (the per-weapon rows below) and derives HS % and
// accuracy from those totals.
// The time columns (CR3-070, the merged Aim table) carry the player's match-scope time totals as the summary.
// The damage-per-round column's summary is the player's ADR (match_adr): damage per round IS ADR.
const SUMMARY = [
  ['Alpha', '800', '90.5', '7', '4', '57.1%', '46', '21', '45.7%', '50%', '350', '900'],
  ['Bravo', '340', '64.2', '2', '1', '50%', '34', '10', '29.4%', '25%', '420', '980'],
  ['Charlie', '420', '80.0', '4', '3', '75%', '40', '12', '30%', '40%', '300', '850'],
  ['Delta', '90', '30.0', '1', '0', '0%', '5', '1', '20%', '0%', 'no-data dot', '960'],
];
check('collapsed by default: one summary row per player, the name then the totals, and no weapon rows',
  JSON.stringify(summaryRows()) === JSON.stringify(SUMMARY) && weaponRowsAll().length === 0, JSON.stringify(summaryRows()));
// The World pseudo-weapon is in the fixture (a stored row for Alpha): it
// contributes to no total and renders as no row (isWorldWeapon).
check('a World row in the fixture reaches no summary total (Alpha stays at the 7 real kills)',
  summaryRows()[0][3] === '7', summaryRows()[0][3]);
// The count and rate summaries carry no mark; the ADR and head accuracy summaries are higher-is-better
// (Alpha on both), the two time summaries are the player-level aim marks (lowest wins): Charlie on both.
check('the summary rows mark the ADR and head accuracy (Alpha) and the time totals (Charlie, time to damage and time to kill)',
  [...root.querySelectorAll('tbody tr.player-row td.best')].every((td) => [2, 9, 10, 11].includes([...td.parentElement.children].indexOf(td))) &&
  [...root.querySelectorAll('tbody tr.player-row td.best')].map((td) => text(td.parentElement.children[0])).join('|') === 'Alpha|Alpha|Charlie|Charlie',
  [...root.querySelectorAll('tbody tr.player-row td.best')].map((td) => text(td.parentElement.children[0])).join('|'));
// The expand toggle is the ROW itself (rowexpand.js): a click on the row — never
// on its controls — flips it. One player is open at a time, so each expansion is
// captured as a snapshot before the next player opens.
const playerRowOf = (name) => [...root.querySelectorAll('tbody tr.player-row')].find((tr) => text(tr.children[0]) === name);
const openPlayer = async (name) => {
  playerRowOf(name)?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await settle(4);
};
// The player an expanded weapon row belongs to: the nearest summary row above it.
const ownerOf = (tr) => {
  let p = tr.previousElementSibling;
  while (p && !p.classList.contains('player-row')) p = p.previousElementSibling;
  return text(p.children[0]);
};
const capture = () =>
  weaponRowsAll().map((tr) => ({
    owner: ownerOf(tr),
    cells: [...tr.children].map((td) => ({ t: text(td), best: td.classList.contains('best') })),
  }));
const snap = {};
await openPlayer('Alpha');
check('expanded: the player shows one row per weapon (AK-47, AWP), the stored values formatted',
  JSON.stringify(weaponRowsAll().map((tr) => [...tr.children].map((td) => text(td)))) === JSON.stringify([
    ['AK-47', '600', '40.0', '5', '2', '40%', '40', '18', '45%', '20%', '300', '900'],
    ['AWP', '200', '13.5', '2', '2', '100%', '6', '3', '50%', '50%', '500', 'no-data dot'],
  ]), JSON.stringify(weaponRowsAll().map((tr) => [...tr.children].map((td) => text(td)))));
check('expanded: the weapons are grouped by type, rifle (AK-47) then sniper (AWP), under a heading each',
  JSON.stringify([...root.querySelectorAll('tr.weapon-type-head th')].map((th) => text(th))) === JSON.stringify(['Rifles', 'Snipers']),
  JSON.stringify([...root.querySelectorAll('tr.weapon-type-head th')].map((th) => text(th))));
snap.Alpha = capture();
await openPlayer('Bravo');
check('opening a second player collapses the first (ONE expanded player at a time)',
  playerRowOf('Alpha').getAttribute('aria-expanded') === 'false' &&
    playerRowOf('Bravo').getAttribute('aria-expanded') === 'true' &&
    weaponRowsAll().length > 0 &&
    weaponRowsAll().every((tr) => ownerOf(tr) === 'Bravo'),
  JSON.stringify(weaponRowsAll().map(ownerOf)));
snap.Bravo = capture();
await openPlayer('Charlie');
snap.Charlie = capture();
await openPlayer('Delta');
snap.Delta = capture();
check('CR3-072: the blank Desert Eagle row (zeros only) is left out; Delta shows its AWP alone',
  JSON.stringify(snap.Delta.map((r) => r.cells[0].t)) === JSON.stringify(['AWP']),
  JSON.stringify(snap.Delta.map((r) => r.cells[0].t)));
check('a knife that did damage stays (Bravo); one only swung is left out (Delta, above), its swings out of the totals too',
  JSON.stringify(snap.Bravo.map((r) => r.cells[0].t)) === JSON.stringify(['AK-47', 'Knife']),
  JSON.stringify(snap.Bravo.map((r) => r.cells[0].t)));
check('the summary stays in place when expanded: the name leads each player line, the totals stay',
  JSON.stringify(summaryRows()) === JSON.stringify(SUMMARY), JSON.stringify(summaryRows()));
// The best marks are within each weapon: the highest value among the rows of one weapon, as 'player/weapon'.
// ONE player is open at a time now (the canonical rowexpand rule), so the per-weapon marks come from the
// per-player snapshots — walked in team-block order (Alpha, Bravo, Charlie, Delta), the order the live
// query read them in when every disclosure could be open at once.
const weaponBestOf = (col) => {
  const idx = WEAPON_COLS.indexOf(col) + 1;
  return Object.entries(snap)
    .flatMap(([name, rows]) => rows.filter((r) => r.cells[idx].best).map((r) => `${name}/${r.cells[0].t}`))
    .join('|');
};
check('Kills: the highest within each weapon is marked (Alpha, AK-47 and Alpha, AWP)', weaponBestOf('Kills') === 'Alpha/AK-47|Alpha/AWP', weaponBestOf('Kills'));
check('Headshots: the highest within each weapon (Charlie, AK-47; Alpha, AWP)', weaponBestOf('Headshots') === 'Alpha/AWP|Charlie/AK-47', weaponBestOf('Headshots'));
check('Shots: a tie within AK-47 marks both tied rows (Alpha and Charlie), AWP is Alpha', weaponBestOf('Shots') === 'Alpha/AK-47|Alpha/AWP|Charlie/AK-47', weaponBestOf('Shots'));
check('Accuracy: the highest within each weapon (Alpha, AK-47; Alpha, AWP)', weaponBestOf('Accuracy %') === 'Alpha/AK-47|Alpha/AWP', weaponBestOf('Accuracy %'));
check('HS %: the highest within each weapon (Charlie, AK-47; Alpha, AWP)', weaponBestOf('HS %') === 'Alpha/AWP|Charlie/AK-47', weaponBestOf('HS %'));
check('Damage: the highest within each weapon (Alpha, AK-47; Alpha, AWP)', weaponBestOf('Damage') === 'Alpha/AK-47|Alpha/AWP|Bravo/Knife', weaponBestOf('Damage'));
// Fifteen count and rate marks (one per weapon per column, two on the AK-47 shots), four time marks within the weapons
// (the lowest per weapon: AK-47 and AWP on each time column) and the two summary time marks.
check('the per-weapon head accuracy marks are within each weapon: Alpha (AWP), Charlie (AK-47), in row order', weaponBestOf('Head accuracy %') === 'Alpha/AWP|Charlie/AK-47', weaponBestOf('Head accuracy %'));
check('the best marks: fifteen count and rate marks, two damage-per-round marks (AK-47 Alpha, AWP Delta), six time and head marks within the weapons (two per time column, two per-weapon head accuracy), four on the summaries (Alpha on the ADR and the head accuracy, Charlie on both time totals), one on Bravo\'s knife damage and one on its hits: twenty-nine',
  root.querySelectorAll('tbody tr.player-row td.best').length +
    Object.values(snap).reduce((n, rows) => n + rows.reduce((m, r) => m + r.cells.filter((c) => c.best).length, 0), 0) === 29,
  String(root.querySelectorAll('tbody tr.player-row td.best').length +
    Object.values(snap).reduce((n, rows) => n + rows.reduce((m, r) => m + r.cells.filter((c) => c.best).length, 0), 0)));

// --- M. the M6 duels: the openings table, the kill and killed-by matrices -------------
console.log('M. duels (match 7)');
const DUELS_SOURCE = readFileSync(resolve('src/lib/builtins/match/CombatDuels.svelte'), 'utf8');
// The Duels subtab is its own content group (CombatDuelMatrix): the kill matrix is mounted from its own source.
const DUEL_MATRIX_SOURCE = readFileSync(resolve('src/lib/builtins/match/CombatDuelMatrix.svelte'), 'utf8');
// The Combat tab's Openings sub-tab (sub 'openings') and its Duels sub-tab (sub 'duels') are two mounts of this file.
root = await mountPanel({ source: DUELS_SOURCE, context: MATCH, props: { ...BACK } });
const openRoot = root;
const openTable = root.querySelector('table');
// The rate headers show a short label; the full name is the sr-only text (and the tooltip). The visible text excludes the sr-only span.
const visibleHeaders = (root) => [...root.querySelectorAll('thead th')].map((th) => {
  const c = th.cloneNode(true);
  c.querySelectorAll('.sr-only').forEach((e) => e.remove());
  return text(c);
});
check('CR-052: the openings table has one row per player, with plain headers (no team column; CT and T group the attempts and deaths in a second header row; no most-killed, most-died-to or best-weapon columns)',
  JSON.stringify(visibleHeaders(openTable)) === JSON.stringify(['Name', 'Attempt %', 'Success %', 'Death %', 'Traded death %', 'CT', 'T', 'Attempts', 'Deaths', 'Attempts', 'Deaths']),
  JSON.stringify(visibleHeaders(openTable)));
check('the rate headers keep their full names as the tooltip',
  JSON.stringify([...openTable.querySelectorAll('thead tr:first-child th.num')].slice(0, 4).map((th) => (th.getAttribute('title') || '').split('\n')[0])) === JSON.stringify(['Opening attempt %', 'Opening success %', 'Opening death %', 'Opening traded death %']),
  JSON.stringify([...openTable.querySelectorAll('thead tr:first-child th.num')].map((th) => th.getAttribute('title'))));
const openRows = [...openTable.querySelectorAll('tbody tr:not(.team-head)')].map((tr) => [...tr.children].map((td) => text(td)));
check('openings: one row per human player (CT, T, no side), the stored rates, the traded-death rate, the by-side counts, dashes where none',
  JSON.stringify(openRows) === JSON.stringify([
    ['Alice', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
    ['Alpha', '50%', '60%', '25%', '50%', '3', '1', '2', 'no-data dot'],
    ['Bravo', '25%', '0%', '50%', '0%', '1', '2', 'no-data dot', '2'],
    ['Charlie', '40%', '50%', '25%', 'no-data dot', 'no-data dot', '1', '4', 'no-data dot'],
    ['Delta', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
    ['Echo', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
  ]), JSON.stringify(openRows));

// The team footer is gone: the openings table has no tfoot, so no team opening kills row.
check('openings: no footer row (the team opening kills are not shown)',
  openTable.querySelector('tfoot') === null && !openRoot.textContent.includes('Opening kills'),
  String(openTable.querySelectorAll('tfoot tr').length));
// T10: the openings rows are grouped by team (CT, T, then no side), each block under a team-head row, as the scoreboard.
check('T10: the openings table has three team blocks (CT, T, no side), each with a team-head row, the rows in the table order',
  openTable.querySelectorAll('tbody.team-block').length === 3 &&
  JSON.stringify([...openTable.querySelectorAll('tbody.team-block')].map((tb) => [...tb.querySelectorAll('tr.team-head th')].length + ':' + [...tb.querySelectorAll('tr:not(.team-head) td.name-cell')].map((td) => text(td)).join(','))) ===
    JSON.stringify(['1:Alice,Alpha,Bravo', '1:Charlie,Delta', '1:Echo']),
  JSON.stringify([...openTable.querySelectorAll('tbody.team-block')].map((tb) => tb.innerHTML.slice(0, 120))));
// T11: the openings names are team-coloured by side (team-a for CT, team-b for T, none for no side); the CT and T columns keep the side classes.
check('T11: the openings names carry the team colour by side (CT team-a, T team-b, no side none); the header keeps no team colour; the CT and T columns carry the side classes',
  JSON.stringify([...openTable.querySelectorAll('tbody td.name-cell')].map((td) => (td.classList.contains('team-a') ? 'team-a' : td.classList.contains('team-b') ? 'team-b' : '-'))) ===
    JSON.stringify(['team-a', 'team-a', 'team-a', 'team-b', 'team-b', '-']) &&
  !openTable.querySelector('thead .team-a, thead .team-b') &&
  openTable.querySelector('thead tr:first-child th:nth-child(6)').classList.contains('side-ct') &&
  openTable.querySelector('thead tr:first-child th:nth-child(7)').classList.contains('side-t') &&
  openTable.querySelectorAll('tbody td.side-ct').length === 12 && openTable.querySelectorAll('tbody td.side-t').length === 12,
  openTable.querySelector('thead').innerHTML.slice(0, 300));

check('the openings sub-tab holds the openings table only (the by-side table is gone)',
  openRoot.querySelectorAll('table.openings-table').length === 1 && !openRoot.querySelector('.openings-side-table'),
  String(openRoot.querySelectorAll('table').length));

root = await mountPanel({ source: DUEL_MATRIX_SOURCE, context: MATCH, props: { ...BACK } });
// CR-051: the kill matrix alone. No view toggle, and no killed-by or share matrix.
const duelMatrix = () => root.querySelector('table.duel-matrix');
check('duels: one matrix on the page (the three views are one table), in a scroll wrapper',
  root.querySelectorAll('table.duel-matrix').length === 1 && duelMatrix().closest('.table-scroll') !== null,
  String(root.querySelectorAll('table.duel-matrix').length));
check('duels: no view toggle, and no killed-by or share text on the page',
  root.querySelectorAll('.comb-kinds, .comb-kinds button, .comb-kind').length === 0 &&
  !/Killed-by matrix|Share of deaths by killer|Victim \/ killer/.test(text(root)),
  String(root.querySelectorAll('.comb-kinds, .comb-kind').length));

const matrixOf = (table) => {
  const head = [...table.querySelectorAll('thead th')].map((th) => text(th));
  const body = [...table.querySelectorAll('tbody tr:not(.team-head)')].map((tr) => [...tr.children].map((td) => text(td)));
  const foot = [...table.querySelectorAll('tfoot tr')].map((tr) => [...tr.children].map((td) => text(td)));
  return { head, body, foot, diag: table.querySelectorAll('td.diag').length };
};
const km = matrixOf(duelMatrix());
check('kill matrix: the killer-by-victim header, with the stored kills as the row total',
  JSON.stringify(km.head) === JSON.stringify(['Killer / victim', 'Alice', 'Alpha', 'Bravo', 'Charlie', 'Delta', 'Echo', 'Kills']), JSON.stringify(km.head));
check('kill matrix: the stored cells, each with the killed-by share beneath it where stored (the victim\'s deaths by that killer), the blank diagonal, a dash for no kills, and the stored kills per killer',
  JSON.stringify(km.body) === JSON.stringify([
    ['Alice', '', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', '4'],
    ['Alpha', 'no-data dot', '', '3 100%', '2', '4', 'no-data dot', '20'],
    ['Bravo', 'no-data dot', '1 50%', '', '5', 'no-data dot', 'no-data dot', '12'],
    ['Charlie', 'no-data dot', '2 25%', '6', '', '3', 'no-data dot', '20'],
    ['Delta', 'no-data dot', '1', 'no-data dot', 'no-data dot', '', 'no-data dot', '5'],
    ['Echo', 'no-data dot', '3', 'no-data dot', 'no-data dot', 'no-data dot', '', '3'],
  ]), JSON.stringify(km.body));
check('kill matrix: the footer is the stored deaths per victim, not the sum of the cells', JSON.stringify(km.foot) === JSON.stringify([['Deaths', '11', '10', '14', '15', '16', '4', '']]), JSON.stringify(km.foot));
check('kill matrix: six diagonal cells, blank', km.diag === 6, String(km.diag));
// CR3-040: the duel grid is grouped by team (a team header row per block: Alpha Squad, team_Charlie, then Other),
// and every row and column name is a profile link (a name-link button) in its team's colour.
const duelHeads = [...duelMatrix().querySelectorAll('tbody tr.team-head th')].map((th) => text(th) + '|' + th.className.replace(/\s*svelte-\w+/g, ''));
check('CR3-040: the duel grid has a team block per team, named by it (Alpha Squad, team_Charlie, Other)',
  JSON.stringify(duelHeads) === JSON.stringify(['Alpha Squad|team-a', 'team_Charlie|team-b', 'Other|']), JSON.stringify(duelHeads));
const duelRowNames = [...duelMatrix().querySelectorAll('tbody th[scope="row"]')].map((th) => [th.className, th.querySelector('button.name-link')?.className || '']);
const duelColNames = [...duelMatrix().querySelectorAll('thead th button.name-link')].map((b) => b.className);
check('CR3-040: each duel name is a profile link, coloured by its team (rows and columns)',
  duelRowNames.every(([c, b]) => b.includes('name-link') && (c.includes('team-a') ? b.includes('team-a') : c.includes('team-b') ? b.includes('team-b') : true)) &&
  duelRowNames.length === 6 && duelColNames.length === 6,
  JSON.stringify(duelRowNames));

// --- N. the Overview is minimal: the identity cards and the top-player cards, no team table, no observations ---
console.log('N. overview is minimal (match 7)');
// The Overview tab's composer stacks the overview panel and the rosters as siblings
// (MatchTabs), so both mount in one target — the shape the tab renders.
root = await mountPanels({ sources: [panels.OVERVIEW_SOURCE, panels.ROSTERS_SOURCE], context: MATCH, props: BACK });
check('overview: no team comparison table and no observations block',
  !root.querySelector('.match-summary-teams') && !root.querySelector('.match-summary-observations') && !text(root).includes('Team comparison') && !text(root).includes('Observations'),
  text(root).slice(0, 160));
// The Bombs panel is removed from the Overview: no bombs block and no Bombs heading.
check('overview: no Bombs panel or heading (removed)',
  !root.querySelector('.match-team-bombs') && !root.querySelector('.match-team-bomb-list') && !text(root).includes('Bombs'),
  text(root).slice(0, 160));
check('overview: the top-player cards remain under the Top players heading',
  text(root.querySelector('.match-summary-cards .card-pile-head')) === 'Top players' && root.querySelectorAll('.match-summary-card').length > 0);
// R-Z: a top-player card shows the stored value and a bar, not the z-score. Each bar is a share (0 to 100%) of the lobby's largest value.
const topBars = [...root.querySelectorAll('.match-summary-card .match-summary-bar > span')].map((s) => s.style.width);
check('R-Z: the top-player cards show no z-score', !text(root).includes('z-score'));
check('R-Z: each favourable stat on a top-player card has a bar, each a share of the lobby (0 to 100%)',
  topBars.every((w) => /^\d+(\.\d+)?%$/.test(w) && parseFloat(w) >= 0 && parseFloat(w) <= 100), JSON.stringify(topBars));
// Alpha's kpr and kast are the lobby's largest (full bars); Charlie's kast 0.70 of the lobby's 0.75 (93.3%); Charlie's kpr z is not favourable, so no bar.
check('R-Z: the bars are the stored value over the lobby largest: Alpha 100% and 100%, Charlie 93.3%',
  JSON.stringify(topBars.map((w) => Math.round(parseFloat(w) * 10) / 10)) === JSON.stringify([100, 100, 93.3]), JSON.stringify(topBars));
// R-RS: the rosters sit below the top-player cards (the same two team sections).
const ovHeads = [...root.querySelectorAll('h2')].map((h) => text(h));
check('R-RS: the overview stacks the rosters panel below the top-player cards (CT and T rosters named)',
  ovHeads.includes('Alpha Squad roster') && ovHeads.includes('team_Charlie roster') && !!root.querySelector('.roster-grid'), ovHeads.join('|'));
check('R-RS: the overview has the rosters after the top-player cards, not inside a card',
  !root.querySelector('.match-summary-card .roster-grid'));

// --- AV. the player's picture on a top-player card: a circle when the manifest has the player, nothing when not ---
console.log('AV. profile pictures on the top-player cards (match 7)');
const AV = await import(pathToFileURL(bundle(resolve('src/lib/avatars.svelte.js'))).href);
const realFetchAv = globalThis.fetch;
const manifestFetch = (manifest) => async (url) =>
  String(url).endsWith('/api/avatars/manifest.json') ? { ok: true, json: async () => manifest } : { ok: false };
globalThis.fetch = manifestFetch({ [ALPHA]: `/api/avatars/${ALPHA}.jpg` });
await AV.refreshAvatars();
root = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: MATCH, props: BACK });
const avImgs = [...root.querySelectorAll('img.player-avatar')];
check('AV: one top-player card has a stored picture, and it is an img with the circle class',
  avImgs.length === 1, String(avImgs.length));
check('AV: the picture is the manifest URL of that player, and sits in the card head beside the name',
  avImgs.length === 1 && avImgs[0].getAttribute('src') === `/api/avatars/${ALPHA}.jpg` &&
  !!avImgs[0].closest('.match-summary-card-head') && text(avImgs[0].closest('.match-summary-card')).includes('Alpha'),
  avImgs.map((i) => i.getAttribute('src')).join('|'));
check('AV: the other top-player cards render no picture (fail-soft, no broken image)',
  [...root.querySelectorAll('.match-summary-card')].filter((c) => !c.querySelector('img')).length >= 1);
globalThis.fetch = manifestFetch({});
await AV.refreshAvatars();
root = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: MATCH, props: BACK });
check('AV: with no manifest entry the card renders no img and the cards still show',
  root.querySelectorAll('img.player-avatar').length === 0 && root.querySelectorAll('.match-summary-card').length > 0);
globalThis.fetch = realFetchAv;

// --- O. the M11 aim table: one row per player, the stored values, the marks, the one notice ----------
console.log('O. the aim table (match 7)');
// The Encounters sub-tab (the default): the player aim table only; the Weapons table is the other sub-tab (CR-090).
root = await mountPanel({ source: AIM_SOURCE, context: MATCH, props: BACK });
const aimMain = root.querySelector('table.aim-table');
let aimSub = root.querySelector('table.aim-weapon-table');
const AIM_TEAM_HEADS = ['Alpha Squad', 'team_Charlie'];
// The short headings (CR-091): TTD, TTK, TTFS, the crosshair in degrees; the full name is the accessible name.
const AIM_COLS = ['Engagements', 'TTD (ms)', 'TTK (ms)', 'TTFS (ms)', 'Crosshair median', 'ACC. %', 'Counter-strafe %', 'Spray accuracy %', 'SP. ACC. %', 'Spotted head accuracy %'];
check('Encounters is the default sub-tab: the player table, and no per-weapon table', aimMain !== null && aimSub === null, String(aimSub === null));
check('the aim headings carry the full name as their accessible name',
  JSON.stringify([...aimMain.querySelectorAll('thead th')].slice(1).map((th) => th.getAttribute('aria-label'))) === JSON.stringify(['Engagements', 'Time to damage (ms)', 'Time to kill (ms)', 'Time to first shot (ms)', 'Crosshair placement (median °)', 'Accuracy %', 'Counter-strafe %', 'Spray accuracy %', 'Spotted accuracy %', 'Spotted head accuracy %']),
  JSON.stringify([...aimMain.querySelectorAll('thead th')].map((th) => th.getAttribute('aria-label'))));
check('the aim columns are in the table, in order after Name',
  JSON.stringify(headers(aimMain)) === JSON.stringify(['Name', ...AIM_COLS]), JSON.stringify(headers(aimMain)));
const aimRows = tableRows(aimMain);
check('one row per human player: CT, then T, then the player with no side (the bot left out), each with the stored values and dashes where absent',
  JSON.stringify(aimRows) === JSON.stringify([
    ['Alice', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
    ['Alpha', '6', '350', '900', '400', '4.5°', '40%', '60%', '50%', '45%', '50%'],
    ['Bravo', '4', '420', '980', '380', '6.0°', '30%', '50%', '25%', '30%', '25%'],
    ['Charlie', '5', '300', '850', '410', '3.2°', '35%', '45%', '50%', '30%', '40%'],
    ['Delta', '3', 'no-data dot', '960', '500', '8.0°', '10%', '20%', '10%', '20%', '0%'],
    ['Echo', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
  ]), JSON.stringify(aimRows));
const aimBest = (col) => {
  const i = headers(aimMain).indexOf(col);
  return [...aimMain.querySelectorAll('tbody tr')].filter((tr) => tr.children[i] && tr.children[i].classList.contains('best')).map((tr) => text(tr.children[0])).join('|');
};
check('time to damage is lower-is-better: the lowest is marked (Charlie, 300)', aimBest('TTD (ms)') === 'Charlie', aimBest('TTD (ms)'));
check('time to kill is lower-is-better: the lowest is marked (Charlie, 850)', aimBest('TTK (ms)') === 'Charlie', aimBest('TTK (ms)'));
check('time to first shot is lower-is-better: the lowest is marked (Bravo, 380)', aimBest('TTFS (ms)') === 'Bravo', aimBest('TTFS (ms)'));
check('crosshair placement is lower-is-better: the lowest is marked (Charlie, 3.2)', aimBest('Crosshair median') === 'Charlie', aimBest('Crosshair median'));
check('accuracy is higher-is-better: the highest is marked (Alpha, 40%)', aimBest('ACC. %') === 'Alpha', aimBest('ACC. %'));
check('spray accuracy is higher-is-better: the highest is marked, and the tie marks both (Alpha, Charlie)', aimBest('Spray accuracy %') === 'Alpha|Charlie', aimBest('Spray accuracy %'));
check('spotted accuracy and spotted head accuracy: the highest is marked (Alpha)', aimBest('SP. ACC. %') === 'Alpha' && aimBest('Spotted head accuracy %') === 'Alpha', aimBest('SP. ACC. %') + ' ' + aimBest('Spotted head accuracy %'));
check('engagements has no favourable direction: no mark', aimBest('Engagements') === '', aimBest('Engagements'));
check('the aim table carries ten best marks in all (two on the spray tie)', aimMain.querySelectorAll('tbody td.best').length === 10, String(aimMain.querySelectorAll('tbody td.best').length));
check('the header tooltip is the full name, then the stored value formula', [...aimMain.querySelectorAll('thead th')][2].title === 'Time to damage (ms): Formula of match_aim_ttd_ms', [...aimMain.querySelectorAll('thead th')][2].title);
check('the Encounters view shows no approximation notice (owner decision: removed from Match Aim)', aimMain.querySelectorAll('.muted').length === 0 && !text(root).includes("Engagements are approximated from the game's team-shared visibility flag."), String(aimMain.querySelectorAll('.muted').length));
// The Weapons sub-tab (CR-090): the same panel mounted with sub 'weapons' shows the per-weapon table only.
root = await mountPanel({ source: WEAPON_SOURCE, context: MATCH, props: { ...BACK } });
check('Weapons sub-tab: the per-weapon table, and no player table', root.querySelector('table.aim-table') === null && root.querySelector('table.aim-weapon-table') !== null);
aimSub = root.querySelector('table.aim-weapon-table');
// The per-weapon sub-table (R-WEAP): grouped by team, then player. Each player line is the canonical
// expandable row (rowexpand.js — ONE open at a time) whose value cells are the player's existing
// match-scope time metrics (Time to damage, Time to kill); its expansion lists that player's weapons
// with the stored per-weapon values. The lowest value within each weapon is marked.
const subPlayerRows = () => [...aimSub.querySelectorAll('tbody tr.player-row')].map((tr) => [...tr.children].map((td) => text(td)));
const subWeaponRows = () => [...aimSub.querySelectorAll('tbody tr.weapon-row')];
// One player open at a time: each expansion is captured (live row elements keep their
// cells after the collapse removes them from the DOM) before the next player opens.
const subSnap = [];
const subOpen = async (name) => {
  const tr = [...aimSub.querySelectorAll('tbody tr.player-row')].find((r) => text(r.children[0]) === name);
  tr?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await settle(4);
  subSnap.push({ name, rows: subWeaponRows() });
};
const subBest = (col) => {
  const i = headers(aimSub).indexOf(col);
  return subSnap
    .flatMap(({ name, rows }) => rows.filter((tr) => tr.children[i] && tr.children[i].classList.contains('best')).map((tr) => `${name}/${text(tr.children[0])}`))
    .join('|');
};
check('the per-weapon sub-table is under the player table, with the two weapon columns after Name',
  aimSub !== null && JSON.stringify(headers(aimSub)) === JSON.stringify(['Name', 'Damage', 'Damage per round', 'Kills', 'Headshots', 'HS %', 'Shots', 'Hits', 'Accuracy %', 'Head accuracy %', 'TTD (ms)', 'TTK (ms)']), JSON.stringify(headers(aimSub)));
check('grouped by team, then player: one team header per side, and no weapon header rows',
  JSON.stringify([...aimSub.querySelectorAll('tr.team-head th')].map((th) => text(th))) === JSON.stringify(AIM_TEAM_HEADS) && aimSub.querySelectorAll('tr.weapon-head').length === 0,
  JSON.stringify([...aimSub.querySelectorAll('tr.team-head th')].map((th) => text(th))));
check('collapsed: one summary row per weapon player with the player totals and time values (dashes where absent), and no weapon rows',
  JSON.stringify(subPlayerRows()) === JSON.stringify(SUMMARY) && subWeaponRows().length === 0, JSON.stringify(subPlayerRows()));
check('the summary row marks the player-level best: the ADR and head accuracy (Alpha), the time totals (Charlie, time to damage and time to kill), the existing aggregate',
  subBest('TTD (ms)') === '' && [...aimSub.querySelectorAll('tbody tr.player-row td.best')].map((td) => text(td.parentElement.children[0])).join('|') === 'Alpha|Alpha|Charlie|Charlie',
  [...aimSub.querySelectorAll('tbody tr.player-row td.best')].map((td) => text(td.parentElement.children[0])).join('|'));
await subOpen('Alpha');
await subOpen('Bravo');
await subOpen('Charlie');
await subOpen('Delta');
check('expanded: one row per (player, weapon) under each player, with the stored values and dashes',
  JSON.stringify(subSnap.flatMap((s) => s.rows).map((tr) => [...tr.children].map((td) => text(td)))) === JSON.stringify([
    ['AK-47', '600', '40.0', '5', '2', '40%', '40', '18', '45%', '20%', '300', '900'],
    ['AWP', '200', '13.5', '2', '2', '100%', '6', '3', '50%', '50%', '500', 'no-data dot'],
    ['AK-47', '300', '20.0', '2', '1', '50%', '30', '9', '30%', '50%', '420', '980'],
    ['Knife', '40', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot', '4', '1', 'no-data dot', 'no-data dot', 'no-data dot', 'no-data dot'],
    ['AK-47', '420', '28.0', '4', '3', '75%', '40', '12', '30%', '60%', '250', 'no-data dot'],
    ['AWP', '90', '18.0', '1', '0', 'no-data dot', '5', '1', '20%', 'no-data dot', 'no-data dot', '700'],
  ]), JSON.stringify(subSnap.flatMap((s) => s.rows).map((tr) => [...tr.children].map((td) => text(td)))));
check('the summary rows keep their values once expanded', JSON.stringify(subPlayerRows()) === JSON.stringify(SUMMARY), JSON.stringify(subPlayerRows()));
// The World pseudo-weapon is in the fixture (a stored dim for Alpha): no
// expansion ever renders it as a weapon row (isWorldWeapon).
check('a World row in the fixture never renders as a weapon row',
  subSnap.flatMap((s) => s.rows).every((tr) => text(tr.children[0]) !== 'World'),
  JSON.stringify(subSnap.flatMap((s) => s.rows).map((tr) => text(tr.children[0]))));
check('time to damage by weapon is lower-is-better within each weapon: Alpha (AWP), Charlie (AK-47)', subBest('TTD (ms)') === 'Alpha/AWP|Charlie/AK-47', subBest('TTD (ms)'));
check('time to kill by weapon is lower-is-better within each weapon: Alpha (AK-47), Delta (AWP)', subBest('TTK (ms)') === 'Alpha/AK-47|Delta/AWP', subBest('TTK (ms)'));
check('the per-weapon header tooltip is the full name, then its formula', [...aimSub.querySelectorAll('thead th')][10].title === 'Time to damage (ms): Formula of match_aim_ttd_ms_by_weapon', [...aimSub.querySelectorAll('thead th')][10].title);
check('CR3-082: the Weapons sub-tab shows no approximation notice (no muted note at all)', root.querySelectorAll('.muted').length === 0 && !text(root).includes("Engagements are approximated from the game's team-shared visibility flag."), String(root.querySelectorAll('.muted').length));

// Q. Phase 5 (DESIGN 8.2, 11): the three wide Match tables opt in to the frozen first column, and every header
//    cell in them carries a scope; the shared stylesheet holds the freeze rules and the reduced-motion rule.
const FREEZE_SOURCES = [
  ['trades', TRADES_SOURCE],
  ['duels', DUEL_MATRIX_SOURCE],
  ['weapons', WEAPON_SOURCE, { ...BACK }],
];
for (const [name, source, props = BACK] of FREEZE_SOURCES) {
  root = await mountPanel({ source, context: MATCH, props });
  const frozen = [...root.querySelectorAll('table.freeze-first')];
  check(`Q ${name}: a table carries the freeze-first class`, frozen.length > 0, String(frozen.length));
  const heads = frozen.flatMap((t) => [...t.querySelectorAll('th')]);
  check(`Q ${name}: every header cell in those tables has a scope`,
    heads.length > 0 && heads.every((th) => th.hasAttribute('scope')),
    String(heads.filter((th) => !th.hasAttribute('scope')).length));
}
const styleCss = readFileSync(resolve('public/style.css'), 'utf8');
check('Q: the shared stylesheet freezes the first body cell and the header corner of .freeze-first tables',
  styleCss.includes('.data-table.freeze-first > tbody > tr > :first-child:not([colspan])') &&
  styleCss.includes('.data-table.freeze-first > thead > tr:first-child > th:first-child'));
check('DESIGN 11: the spinners and the indeterminate bar slow under prefers-reduced-motion',
  /@media \(prefers-reduced-motion: reduce\) \{\s*\.chip-bar-fill\.indeterminate \{\s*animation-duration:/.test(styleCss) &&
  /@media \(prefers-reduced-motion: reduce\) \{\s*\.chip-spin,/.test(styleCss));
check('DESIGN 11: focusable rows, interactive chips and chart points have a --focus :focus-visible ring',
  /tr\.clickable:focus-visible > td \{[^}]*var\(--focus\)/.test(styleCss) &&
  /button\.chip:focus-visible \{[^}]*var\(--focus\)/.test(styleCss) &&
  /\.econ-hit:focus-visible \{[^}]*var\(--focus\)/.test(styleCss));
// The pending dot's shared rule (source check only: this harness does not load style.css into jsdom, and jsdom
// does not cascade width or background, so the rendered size is not asserted here).
check('pending dot: the shared stylesheet defines a 6 px round dot in neutral grey for every view',
  /(^|\n)\.pending-dot \{[^}]*width: 6px;[^}]*height: 6px;[^}]*border-radius: 50%;[^}]*background: var\(--muted\)/.test(styleCss));

// --- R. the round-events grid (transposed, R-GRID): one row per round, one column per player, the dash for a missing round ---
console.log('R. the round-events grid (match 7)');
const ROUND_GRID_SOURCE = readFileSync(resolve('src/lib/builtins/match/RoundGrid.svelte'), 'utf8');
root = await mountPanel({ source: ROUND_GRID_SOURCE, context: MATCH, props: BACK });
const roundGridHeadRow = [...root.querySelectorAll('thead tr:last-child th')].map((th) => text(th));
const roundGridTeamHeads = [...root.querySelectorAll('thead tr.team-head th[colspan]')];
check('R: the grid draws no heading of its own — the Rounds tab’s “Events” sub-tab is the heading',
  root.querySelector('h2') === null && !!root.querySelector('table.round-grid-table'),
  text(root.querySelector('h2')) || 'no h2');
check('R: one column per player, in team order CT, T, no side (the bot left out), after the round column',
  JSON.stringify(roundGridHeadRow) === JSON.stringify(['Alice', 'Alpha', 'Bravo', 'Charlie', 'Delta', 'Echo']), JSON.stringify(roundGridHeadRow));
check('R: the round column is the first header cell, labelled Round', text(root.querySelector('thead tr.team-head th')) === 'Round', text(root.querySelector('thead tr.team-head th')));
check('R: one row per round, in round order', JSON.stringify([...root.querySelectorAll('tr.round-grid-row > th')].map((th) => text(th))) === JSON.stringify(['1', '2', '3']));
const roundGridRows = [...root.querySelectorAll('tr.round-grid-row')];
check('R: every round row has the round cell, then one cell per player', roundGridRows.every((tr) => tr.children.length === 7), String(roundGridRows.map((tr) => tr.children.length)));
check('R: the team groups are three column headers (CT, T, no side), spanning the six players',
  roundGridTeamHeads.length === 3 && roundGridTeamHeads.reduce((n, th) => n + Number(th.getAttribute('colspan')), 0) === 6,
  String(roundGridTeamHeads.map((th) => th.getAttribute('colspan'))));
// a cell: the round's row, the player's column (the round cell is column 0, so the player index plus one)
const roundGridCell = (player, round) => roundGridRows.find((tr) => text(tr.children[0]) === String(round)).children[roundGridHeadRow.indexOf(player) + 1];
check('R: a stored damage shows as its value, with the kills, deaths and assists of that round',
  text(roundGridCell('Alpha', 1).querySelector('.round-dmg')) === '80' && text(roundGridCell('Alpha', 1).querySelector('.round-marks')) === 'K 2 D 1 A 0',
  text(roundGridCell('Alpha', 1).querySelector('.round-marks')));
check('R: a missing round for a player shows the no-data dot, not a zero (Delta, round 2)',
  !!roundGridCell('Delta', 2).querySelector('.round-dmg .pending-dot-nodata') && text(roundGridCell('Delta', 2).querySelector('.round-dmg')) === 'no-data dot',
  text(roundGridCell('Delta', 2).querySelector('.round-dmg')));
check('R: a round with no stored count shows the no-data dot in each of its marks',
  roundGridCell('Alpha', 2).querySelectorAll('.round-marks .pending-dot-nodata').length === 3, text(roundGridCell('Alpha', 2).querySelector('.round-marks')));
check('R: a stored zero shows as 0, not a dash (Delta, round 1 damage)', text(roundGridCell('Delta', 1).querySelector('.round-dmg')) === '0', text(roundGridCell('Delta', 1).querySelector('.round-dmg')));
check('R: a cell is tinted in its player\'s team colour', roundGridCell('Alpha', 1).classList.contains('tint-a') && !roundGridCell('Alpha', 1).classList.contains('tint-b'), roundGridCell('Alpha', 1).className);
// a cell click opens the Match rounds table EXPANDED at that round — the same
// ?round=N route the economy curve's round buttons take (openRoundsTab), never
// the replay (owner, 2026-12-07)
navCalls.length = 0;
roundGridCell('Alpha', 2).click();
check('R: a cell click opens the Match rounds table expanded at round 2',
  navCalls.length === 1 && navCalls[0] === '/match/7/rounds/rounds?round=2',
  navCalls.join(' | '));

// --- MH. the match header draws as its reads arrive: the view is not held -------------
console.log('MH. match header (the Match view): the identity draws the header, the summary and voice fill in, nothing holds the view');
{
  // The Match view's reads go through the Wails stub: each held read is a promise this section resolves.
  const bindings = await import(pathToFileURL(resolve('test/stubs/bindings.mjs')).href);
  const gate = (value) => {
    let go;
    const promise = new Promise((r) => (go = () => r(value)));
    return { promise, go };
  };
  const matchGate = gate({ id: 7, map: 'de_mirage', playbackTimeS: 2400, patchVersion: '1.37', status: 'ready', scoreCT: 16, scoreT: 9, warningsCount: 0, encryptedMessages: 3 });
  const summaryGate = gate({ ctName: 'Alpha Gaming', tName: 'Bravo Esports' });
  // An encrypted match without its key is chat-locked (library.go: no key and encrypted messages), so the read carries it.
  const voiceGate = gate({ keyFound: false, chatLocked: true });
  // The Overview's rosters panel resolves its component through ListBuiltinOverrides, a drainer read. Its compile
  // placeholder (load-busy) is the in-flight load the view holds while the identity loads; the read is held here
  // so the placeholder stays up for the checks, and released before the header's last reads settle.
  const overridesGate = gate([]);
  const listOverrides = bindings.ComponentService.ListBuiltinOverrides;
  bindings.ComponentService.ListBuiltinOverrides = () => overridesGate.promise;
  bindings.MatchService.GetMatch = () => matchGate.promise;
  bindings.MatchService.GetMatchSummary = () => summaryGate.promise;
  bindings.VoiceService.GetVoicePresence = () => voiceGate.promise;
  const MatchView = (await import(pathToFileURL(bundle(resolve('src/lib/views/Match.svelte'))).href)).default;
  const host = document.createElement('div');
  document.body.appendChild(host);
  const view = mount(MatchView, { target: host, props: { id: 7, nav: () => {} } });
  await settle(4);
  check('MH1 the identity is in flight: the tabs are drawn and the compile placeholder (load-busy) holds the view', !!host.querySelector('.tabs') && !!host.querySelector('.load-busy'), String(host.querySelector('.load-busy')?.className));
  check('MH1 no header yet: the identity has not settled', !host.querySelector('.match-header'));
  matchGate.go();
  await settle(4);
  const score = () => text(host.querySelector('.match-header .score'));
  check('MH2 the header draws as soon as the identity settles, with its score', score() === '16–9', score());
  check('MH2 the team names are pending placeholders while the summary is in flight', host.querySelectorAll('.match-header .match-pending-name').length === 2);
  check('MH2 the voice slot is pending while the voice read is in flight', !!host.querySelector('.match-header .voice-slot.pending'));
  check('MH2 the tabs are drawn; the compile placeholder (load-busy) holds the view while the summary and voice are in flight', !!host.querySelector('.load-busy') && !!host.querySelector('.tabs'));
  overridesGate.go();
  summaryGate.go();
  await settle(4);
  const names = text(host.querySelector('.match-header h1'));
  check('MH3 the team names fill in when the summary settles, and the placeholders go', host.querySelectorAll('.match-pending-name').length === 0 && names.includes('Alpha Gaming') && names.includes('Bravo Esports'), names);
  check('MH3 the voice slot is still pending until its read settles', !!host.querySelector('.voice-slot.pending'));
  voiceGate.go();
  await settle(4);
  check('MH4 the voice slot settles, and the lock badge shows for an encrypted match without its key', !host.querySelector('.voice-slot.pending') && !!host.querySelector('.match-header .voice-badge'));
  // The header's map logo: its wrapper is in the header, and a logo that shows is labelled with the map's name (no bare, broken image).
  const logoImg = host.querySelector('.match-header .match-logo img');
  check('MH4 the header has the map logo wrapper, and any logo it shows carries the map name as alt text', !!host.querySelector('.match-header .match-logo') && (!logoImg || logoImg.alt.length > 0), logoImg ? logoImg.alt : 'no logo');
  // Scoped to the visible content. The pre-mounted tabs load hidden (.warm-hidden, height 0, never painted), and their
  // own frames may still be busy here; holding the visible first paint is what this check owns.
  const visibleBusy = [...host.querySelectorAll('.load-busy')].filter((el) => !el.closest('.warm-hidden'));
  check('MH4 nothing visible on the view is held (no load-busy outside the hidden pre-mounted tabs)', visibleBusy.length === 0, visibleBusy.map((el) => el.className).join(' | '));
  unmount(view);
  host.remove();
  bindings.ComponentService.ListBuiltinOverrides = listOverrides;
}

// --- NC. the combat panels draw at once: each read held, each piece fills in as it settles -------
console.log('NC. combat panels first paint (match 7)');
// A mount whose reads (the component query and the stored values) are held on deferreds: the check releases them.
const heldMount = async (source, props) => {
  const held = [];
  const hold = (fn) => (...args) => new Promise((resolve, reject) => held.push(() => Promise.resolve(fn(...args)).then(resolve, reject)));
  const heldR = {
    ...reads,
    componentQuery: hold(reads.componentQuery),
    getMetricValuesForMatch: hold(reads.getMetricValuesForMatch),
    getMetricValuesForRound: hold(reads.getMetricValuesForRound),
  };
  unmountAll();
  navCalls.length = 0;
  target = document.createElement('div');
  document.body.appendChild(target);
  instances = [mountFrame(source, MATCH, props, heldR)];
  await sleep(); // the panel compiles before it mounts; the held reads wait
  flushSync();
  return { held, frame: target };
};
const releaseAll = async (held) => {
  for (let i = 0; i < 30 && held.length; i++) {
    for (const run of held.splice(0)) run();
    await settle(4);
  }
};
const pendingCount = (el) => el.querySelectorAll(PENDING_DOT).length;

// The Trades table settled (the reference the held mount must end on).
root = await mountPanel({ source: TRADES_SOURCE, context: MATCH, props: BACK });
const settledTrades = JSON.stringify(tableRows(root));
{
  const { held, frame } = await heldMount(TRADES_SOURCE, BACK);
  check('trades first paint: the header and the seven trade columns draw before any read has settled',
    headers(frame).length === 1 + TRADE_COLS.length, String(headers(frame).length));
  check('trades first paint: no load-busy class while its reads are in flight', document.querySelectorAll('.load-busy').length === 0);
  check('trades first paint: a pending marker stands in the table until the roster arrives', pendingCount(frame) > 0, String(pendingCount(frame)));
  await releaseAll(held);
  check('trades: each read that settles replaces its marker (none left)', pendingCount(frame) === 0, String(pendingCount(frame)));
  check('trades: the held reads end on the same rows as a settled mount', JSON.stringify(tableRows(frame)) === settledTrades);
}

// The kill matrix (Duels) settled, the reference.
root = await mountPanel({ source: DUEL_MATRIX_SOURCE, context: MATCH, props: { ...BACK } });
const settledDuels = JSON.stringify(tableRows(root));
{
  const { held, frame } = await heldMount(DUEL_MATRIX_SOURCE, { ...BACK });
  check('duels first paint: the kill matrix draws before any read has settled', frame.querySelectorAll('table.duel-matrix').length === 1);
  check('duels first paint: no load-busy class while its reads are in flight', document.querySelectorAll('.load-busy').length === 0);
  check('duels first paint: pending markers stand in the matrix cells', pendingCount(frame) > 0, String(pendingCount(frame)));
  await releaseAll(held);
  check('duels: each read that settles replaces its marker (none left)', pendingCount(frame) === 0, String(pendingCount(frame)));
  check('duels: the held reads end on the same matrix as a settled mount', JSON.stringify(tableRows(frame)) === settledDuels);
}
// --- P1. the rosters draw at once: pending markers, then each read fills in as it arrives ---------------
console.log('P1. match rosters: the frame draws at once, each read fills in as it settles (no load-busy)');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const STAT_METRICS = ['match_kills', 'match_deaths', 'match_assists', 'match_adr'];
  const rosterGate = gateOf();
  const teamsGate = gateOf();
  const metricGates = Object.fromEntries(STAT_METRICS.map((n) => [n, gateOf()]));
  const heldReads = {
    ...reads,
    componentQuery: async (sql) => {
      if (/FROM player_stats/.test(sql)) await rosterGate.p;
      else if (/FROM teams/.test(sql)) await teamsGate.p;
      return answer(sql);
    },
    getMetricValuesForMatch: async (matchId, ids) => {
      const held = STAT_METRICS.find((n) => ids.includes(idOf(n)));
      if (held) await metricGates[held].p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
  };
  const pending = (el) => el.querySelectorAll('tbody ' + PENDING_DOT).length;
  const pr = await mountPanel({ source: panels.ROSTERS_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  check('P1 the frame draws at once: both team headings carry the pending marker, and no rows are drawn yet',
    pr.querySelectorAll('h2 .pending-dot').length === 2 && pr.querySelectorAll('tbody tr').length === 0, pr.innerHTML.slice(0, 300));
  check('P1 nothing is held: no load-busy class while the reads are in flight', pr.querySelectorAll('.load-busy').length === 0,
    [...pr.querySelectorAll('.load-busy')].map((el) => el.className).join(' | '));

  rosterGate.open();
  teamsGate.open();
  await settle();
  check('P1 the roster and team names fill in: the headings and the player rows draw, the stat cells still pending',
    pr.querySelectorAll('h2 .pending-dot').length === 0 && text(pr.querySelector('h2')) === 'Alpha Squad roster' &&
    pr.querySelectorAll('tbody tr').length === 6 && pending(pr) === 24,
    `${pending(pr)} pending in tbody`);
  check('P1 still no load-busy once the roster is in', pr.querySelectorAll('.load-busy').length === 0);

  metricGates.match_kills.open();
  await settle();
  const kColumn = () => [...pr.querySelectorAll('tbody tr')].map((tr) => text(tr.children[1]));
  check('P1 a stat fills in when its read settles: the kills column is drawn, the other stats still pending',
    JSON.stringify(kColumn()) === JSON.stringify(['20', '12', '4', '20', '5', '3']) && pending(pr) === 18,
    JSON.stringify(kColumn()) + ' pending=' + pending(pr));

  for (const n of STAT_METRICS.slice(1)) metricGates[n].open();
  await settle();
  check('P1 every read settled: no pending marker is left, and the tables are the batch result (as above)',
    pending(pr) === 0 && pr.querySelectorAll(PENDING_DOT).length === 0 && JSON.stringify(tableRows(pr.querySelectorAll('table')[0])) === JSON.stringify([['Alpha', '20', '10', '3', '90.5'], ['Bravo', '12', '14', '1', '64.2'], ['Alice', '4', '11', '2', '18.3']]) &&
    JSON.stringify(tableRows(pr.querySelectorAll('table')[2])) === JSON.stringify([['Echo', '3', '4', '0', '10.0']]),
    JSON.stringify(tableRows(pr.querySelectorAll('table')[0])));
}

// --- P2. the overview: the cards hold their places, the ranking fills in, then each stat value fills in -------
console.log('P2. match overview: the cards draw at once (pending), the ranking and each stat fill in as they arrive');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const rosterGate = gateOf();
  const teamsGate = gateOf();
  const kprGate = gateOf();
  const heldReads = {
    ...reads,
    componentQuery: async (sql) => {
      if (/FROM player_stats/.test(sql)) await rosterGate.p;
      else if (/FROM teams/.test(sql)) await teamsGate.p;
      return answer(sql);
    },
    getMetricValuesForMatch: async (matchId, ids) => {
      if (ids.includes(idOf('match_kpr'))) await kprGate.p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
  };
  const po = await mountPanel({ source: panels.OVERVIEW_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  const placeholders = () => po.querySelectorAll('.match-summary-card.match-summary-card-pending .pending-dot').length;
  check('P2 the cards draw at once: five places, each with its pending marker, before any read has settled',
    po.querySelectorAll('.match-summary-card').length === 5 && placeholders() === 5, String(po.querySelectorAll('.match-summary-card').length));
  check('P2 nothing is held: no load-busy while the reads are in flight', po.querySelectorAll('.load-busy').length === 0,
    [...po.querySelectorAll('.load-busy')].map((el) => el.className).join(' | '));
  rosterGate.open();
  teamsGate.open();
  await settle();
  const pcards = [...po.querySelectorAll('.match-summary-card')];
  check('P2 the ranking fills in when the roster and the z-scores are in: the same three cards, the team names filled',
    pcards.map(cardName).join('|') === 'Alpha|Charlie|Bravo' && placeholders() === 0 && po.querySelectorAll('.match-summary-team .pending-dot').length === 0,
    pcards.map(cardName).join('|'));
  check('P2 the stat value of a card is pending until its read arrives (Alpha, kills per round, held)',
    !!pcards[0].querySelector('.match-summary-favs li .pending-dot'), JSON.stringify(favsOf(pcards[0])));
  kprGate.open();
  await settle();
  check('P2 the stat value fills in when its read settles (Alpha: 0.90), and the pending marker is gone',
    favsOf([...po.querySelectorAll('.match-summary-card')][0])[0].endsWith('0.90') && po.querySelectorAll('.match-summary-favs .pending-dot').length === 0,
    JSON.stringify(favsOf([...po.querySelectorAll('.match-summary-card')][0])));
}

// --- P3. the utility summary: the metric rows draw at once, each cell fills in as its read arrives ------------
console.log('P3. utility summary: the rows and labels draw at once, the cells and columns fill in as they arrive');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const rosterGate = gateOf();
  const flashGate = gateOf();
  const heldReads = {
    ...reads,
    componentQuery: async (sql) => {
      if (/FROM player_stats/.test(sql)) await rosterGate.p;
      return answer(sql);
    },
    getMetricValuesForMatch: async (matchId, ids) => {
      if (ids.includes(idOf('match_flashes_thrown'))) await flashGate.p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
  };
  const pu = await mountPanel({ source: UTIL_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  check('P3 the metric rows and their labels draw at once, with no player column yet',
    pu.querySelectorAll('tbody th.metric-label').length === 23 && pu.querySelectorAll('thead tr:last-child th').length === 0,
    String(pu.querySelectorAll('tbody th.metric-label').length));
  check('P3 nothing is held: no load-busy while the reads are in flight', pu.querySelectorAll('.load-busy').length === 0);
  rosterGate.open();
  await settle();
  check('P3 the player columns fill in when the roster settles (CT, T, no side), with pending cells for the held row',
    pu.querySelectorAll('thead tr:last-child th').length === 6 && pu.querySelectorAll('tbody .pending-dot').length > 0,
    String(pu.querySelectorAll('thead tr:last-child th').length));
  flashGate.open();
  await settle();
  const flashCells = [...pu.querySelectorAll('tbody tr')].find((tr) => text(tr.children[0]) === 'Flashes thrown');
  check('P3 the held row fills in when its read settles: no pending cell is left in the table',
    pu.querySelectorAll('tbody ' + PENDING_DOT).length === 0 && !!flashCells && text(flashCells.children[1]) !== '',
    pu.querySelectorAll('tbody .pending-dot').length + ' pending');
}

// --- P4. the scoreboard: the headers draw at once, the team blocks and each stored value fill in as they arrive ----
console.log('P4. scoreboard: the headers draw at once; the blocks and each value fill in as they arrive');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const rosterGate = gateOf();
  const killsGate = gateOf();
  const heldReads = {
    ...reads,
    componentQuery: async (sql) => {
      if (/FROM player_stats/.test(sql)) await rosterGate.p;
      return answer(sql);
    },
    getMetricValuesForMatch: async (matchId, ids) => {
      if (ids.includes(idOf('match_kills'))) await killsGate.p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
  };
  const ps = await mountPanel({ source: panels.SCOREBOARD_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  check('P4 the headers draw at once (name and 21 columns), with no team block yet',
    ps.querySelectorAll('thead th').length === 22 && ps.querySelectorAll('tbody.team-block').length === 0, String(ps.querySelectorAll('thead th').length));
  check('P4 nothing is held: no load-busy while the reads are in flight', ps.querySelectorAll('.load-busy').length === 0);
  rosterGate.open();
  await settle();
  check('P4 the team blocks draw when the roster settles (CT, T, no side), with pending cells for the held column',
    ps.querySelectorAll('tbody.team-block').length === 3 && ps.querySelectorAll('tbody.team-block .pending-dot').length > 0,
    `blocks=${ps.querySelectorAll('tbody.team-block').length}`);
  killsGate.open();
  await settle();
  const killCells = [...ps.querySelectorAll('tbody.team-block tr:not(.team-head)')].map((tr) => text(tr.children[1]));
  check('P4 the kills column fills in when its read settles: Alpha 20, Bravo 12, Alice 4, Charlie 20, Delta 5, Echo 3',
    JSON.stringify(killCells) === JSON.stringify(['20', '12', '4', '20', '5', '3']), JSON.stringify(killCells));
}

// --- P5. the aim table: the rows draw with pending cells, each stat fills in as its read arrives --------------
console.log('P5. aim table: the frame draws at once; the rows and each stat fill in as they arrive (no load-busy)');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const rosterGate = gateOf();
  const ttdGate = gateOf();
  const heldReads = {
    ...reads,
    componentQuery: async (sql) => {
      if (/FROM player_stats/.test(sql)) await rosterGate.p;
      return answer(sql);
    },
    getMetricValuesForMatch: async (matchId, ids) => {
      if (ids.includes(idOf('match_aim_ttd_ms'))) await ttdGate.p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
  };
  const pa = await mountPanel({ source: AIM_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  check('P5 the aim table draws at once: its headings, with no rows while the roster is in flight',
    pa.querySelectorAll('table.aim-table thead th').length === 11 && pa.querySelectorAll('table.aim-table tbody tr').length === 0);
  check('P5 nothing is held: no load-busy while the reads are in flight', pa.querySelectorAll('.load-busy').length === 0);
  rosterGate.open();
  await settle();
  const aimRow = (name) => [...pa.querySelectorAll('table.aim-table tbody tr:not(.team-head)')].find((tr) => text(tr.children[0]) === name);
  check('P5 the player rows draw when the roster settles, with pending cells for the held column',
    pa.querySelectorAll('table.aim-table tbody tr:not(.team-head)').length === 6 && !!aimRow('Alpha') && !!aimRow('Alpha').querySelector('td:nth-child(3) .pending-dot'),
    String(pa.querySelectorAll('table.aim-table tbody tr').length));
  ttdGate.open();
  await settle();
  check('P5 the held column fills in when its read settles: Alpha 350 ms, Charlie 300 ms, and a dash where stored no value',
    text(aimRow('Alpha').children[2]) === '350' && text(aimRow('Charlie').children[2]) === '300' && text(aimRow('Alice').children[2]) === 'no-data dot' &&
    pa.querySelectorAll('table.aim-table tbody ' + PENDING_DOT).length === 0,
    `${text(aimRow('Alpha').children[2])} ${text(aimRow('Charlie').children[2])} ${text(aimRow('Alice').children[2])}`);
}

const roundGridCell2 = (root, player, round) => { const head = [...root.querySelectorAll('thead tr:last-child th')].map((th) => text(th)); const row = [...root.querySelectorAll('tr.round-grid-row')].find((tr) => text(tr.children[0]) === String(round)); return row.children[head.indexOf(player) + 1]; };
// --- P6. the round-events grid: the frame draws, the rows and the round counts fill in as their reads arrive --
console.log('P6. round-events grid: the frame draws at once; the rounds and each count fill in as they arrive');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const gridGate = gateOf();
  const killsGate = gateOf();
  const heldReads = {
    ...reads,
    getMetricValuesForMatch: async (matchId, ids) => {
      if (ids.includes(idOf('match_round_events_grid'))) await gridGate.p;
      if (ids.includes(idOf('match_round_player_kills'))) await killsGate.p;
      return reads.getMetricValuesForMatch(matchId, ids);
    },
    getMetricValuesForRound: async (matchId, round, ids) => {
      return reads.getMetricValuesForRound(matchId, round, ids);
    },
  };
  const pg = await mountPanel({ source: ROUND_GRID_SOURCE, context: MATCH, props: BACK, reads: heldReads });
  check('P6 the grid frame draws at once (table, no heading of its own — the sub-tab names it), with no round rows while its grid read is in flight',
    pg.querySelector('h2') === null && !!pg.querySelector('table.round-grid-table') && pg.querySelectorAll('tr.round-grid-row').length === 0,
    String(pg.querySelectorAll('tr.round-grid-row').length));
  check('P6 nothing is held: no load-busy while the reads are in flight', pg.querySelectorAll('.load-busy').length === 0);
  gridGate.open();
  await settle();
  check('P6 the rounds draw when the grid settles, with pending round counts (kills held)',
    pg.querySelectorAll('tr.round-grid-row').length === 3 && pg.querySelectorAll('.round-marks .pending-dot:not(.pending-dot-nodata)').length === 3 * 6,
    String(pg.querySelectorAll('.round-marks .pending-dot').length));
  killsGate.open();
  await settle();
  check('P6 the kill counts fill in when their reads settle: no pending marker is left, and round 1 Alpha has K 2',
    pg.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length === 0 && text(roundGridCell2(pg, 'Alpha', 1)).includes('K 2'),
    text(roundGridCell2(pg, 'Alpha', 1)));
}

// --- MT. the Match view keeps its tab across a route away and back ----------------------------
console.log('MT. the Match view keeps its tab when the route leaves it and comes back (match 7)');
// The route state is the harness's own (match-route.svelte.js): setting route.tab is App's route
// changing. Leaving sets it to '' (the kept view is hidden, not unmounted); returning sets the tab back.
const routeState = await import(pathToFileURL(bundle(resolve('test/match-route.svelte.js'))).href);
const MatchRouteHarness = (await import(pathToFileURL(bundle(resolve('test/match-view.harness.svelte'))).href)).default;
const mtHost = document.createElement('div');
document.body.appendChild(mtHost);
routeState.route.tab = 'Rounds';
const mtView = mount(MatchRouteHarness, { target: mtHost, props: { id: 7, nav: () => {} } });
await settle(8);
const activeTab = () => text(mtHost.querySelector('.tabs button.tab.active'));
const visiblePane = () => mtHost.querySelector('.tab-pane:not(.warm-hidden)');
check('MT1 the route names Rounds: the Rounds tab is active', activeTab() === 'Rounds', activeTab());
const roundsPane = visiblePane();
routeState.route.tab = '';
await settle(8);
check('MT2 leaving the match (route tab empty) keeps the local tab: Rounds stays active', activeTab() === 'Rounds', activeTab());
check('MT2 leaving does not re-render the tab pane: the same pane node is still shown', visiblePane() === roundsPane);
routeState.route.tab = 'Rounds';
await settle(8);
check('MT3 returning to the same tab route leaves the tab unchanged: Rounds is active', activeTab() === 'Rounds', activeTab());
check('MT3 returning does not re-render the tab pane either', visiblePane() === roundsPane);
routeState.route.tab = 'Economy';
await settle(8);
check('MT4 an explicit route to another tab still switches the tab', activeTab() === 'Economy', activeTab());
routeState.route.tab = '';
await settle(8);
check('MT4 leaving after that keeps Economy', activeTab() === 'Economy', activeTab());
unmount(mtView);
mtHost.remove();
routeState.route.tab = '';

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(failures === 0 && escaped.length === 0 ? 0 : 1);
