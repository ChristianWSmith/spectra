import { freshCache } from './copy-closure.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Communication tab of each of the three views: the Match tab set (its
// Communication tab), the Profile view's communication tab and the Map panel's communication tab.
// Each mounts through the real ComponentFrame; its data is the fixture below, read through the real
// read API (listMetrics, the stored values, the match_voice and roster queries).
//   (a) Match: per-player rows by team; a true 0 and no data; the absent and unknown sentences;
//       pre-mounted behind Overview; its state survives leaving and returning;
//   (b) Profile: the card pile, its basis line, and the scope controls do not reach it;
//   (c) Map: the card pile and its basis; the tab is not pre-mounted and its pick is kept.
//
// Run (from frontend/):  node test/comms-tabs.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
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
// The Heatmaps card sizes its map with a ResizeObserver, which jsdom lacks (a no-op here: no layout).
if (!globalThis.ResizeObserver) globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

const escaped = [];
process.on('uncaughtException', (e) => {
  escaped.push('uncaught: ' + (e && e.message));
  console.log('UNCAUGHT ' + (e && e.message));
});
process.on('unhandledRejection', (e) => {
  escaped.push('rejection: ' + (e && e.message));
  console.log('UNCAUGHT rejection ' + (e && e.message));
});

// --- bundling (as match-rounds.dom.mjs) -----------------------------------------
// Static and dynamic relative imports both go to one bundled instance per file,
// so the registry's helper imports and this driver share state (viewstate).
const cacheDir = freshCache('comms-tabs');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map();
let seq = 0;
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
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
const harnessBundle = bundle(resolve('test/comms-tabs.harness.svelte'));

const { mount, unmount, flushSync } = await import('svelte');
const router = await import(pathToFileURL(bundle(resolve('src/lib/router.js'))).href);
const vs = await import(pathToFileURL(bundle(resolve('src/lib/viewstate.svelte.js'))).href);
const S = await import(pathToFileURL(bundle(resolve('src/lib/strings/index.js'))).href);
const bindings = await import(stub('bindings.mjs'));
// The helper surface resolves to its bundled copy (which re-exports the bundled services), so the
// built-ins' reads reach the driver's script.
const runtime = await import(pathToFileURL(bundle(resolve('src/lib/componentruntime/compile.js'))).href);
runtime.provideHelperModule('src/lib/builtinhelpers.js', await import(pathToFileURL(bundle(resolve('src/lib/builtinhelpers.js'))).href));
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;

// --- the fixture ----------------------------------------------------------------------
// Match 7: a readable match (voice present) with two CT players and one T player. Bravo has no
// stored row (no data); Charlie spoke 0 seconds (a true zero). Match 8: voice absent. Match 10:
// encrypted voice with no key (unknown). Steam ids are fixtures.
const ALPHA = '76561190000000001';
const BRAVO = '76561190000000002';
const CHARLIE = '76561190000000003';
const MAP = 'de_mirage';
const VOICE_STATUS = { 7: 'present', 8: 'absent', 10: 'unknown' };
const ROSTER = [
  [ALPHA, 'Alpha', 'ct', 0],
  [BRAVO, 'Bravo', 'ct', 0],
  [CHARLIE, 'Charlie', 't', 0],
];
const TEAMS = [['ct', 'Blue'], ['t', 'Red']];

