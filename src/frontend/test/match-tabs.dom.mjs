import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Match tab set. The tab set mounts through the real
// ComponentFrame with only its context (and the tab the URL owns). Its data is
// its own: the panels read the fixture below through the real read API, and the
// facts panel reads the match services through the bindings stub.
//   (a) the tab bar renders every Match tab from the context alone;
//   (b) the Rounds and Details tabs render their panels from the context;
//   (d) the Details facts (stored facts, voice, demo copy and Free copy) read
//       the same as before, for a copied, an external and an unvoiced match.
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
const cacheDir = join('node_modules', '.cache', 'spectra-dom-tests', 'match-tabs');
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

// Round rows in the rounds query's column order (see match-rounds.dom.mjs).
const rowsFor = (n) =>
  Array.from({ length: n }, (_, i) => [
    i + 1, i % 2 ? 't' : 'ct', 'Elimination', 30, 'A', '', '', ALPHA, 'Alpha', CHARLIE, 'Charlie', 1, 100 * (i + 1), 100 * (i + 1) + 50,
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
  if (/FROM rounds r/.test(sql)) return { columns: [], rows: (ROUNDS[matchId] || []).map((r) => [...r]) };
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
const rowsOf = (root) => [...root.querySelectorAll('table:not(.team-pair-table) tbody tr')];
const M7 = { matchId: 7, steamId: null, round: null };

// The view state is process-scoped: each section starts from a clean registry.
vs.resetViewState();

// --- (a) the tab bar from the context alone -------------------------------------------------
console.log('A. the tab bar renders every tab from the context alone');
let root = await mountTabs({ context: M7 });
check('the tab bar lists every Match tab, in route order', JSON.stringify(tabTexts(root)) === JSON.stringify([...router.MATCH_TABS]),
  JSON.stringify(tabTexts(root)));
check('the tab bar has 12 tabs, and no Heatmaps tab (it is folded into Positioning)',
  tabTexts(root).length === 12 && !tabTexts(root).includes('Heatmaps'), JSON.stringify(tabTexts(root)));
check('with no tab given, the Overview tab is the active one',
  root.querySelector('nav.tabs button.tab.active') && text(root.querySelector('nav.tabs button.tab.active')) === 'Overview');

// --- (b) the Rounds and Details tabs render from the context --------------------------------
console.log('B. the Rounds and Details tabs render their panels from the context');
root = await mountTabs({ context: M7, props: { tab: 'Rounds' } });
check('the Rounds tab shows the rounds of its match (14 rows)', rowsOf(root).length === 14, String(rowsOf(root).length));
check('the active tab is Rounds', text(root.querySelector('nav.tabs button.tab.active')) === 'Rounds');
// The round strip is off the Rounds tab (owner amendment to R12, 2026-11-30): the Rounds table
// already shows the same information, so no tab draws the strip. The Rounds pane opens on its
// sub-tabs, with no strip above them.
root = await mountTabs({ context: M7, props: { tab: 'Rounds' } });
const roundsPaneEl = root.querySelector('.tab-pane:not([style*="none"])');
check('the Rounds pane draws no round strip; its first item is the Rounds | Round grid sub-tabs',
  root.querySelectorAll('.round-strip').length === 0 && !!roundsPaneEl && roundsPaneEl.firstElementChild?.matches('.subtabs, [role="tablist"], .sub-tabs, nav') === true,
  `${root.querySelectorAll('.round-strip').length} strip / first=${roundsPaneEl?.firstElementChild?.className}`);

// --- (d) the Details facts ----------------------------------------------------------------------------
console.log('D. details: stored facts, voice and demo copy (matches 7 and 8)');
root = await mountTabs({ context: M7, props: { tab: 'Details' } });
const facts = [...root.querySelectorAll('dl.facts > div')].map((d) => [text(d.querySelector('dt')), text(d.querySelector('dd'))]);
check('the key facts render (server, tickrate, size, source); imported, parser and warnings sit in Import details only',
  facts.length === 7 && facts[0][1] === 'Test Server' && facts[1][1] === '64.0 Hz' && facts[3][1] === '173.4 MB' && facts[4][1] === '/demos/de_mirage.dem.zst',
  JSON.stringify(facts));
const voiceRow = facts.find((f) => f[0] === S.match.factVoice);
check('voice: a recorded match names its players', !!voiceRow && voiceRow[1] === S.fill(S.match.voiceRecordedBadge, { n: 3 }), JSON.stringify(voiceRow));
const copyRow = root.querySelectorAll('dl.facts')[0].lastElementChild;
check('demo copy: a copied demo shows its size and the Free copy button',
  text(copyRow.querySelector('dd span')) === `${S.match.copyPrefix} 1.0 MB` && text(copyRow.querySelector('dd button')) === S.match.freeCopy,
  text(copyRow));
const freeBtn = copyRow.querySelector('dd button');
click(freeBtn);
await settle(8);
check('Free copy frees match 7’s copy through the service', evicted.length === 1 && evicted[0] === 7, JSON.stringify(evicted));
const copyAfter = root.querySelectorAll('dl.facts')[0].lastElementChild.querySelector('dd');
check('after Free copy the state line re-derives: the demo is missing', text(copyAfter) === S.match.copyMissing, text(copyAfter));

root = await mountTabs({ context: { matchId: 8, steamId: null, round: null }, props: { tab: 'Details' } });
const voice8 = [...root.querySelectorAll('dl.facts > div')].find((d) => text(d.querySelector('dt')) === S.match.factVoice);
check('an unvoiced match shows the no-voice badge', text(voice8.querySelector('dd')) === S.match.voiceNoneBadge, text(voice8.querySelector('dd')));
const copy8 = root.querySelectorAll('dl.facts')[0].lastElementChild.querySelector('dd');
check('an external demo shows its external line, with no Free copy button',
  text(copy8) === S.match.copyExternal && !copy8.querySelector('button'), text(copy8));
const nullFacts8 = [...root.querySelectorAll('dl.facts > div')].map((d) => text(d.querySelector('dd')));
check('a match with NULL stored facts shows dashes', nullFacts8[0] === '—' && nullFacts8[4] === '—', JSON.stringify(nullFacts8));

// --- (e) the Heatmaps content renders inside the Positioning tab -----------------------------
console.log('E. the Heatmaps content mounts in the Positioning tab, after the positioning table');
root = await mountTabs({ context: M7, props: { tab: 'Positioning' } });
// R-SUB: the Positioning tab holds one panel at a time: the positioning sub-tab is the default.
const posPane = root.querySelector('.tab-pane:not([style*="none"])');
check('the Positioning tab is the active pane', !!posPane && !!posPane.querySelector('.positioning-view'));
// The Heatmaps sub-tab shows the heatmaps, in the same pane.
const heatTab = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"]')].find((b) => text(b) === S.match.heatmapsHeading);
heatTab?.click();
await new Promise((r) => setTimeout(r, 60));
const heatSub = root.querySelector('.heatmaps-sub');
check('the Heatmaps sub-heading renders from the catalog, inside the Positioning pane',
  !!heatSub && text(heatSub.querySelector('h2')) === S.match.heatmapsHeading && root.querySelector('.tab-pane:not([style*="none"])').contains(heatSub),
  heatSub ? text(heatSub.querySelector('h2')) : 'no sub-heading');
check('the Heatmaps card mounts in the Heatmaps sub-tab',
  !!heatSub && !!heatSub.querySelector('.heat-view'),
  `card in sub-heading: ${!!(heatSub && heatSub.querySelector('.heat-view'))}`);
check('the Heatmaps card is mounted once, and only in the Positioning tab', root.querySelectorAll('.heat-view').length === 1,
  String(root.querySelectorAll('.heat-view').length));

// --- (f) the Utility sub-tabs: summary, damage, blind, log (MA2-01); summary is the default ---
console.log('F. the Utility sub-tabs run summary, damage, blind, log, and the summary sub-tab is the default');
root = await mountTabs({ context: M7, props: { tab: 'Utility' } });
const utilSubs = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"]')].map((b) => text(b));
check('the Utility sub-tabs are in the order summary, damage, blind, log',
  JSON.stringify(utilSubs) === JSON.stringify([S.utility.panelSummary, S.utility.panelDamage, S.utility.panelBlind, S.utility.panelLog]),
  JSON.stringify(utilSubs));
const utilSel = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Utility tab lands on the summary sub-tab',
  JSON.stringify(utilSel) === JSON.stringify([S.utility.panelSummary]), JSON.stringify(utilSel));

// --- (g) the Economy sub-tabs: curve, cards, rounds, buy classes (R-MX); curve is the default ---
console.log('G. the Economy sub-tabs run curve, cards, rounds, buy classes, and the curve sub-tab is the default');
root = await mountTabs({ context: M7, props: { tab: 'Economy' } });
const econSubs = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"]')].map((b) => text(b));
check('the Economy sub-tabs are in the order curve, cards, rounds, buy classes',
  JSON.stringify(econSubs) === JSON.stringify([S.economy.panelCurve, S.economy.panelCards, S.economy.panelRounds, S.economy.buyClassHeading]),
  JSON.stringify(econSubs));
const econSel = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Economy tab lands on the curve sub-tab',
  JSON.stringify(econSel) === JSON.stringify([S.economy.panelCurve]), JSON.stringify(econSel));

