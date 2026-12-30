import { freshCache } from './copy-closure.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Match tab set. The tab set mounts through the real
// ComponentFrame with only its context (and the tab the URL owns). Its data is
// its own: the panels read the fixture below through the real read API.
//   (a) the tab bar renders every Match tab from the context alone;
//   (b) the Rounds tab renders its panels from the context;
//
// Run (from frontend/):  node test/match-tabs.dom.mjs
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
const cacheDir = freshCache('match-tabs');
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
const harnessBundle = bundle(resolve('test/match-tabs.harness.svelte'));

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
// Match 7: copied demo, one side switch, two voices. Match 8: external demo,
// no voice. Match 9: a match with rounds only (its picks are its own).
const ALPHA = '76561190000000001';
const CHARLIE = '76561190000000003';

// Round rows in the rounds query's column order (see match-rounds.dom.mjs): no duration
// (getRounds serves it) and no kill count (the Kills column is the round_counted_kills metric).
const rowsFor = (n) =>
  Array.from({ length: n }, (_, i) => [
    i + 1, i % 2 ? 't' : 'ct', 'Elimination', 30, 'A', '', '', ALPHA, 'Alpha', CHARLIE, 'Charlie', 100 * (i + 1), 100 * (i + 1) + 50,
  ]);
const ROUNDS = { 7: rowsFor(14), 9: rowsFor(15), 8: [] };
const FACTS = {
  7: ['Test Server', 64.0, 125742, 181793649, '2026-11-18 21:00:15.014365321 +0000 UTC', 'demoinfocs/v6', '/demos/de_mirage.dem.zst', 2],
  8: [null, null, null, null, null, '', '', 0],
  9: [null, null, null, null, null, '', '', 0],
};

function answer(sql) {
  const m = /\b(?:match_id|id) = (\d+)/.exec(sql);
  const matchId = m ? Number(m[1]) : NaN;
  if (/FROM rounds r/.test(sql)) {
    // The rows carry the duration the rounds query no longer selects (SQL_ROUNDS
    // takes it from getRounds): the query's columns are the row minus that field,
    // then winner_team (this fixture's rounds carry no stored team key).
    return { columns: [], rows: (ROUNDS[matchId] || []).map((r) => [r[0], r[1], r[2], ...r.slice(4), '']) };
  }
  if (/side_switches FROM matches/.test(sql)) return { columns: [], rows: [[1]] };
  if (/FROM matches WHERE id/.test(sql)) return { columns: [], rows: FACTS[matchId] ? [[...FACTS[matchId]]] : [] };
  if (/FROM player_stats/.test(sql)) return { columns: [], rows: [] };
  if (/FROM teams/.test(sql)) return { columns: [], rows: [] };
  return { err: 'the fixture does not answer: ' + sql };
}

const reads = {
  listMetrics: async () => [],
  getMetricValuesForMatch: async () => [],
  getMetricValuesForPlayer: async () => [],
  getMetricComputeState: async () => [],
  // The canonical round spans the Rounds tab joins onto its rows (see the
  // rounds query's fixture above): the duration field of each stored round row.
  getRounds: async (matchId) => (ROUNDS[matchId] || []).map((r) => ({ number: r[0], durationS: r[3] })),
  componentQuery: async (sql) => answer(sql),
};

// The match services the facts panel reads (the bindings stub answers them).
const MATCH_ROWS = {
  7: { id: 7, copyState: 'copied', size: 1048576 },
  8: { id: 8, copyState: 'external', size: 0 },
};
const VOICE = { 7: { hasVoice: true, playerCount: 3, keyFound: true }, 8: { hasVoice: false, playerCount: 0, keyFound: false } };
const evicted = [];
bindings.handlers.GetMatch = (id) => (MATCH_ROWS[id] ? { ...MATCH_ROWS[id] } : null);
bindings.handlers.GetVoicePresence = (id) => (VOICE[id] ? { ...VOICE[id] } : null);
bindings.handlers.EvictDemoCopy = (id) => {
  evicted.push(id);
  MATCH_ROWS[id] = { ...MATCH_ROWS[id], copyState: 'missing', size: 0 };
  return 1048576;
};

