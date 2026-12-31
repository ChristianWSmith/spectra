import './compile-worker-node.mjs';
import { copyClosure, freshCache } from './copy-closure.mjs';
// jsdom driver for the Analysis primitives view
// (views/AnalysisPrimitives.svelte) — the container behind #/zones: its
// two sub-tabs, and the Analysis rules panel that moved out of Settings
// (the rules card's save flow — save = recompute, the metrics-save
// precedent — plus the loadout editor behind its four threshold cards).
// The Zones sub-tab's real editor keeps its own driver
// (zone-sets.dom.mjs); here it is an inert stub, so the tab logic is what
// this driver observes:
//   A. Pristine gating + card shape: with the loaded rules unchanged,
//      Save is disabled and the status slot reads "No changes" (never a
//      recompute note); any edit of the two scalar fields arms Save;
//      reverting disarms again. The two scalar fields are present (the
//      two raw money inputs are GONE), the four side-specific loadout
//      cards render with label/icons/both dollar figures/Edit, Save is
//      the card's only save and it rides a .row-between with the status
//      slot at left (a direct panel child would stretch full width), and
//      the card renders NO rules-version display (internal-only since
//      2026-11-15) and no dirty-state hint.
//   B. The re-run UI is gone: no "Re-run analysis…" subsection, no
//      Re-run-all button, no per-row list, no Load more, no behind
//      count line — and the view performs NO behind fetches at all
//      (zero ListMatchesPage / CountMatches calls,
//      including after a spectra:analysis-done event). The Stat
//      definitions card is gone with it (its guide bullet died in the
//      same change — docslockstep pins that census).
//   C. Save = recompute: a save the server reports as changed kicks
//      RecomputeAll in the background — exactly once, with NO
//      confirmation dialog — and says so in the status slot.
//   D. Save honesty on the no-bump path: the server judged the values
//      identical → "No changes — the parameters were already saved with
//      these values.", and NO recompute is kicked.
//   F. The header `?` opens the guide at the zone-sets section
//      (help-buttons): the container's one `?`, right of the .spacer —
//      plus the header NOTE every top-level tab carries under its title
//      (`p.muted …-head-note`, the Metric builder's line): the element,
//      its position and its catalog text.
//   N. Loadout editor + the four threshold cards: the card anatomy
//      (label · equipment icons · one-player value · five-player
//      threshold · Edit), the editor's five categories, the CS2
//      quantity caps (a second flashbang yes, a third no, a smoke never
//      shows a stepper), the §9 order block in BOTH directions with the
//      side named, Cancel discarding silently, Save handing the whole
//      loadout config over and kicking the recompute on a bump, and a
//      backend rejection keeping the dialog open with its reason.
//      N runs last before the card-figure sections.
//   N2/N2b/N2c. the cards' figures and gear lines (prices missing, the
//      stored order drawn, the two-line layout spelled once).
//   N3. first-run extraction: the cards re-read prices and catalog with
//      no remount, and a rules-changing run kicks ONE background
//      recompute (none when the rules did not change).
//   T. The sub-tabs: ?tab= selects them, an absent or unknown ?tab=
//      falls back to Zones (today's #/zones behaviour), and clicking a
//      tab writes the route query back with ?map/?set intact — and the
//      strip is the TOP-LEVEL tab element (`div.tabs[role=tablist]` with
//      `.tab` buttons, the Match/Profile spelling), never the second-level
//      `.subtabs` strip. Both sub-tabs stay MOUNTED — the inactive pane is
//      hidden, never destroyed — and an editor holding unsaved text survives
//      the round trip as the same instance (the audit's lost-edit regression:
//      the {#if} this replaces destroyed it).
//   last. No runtime errors over the whole run.
//
// Backend semantics live in AnalyticsService.SetAnalysisConfig (the no-bump)
// and RecomputeAll (server-side behind-set resolution) — this covers
// the view wiring only.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it. From frontend/ run:
//   node --test test/analysis-primitives.dom.mjs
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from './esm-dir-hook.mjs';
// The catalog text the header note renders — the strings barrel, the same
// source the view reads (F's note-text pin).
import * as S from '../src/lib/strings/index.js';

installEsmDirHook();

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser', 'localStorage',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, {
      value: dom.window[k],
      configurable: true,
      writable: true,
    });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// services.js runs against the shared TEST STUBS for its two runtime
// dependencies — same redirection as library.dom.mjs / services-cache
// (hooks are per-process; this file runs in its own process under
// node --test). 'svelte' is pinned to the CLIENT entry so plain
// `node --test` mounts for real.
const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === 'svelte') {
      return { url: pathToFileURL('node_modules/svelte/src/index-client.js').href, shortCircuit: true };
    }
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const bindings = await import('./stubs/bindings.mjs');
const { fire } = await import('./stubs/wails-runtime.mjs');

// --- Mount-surface no-ops (the pattern from library.dom.mjs) ----------
// Methods Settings calls at mount that the shared stub does not script:
// plain resolves so no error slot fills with a "not a function" TypeError.
bindings.AppService.GetVersion = () => Promise.resolve('test');
bindings.AppService.CheckForUpdateNow = () => Promise.resolve();
bindings.LibraryService.ListJobs = () => Promise.resolve([]);
bindings.LibraryService.GetDemoDirs = () => Promise.resolve({ dirs: ['/demos'], custom: false });
bindings.LibraryService.GetDataInfo = () =>
  Promise.resolve({
    dbPath: '/x/spectra.db', matchesDir: '/x/matches', demosDir: '/x/demos',
    parserVersion: 'v6', demoCount: 0, demoBytes: 0,
  });
bindings.LibraryService.GetDemoCopyOnImport = () => Promise.resolve(true);
// Parallel-work control: scripted {value, max} so the 1..max bounds
// are observable; Set records the exact value the view hands back.
bindings.LibraryService.GetParallelWork = () => Promise.resolve({ value: 1, max: 4 });
bindings.LibraryService.SetParallelWork = (n) => {
  bindings.calls.push({ method: 'SetParallelWork', args: [n] });
  return Promise.resolve();
};
// Memory-headroom control: same shape in MB (the pref stores bytes and
// Go converts at the service boundary); Set records the exact MB the
// view hands back.
bindings.LibraryService.GetMemoryHeadroom = () => Promise.resolve({ value: 1024, max: 1048576 });
bindings.LibraryService.SetMemoryHeadroom = (mb) => {
  bindings.calls.push({ method: 'SetMemoryHeadroom', args: [mb] });
  return Promise.resolve();
};
bindings.LibraryService.GetFirstReserve = () => Promise.resolve({ value: 4096, max: 1048576 });
bindings.LibraryService.SetFirstReserve = (mb) => {
  bindings.calls.push({ method: 'SetFirstReserve', args: [mb] });
  return Promise.resolve();
};
// Plugin fixture (w20 icon-wave): ListPlugins was stubbed EMPTY until
// this wave, so a plugin row never rendered and the row's controls had
// no pins at all. One valid, enabled plugin makes the row observable;
// RemovePlugin empties the fixture so the confirm flow below can pin the
// row actually leaving (the list is re-read after every mutation).
const PLUGIN = {
  manifest: { id: 'demo', name: 'Demo', version: '1.0.0', metrics: [], reportTpls: [], components: [{ name: 'hud', source: '' }] },
  path: '/plugins/demo',
  enabled: true,
  error: '',
};
let pluginList = [PLUGIN];
bindings.PlatformService.ListPlugins = () => Promise.resolve(pluginList);
bindings.PlatformService.RemovePlugin = (id) => {
  bindings.calls.push({ method: 'RemovePlugin', args: [id] });
  pluginList = []; // the real Remove deletes the bundle → the next list is empty
  return Promise.resolve();
};
// The plugin-source picker + install (w20, collapsed to ONE picker by
// w27): the browse click hands back a picked manifest-file path, Install
// echoes it back as a validated install state.
bindings.PlatformService.InstallPlugin = (p) => {
  bindings.calls.push({ method: 'InstallPlugin', args: [p] });
  return Promise.resolve({
    manifest: { id: 'demo', name: 'Demo', version: '1.0.0', metrics: [], reportTpls: [] },
    path: '/plugins/demo',
    enabled: true,
    error: '',
  });
};
// THE plugin-source picker (w27 file-only): the manifest file fills the
// read-only display; there is deliberately NO folder-picker stub — a
// stray call would throw.
bindings.PlatformService.ChoosePluginFile = () => {
  bindings.calls.push({ method: 'ChoosePluginFile', args: [] });
  return Promise.resolve('/srv/spectra-plugin.json');
};
// --- Build plugin… fixture (w23) --------------------------------------------
// Mixed-origin catalogs: the dialog must offer ONLY the user rows in
// both pickers (built-ins are immutable, plugin rows belong to their own
// bundle). The build call records the exact payload the Save button
// hands Go and answers composed JSON; bundleFail flips it to a rejection
// for the server-failure pin. The native save dialog answers a path
// (saveFileResult) so saveText lands the file — "" exercises the cancel
// contract.
const USER_METRIC = {
  id: 11, name: 'my_count', title: 'My count', scope: 'match',
  format: '', doc: '', origin: 'user', expr: 'from events: count()',
  shortName: '', denominator: '', pluginId: '',
};
const BUILTIN_METRIC = {
  id: 1, name: 'match_trade_rate', title: 'Trade rate', scope: 'match',
  format: 'percent', doc: '', origin: 'builtin', expr: 'from events: count()',
  shortName: '', denominator: '', pluginId: '',
};
const PLUGIN_METRIC = {
  id: 22, name: 'plug_stat', title: 'Plug stat', scope: 'match',
  format: '', doc: '', origin: 'plugin', expr: 'from events: count()',
  shortName: '', denominator: '', pluginId: 'demo',
};
bindings.handlers.ListMetrics = () => [BUILTIN_METRIC, USER_METRIC, PLUGIN_METRIC];
bindings.handlers.ListReportTemplates = () => [
  { id: 'match.md', title: 'Match report', scope: 'match', format: 'md', origin: 'builtin', body: 'x' },
  { id: 'my-report', title: 'My report', scope: 'match', format: 'md', origin: 'user', body: 'y' },
  { id: 'plug-tpl', title: 'Plug tpl', scope: 'match', format: 'md', origin: 'plugin', body: 'z' },
];
let bundleFail = false;
bindings.PlatformService.BuildPluginBundle = (name, version, metricIDs, templateIDs) => {
  bindings.calls.push({ method: 'BuildPluginBundle', args: [name, version, metricIDs, templateIDs] });
  if (bundleFail) return Promise.reject(new Error('the plugin metric "x" would replace a built-in metric'));
  return Promise.resolve('{"id":"my-plugin","name":"My Plugin","version":"1.0.0"}');
};
// The native save dialog + writer (save.js's SaveFile → WriteFile pair).
let saveFileResult = '/out/spectra-plugin.json';
bindings.DialogService.SaveFile = (name, exts) => {
  bindings.calls.push({ method: 'SaveFile', args: [name, exts] });
  return Promise.resolve(saveFileResult);
};
bindings.DialogService.WriteFile = (path, data) => {
  bindings.calls.push({ method: 'WriteFile', args: [path, data] });
  return Promise.resolve();
};
// The three manifests are mutable so section L can change what the Go side
// reports after an extraction (the re-read on a closing asset-progress payload).
let mpStatusMock = { found: false, path: '', manual: false, maps: [] };
// The equipment half of the icon manifest is seeded with the loadout
// cards' own items, so their icons resolve to <img> (the text fallback
// is pinned by icons.test.js, not here).
let iconManifestMock = {
  count: 4,
  note: '',
  icons: {
    'Galil AR': '/api/icons/galilar.svg',
    'MP9': '/api/icons/mp9.svg',
    'AK-47': '/api/icons/ak47.svg',
    'Kevlar + Helmet': '/api/icons/kevlarhelmet.svg',
  },
};
let soundManifestMock = { count: 0, note: '' };
bindings.MapPackService.GetMapPackStatus = () => Promise.resolve(mpStatusMock);
// The map list (MapChoices) reads the probe through the same service.
bindings.MapPackService.GetMapChoices = () =>
  Promise.resolve({
    cs2Dir: '/cs2',
    found: true,
    err: '',
    selected: 1,
    maps: [
      { name: 'de_mirage', activeDuty: true, offered: true, extracted: true, selected: true },
      { name: 'de_overpass', activeDuty: false, groupType: 'reserves', offered: true, extracted: false, selected: false },
    ],
  });