// The metric catalog: the builtin communication measures, by scope, with their formats and titles.
const DEFS = [];
let nextId = 1;
const def = (name, scope, format, title, shortName = '') => DEFS.push({ id: nextId++, name, scope, format, title, shortName, doc: `Doc of ${name}` });
for (const [n, f, t, s] of [
  ['match_comm_talk_seconds', 'float1', 'Match talk time', 'TALK'],
  ['match_comm_freeze_talk_seconds', 'float1', 'Freeze-time talk', 'FRZ TALK'],
  ['match_comm_after_death_talk_seconds', 'float1', 'After-death talk', 'DEAD TALK'],
  ['match_comm_talk_per_round', 'float2', 'Talk time per round', 'TALK/RD'],
  ['match_comm_talk_per_round_ct', 'float2', 'Talk time per CT round'],
  ['match_comm_talk_per_round_t', 'float2', 'Talk time per T round'],
  ['match_comm_share_of_team_talk', 'percent', 'Share of team talk', 'SHARE'],
  ['match_comm_callouts', 'int', 'Match call-outs', 'CALLS'],
  ['match_comm_callouts_per_round', 'float2', 'Call-outs per round', 'CALLS/RD'],
  ['match_comm_callout_seconds', 'float1', 'Call-out length', 'CALL LEN'],
  ['match_comm_talk_over_teammates', 'percent', 'Talking over teammates', 'OVER %'],
]) def(n, 'match', f, t, s);
for (const [n, f, t] of [
  ['career_comm_talk_per_round', 'float2', 'Talk time per round'],
  ['career_comm_talk_per_round_ct', 'float2', 'Talk time per CT round'],
  ['career_comm_talk_per_round_t', 'float2', 'Talk time per T round'],
  ['career_comm_freeze_talk_per_round', 'float2', 'Freeze-time talk per round'],
  ['career_comm_after_death_talk_per_round', 'float2', 'After-death talk per round'],
  ['career_comm_share_of_team_talk', 'percent', 'Share of team talk'],
  ['career_comm_callouts_per_round', 'float2', 'Call-outs per round'],
  ['career_comm_callout_seconds', 'float1', 'Call-out length'],
  ['career_comm_talk_over_teammates', 'percent', 'Talking over teammates'],
  ['career_comm_readable_matches', 'int', 'Matches with readable voice'],
  ['career_matches', 'int', 'Matches'],
]) def(n, 'profile', f, t);
for (const [n, f, t] of [
  ['map_comm_talk_per_round', 'float2', 'Talk time per round'],
  ['map_comm_talk_per_round_ct', 'float2', 'Talk time per CT round'],
  ['map_comm_talk_per_round_t', 'float2', 'Talk time per T round'],
  ['map_comm_freeze_talk_per_round', 'float2', 'Freeze-time talk per round'],
  ['map_comm_after_death_talk_per_round', 'float2', 'After-death talk per round'],
  ['map_comm_callouts_per_round', 'float2', 'Call-outs per round'],
  ['map_comm_callout_seconds', 'float1', 'Call-out length'],
  ['map_comm_talk_over_teammates', 'percent', 'Talking over teammates'],
  ['map_comm_readable_matches', 'int', 'Matches with readable voice'],
  ['map_matches', 'int', 'Matches'],
]) def(n, 'map', f, t);
const idOf = (name) => DEFS.find((d) => d.name === name).id;
const val = (name, subjectKey, value) => ({ metricId: idOf(name), subjectKey, dim: '', value, valueKey: '', rowJson: '' });

