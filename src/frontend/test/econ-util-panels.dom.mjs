import { freshCache } from './copy-closure.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Economy and Utility builtins. Each view mounts through the real
// ComponentFrame (its composer, then the panels the composer mounts with
// spectra.Child), reads through the real read API, and renders from a fixture
// whose every value this file can compute by hand. Fixture: match 9, four
// counted rounds (CT, T, CT, T), no side switch.
//   A. the Economy overview cards: four buy-class cards (Pistol, Eco, Force, Full buy) and the
//      favourite and underdog win rates of the decided rounds (CR-042, CR-043, CR-044);
//   B. the economy curve has one strip cell per round, in winner colours;
//   C. the rounds table: winners by team name, buy chips, deaths from the stored
//      round metric (a dash where none is stored, a real 0 as nothing), loss pips,
//      and a round click opens the round;
//   D. the Utility throw log: round scope preselected to the first round with
//      throws, the count, one row per throw with its clock, damage, blind, the
//      affected count and the coordinate (a dash where unknown);
//   E. the kind filter narrows the log and the damage bars, and the damage card
//      hides when nothing is drawable;
//   F. a throw's ▶ watches it with its thrower followed, back to the tab;
//   G. a metric still calculating shows a dash, never a number.
//
// Run (from frontend/):  node test/econ-util-panels.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { reachesSvelte } from './bundle-reach.mjs';
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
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
  // A built-in reaches its curated helpers by dynamic import (compile.js BUILTIN_HELPERS),
  // which loads the real files in node. A rune module (*.svelte.js) and a .svelte file
  // must be compiled first, as the bundler compiles them: economysource.svelte.js is one.
  load(url, context, nextLoad) {
    // Only app sources under src/: the harness's own bundle cache holds compiled output
    // with these suffixes, and that output must not be compiled again.
    const filename = url.startsWith('file:') ? fileURLToPath(url) : '';
    const inSrc = filename.startsWith(resolve('src') + '/');
    if (inSrc && url.endsWith('.svelte.js')) {
      const source = compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'client' }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    if (inSrc && url.endsWith('.svelte')) {
      const source = compile(readFileSync(filename, 'utf8'), { filename, generate: 'client', css: 'injected', runes: true }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLAnchorElement', 'SVGSVGElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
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

// --- bundling (as match-panels.dom.mjs) ---------------------------------------
const cacheDir = freshCache('econ-util-panels');
mkdirSync(cacheDir, { recursive: true });
const panelStub = join(cacheDir, 'panels-stub.js');
writeFileSync(panelStub, 'export function builtinPanelById() { return null; }\nexport function builtinChromeById() { return \'panel\'; }\n');
const compiled = new Map();
let seq = 0;
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    if (target.endsWith('.svelte.js')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    // The Profile panels are app Svelte the bundler compiles; this driver mounts
    // no Profile panel, so the registry is a stub (as component-frame.dom.mjs does).
    if (target.endsWith('builtins/panels.js')) return `${lead}'${pathToFileURL(panelStub).href}'`;
    // A .js that reaches the stubbed registry through its own imports (resolve.js) is
    // bundled too, so its import of the registry is rewritten.
    if (target.endsWith('.js') && reachesSvelte(target)) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  writeFileSync(out, absPath.endsWith('.svelte') ? compile(src, { filename: absPath, generate: 'client' }).js.code
    : /\.svelte\.js$/.test(absPath) ? compileModule(src, { filename: absPath, generate: 'client' }).js.code : src);
  return out;
}
const harnessBundle = bundle(resolve('test/match-panels.harness.svelte'));

const { mount, unmount, flushSync } = await import('svelte');
// The Economy and Utility composers are Svelte builtins: their source is the .svelte file.
const ECON_DIR = 'src/lib/builtins/econ';
const UTIL_DIR = 'src/lib/builtins/util';
// The Economy tab as the Match tab draws it: the Overview and the Rounds content groups, each a child by its id.
const ECONOMY_TABS = `<script>
  let { spectra, back = '', expandRound = null } = $props();
</script>
<spectra.Child name="match-economy-overview" props={{ back }} />
<spectra.Child name="match-economy-rounds-view" props={{ back, expandRound }} />`;
const panels = {
  ECONOMY_SOURCE: ECONOMY_TABS,
  // The curve alone: a component preview mounts a panel with its context only (no composer, no rows).
  CURVE_SOURCE: readFileSync(resolve(ECON_DIR, 'EconCurve.svelte'), 'utf8'),
};
// The Utility tab as the Match tab draws it: the summary, the Charts and the Log content groups.
const upanels = {
  UTILITY_SOURCE: `<script>
  let { spectra, back = '', filters = null, onfilters = null, expandRound = null, kinds = null } = $props();
</script>
<spectra.Child name="match-utility-summary" props={{ back }} />
<spectra.Child name="match-utility-charts-view" props={{ back }} />
<spectra.Child name="match-utility-log-view" props={{ back, filters, onfilters, expandRound, kinds }} />`,
};
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;

// --- the fixture: match 9 -------------------------------------------------------
const ALPHA = '76561190000000001'; // CT
const BRAVO = '76561190000000002'; // CT
const CHARLIE = '76561190000000003'; // T (lowest T steam id: the synthesized name)
const DELTA = '76561190000000004'; // T
const MATCH = 9;

const ROSTER = [
  [ALPHA, 'Alpha', 'ct', 20],
  [BRAVO, 'Bravo', 'ct', 12],
  [CHARLIE, 'Charlie', 't', 20],
  [DELTA, 'Delta', 't', 5],
];
// The clan name exists for CT only: T is named by its lowest SteamID player.
const TEAMS = [['ct', 'Alpha Squad'], ['t', '']];

// Rounds: number, winner, start tick, end tick, winner_team (64 ticks a second). No side switch, so
// the team that won a round finished on the side that won it: winner_team equals winner.
const ROUNDS = [
  [1, 'ct', 1000, 1900, 1999, 'ct'],
  [2, 't', 2000, 2900, 2999, 't'],
  [3, 'ct', 3000, 3900, 3999, 'ct'],
  [4, 't', 4000, 4900, 4999, 't'],
];

// The economy rows the economy query returns (28 columns, see helperdefs.js SQL_ECON): number, winner, equip ct/t,
// money ct/t, spent ct/t, free pistol ct/t, label, explanation, class ct/why, class t/why, verdict ct/t
// (the stored round verdicts: the CT class against the T class and the reverse), stored loss bonus ct/t,
// the stored loss count per side (loss_pips reads level + 1), the team on each side this round
// (round_economy.team), the winner's team side (rounds.winner_team), the money-era flag and the
// per-side net worth (equip + money). No side switch: both teams held their starting side all match.
const ECON = [
  [1, 'ct', 4000, 2000, 500, 300, 0, 0, 0, 0, 'pistol', 'pistol round', 'full', 'full buy', 'eco', 'eco below force', 'favorite', 'underdog', 1900, 1900, 1, 1, 'ct', 't', 'ct', 0, 4500, 2300],
  [2, 't', 1000, 3000, 200, 100, 0, 0, 0, 0, '', '', 'eco', '', 'full', '', 'underdog', 'favorite', 1400, 2400, 0, 2, 'ct', 't', 't', 0, 1200, 3100],
  [3, 'ct', 3500, 2500, 0, 0, 0, 0, 0, 0, '', '', 'force', '', 'force', '', 'even', 'even', 1900, 1900, 1, 1, 'ct', 't', 'ct', 0, 3500, 2500],
  [4, 't', 2000, 4500, 0, 0, 0, 0, 0, 0, '', '', 'full', '', 'full', '', 'even', 'even', 1400, 2400, 0, 2, 'ct', 't', 't', 0, 2000, 4500],
];

// The utility rows (16 columns, see builtins/util/Utility.svelte SQL_UTIL): seq, tick, throw
// tick, round, thrower, thrower name, kind, throw x/y, det x/y, damage, flash
// ms, affected (JSON), site, trajectory ref.
const UTIL = [
  [1, 1700, 1640, 1, ALPHA, 'Alpha', 'flash', 100, 0, 0, 0, 0, 2500, '["a","b"]', '', ''],
  [2, 1200, 0, 1, CHARLIE, 'Charlie', 'he', null, null, 0, 0, 45, 0, '[]', '', ''],
  [3, 2400, 2320, 2, BRAVO, 'Bravo', 'smoke', 0, 0, 0, 0, 0, 0, '', '', ''],
  [4, 3600, 3560, 3, DELTA, 'Delta', 'he', 10, 20, 0, 0, 30, 0, '["x"]', '', ''],
  [5, 3700, 3700, 3, ALPHA, 'Alpha', 'flash', 50, 60, 0, 0, 0, 1200, '', '', ''],
];

// The stored values the economy and utility metrics hold for this match (the
// values a metric's SQL produces; the fixture gives them, the panels read them).
const METRIC_IDS = [
  'match_round_side_deaths', 'unrelated_probe',
  'team_buy_class_win_rate', 'team_buy_class_rounds', 'team_buy_class_avg_equip',
  'team_role_win_rate', 'team_role_rounds', 'team_role_wins',
  'team_round_util_damage', 'team_round_util_blind_ms', 'team_round_smokes_thrown',
  // The summary's stored waste total (UtilSummary): the catalog must carry it, or the read fails.
  'match_unused_utility_total',
];
// The team-by-round utility metrics the charts read: one row per (team's final side, round), 0 included,
// the Go statements' counting over the UTIL rows (damage column 11, flash_ms column 12, kind column 6).
const TEAM_ROUND_VALUE = {
  team_round_util_damage: (u) => u[11],
  team_round_util_blind_ms: (u) => u[12],
  team_round_smokes_thrown: (u) => (u[6] === 'smoke' ? 1 : 0),
};
function teamRoundReads(ids) {
  const side = new Map(ROSTER.map((r) => [r[0], r[2]]));
  const out = [];
  for (const name of Object.keys(TEAM_ROUND_VALUE).filter((n) => ids.includes(idOf(n)))) {
    for (const [round] of ROUNDS) {
      for (const key of ['ct', 't']) {
        let value = 0;
        for (const u of UTIL) if (u[3] === round && side.get(u[4]) === key) value += TEAM_ROUND_VALUE[name](u);
        out.push({ metricId: idOf(name), subjectKey: key, dim: String(round), value, valueKey: '' });
      }
    }
  }
  return out;
}
const DEFS = METRIC_IDS.map((name, i) => ({ id: i + 1, name, scope: 'match' }));
const idOf = (name) => DEFS.find((d) => d.name === name).id;

// The team-keyed buy-class cells: subject = team (ct = Alpha, t = Charlie), dim = class. Beta (t) has no
// stored eco cell, so its eco bar is a dash.
const BUY_VALUES = [
  ['team_buy_class_win_rate', 'ct', 'pistol', 1], ['team_buy_class_rounds', 'ct', 'pistol', 1], ['team_buy_class_avg_equip', 'ct', 'pistol', 800],
  ['team_buy_class_win_rate', 't', 'pistol', 0], ['team_buy_class_rounds', 't', 'pistol', 1], ['team_buy_class_avg_equip', 't', 'pistol', 1200],
  ['team_buy_class_win_rate', 'ct', 'eco', 0.5], ['team_buy_class_rounds', 'ct', 'eco', 2], ['team_buy_class_avg_equip', 'ct', 'eco', 1000],
  ['team_buy_class_win_rate', 'ct', 'force', 1], ['team_buy_class_rounds', 'ct', 'force', 1], ['team_buy_class_avg_equip', 'ct', 'force', 2500],
  ['team_buy_class_win_rate', 't', 'force', 0], ['team_buy_class_rounds', 't', 'force', 1], ['team_buy_class_avg_equip', 't', 'force', 1000],
  ['team_buy_class_win_rate', 'ct', 'full', 0.25], ['team_buy_class_rounds', 'ct', 'full', 4], ['team_buy_class_avg_equip', 'ct', 'full', 4000],
  ['team_buy_class_win_rate', 't', 'full', 0.75], ['team_buy_class_rounds', 't', 'full', 4], ['team_buy_class_avg_equip', 't', 'full', 4200],
  // The team-keyed role cells (dim = role): each team held one favourite and one underdog round (won once as
  // favourite, lost once as underdog) and two even rounds (won one).
  ['team_role_win_rate', 'ct', 'favorite', 1], ['team_role_rounds', 'ct', 'favorite', 1],
  ['team_role_win_rate', 'ct', 'underdog', 0], ['team_role_rounds', 'ct', 'underdog', 1],
  ['team_role_win_rate', 'ct', 'even', 0.5], ['team_role_rounds', 'ct', 'even', 2],
  ['team_role_win_rate', 't', 'favorite', 1], ['team_role_rounds', 't', 'favorite', 1],
  ['team_role_win_rate', 't', 'underdog', 0], ['team_role_rounds', 't', 'underdog', 1],
  ['team_role_win_rate', 't', 'even', 0.5], ['team_role_rounds', 't', 'even', 2],
  ['team_role_wins', 'ct', 'favorite', 1], ['team_role_wins', 'ct', 'underdog', 0], ['team_role_wins', 'ct', 'even', 1],
  ['team_role_wins', 't', 'favorite', 1], ['team_role_wins', 't', 'underdog', 0], ['team_role_wins', 't', 'even', 0],
];
const MATCH_VALUES = [];
// Round deaths: round → side → value. Round 4 has no stored row (a dash).
const ROUND_DEATHS = {
  1: { ct: 3, t: 4 },
  2: { ct: 5, t: 0 },
  3: { t: 2 },
};

// The compute states the fixture reports (none unless a case sets them).
let computeStates = [];

// The read services the panels call: the metric catalog, the stored values by
// match and round, the compute state, and the component queries answered from
// the fixture by the SQL each panel runs.
function answer(sql) {
  // The match id the statement is bound to: most reads bind `match_id`, the match fact
  // reads (SQL_MATCH) bind the matches table's own `id` column.
  const matchId = Number(((/match_id = (\d+)/.exec(sql) || / id = (\d+)/.exec(sql)) || [])[1]);
  if (matchId !== MATCH) return { columns: ['x'], rows: [] };
  if (/round_economy/.test(sql)) return { columns: ['c'], rows: ECON.map((r) => [...r]) };
  if (/score_ct, score_t, side_switches FROM matches/.test(sql)) return { columns: ['a', 'b', 'c'], rows: [[2, 1, 0]] };
  // The economy's match read (SQL_MATCH): the side switches and the stored match winner (ct won 2-1).
  if (/side_switches, winner_team FROM matches/.test(sql)) return { columns: ['a', 'b'], rows: [[0, 'ct']] };
  if (/tick_rate, side_switches FROM matches/.test(sql)) return { columns: ['a', 'b'], rows: [[64, 0]] };
  if (/number, winner, start_tick, win_tick, round_end_tick, winner_team FROM rounds/.test(sql)) return { columns: ['a'], rows: ROUNDS.map((r) => [...r]) };
  if (/^SELECT round, steam_id, side FROM round_player_sides/.test(sql)) return { columns: ['a'], rows: [] };
  if (/FROM utility_events/.test(sql)) return { columns: ['a'], rows: UTIL.map((r) => [...r]) };
  // The throw contract (grenade_throw rows merged with throw_facts): this fixture records none,
  // so every throw chip and setpos is off (a failed read would read the same, but honestly).
  if (/grenade_throw/.test(sql)) return { columns: ['tick', 'attacker', 'weapon', 'detail'], rows: [] };
  if (/FROM teams/.test(sql)) return { columns: ['side', 'name'], rows: TEAMS.map((r) => [...r]) };
  if (/FROM player_stats ps/.test(sql)) {
    const rows = ROSTER.map((r) => [...r]).sort((a, b) => b[3] - a[3] || (a[1] < b[1] ? -1 : 1));
    return { columns: ['steam_id', 'name', 'side', 'score'], rows };
  }
  return { err: 'the fixture does not answer: ' + sql };
}

const reads = {
  listMetrics: async () => DEFS,
  getMetricValuesForMatch: async (matchId, ids) =>
    matchId !== MATCH
      ? []
      : [
          ...teamRoundReads(ids),
          ...MATCH_VALUES.filter(([name]) => ids.includes(idOf(name))).map(([name, key, value]) => ({
            metricId: idOf(name),
            subjectKey: key,
            dim: '',
            value,
            valueKey: '',
          })),
          // The side deaths per round (match_round_side_deaths: subject = side, dim = round). A side with no
          // sampled player in the round has no row (ROUND_DEATHS holds only the sides it sampled).
          ...(ids.includes(idOf('match_round_side_deaths'))
            ? Object.entries(ROUND_DEATHS).flatMap(([round, sides]) =>
                Object.entries(sides).map(([side, value]) => ({
                  metricId: idOf('match_round_side_deaths'),
                  subjectKey: side,
                  dim: round,
                  value,
                  valueKey: '',
                })),
              )
            : []),
          ...BUY_VALUES.filter(([name]) => ids.includes(idOf(name))).map(([name, key, dim, value]) => ({
            metricId: idOf(name),
            subjectKey: key,
            dim,
            value,
            valueKey: '',
          })),
        ],
  getMetricValuesForRound: async () => [],
  getMetricValuesForPlayer: async () => [],
  getMetricComputeState: async () => computeStates,
  getMetricStates: async () => computeStates,
  componentQuery: async (sql) => answer(sql),
};

// --- helpers ------------------------------------------------------------------
const sleep = async (ms = 30) => {
  await new Promise((r) => setTimeout(r, ms));
  await compileIdle();
};
// jsdom ships no ResizeObserver: the charts' EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const settle = async (rounds = 12) => {
  for (let i = 0; i < rounds; i++) {
    await sleep(25);
    flushSync();
  }
};
// The kind filter is a popover multi-select: open its trigger, check the kinds wanted, then close it.
async function setKindsFor(kinds) {
  const trig = root.querySelector('.util-kind-host > button');
  if (!root.querySelector('.util-kind-pop')) trig.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await sleep();
  for (const cb of root.querySelectorAll('.util-kind-pop input[type=checkbox]')) {
    const want = kinds.includes(cb.parentElement.textContent.trim());
    if (cb.checked !== want) cb.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  }
  await sleep();
}
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
const change = (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
};

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let target = null;
let instance = null;
const navCalls = [];
const unmountAll = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};
const mountPanel = async ({ source, context, props = {}, reads: readsOverride = reads, builtinDir = ECON_DIR }) => {
  unmountAll();
  navCalls.length = 0;
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, { target, props: { source, context, props, reads: readsOverride, nav: (h) => navCalls.push(h), builtinDir } });
  await settle();
  return target;
};