bindings.MapPackService.SetMapsSelected = () => Promise.resolve();
bindings.IconService.GetIconManifest = () => Promise.resolve(iconManifestMock);
bindings.SoundService.GetSoundManifest = () => Promise.resolve(soundManifestMock);

// --- Scripted rules + the background-recompute submission --------------
// The analysis config's loadout half (the four side-specific buy
// definitions) rides alongside the two scalar rules: GetAnalysisConfig answers
// the whole contract shape, SetAnalysisConfig echoes it back with a
// `changed` flag. pricesAvailable drives whether the four lo- cards show dollar
// figures or the "run extraction" note.
const RULES = {
  tradeWindowS: 5,
  tradeOppDistance: 1000,
  loadouts: {
    force: { t: [{ id: 'Galil AR', qty: 1 }], ct: [{ id: 'MP9', qty: 1 }] },
    full: {
      t: [{ id: 'AK-47', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }],
      ct: [{ id: 'MP9', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }],
    },
  },
  values: {
    force: { t: 1800, ct: 1250 },
    full: { t: 3700, ct: 2250 },
    teamForce: { t: 9000, ct: 6250 },
    teamFull: { t: 18500, ct: 11250 },
  },
  pricesAvailable: true,
};
// The equipment catalog the loadout editor offers from. Each row carries the extracted
// purchase side (`side`, items_game.txt used_by_classes — the same data GetEquipmentCatalog
// returns; lib/loadoutdefs.test.js holds the canonical T/CT lists): an unsided row reads as
// buyable on BOTH sides, so the side filter has to be given the real sides.
const EQUIPMENT = [
  { id: 'Galil AR', category: 'primary', price: 1800, side: 't' },
  { id: 'AK-47', category: 'primary', price: 2700, side: 't' },
  { id: 'MP9', category: 'primary', price: 1250, side: 'ct' },
  { id: 'Glock-18', category: 'secondary', price: 200, side: 't' },
  { id: 'Kevlar + Helmet', category: 'armor', price: 1000, side: '' },
  { id: 'Flashbang', category: 'utility', price: 200, side: '' },
  { id: 'Smoke Grenade', category: 'utility', price: 300, side: '' },
  { id: 'HE Grenade', category: 'utility', price: 300, side: '' },
  { id: 'Decoy Grenade', category: 'utility', price: 50, side: '' },
  { id: 'Molotov', category: 'utility', price: 400, side: 't' },
  { id: 'Defuse Kit', category: 'kit', price: 400, side: 'ct' },
  // The Miscellaneous category's second item: buyable on BOTH sides, so
  // the T-side editor still has a row under that heading.
  { id: 'Zeus x27', category: 'kit', price: 200, side: '' },
];
// setConfigImpl: section C runs the default (a real change — the answer
// reports changed); section D scripts the no-op answer (the server's
// current row, nothing moved after C's save).
let setConfigImpl = (c) => ({ ...RULES, ...c, changed: true });
bindings.handlers.GetAnalysisConfig = () => ({ ...RULES });
bindings.handlers.SetAnalysisConfig = (c) => setConfigImpl(c);
bindings.handlers.GetEquipmentCatalog = () => EQUIPMENT;
// RecomputeAll answers at SUBMISSION (services.js) with the honest
// {submitted, skipped, total}; section C asserts it is kicked exactly
// once and section D that a no-bump save never kicks it.
bindings.handlers.RecomputeAll = () => ({ submitted: 3, skipped: 1, total: 4 });

// --- Compile the Analysis primitives view + its components ---------------
const dir = freshCache('analysis-primitives');
// The view's module graph is copied by closure (test/copy-closure.mjs).
// The Zones sub-tab's real editor is SKIPPED for an inert stub: it has
// its own driver (zone-sets.dom.mjs) and pulls the radar/canvas stack
// this driver does not script. The stub still takes the `embedded` prop,
// so the container's header-suppression contract stays observable, and it
// carries ONE piece of component state — a typed name — so the round-trip
// pin can prove a sub-tab switch HIDES this instance instead of destroying
// it (a destroyed instance comes back empty).
const zoneStub = compile(
  '<script>\n  let { embedded = false } = $props();\n  let typed = $state("");\n</script>\n<div class="stub-zones" data-embedded={embedded}><input class="stub-zones-input" bind:value={typed} /></div>',
  { filename: 'ZoneSetEditor.svelte', generate: 'client', runes: true },
).js.code;
copyClosure({
  dir,
  entries: ['views/AnalysisPrimitives.svelte'],
  skip: new Map([['views/ZoneSetEditor.svelte', zoneStub]]),
});
const fileURL = (p) => pathToFileURL(p).href;

