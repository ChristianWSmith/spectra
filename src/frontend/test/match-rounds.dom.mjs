import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Match view's rounds and details panels. Each panel mounts through the real
// ComponentFrame, compiles from its source and reads through the real read API.
// The read services are a fixture, so every rendered value is one this file
// computes by hand:
//   A. the rounds: one row per round, the stored values, a dash for NULL;
//   B. the winner is the team that won (the side switch flips it after round 12);
//   C. the MVP and first-blood names carry the side the player had in that round;
//   D. the watch button opens the replay at the round's start, looped to its
//      end, back to the tab (the same route the replay link builds);
//   E. a round row opens that round's page, back to the tab;
//   F. the compare box reports its pick, and the compare button appears at two;
//   G. the separator class falls after round 12 only;
//   H. the details panel shows the match's stored facts, a dash for NULL and
//      0 for a stored zero;
//   I. a panel mounted with another match's context reads only that match;
//   J. the round flow: the cumulative score per team, one point per fetched round; no
//      kill-difference chart (R-KD).
//
// Run (from frontend/):  node test/match-rounds.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { existsSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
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
  // which loads the real files in node: a rune module (*.svelte.js) and a .svelte file must
  // be compiled first, as the bundler compiles them. Only app sources under src/.
  load(url, context, nextLoad) {
    const filename = url.startsWith('file:') ? new URL(url).pathname : '';
    const inSrc = filename.startsWith(process.cwd() + '/src/');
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

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'localStorage',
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
// jsdom ships no ResizeObserver: the round flow's EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const escaped = [];
process.on('uncaughtException', (e) => {
  escaped.push('uncaught: ' + (e && e.message));
  console.log('UNCAUGHT ' + (e && e.message));
});
process.on('unhandledRejection', (e) => {
  escaped.push('rejection: ' + (e && e.message));
  console.log('UNCAUGHT rejection ' + (e && e.message));
});

// --- bundling (as match-panels.dom.mjs) -------------------------------------
const cacheDir = join('node_modules', '.cache', 'spectra-dom-tests', 'match-rounds');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map();
let seq = 0;
// Svelte files compile; .js files are rewritten so that any .svelte or .js they
// import (builtins/panels.js imports the profile panels) is bundled too.
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  // Static and dynamic relative imports both: a built-in's helper modules are
  // loaded by the registry's dynamic import (compile.js), and must be the same
  // bundled instance the static imports reach.
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel, offset, str) => {
    // Inside a template literal (a built-in's source text) the import is text, not code: leave it.
    if ((str.slice(0, offset).match(/(?<!\\)`/g) || []).length % 2 === 1) return whole;
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte') || (target.endsWith('.js') && !target.includes('/generated/'))) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  writeFileSync(out, absPath.endsWith('.svelte') ? compile(src, { filename: absPath, generate: 'client' }).js.code
    : /\.svelte\.js$/.test(absPath) ? compileModule(src, { filename: absPath, generate: 'client' }).js.code : src);
  return out;
}
const harnessBundle = bundle(resolve('test/match-panels.harness.svelte'));
// The helper surface resolves to its bundled copy (which re-exports the bundled services), so the
// built-ins' reads reach the driver's script.
const runtime = await import(pathToFileURL(bundle(resolve('src/lib/componentruntime/compile.js'))).href);
runtime.provideHelperModule('src/lib/builtinhelpers.js', await import(pathToFileURL(bundle(resolve('src/lib/builtinhelpers.js'))).href));

const { mount, unmount, flushSync } = await import('svelte');
// The Match panels are Svelte builtins: their sources are the .svelte files, and
// their helper imports resolve from the panels' own directory.
const MATCH_DIR = 'src/lib/builtins/match';
const readPanel = (f) => readFileSync(resolve(MATCH_DIR, f), 'utf8');
const panels = {
  OVERVIEW_SOURCE: readPanel('MatchOverview.svelte'),
  ROSTERS_SOURCE: readPanel('MatchRosters.svelte'),
  SCOREBOARD_SOURCE: readPanel('MatchScoreboard.svelte'),
  ROUNDS_SOURCE: readPanel('MatchRounds.svelte'),
  DETAILS_SOURCE: readPanel('MatchDetails.svelte'),
};
const nav = await import(pathToFileURL(resolve('src/lib/nav.js')).href);
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;

// --- the fixture -------------------------------------------------------------------
// Match 7: Alpha, Bravo (CT); Charlie, Delta (T); Echo (no side); a bot (never
// listed). The match had one side switch, so the teams swap sides after round 12.
// Match 8: a match whose stored facts are NULL, to check the dashes.
const ALPHA = '76561190000000001';
const BRAVO = '76561190000000002';
const CHARLIE = '76561190000000003';
const DELTA = '76561190000000004';
const ECHO = '76561190000000005';

const ROSTER_7 = [
  [ALPHA, 'Alpha', 'ct', 31],
  [BRAVO, 'Bravo', 'ct', 12],
  [CHARLIE, 'Charlie', 't', 25],
  [DELTA, 'Delta', 't', 7],
  [ECHO, 'Echo', '', 0],
];

// Round rows in the rounds query's column order:
// number, winner, reason, duration_s, bomb_site, mvp, mvp name,
// first_kill_steam, first kill name, first_death_steam, first death name,
// kills, start_tick, end_tick.
const ROUNDS_7 = [
  [1, 'ct', 'Bomb defused', 105.9, 'B', '', '', ALPHA, 'Alpha', CHARLIE, 'Charlie', 3, 100, 1000],
  [2, 't', 'Elimination', null, '', BRAVO, 'Bravo', '', '', '', '', 0, 1100, null],
  [3, 't', 'Time', 60, 'A', DELTA, 'Delta', DELTA, 'Delta', ALPHA, 'Alpha', 2, 1500, 2100],
  [4, 'ct', 'Elimination', 40.2, 'A', ALPHA, 'Alpha', BRAVO, 'Bravo', CHARLIE, 'Charlie', 2, 2200, 2800],
  [5, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 2900, 3300],
  [6, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 3400, 3800],
  [7, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 3900, 4300],
  [8, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 4400, 4800],
  [9, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 4900, 5300],
  [10, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 5400, 5800],
  [11, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 5900, 6300],
  [12, 'ct', 'Time', 60, 'A', ALPHA, 'Alpha', DELTA, 'Delta', ALPHA, 'Alpha', 2, 9000, 9500],
  [13, 'ct', 'Elimination', 93, 'B', '', '', CHARLIE, 'Charlie', BRAVO, 'Bravo', 1, 10000, 10900],
  [14, 't', 'Bomb exploded', 50, 'A', '', '', '', '', '', '', 0, 11000, 11500],
];

// Match 9 (ruling 42 port of the Rounds-tab pre-match checks): two pre-match
// rows (-2 K, -1 W) ahead of 13 counted rounds. Round 5 has no winner (the
// neutral chip); rounds 1 and 12 are CT wins in era 0 (the final-T side),
// round 13 a CT win after the switch.
const ROUNDS_9 = [
  [-2, '', '', null, '', '', '', '', '', '', '', 0, 0, null],
  [-1, '', '', null, '', '', '', '', '', '', '', 0, 0, null],
  ...Array.from({ length: 13 }, (_, i) => {
    const n = i + 1;
    const winner = n === 5 ? '' : n === 1 || n === 12 || n === 13 ? 'ct' : 't';
    return [n, winner, 'Elimination', 30, 'A', '', '', '', '', '', '', 0, 100 * n, 100 * n + 50];
  }),
];

const FACTS_7 = [
  'Test Server', 64.0, 125742, 181793649, '2026-11-18 21:00:15.014365321 +0000 UTC',
  'demoinfocs/v6', '/demos/de_mirage.dem.zst', 2,
];
const FACTS_8 = [null, null, null, null, null, '', '', 0];

const SWITCHES = { 7: 1, 8: 0, 9: 1 };
const TEAMS = { 7: [['ct', 'Alpha Squad'], ['t', '']], 8: [], 9: [['ct', 'Alpha Squad'], ['t', 'Charlie Crew']] };

// The component queries, answered for the fixture (a match with no rows answers none).
function answer(sql) {
  const m = /\b(?:match_id|id) = (\d+)/.exec(sql);
  const matchId = m ? Number(m[1]) : NaN;
  // The round detail's reads (the expansion): a 64-tick match, no MVP reason, and no kill, bomb or chat rows.
  if (/SELECT tick_rate FROM matches/.test(sql)) return { columns: [], rows: [[64]] };
  if (/SELECT mvp_reason FROM rounds/.test(sql)) return { columns: [], rows: [['']] };
  // Round 4 carries one row of each detail part, so the expansion's column mapping is pinned.
  // The economy is not read here: the expansion links to the Economy tab instead.
  if (/e\.round = 4 AND e\.kind = 'kill'/.test(sql)) return { columns: [], rows: [[1, 1200, '76561198000000001', 'Alpha', '76561198000000002', 'Bravo', 'ak47', 1, 0, 0, 0, 0, 0]] };
  if (/FROM chat .*round = 4/.test(sql)) return { columns: [], rows: [[1, 1300, 4, '76561198000000001', 'Alpha', 'gg', 'all']] };
  if (/^SELECT (e\.id|id, tick|side, equip_value|side, class)/.test(sql)) return { columns: [], rows: [] };
  if (/FROM rounds r/.test(sql)) {
    const rows = matchId === 7 ? ROUNDS_7 : matchId === 9 ? ROUNDS_9 : [];
    return { columns: [], rows: rows.map((r) => [...r]) };
  }
  // The switches query also reads FROM matches, so it is answered first.
  if (/side_switches FROM matches/.test(sql)) {
    return { columns: [], rows: matchId in SWITCHES ? [[SWITCHES[matchId]]] : [] };
  }
  if (/FROM matches WHERE id/.test(sql)) {
    if (matchId !== 7 && matchId !== 8 && matchId !== 9) return { columns: [], rows: [] };
    return { columns: [], rows: [matchId === 8 ? [...FACTS_8] : [...FACTS_7]] };
  }
  if (/FROM player_stats/.test(sql)) {
    return { columns: [], rows: matchId === 7 ? ROSTER_7.map((r) => [...r]) : [] };
  }
  if (/FROM teams/.test(sql)) return { columns: [], rows: (TEAMS[matchId] || []).map((r) => [...r]) };
  return { err: 'the fixture does not answer: ' + sql };
}

// The round flow read (DESIGN 6.6), match 7: the running round wins per side, one row per round.
// (The kill-difference chart was removed from the Rounds tab, owner ruling R-KD; its read is gone too.)
const SCORE_CT_7 = [1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 8];
const SCORE_T_7 = [0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 6];
// The score series are keyed by TEAM (owner ruling R4): team ct (ends on CT) played T through
// round 12, then CT; team t the reverse. Each team's value is the stored row of the side it played.
const TEAM_CT_7 = [...SCORE_T_7.slice(0, 12), ...SCORE_CT_7.slice(12)];
const TEAM_T_7 = [...SCORE_CT_7.slice(0, 12), ...SCORE_T_7.slice(12)];
const FLOW_DEFS = ['match_round_score'].map((name, i) => ({ id: 101 + i, name, doc: `Formula of ${name}`, scope: 'match' }));
// The round detail's metric reads (MatchRounds.svelte loadDetail): spectra.metric resolves a name through
// this catalog, so each name the expansion reads is listed (a name not listed throws "No metric named").
const DETAIL_DEFS = [
  ['raw_round_score_through', 'Formula: count(counted rounds 1..round with winner = side) — the side\'s cumulative round wins through this round.'],
  ['raw_round_kills_total', 'Formula: count(kill events of the round).'],
  ['raw_round_side_money_mean', 'Formula: money_sampled_sum / money_samples per side per round, the mean sampled money per player.'],
].map(([name, doc], i) => ({ id: 103 + i, name, doc, scope: 'match' }));
// The stored team values of the Rounds tab's team blocks (match 7): the bomb plants and defuses, and the
// rounds won, per team (ct = Alpha Squad, t = team_Charlie). Each is shown as stored, not summed from the round rows.
const TEAM_DEFS = [
  ['team_bomb_plants', 'Formula: count(events WHERE kind = bomb_plant, attacker on that side) — addressed per team'],
  ['team_bomb_defuses', 'Formula: count(events WHERE kind = bomb_defuse, attacker on that side) — addressed per team'],
  ['team_rounds_won', 'Formula: count(rounds WHERE winner = side) — rounds that team won, addressed per team'],
].map(([name, doc], i) => ({ id: 110 + i, name, doc, scope: 'match' }));
// team_rounds_won matches the round flow's final score (ct ends on 8, t on 6).
const TEAM_STORED = { team_bomb_plants: { ct: 1, t: 2 }, team_bomb_defuses: { ct: 1, t: 0 }, team_rounds_won: { ct: 8, t: 6 } };
const teamValues = (ids) =>
  TEAM_DEFS.filter((d) => ids.includes(d.id)).flatMap((d) =>
    Object.entries(TEAM_STORED[d.name]).map(([subjectKey, value]) => ({ metricId: d.id, subjectKey, dim: '', value, valueKey: '' })),
  );
const CATALOG = [...FLOW_DEFS, ...TEAM_DEFS, ...DETAIL_DEFS];
const FLOW_ID = (name) => FLOW_DEFS.find((d) => d.name === name).id;
const flowValues = (ids) => {
  const out = [];
  if (ids.includes(FLOW_ID('match_round_score'))) {
    SCORE_CT_7.forEach((v, i) => out.push({ metricId: FLOW_ID('match_round_score'), subjectKey: 'ct', dim: String(i + 1), value: v, valueKey: '' }));
    SCORE_T_7.forEach((v, i) => out.push({ metricId: FLOW_ID('match_round_score'), subjectKey: 't', dim: String(i + 1), value: v, valueKey: '' }));
  }
  return out;
};

const reads = {
  listMetrics: async () => CATALOG,
  getMetricValuesForMatch: async (matchId, ids) => (matchId === 7 ? [...flowValues(ids), ...teamValues(ids)] : []),
  getMetricValuesForPlayer: async () => [],
  // The round detail's metric reads (storedRead, a bind with a round): this fixture stores no round-grain values.
  getMetricValuesForRound: async () => [],
  getMetricComputeState: async () => [],
  getMetricStates: async () => [],
  componentQuery: async (sql) => answer(sql),
};

// --- helpers --------------------------------------------------------------------------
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
const change = (el) => el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));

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
let navCalls = [];
const unmountAll = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};
const mountPanel = async ({ source, context, props = {} }) => {
  unmountAll();
  navCalls = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, {
    target,
    props: { source, context, props, reads, nav: (h) => navCalls.push(h), builtinDir: MATCH_DIR },
  });
  await settle();
  return target;
};

const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const tableRows = (root) =>
  [...root.querySelectorAll('table:not(.team-pair-table) tbody tr')].map((tr) => [...tr.children].map((td) => text(td)));
// The rounds rows: every table's rows but the team pair blocks' (table.team-pair-table).
const rowsOf = (root) => [...root.querySelectorAll('table:not(.team-pair-table) tbody tr')];
const MATCH = { matchId: 7, steamId: null, round: null };
const BACK = { back: 'match/7/rounds' };
const rounds = (root) => rowsOf(root);

// The compare picks live in view state, keyed by match (viewstate.svelte.js).
// The bundled instance is the one the panel's registry import reaches.
const vs = await import(pathToFileURL(bundle(resolve('src/lib/viewstate.svelte.js'))).href);
const router = await import(pathToFileURL(bundle(resolve('src/lib/router.js'))).href);

// --- A. the rounds: the stored values -----------------------------------------------------
console.log('A. rounds: stored values (match 7)');
let root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
let rs = rounds(root);
check('one row per round, in round order', rs.length === 14 && text(rs[0].children[1]) === '1' && text(rs[13].children[1]) === '14', String(rs.length));
let r1 = tableRows(root)[0];
check('round 1: RD, reason, duration, site and kills',
  r1[1] === '1' && r1[3] === 'Bomb defused' && r1[4] === '1m46s' && r1[5] === 'B' && r1[8] === '3',
  JSON.stringify(r1));
check('round 1: the winner is the team that played the other side in round 1 (team_Charlie)', r1[2] === 'team_Charlie', r1[2]);
check('round 1: no MVP shows a dash', r1[6] === '—', r1[6]);
check('round 1: first blood names the killer and the victim', r1[7] === 'Alpha killed Charlie', r1[7]);
const r2 = tableRows(root)[1];
check('round 2: a NULL duration shows a dash, never a zero', r2[4] === '—' && r2[5] === '—', JSON.stringify(r2));
check('round 2: a round with no first blood shows a dash', r2[7] === '—', r2[7]);
check('round 2: the MVP is named', r2[6] === 'Bravo', r2[6]);
check('round 2: a zero kill count is shown as 0', r2[8] === '0', r2[8]);
const r13 = tableRows(root)[12];
check('round 13: after the switch the winner is the team on the CT side (Alpha Squad)', r13[2] === 'Alpha Squad', r13[2]);

// --- B. the side switch -----------------------------------------------------------------------
console.log('B. side class of the MVP after the switch');
const mvpBravo = rowsOf(root)[1].children[6].querySelector('button');
check('round 2: Bravo (CT final) is shown in the T colour, as he played T that round', !!mvpBravo && mvpBravo.classList.contains('side-t'), mvpBravo ? mvpBravo.className : 'no button');

// --- C. the separator ----------------------------------------------------------------------------
console.log('C. separator after round 12');
const splits = rowsOf(root).map((tr, i) => (tr.classList.contains('split-before') ? i + 1 : 0)).filter(Boolean);
check('the one separator falls before round 13', JSON.stringify(splits) === '[13]', JSON.stringify(splits));

// --- D. the watch button -----------------------------------------------------------------------------
console.log('D. watch round');
const watch1 = rowsOf(root)[0].querySelector('button[aria-label]');
check('the watch button names its round', watch1 && watch1.getAttribute('aria-label') === 'Watch round 1', watch1 && watch1.getAttribute('aria-label'));
click(watch1);
await settle(4);
const want1 = nav.replayHash(7, {}, { tick: 100, loop: '100,1000', back: 'match/7/rounds' });
check('the watch link is the replay at the round start, looped to its end, back to the tab',
  navCalls.length === 1 && navCalls[0] === want1, JSON.stringify(navCalls) + ' want ' + want1);
click(rowsOf(root)[1].querySelector('button[aria-label]'));
await settle(4);
const want2 = nav.replayHash(7, {}, { tick: 1100, back: 'match/7/rounds' });
check('a round with no end tick opens the replay at its start, with no loop',
  navCalls.length === 2 && navCalls[1] === want2, JSON.stringify(navCalls));

// --- E. the round row ---------------------------------------------------------------------------------
console.log('E. round row');
navCalls = [];
click(rowsOf(root)[3].children[3]);
await settle(4);
// The row expands in place: no navigation, the round's detail mounts below it, and the chevron folds it.
const open4 = () => rowsOf(root)[4] && rowsOf(root)[4].classList.contains('round-expand');
check('a click on the row expands that round in place, with no navigation', navCalls.length === 0 && open4(), JSON.stringify(navCalls));
check('round 4 expansion renders the kill, the chat and the HS flag', open4() && rowsOf(root)[4].textContent.includes('ak47') && rowsOf(root)[4].textContent.includes('gg') && rowsOf(root)[4].textContent.includes('HS'), open4() ? rowsOf(root)[4].textContent.slice(0, 200) : 'no expansion');
check('the expanded row carries the three detail parts (kills, bomb, chat) and no economy table', open4() && rowsOf(root)[4].querySelectorAll('h3').length === 3 && ![...rowsOf(root)[4].querySelectorAll('th')].some((th) => /Side|Equip|Money|Class/.test(th.textContent)), open4() ? String(rowsOf(root)[4].querySelectorAll('h3').length) + ' :: ' + rowsOf(root)[4].textContent.slice(0, 160) : 'no expansion');
const econLink = open4() ? rowsOf(root)[4].querySelector('.round-economy-link a') : null;
check('the expansion links to the round on the Economy tab, with the round number in the link', !!econLink && econLink.getAttribute('href') === '#/match/7/economy' && text(econLink).startsWith('Round 4:'), econLink ? econLink.getAttribute('href') + ' "' + text(econLink) + '"' : 'no link');
click(rowsOf(root)[3].children[3]);
await settle(2);
check('a second click on the row folds the round again', !open4(), String(rowsOf(root).length));
navCalls = [];
click(rowsOf(root)[3].querySelector('td .name-link'));
await settle(4);
check('a name button opens the profile, not the round', navCalls.length === 1 && navCalls[0] === '/player/' + ALPHA, JSON.stringify(navCalls));

// --- E2. pre-match labels, winner chips and the boundary (match 9) ----------------------------
console.log('E2. pre-match K/W labels, winners, neutral chip, boundary (match 9)');
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 9, steamId: null, round: null }, props: BACK });
const r9 = rowsOf(root);
check('match 9: every stored row renders (2 pre-match + 13 counted, no pref)', r9.length === 15, String(r9.length));
check('match 9: the pre-match rows carry the K and W labels in the Rd cell',
  text(r9[0].children[1]) === 'K' && text(r9[1].children[1]) === 'W', `${text(r9[0].children[1])} / ${text(r9[1].children[1])}`);
const winnerChip = (i) => r9[i].children[2].querySelector('.chip');
check('match 9: round 1 (CT win, era 0) names the final-T team', text(r9[2].children[2]) === 'Charlie Crew', text(r9[2].children[2]));
const chip5r = winnerChip(6);
check('match 9: round 5 (no winner) falls back to the neutral bare chip',
  !!chip5r && chip5r.classList.contains('none') && text(chip5r) === '—', chip5r ? chip5r.className + ' "' + text(chip5r) + '"' : 'missing');
check('match 9: round 12 (era 0, CT win) names the final-T team', text(r9[13].children[2]) === 'Charlie Crew', text(r9[13].children[2]));
check('match 9: round 13 (era 1, CT win) names the final-CT team', text(r9[14].children[2]) === 'Alpha Squad', text(r9[14].children[2]));
const splits9 = r9.map((tr, i) => (tr.classList.contains('split-before') ? i + 1 : 0)).filter(Boolean);
check('match 9: the boundary rides round 13 (1-based row 15), not shifted by the pre-match rows',
  JSON.stringify(splits9) === '[15]', JSON.stringify(splits9));

// --- H. the details panel -----------------------------------------------------------------------------
console.log('H. details: stored facts (match 7)');
root = await mountPanel({ source: panels.DETAILS_SOURCE, context: MATCH, props: BACK });
const facts = [...root.querySelectorAll('dl.facts > div')].map((d) => [text(d.querySelector('dt')), text(d.querySelector('dd'))]);
const factWant = [
  ['Server', 'Test Server'],
  ['Tickrate', '64.0 Hz'],
  ['Frames', '125,742'],
  ['Size', '173.4 MB'],
  ['Source', '/demos/de_mirage.dem.zst'],
];
check('the five key facts, in order, with the app’s formats (imported, parser and warnings sit in Import details)', JSON.stringify(facts) === JSON.stringify(factWant), JSON.stringify(facts));
check('the key facts heading', text(root.querySelector('h2')) === 'Key facts', root.textContent.slice(0, 300));

// --- I. another match's context; NULL facts ---------------------------------------------------------------
console.log('I. context binds the match; NULL facts');
root = await mountPanel({ source: panels.DETAILS_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: BACK });
const nullFacts = [...root.querySelectorAll('dl.facts > div')].map((d) => text(d.querySelector('dd')));
check('a NULL fact shows a dash',
  JSON.stringify(nullFacts) === JSON.stringify(['—', '—', '—', '—', '—']), JSON.stringify(nullFacts));
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: BACK });
check('a match with no stored rounds shows no rows (match 8)', rowsOf(root).length === 0);

// --- I2. the team bomb block (match 7): the stored plants and defuses per team, above the rounds table ---
{
  root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
  const bombTable = root.querySelector('section.team-bombs table.team-pair-table');
  const bombHead = bombTable ? [...bombTable.querySelectorAll('thead th')].map((th) => text(th)) : [];
  const bombRows = bombTable ? [...bombTable.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map((c) => text(c))) : [];
  check('team bombs: a block above the rounds table, headed Team, Bomb plants, Bomb defuses',
    JSON.stringify(bombHead) === JSON.stringify(['Team', 'Bomb plants', 'Bomb defuses']) && !!root.querySelector('section.team-bombs h2'), JSON.stringify(bombHead));
  check('team bombs: Alpha Squad 1 plant, 1 defuse; team_Charlie 2 plants, 0 defuses (the stored team values)',
    JSON.stringify(bombRows) === JSON.stringify([['Alpha Squad', '1', '1'], ['team_Charlie', '2', '0']]), JSON.stringify(bombRows));
  check('team bombs: each team name carries its team colour class (team-a, team-b)',
    !!bombTable?.querySelector('tbody tr:first-child th.team-a') && !!bombTable?.querySelector('tbody tr:last-child th.team-b'),
    bombTable?.innerHTML.slice(0, 160) || 'no table');
}

// --- I3. the team rounds won block (match 7): beside the round flow, the stored round wins per team ---
{
  const winTable = root.querySelector('section.team-rounds table.team-pair-table');
  const winHead = winTable ? [...winTable.querySelectorAll('thead th')].map((th) => text(th)) : [];
  const winRows = winTable ? [...winTable.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map((c) => text(c))) : [];
  check('team rounds won: a block headed Team team rounds won, the column Rounds won',
    JSON.stringify(winHead) === JSON.stringify(['Team', 'Rounds won']) && text(root.querySelector('section.team-rounds h2')) === 'Team rounds won', JSON.stringify(winHead));
  check('team rounds won: Alpha Squad 8, team_Charlie 6 (the stored team values, the round flow ends on the same score)',
    JSON.stringify(winRows) === JSON.stringify([['Alpha Squad', '8'], ['team_Charlie', '6']]), JSON.stringify(winRows));
  check('team rounds won: each team name carries its team colour class (team-a, team-b)',
    !!winTable?.querySelector('tbody tr:first-child th.team-a') && !!winTable?.querySelector('tbody tr:last-child th.team-b'),
    winTable?.innerHTML.slice(0, 160) || 'no table');
}

// --- J. the round flow (DESIGN 6.6) ---------------------------------------------------------------
console.log('J. round flow (match 7)');
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
const flowBox = root.querySelector('section.round-flow');
const figs = flowBox ? [...flowBox.querySelectorAll('figure.echart')] : [];
check('the round flow has one chart: the cumulative score (no kill-difference chart, R-KD)', figs.length === 1 && !flowBox.textContent.includes('Kill-death'), String(figs.length));
// The chart's table view carries the values the chart draws, one row per round.
for (const f of figs) f.querySelector('button.table-toggle').click();
await settle(4);
const tableOf = (f) => f.querySelector('table.values');
const cells = (t) => [...t.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map((td) => text(td)));
const heads = (t) => [...t.querySelectorAll('thead th')].map((th) => text(th));
const scoreT = figs[0] && tableOf(figs[0]);
const scoreWant = TEAM_CT_7.map((v, i) => [String(i + 1), String(v), String(TEAM_T_7[i])]);
// Team names: the clan name when recorded (Alpha Squad), else the synthesized team_<player> (team t: Charlie).
check('the score line has one point per round per team, from the stored rows (team names as headings)',
  !!scoreT && JSON.stringify(heads(scoreT)) === JSON.stringify(['Round', 'Alpha Squad', 'team_Charlie']) && JSON.stringify(cells(scoreT)) === JSON.stringify(scoreWant),
  scoreT ? JSON.stringify(cells(scoreT)) : 'no table');

// --- G. the registry ------------------------------------------------------------------------------------------
console.log('G. registry');
check('the rounds and details panels are Svelte builtins in builtins/match',
  existsSync(resolve(MATCH_DIR, 'MatchRounds.svelte')) && existsSync(resolve(MATCH_DIR, 'MatchDetails.svelte')));

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(failures === 0 && escaped.length === 0 ? 0 : 1);