const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const tableRows = (root) => [...root.querySelectorAll('table:not(.buy-matrix) tbody tr')].filter((tr) => !tr.classList.contains('econ-why-row')).map((tr) => [...tr.children].map((td) => text(td)));
const CTX = { matchId: MATCH, steamId: null, round: null };
const ECON_BACK = { back: 'match/9/economy' };
const UTIL_BACK = { back: 'match/9/utility' };

// --- A. the economy cards -----------------------------------------------------------
console.log('A. economy cards (match 9)');
// The Economy view is mounted whole: its composer loads the rows and mounts the
// curve, the cards and the rounds table.
let root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK });
// A card's label, without its provenance badge (computed / inferred).
const labelOf = (c) => text(c.querySelector('.field-label')).replace(/computed|inferred/g, '').trim();
const cardBy = (label) => [...root.querySelectorAll('.stat-cell')].find((c) => labelOf(c) === label);
const cardVal = (label) => text(cardBy(label)?.querySelector('.stat-value'));
check('overview cards, in order: every buy class, then favourite, underdog and even win rates',
  [...root.querySelectorAll('.stat-cell')].map(labelOf).join('|') ===
    'Pistol|Eco|Hero|Force|Full buy|Favorite win %|Underdog win %|Even win %',
  [...root.querySelectorAll('.stat-cell')].map(labelOf).join('|'));