// The view runs against the REAL services.js (the resolve hook points
// its Wails bindings at the stubs above), so every read lands on the
// scripted handlers and every write is recorded in bindings.calls. Its
// components come from the closure copies: the absolute URL never
// matches the sibling rewrites below.
let apSrc = readFileSync('src/lib/views/AnalysisPrimitives.svelte', 'utf8');
apSrc = apSrc.split("from '../services.js'").join(`from '${fileURL('src/lib/services.js')}'`);
apSrc = apSrc
  .replace(/from '\.\.\/components\/(\w+)\.svelte'/g, "from './components/$1.js'")
  .replace("from './ZoneSetEditor.svelte'", "from './views/ZoneSetEditor.js'")
  .replace(/from '\.\.\//g, "from './");
writeFileSync(
  join(dir, 'analysisprimitives-bundle.js'),
  compile(apSrc, { filename: 'AnalysisPrimitives.svelte', generate: 'client', runes: true }).js.code,
);

const { mount, unmount } = await import('svelte');
// The rules panel's staged loadouts live in the viewstate registry (the
// accepted-but-uncommitted loadouts behind the saved/unsaved chips), so
// the driver resets it before the first mount — the convention every
// registry-using driver follows (AGENTS "State placement").
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
viewstate.resetViewState();
const mod = await import(pathToFileURL(join(dir, 'analysisprimitives-bundle.js')).href);
const target = document.createElement('div');
document.body.appendChild(target);
// Every mount pins the Analysis rules sub-tab: the tab comes from the
// route query, and this driver drives the rules panel.
const RULES_TAB = { tab: 'rules' };
// nav records the hash a sub-tab click hands back. The driver applies it
// itself in section T, through a reactive query box (the container derives
// its tab from query.tab); both children mount whichever tab is selected —
// the inactive one is hidden, never destroyed.
const navCalls = [];
const nav = (h) => navCalls.push(h);
let inst = mount(mod.default, {
  target,
  props: { nav, openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]), query: RULES_TAB },
});

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
await sleep(150); // mount + the config read

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const $ = (sel) => [...document.querySelectorAll(sel)];
const body = () => document.body.textContent.replace(/\s+/g, ' ');
const callCount = (m) => bindings.callCount(m);
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const type = (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
};
const saveBtn = () => $('button').find((b) => b.textContent.includes('Save parameters'));
const tradeInput = () => document.getElementById('ap-trade');
const rulesCard = () =>
  $('section.panel').find((s) => {

    return !!s.querySelector('#ap-trade');
  });

console.log('A. pristine gating + card shape: Save disabled, "No changes", no version display');
{
  const save = saveBtn();
  check('Save present', !!save);
  check('Save disabled while pristine', save && save.disabled, String(save && save.disabled));
  check(
    'honest "No changes" copy shown',
    body().includes('No changes — the parameters above are already saved.'),
  );
  {
    // T1 layout pin: a direct panel child would stretch full width, so
    // the status and the button share ONE .row-between — the button
    // sizes to its label and parks right with the status at left.
    const row = save?.closest('.row-between');
    check(
      'Save rides a .row-between with the status slot at left (never full width)',
      !!row && row.lastElementChild === save &&
        [...row.children].length >= 2 &&
        /No changes/.test(row.textContent),
      row ? [...row.children].map((c) => c.className || c.tagName).join(' | ') : 'no row',
    );
  }
  check('no recompute hint while pristine', !body().includes('Saving applies these rules'));
  check('no rules-version display (internal-only)', !body().includes('Rules version'));
  check(
    'the two scalar rule fields are present (the money inputs are gone)',
    ['ap-trade', 'ap-trade-dist'].every((id) => document.getElementById(id)) &&
      !document.getElementById('sett-full') &&
      !document.getElementById('sett-force'),
    ['ap-trade', 'ap-trade-dist']
      .filter((id) => !document.getElementById(id))
      .join(','),
  );
  {
    // Combat Event Detection sits beside Visibility Sampling in one .ap-pair,
    // has no Trade/Aim/Burst subsection wrappers, and holds the flash blind
    // floor after the burst fields (the Utility section is gone).
    const combatHead = document.getElementById('ap-combat-head');
    const visHead = document.getElementById('ap-vis-head');
    const combatSec = combatHead?.closest('section');
    const blind = document.getElementById('ap-blind-floor');
    const burstMin = document.getElementById('ap-burst-min');
    const pair = combatHead?.closest('.ap-pair');
    check(
      'Combat and Visibility share one .ap-pair parent',
      !!pair && !!visHead && visHead.closest('.ap-pair') === pair,
    );
    check(
      'Combat has no .ap-sub wrappers',
      !!combatSec && combatSec.querySelectorAll('.ap-sub').length === 0,
      combatSec ? String(combatSec.querySelectorAll('.ap-sub').length) : 'no combat section',
    );
    check(
      'flash blind floor is inside Combat and after the burst fields',
      !!combatSec && !!blind && !!burstMin && combatSec.contains(blind) &&
        // Node.DOCUMENT_POSITION_FOLLOWING === 4
        (burstMin.compareDocumentPosition(blind) & 4) === 4,
    );
  }
  {
    // The four side-specific loadout cards replace the raw money inputs:
    // each shows its label, the equipment icons of the current minimum
    // loadout, BOTH dollar figures (one player + the team of five) and
    // an Edit affordance.
    const cards = rulesCard() ? [...rulesCard().querySelectorAll('.lo-card')] : [];
    check('four loadout cards render', cards.length === 4, String(cards.length));
    const labels = cards.map((c) => c.querySelector('.field-label')?.textContent.trim());
    check(
      'cards are labelled T Force / CT Force / T Full / CT Full',
      JSON.stringify(labels) ===
        JSON.stringify(['T Force', 'CT Force', 'T Full', 'CT Full']),
      JSON.stringify(labels),
    );
    check(
      'every card shows BOTH figures — one player and the team of five',
      cards.every(
        (c) => c.querySelectorAll('.lo-val').length === 2 &&
          /one player/.test(c.textContent) &&
          /team of five/.test(c.textContent),
      ),
      cards.map((c) => c.querySelectorAll('.lo-val').length).join(','),
    );
    check(
      'the per-player figure ($1800) and the team figure ($9000) differ',
      /\$1800/.test(cards[0].textContent) && /\$9000/.test(cards[0].textContent),
      cards[0] ? cards[0].textContent.replace(/\s+/g, ' ').slice(0, 160) : 'missing',
    );
    check(
      'each card carries an Edit affordance naming its definition',
      cards.every((c) => {
        const b = c.querySelector('.lo-edit');
        return !!b && /Edit/.test(b.textContent) && !!b.getAttribute('aria-label');
      }),
    );
    check(
      'the current minimum loadout shows as icons (img with the equipment alt)',
      cards.every((c) => c.querySelectorAll('.lo-icons img').length > 0),
      cards.map((c) => c.querySelectorAll('.lo-icons img').length).join(','),
    );
  }
  {
    const card = rulesCard();
    const btns = card ? [...card.querySelectorAll('button')] : [];
    // The field help buttons (.ap-info, one per field) are icon-only and
    // counted by the field-help block below, so the card controls are the rest.
    const ctl = btns.filter((b) => !b.classList.contains('ap-info'));
    const saves = ctl.filter((b) => b.textContent.includes('Save parameters'));
    check(
      'Save parameters is the card\'s only SAVE (the four Edits are card controls, no re-run controls)',
      saves.length === 1 && ctl.length === 5 &&
        !btns.some((b) => /Re-run|Re-running/.test(b.textContent)),
      ctl.map((b) => b.textContent.trim()).join(' | '),
    );
  }
  {
    // Field help: each parameter field keeps its long description behind an
    // accessible About button (a disclosure over components/Popover.svelte).
    // The description is not drawn until opened; Escape closes it and returns
    // focus to the button that opened it.
    const infos = $('.ap-info');
    check(
      'every parameter field has a closed About button (11 fields)',
      infos.length === 11 &&
        infos.every((b) => b.getAttribute('aria-expanded') === 'false' && /^About /.test(b.getAttribute('aria-label') || '')),
      String(infos.length),
    );
    check('descriptions stay hidden until opened', !body().includes(S.analysisrules.blindFloorHint));
    const trig = document.getElementById('ap-blind-floor-info');
    click(trig);
    await sleep(10);
    const pop = document.getElementById('ap-blind-floor-pop');
    check(
      'About opens the field description in a popover',
      !!pop && pop.textContent === S.analysisrules.blindFloorHint &&
        trig.getAttribute('aria-expanded') === 'true' && trig.getAttribute('aria-controls') === 'ap-blind-floor-pop',
    );
    check('the popover sits inside its own field head', !!pop && pop.parentElement?.classList.contains('ap-field-head'));
    document.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await sleep(10);
    check(
      'Escape closes the popover and returns focus to its About button',
      !document.getElementById('ap-blind-floor-pop') && document.activeElement === trig && trig.getAttribute('aria-expanded') === 'false',
    );
  }

  type(tradeInput(), '7');
  await sleep(10);
  check('edit arms Save', saveBtn() && !saveBtn().disabled);
  check('"No changes" gone after edit', !body().includes('No changes — the rules above'));
  check('no hint appears while dirty', !body().includes('Saving applies these rules'));

  type(tradeInput(), '5'); // back to pristine
  await sleep(10);
  check('revert disarms Save again', saveBtn() && saveBtn().disabled);
  check('"No changes" back after revert', body().includes('No changes — the parameters above are already saved.'));
}


console.log('B. the re-run UI and the Stat definitions card are gone — and no behind fetches happen');
{
  check('no "Re-run analysis…" heading', !body().includes('Re-run analysis'));
  check('no Re-run all button', !$('button').some((b) => /Re-run all|Re-running…/.test(b.textContent)));
  check('no per-row re-run list', $('.sett-match-row').length === 0);
  check('no Load more button', !$('button').some((b) => b.textContent.includes('Load more')));
  check('no behind count line', !body().includes('behind the current rules'));
  check('no Stat definitions panel', !body().includes('Stat definitions') && $('.sett-defs').length === 0);
  check(
    'no glossary entries rendered',
    !body().includes('Share of rounds where the player recorded'),
  );
  check('no ListMatchesPage fetch on mount', callCount('ListMatchesPage') === 0, String(callCount('ListMatchesPage')));
  check('no CountMatches fetch on mount', callCount('CountMatches') === 0, String(callCount('CountMatches')));

  // A stamped match no longer drives anything in this view: the event
  // still flushes services' read cache, but the card never re-queries.
  fire('spectra:analysis-done', { matchId: 1, error: '' });
  await sleep(250); // long enough for the old 150 ms debounce + fetch
  check(
    'analysis-done triggers no list re-query',
    callCount('ListMatchesPage') === 0 && callCount('CountMatches') === 0,
    `pages=${callCount('ListMatchesPage')} counts=${callCount('CountMatches')}`,
  );
}