// --- helpers ----------------------------------------------------------------------------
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
// Mount the tab set with a context and the placement props (tab, when given).
const mountTabs = async ({ context, props = {} }) => {
  unmountAll();
  navCalls = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, {
    target,
    props: { context, props, reads, nav: (h) => navCalls.push(h) },
  });
  await settle(60);
  return target;
};

const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const tabTexts = (root) => [...root.querySelectorAll('nav.tabs button.tab')].map((b) => text(b));
// The table rows of the tab, not the team pair blocks' (table.team-pair-table on the Rounds tab).
const rowsOf = (root) => [...root.querySelectorAll('.tab-pane:not(.warm-hidden) table:not(.team-pair-table) tbody tr')];
const M7 = { matchId: 7, steamId: null, round: null };

// The view state is process-scoped: each section starts from a clean registry.
vs.resetViewState();

// --- (a) the tab bar from the context alone -------------------------------------------------
console.log('A. the tab bar renders every tab from the context alone');
let root = await mountTabs({ context: M7 });
check('the tab bar lists every Match tab, in route order', JSON.stringify(tabTexts(root)) === JSON.stringify([...router.MATCH_TABS]),
  JSON.stringify(tabTexts(root)));
check('the tab bar has 10 tabs (Weapons merged into Aim, CR3-070; Communication beside Aim), and no Heatmaps or Details tab (Heatmaps is folded into Positioning; Details is removed)',
  tabTexts(root).length === 10 && !tabTexts(root).includes('Weapons') && !tabTexts(root).includes('Heatmaps') && !tabTexts(root).includes('Details'), JSON.stringify(tabTexts(root)));
check('with no tab given, the Overview tab is the active one',
  root.querySelector('nav.tabs button.tab.active') && text(root.querySelector('nav.tabs button.tab.active')) === 'Overview');
// The Overview's top-player pile is the box, so its frame must draw none (the owner's
// "card pile on panel", 2026-12-11): BUILTIN_CHROME declares 'match-overview' bare and
// ChildFrame carries it through as the frame's class. The rosters panel beside it stays
// a panel — only the pile's frame opts out.
const ovFrame = root.querySelector('.match-overview')?.closest('.frame-panel');
check('the Overview top-player panel’s frame carries frame-chrome-bare (the pile is the box, not the frame)',
  !!ovFrame && ovFrame.classList.contains('frame-chrome-bare'),
  ovFrame ? ovFrame.className : 'no frame around .match-overview');
const rostFrame = root.querySelector('.roster-grid')?.closest('.frame-panel');
check('the Overview rosters panel keeps its panel box (only the pile opts out)',
  !!rostFrame && !rostFrame.classList.contains('frame-chrome-bare'),
  rostFrame ? rostFrame.className : 'no frame around .roster-grid');

// --- (b) the Rounds tab renders from the context --------------------------------
console.log('B. the Rounds tab renders its panels from the context');
root = await mountTabs({ context: M7, props: { tab: 'Rounds' } });
check('the Rounds tab shows the rounds of its match (14 rows)', rowsOf(root).length === 14, String(rowsOf(root).length));
check('the active tab is Rounds', text(root.querySelector('nav.tabs button.tab.active')) === 'Rounds');
// The round strip is off the Rounds tab (owner amendment to R12, 2026-11-30): the Rounds table
// already shows the same information, so no tab draws the strip. The Rounds pane opens on its
// sub-tabs, with no strip above them.
root = await mountTabs({ context: M7, props: { tab: 'Rounds' } });
const roundsPaneEl = root.querySelector('.tab-pane:not(.warm-hidden)');
check('the Rounds pane draws no round strip; its first item is the Rounds | Round grid sub-tabs',
  root.querySelectorAll('.round-strip').length === 0 && !!roundsPaneEl && roundsPaneEl.firstElementChild?.matches('.subtabs, [role="tablist"], .sub-tabs, nav') === true,
  `${root.querySelectorAll('.round-strip').length} strip / first=${roundsPaneEl?.firstElementChild?.className}`);