check('pistol: the stored team win rate per team in the class (Alpha 100%, Charlie 0%)',
  cardVal('Pistol').startsWith('Alpha Squad Win % 100%') && cardVal('Pistol').includes('team_Charlie Win % 0%'), cardVal('Pistol'));
check('eco: Alpha 50% stored, Charlie has no stored rate, so a no-data dot',
  cardVal('Eco') === 'Alpha Squad Win % 50% team_Charlie Win %' && !!cardBy('Eco')?.querySelector('.pair-num .pending-dot-nodata'), cardVal('Eco'));
// Hero: the fixture holds no hero-class round, so the card draws the honest no-data slot per team.
check('hero: no stored hero-class rows in this fixture → a no-data dot per team',
  cardVal('Hero') === 'Alpha Squad Win % team_Charlie Win %' && cardBy('Hero')?.querySelectorAll('.pair-num .pending-dot-nodata').length === 2, cardVal('Hero'));
check('force: the stored team win rate per team, in the paired-bar style (two bars, the team colour on each fill)',
  cardVal('Force') === 'Alpha Squad Win % 100% team_Charlie Win % 0%' && cardBy('Force')?.querySelectorAll('.pair-fill.team-a, .pair-fill.team-b').length === 2
  && cardBy('Force')?.querySelector('.pair-fill.team-a')?.style.width === '100%', cardVal('Force'));