// Match 7, per player. Alpha has every measure; Charlie is a true zero on talk and no data on the
// call-out length (no call-out); Bravo has no row at all (no data).
const MATCH_VALUES = {
  7: [
    val('match_comm_talk_seconds', ALPHA, 12.5), val('match_comm_freeze_talk_seconds', ALPHA, 1.5), val('match_comm_after_death_talk_seconds', ALPHA, 0.7), val('match_comm_talk_per_round', ALPHA, 0.9), val('match_comm_talk_per_round_ct', ALPHA, 1.0),
    val('match_comm_talk_per_round_t', ALPHA, 0.8), val('match_comm_share_of_team_talk', ALPHA, 0.4), val('match_comm_callouts', ALPHA, 6),
    val('match_comm_callouts_per_round', ALPHA, 0.4), val('match_comm_callout_seconds', ALPHA, 2.1), val('match_comm_talk_over_teammates', ALPHA, 0.5),
    val('match_comm_talk_seconds', CHARLIE, 0), val('match_comm_freeze_talk_seconds', CHARLIE, 0), val('match_comm_after_death_talk_seconds', CHARLIE, 0), val('match_comm_talk_per_round', CHARLIE, 0), val('match_comm_talk_per_round_t', CHARLIE, 0),
    val('match_comm_share_of_team_talk', CHARLIE, 0), val('match_comm_callouts', CHARLIE, 0), val('match_comm_callouts_per_round', CHARLIE, 0),
  ],
};
const PLAYER_VALUES = {
  [ALPHA]: [
    val('career_comm_talk_per_round', ALPHA, 0.9), val('career_comm_talk_per_round_ct', ALPHA, 1.0), val('career_comm_talk_per_round_t', ALPHA, 0.8),
    val('career_comm_freeze_talk_per_round', ALPHA, 0.2), val('career_comm_after_death_talk_per_round', ALPHA, 0.1),
    val('career_comm_share_of_team_talk', ALPHA, 0.4), val('career_comm_callouts_per_round', ALPHA, 0.4), val('career_comm_callout_seconds', ALPHA, 2.1),
    val('career_comm_talk_over_teammates', ALPHA, 0.5), val('career_comm_readable_matches', ALPHA, 2), val('career_matches', ALPHA, 3),
  ],
};
const MAP_VALUES = {
  [MAP]: [
    val('map_comm_talk_per_round', '', 0.7), val('map_comm_talk_per_round_ct', '', 0.8), val('map_comm_talk_per_round_t', '', 0.6),
    val('map_comm_freeze_talk_per_round', '', 0.25), val('map_comm_after_death_talk_per_round', '', 0.15),
    val('map_comm_callouts_per_round', '', 0.3), val('map_comm_callout_seconds', '', 2.4), val('map_comm_talk_over_teammates', '', 0.33),
    val('map_comm_readable_matches', '', 3), val('map_matches', '', 5),
  ],
};

function answer(sql) {
  const m = /\bmatch_id = (\d+)/.exec(sql);
  const matchId = m ? Number(m[1]) : NaN;
  if (/FROM match_voice/.test(sql)) return { columns: [], rows: VOICE_STATUS[matchId] ? [[VOICE_STATUS[matchId]]] : [] };
  if (/FROM player_stats ps/.test(sql)) return { columns: [], rows: ROSTER };
  if (/FROM teams/.test(sql)) return { columns: [], rows: TEAMS };
  return { columns: [], rows: [] };
}

// The reads the frame serves: the catalog, the stored values (by unit), no compute states, and the
// query answers. A value is served only for the ids asked.
const pick = (rows, ids) => (rows || []).filter((v) => ids.includes(v.metricId));
const reads = {
  listMetrics: async () => DEFS.map((d) => ({ ...d })),
  getMetricValuesForMatch: async (matchId, ids) => pick(MATCH_VALUES[matchId], ids),
  getMetricValuesForPlayer: async (steam, ids) => pick(PLAYER_VALUES[steam], ids),
  getMetricValuesForMap: async (map, ids) => pick(MAP_VALUES[map], ids),
  getMetricStates: async () => [],
  getMetricComputeState: async () => [],
  getRounds: async () => [],
  onMetricDone: () => () => {},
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
const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const tabButton = (root, label) => [...root.querySelectorAll('button')].find((b) => text(b) === label);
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
let instance = null;
let navCalls = [];
const unmountAll = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};
// Mount one surface: which ('match' | 'profile' | 'map') with its context and placement props.
const mountSurface = async ({ which, context, props = {} }) => {
  unmountAll();
  navCalls = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, {
    target,
    props: { which, context, props, reads, nav: (h) => navCalls.push(h) },
  });
  await settle(12);
  return target;
};

// The Match tab set, the Communication tab's pane and its tables.
const commsPane = (root) => root.querySelector('.tab-pane[data-tab="Communication"]');
const commsTables = (root) => [...root.querySelectorAll('.tab-pane:not(.warm-hidden)[data-tab="Communication"] table.comms-table')];
const cellsOf = (row) => [...row.querySelectorAll('td')].map((td) => text(td));