console.log('C. save = recompute: a bumped rules save kicks RecomputeAll in the background');
{
  type(tradeInput(), '11');
  await sleep(10);
  check('edit armed Save', saveBtn() && !saveBtn().disabled);
  click(saveBtn());
  await sleep(50);
  {
    const set = bindings.calls.find((c) => c.method === 'SetAnalysisConfig');
    check(
      'save submits the edited value',
      !!set && set.args[0].tradeWindowS === 11,
      JSON.stringify(set && set.args[0]),
    );
  }
  check('RecomputeAll kicked exactly once', callCount('RecomputeAll') === 1, String(callCount('RecomputeAll')));
  check(
    'no confirmation dialog — the save kicks the batch itself',
    $('.cf-actions').length === 0,
    String($('.cf-actions').length),
  );
  check(
    'confirmation says the matches are recomputing in the background',
    body().includes('matches behind the new parameters recompute in the background'),
  );
  check(
    'never the no-changes claim after a bump',
    !body().includes('No changes — the parameters were already saved with these values.'),
  );
  check('Save disarmed after save (pristine re-snapshotted)', saveBtn() && saveBtn().disabled);
  check(
    'no per-match recompute path (the single-match binding is gone)',
    callCount('RecomputeAnalysis') === 0,
    String(callCount('RecomputeAnalysis')),
  );
}

console.log('D. save honesty: a no-bump save says "No changes" and kicks no recompute');
{
  // The server judges the values identical: it returns its current row
  // untouched with changed false.
  setConfigImpl = (c) => ({ ...c, changed: false });
  type(tradeInput(), '9');
  await sleep(10);
  check('edit armed Save for the no-bump save', saveBtn() && !saveBtn().disabled);
  click(saveBtn());
  await sleep(50);
  check(
    'no-bump save says "No changes", never the recompute note',
    body().includes('No changes — the parameters were already saved with these values.') &&
      !body().includes('recompute in the background'),
  );
  check(
    'no recompute kicked on a no-bump save',
    callCount('RecomputeAll') === 1,
    String(callCount('RecomputeAll')),
  );
  check('Save disarmed after save (pristine re-snapshotted)', saveBtn() && saveBtn().disabled);
}