check('full buy: the stored team win rate per team (Alpha 25%, Charlie 75%)', cardVal('Full buy') === 'Alpha Squad Win % 25% team_Charlie Win % 75%', cardVal('Full buy'));
// The rates are split per team (CR3-030): round 1 is a CT favourite that won, round 2 a T favourite that won;
// rounds 3 and 4 are even buys. Each team was favourite once and won it (100%); underdog once and lost (0%).
check('favorite win rate: each team’s wins as favourite over its favourite rounds (Alpha 1 of 1, Charlie 1 of 1)',
  cardVal('Favorite win %') === 'Alpha Squad Win % 100% team_Charlie Win % 100%', cardVal('Favorite win %'));
check('underdog win rate: each team’s wins as underdog over its underdog rounds (Alpha 0 of 1, Charlie 0 of 1)',
  cardVal('Underdog win %') === 'Alpha Squad Win % 0% team_Charlie Win % 0%', cardVal('Underdog win %'));
// Rounds 3 and 4 are even buys (force v force, full v full): each team won one of its two even rounds.
check('even win rate: each team’s wins over its even rounds (Alpha 1 of 2, Charlie 1 of 2)',
  cardVal('Even win %') === 'Alpha Squad Win % 50% team_Charlie Win % 50%', cardVal('Even win %'));