// --- (a) Match -------------------------------------------------------------------------------
console.log('A. Match: the Communication tab');
let root = await mountSurface({ which: 'match', context: { matchId: 7, steamId: null, round: null }, props: { tab: 'Overview' } });
for (let i = 0; i < 200 && !commsPane(root); i++) await settle(1);
const pane = commsPane(root);
check('the Communication pane is pre-mounted behind the Overview tab (warm-hidden, not shown)',
  !!pane && pane.classList.contains('warm-hidden'), pane ? pane.className : 'no pane');
check('the Communication tab is the tab after Aim and before Reports', JSON.stringify([...root.querySelectorAll('nav.tabs button.tab')].map((b) => text(b)).slice(7, 10)) === JSON.stringify(['Aim', 'Communication', 'Reports']));

root = await mountSurface({ which: 'match', context: { matchId: 7, steamId: null, round: null }, props: { tab: 'Communication' } });
const tables = commsTables(root);
const blocks = tables[0] ? [...tables[0].querySelectorAll('tbody.team-block')] : [];
check('a readable match shows one table with a block per team (CT, then T)', tables.length === 1 && blocks.length === 2, JSON.stringify([tables.length, blocks.length]));
const ctRows = blocks[0] ? [...blocks[0].querySelectorAll('tr:not(.team-head)')] : [];
const tRows = blocks[1] ? [...blocks[1].querySelectorAll('tr:not(.team-head)')] : [];
check('the CT block has a row per CT player (Alpha, Bravo), the T block one for Charlie',
  ctRows.length === 2 && tRows.length === 1 && text(ctRows[0].querySelector('td')) === 'Alpha' && text(ctRows[1].querySelector('td')) === 'Bravo' && text(tRows[0].querySelector('td')) === 'Charlie',
  JSON.stringify([ctRows.length, tRows.length]));
check('each team block is headed by its team name', text(blocks[0]?.querySelector('.team-head')) === 'Blue' && text(blocks[1]?.querySelector('.team-head')) === 'Red');
const alpha = ctRows[0] ? cellsOf(ctRows[0]) : [];
check('a stored value shows as its catalog format (talk time 12.5 seconds)', alpha[1] === '12.5', JSON.stringify(alpha));
const charlie = tRows[0] ? cellsOf(tRows[0]) : [];
check('a true 0 shows as 0, not as no data (talk time 0.0)', charlie[1] === '0.0', JSON.stringify(charlie));
check('a player with no stored row is no data (an empty cell, the no-data dot)', !!ctRows[1] && cellsOf(ctRows[1])[1] === '' && !!ctRows[1].querySelectorAll('td')[1]?.querySelector('*'),
  ctRows[1] ? JSON.stringify(cellsOf(ctRows[1])) : 'no row');
check('Charlie has no call-out length (no call-outs): an empty cell, not a zero', charlie[10] === '', JSON.stringify(charlie));
check('the freeze-time and after-death columns show the stored seconds (Alpha 1.5 and 0.7, Charlie a true 0.0)', alpha[2] === '1.5' && alpha[3] === '0.7' && charlie[2] === '0.0' && charlie[3] === '0.0', JSON.stringify([alpha, charlie]));

root = await mountSurface({ which: 'match', context: { matchId: 8, steamId: null, round: null }, props: { tab: 'Communication' } });
check('an absent match has no table and says that no voice was recorded',
  commsTables(root).length === 0 && text(root).includes(S.match.commVoiceAbsent), text(commsPane(root)).slice(0, 80));
root = await mountSurface({ which: 'match', context: { matchId: 10, steamId: null, round: null }, props: { tab: 'Communication' } });
check('an unknown match (encrypted voice, no key) has no table and says the voice cannot be read',
  commsTables(root).length === 0 && text(root).includes(S.match.commVoiceUnknown) && !text(root).includes(S.match.commVoiceAbsent),
  text(commsPane(root)).slice(0, 80));
root = await mountSurface({ which: 'match', context: { matchId: 11, steamId: null, round: null }, props: { tab: 'Communication' } });
check('a match whose voice status is not stored yet is pending: no table and neither sentence',
  commsTables(root).length === 0 && !!commsPane(root)?.querySelector('.comms-view p.muted > *') &&
    !text(root).includes(S.match.commVoiceAbsent) && !text(root).includes(S.match.commVoiceUnknown),
  text(commsPane(root)).slice(0, 80));