console.log('F. the header `?` opens the guide at the zone-sets section (help-buttons)');
{
  // The shared HelpButton: the container's header carries the one `?`,
  // right of the .spacer — one per view header, primary chrome only.
  const hdr = document.querySelector('.view-header');
  const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
  check(
    'the ? is the header’s LAST element, right of the .spacer, shared labels + question glyph',
    !!help && hdr.lastElementChild === help &&
      !!hdr.querySelector(':scope > .spacer') &&
      help.getAttribute('title') === 'Help for this view' &&
      help.classList.contains('btn') && !!help.querySelector('.codicon-question'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
  );
  const docs0 = (globalThis.__docs || []).length;
  click(help);
  await sleep();
  check(
    'clicking it opens the guide at the zone-sets section (openDocs)',
    (globalThis.__docs || []).length === docs0 + 1 && (globalThis.__docs || []).at(-1) === 'zone-sets',
    JSON.stringify((globalThis.__docs || []).slice(docs0)),
  );

  // The header NOTE (owner: "needs hint text like other top-level tabs").
  // The canonical spelling is the `<p class="muted …-head-note">` line the
  // Metric builder, Reports builder, Component builder and SQL console
  // carry under their title — same element, same class family, same place
  // (right after the h1, left of the .spacer).
  const note = hdr?.querySelector(':scope > p');
  const kids = hdr ? [...hdr.children] : [];
  const spacerIdx = kids.findIndex((c) => c.classList?.contains('spacer'));
  const noteIdx = kids.indexOf(note);
  check(
    'the header carries the top-level tabs’ head-note line (p.muted …-head-note, under the h1, left of the .spacer)',
    !!note &&
      note.classList.contains('muted') &&
      /-head-note$/.test(note.className) &&
      noteIdx === 1 &&
      spacerIdx > noteIdx,
    kids.map((c) => c.className || c.tagName).join(' | ') || 'no header',
  );
  check(
    'the note’s text is the catalog head note (strings/analysisrules.js headNote)',
    !!note && note.textContent.trim() === S.analysisrules.headNote,
    note ? JSON.stringify(note.textContent.trim().slice(0, 90)) : 'no note',
  );
  const sameSpelling = ['Builder.svelte', 'ReportsBuilder.svelte', 'ComponentBuilder.svelte', 'SqlConsole.svelte'].every(
    (f) =>
      /<header class="view-header"[\s\S]*?<p class="muted [\w-]+-head-note">/.test(
        readFileSync(join('src/lib/views', f), 'utf8'),
      ),
  );
  check(
    'the same `p.muted …-head-note` spelling as the other top-level tabs (source)',
    sameSpelling,
    'one of Builder/ReportsBuilder/ComponentBuilder/SqlConsole lost its head note',
  );
}

console.log('N. loadout editor: categories, quantities, the order block both ways, accept staging, commit, cancel');
{
  // Section D left the no-op script in place; this section needs a
  // changing server again (Save parameters commits the accepted definitions).
  setConfigImpl = (c) => ({ ...RULES, ...c, changed: true });
  const editBtn = (label) => {
    const card = rulesCard()?.querySelectorAll('.lo-card')[label];
    return card?.querySelector('.lo-edit');
  };
  const dlg = () => document.querySelector('.dlg-panel.lo-panel');
  const dialogOpen = () => !!dlg();
  const btnByText = (t) =>
    [...(dlg()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.includes(t));

  check('the T Force Edit opens the editor', !dialogOpen());
  click(editBtn(0));
  await sleep(20);
  check('the editor dialog opens', dialogOpen(), String(dialogOpen()));
  check(
    'its accessible name and title name the side and tier',
    dlg()?.getAttribute('aria-label') === 'Minimum loadout editor' &&
      /T Force minimum loadout/.test(dlg()?.textContent.replace(/\s+/g, ' ')),
    dlg() ? dlg().textContent.replace(/\s+/g, ' ').slice(0, 80) : 'missing',
  );
  const catHeads = [...(dlg()?.querySelectorAll('.lo-cat-head') ?? [])].map((h) => h.textContent.trim());
  check(
    'all five categories render in order, the fifth renamed Miscellaneous',
    JSON.stringify(catHeads) ===
      JSON.stringify([
        'Primary weapons',
        'Secondary weapons',
        'Armor',
        'Grenades and utility',
        'Miscellaneous',
      ]),
    JSON.stringify(catHeads),
  );
  const tiles = () => [...(dlg()?.querySelectorAll('.lo-item') ?? [])];
  const tileNames = () => tiles().map((i) => i.querySelector('.lo-name')?.textContent);
  check(
    'the T editor offers ONLY what T can buy: no MP9, no Defuse Kit, but the Zeus',
    !tiles().some((i) => /MP9|Defuse Kit/.test(i.textContent)) &&
      tiles().some((i) => /Zeus x27/.test(i.textContent)),
    tileNames().join(' | '),
  );
  check(
    'each category sorts its gear by price, high to low (AK-47 2700 before Galil 1800, Molotov 400 before Smoke 300)',
    tileNames().indexOf('AK-47') < tileNames().indexOf('Galil AR') &&
      tileNames().indexOf('Smoke Grenade') < tileNames().indexOf('Decoy Grenade'),
    tileNames().join(' | '),
  );
  check(
    'the stored seed survives the side filter (Galil AR still offered)',
    tileNames().includes('Galil AR'),
    tileNames().join(' | '),
  );
  check(
    'the stored definition is seeded (Galil AR is offered as picked)',
    [...(dlg()?.querySelectorAll('.lo-item') ?? [])].some(
      (i) => /Galil AR/.test(i.textContent) && i.classList.contains('on'),
    ),
  );
  check(
    'the live totals show BOTH the one-player value and the five-player threshold',
    /One player/.test(dlg().textContent) && /Team threshold/.test(dlg().textContent),
  );

  // Quantities: the flashbang takes a second one, a smoke refuses a second.
  const flash = [...dlg().querySelectorAll('.lo-item')].find((i) => /Flashbang/.test(i.textContent));
  const smoke = [...dlg().querySelectorAll('.lo-item')].find((i) => /Smoke Grenade/.test(i.textContent));
  click(flash.querySelector('.lo-pick'));
  await sleep(10);
  const flash2 = [...dlg().querySelectorAll('.lo-item')].find((i) => /Flashbang/.test(i.textContent));
  check('a flashbang can be added', flash2.classList.contains('on'));
  click(flash2.querySelector('.lo-step:last-child')); // +
  await sleep(10);
  const flash3 = [...dlg().querySelectorAll('.lo-item')].find((i) => /Flashbang/.test(i.textContent));
  check(
    'a second flashbang is allowed (qty 2, the + now disabled)',
    /2/.test(flash3.querySelector('.lo-qn')?.textContent || '') &&
      flash3.querySelectorAll('.lo-step')[1].disabled,
    flash3.textContent.replace(/\s+/g, ' '),
  );
  click(flash3.querySelectorAll('.lo-step')[1]); // third is refused
  await sleep(10);
  const flash4 = [...dlg().querySelectorAll('.lo-item')].find((i) => /Flashbang/.test(i.textContent));
  check(
    'a third flashbang is refused (still 2)',
    /2/.test(flash4.querySelector('.lo-qn')?.textContent || ''),
    flash4.querySelector('.lo-qn')?.textContent,
  );
  click(smoke.querySelector('.lo-pick'));
  await sleep(10);
  const smoke2 = [...dlg().querySelectorAll('.lo-item')].find((i) => /Smoke Grenade/.test(i.textContent));
  check(
    'a smoke shows NO stepper (one is the cap)',
    smoke2.classList.contains('on') && smoke2.querySelectorAll('.lo-step').length === 0,
  );
  // The owner's copy fix: two flashbangs is LEGAL, so no max-quantity
  // error may be on screen (the old draft-shape path reported "At most 1"
  // for a flashbang — the cap must read 2 here).
  check(
    'two flashbangs raise no quantity error (the cap copy says 2, never 1)',
    !/At most 1 of these/.test(dlg().textContent),
    dlg().textContent.replace(/\s+/g, ' ').slice(0, 300),
  );
  // The four-grenade ceiling is enforced IN the picker: 2 flashes + smoke
  // + HE = 4, so every unselected grenade tile is disabled (with the
  // reason as its title) and the flashbang's step-up gives way too.
  const he = [...dlg().querySelectorAll('.lo-item')].find((i) => /HE Grenade/.test(i.textContent));
  click(he.querySelector('.lo-pick'));
  await sleep(10);
  const itemNamed = (re) =>
    [...dlg().querySelectorAll('.lo-item')].find((i) => re.test(i.textContent));
  const decoy = itemNamed(/Decoy/);
  const molotov = itemNamed(/Molotov/);
  check(
    'at four grenades the remaining grenade picks are DISABLED',
    !!decoy?.querySelector('.lo-pick')?.disabled && !!molotov?.querySelector('.lo-pick')?.disabled,
    `${decoy?.querySelector('.lo-pick')?.disabled} / ${molotov?.querySelector('.lo-pick')?.disabled}`,
  );
  check(
    'the disabled pick carries the reason',
    !!decoy && /4 grenade slots/.test(decoy.querySelector('.lo-pick').title),
    decoy?.querySelector('.lo-pick')?.title,
  );
  const flashAt4 = itemNamed(/Flashbang/);
  check(
    'the flashbang step-up is inert at the ceiling too',
    !!flashAt4 && flashAt4.querySelectorAll('.lo-step')[1].disabled,
    flashAt4 ? String(flashAt4.querySelectorAll('.lo-step')[1].disabled) : 'missing',
  );
  check(
    'no post-hoc grenade-ceiling error is surfaced — the picker never lets it happen',
    !/One player carries at most/.test(dlg().textContent),
  );
  click(decoy.querySelector('.lo-pick'));
  await sleep(10);
  check(
    'a click on a disabled pick adds nothing',
    !itemNamed(/Decoy/).classList.contains('on'),
    itemNamed(/Decoy/).textContent.replace(/\s+/g, ' '),
  );
  // Drop the flashbang pair, the smoke and the HE again: back to the
  // stored set.
  const onItems = () => [...dlg().querySelectorAll('.lo-item.on')];
  for (const it of onItems().filter((i) => /Flashbang|Smoke|HE Grenade/.test(i.textContent))) {
    click(it.querySelector('.lo-pick'));
    await sleep(5);
  }
  check(
    'removing returns the editor to the stored definition only',
    onItems().length === 1 && /Galil AR/.test(onItems()[0].textContent),
    onItems().map((i) => i.textContent.replace(/\s+/g, ' ')).join(' | '),
  );

  // Radio behavior in the mutually exclusive categories: picking a
  // primary replaces the one already picked, and clicking the picked tile
  // clears it (an empty slot is legal — that is how a selection is
  // removed; there is no separate clear affordance).
  const catItems = (label) =>
    [...dlg().querySelectorAll('.lo-cat')]
      .find((c) => c.getAttribute('aria-label') === label)
      ?.querySelectorAll('.lo-item');
  const primaryOn = () =>
    [...(catItems('Primary weapons') ?? [])].filter((i) => i.classList.contains('on'));
  const akTile = () => [...dlg().querySelectorAll('.lo-item')].find((i) => /AK-47/.test(i.textContent));
  click(akTile().querySelector('.lo-pick'));
  await sleep(10);
  check(
    'picking AK-47 clears the stored Galil — one primary only',
    primaryOn().length === 1 && /AK-47/.test(primaryOn()[0].textContent),
    primaryOn().map((i) => i.textContent.replace(/\s+/g, ' ')).join(' | '),
  );
  click(akTile().querySelector('.lo-pick'));
  await sleep(10);
  check(
    'clicking the picked tile deselects it (empty slot is legal)',
    primaryOn().length === 0,
    primaryOn().map((i) => i.textContent.replace(/\s+/g, ' ')).join(' | '),
  );

  // The §9 order block, BOTH directions, on the T side (force 1800,
  // full 3700 from the fixture). One primary + the armor + a smoke puts
  // the candidate above the stored Full → blocked.
  const ak = akTile();
  const helm = [...dlg().querySelectorAll('.lo-item')].find((i) => /Kevlar \+ Helmet/.test(i.textContent));
  const smokeTile = [...dlg().querySelectorAll('.lo-item')].find((i) => /Smoke Grenade/.test(i.textContent));
  click(ak.querySelector('.lo-pick'));
  click(helm.querySelector('.lo-pick'));
  click(smokeTile.querySelector('.lo-pick'));
  await sleep(10);
  const save1 = btnByText('Accept');
  check(
    'raising T Force above T Full blocks Accept and names the side',
    save1.disabled && /T Force is above T Full/.test(dlg().textContent),
    dlg().textContent.replace(/\s+/g, ' ').slice(0, 200),
  );
  // Reverting: the radio tile clears (no Galil to restore — it was
  // replaced, not stacked), the armor tile clears, the smoke is removed.
  click(ak.querySelector('.lo-pick'));
  click(helm.querySelector('.lo-pick'));
  click(smokeTile.querySelector('.lo-pick'));
  await sleep(10);
  check('back within order, Accept re-arms', !btnByText('Accept').disabled);

  // Cancel discards: nothing is staged, nothing reaches SetAnalysisConfig.
  const setsBefore = bindings.callCount('SetAnalysisConfig');
  click(btnByText('Cancel'));
  await sleep(20);
  check('Cancel closes the dialog', !dialogOpen());
  check('Cancel persisted nothing', bindings.callCount('SetAnalysisConfig') === setsBefore, String(bindings.callCount('SetAnalysisConfig')));
  check(
    'the card still shows the stored value ($1800)',
    /\$1800/.test(rulesCard().querySelectorAll('.lo-card')[0].textContent),
  );

  // ACCEPT stages: the definition lands on its card as Unsaved and
  // NOTHING reaches the backend — Save parameters is the one apply step
  // (owner brief 2026-12-07).
  const recomputeBefore = callCount('RecomputeAll');
  const cardsOf = () => [...rulesCard().querySelectorAll('.lo-card')];
  click(editBtn(0));
  await sleep(20);
  const smoke3 = [...dlg().querySelectorAll('.lo-item')].find((i) => /Smoke Grenade/.test(i.textContent));
  click(smoke3.querySelector('.lo-pick'));
  await sleep(10);
  click(btnByText('Accept'));
  await sleep(30);
  check('Accept closed the dialog', !dialogOpen());
  check(
    'Accept persisted nothing — no SetAnalysisConfig, no recompute',
    bindings.callCount('SetAnalysisConfig') === setsBefore &&
      callCount('RecomputeAll') === recomputeBefore,
    `sets=${bindings.callCount('SetAnalysisConfig') - setsBefore} recomputes=${callCount('RecomputeAll') - recomputeBefore}`,
  );
  check(
    'the accepted card reads Unsaved, the other three stay Saved',
    /unsaved/.test(cardsOf()[0].textContent) &&
      cardsOf()
        .slice(1)
        .every((c) => /saved/.test(c.textContent) && !/unsaved/.test(c.textContent)),
    cardsOf()
      .map((c) => /unsaved/.test(c.textContent))
      .join(','),
  );
  check(
    'the accepted item shows on its card immediately',
    /Smoke Grenade/.test(cardsOf()[0].textContent),
    cardsOf()[0].textContent.replace(/\s+/g, ' ').slice(0, 200),
  );

  // A SECOND accept on another card: still zero backend calls.
  click(editBtn(1));
  await sleep(20);
  const smokeCT = [...dlg().querySelectorAll('.lo-item')].find((i) => /Smoke Grenade/.test(i.textContent));
  click(smokeCT.querySelector('.lo-pick'));
  await sleep(10);
  click(btnByText('Accept'));
  await sleep(30);
  check(
    'two accepts still reached the backend zero times',
    bindings.callCount('SetAnalysisConfig') === setsBefore &&
      callCount('RecomputeAll') === recomputeBefore,
    `sets=${bindings.callCount('SetAnalysisConfig') - setsBefore} recomputes=${callCount('RecomputeAll') - recomputeBefore}`,
  );
  check(
    'both accepted cards read Unsaved',
    /unsaved/.test(cardsOf()[0].textContent) && /unsaved/.test(cardsOf()[1].textContent),
    cardsOf()
      .map((c) => (/unsaved/.test(c.textContent) ? 'U' : 'S'))
      .join(''),
  );

  // THE commit: Save parameters applies BOTH staged definitions in ONE call
  // and kicks EXACTLY ONE recompute — the batch guard (a batch of N
  // accepts must never fire N refreshes).
  click(saveBtn());
  await sleep(80);
  const set = bindings.calls.filter((c) => c.method === 'SetAnalysisConfig').at(-1);
  check(
    'one commit → exactly one SetAnalysisConfig',
    bindings.callCount('SetAnalysisConfig') === setsBefore + 1,
    String(bindings.callCount('SetAnalysisConfig') - setsBefore),
  );
  check(
    'one commit → EXACTLY ONE RecomputeAll for both edits (never one each)',
    callCount('RecomputeAll') === recomputeBefore + 1,
    String(callCount('RecomputeAll') - recomputeBefore),
  );
  check(
    'the single call carried both accepted definitions',
    !!set &&
      Array.isArray(set.args[0].loadouts?.force?.t) &&
      set.args[0].loadouts.force.t.some((i) => i.id === 'Smoke Grenade') &&
      Array.isArray(set.args[0].loadouts?.force?.ct) &&
      set.args[0].loadouts.force.ct.some((i) => i.id === 'Smoke Grenade'),
    JSON.stringify(set && set.args[0].loadouts),
  );
  check(
    'every card reads Saved again after the commit',
    cardsOf().every((c) => /saved/.test(c.textContent) && !/unsaved/.test(c.textContent)),
    cardsOf()
      .map((c) => c.textContent.replace(/\s+/g, ' ').slice(0, 40))
      .join(' | '),
  );
  check('Save disarmed after the commit', saveBtn() && saveBtn().disabled);

  // A rejected commit keeps the staged edit and says why — the editor
  // itself never calls the backend any more, so the rejection lands on
  // the card, not in the dialog.
  const goodImpl = setConfigImpl;
  setConfigImpl = () => Promise.reject(new Error('loadouts: full buy is below force buy'));
  click(editBtn(0));
  await sleep(20);
  const he3 = [...dlg().querySelectorAll('.lo-item')].find((i) => /HE Grenade/.test(i.textContent));
  click(he3.querySelector('.lo-pick'));
  await sleep(10);
  click(btnByText('Accept'));
  await sleep(30);
  const rcBefore = callCount('RecomputeAll');
  click(saveBtn());
  await sleep(60);
  check(
    'a rejected commit shows the reason on the card',
    body().includes('full buy is below force buy'),
    body().includes('full buy is below force buy') ? 'shown' : 'missing',
  );
  check(
    'a rejected commit recomputes nothing',
    callCount('RecomputeAll') === rcBefore,
    String(callCount('RecomputeAll') - rcBefore),
  );
  check(
    'the staged edit survives the rejection (card still Unsaved)',
    /unsaved/.test(cardsOf()[0].textContent),
    cardsOf()[0].textContent.replace(/\s+/g, ' ').slice(0, 120),
  );
  setConfigImpl = goodImpl;
  // Clean up: re-accept the stored definition so nothing stays staged
  // for the next section's remount.
  click(editBtn(0));
  await sleep(20);
  const heBack = [...dlg().querySelectorAll('.lo-item')].find((i) => /HE Grenade/.test(i.textContent));
  click(heBack.querySelector('.lo-pick'));
  await sleep(10);
  click(btnByText('Accept'));
  await sleep(30);
  check(
    'reverting to the stored definition clears the chip',
    !/unsaved/.test(cardsOf()[0].textContent) && saveBtn().disabled,
    cardsOf()[0].textContent.replace(/\s+/g, ' ').slice(0, 120),
  );
}

console.log('N2. pricesAvailable false: the cards show the setup note instead of dollar values');
{
  // The config read happens on mount, so this re-mounts with the
  // backend reporting no extracted prices: never a fabricated number.
  unmount();
  const wasAvailable = RULES.pricesAvailable;
  const wasValues = RULES.values;
  const wasIcons = iconManifestMock;
  RULES.pricesAvailable = false;
  RULES.values = null;
  // Section L2 emptied the manifest's equipment half; the icons the
  // cards draw are not dollar values, so they stay present here.
  iconManifestMock = { ...wasIcons, icons: { ...wasIcons.icons, 'Galil AR': '/api/icons/galilar.svg' } };
  const t2 = document.createElement('div');
  document.body.appendChild(t2);
  inst = mount(mod.default, {
    target: t2,
    props: { nav, openDocs: () => {}, query: RULES_TAB },
  });
  await sleep(150);
  const cards = [...t2.querySelectorAll('.lo-card')];
  check('N2: the four cards still render without prices', cards.length === 4, String(cards.length));
  check(
    'N2: no dollar figure anywhere on the cards',
    cards.every((c) => !/\$\d/.test(c.textContent)),
    cards.map((c) => c.textContent.replace(/\s+/g, ' ').slice(0, 60)).join(' || '),
  );
  check(
    'N2: each card carries the run-extraction note instead',
    cards.every((c) => /Read CS2 data in the CS2 data section/.test(c.textContent)),
  );
  check(
    'N2: the equipment row still shows the loadout (icon or its name — never a price)',
    cards.every((c) => {
      const row = c.querySelector('.lo-icons');
      if (!row) return false;
      const named = /Galil AR|MP9|AK-47|Kevlar/.test(row.textContent);
      const pictured = row.querySelectorAll('img').length > 0;
      return (named || pictured) && !/\$\d/.test(row.textContent);
    }),
    cards.map((c) => c.querySelector('.lo-icons')?.textContent.replace(/\s+/g, ' ')).join(' || '),
  );
  // The editor opens but its Accept is blocked: an un-priceable loadout
  // can never be validated, so it is not offered one.
  click(cards[0].querySelector('.lo-edit'));
  await sleep(20);
  const panel = t2.querySelector('.dlg-panel.lo-panel');
  check('N2: the editor opens with the prices note', !!panel && /need extracted CS2 data/.test(panel.textContent));
  const save = [...(panel?.querySelectorAll('button') ?? [])].find((b) => b.textContent.includes('Accept'));
  check('N2: Accept is blocked while prices are unknown', !!save && save.disabled, String(save && save.disabled));
  check(
    'N2: the totals read a dash, never a number',
    !!panel &&
      [...panel.querySelectorAll('.lo-total .lo-amt')].length === 2 &&
      [...panel.querySelectorAll('.lo-total .lo-amt')].every((e) => e.textContent.trim() === '—'),
    panel ? [...panel.querySelectorAll('.lo-total .lo-amt')].map((e) => e.textContent.trim()).join('|') : 'missing',
  );
  click([...panel.querySelectorAll('button')].find((b) => b.textContent.includes('Cancel')));
  await sleep(20);
  RULES.pricesAvailable = wasAvailable;
  RULES.values = wasValues;
  iconManifestMock = wasIcons;
  unmount();
  t2.remove();
  inst = mount(mod.default, {
    target,
    props: { nav, openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]), query: RULES_TAB },
  });
  await sleep(150);
}