// --- (e) the Positioning tab's Heatmaps | Zones sub-tabs -------------------------------
console.log('E. the Positioning tab shows the Heatmaps and Zones sub-tabs, Heatmaps first (CR-071 inverted: the sub-tab is the heading)');
root = await mountTabs({ context: M7, props: { tab: 'Positioning' } });
const posPane = root.querySelector('.tab-pane:not(.warm-hidden)');
check('the Positioning tab is the active pane', !!posPane);
const posSubs = [...(posPane?.querySelectorAll('.subtabs [role="tab"]') || [])].map((b) => text(b));
check('the Positioning sub-tabs are Heatmaps and Zones, in that order',
  JSON.stringify(posSubs) === JSON.stringify([S.heatmaps.subTabHeatmaps, S.heatmaps.subTabZones]),
  JSON.stringify(posSubs));
check('the Heatmaps sub-tab is the one selected', text(posPane?.querySelector('.subtabs [role="tab"][aria-selected="true"]')) === S.heatmaps.subTabHeatmaps);
check('the zone table (.positioning-view) is gone', !root.querySelector('.positioning-view'));
const heatSub = root.querySelector('.tab-subpane[data-sub="heatmaps"]');
check('the Heatmaps card mounts in the Positioning pane, under the sub-tab bar (no card heading)',
  !!heatSub && !!heatSub.querySelector('.heat-view') && posPane.contains(heatSub) && !heatSub.querySelector('h2'),
  heatSub ? String(!!heatSub.querySelector('.heat-view')) : 'no heatmaps sub-pane');
check('the Heatmaps card is mounted once, and only in the Positioning tab', root.querySelectorAll('.heat-view').length === 1,
  String(root.querySelectorAll('.heat-view').length));
// The Zones sub-tab mounts the zone table (match-zones), and Heatmaps stays mounted (hidden).
const zonesTab = [...(posPane?.querySelectorAll('.subtabs [role="tab"]') || [])].find((b) => text(b) === S.heatmaps.subTabZones);
zonesTab?.click();
await new Promise((r) => setTimeout(r, 60));
check('the Zones sub-tab shows the match zone table and hides the heatmap card',
  !!root.querySelector('.match-zones') &&
    !!root.querySelector('.tab-subpane[data-sub="zones"]:not(.warm-hidden)') &&
    root.querySelectorAll('.heat-view').length === 1,
  String(!!root.querySelector('.match-zones')));

// --- (f) the Utility sub-tabs: summary, charts, log (the damage and blind charts share one sub-tab); summary is the default ---
console.log('F. the Utility sub-tabs run summary, charts, log, and the summary sub-tab is the default');
root = await mountTabs({ context: M7, props: { tab: 'Utility' } });
const utilSubs = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].map((b) => text(b));
check('the Utility sub-tabs are in the order summary, charts, log',
  JSON.stringify(utilSubs) === JSON.stringify([S.utility.panelSummary, S.utility.panelCharts, S.utility.panelLog]),
  JSON.stringify(utilSubs));
const utilSel = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Utility tab lands on the summary sub-tab',
  JSON.stringify(utilSel) === JSON.stringify([S.utility.panelSummary]), JSON.stringify(utilSel));
// The Charts sub-tab (owner ruling R-F) holds the damage and blind charts and the round strip, and no throw log.
const chartsTab = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].find((b) => text(b) === S.utility.panelCharts);
chartsTab?.click();
await new Promise((r) => setTimeout(r, 60));
const chartsSel = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Charts sub-tab is selected, and the throw log is not mounted under it',
  JSON.stringify(chartsSel) === JSON.stringify([S.utility.panelCharts]) && !root.querySelector('.tab-pane:not(.warm-hidden) .tab-subpane:not(.warm-hidden) .util-throwlog'),
  JSON.stringify(chartsSel));

// --- (g) the Economy sub-tabs: overview (the curve and the overview cards), rounds; overview is the default ---
console.log('G. the Economy sub-tabs run overview, rounds, and the overview sub-tab is the default');
root = await mountTabs({ context: M7, props: { tab: 'Economy' } });
const econSubs = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].map((b) => text(b));
check('the Economy sub-tabs are in the order Economy overview, Economy rounds',
  JSON.stringify(econSubs) === JSON.stringify([S.economy.panelOverview, S.economy.panelRounds]),
  JSON.stringify(econSubs));