check('the overview cards are computed (the tooltip says so); none is inferred',
  root.querySelectorAll('.stat-cell .badge-inferred').length === 0 && /^Formula: /.test(cardBy('Favorite win %')?.getAttribute('title') || ''),
  JSON.stringify([...root.querySelectorAll('.stat-cell')].map((c) => c.getAttribute('title'))));

// --- the curve mounted alone loads its own economy (the composer is not there to hand it rows) ---
console.log('S. the economy curve mounted alone (a component preview)');
{
  const composerStrips = root.querySelectorAll('.econ-strip-cell').length;
  const alone = await mountPanel({ source: panels.CURVE_SOURCE, context: CTX, props: {} });
  await new Promise((r) => setTimeout(r, 80));
  const aloneStrips = alone.querySelectorAll('.econ-strip-cell').length;
  check('the curve shows the rounds of the match on its own (not the empty state)', aloneStrips > 0 && aloneStrips === composerStrips, aloneStrips + ' vs composer ' + composerStrips);
  check('the empty-state line is absent when the match has rows', !alone.textContent.includes('No economy rows'));
  // mountPanel unmounts the previous panel: the composer the sections below read is mounted again.
  root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK });
}

// --- B. the economy curve -------------------------------------------------------------
console.log('B. economy curve (match 9)');
check('the curve heading is the equip metric', text(root.querySelector('.econ-curve-panel h2')) === 'Equip value per round');
check('one winner-strip cell per round', root.querySelectorAll('.econ-strip-cell').length === 4);
const strip = [...root.querySelectorAll('.econ-strip-cell')];
check('the winner strip colours the winners (CT, T, CT, T)',
  strip.map((c) => (c.classList.contains('rcut-side-ct') ? 'ct' : c.classList.contains('rcut-side-t') ? 't' : '-')).join(',') === 'ct,t,ct,t',
  strip.map((c) => c.className).join(' | '));