console.log('N2b. stored loadouts shuffled: the cards draw primary, secondary, armor, kit, Zeus, utility (display only)');
{
  // The stored order is kept in the config (the dirty check compares it); the cards alone reorder.
  // Mount with shuffled stored items, then restore the fixture.
  unmount();
  const wasLoadouts = RULES.loadouts;
  RULES.loadouts = {
    force: {
      t: [{ id: 'Glock-18', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }, { id: 'Galil AR', qty: 1 }],
      ct: [{ id: 'MP9', qty: 1 }],
    },
    full: {
      t: [{ id: 'Flashbang', qty: 2 }, { id: 'Defuse Kit', qty: 1 }, { id: 'AK-47', qty: 1 }, { id: 'Zeus x27', qty: 1 }],
      ct: [{ id: 'Defuse Kit', qty: 1 }, { id: 'Flashbang', qty: 2 }, { id: 'Zeus x27', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }, { id: 'M4A1', qty: 1 }, { id: 'USP-S', qty: 1 }],
    },
  };
  const t3 = document.createElement('div');
  document.body.appendChild(t3);
  inst = mount(mod.default, {
    target: t3,
    props: { nav, openDocs: () => {}, query: RULES_TAB },
  });
  await sleep(150);
  const cards = [...t3.querySelectorAll('.lo-card')];
  // Cards read T Force, CT Force, T Full, CT Full.
  const shown = (c) => [...c.querySelectorAll('.lo-ico')].map((e) => e.getAttribute('title'));
  const want = {
    tForce: ['Galil AR', 'Glock-18', 'Kevlar + Helmet'],
    tFull: ['AK-47', 'Defuse Kit', 'Zeus x27', 'Flashbang'],
    ctFull: ['M4A1', 'USP-S', 'Kevlar + Helmet', 'Defuse Kit', 'Zeus x27', 'Flashbang'],
  };
  check('N2b: four cards render for the shuffled loadouts', cards.length === 4, String(cards.length));
  check(
    'N2b: a T card reads primary, secondary, armor first, then the kit, Zeus and grenades',
    JSON.stringify(shown(cards[0])) === JSON.stringify(want.tForce),
    JSON.stringify(shown(cards[0])),
  );
  check(
    'N2b: a T full card reads the rifle first, then kit, Zeus and the grenades',
    JSON.stringify(shown(cards[2])) === JSON.stringify(want.tFull),
    JSON.stringify(shown(cards[2])),
  );
  check(
    'N2b: a CT full card reads primary, secondary, armor, kit, Zeus, then grenades (no mirror)',
    JSON.stringify(shown(cards[3])) === JSON.stringify(want.ctFull),
    JSON.stringify(shown(cards[3])),
  );
  check(
    'N2b: no item dropped and the grenade quantity stays ×2',
    /×2/.test(cards[3].querySelector('.lo-icons')?.textContent || '') &&
      shown(cards[2]).length === 4 && shown(cards[3]).length === 6,
  );
  // The two-line SPLIT itself (the format the Economy rounds' gear table draws):
  // line one holds only the guns and armour, line two the kit/Zeus/grenades, and a
  // line with nothing on it is not drawn — T Force has nothing under its armour, so
  // it draws ONE line. The CT card is not mirrored (a card is a definition, not a
  // table half), and an item's icon and its ×N badge ride the same line together.
  const linesOf = (c) => [...c.querySelectorAll('.lo-icons .gear-line')];
  const idsIn = (line) => [...line.querySelectorAll('.lo-ico')].map((e) => e.getAttribute('title'));
  check(
    'N2b: a loadout draws two lines — guns and armour first, kit/Zeus/grenades under them',
    JSON.stringify(linesOf(cards[2]).map(idsIn)) ===
      JSON.stringify([['AK-47'], ['Defuse Kit', 'Zeus x27', 'Flashbang']]),
    JSON.stringify(linesOf(cards[2]).map(idsIn)),
  );
  check(
    'N2b: a loadout with nothing under the armour draws ONE line (no empty second line)',
    linesOf(cards[0]).length === 1 &&
      JSON.stringify(idsIn(linesOf(cards[0])[0])) ===
        JSON.stringify(['Galil AR', 'Glock-18', 'Kevlar + Helmet']),
    JSON.stringify(linesOf(cards[0]).map(idsIn)),
  );
  check(
    'N2b: the CT card is not mirrored — both of its lines read primary-first',
    JSON.stringify(linesOf(cards[3]).map(idsIn)) ===
      JSON.stringify([['M4A1', 'USP-S', 'Kevlar + Helmet'], ['Defuse Kit', 'Zeus x27', 'Flashbang']]),
    JSON.stringify(linesOf(cards[3]).map(idsIn)),
  );
  check(
    'N2b: every icon sits in one item with its ×N badge (icon and count never split across lines)',
    [...t3.querySelectorAll('.lo-icons .lo-ico')].every(
      (ico) => ico.closest('.gear-item') && ico.closest('.gear-line'),
    ),
  );
  RULES.loadouts = wasLoadouts;
  unmount();
  t3.remove();
}