const econSel = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Economy tab lands on the Economy overview sub-tab',
  JSON.stringify(econSel) === JSON.stringify([S.economy.panelOverview]), JSON.stringify(econSel));

// --- (h) the Aim sub-tabs: Encounters (the player table, the default) and Weapons (the per-weapon table) (CR-090) ---
console.log('H. the Aim sub-tabs run encounters and weapons, and encounters is the default');
root = await mountTabs({ context: M7, props: { tab: 'Aim' } });
const aimSubs = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].map((b) => text(b));
check('the Aim sub-tabs are in the order Encounters, Weapons',
  JSON.stringify(aimSubs) === JSON.stringify([S.match.aimSubEncounters, S.match.aimSubWeapons]), JSON.stringify(aimSubs));
check('the Aim tab lands on Encounters: the player aim table, and no per-weapon table',
  !!root.querySelector('.tab-pane:not(.warm-hidden) table.aim-table') && !root.querySelector('table.aim-weapon-table'));
const aimWeaponsTab = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].find((b) => text(b) === S.match.aimSubWeapons);
aimWeaponsTab?.click();
await new Promise((r) => setTimeout(r, 60));
// The harness has no metric catalog, so the Weapons pane's data is not read here: its sub-tab is selected and the Encounters table is gone.
const aimSel = [...root.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Weapons sub-tab is selected in the same pane, and the Encounters table is gone',
  JSON.stringify(aimSel) === JSON.stringify([S.match.aimSubWeapons]) && ![...root.querySelectorAll('table.aim-table')].some((t) => !t.closest('.warm-hidden')), JSON.stringify(aimSel));

// --- (i) the sub-tab rides the URL: a pick writes the hash, and a URL sub-tab selects its sub-tab ---
console.log('I. a sub-tab pick writes the hash (replaceState), and a URL sub-tab (aim/weapons) selects its sub-tab');
const selectedSubs = (r) => [...r.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"][aria-selected="true"]')].map((b) => text(b));
const subTabNamed = (r, label) => [...r.querySelectorAll('.tab-pane:not(.warm-hidden) [role="tab"]')].find((b) => text(b) === label);
window.history.replaceState(null, '', '#/match/7/aim');
root = await mountTabs({ context: M7, props: { tab: 'Aim' } });
subTabNamed(root, S.match.aimSubWeapons)?.click();
await settle(20);
check('picking Weapons writes #/match/7/aim/weapons into the hash',
  window.location.hash === '#/match/7/aim/weapons', window.location.hash);
check('picking Weapons selects it in the pane', JSON.stringify(selectedSubs(root)) === JSON.stringify([S.match.aimSubWeapons]), JSON.stringify(selectedSubs(root)));
check('the pick is no navigation (no nav call)', navCalls.length === 0, JSON.stringify(navCalls));
window.history.replaceState(null, '', '#/match/7/rounds');
root = await mountTabs({ context: M7, props: { tab: 'Rounds' } });
subTabNamed(root, S.match.roundGridHeading)?.click();
await settle(20);
check('picking the Round grid sub-tab keeps the URL form and writes #/match/7/rounds/grid',
  window.location.hash === '#/match/7/rounds/grid', window.location.hash);
window.history.replaceState(null, '', '#/match/7/aim/weapons');
root = await mountTabs({ context: M7, props: { tab: 'Aim', sub: 'weapons' } });
check('loading aim/weapons selects the Weapons sub-tab',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.match.aimSubWeapons]), JSON.stringify(selectedSubs(root)));
vs.resetViewState();
root = await mountTabs({ context: M7, props: { tab: 'Aim', sub: 'nope' } });
check('an unknown URL sub-tab falls back to Encounters',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.match.aimSubEncounters]), JSON.stringify(selectedSubs(root)));