check('every winner-strip cell is cut into a team half (upper-left) and a side half (lower-right)',
  strip.every((c) => (c.classList.contains('rcut-team-a') || c.classList.contains('rcut-team-b')) && c.classList.contains('rcut')),
  strip.map((c) => c.className).join(' | '));
check('the scale runs to the largest equip value (4500), as money', text(root.querySelector('.econ-axis-note')) === '0 – $4,500', text(root.querySelector('.econ-axis-note')));

// --- C. the rounds table ------------------------------------------------------------------
console.log('C. economy rounds (match 9)');
const rows = tableRows(root);
check('four rounds, numbered 1-4', rows.map((r) => r[1]).join(',') === '1,2,3,4', rows.map((r) => r[1]).join(','));
check('the winners are named by their team, with no side chip in the Winner column (CR3-031)',
  rows.map((r) => r[2]).join('|') === 'Alpha Squad|team_Charlie|Alpha Squad|team_Charlie', rows.map((r) => r[2]).join('|'));
check('the buy cells show each team’s class with the side it held (Alpha is CT in every round here: no switch); the CT cell reads class then side', rows.map((r) => r[3] + '/' + r[4]).join('|') === 'full CT/T eco|eco CT/T full|force CT/T force|full CT/T full', rows.map((r) => r[3] + '/' + r[4]).join('|'));
check('deaths come from the stored round metric; a missing value is a no-data dot, a real zero is empty',
  rows.map((r) => r[5] + '/' + r[6]).join('|') === '3/4|5/|/2|/' && root.querySelectorAll('table:not(.buy-matrix) .pending-dot-nodata').length === 3,
  rows.map((r) => r[5] + '/' + r[6]).join('|'));
const trs = [...root.querySelectorAll('table:not(.buy-matrix) tbody tr')].filter((tr) => !tr.classList.contains('econ-why-row'));
// The pips are the TEAM colours: team-a is Alpha (finished CT), team-b is Charlie (finished T).
const pipCount = (tr, cls) => tr.querySelectorAll(`.econ-loss-pip.${cls}`).length;
check('loss pips: round 1 team-a 2 and team-b 2 (the 1900 bonus)', pipCount(trs[0], 'team-a') === 2 && pipCount(trs[0], 'team-b') === 2, `${pipCount(trs[0], 'team-a')}/${pipCount(trs[0], 'team-b')}`);
check('loss pips: round 2 team-a 1 (the base 1400) and team-b 3 (2400)', pipCount(trs[1], 'team-a') === 1 && pipCount(trs[1], 'team-b') === 3, `${pipCount(trs[1], 'team-a')}/${pipCount(trs[1], 'team-b')}`);
check('the strip highlights no pistol round', !strip[0].classList.contains('pistol'));
check('the round number opens the Rounds tab with that round expanded',
  (() => {
    click(trs[2].querySelector('button.econ-rd'));
    return navCalls.at(-1) === '/match/9/rounds/rounds?round=3';
  })(),
  navCalls.at(-1));
// The watch button of a round opens the replay at its start, the round as the loop.
click(trs[0].querySelector('button[aria-label="Watch round 1"]'));
check('a round’s watch button opens the replay at its start with the round span',
  navCalls.at(-1) === '/replay/9?tick=1000&loop=1000,1999&back=match/9/economy', navCalls.at(-1));
// The last round's watch loops to its stored round end (the match's final tick), not to its win tick.
click(trs[3].querySelector('button[aria-label="Watch round 4"]'));
check('the last round’s watch button loops from its start to its stored round end',
  navCalls.at(-1) === '/replay/9?tick=4000&loop=4000,4999&back=match/9/economy', navCalls.at(-1));

// The why chip expands the explanation row.
click(trs[0].querySelector('button.econ-cls'));
await settle(4);
check('a buy chip opens its reason row', root.querySelectorAll('.econ-why-row').length === 1 && text(root.querySelector('.econ-why-text')) === 'full buy');

// --- C2. the buy-class matrix is gone (CR-047): no sub-panel, no matrix table ---------------------
console.log('C2. no buy-class matrix (match 9)');
root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK });
check('the economy view has no buy-class matrix section', root.querySelector('section.econ-buy') == null && root.querySelector('table.buy-matrix') == null);