console.log('N2c. the cards’ gear lines: the two-line layout spelled ONCE, the icons filling their height');
{
  // jsdom has no layout, so the rules are the pins (the same source-pin idiom as
  // the Svelte-source pins above): the loadout line layout must exist in exactly
  // ONE file for both surfaces that draw it (the Economy gear table and these
  // cards), and both icon rules size by HEIGHT with width:auto — the shape
  // WeaponCell and PlayerCard spell — never a forced square that letterboxes a
  // wide rifle inside its box.
  const css = {
    'public/style.css': readFileSync('public/style.css', 'utf8'),
    'public/style-m3a.css': readFileSync('public/style-m3a.css', 'utf8'),
    'public/style-m3b.css': readFileSync('public/style-m3b.css', 'utf8'),
    'src/lib/builtins/econ/EconRounds.svelte': readFileSync(
      'src/lib/builtins/econ/EconRounds.svelte',
      'utf8',
    ),
  };
  const ruleBody = (src, sel) => {
    const i = src.indexOf(sel);
    if (i < 0) return null;
    const open = src.indexOf('{', i);
    if (open < 0) return null;
    const close = src.indexOf('}', open);
    return close < 0 ? null : src.slice(open + 1, close);
  };
  const holders = Object.keys(css).filter((f) => /\.gear-list\s*\{/.test(css[f]));
  check(
    'the two-line layout rule is declared in exactly ONE file — the shared style.css',
    holders.length === 1 && holders[0] === 'public/style.css',
    JSON.stringify(holders),
  );
  const list = ruleBody(css['public/style.css'], '.gear-list {');
  const line = ruleBody(css['public/style.css'], '.gear-line {');
  const item = ruleBody(css['public/style.css'], '.gear-item {');
  check(
    'the shared layout is one column of wrapping rows of unbreakable items',
    /flex-direction:\s*column/.test(list || '') &&
      /flex-wrap:\s*wrap/.test(line || '') &&
      /white-space:\s*nowrap/.test(item || ''),
    `${list} | ${line} | ${item}`,
  );
  const m3b = css['public/style-m3b.css'];
  const ico = ruleBody(m3b, '\n.lo-ico {');
  check(
    'a card icon fills its height and keeps its aspect ratio (fixed height, width auto — no forced square)',
    !!ico && /height:\s*28px/.test(ico) && /width:\s*auto/.test(ico) && !/width:\s*\d/.test(ico),
    ico ? ico.replace(/\s+/g, ' ').trim() : '.lo-ico rule not found',
  );
  const pick = ruleBody(m3b, '.lo-pick .lo-ico {');
  check(
    'the loadout picker’s icons take the same treatment (24px tall, width auto)',
    !!pick && /height:\s*24px/.test(pick) && /width:\s*auto/.test(pick) && !/width:\s*\d/.test(pick),
    pick ? pick.replace(/\s+/g, ' ').trim() : '.lo-pick .lo-ico rule not found',
  );
  const iconsArea = ruleBody(m3b, '\n.lo-icons {');
  check(
    'the card’s icons area declares no layout of its own (no second spelling of the line rules)',
    !!iconsArea && !/display:|flex-wrap:|gap:/.test(iconsArea),
    iconsArea ? iconsArea.replace(/\s+/g, ' ').trim() : '.lo-icons rule not found',
  );
}

console.log('N3. first-run extraction: the loadout cards re-read the prices and catalog with no remount and no Settings button');
{
  // Mounted on a fresh install: no extracted prices, empty catalog.
  unmount();
  const wasValuesM = RULES.values;
  const wasAvailableM = RULES.pricesAvailable;
  RULES.pricesAvailable = false;
  RULES.values = null;
  bindings.handlers.GetEquipmentCatalog = () => [];
  const t3 = document.createElement('div');
  document.body.appendChild(t3);
  inst = mount(mod.default, { target: t3, props: { nav, openDocs: () => {}, query: RULES_TAB } });
  await sleep(150);
  const cardsM = () => [...t3.querySelectorAll('.lo-card')];
  check(
    'N3: the first-run mount shows the run-extraction note on every card',
    cardsM().length === 4 && cardsM().every((c) => /Read CS2 data in the CS2 data section/.test(c.textContent)),
  );
  // First-run extraction through the wrapper MapPackPrompt calls (not
  // this view's own copy of the re-read, which the signal below runs).
  RULES.pricesAvailable = wasAvailableM;
  RULES.values = wasValuesM;
  bindings.handlers.GetEquipmentCatalog = () => EQUIPMENT;
  bindings.handlers.ExtractAll = () => ({ steps: [] });
  const servicesM = await import(fileURL('src/lib/services.js'));
  await servicesM.extractAll('/cs2');
  await sleep(150);
  check(
    'N3: after first-run extraction the run-extraction note is gone without a remount',
    cardsM().length === 4 && cardsM().every((c) => !/Read CS2 data in the CS2 data section/.test(c.textContent)),
    cardsM().map((c) => c.textContent.replace(/\s+/g, ' ').slice(0, 80)).join(' || '),
  );
  check(
    'N3: the cards show dollar values again',
    cardsM().some((c) => /\$\d/.test(c.textContent)),
  );
  // The rule-change flag on the report: a run that moved the analysis
  // rules (changed equipment prices) kicks exactly ONE background
  // recompute after it ends; a run that did not kicks none — the same
  // "exactly once" shape the save chain pins above.
  const rcBeforeExtract = callCount('RecomputeAll');
  bindings.handlers.ExtractAll = () => ({ steps: [], rulesChanged: true });
  await servicesM.extractAll('/cs2');
  check(
    'N3: a rules-changing extraction kicks exactly one RecomputeAll',
    callCount('RecomputeAll') === rcBeforeExtract + 1,
    String(callCount('RecomputeAll') - rcBeforeExtract),
  );
  bindings.handlers.ExtractAll = () => ({ steps: [] });
  await servicesM.extractAll('/cs2');
  check(
    'N3: an extraction with unchanged rules kicks none',
    callCount('RecomputeAll') === rcBeforeExtract + 1,
    String(callCount('RecomputeAll') - rcBeforeExtract),
  );
  delete bindings.handlers.ExtractAll;
  unmount();
  t3.remove();
  inst = mount(mod.default, {
    target,
    props: { nav, openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]), query: RULES_TAB },
  });
  await sleep(150);
}