// --- (m) a pick off a chart link drops the link's query and fires a hashchange (App's route follows the hash) ---
vs.resetViewState();
console.log('M. a sub-tab pick off a chart link drops the old kinds/round, and fires a hashchange (App route follows)');
window.history.replaceState(null, '', '#/match/7/utility/log?kinds=he,molotov&round=5');
let hashChanges = 0;
const onHashChange = () => { hashChanges += 1; };
window.addEventListener('hashchange', onHashChange);
root = await mountTabs({ context: M7, props: { tab: 'Utility', sub: 'log', utilKinds: 'he,molotov', expandUtilRound: 5 } });
subTabNamed(root, S.utility.panelCharts)?.click();
await settle(20);
check('picking Charts drops the log link query: #/match/7/utility/charts', window.location.hash === '#/match/7/utility/charts', window.location.hash);
check('the pick fires a hashchange, so the app route follows the hash', hashChanges > 0, String(hashChanges));
window.removeEventListener('hashchange', onHashChange);

// --- (l) each tab remembers its own sub-tab: a pick holds when the tab is left and returned to; a URL sub-tab wins ---
vs.resetViewState();
console.log('L. each tab remembers its own sub-tab across a tab switch; a URL sub-tab wins over the remembered one');
window.history.replaceState(null, '', '#/match/7/combat');
root = await mountTabs({ context: M7, props: { tab: 'Combat' } });
subTabNamed(root, S.combat.tradesHeading)?.click();
await settle(20);
check('the Trades pick is written into the hash', window.location.hash === '#/match/7/combat/trades', window.location.hash);
window.history.replaceState(null, '', '#/match/7/economy');
root = await mountTabs({ context: M7, props: { tab: 'Economy' } });
check('the Economy tab shows its own first sub-tab (no memory of Combat)',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.economy.panelOverview]), JSON.stringify(selectedSubs(root)));
window.history.replaceState(null, '', '#/match/7/combat');
root = await mountTabs({ context: M7, props: { tab: 'Combat' } });
check('returning to Combat with no sub in the URL shows the remembered Trades',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.combat.tradesHeading]), JSON.stringify(selectedSubs(root)));
check('the remembered sub-tab is written back into the hash', window.location.hash === '#/match/7/combat/trades', window.location.hash);
window.history.replaceState(null, '', '#/match/7/combat/clutches');
root = await mountTabs({ context: M7, props: { tab: 'Combat', sub: 'clutches' } });
check('a URL sub-tab wins over the remembered one (Clutches, not Trades)',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.combat.clutchesHeading]), JSON.stringify(selectedSubs(root)));
subTabNamed(root, S.combat.tradesHeading)?.click();
await settle(20);
check('a pick after arriving on a URL sub-tab shows the picked one',
  JSON.stringify(selectedSubs(root)) === JSON.stringify([S.combat.tradesHeading]), JSON.stringify(selectedSubs(root)));
window.history.replaceState(null, '', '#/library');