// --- D. the Utility throw log -----------------------------------------------------------------
console.log('D. utility throw log (match 9)');
root = await mountPanel({ source: upanels.UTILITY_SOURCE, context: CTX, props: { ...UTIL_BACK }, builtinDir: UTIL_DIR });
const count = text(root.querySelector('.util-filters .muted'));
check('the count reads five of five grenades', count === '5 of 5 grenades', count);
// R-UTL: no round is preselected; each round is one summary row, collapsed until clicked.
check('no round is preselected: three collapsed round summaries (RD1 to RD3) and no throw rows', root.querySelectorAll('.util-round').length === 3 && root.querySelectorAll('.util-nade').length === 0, String(root.querySelectorAll('.util-nade').length));
click(root.querySelector('.util-round'));
await settle(6);
check('expanding round 1 shows its two throws', root.querySelectorAll('.util-nade').length === 2, String(root.querySelectorAll('.util-nade').length));
const nades = [...root.querySelectorAll('.util-nade')];
const nadeCells = (li) => ({
  kind: text(li.querySelector('.util-kind')),
  name: text(li.querySelector('.util-thrower')),
  clock: text(li.querySelector('.util-tick')),
  damage: text(li.querySelectorAll('.util-num')[0]),
  blind: text(li.querySelectorAll('.util-num')[1]),
  aff: text(li.querySelectorAll('.util-num')[2]),
  coord: text(li.querySelector('.util-pos')),
});
check('row 1: the flash by Alpha, into round 1 at 0:10, blind 2.5s, 2 affected, throw position dashed (no map pack)',
  JSON.stringify(nadeCells(nades[0])) === JSON.stringify({ kind: 'flash', name: 'Alpha', clock: '0:10', damage: '—', blind: '2.5s', aff: '2 aff', coord: '—' }),
  JSON.stringify(nadeCells(nades[0])));
check('row 2: a throw with no stored throw tick reads a dash clock (never the detonation tick), 45 damage, throw position dashed',
  JSON.stringify(nadeCells(nades[1])) === JSON.stringify({ kind: 'he', name: 'Charlie', clock: '—', damage: '45 dmg', blind: '—', aff: '—', coord: '—' }),
  JSON.stringify(nadeCells(nades[1])));
// CR-062: no round select; every round is listed. Rounds expand independently (rowexpand.js): opening
// round 2 keeps round 1 open, and round 2 is closed again before the filter checks below.
check('no round select in the throw log', !root.querySelector('#util-round'));
click(root.querySelectorAll('.util-round')[1]);
await settle(6);
check('several rounds open: round 2 open and round 1 still open', root.querySelectorAll('.util-round')[1].getAttribute('aria-expanded') === 'true' && root.querySelectorAll('.util-round')[0].getAttribute('aria-expanded') === 'true');
click(root.querySelectorAll('.util-round')[1]);
await settle(6);
check('round 2 closed again: round 1 keeps its two throws', root.querySelectorAll('.util-round')[1].getAttribute('aria-expanded') === 'false' && root.querySelectorAll('.util-nade').length === 2, String(root.querySelectorAll('.util-nade').length));

// The damage and blind charts are EChart (drawn by ECharts, with no per-bar DOM), and the
// "View as table" toggle is gone (T20, T24, T46), so their values are not readable here: the
// checks are the charts' presence and their summaries.
await settle(6);
const chartPlot = (card) => card?.querySelector('.plot[role="img"]');
check('the damage chart shows as an EChart with its summary', !!chartPlot(root.querySelector('.util-card-damage')), String(!!root.querySelector('.util-card-damage')));
check('the blind chart shows as an EChart with its summary', !!chartPlot(root.querySelector('.util-card-blind')), String(!!root.querySelector('.util-card-blind')));
check('no "View as table" toggle is left in either chart', !root.querySelector('.table-toggle'));
// Owner 2026-11-30: no helper text under the charts; the legend is the only text left there.
check('the damage legend has no helper text (no axis-max line)',
  !root.querySelector('.util-card-damage .util-legend .muted'));

// --- E. the kind filter narrows the log and the damage bars ------------------------------------
console.log('E. filters');
await setKindsFor(['flash']);
await settle(6);
const flashRows = [...root.querySelectorAll('.util-nade')];
check('the flash filter keeps the round 1 flash in the open round, and the count reads all five', flashRows.length === 1 && text(root.querySelector('.util-filters .muted')) === '2 of 5 grenades',
  `${flashRows.length} ${text(root.querySelector('.util-filters .muted'))}`);
check('the damage card stays under the flash filter: the charts are the match, not the filter', !!root.querySelector('.util-card-damage'));
check('the blind card stays: blind time is drawn under the flash filter too', !!root.querySelector('.util-card-blind'));
// Reset to every kind checked (CR3-052: the default); [] would check none and hide every throw.
await setKindsFor(['flash', 'he', 'smoke']);
await settle(6);