// The state survives leaving and returning: the same table nodes after Overview and back.
root = await mountSurface({ which: 'match', context: { matchId: 7, steamId: null, round: null }, props: { tab: 'Communication' } });
const before = commsTables(root)[0];
tabButton(root, 'Overview')?.click();
await settle(4);
tabButton(root, 'Communication')?.click();
await settle(4);
check('the Communication table survives leaving for Overview and coming back (the same nodes)',
  !!before && commsTables(root)[0] === before, '');

// --- (b) Profile -------------------------------------------------------------------------------
console.log('B. Profile: the Communication tab');
const SCOPE_ALL = { window: '30', map: 'all', side: 'all', baseline: 'all_other' };
root = await mountSurface({ which: 'profile', context: { matchId: null, steamId: ALPHA, round: null }, props: { tab: 'communication', scope: SCOPE_ALL } });
const cardsOf = (r) => [...r.querySelectorAll('.prof-comms-cards > *')].map((c) => text(c));
let cards = cardsOf(root);
check('the Communication card pile holds the nine career cards', cards.length === 9, String(cards.length));
check('the basis line reads N of M matches with readable voice', text(root.querySelector('.prof-comms')).startsWith('2 of 3 matches with readable voice'),
  text(root.querySelector('.prof-comms')).slice(0, 80));
const cardOf = (prefix) => cards.find((c) => c.startsWith(prefix)) ?? '';
check('the career share and over-teammates cards read the stored fraction as a percent (40%, 50%), once',
  /\b40(\.0)?%/.test(cardOf('Share of team talk')) && !/4000/.test(cardOf('Share of team talk')) && /\b50(\.0)?%/.test(cardOf('Talking over teammates')) && !/5000/.test(cardOf('Talking over teammates')),
  JSON.stringify([cardOf('Share of team talk'), cardOf('Talking over teammates')]));
check('the CT and T talk cards are both shown, beside the combined one', cards.some((c) => c.startsWith('Talk time per CT round')) && cards.some((c) => c.startsWith('Talk time per T round')));
const basisAll = text(root.querySelector('.prof-comms'));
const scopedRoot = await mountSurface({ which: 'profile', context: { matchId: null, steamId: ALPHA, round: null }, props: { tab: 'communication', scope: { window: '5', map: 'de_mirage', side: 'ct', baseline: 'all_other' } } });
check('a narrowed scope (window, map, side) does not change the all-time cards or the basis',
  JSON.stringify(cardsOf(scopedRoot)) === JSON.stringify(cards) && text(scopedRoot.querySelector('.prof-comms')) === basisAll,
  JSON.stringify(cardsOf(scopedRoot)).slice(0, 120));

// --- (c) Map -------------------------------------------------------------------------------------
console.log('C. Map: the Communication tab');
vs.resetViewState();
root = await mountSurface({ which: 'map', context: { mapName: MAP } });
await settle(60);
check('the map premount walk mounts the Communication tab hidden (warm-hidden, not display: none)',
  !!root.querySelector('.map-comms') && !!root.querySelector('.map-comms').closest('.tab-pane.warm-hidden'));
vs.remember(vs.mapKey('tabs', MAP), { tab: 'communication' });
root = await mountSurface({ which: 'map', context: { mapName: MAP } });
check('the Communication tab shows the map card pile (eight cards)', root.querySelectorAll('.map-comms-cards > *').length === 8,
  String(root.querySelectorAll('.map-comms-cards > *').length));
check('the map basis reads N of M matches on this map with readable voice',
  text(root.querySelector('.map-comms')).startsWith('3 of 5 matches on this map with readable voice'), text(root.querySelector('.map-comms')).slice(0, 80));
tabButton(root, S.maps.tabOverview)?.click();
await settle(4);
tabButton(root, S.maps.tabCommunication)?.click();
await settle(4);
check('the map pick survives leaving the tab and coming back', !!root.querySelector('.map-comms'));

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(0);