// --- (h) the Aim sub-tabs: Encounters (the player table, the default) and Weapons (the per-weapon table) (CR-090) ---
console.log('H. the Aim sub-tabs run encounters and weapons, and encounters is the default');
root = await mountTabs({ context: M7, props: { tab: 'Aim' } });
const aimSubs = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"]')].map((b) => text(b));
check('the Aim sub-tabs are in the order Encounters, Weapons',
  JSON.stringify(aimSubs) === JSON.stringify([S.match.aimSubEncounters, S.match.aimSubWeapons]), JSON.stringify(aimSubs));
check('the Aim tab lands on Encounters: the player aim table, and no per-weapon table',
  !!root.querySelector('.tab-pane:not([style*="none"]) table.aim-table') && !root.querySelector('table.aim-weapon-table'));
const aimWeaponsTab = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"]')].find((b) => text(b) === S.match.aimSubWeapons);
aimWeaponsTab?.click();
await new Promise((r) => setTimeout(r, 60));
// The harness has no metric catalog, so the Weapons pane's data is not read here: its sub-tab is selected and the Encounters table is gone.
const aimSel = [...root.querySelectorAll('.tab-pane:not([style*="none"]) [role="tab"][aria-selected="true"]')].map((b) => text(b));
check('the Weapons sub-tab is selected in the same pane, and the Encounters table is gone',
  JSON.stringify(aimSel) === JSON.stringify([S.match.aimSubWeapons]) && !root.querySelector('table.aim-table'), JSON.stringify(aimSel));

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(0);
