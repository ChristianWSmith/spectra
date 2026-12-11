import './compile-worker-node.mjs';
import { copyClosure } from './copy-closure.mjs';
// jsdom driver for the Settings view — the analysis-rules card's save
// flow (save = recompute, the metrics-save precedent), the surfaces
// this wave removed, and (w20) the icon-button wave + the plugin row
// and source row the plugin fixture finally makes observable:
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
//   C. Save = recompute: a save whose ruleVersion bumped kicks
//      RecomputeAll in the background — exactly once, with NO
//      confirmation dialog — and says so in the status slot.
//   D. Save honesty on the no-bump path: the server judged the values
//      identical → "No changes — the rules were already saved with
//      these values.", and NO recompute is kicked.
//   E. Parallel work: the 1..max numeric control in its OWN
//      "Background work" card (the import-scoped control is gone) —
//      bounds seeded from the backend, in-range values passed
//      verbatim, out-of-range clamped to the ceiling before the Set,
//      garbage clamped to 1 (never 0 — it would stall the budget).
//   E2. Memory headroom: the 0..max MB control BESIDE it in the same
//      card — backend-seeded bounds and value (1024 MB default), in-range
//      values passed verbatim in MB, above-ceiling clamped to the max
//      before the Set, garbage re-saving the current value (never 0 by
//      accident — that would silently switch the gate off).
//   N. Loadout editor + the four threshold cards: the card anatomy
//      (label · equipment icons · one-player value · five-player
//      threshold · Edit), the editor's five categories, the CS2
//      quantity caps (a second flashbang yes, a third no, a smoke never
//      shows a stepper), the §9 order block in BOTH directions with the
//      side named, Cancel discarding silently, Save handing the whole
//      loadout config over and kicking the recompute on a bump, and a
//      backend rejection keeping the dialog open with its reason.
//      N runs last, before the whole-run error tail.
//   F. No runtime errors over the whole run.
//   G. The panel order (DOM order = reading order), the two-wide
//      Background work | Updates pair, the About icon at the top of its
//      panel, and no replay loop-length control (the length is a constant).
//      G runs just BEFORE F's whole-run error check (F stays last —
//      H, I and J sit in front of it too).
//   H. Settings action buttons (w20 icon-wave): the About/Data/
//      Import-dirs/CS2-assets/Audio/Analysis-rules buttons — every
//      label still present WITH its decorative glyph (codicon-sync/
//      trash/folder/discard/download/check/save), its gating (disabled
//      while pristine / no install / defaults in effect / empty demo
//      list) and its title, except the import-dir remove row, which is
//      ICON-ONLY (empty textContent, codicon-trash, the dir aria-label
//      kept, the word surviving verbatim as its title).
//   I. Plugin rows (the pin gap this section closes — ListPlugins was
//      stubbed EMPTY, so a plugin row never rendered): a fixture
//      renders one row — its structure, the enable toggle's TEXT form
//      (aria-pressed + title, exempt from the icon rule), the Remove
//      action now ICON-ONLY (codicon-trash + aria-label + title, empty
//      textContent) — deliberately — and the shared ConfirmDialog flow
//      (cancel removes nothing; confirm calls RemovePlugin with the id
//      and the row leaves).
//   J. The plugin source row: the READ-ONLY path display (no free
//      typing — the placeholder input is gone) and the ONE native file
//      picker (w27 file-only: install takes a single
//      spectra-plugin.json) — Browse… with its search glyph and the
//      manifest-file tooltip filling the display, with Install handing
//      the shown path to InstallPlugin in each round and the button
//      leaving "Installing…" once the call resolves (the stall
//      regression: it must never stick).
//   K. Build plugin… (w23): the card-header trigger (codicon-export +
//      label riding the .row-between beside the Plugins heading), the
//      dialog's anatomy (the name field with its hint, the 1.0.0
//      version default, both TokenSelect fields with their
//      placeholders/aria), the USER-ORIGIN-ONLY offer (a mixed-origin
//      fixture never offers a built-in or plugin row in either picker),
//      chip picks landing in the fields, the Save gating (a name AND at
//      least one pick; codicon-save leads the label), the
//      BuildPluginBundle hand-off with exactly the picked ids and the
//      version, the native save defaulting to id-version.json with the
//      composed text landing and a successful save CLOSING the dialog
//      behind it (w26 — the native dialog closing is the confirmation;
//      no status line remains), a cancel resolving "" leaving the
//      dialog OPEN and silent with its state intact, the server-failure
//      error line keeping the dialog open (no save dialog invoked), and
//      the head ✕ closing the dialog. K runs after J, just before the
//      whole-run error tail.
//
// Backend semantics live in AnalyticsService.SetAnalysisConfig (the no-bump)
// and RecomputeAll (server-side behind-set resolution) — this covers
// the view wiring only.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it. From frontend/ run:
//   node --test test/settings.dom.mjs
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from './esm-dir-hook.mjs';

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
  'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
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
// the whole contract shape, SetAnalysisConfig echoes it back with a bumped
// version. pricesAvailable drives whether the four lo- cards show dollar
// figures or the "run extraction" note.
const RULES = {
  tradeWindowS: 5,
  tradeOppDistance: 1000,
  ruleVersion: 3,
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
const EQUIPMENT = [
  { id: 'Galil AR', category: 'primary', price: 1800 },
  { id: 'AK-47', category: 'primary', price: 2700 },
  { id: 'MP9', category: 'primary', price: 1250 },
  { id: 'Glock-18', category: 'secondary', price: 200 },
  { id: 'Kevlar + Helmet', category: 'armor', price: 1000 },
  { id: 'Flashbang', category: 'utility', price: 200 },
  { id: 'Smoke Grenade', category: 'utility', price: 300 },
  { id: 'HE Grenade', category: 'utility', price: 300 },
  { id: 'Decoy Grenade', category: 'utility', price: 50 },
  { id: 'Molotov', category: 'utility', price: 400 },
  { id: 'Defuse Kit', category: 'kit', price: 400 },
  // The Miscellaneous category's second item: buyable on BOTH sides, so
  // the T-side editor still has a row under that heading.
  { id: 'Zeus x27', category: 'kit', price: 200 },
];
// setConfigImpl: section C runs the default (a real bump — the version
// the form loaded is 3, the answer carries 4); section D scripts the
// no-bump answer (the server's current row, version 4 after C's save).
let setConfigImpl = (c) => ({ ...RULES, ...c, ruleVersion: RULES.ruleVersion + 1 });
bindings.handlers.GetAnalysisConfig = () => ({ ...RULES });
bindings.handlers.SetAnalysisConfig = (c) => setConfigImpl(c);
bindings.handlers.GetEquipmentCatalog = () => EQUIPMENT;
// RecomputeAll answers at SUBMISSION (services.js) with the honest
// {submitted, skipped, total}; section C asserts it is kicked exactly
// once and section D that a no-bump save never kicks it.
bindings.handlers.RecomputeAll = () => ({ submitted: 3, skipped: 1, total: 4 });

// --- Compile Settings + its components ---------------------------------
const dir = join('.dom-cache', 'settings');
// The modules the view reaches are copied by closure (test/copy-closure.mjs); the rewrites below
// name the copies beside this bundle.
copyClosure({
  dir,
  entries: [
  'views/Settings.svelte',
  'components/ConfirmDialog.svelte',
  'components/Dialog.svelte',
  'components/HelpButton.svelte',
  'components/LoadBox.svelte',
  'components/PluginBuildDialog.svelte',
  'components/Popover.svelte',
  'components/StatusChip.svelte',
  'components/TokenSelect.svelte',
  'listnav.js',
  ],
});
mkdirSync(dir, { recursive: true });

const svelteCompile = (src, filename, out) => {
  // Every compiled file sits beside its closure copies: a src/lib module (../x.js) is the sibling copy.
  const code = compile(src.replace(/from '\.\.\//g, "from './"), { filename, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
};
const fileURL = (p) => pathToFileURL(p).href;

// StatusChip (no imports) → local bundle.
svelteCompile(
  readFileSync('src/lib/components/StatusChip.svelte', 'utf8'),
  'StatusChip.svelte',
  join(dir, 'statuschip.js'),
);
// ConfirmDialog imports Dialog → point at the local bundle; its strings
// catalog import resolves from the real tree (Strings Stage 3 plumbing).
const cdSrc = readFileSync('src/lib/components/ConfirmDialog.svelte', 'utf8')
  .replace("import Dialog from './Dialog.svelte';", "import Dialog from './dialog.js';")
  .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`);
svelteCompile(
  readFileSync('src/lib/components/Dialog.svelte', 'utf8'),
  'Dialog.svelte',
  join(dir, 'dialog.js'),
);
svelteCompile(cdSrc, 'ConfirmDialog.svelte', join(dir, 'confirmdialog.js'));

// HelpButton — the shared header `?` (help-buttons wave, 2026-11-15):
// the header's button is this component; its strings catalog import
// resolves from the real tree like every other ../ module above.
svelteCompile(
  readFileSync('src/lib/components/HelpButton.svelte', 'utf8').replace(
    "from '../strings/index.js'",
    `from '${fileURL('src/lib/strings/index.js')}'`,
  ),
  'HelpButton.svelte',
  join(dir, 'helpbutton.js'),
);

// Build-plugin dialog (w23): Popover is TokenSelect's leaf (compiled
// like reports.dom.mjs), TokenSelect the chip input, and
// PluginBuildDialog the dialog itself — Dialog resolves to the local
// bundle above, everything else (strings, services, save) to the real
// tree so the driver drives the same module instances the view does.
svelteCompile(
  readFileSync('src/lib/components/Popover.svelte', 'utf8'),
  'Popover.svelte',
  join(dir, 'popover.js'),
);
const tokenSelectSrc = readFileSync('src/lib/components/TokenSelect.svelte', 'utf8')
  .replace("from './Popover.svelte'", "from './popover.js'")
  .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`);
svelteCompile(tokenSelectSrc, 'TokenSelect.svelte', join(dir, 'tokenselect.js'));
const buildDlgSrc = readFileSync('src/lib/components/PluginBuildDialog.svelte', 'utf8')
  .replace("from './Dialog.svelte'", "from './dialog.js'")
  .replace("from './TokenSelect.svelte'", "from './tokenselect.js'")
  .replace("from './ErrorBanner.svelte'", "from './components/ErrorBanner.js'")
  .replace("from '../services.js'", `from '${fileURL('src/lib/services.js')}'`)
  .replace("from '../save.js'", `from '${fileURL('src/lib/save.js')}'`)
  .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`);
svelteCompile(buildDlgSrc, 'PluginBuildDialog.svelte', join(dir, 'plugindialog.js'));

// Settings → its plain-ESM imports resolve from the real module
// locations (absolute URLs); its components from the local bundles.
// The bindings import ('../../../bindings/github.com/…') is caught by
// the resolve hook (specifier includes 'bindings/github.com') — left as-is.
const rewrite = (src, from, to) => src.split(`from '${from}'`).join(`from '${to}'`);
let settSrc = readFileSync('src/lib/views/Settings.svelte', 'utf8');
for (const rel of [
  'services.js', 'assets.js', 'fmt.js', 'definitions.js', 'theme.js', 'fontsize.js', 'colorblind.js', 'appear.js',
  'cssoverrides.js', 'cssoverrides-apply.js',
  'replay/audio.js', 'replay/sfx.js', 'strings/index.js', 'nav.js',
]) {
  settSrc = rewrite(settSrc, `../${rel}`, fileURL(`src/lib/${rel}`));
}
settSrc = rewrite(settSrc, '../components/StatusChip.svelte', './statuschip.js');
// The CSS override editor: SourceEditor with Monaco swapped for its textarea fallback
// (Monaco does not load under jsdom; the id and bound value are the same either way).
svelteCompile(
  readFileSync('src/lib/components/SourceEditor.svelte', 'utf8')
    .replace("from '../editor/monaco.js'", `from '${fileURL('src/lib/editor/monaco.js')}'`)
    .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`),
  'SourceEditor.svelte',
  join(dir, 'sourceeditor.js'),
);
settSrc = rewrite(settSrc, '../components/SourceEditor.svelte', './sourceeditor.js');
settSrc = rewrite(settSrc, '../components/ConfirmDialog.svelte', './confirmdialog.js');
settSrc = rewrite(settSrc, '../components/HelpButton.svelte', './helpbutton.js');
settSrc = rewrite(settSrc, '../components/PluginBuildDialog.svelte', './plugindialog.js');
// The map list reads through the real services (the generic component bundle stubs them).
svelteCompile(
  readFileSync('src/lib/components/MapChoices.svelte', 'utf8')
    .replace("from '../services.js'", `from '${fileURL('src/lib/services.js')}'`)
    .replace("from '../listnav.js'", `from '${fileURL('src/lib/listnav.js')}'`)
    .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`)
    .replace("from './Popover.svelte'", "from './popover.js'"),
  'MapChoices.svelte',
  join(dir, 'mapchoices.js'),
);
svelteCompile(readFileSync('src/lib/components/Popover.svelte', 'utf8'), 'Popover.svelte', join(dir, 'popover.js'));
settSrc = rewrite(settSrc, '../components/MapChoices.svelte', './mapchoices.js');
// The load state (a runes module) and the shell (a component) the view imports, compiled beside it.
writeFileSync(join(dir, 'loadstate.svelte.js'), compileModule(readFileSync('src/lib/loadstate.svelte.js', 'utf8'), { filename: 'loadstate.svelte.js', generate: 'client' }).js.code);
svelteCompile(readFileSync('src/lib/components/LoadBox.svelte', 'utf8').replace("from '../componentruntime/sizememory.js'", `from '${fileURL('src/lib/componentruntime/sizememory.js')}'`), 'LoadBox.svelte', join(dir, 'loadbox.js'));
settSrc = settSrc.replace("from '../loadstate.svelte.js'", `from '${fileURL(join(dir, 'loadstate.svelte.js'))}'`).replace("from '../components/LoadBox.svelte'", "from './loadbox.js'");
svelteCompile(settSrc.replace(/from '\.\.\/components\/(\w+)\.svelte'/g, "from './components/$1.js'").replace(/from '\.\.\//g, "from './"), 'Settings.svelte', join(dir, 'settings-bundle.js'));

const { mount, unmount } = await import('svelte');
// Settings reads its staged rule edits from the viewstate registry (the
// accepted-but-uncommitted loadouts behind the saved/unsaved chips), so
// the driver resets it before the first mount — the convention every
// registry-using driver follows (AGENTS "State placement").
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
viewstate.resetViewState();
const mod = await import(pathToFileURL(join(dir, 'settings-bundle.js')).href);
const target = document.createElement('div');
document.body.appendChild(target);
let inst = mount(mod.default, {
  target,
  props: { openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]) },
});

// First paint (synchronous, before any read lands): every card draws its frame and controls at once; the
// data cards carry a pending marker in the body, and nothing holds the view behind a spinner (owner rule).
const firstPaint = {
  panels: target.querySelectorAll('section.panel').length,
  pending: target.querySelectorAll('.sett-pending[aria-busy="true"]').length,
  holds: target.querySelectorAll('.sett-hold, .load-busy').length,
  controls: target.querySelectorAll('input, select, button').length,
};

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
check(
  'the map list reads the probe: one compact line with the selected count',
  /Maps: 1 selected/.test(document.querySelector('.maps-choice .maps-line')?.textContent || '') &&
    !document.querySelector('.maps-choice [role="alert"]') &&
    !document.querySelector('.maps-panel'),
  document.querySelector('.maps-choice')?.textContent,
);
check(
  'first paint: the cards draw at once with pending markers and controls, no hold (no sett-hold, no load-busy)',
  firstPaint.panels >= 2 && firstPaint.pending >= 2 && firstPaint.holds === 0 && firstPaint.controls > 0,
  JSON.stringify(firstPaint),
);
// textContent collapses nothing — template line breaks survive as
// whitespace runs, so match against a single-space-normalized copy.
const body = () => document.body.textContent.replace(/\s+/g, ' ');
const callCount = (m) => bindings.callCount(m);
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const type = (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
};
const saveBtn = () => $('button').find((b) => b.textContent.includes('Save rules'));
const tradeInput = () => document.getElementById('sett-trade');
const rulesCard = () =>
  $('section.panel').find((s) => {
    const h = s.querySelector('h2');
    return h && h.textContent.includes('Analysis rules');
  });

console.log('A. pristine gating + card shape: Save disabled, "No changes", no version display');
{
  const save = saveBtn();
  check('Save present', !!save);
  check('Save disabled while pristine', save && save.disabled, String(save && save.disabled));
  check(
    'honest "No changes" copy shown',
    body().includes('No changes — the rules above are already saved.'),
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
    ['sett-trade', 'sett-trade-dist'].every((id) => document.getElementById(id)) &&
      !document.getElementById('sett-full') &&
      !document.getElementById('sett-force'),
    ['sett-trade', 'sett-trade-dist']
      .filter((id) => !document.getElementById(id))
      .join(','),
  );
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
    const saves = btns.filter((b) => b.textContent.includes('Save rules'));
    check(
      'Save rules is the card\'s only SAVE (the four Edits are card controls, no re-run controls)',
      saves.length === 1 && btns.length === 5 &&
        !btns.some((b) => /Re-run|Re-running/.test(b.textContent)),
      btns.map((b) => b.textContent.trim()).join(' | '),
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
  check('"No changes" back after revert', body().includes('No changes — the rules above are already saved.'));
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
    body().includes('matches behind the new rules recompute in the background'),
  );
  check(
    'never the no-changes claim after a bump',
    !body().includes('No changes — the rules were already saved with these values.'),
  );
  check('Save disarmed after save (pristine re-snapshotted)', saveBtn() && saveBtn().disabled);
  check(
    'no per-match RecomputeAnalysis path',
    callCount('RecomputeAnalysis') === 0,
    String(callCount('RecomputeAnalysis')),
  );
}

console.log('D. save honesty: a no-bump save says "No changes" and kicks no recompute');
{
  // The server judges the values identical: it returns its current row
  // untouched — version 4, the bump C's save landed on.
  setConfigImpl = (c) => ({ ...c, ruleVersion: 4 });
  type(tradeInput(), '9');
  await sleep(10);
  check('edit armed Save for the no-bump save', saveBtn() && !saveBtn().disabled);
  click(saveBtn());
  await sleep(50);
  check(
    'no-bump save says "No changes", never the recompute note',
    body().includes('No changes — the rules were already saved with these values.') &&
      !body().includes('recompute in the background'),
  );
  check(
    'no recompute kicked on a no-bump save',
    callCount('RecomputeAll') === 1,
    String(callCount('RecomputeAll')),
  );
  check('Save disarmed after save (pristine re-snapshotted)', saveBtn() && saveBtn().disabled);
}

console.log('E. parallel work: 1..max numeric control in its own Background work card');
{
  const pwInput = () => document.getElementById('sett-parallel-work');
  const pwSets = () => bindings.calls.filter((c) => c.method === 'SetParallelWork');
  check('control present in the Background work card', !!pwInput());
  check('label names it honestly', body().includes('Parallel work'));
  check('min = 1 (the one-at-a-time floor)', pwInput() && pwInput().min === '1', pwInput() && String(pwInput().min));
  check('max = the backend ceiling (4)', pwInput() && pwInput().max === '4', pwInput() && pwInput().max);
  check('value seeded from the backend read', pwInput() && pwInput().value === '1', pwInput() && pwInput().value);
  check('the hint names this machine’s parallelism as the maximum', body().includes('Maximum 4, this machine’s parallelism.'));
  check('no Set call on plain mount', pwSets().length === 0, String(pwSets().length));
  check('old import-scoped control gone', !document.getElementById('sett-concurrent-imports'));

  // An in-range change reaches the backend verbatim.
  type(pwInput(), '3');
  pwInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check(
    'SetParallelWork(3) for an in-range value',
    pwSets().length === 1 && JSON.stringify(pwSets()[0].args) === '[3]',
    JSON.stringify(pwSets().map((c) => c.args)),
  );

  // An out-of-range value clamps to the ceiling BEFORE it reaches Go,
  // and the input snaps to what was actually stored.
  type(pwInput(), '99');
  pwInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('99 clamps to max (4)', pwSets().length === 2 && JSON.stringify(pwSets()[1].args) === '[4]', JSON.stringify(pwSets().map((c) => c.args)));
  check('input snaps to the clamped value', pwInput().value === '4', pwInput().value);

  // Garbage (a number input yields "" for it) clamps to the floor —
  // never 0, which would stall every heavy task.
  type(pwInput(), 'banana');
  pwInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('non-numeric clamps to 1', pwSets().length === 3 && JSON.stringify(pwSets()[2].args) === '[1]', JSON.stringify(pwSets().map((c) => c.args)));
  check('input snaps to 1', pwInput().value === '1', pwInput().value);
}

console.log('E2. memory headroom: the 0..max MB control beside Parallel work, same card');
{
  const mhInput = () => document.getElementById('sett-memory-headroom');
  const mhSets = () => bindings.calls.filter((c) => c.method === 'SetMemoryHeadroom');
  check('control present in the Background work card', !!mhInput());
  check('label names it honestly', body().includes('Memory headroom'));
  check('min = 0 (0 = the gate off, a legal reading)', mhInput() && mhInput().min === '0', mhInput() && String(mhInput().min));
  check('max = the backend ceiling (1048576)', mhInput() && mhInput().max === '1048576', mhInput() && mhInput().max);
  check('value seeded from the backend read (1024 MB default)', mhInput() && mhInput().value === '1024', mhInput() && mhInput().value);
  check('hint spells out the units and 0 = never wait', body().includes('Free memory (MB) that must stay available before work starts. 0 = never wait.'));
  check('no Set call on plain mount', mhSets().length === 0, String(mhSets().length));

  // An in-range change reaches the backend verbatim, in MB.
  type(mhInput(), '4096');
  mhInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check(
    'SetMemoryHeadroom(4096) for an in-range value',
    mhSets().length === 1 && JSON.stringify(mhSets()[0].args) === '[4096]',
    JSON.stringify(mhSets().map((c) => c.args)),
  );

  // Above the ceiling clamps BEFORE it reaches Go (never a value the
  // control cannot show), and the input snaps to what was stored.
  type(mhInput(), '2000000');
  mhInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('2000000 clamps to max (1048576)', mhSets().length === 2 && JSON.stringify(mhSets()[1].args) === '[1048576]', JSON.stringify(mhSets().map((c) => c.args)));
  check('input snaps to the clamped value', mhInput().value === '1048576', mhInput().value);

  // Garbage snaps back to the CURRENT value rather than falling to the
  // floor — the floor here would silently switch the gate off.
  type(mhInput(), 'banana');
  mhInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('non-numeric re-saves the current value (never 0 by accident)', mhSets().length === 3 && JSON.stringify(mhSets()[2].args) === '[1048576]', JSON.stringify(mhSets().map((c) => c.args)));
  check('input snaps back to 1048576', mhInput().value === '1048576', mhInput().value);
}

console.log('F. the header `?` opens the guide at the settings section (help-buttons)');
{
  // The shared HelpButton: Settings' header gained the .spacer it never
  // had, and the `?` is its LAST element — one per view header, primary
  // chrome only.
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
    'clicking it opens the guide at the settings section (openDocs)',
    (globalThis.__docs || []).length === docs0 + 1 && (globalThis.__docs || []).at(-1) === 'settings',
    JSON.stringify((globalThis.__docs || []).slice(docs0)),
  );
}

console.log('G. the panel order, the two-wide pair, the About icon, and no replay loop setting');
{
  const panelsNow = [...document.querySelectorAll('section.panel')];
  const headingOf = (sec) => sec.querySelector('h2')?.textContent.trim() ?? '';
  const order = panelsNow.map(headingOf);
  const EXPECTED = ['About', 'Appearance', 'Audio & voice', 'Analysis rules', 'Import dirs', 'Data', 'Background work', 'CS2 data', 'Plugins', 'Custom CSS'];
  check('the panels read in the planned order (DOM order = reading order)', JSON.stringify(order) === JSON.stringify(EXPECTED), JSON.stringify(order));
  check('no Updates panel: the update check lives in About', !panelsNow.some((p) => headingOf(p) === 'Updates'));
  const pairs = [...document.querySelectorAll('.sett-pair')].map((p) => [...p.children].map((c) => headingOf(c)));
  check('Import dirs and Data sit side by side in their own .sett-pair', JSON.stringify(pairs[0]) === JSON.stringify(['Import dirs', 'Data']), JSON.stringify(pairs));
  check('Background work and CS2 data sit side by side', JSON.stringify(pairs[1]) === JSON.stringify(['Background work', 'CS2 data']), JSON.stringify(pairs));
  const about = panelsNow.find((p) => headingOf(p) === 'About');
  const mark = about?.querySelector(':scope > img.sett-about-mark');
  check('About: the heading, then the Spectra logo inside its panel', !!mark && mark.previousElementSibling?.tagName === 'H2' && mark.getAttribute('src') === '/logo.png');
  check('About sits at the top of the page, before Appearance', panelsNow.indexOf(about) === 0);
  check('About holds the update button (inside its panel, not in a separate card)', !!about?.querySelector('button') && [...about.querySelectorAll('button')].some((b) => b.textContent.includes('Check for Updates…')));
  check('no Replay panel and no loop-length control', !panelsNow.some((p) => headingOf(p) === 'Replay') && !document.getElementById('sett-loop-secs') && !body().includes('Loop length'));
  check('no loop_secs write on a plain mount', bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'loop_secs').length === 0);
}

console.log('H0. Audio & voice: each fader row has its starting-mute button; a click writes the mute pref');
{
  const audio = () => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'Audio & voice');
  const muteBtn = (label) => audio()?.querySelector(`button[aria-label="${label}"]`);
  const setsOf = (key) => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === key);
  check(
    'Audio & voice carries a mute button for each of the six buckets',
    ['Mute voice', 'Mute guns', 'Mute utility', 'Mute c4', 'Mute announcer', 'Mute footsteps'].every((l) => !!muteBtn(l)),
  );
  check('footsteps start muted by default (pressed)', muteBtn('Mute footsteps')?.getAttribute('aria-pressed') === 'true');
  check('guns start unmuted by default (not pressed)', muteBtn('Mute guns')?.getAttribute('aria-pressed') === 'false');
  muteBtn('Mute guns').click();
  await sleep(20);
  check('the guns mute is pressed and writes mute_guns = true', muteBtn('Mute guns')?.getAttribute('aria-pressed') === 'true' && setsOf('mute_guns').at(-1)?.args[1] === true, JSON.stringify(setsOf('mute_guns')));
  muteBtn('Mute guns').click();
  await sleep(20);
  check('a second click writes mute_guns = false', setsOf('mute_guns').at(-1)?.args[1] === false);
  check('the sound-effects note points at the CS2 data panel below', !body().includes('CS2 data above'));
}

console.log('H. Settings action buttons (w20 icon-wave: the label keeps its glyph, the remove row goes icon-only)');
{
  const byText = (t) => $('button').find((b) => b.textContent.includes(t));
  const glyph = (btn, name) =>
    !!btn && !!btn.querySelector(`.codicon.codicon-${name}[aria-hidden="true"]`);
  // 16 — About
  const upd = byText('Check for Updates…');
  check(
    'About: Check for Updates… keeps its label and gains codicon-sync',
    !!upd &&
      upd.closest('section.panel')?.querySelector('h2')?.textContent === 'About' &&
      upd.classList.contains('btn') &&
      !upd.disabled &&
      glyph(upd, 'sync') &&
      upd.textContent.includes('Check for Updates…'),
    upd ? upd.outerHTML.slice(0, 220) : 'missing',
  );
  // 15 — Data
  const free = byText('Free all demo copies');
  check(
    'Data: Free all demo copies keeps its label + codicon-trash, .btn.danger, its title, disabled on an empty list',
    !!free &&
      free.classList.contains('danger') &&
      free.title === 'No demo copies to free' &&
      free.disabled &&
      glyph(free, 'trash') &&
      free.textContent.includes('Free all demo copies'),
    free ? `${free.className} · title=${free.title} · disabled=${free.disabled}` : 'missing',
  );
  // 12 — Import dirs remove row (ICON-ONLY: the word survives as aria-label + title)
  const dirRow = $('.sett-dir-row')[0];
  const dirRm = dirRow && dirRow.querySelector('button');
  check(
    'Import dirs: the row remove is icon-only — codicon-trash, no text, dir aria-label kept, the word as its title',
    !!dirRm &&
      !dirRm.textContent.trim() &&
      glyph(dirRm, 'trash') &&
      dirRm.classList.contains('danger') &&
      dirRm.getAttribute('aria-label') === 'Remove /demos' &&
      dirRm.title === 'Remove',
    dirRm ? dirRm.outerHTML.slice(0, 260) : 'no import-dir row',
  );
  // 13 / 14 — Add folder… / Reset to defaults
  const add = byText('Add folder…');
  check(
    'Import dirs: Add folder… keeps its label and gains codicon-folder',
    !!add && !add.disabled && glyph(add, 'folder') && add.textContent.includes('Add folder…'),
    add ? add.outerHTML.slice(0, 220) : 'missing',
  );
  const reset = byText('Reset to defaults');
  check(
    'Import dirs: Reset to defaults keeps its label + codicon-discard, disabled while the defaults are in effect',
    !!reset && reset.disabled && glyph(reset, 'discard') && reset.textContent.includes('Reset to defaults'),
    reset ? `disabled=${reset.disabled}` : 'missing',
  );
  // 10 / 11 — CS2 assets
  const choose = byText('Choose folder…');
  check(
    'CS2 data: Choose folder… keeps its label and gains codicon-folder',
    !!choose && !choose.disabled && glyph(choose, 'folder') && choose.textContent.includes('Choose folder…'),
    choose ? choose.outerHTML.slice(0, 220) : 'missing',
  );
  const extract = byText('Read CS2 data');
  check(
    'CS2 data: Read CS2 data keeps its label + codicon-download (disabled: no install found)',
    !!extract &&
      extract.disabled &&
      glyph(extract, 'download') &&
      extract.textContent.includes('Read CS2 data'),
    extract ? `disabled=${extract.disabled}` : 'missing',
  );
  // 8 — Audio
  const audio = byText('Run audio self-test');
  check(
    'Audio: Run audio self-test keeps its label and gains codicon-check',
    !!audio && !audio.disabled && glyph(audio, 'check') && audio.textContent.includes('Run audio self-test'),
    audio ? audio.outerHTML.slice(0, 220) : 'missing',
  );
  // 7 — Analysis rules (the shared saveBtn() finder is text-based)
  const save = saveBtn();
  check(
    'Analysis rules: Save rules keeps its label + codicon-save (disabled while pristine)',
    !!save && save.disabled && glyph(save, 'save') && save.textContent.includes('Save rules'),
    save ? `disabled=${save.disabled}` : 'missing',
  );
}

console.log('I. plugin rows (the fixture renders them — structure, the text toggle, the icon-only Remove, the confirm flow)');
{
  const rows = $('.plugin-row');
  check('the fixture renders exactly one plugin row', rows.length === 1, String(rows.length));
  const row = rows[0];
  const btns = row ? [...row.querySelectorAll('button')] : [];
  check(
    'the row offers exactly two controls (the enable toggle + the Remove action)',
    btns.length === 2,
    btns.map((b) => b.textContent.trim() || b.getAttribute('aria-label')).join(' | '),
  );
  const toggle = btns[0];
  const rm = btns[1];
  check(
    'the toggle keeps its TEXT form: "Enabled" + aria-pressed + its hint title + .on',
    !!toggle &&
      toggle.textContent.trim() === 'Enabled' &&
      toggle.getAttribute('aria-pressed') === 'true' &&
      toggle.title === 'Disable plugin' &&
      toggle.classList.contains('on'),
    toggle ? toggle.outerHTML.slice(0, 240) : 'no toggle',
  );
  check(
    'the row names the plugin and all three contributed counts (one component, singular)',
    !!row &&
      row.textContent.includes('Demo') &&
      row.textContent.includes('demo · v1.0.0') &&
      row.textContent.includes('0 metrics') &&
      row.textContent.includes('0 templates') &&
      row.textContent.includes('1 component') &&
      !row.textContent.includes('1 components'),
    row ? row.textContent.replace(/\s+/g, ' ').slice(0, 160) : 'no row',
  );
  check(
    'the Remove action is ICON-ONLY: codicon-trash, empty text, aria-label + title carrying the word',
    !!rm &&
      !rm.textContent.trim() &&
      rm.classList.contains('danger') &&
      !!rm.querySelector('.codicon.codicon-trash[aria-hidden="true"]') &&
      rm.getAttribute('aria-label') === 'Remove plugin' &&
      rm.title === 'Remove this plugin and its bundle from disk',
    rm ? rm.outerHTML.slice(0, 300) : 'no Remove button',
  );

  // The confirm flow (doRemove → the shared ConfirmDialog): dismissal is
  // always cancel; only the confirm button reaches RemovePlugin.
  click(rm);
  await sleep(20);
  const cfBtn = (label) => {
    const bar = $('.cf-actions')[0];
    return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
  };
  check(
    'Remove opens the shared ConfirmDialog naming the plugin and its id',
    $('.cf-actions').length === 1 &&
      body().includes('Remove plugin?') &&
      body().includes('(demo)'),
    String($('.cf-actions').length),
  );
  click(cfBtn('Cancel'));
  await sleep(20);
  check(
    'Cancel dismisses the prompt and removes nothing (row intact, no call)',
    $('.cf-actions').length === 0 &&
      callCount('RemovePlugin') === 0 &&
      $('.plugin-row').length === 1,
    `dlg=${$('.cf-actions').length} calls=${callCount('RemovePlugin')} rows=${$('.plugin-row').length}`,
  );
  const rm2 = $('.plugin-row')[0]?.querySelectorAll('button')[1];
  click(rm2);
  await sleep(20);
  const confirmBtn = [...$('.cf-actions')[0].querySelectorAll('button')].find((b) =>
    b.classList.contains('danger'),
  );
  check(
    'the confirm button keeps the caller’s label ("Remove") and the danger class',
    !!confirmBtn && confirmBtn.textContent.trim() === 'Remove',
    confirmBtn ? confirmBtn.outerHTML.slice(0, 160) : 'no confirm button',
  );
  click(confirmBtn);
  await sleep(50);
  const removed = bindings.calls.filter((c) => c.method === 'RemovePlugin');
  check(
    'confirming calls RemovePlugin with the plugin id and the row leaves',
    removed.length === 1 &&
      removed[0].args[0] === 'demo' &&
      $('.plugin-row').length === 0,
    JSON.stringify({ calls: removed.map((c) => c.args), rows: $('.plugin-row').length }),
  );
}

console.log('J. the plugin source row: the read-only display, the ONE file picker and the install flow');
{
  const input = $('.sett-plugin-path')[0];
  check(
    'the source is a READ-ONLY display — no free typing, no placeholder left',
    !!input && input.readOnly && input.placeholder === '',
    input ? input.outerHTML.slice(0, 240) : 'missing',
  );
  const browse = $('button').find((b) => b.textContent.includes('Browse…'));
  check(
    'Browse… is THE picker: label + codicon-search glyph + the manifest-file tooltip',
    !!browse &&
      !browse.disabled &&
      !!browse.querySelector('.codicon.codicon-search[aria-hidden="true"]') &&
      browse.textContent.includes('Browse…') &&
      browse.title === 'Choose the spectra-plugin.json file to install',
    browse ? browse.outerHTML.slice(0, 260) : 'missing',
  );
  // w27 file-only: ONE affordance — the folder picker (browsePlugin) and
  // the icon-only file twin are both gone, so the source row holds
  // exactly Browse… + Install.
  const rowBtns = input ? [...input.closest('.row-between').querySelectorAll('button')] : [];
  check(
    'the source row is Browse… + Install only (the folder picker and the icon-only file button are gone)',
    rowBtns.length === 2 &&
      rowBtns[0].textContent.includes('Browse…') &&
      rowBtns[1].textContent.includes('Install from path'),
    `buttons=${rowBtns.length} labels=${rowBtns.map((b) => b.textContent.trim()).join('|')}`,
  );
  const install = $('button').find((b) => b.textContent.includes('Install from path'));
  check(
    'Install from path is unchanged and gated on a picked path',
    !!install && install.disabled,
    install ? `disabled=${install.disabled}` : 'missing',
  );

  // One round: the file pick lands in the read-only display, then the
  // install of the path showing.
  click(browse);
  await sleep(20);
  check(
    'the manifest-file pick lands in the read-only display and arms Install',
    !!input && input.value === '/srv/spectra-plugin.json' && !!install && !install.disabled,
    `value=${input && input.value} disabled=${install && install.disabled}`,
  );
  click(install);
  await sleep(50);
  let installs = bindings.calls.filter((c) => c.method === 'InstallPlugin');
  check(
    'Install hands the picked manifest-file path to InstallPlugin',
    installs.length === 1 && installs[0].args[0] === '/srv/spectra-plugin.json',
    JSON.stringify(installs.map((c) => c.args)),
  );
  check(
    'the display clears after the install and the status says what landed',
    !!input && input.value === '' && body().includes('Installed demo.'),
    `value=${input && input.value}`,
  );
  // The stall regression (w27): "Installing…" is the in-flight word of
  // this button — once InstallPlugin resolves it must read Install from
  // path again (disabled only because the cleared display has no path),
  // never stick on Installing….
  // The label swap keeps both words in the DOM (the hidden stage holds its
  // width), so the check reads only the visible stage.
  const visibleInstall = install
    ? [...install.querySelectorAll('.swap-label > span:not(.swap-off)')].map((n) => n.textContent).join('')
    : '';
  check(
    'the button leaves Installing… once the call resolves (the reported stall must not recur)',
    !!install && visibleInstall.includes('Install from path') && !visibleInstall.includes('Installing'),
    install ? `text=${visibleInstall.trim()} disabled=${install.disabled}` : 'missing',
  );

  // A second round: the row re-arms from a fresh pick and installs again.
  click(browse);
  await sleep(20);
  check(
    'a second file pick re-arms the same display',
    !!input && input.value === '/srv/spectra-plugin.json' && !!install && !install.disabled,
    `value=${input && input.value}`,
  );
  click(install);
  await sleep(50);
  installs = bindings.calls.filter((c) => c.method === 'InstallPlugin');
  check(
    'the second install hands the manifest-file path to InstallPlugin again',
    installs.length === 2 && installs[1].args[0] === '/srv/spectra-plugin.json',
    JSON.stringify(installs.map((c) => c.args)),
  );
}

console.log('K. Build plugin… (w23): the trigger, anatomy, user-only offer; the save hand-off closes on success (w26), cancel/error stay open');
{
  const dlg = () => document.querySelector('[role="dialog"]');
  const openDialog = async () => {
    const trig = $('button').find((b) => b.textContent.includes('Build plugin…'));
    click(trig);
    await sleep(150); // the dialog mount + both catalog reads
    return dlg();
  };

  // 1/2 — the trigger: label + codicon-export leading it, riding the
  // Plugins card's header row (the .row-between beside the heading),
  // clear of the Browse/file/Install source row.
  const trig = $('button').find((b) => b.textContent.includes('Build plugin…'));
  check(
    'the Build plugin… trigger carries its label with codicon-export leading',
    !!trig &&
      !!trig.querySelector('.codicon.codicon-export[aria-hidden="true"]') &&
      trig.textContent.includes('Build plugin…'),
    trig ? trig.outerHTML.slice(0, 220) : 'missing',
  );
  {
    const headRow = trig && trig.closest('.row-between');
    const card = $('section.panel').find((s) => s.textContent.includes('Install from path'));
    const pathInput = card && card.querySelector('.sett-plugin-path');
    const installRow = pathInput && pathInput.closest('.row-between');
    check(
      'the trigger rides the card header row beside the Plugins heading, not the install row',
      !!headRow &&
        !!headRow.querySelector('h2') &&
        headRow.querySelector('h2').textContent.includes('Plugins') &&
        !!installRow &&
        !installRow.contains(trig),
      headRow ? headRow.textContent.replace(/\s+/g, ' ').slice(0, 80) : 'no header row',
    );
  }

  const d = await openDialog();
  // 3–6 — the anatomy: labelled dialog, the name field with its hint,
  // the 1.0.0 version default, both chip fields with their hints/aria.
  check(
    'the dialog opens with its own accessible name',
    !!d && d.getAttribute('aria-label') === 'Build a plugin to share',
    d ? d.getAttribute('aria-label') : 'no dialog',
  );
  const nameIn = d && d.querySelector('#bp-name');
  check(
    'the name field is present with the verb-like hint',
    !!nameIn && nameIn.placeholder === 'Name this plugin…',
    nameIn ? nameIn.placeholder : 'missing',
  );
  const verIn = d && d.querySelector('#bp-version');
  check('the version field defaults to 1.0.0', !!verIn && verIn.value === '1.0.0', verIn && verIn.value);
  {
    const tpls = d && d.querySelector('#bp-tpls');
    const mets = d && d.querySelector('#bp-metrics');
    check(
      'both chip fields are present with their placeholders and aria labels',
      !!tpls &&
        tpls.placeholder === 'Search report templates…' &&
        tpls.getAttribute('aria-label') === 'Report templates to bundle' &&
        !!mets &&
        mets.placeholder === 'Search metrics…' &&
        mets.getAttribute('aria-label') === 'Metrics to bundle',
      `${tpls && tpls.placeholder} | ${mets && mets.placeholder}`,
    );
  }

  // 7/8 — the USER-ORIGIN-ONLY offer: the mixed fixture carries a
  // built-in and a plugin row in each catalog; neither picker may offer
  // them (built-ins are immutable, plugin rows belong to their bundle).
  const options = async (inputId) => {
    d.querySelector(inputId).dispatchEvent(new dom.window.FocusEvent('focus', { bubbles: false }));
    await sleep(60);
    const pop = document.getElementById(`${inputId.slice(1)}-list`);
    return pop ? [...pop.querySelectorAll('.tk-opt')].map((o) => o.textContent.trim()) : [];
  };
  const tplOpts = await options('#bp-tpls');
  check(
    'the template picker offers ONLY your own templates (built-in + plugin rows absent)',
    tplOpts.includes('My report') &&
      !tplOpts.includes('Match report') &&
      !tplOpts.includes('Plug tpl') &&
      tplOpts.length === 1,
    JSON.stringify(tplOpts),
  );
  const metricOpts = await options('#bp-metrics');
  check(
    'the metric picker offers ONLY your own metrics (built-in + plugin rows absent)',
    metricOpts.includes('My count') &&
      !metricOpts.includes('Trade rate') &&
      !metricOpts.includes('Plug stat') &&
      metricOpts.length === 1,
    JSON.stringify(metricOpts),
  );

  // 9 — Save needs a name AND at least one pick: a name with nothing to
  // bundle stays disarmed.
  // Live dialog lookup: the success save CLOSES the dialog (w26), so
  // legs after the first save address the reopened element, never the
  // mount-time `d`.
  const saveBtn = () => {
    const cur = document.querySelector('[role="dialog"]');
    return cur && [...cur.querySelectorAll('button')].find((b) => b.textContent.includes('Save plugin'));
  };
  type(nameIn, 'My Plugin');
  await sleep(20);
  check(
    'Save stays disabled with a name but no picks',
    saveBtn() && saveBtn().disabled,
    saveBtn() ? `disabled=${saveBtn().disabled}` : 'missing',
  );

  // 10/11 — the picks land as chips and arm Save (codicon-save leading).
  const pick = async (inputId, label) => {
    const pop = document.getElementById(`${inputId.slice(1)}-list`);
    const opt = pop && [...pop.querySelectorAll('.tk-opt')].find((o) => o.textContent.trim() === label);
    if (opt) click(opt);
    await sleep(40);
  };
  await pick('#bp-tpls', 'My report');
  await pick('#bp-metrics', 'My count');
  const chips = [...d.querySelectorAll('.tk-tok')].map((c) => c.textContent.replace(/\s+/g, ' ').trim());
  check(
    'picking one of each lands a chip in each field',
    chips.length === 2 && chips.some((c) => c.includes('My report')) && chips.some((c) => c.includes('My count')),
    JSON.stringify(chips),
  );
  check(
    'Save arms on name + picks and the save icon leads its label',
    !!saveBtn() && !saveBtn().disabled &&
      !!saveBtn().querySelector('.codicon.codicon-save[aria-hidden="true"]'),
    saveBtn() ? saveBtn().outerHTML.slice(0, 220) : 'missing',
  );

  // 12–14 — the hand-off: exactly the picked ids reach the server, the
  // native save receives my-plugin-1.0.0.json (id-version), and the composed text
  // lands on the chosen path — behind which the dialog CLOSES (w26):
  // the native save dialog closing is the confirmation, so no
  // in-dialog success state remains.
  click(saveBtn());
  await sleep(80);
  {
    const builds = bindings.calls.filter((c) => c.method === 'BuildPluginBundle');
    check(
      'Save hands the server exactly the picked set (name, version, metric ids, template ids)',
      builds.length === 1 &&
        JSON.stringify(builds[0].args) === JSON.stringify(['My Plugin', '1.0.0', [11], ['my-report']]),
      JSON.stringify(builds.map((c) => c.args)),
    );
    const saves = bindings.calls.filter((c) => c.method === 'SaveFile');
    check(
      'the native save dialog defaults to id-version.json with the json filter',
      saves.length === 1 && saves[0].args[0] === 'my-plugin-1.0.0.json' &&
        JSON.stringify(saves[0].args[1]) === '["json"]',
      JSON.stringify(saves.map((c) => c.args)),
    );
    const writes = bindings.calls.filter((c) => c.method === 'WriteFile');
    const landed = writes.length === 1 && Buffer.from(writes[0].args[1], 'base64').toString('utf8');
    check(
      'the file lands with the composed manifest text and the dialog closes behind it',
      !!landed && landed.includes('"id":"my-plugin"') &&
        !document.querySelector('[role="dialog"]'),
      `${String(landed).slice(0, 60)} | dialog=${!!document.querySelector('[role="dialog"]')}`,
    );
  }

  // 15 — cancel: SaveFile resolving "" is a silent no-op (save.js's
  // contract) and the dialog STAYS OPEN — no error. The success above
  // closed it, so reopen and refill (the open resets state, w23).
  saveFileResult = '';
  const d2 = await openDialog();
  type(d2.querySelector('#bp-name'), 'My Plugin');
  await sleep(20);
  for (const [inputId, label] of [['#bp-tpls', 'My report'], ['#bp-metrics', 'My count']]) {
    d2.querySelector(inputId).dispatchEvent(new dom.window.FocusEvent('focus', { bubbles: false }));
    await sleep(60);
    const pop = document.getElementById(`${inputId.slice(1)}-list`);
    const opt = pop && [...pop.querySelectorAll('.tk-opt')].find((o) => o.textContent.trim() === label);
    if (opt) click(opt);
    await sleep(40);
  }
  click(saveBtn());
  await sleep(60);
  {
    const cur = document.querySelector('[role="dialog"]');
    check(
      'a cancelled save dialog stays open and silent: no error line',
      !!cur && !cur.querySelector('.error'),
      `open=${!!cur} error=${cur && cur.querySelector('.error') ? cur.querySelector('.error').textContent : 'none'}`,
    );
    const chips2 = cur ? [...cur.querySelectorAll('.tk-tok')].map((c) => c.textContent.replace(/\s+/g, ' ').trim()) : [];
    check(
      'the surviving dialog keeps its state after the cancel (name, both chips, Save armed)',
      !!cur && cur.querySelector('#bp-name').value === 'My Plugin' &&
        chips2.length === 2 && !!saveBtn() && !saveBtn().disabled,
      JSON.stringify(chips2),
    );
  }
  saveFileResult = '/out/spectra-plugin.json';

  // 16 — a server-side validation failure surfaces through the dialog's
  // error slot, keeps the dialog OPEN, and never reaches the save
  // dialog (SaveFile still at 2: the success + the cancel above).
  bundleFail = true;
  click(saveBtn());
  await sleep(60);
  {
    const cur = document.querySelector('[role="dialog"]');
    check(
      'a failed build keeps the dialog open with the error line and never opens the save dialog',
      !!cur &&
        !!cur.querySelector('.error[role="alert"]') &&
        cur.querySelector('.error').textContent.includes('would replace a built-in metric') &&
        bindings.calls.filter((c) => c.method === 'SaveFile').length === 2,
      cur && cur.querySelector('.error') ? cur.querySelector('.error').textContent : 'no error line',
    );
  }
  bundleFail = false;

  // 17 — the head ✕ closes it (Dialog owns the dismissal machinery).
  const curDlg = document.querySelector('[role="dialog"]');
  const closeBtn = curDlg && [...curDlg.querySelectorAll('.bp-head button')].find(
    (b) => b.getAttribute('aria-label') === 'Dismiss',
  );
  click(closeBtn);
  await sleep(40);
  check('the head ✕ closes the dialog', !document.querySelector('[role="dialog"]'));
}

console.log('L. CS2 data re-reads when an extraction closes, whichever surface started it (no remount, no timer)');
{
  // The CS2 facts list: [install, status] dd values (one status for all of CS2 data).
  const cs2Panel = () =>
    $('section.panel').find((s) => s.querySelector('h2')?.textContent.includes('CS2 data'));
  const ddVals = () =>
    [...(cs2Panel()?.querySelectorAll('dl.facts dd') || [])].map((d) => d.textContent.replace(/\s+/g, ' ').trim());
  const dlBefore = cs2Panel()?.querySelector('dl.facts');
  const before = ddVals();
  check(
    'L: before any payload the one CS2 data status reads "Missing"',
    before.length === 2 && before[1] === 'Missing',
    JSON.stringify(before),
  );
  // The Go side now holds finished data: map 1 complete pack, 5 sounds
  // complete. The icon table is NOT complete (only the 2 map logos are on
  // disk), so the Icons row must show the missing state, never the logo
  // count (the retired mapCount fallback).
  mpStatusMock = { found: true, path: '/cs2', manual: false, maps: ['de_mirage'], shapes: true, packs: true, icons: false, sounds: true };
  iconManifestMock = { extracted: true, count: 0, mapCount: 2, icons: {}, maps: { a: '', b: '' }, note: '' };
  soundManifestMock = { count: 5, note: '' };
  // A non-closing payload (done < total) must not re-read anything.
  fire('spectra:asset-progress', { family: 'sounds', stage: 'extract', done: 2, total: 5 });
  await sleep(40);
  const partial = ddVals();
  check(
    'L: a partial payload (done < total) re-reads nothing',
    partial[1] === 'Missing',
    JSON.stringify(partial),
  );
  // The closing payload of ONE family (icons, here) re-reads all three.
  fire('spectra:asset-progress', { family: 'icons', stage: 'extract', done: 3, total: 3 });
  await sleep(40);
  const after = ddVals();
  check(
    'L: the closing payload re-reads the status (icons still missing, so Missing)',
    after.length === 2 && after[1] === 'Missing',
    JSON.stringify(after),
  );
  check(
    'L: the view was not remounted (the same CS2 list node is still connected)',
    !!dlBefore && dlBefore.isConnected && cs2Panel()?.querySelector('dl.facts') === dlBefore,
  );
}

// L2. The promote closing payload (sent AFTER the staged run is live) re-reads
//     the status: the family closes above fire before promote, so a probe on
//     them can still see the old data. Here the live data is now complete and
//     the promote closing payload must show it, not "none" / "nothing read yet".
console.log('L2. the post-promote closing payload re-reads the live status (Settings shows the complete labels)');
{
  const cs2Panel = () =>
    $('section.panel').find((s) => s.querySelector('h2')?.textContent.includes('CS2 data'));
  const ddVals = () =>
    [...(cs2Panel()?.querySelectorAll('dl.facts dd') || [])].map((d) => d.textContent.replace(/\s+/g, ' ').trim());
  mpStatusMock = {
    found: true, path: '/cs2', manual: false, maps: ['de_mirage'],
    shapes: true, packs: true, icons: true, sounds: true, weapons: true,
  };
  iconManifestMock = { extracted: true, count: 120, icons: {}, maps: {}, note: '' };
  soundManifestMock = { extracted: true, count: 45, note: '' };
  fire('spectra:asset-progress', { family: 'promote', stage: 'promote', done: 1, total: 1 });
  await sleep(40);
  const live = ddVals();
  check(
    'L2: after the promote closing payload the CS2 data status reads Ready',
    live.length === 2 && live[1] === 'Ready',
    JSON.stringify(live),
  );
  check('L2: no per-kind rows remain (install and status only)', !cs2Panel()?.querySelector('dl.facts dt[data-kind]') && !(cs2Panel()?.textContent || '').includes('Weapon data'), JSON.stringify(live));
}

// M. CSS overrides (the Appearance panel): the Light/Dark/Small/Large
//    buttons set the base as before and insert their rule into the override
//    editor (a second click replaces it, never duplicates it); Medium is the
//    default and clears that rule instead; the
//    <style id="spectra-overrides"> element follows the text (debounced); a
//    malformed text does not throw; Reset clears the text and the element at
//    once; the text reaches the kvstore once, debounced, with the last value.
console.log('M. CSS overrides: the Appearance buttons insert their rules; the style element and kvstore follow');
{
  const appearance = () => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'Appearance');
  const abtn = (label) => [...(appearance()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const ta = () => document.getElementById('css-overrides');
  const styleEl = () => document.getElementById('spectra-overrides');
  const occurrences = (hay, needle) => (hay ? hay.split(needle).length - 1 : -1);
  const overrideSets = () => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'css_overrides');
  const LIGHT = '/* Spectra override start (theme: light) */';
  const DARK = '/* Spectra override start (theme: dark) */';
  const SMALL = '/* Spectra override start (size: small) */';
  await sleep(30);
  check(
    'the Appearance panel carries the Dark, Light, Small, Medium and Large buttons',
    ['Dark', 'Light', 'Small', 'Medium', 'Large'].every((l) => !!abtn(l)),
    ['Dark', 'Light', 'Small', 'Medium', 'Large'].filter((l) => !abtn(l)).join(','),
  );
  check('the override editor is present (its textarea fallback under jsdom)', !!ta() && ta().tagName === 'TEXTAREA');
  check('the override text starts empty on a plain mount', !!ta() && ta().value === '', JSON.stringify(ta() && ta().value));
  check('no css_overrides write on a plain mount', overrideSets().length === 0, String(overrideSets().length));

  abtn('Light').click();
  await sleep(20);
  check('Light sets the base theme (data-theme light)', document.documentElement.dataset.theme === 'light', document.documentElement.dataset.theme);
  check('Light inserts its colour block once', occurrences(ta().value, LIGHT) === 1 && ta().value.includes(':root[data-theme="light"] {'), ta().value);
  abtn('Light').click();
  await sleep(20);
  check(
    'a second Light click replaces the block (still one copy, one --bg rule)',
    occurrences(ta().value, LIGHT) === 1 && occurrences(ta().value, '--bg: #ffffff;') === 1,
    ta().value,
  );
  abtn('Dark').click();
  await sleep(20);
  check(
    'Dark after Light leaves only the Dark block, in the Light block\'s place',
    occurrences(ta().value, DARK) === 1 && occurrences(ta().value, LIGHT) === 0 && occurrences(ta().value, '--bg: #1f1f1f;') === 1,
    ta().value,
  );
  abtn('Light').click();
  await sleep(20);
  await sleep(250);
  check('the style element follows the text (debounced)', !!styleEl() && styleEl().textContent === ta().value, styleEl() && styleEl().textContent);

  // Theme choice (three options): Match system removes the Dark/Light block, so a live OS change
  // restyles everything, and writes the 'theme' pref; Light and Dark write their own choice.
  const themeGroup = () => document.querySelector('[role="group"][aria-label="Theme"]');
  const themeBtn = (label) => [...(themeGroup()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const themeSets = () => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'theme');
  check('the Theme control offers Match system, Dark and Light', ['Match system', 'Dark', 'Light'].every((l) => !!themeBtn(l)));
  themeBtn('Match system').click();
  await sleep(20);
  check('Match system is the pressed theme choice', themeBtn('Match system').getAttribute('aria-pressed') === 'true');
  check('Match system inserts no theme block and removes the Light one', !ta().value.includes(LIGHT) && !ta().value.includes(DARK), ta().value);
  check('Match system writes the theme pref as system', themeSets().at(-1)?.args[1] === 'system', JSON.stringify(themeSets()));
  check('the painted theme is the resolved light or dark, never system', ['light', 'dark'].includes(document.documentElement.dataset.theme), document.documentElement.dataset.theme);
  themeBtn('Dark').click();
  await sleep(20);
  check('Dark writes the theme pref as dark and inserts its block', themeSets().at(-1)?.args[1] === 'dark' && occurrences(ta().value, DARK) === 1);
  abtn('Light').click();
  await sleep(20);
  check('Light writes the theme pref as light', themeSets().at(-1)?.args[1] === 'light', JSON.stringify(themeSets()));
  check('the Animations Match system button is not the theme one', [...(document.querySelector('[role="group"][aria-label="Animate new content"]')?.querySelectorAll('button') ?? [])].some((b) => b.textContent.trim() === 'Match system'));

  abtn('Small').click();
  await sleep(20);
  check('Small sets the base size to 13px (the base still applies)', document.documentElement.style.fontSize === '13px', document.documentElement.style.fontSize);
  check('Small inserts its root font-size block once', occurrences(ta().value, SMALL) === 1 && ta().value.includes('font-size: 13px !important;'), ta().value);
  check('the Light block stays beside the Small block', occurrences(ta().value, LIGHT) === 1);
  await sleep(250);
  check('the style element carries the size rule', !!styleEl() && styleEl().textContent.includes('font-size: 13px !important;'));

  // Colorblind mode is a CSS preset now: On sets data-colorblind, persists the pref and inserts
  // its colour block into the editor; Off clears the attribute and removes that block only.
  const cbGroup = () => document.querySelector('[role="group"][aria-label="Colorblind mode"]');
  const cbBtn = (label) => [...(cbGroup()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const overrideTextBefore = ta().value;
  const cbSets = () => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'colorblind');
  check('the colorblind choice is Off-pressed by default', !!cbBtn('Off') && cbBtn('Off').getAttribute('aria-pressed') === 'true' && cbBtn('On').getAttribute('aria-pressed') === 'false');
  check('colorblind mode is off: no data-colorblind attribute', !document.documentElement.hasAttribute('data-colorblind'));
  cbBtn('On').click();
  await sleep(20);
  check('On sets data-colorblind="on" on <html>', document.documentElement.getAttribute('data-colorblind') === 'on');
  check('On is pressed and the pref is written true', cbBtn('On').getAttribute('aria-pressed') === 'true' && cbSets().length === 1 && cbSets()[0].args[1] === true, JSON.stringify(cbSets()));
  check('On inserts the colorblind block into the editor', ta().value.includes('(colorblind: on)') && ta().value.includes(':root[data-colorblind="on"] {'), ta().value);
  cbBtn('On').click();
  await sleep(20);
  check('a second On leaves exactly one colorblind block', ta().value.split('(colorblind: on)').length - 1 === 2, ta().value);
  cbBtn('Off').click();
  await sleep(20);
  check('Off removes the attribute', !document.documentElement.hasAttribute('data-colorblind'));
  check('Off removes the colorblind block and nothing else', ta().value === overrideTextBefore, ta().value);
  check('the pref is written false on the way off', cbSets().length === 3 && cbSets()[2].args[1] === false, JSON.stringify(cbSets()));

  // A malformed override is just text: the element takes it, nothing throws.
  type(ta(), 'p { color: ; } }}} {{{ not css');
  await sleep(250);
  check('malformed override text reaches the style element without throwing', !!styleEl() && styleEl().textContent === 'p { color: ; } }}} {{{ not css');

  const order = [...document.querySelectorAll('[role="group"]')].map((g) => g.getAttribute('aria-label'));
  const at = (label) => order.indexOf(label);
  check('the presets run animations, theme, colorblind, UI scale, in that order', at('Animate new content') >= 0 && at('Animate new content') < at('Theme') && at('Theme') < at('Colorblind mode') && at('Colorblind mode') < at('UI scale'), JSON.stringify(order));
  const resetBtn = [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'Custom CSS')?.querySelector('button');
  check('the Reset overrides button is present', !!resetBtn);
  resetBtn?.click();
  await sleep(20);
  check('Reset clears the editor text', !!ta() && ta().value === '', JSON.stringify(ta() && ta().value));
  check('Reset clears the style element at once', !!styleEl() && styleEl().textContent === '', styleEl() && styleEl().textContent);
  check('Reset leaves the base theme and size as they were', document.documentElement.dataset.theme === 'light' && document.documentElement.style.fontSize === '13px');

  await sleep(500);
  check(
    'the override text is written to the kvstore once, debounced, as its last value (empty after reset)',
    overrideSets().length === 1 && overrideSets()[0].args[1] === '',
    JSON.stringify(overrideSets().map((c) => c.args)),
  );

  // Reset with colorblind mode On: the mode stays On, so its block is written back and the
  // editor and the mode agree. (Colorblind is Off here, from the Off click above.)
  cbBtn('On').click();
  await sleep(20);
  resetBtn?.click();
  await sleep(20);
  check(
    'Reset with colorblind On writes the colorblind block back into the editor',
    ta().value.includes('(colorblind: on)') && ta().value.includes(':root[data-colorblind="on"] {'),
    ta().value,
  );
  check(
    'Reset with colorblind On keeps the mode on and restyles the live element',
    cbBtn('On').getAttribute('aria-pressed') === 'true' &&
      document.documentElement.getAttribute('data-colorblind') === 'on' &&
      styleEl().textContent.includes(':root[data-colorblind="on"] {'),
    styleEl() && styleEl().textContent,
  );
  cbBtn('Off').click();
  await sleep(20);

  // UI scale: medium IS the default — it clears the size rule out of the
  // editor instead of inserting the default value, and it removes the
  // durable pref instead of storing it (the segmented control still shows
  // Medium pressed).
  const sizeOps = () =>
    bindings.calls.filter(
      (c) => (c.method === 'SetPref' || c.method === 'Delete') && c.args[0] === 'font_size',
    );
  abtn('Small').click();
  await sleep(20);
  check('Small inserts the size rule for the check to clear', ta().value.includes('font-size: 13px !important;'), ta().value);
  abtn('Medium').click();
  await sleep(20);
  check('Medium is the pressed size choice', abtn('Medium').getAttribute('aria-pressed') === 'true');
  check('Medium paints the default base size', document.documentElement.style.fontSize === '15px', document.documentElement.style.fontSize);
  check(
    'Medium removes the size rule and leaves the other text alone',
    !ta().value.includes('font-size:') && !ta().value.includes('(size:'),
    ta().value,
  );
  check(
    'Medium removes the font_size pref rather than writing the default value',
    sizeOps().length > 0 && sizeOps().at(-1).method === 'Delete',
    JSON.stringify(sizeOps()),
  );
}

console.log('N. loadout editor: categories, quantities, the order block both ways, accept staging, commit, cancel');
{
  // Section D left the no-bump script in place; this section needs a
  // bumping server again (Save rules commits the accepted definitions).
  setConfigImpl = (c) => ({ ...RULES, ...c, ruleVersion: 99 });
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
  // NOTHING reaches the backend — Save rules is the one apply step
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

  // THE commit: Save rules applies BOTH staged definitions in ONE call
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
    props: { openDocs: () => {} },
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
    props: { openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]) },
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
    props: { openDocs: () => {} },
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
  const linesOf = (c) => [...c.querySelectorAll('.lo-icons .econ-gear-line')];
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
      (ico) => ico.closest('.econ-gear-item') && ico.closest('.econ-gear-line'),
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
  const holders = Object.keys(css).filter((f) => /\.econ-gear-list\s*\{/.test(css[f]));
  check(
    'the two-line layout rule is declared in exactly ONE file — the shared style.css',
    holders.length === 1 && holders[0] === 'public/style.css',
    JSON.stringify(holders),
  );
  const list = ruleBody(css['public/style.css'], '.econ-gear-list {');
  const line = ruleBody(css['public/style.css'], '.econ-gear-line {');
  const item = ruleBody(css['public/style.css'], '.econ-gear-item {');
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
  inst = mount(mod.default, { target: t3, props: { openDocs: () => {} } });
  await sleep(150);
  const cardsM = () => [...t3.querySelectorAll('.lo-card')];
  check(
    'N3: the first-run mount shows the run-extraction note on every card',
    cardsM().length === 4 && cardsM().every((c) => /Read CS2 data in the CS2 data section/.test(c.textContent)),
  );
  // First-run extraction through the wrapper MapPackPrompt calls (not the
  // Settings button, whose own copy of the re-read never runs here).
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
    props: { openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]) },
  });
  await sleep(150);
}

console.log('I2. plugin chip counts read singular for one and plural otherwise (metrics, templates, components)');
{
  // Remount the view over each fixture: one of each (singular) and two of each (plural).
  const chipsFor = async (manifest) => {
    pluginList = [{ ...PLUGIN, manifest: { ...PLUGIN.manifest, ...manifest } }];
    unmount(inst);
    const t4 = document.createElement('div');
    document.body.appendChild(t4);
    inst = mount(mod.default, { target: t4, props: { openDocs: () => {} } });
    await sleep(150);
    const row = t4.querySelectorAll('.plugin-row')[0];
    return row ? [...row.querySelectorAll('.chip')].map((c) => c.textContent.replace(/\s+/g, ' ').trim()) : [];
  };
  const one = await chipsFor({
    metrics: [{ name: 'a' }],
    reportTpls: [{ title: 'a' }],
    components: [{ name: 'hud', source: '' }],
  });
  check(
    'one of each reads singular: "1 metric", "1 template", "1 component"',
    one.length === 3 && one[0] === '1 metric' && one[1] === '1 template' && one[2] === '1 component',
    JSON.stringify(one),
  );
  const many = await chipsFor({
    metrics: [{ name: 'a' }, { name: 'b' }],
    reportTpls: [{ title: 'a' }, { title: 'b' }],
    components: [{ name: 'hud', source: '' }, { name: 'map', source: '' }],
  });
  check(
    'two of each reads plural: "2 metrics", "2 templates", "2 components"',
    many.length === 3 && many[0] === '2 metrics' && many[1] === '2 templates' && many[2] === '2 components',
    JSON.stringify(many),
  );
  pluginList = [PLUGIN];
  unmount(inst);
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
unmount();
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