console.log('T. the sub-tabs: ?tab= selects them, absent/unknown falls back to Zones, a click writes the query back');
{
  // A REACTIVE query box: the container derives its tab from `query.tab`, and
  // a plain object gives that derived no reactive source to re-run on — the
  // driver could then only ever change tabs by REMOUNTING, which destroys the
  // very instance the round-trip pin is about. The box is a $state object, so
  // `q.tab = …` re-derives the panes exactly the way the router rewriting the
  // hash does, in place.
  writeFileSync(
    join(dir, 'querybox.js'),
    compileModule(
      'export const box = (init) => {\n  const s = $state(init);\n  return s;\n};',
      {
        filename: 'querybox.svelte.js',
        generate: 'client',
        runes: true,
      },
    ).js.code,
  );
  const { box: queryBox } = await import(fileURL(join(dir, 'querybox.js')));

  const mountWith = async (query) => {
    unmount(inst);
    const t = document.createElement('div');
    document.body.appendChild(t);
    inst = mount(mod.default, { target: t, props: { nav, openDocs: () => {}, query } });
    await sleep(60);
    return t;
  };
  const tabsOf = (t) => [...t.querySelectorAll('[role="tab"]')].map((b) => b.textContent.trim());
  const selectedOf = (t) => t.querySelector('[role="tab"][aria-selected="true"]')?.textContent.trim();
  // BOTH sub-tabs stay mounted: the inactive pane is hidden (display:none),
  // never destroyed. The zones audit found the `{#if}` this replaced killing
  // the editor instance — every unsaved edit died with it and switching back
  // remounted a clean pane — so these checks pin hidden-not-destroyed on
  // purpose. Do not flip them back to mutually-exclusive children.
  const paneOf = (t, sel) => t.querySelector(sel)?.closest('.ap-pane');
  const isShown = (p) => !!p && p.style.display === 'contents';
  const isHidden = (p) => !!p && p.style.display === 'none';

  // No ?tab= → Zones: today's #/zones behaviour, unchanged.
  let t = await mountWith(queryBox({}));
  check(
    'no ?tab= shows the Zones pane and hides the rules pane — both stay mounted',
    isShown(paneOf(t, '.stub-zones')) && isHidden(paneOf(t, 'section.panel')),
    `zones=${paneOf(t, '.stub-zones')?.style.display} rules=${paneOf(t, 'section.panel')?.style.display}`,
  );
  check(
    'the strip lists Zones and Parameters, Zones selected',
    JSON.stringify(tabsOf(t)) === JSON.stringify(['Zones', 'Parameters']) && selectedOf(t) === 'Zones',
    `${JSON.stringify(tabsOf(t))} / ${selectedOf(t)}`,
  );
  // The STRIP ELEMENT (owner: the top-level tab must use the tab element):
  // the container's own strip is `.tabs` + `role="tablist"` — the Match and
  // Profile views' first-level spelling — never the second-level `.subtabs`
  // strip the SubTabs component draws.
  check(
    'the strip is the top-level tab element (div.tabs[role=tablist] of .tab buttons), not the .subtabs strip',
    !!t.querySelector('.view > .tabs[role="tablist"]') &&
      t.querySelectorAll('.view > .tabs[role="tablist"] > button.tab').length === 2 &&
      !t.querySelector('.subtabs'),
    [...(t.querySelector('.view')?.children ?? [])].map((c) => c.className || c.tagName).join(' | ') || 'no view',
  );
  // The top strip is spelled once, in TabGroup (the one primitive), for Profile and Match alike.
  const stripSpelling =
    /<div class="tabs" role="tablist"/.test(readFileSync('src/lib/components/TabGroup.svelte', 'utf8')) &&
    /<TabGroup\b/.test(readFileSync('src/lib/views/PlayerProfile.svelte', 'utf8')) &&
    /<TabGroup\b/.test(readFileSync('src/lib/builtins/match/MatchTabs.svelte', 'utf8'));
  check(
    'the other top-level views draw their first-level strip with the same `.tabs` element (source)',
    stripSpelling,
    'PlayerProfile/MatchTabs draw their strip through TabGroup',
  );
  // The keyboard contract the element switch must NOT change: the arrow
  // keys move and select (roving tabindex), as the SubTabs strip had.
  navCalls.length = 0;
  const firstTab = t.querySelector('.view > .tabs[role="tablist"] > button.tab');
  if (firstTab) firstTab.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
  await sleep(20);
  const keyHash = navCalls[navCalls.length - 1] || '';
  check(
    'ArrowRight on the strip selects the next tab (the keyboard contract the SubTabs strip had)',
    !!firstTab && new URLSearchParams(keyHash.split('?')[1] || '').get('tab') === 'rules',
    keyHash || 'no nav call',
  );
  check(
    'the Zones child is embedded (its own header suppressed — the container header is the one h1)',
    t.querySelector('.stub-zones')?.getAttribute('data-embedded') === 'true' &&
      t.querySelectorAll('h1').length === 1,
    `h1s=${t.querySelectorAll('h1').length}`,
  );

  // An unknown ?tab= falls back the same way — the URL is never rejected.
  t = await mountWith(queryBox({ tab: 'nope' }));
  check(
    'an unknown ?tab= falls back to Zones',
    isShown(paneOf(t, '.stub-zones')) && isHidden(paneOf(t, 'section.panel')),
    selectedOf(t) || 'nothing selected',
  );

  // ?tab=rules → the rules pane shown, the zones pane hidden but PRESENT: a
  // destroyed editor would be absent here, which was the audit's finding.
  navCalls.length = 0;
  const rq = queryBox({ tab: 'rules', map: 'de_mirage', set: '7' });
  t = await mountWith(rq);
  check(
    '?tab=rules shows the Parameters pane and hides the zones pane (the editor stays mounted)',
    isShown(paneOf(t, 'section.panel')) && isHidden(paneOf(t, '.stub-zones')) && !!t.querySelector('.stub-zones'),
    `rules=${paneOf(t, 'section.panel')?.style.display} zones=${paneOf(t, '.stub-zones')?.style.display}`,
  );
  const zonesTab = [...t.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === 'Zones');
  click(zonesTab);
  await sleep(20);
  const h = navCalls[navCalls.length - 1] || '';
  const q = new URLSearchParams(h.split('?')[1] || '');
  check(
    'clicking Zones writes ?tab=zones back and keeps ?map/?set',
    h.startsWith('/zones?') &&
      q.get('tab') === 'zones' &&
      q.get('map') === 'de_mirage' &&
      q.get('set') === '7',
    h || 'no nav call',
  );

  // The round trip the `{#if}` used to break: the editor holds unsaved text
  // while the rules tab is on, the switch happens IN PLACE, and the SAME
  // instance comes back with it — a remount would come back empty, which is
  // the lost-edit regression this whole shape exists to prevent.
  const editorInput = () => t.querySelector('.stub-zones-input');
  type(editorInput(), 'Half-typed');
  await sleep(10);
  const instance = editorInput();
  rq.tab = 'zones';
  await sleep(40);
  check(
    'switching to Zones shows the editor pane in place (no confirmation — nothing was lost)',
    isShown(paneOf(t, '.stub-zones')) && isHidden(paneOf(t, 'section.panel')),
    `zones=${paneOf(t, '.stub-zones')?.style.display} rules=${paneOf(t, 'section.panel')?.style.display}`,
  );
  check(
    'the editor instance survives the switch holding its unsaved text (not remounted)',
    editorInput() === instance && editorInput()?.value === 'Half-typed',
    `same=${editorInput() === instance} value=${editorInput()?.value}`,
  );
  const rulesTab = [...t.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === 'Parameters');
  click(rulesTab);
  await sleep(20);
  rq.tab = 'rules';
  await sleep(40);
  check(
    'switching back to Parameters keeps the editor mounted, hidden and holding its text',
    isHidden(paneOf(t, '.stub-zones')) &&
      isShown(paneOf(t, 'section.panel')) &&
      editorInput() === instance &&
      editorInput()?.value === 'Half-typed',
    `zones=${paneOf(t, '.stub-zones')?.style.display} same=${editorInput() === instance} value=${editorInput()?.value}`,
  );
  unmount(inst);
  t.remove();
  inst = mount(mod.default, {
    target,
    props: { nav, openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]), query: RULES_TAB },
  });
  await sleep(60);
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
unmount();
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