// The thrower filter.
change(root.querySelector('#util-thrower'), CHARLIE);
await settle(6);
check('the thrower filter keeps one player’s throws', root.querySelectorAll('.util-nade').length === 1 && text(root.querySelector('.util-filters .muted')) === '1 of 5 grenades');
change(root.querySelector('#util-thrower'), '');
await settle(6);

// --- F. a throw's ▶ watches it with its thrower followed -----------------------------------------
console.log('F. watch a throw');
root = await mountPanel({ source: upanels.UTILITY_SOURCE, context: CTX, props: { ...UTIL_BACK }, builtinDir: UTIL_DIR });
click(root.querySelector('.util-round'));
await settle(6);
click(root.querySelector('.util-nade button.btn'));
check('a throw’s ▶ opens the replay at the throw, its loop, the thrower followed, back to the tab',
  navCalls.at(-1) === `/replay/9?tick=1640&loop=1320,1960&follow=${ALPHA}&back=match/9/utility`, navCalls.at(-1));
click(root.querySelector('.util-nade .name-link'));
check('a thrower’s name opens the profile', navCalls.at(-1) === '/player/' + ALPHA, navCalls.at(-1));

// --- G. a metric still calculating shows a dash -------------------------------------------------
console.log('G. metric states (match 9)');
computeStates = [{ metricId: idOf('team_buy_class_win_rate'), state: 'processing', error: '' }];
root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK });
check('a team win rate still calculating shows the pending dot, not a number', cardVal('Force') === 'Alpha Squad Win % team_Charlie Win %' && cardBy('Force')?.querySelectorAll('.pair-num .pending-dot:not(.pending-dot-nodata)').length === 2, cardVal('Force'));
check('the rate cards keep their computed values', cardVal('Favorite win %') === 'Alpha Squad Win % 100% team_Charlie Win % 100%');
computeStates = [];

// A match with no stored rows: the view shows its empty states, not values.
root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: ECON_BACK });
check('a match with no economy rows shows no rounds and no curve', root.querySelectorAll('table:not(.buy-matrix) tbody tr').length === 0 && root.querySelectorAll('.econ-strip-cell').length === 0);

// --- H. first paint: the economy draws at once, each piece fills in as its read settles ---------
console.log('H. first paint (match 9)');
// A settled mount is the reference the held mount must end on.
root = await mountPanel({ source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK });
const settledCards = text(root.querySelector('.econ-summary'));
const settledRounds = tableRows(root).length;
// Every read the economy makes is held on a deferred until the check releases it: the component query
// (the economy SQL) and the stored values (the buy-class metrics and the per-round deaths).
const held = [];
const hold = (fn) => (...args) =>
  new Promise((resolve, reject) => held.push(() => Promise.resolve(fn(...args)).then(resolve, reject)));
const heldReads = {
  ...reads,
  componentQuery: hold(reads.componentQuery),
  getMetricValuesForMatch: hold(reads.getMetricValuesForMatch),
  getMetricValuesForRound: hold(reads.getMetricValuesForRound),
};
unmountAll();
navCalls.length = 0;
target = document.createElement('div');
document.body.appendChild(target);
instance = mount(Harness, { target, props: { source: panels.ECONOMY_SOURCE, context: CTX, props: ECON_BACK, reads: heldReads, nav: (h) => navCalls.push(h), builtinDir: ECON_DIR } });
// The panel compiles before it mounts (the reads it starts stay held): wait for the compile, not the reads.
await sleep();
flushSync();
check('first paint: the economy cards draw before any read has settled', target.querySelectorAll('.stat-cell').length === 8, String(target.querySelectorAll('.stat-cell').length));
check('first paint: no load-busy class on the frame while its reads are in flight', document.querySelectorAll('.load-busy').length === 0);
check('first paint: a pending marker stands where each value will be', target.querySelectorAll('.pending-dot').length > 0, String(target.querySelectorAll('.pending-dot').length));
check('first paint: the rounds table has no rows yet (its frame is there, its rows are not)', tableRows(target).length === 0);
check('first paint: the cards hold their reserved space (every card is drawn, no empty pile)', target.querySelector('.econ-summary') !== null);
// Release the held reads as they come (a read can start another, the per-round deaths follow the rows).
for (let i = 0; i < 30 && held.length; i++) {
  for (const run of held.splice(0)) run();
  await settle(4);
}
check('each read that settles replaces its marker: no pending marker once all have', target.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length === 0, String(target.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length));
check('the held reads fill the same cards as a settled mount', text(target.querySelector('.econ-summary')) === settledCards, text(target.querySelector('.econ-summary')));
check('the held reads fill the same rounds as a settled mount', tableRows(target).length === settledRounds, String(tableRows(target).length));

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(failures === 0 && escaped.length === 0 ? 0 : 1);