// --- (j) the pre-mount: the other tabs mount hidden, one per step, after the overview ---
console.log('J. the other tabs pre-mount hidden, one per step after the overview; unmount stops the stagger');
window.history.replaceState(null, '', '#/library');
let readCalls = 0;
const countingReads = { ...reads, componentQuery: (...a) => { readCalls++; return reads.componentQuery(...a); } };
const mountCounting = () => {
  unmountAll();
  navCalls = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, { target, props: { context: M7, props: {}, reads: countingReads, nav: (h) => navCalls.push(h) } });
  return target;
};
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
{
  mountCounting();
  const firstSeen = new Map();
  const t0 = Date.now();
  for (let i = 0; i < 300; i++) {
    await pause(15);
    for (const pane of target.querySelectorAll('.tab-pane[data-tab]')) {
      if (!firstSeen.has(pane.dataset.tab)) firstSeen.set(pane.dataset.tab, Date.now() - t0);
    }
  }
  const order = [...firstSeen.entries()].sort((a, b) => a[1] - b[1]);
  check('the overview mounts first, and then every other Match tab, in route order',
    JSON.stringify(order.map((e) => e[0])) === JSON.stringify([...router.MATCH_TABS]),
    JSON.stringify(order.map((e) => e[0])));
  const gaps = order.slice(1).map((e, k) => e[1] - order[k][1]);
  check('each tab appears after the previous one, one per adaptive step (lib/warm.js)',
    gaps.length === 9 && gaps.every((g) => g >= 0), JSON.stringify(gaps));
  const panes = [...target.querySelectorAll('.tab-pane[data-tab]')];
  const hidden = panes.filter((p) => p.dataset.tab !== 'Overview');
  check('the non-overview tab panels are present in the DOM and hidden with warm-hidden, not display: none',
    hidden.length === 9 && hidden.every((p) => p.classList.contains('warm-hidden') && p.style.display !== 'none'),
    hidden.map((p) => p.dataset.tab + ':' + p.className).join(' | '));
  check('no hidden panel sits inside a display: none ancestor (its charts keep their width)',
    hidden.every((p) => !p.closest('[style*="display: none"]')));
  const overviewPane = target.querySelector('.tab-pane[data-tab="Overview"]');
  check('the active tab (Overview) is visible, and it is the only visible pane',
    !!overviewPane && !overviewPane.classList.contains('warm-hidden') && panes.filter((p) => !p.classList.contains('warm-hidden')).length === 1);
  check('the pre-mount reads the data (the reads ran)', readCalls > 0, String(readCalls));
}
// The stagger stops on unmount: a view unmounted mid-stagger mounts nothing more.
{
  mountCounting();
  await pause(330);
  const mountedAtUnmount = target.querySelectorAll('.tab-pane[data-tab]').length;
  unmountAll();
  const readsAtUnmount = readCalls;
  await pause(600);
  check('an unmount mid-stagger stops the timers: no tab mounts and no read runs after it',
    mountedAtUnmount < 9 && readCalls === readsAtUnmount, `mounted ${mountedAtUnmount} at unmount, reads ${readsAtUnmount} -> ${readCalls}`);
}

// --- K. the sub-tab pre-mount: each sub-tab panel not shown mounts hidden after its tab, one per sub step ---
vs.resetViewState();
console.log('K. the sub-tab panels pre-mount hidden after their tab, one per the adaptive warm gap; the shown sub-tab is unchanged');
{
  const TAB_NAME = { rounds: router.MATCH_TABS[2], economy: router.MATCH_TABS[3], combat: router.MATCH_TABS[4], utility: router.MATCH_TABS[5], positioning: router.MATCH_TABS[6], aim: router.MATCH_TABS[7] };
  mountCounting();
  const firstSeen = new Map();
  const t0 = Date.now();
  for (let i = 0; i < 400; i++) {
    await pause(10);
    for (const p of target.querySelectorAll('.tab-subpane[data-sub]')) {
      const key = `${p.closest('[data-tab]').dataset.tab}/${p.dataset.sub}`;
      if (!firstSeen.has(key)) firstSeen.set(key, Date.now() - t0);
    }
  }
  // The sub-tab panels that are not a tab's shown one (the shown one mounts with its tab).
  const EXTRA = [
    `${TAB_NAME.rounds}/grid`, `${TAB_NAME.economy}/rounds`,
    `${TAB_NAME.combat}/openings`, `${TAB_NAME.combat}/trades`, `${TAB_NAME.combat}/duels`, `${TAB_NAME.combat}/clutches`,
    `${TAB_NAME.utility}/charts`, `${TAB_NAME.utility}/log`, `${TAB_NAME.positioning}/zones`, `${TAB_NAME.aim}/weapons`,
  ];
  check('every sub-tab panel not shown is pre-mounted (10 panels)',
    EXTRA.every((k) => firstSeen.has(k)), [...firstSeen.keys()].join(' '));
  const order = EXTRA.map((k) => [k, firstSeen.get(k)]).sort((a, b) => a[1] - b[1]);
  const gaps = order.slice(1).map((e, k) => e[1] - order[k][1]);
  check('the pre-mounted sub-tab panels appear in order, one per adaptive step (lib/warm.js)',
    gaps.length === EXTRA.length - 1 && gaps.every((g) => g >= 0), JSON.stringify(gaps));
  const shownSub = [...target.querySelectorAll('.tab-pane:not(.warm-hidden) .tab-subpane[data-sub]:not(.warm-hidden)')].map((p) => p.dataset.sub);
  check('the shown sub-tab of the visible tab is the only visible sub-tab panel (Overview has none)',
    shownSub.length === 0, shownSub.join(','));
}

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(0);
