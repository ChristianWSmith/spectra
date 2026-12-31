import './compile-worker-node.mjs';
import { copyClosure, freshCache } from './copy-closure.mjs';
// jsdom driver for the Settings view — the surfaces this view still
// owns after the Analysis rules panel moved out of it (that panel and
// its save flow are pinned by test/analysis-primitives.dom.mjs), plus
// (w20) the icon-button wave + the plugin row and source row the plugin
// fixture finally makes observable:
//   B. The re-run UI is gone: no "Re-run analysis…" subsection, no
//      Re-run-all button, no per-row list, no Load more, no behind
//      count line — and the view performs NO behind fetches at all
//      (zero ListMatchesPage / CountMatches calls,
//      including after a spectra:analysis-done event). The Stat
//      definitions card is gone with it (its guide bullet died in the
//      same change — docslockstep pins that census).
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
//   F. No runtime errors over the whole run.
//   G. The panel order (DOM order = reading order), the two-wide
//      Background work | Updates pair, the About icon at the top of its
//      panel, and no replay loop-length control (the length is a constant).
//      G runs just BEFORE F's whole-run error check (F stays last —
//      H, I and J sit in front of it too).
//   H. Settings action buttons (w20 icon-wave): the About/Data/
//      Import-dirs/CS2-assets/Audio buttons — every
//      label still present WITH its decorative glyph (codicon-sync/
//      trash/folder/discard/download/check), its gating (no install /
//      defaults in effect / empty demo
//      list) and its title, except the import-dir remove row, which is
//      ICON-ONLY (empty textContent, a neutral codicon-close, the dir
//      aria-label kept, its title saying the folder is not deleted).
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
// The analysis-rules save flow (SetAnalysisConfig's no-bump answer and
// RecomputeAll) moved with the panel; test/analysis-primitives.dom.mjs
// pins that wiring — this driver covers Settings only.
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
// First-job reserve control: same shape in MB; default 4096. The flag makes
// the next Set reject, to pin the rollback.
let failFirstReserve = false;
bindings.LibraryService.GetFirstReserve = () => Promise.resolve({ value: 4096, max: 1048576 });
bindings.LibraryService.SetFirstReserve = (mb) => {
  bindings.calls.push({ method: 'SetFirstReserve', args: [mb] });
  return failFirstReserve ? Promise.reject(new Error('pref write failed')) : Promise.resolve();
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

// --- Compile Settings + its components ---------------------------------
const dir = freshCache('settings');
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
  'services.js', 'assets.js', 'fmt.js', 'definitions.js', 'theme.js', 'fontsize.js', 'colorblind.js', 'highvis.js', 'appear.js',
  'cssoverrides.js', 'cssoverrides-apply.js',
  'replay/audio.js', 'replay/sfx.js', 'strings/index.js', 'nav.js',
]) {
  settSrc = rewrite(settSrc, `../${rel}`, fileURL(`src/lib/${rel}`));
}
settSrc = rewrite(settSrc, '../components/StatusChip.svelte', './statuschip.js');
settSrc = rewrite(settSrc, '../cs2setup.svelte.js', './cs2setup.js');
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
// The notes files panel (Settings' bundle import and orphan list): its imports resolve to the real
// modules, its ConfirmDialog to the local bundle above.
svelteCompile(
  readFileSync('src/lib/components/AnnotationBundles.svelte', 'utf8')
    .replace("from './ConfirmDialog.svelte'", "from './confirmdialog.js'")
    .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`)
    .replace("from '../annotations/records.js'", `from '${fileURL('src/lib/annotations/records.js')}'`)
    .replace("from '../annotations/bundles.js'", `from '${fileURL('src/lib/annotations/bundles.js')}'`),
  'AnnotationBundles.svelte',
  join(dir, 'annotationbundles.js'),
);
settSrc = rewrite(settSrc, '../components/AnnotationBundles.svelte', './annotationbundles.js');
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
writeFileSync(join(dir, 'cs2setup.js'), compileModule(readFileSync('src/lib/cs2setup.svelte.js', 'utf8'), { filename: 'cs2setup.svelte.js', generate: 'client' }).js.code);
writeFileSync(join(dir, 'loadstate.svelte.js'), compileModule(readFileSync('src/lib/loadstate.svelte.js', 'utf8'), { filename: 'loadstate.svelte.js', generate: 'client' }).js.code);
svelteCompile(readFileSync('src/lib/components/LoadBox.svelte', 'utf8').replace("from '../componentruntime/sizememory.js'", `from '${fileURL('src/lib/componentruntime/sizememory.js')}'`), 'LoadBox.svelte', join(dir, 'loadbox.js'));
settSrc = settSrc.replace("from '../loadstate.svelte.js'", `from '${fileURL(join(dir, 'loadstate.svelte.js'))}'`).replace("from '../components/LoadBox.svelte'", "from './loadbox.js'");
svelteCompile(settSrc.replace(/from '\.\.\/components\/(\w+)\.svelte'/g, "from './components/$1.js'").replace(/from '\.\.\//g, "from './"), 'Settings.svelte', join(dir, 'settings-bundle.js'));

const { mount, unmount } = await import('svelte');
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
// The map list moved with the read into the CS2 data dialog (MapPackPrompt); its
// checks live in map-pack-prompt.dom.mjs. The Settings card keeps the facts and
// one button that opens the dialog.
check('the Settings card has no map list (it is in the CS2 data dialog)', !document.querySelector('.maps-choice'), '');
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

console.log('E3. first-job reserve: the 0..max MB control under Memory headroom, same card');
{
  const frInput = () => document.getElementById('sett-first-reserve');
  const frSets = () => bindings.calls.filter((c) => c.method === 'SetFirstReserve');
  check('control present in the Background work card', !!frInput());
  check('label names it', body().includes('First-job reserve'));
  check('min = 0 (0 = no extra reserve, a legal reading)', frInput() && frInput().min === '0', frInput() && String(frInput().min));
  check('max = the backend ceiling (1048576)', frInput() && frInput().max === '1048576', frInput() && frInput().max);
  check('value seeded from the backend read (4096 MB default)', frInput() && frInput().value === '4096', frInput() && frInput().value);
  check('hint is the plain first-job-reserve copy', body().includes('Extra free memory (MB) above the headroom that a map drawing needs'));
  check('no Set call on plain mount', frSets().length === 0, String(frSets().length));
  check('the reserve row sits directly below Memory headroom', (() => {
    const row = frInput() && frInput().closest('.row-between');
    return !!row && row.previousElementSibling === document.getElementById('sett-memory-headroom').closest('.row-between');
  })());

  // An in-range change reaches the backend verbatim, in MB.
  type(frInput(), '0');
  frInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('SetFirstReserve(0) for an in-range value', frSets().length === 1 && JSON.stringify(frSets()[0].args) === '[0]', JSON.stringify(frSets().map((c) => c.args)));

  // Above the ceiling clamps before it reaches Go.
  type(frInput(), '2000000');
  frInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  check('2000000 clamps to max (1048576)', frSets().length === 2 && JSON.stringify(frSets()[1].args) === '[1048576]', JSON.stringify(frSets().map((c) => c.args)));

  // A failed write rolls the control back to the last stored value and says so.
  failFirstReserve = true;
  type(frInput(), '512');
  frInput().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(20);
  failFirstReserve = false;
  check('a failed save rolls the input back to 1048576', frInput().value === '1048576', frInput().value);
  check('a failed save shows the error with a retry', body().includes('pref write failed') && body().includes('Retry'));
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
  const EXPECTED = ['About', 'Appearance', 'Audio & voice', 'Import dirs', 'Data', 'Notes files', 'Background work', 'CS2 data', 'Plugins', 'Custom CSS'];
  check('the panels read in the planned order (DOM order = reading order)', JSON.stringify(order) === JSON.stringify(EXPECTED), JSON.stringify(order));
  check('no Updates panel: the update check lives in About', !panelsNow.some((p) => headingOf(p) === 'Updates'));
  const pairs = [...document.querySelectorAll('.sett-pair')].map((p) => [...p.children].map((c) => headingOf(c)));
  check('Appearance and Audio & voice sit side by side in the first .sett-pair', JSON.stringify(pairs[0]) === JSON.stringify(['Appearance', 'Audio & voice']), JSON.stringify(pairs));
  check('Import dirs and Data sit side by side in their own .sett-pair', JSON.stringify(pairs[1]) === JSON.stringify(['Import dirs', 'Data']), JSON.stringify(pairs));
  check('Background work and CS2 data sit side by side', JSON.stringify(pairs[2]) === JSON.stringify(['Background work', 'CS2 data']), JSON.stringify(pairs));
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
    'Audio & voice carries a mute button for each of the seven buckets',
    ['Mute voice', 'Mute guns', 'Mute utility', 'Mute c4', 'Mute announcer', 'Mute footsteps', 'Mute drops'].every((l) => !!muteBtn(l)),
  );
  check('footsteps start muted by default (pressed)', muteBtn('Mute footsteps')?.getAttribute('aria-pressed') === 'true');
  check('drops start muted by default (pressed), like footsteps', muteBtn('Mute drops')?.getAttribute('aria-pressed') === 'true');
  // The Drops row sits DIRECTLY beside Footsteps (its own row-between, right after it).
  const rowOf = (label) => audio()?.querySelector(`input[aria-label="${label}"]`)?.closest('.row-between');
  check(
    'the Drops fader row sits directly after the Footsteps row',
    !!rowOf('Drops volume') && rowOf('Drops volume').previousElementSibling === rowOf('Footsteps volume'),
  );
  muteBtn('Mute drops').click();
  await sleep(20);
  check('the drops mute is pressed off and writes mute_drops = false', muteBtn('Mute drops')?.getAttribute('aria-pressed') === 'false' && setsOf('mute_drops').at(-1)?.args[1] === false, JSON.stringify(setsOf('mute_drops')));
  muteBtn('Mute drops').click();
  await sleep(20);
  check('a second drops click writes mute_drops = true', setsOf('mute_drops').at(-1)?.args[1] === true);
  check('guns start unmuted by default (not pressed)', muteBtn('Mute guns')?.getAttribute('aria-pressed') === 'false');
  muteBtn('Mute guns').click();
  await sleep(20);
  check('the guns mute is pressed and writes mute_guns = true', muteBtn('Mute guns')?.getAttribute('aria-pressed') === 'true' && setsOf('mute_guns').at(-1)?.args[1] === true, JSON.stringify(setsOf('mute_guns')));
  muteBtn('Mute guns').click();
  await sleep(20);
  check('a second click writes mute_guns = false', setsOf('mute_guns').at(-1)?.args[1] === false);
  check('the sound-effects note points at the CS2 data panel below', !body().includes('CS2 data above'));
}

console.log('H0b. row descriptions sit behind info popovers; Attenuation is an On/Off radio pair, on by default');
{
  const panel = (h) => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === h);
  const infoBtn = (name) => document.querySelector(`button[aria-label="More information about ${name}"]`);
  const HINTS = [
    ['Animations', 'New content fades in as it appears.'],
    ['Theme', 'Match system follows your OS.'],
    ['Colorblind mode', 'Clearer colors, plus shapes and labels.'],
    ['High vis replay', 'Adds a thin white and black outline to replay and exported map marks, so they stand out on busy maps. Off by default.'],
    ['UI scale', 'Sets the base size.'],
    ['Audio self-test', 'Checks Spectra can open your audio device.'],
    ['Voice volume', "The players' radio chatter in the replay."],
    ['Guns volume', 'Weapon fire in the replay.'],
    ['Utility volume', 'Grenade detonations in the replay.'],
    ['C4 volume', "The planted bomb's beeps and its explosion."],
    ['Announcer volume', 'The round-win and bomb voice lines in the replay.'],
    ['Footsteps volume', 'Player footsteps and landings in the replay.'],
    ['Drops volume', 'Items landing on the floor in the replay: weapons, utility and kits.'],
    ['Attenuation', 'Sounds outside the replay view get quieter and more muffled.'],
  ];
  check(
    'each row carries an info button (aria-label names the row) collapsed by default',
    HINTS.every(([name]) => infoBtn(name)?.getAttribute('aria-expanded') === 'false'),
    HINTS.filter(([name]) => !infoBtn(name)).map(([n]) => n).join(', '),
  );
  check(
    'no description text is on screen by default',
    HINTS.every(([, text]) => !body().includes(text)),
    HINTS.filter(([, text]) => body().includes(text)).map(([, t]) => t).join(' | '),
  );
  infoBtn('Animations').click();
  await sleep(20);
  check(
    'the Animations info button opens its popover with the sentence-cased description',
    infoBtn('Animations').getAttribute('aria-expanded') === 'true' && body().includes('New content fades in as it appears.') && panel('Appearance')?.textContent.includes('New content fades in as it appears.'),
  );
  check('the description sits inside the Appearance panel', !!panel('Appearance')?.querySelector('[role="note"]'));
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await sleep(20);
  check(
    'Escape closes the popover, returns focus to its button, and removes the text',
    infoBtn('Animations').getAttribute('aria-expanded') === 'false' && document.activeElement === infoBtn('Animations') && !body().includes('New content fades in as it appears.'),
  );
  infoBtn('Theme').click();
  await sleep(20);
  check('a press outside the popover closes it', infoBtn('Theme').getAttribute('aria-expanded') === 'true');
  document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
  await sleep(20);
  check('a pointerdown outside closes the open popover', infoBtn('Theme').getAttribute('aria-expanded') === 'false' && !body().includes('Match system follows your OS.'));

  const spatialGroup = () => document.querySelector('[role="group"][aria-label="Attenuation"]');
  const spatialBtns = () => [...(spatialGroup()?.querySelectorAll('button') ?? [])];
  const spatialBtn = (label) => spatialBtns().find((b) => b.textContent.trim() === label);
  const spatialSets = () => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'spatial_audio');
  check('Attenuation has a group of two buttons, On then Off', spatialBtns().length === 2 && spatialBtns()[0].textContent.trim() === 'On' && spatialBtns()[1].textContent.trim() === 'Off', spatialBtns().map((b) => b.textContent.trim()).join(' / '));
  check('Attenuation is no longer a checkbox', !document.getElementById('sett-spatial') && !document.querySelector('input[type="checkbox"][id="sett-spatial"]'));
  check('the Attenuation label text is "Attenuation" (no Off-screen sound left)', document.body.textContent.includes('Attenuation') && !document.body.textContent.includes('Off-screen sound'));
  check('Attenuation is On-pressed on a fresh load (unset pref = attenuated)', spatialBtn('On')?.getAttribute('aria-pressed') === 'true' && spatialBtn('Off')?.getAttribute('aria-pressed') === 'false');
  check(
    'exactly one Attenuation radio is pressed on a fresh load, and it is the first (On) one',
    spatialBtns().filter((b) => b.getAttribute('aria-pressed') === 'true').length === 1 && spatialBtns()[0].getAttribute('aria-pressed') === 'true',
    spatialBtns().map((b) => `${b.textContent.trim()}=${b.getAttribute('aria-pressed')}`).join(' / '),
  );
  check(
    'the default (On) Attenuation radio carries the primary style, Off does not',
    spatialBtn('On')?.classList.contains('primary') === true && spatialBtn('Off')?.classList.contains('primary') === false,
  );
  // The live-change subscription (services.js onSpatialPrefChanged): the open replays hear each
  // CLICK once with the written value, never a mount, and a failed write notifies nobody.
  const services = await import(fileURL('src/lib/services.js'));
  const heardSpatial = [];
  const offHeard = services.onSpatialPrefChanged((m) => heardSpatial.push(m));
  check(
    'mounting writes no spatial_audio pref and notifies no listener',
    spatialSets().length === 0 && heardSpatial.length === 0,
    `sets=${spatialSets().length} heard=${JSON.stringify(heardSpatial)}`,
  );
  spatialBtn('Off').click();
  await sleep(20);
  check('choosing Off writes spatial_audio = off', spatialBtn('Off').getAttribute('aria-pressed') === 'true' && spatialSets().at(-1)?.args[1] === 'off', JSON.stringify(spatialSets()));
  spatialBtn('On').click();
  await sleep(20);
  check('choosing On writes spatial_audio = attenuated', spatialBtn('On').getAttribute('aria-pressed') === 'true' && spatialSets().at(-1)?.args[1] === 'attenuated', JSON.stringify(spatialSets()));
  check('each click notifies the listener once, with the value written', JSON.stringify(heardSpatial) === '["off","attenuated"]', JSON.stringify(heardSpatial));
  bindings.handlers.SetPref = (key) => (key === 'spatial_audio' ? Promise.reject(new Error('disk full')) : null);
  spatialBtn('Off').click();
  await sleep(20);
  delete bindings.handlers.SetPref;
  check('a failed spatial write notifies no listener', JSON.stringify(heardSpatial) === '["off","attenuated"]', JSON.stringify(heardSpatial));
  offHeard();
  spatialBtn('On').click();
  await sleep(20);
  // A missing key can arrive as {} (the Wails transport's encoding of a nil Go value): it still reads as On.
  const priorGetPref = bindings.handlers.GetPref;
  bindings.handlers.GetPref = (key) => (key === 'spatial_audio' ? {} : null);
  const tSpatial = document.createElement('div');
  document.body.appendChild(tSpatial);
  const instSpatial = mount(mod.default, { target: tSpatial, props: { openDocs: () => {} } });
  await sleep(150);
  const emptyObjOn = [...tSpatial.querySelectorAll('[role="group"][aria-label="Attenuation"] button')].find((b) => b.textContent.trim() === 'On');
  check('a missing spatial key that resolves as {} still shows On pressed', emptyObjOn?.getAttribute('aria-pressed') === 'true', String(emptyObjOn?.getAttribute('aria-pressed')));
  unmount(instSpatial);
  tSpatial.remove();
  bindings.handlers.GetPref = priorGetPref;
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
  // 12 — Import dirs remove row (ICON-ONLY X, neutral: it only drops the folder from the list)
  const dirRow = $('.sett-dir-row')[0];
  const dirRm = dirRow && dirRow.querySelector('button');
  check(
    'Import dirs: the row remove is icon-only — codicon-close, neutral (no danger), no text, dir aria-label kept, the not-deleted title',
    !!dirRm &&
      !dirRm.textContent.trim() &&
      glyph(dirRm, 'close') &&
      !dirRm.classList.contains('danger') &&
      dirRm.getAttribute('aria-label') === 'Remove /demos from the list' &&
      dirRm.title === 'Remove from the list (the folder is not deleted)',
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
  // The card opens the CS2 data dialog; the read and its folder choice are
  // the dialog's (no Read or folder button in the card any more).
  const open = byText('Open CS2 data');
  check(
    'CS2 data: Open CS2 data opens the dialog (codicon-database)',
    !!open && !open.disabled && glyph(open, 'database'),
    open ? open.outerHTML.slice(0, 220) : 'missing',
  );
  check(
    'CS2 data: the card has no read or folder button (both live in the dialog)',
    !byText('Read CS2 data') && !byText('Choose folder…'),
    '',
  );
  // 8 — Audio
  const audio = byText('Run audio self-test');
  check(
    'Audio: Run audio self-test keeps its label and gains codicon-check',
    !!audio && !audio.disabled && glyph(audio, 'check') && audio.textContent.includes('Run audio self-test'),
    audio ? audio.outerHTML.slice(0, 220) : 'missing',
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
  // complete. The icon table is NOT complete (the manifest carries map
  // logos only — count 0), so the Icons row must show the missing state,
  // never the logo count (the retired mapCount fallback).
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
  check('the colorblind radios are ordered On then Off', cbBtn('On') && cbBtn('Off') && cbGroup().querySelectorAll('button')[0] === cbBtn('On') && cbGroup().querySelectorAll('button')[1] === cbBtn('Off'));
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

  // High vis replay: a plain On/Off row right after Colorblind mode, Off by default. On sets
  // data-highvis and writes the kvstore pref; Off clears both. It inserts no CSS block.
  const hvGroup = () => document.querySelector('[role="group"][aria-label="High vis replay"]');
  const hvBtn = (label) => [...(hvGroup()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const hvSets = () => bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'highvis');
  const groupLabels = [...document.querySelectorAll('[role="group"]')].map((g) => g.getAttribute('aria-label'));
  check('the high vis row sits right after Colorblind mode', groupLabels.indexOf('High vis replay') === groupLabels.indexOf('Colorblind mode') + 1, JSON.stringify(groupLabels));
  check('the high vis radios are ordered On then Off', hvBtn('On') && hvBtn('Off') && hvGroup().querySelectorAll('button')[0] === hvBtn('On') && hvGroup().querySelectorAll('button')[1] === hvBtn('Off'));
  check('high vis is Off-pressed by default, with no data-highvis attribute', hvBtn('Off').getAttribute('aria-pressed') === 'true' && !document.documentElement.hasAttribute('data-highvis'));
  const overrideBeforeHv = ta().value;
  hvBtn('On').click();
  await sleep(20);
  check('On sets data-highvis="on" and writes the pref true', document.documentElement.getAttribute('data-highvis') === 'on' && hvSets().length === 1 && hvSets()[0].args[1] === true, JSON.stringify(hvSets()));
  check('On is pressed and inserts no CSS block', hvBtn('On').getAttribute('aria-pressed') === 'true' && ta().value === overrideBeforeHv, ta().value);
  hvBtn('Off').click();
  await sleep(20);
  check('Off removes data-highvis and writes the pref false', !document.documentElement.hasAttribute('data-highvis') && hvSets().length === 2 && hvSets()[1].args[1] === false, JSON.stringify(hvSets()));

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

console.log('N. drops mute and fader on a fresh load: the default is muted at 80 %, a saved unmute is read back');
{
  const remount = async () => {
    unmount(inst);
    const t = document.createElement('div');
    document.body.appendChild(t);
    inst = mount(mod.default, { target: t, props: { openDocs: () => {} } });
    await sleep(150);
    return t;
  };
  const dropsPressed = (t) => t.querySelector('button[aria-label="Mute drops"]')?.getAttribute('aria-pressed');
  bindings.handlers.GetPref = (key) => (key === 'mute_drops' ? false : null);
  let t = await remount();
  check('a saved drops unmute is read back on a fresh load (not pressed)', dropsPressed(t) === 'false', String(dropsPressed(t)));
  delete bindings.handlers.GetPref;
  t = await remount();
  check('no saved pref: drops start muted on a fresh load (pressed)', dropsPressed(t) === 'true', String(dropsPressed(t)));
  check('the drops fader reads its 80 % default on a fresh load', t.querySelector('input[aria-label="Drops volume"]')?.value === '80', String(t.querySelector('input[aria-label="Drops volume"]')?.value));
  unmount(inst);
}

console.log('O. high-res radar: the Appearance row is On by default, a change is saved and applied, a refused save rolls back');
{
  const appearance = () => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'Appearance');
  const hrGroup = () => appearance()?.querySelector('[role="group"][aria-label="Use high-res radar when available"]');
  const hrBtn = (label) => [...(hrGroup()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const hrSets = () => bindings.calls.filter((c) => c.method === 'SetHighResRadar').map((c) => c.args[0]);
  unmount(inst);
  const hrRoot = document.createElement('div');
  document.body.appendChild(hrRoot);
  const hrInst = mount(mod.default, { target: hrRoot, props: { openDocs: () => {} } });
  await sleep(150);
  check('the row carries the On and Off buttons under its name', !!hrGroup() && !!hrBtn('On') && !!hrBtn('Off'));
  check('the row is labelled with its name in the Appearance card', !!appearance()?.textContent.includes('Use high-res radar when available'));
  check('On is the default on a plain mount (pressed)', hrBtn('On')?.getAttribute('aria-pressed') === 'true');
  check('no save on a plain mount', hrSets().length === 0, JSON.stringify(hrSets()));
  hrBtn('Off').click();
  await sleep(40);
  check('Off is saved once with false', JSON.stringify(hrSets()) === '[false]', JSON.stringify(hrSets()));
  check('Off shows pressed at once', hrBtn('Off')?.getAttribute('aria-pressed') === 'true' && hrBtn('On')?.getAttribute('aria-pressed') === 'false');
  const infoBtn = appearance()?.querySelector('button[aria-label="More information about Use high-res radar when available"]');
  infoBtn?.click();
  await sleep(40);
  check(
    'the info text says what Off shows and that renders are kept',
    (document.body.textContent || '').includes("Off shows the game's own radar everywhere. Renders are kept either way.") ||
      (document.body.textContent || '').includes('Renders are kept either way.'),
  );
  infoBtn?.click();
  await sleep(20);
  bindings.handlers.SetHighResRadar = () => {
    throw new Error('The setting could not be saved.');
  };
  hrBtn('On').click();
  await sleep(40);
  check('a refused save rolls back to Off', hrBtn('Off')?.getAttribute('aria-pressed') === 'true' && hrBtn('On')?.getAttribute('aria-pressed') === 'false');
  check('and says so', (document.body.textContent || '').includes('The setting could not be saved.'));
  delete bindings.handlers.SetHighResRadar;
  hrBtn('On').click();
  await sleep(40);
  check('On again is saved', JSON.stringify(hrSets()) === '[false,false,true]' || hrSets().at(-1) === true, JSON.stringify(hrSets()));
  unmount(hrInst);
  inst = mount(mod.default, { target: document.createElement('div'), props: { openDocs: () => {} } });
}

console.log('P. CS2 data archive on the card: Export data and Import data (cancel, success, failure, refusal; export off without complete data)');
{
  const cs2Card = () => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'CS2 data');
  const cardBtn = (label) => [...(cs2Card()?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === label);
  const callsOf = (m) => bindings.calls.filter((c) => c.method === m).map((c) => c.args[0]);
  let chosenArchive = '';
  let exportAnswer = null;
  let importAnswer = null;
  bindings.MapPackService.CS2DataDefaultName = () => Promise.resolve('spectra-cs2-data-2026-12-28.zip');
  bindings.MapPackService.ChooseCS2DataFile = () => {
    bindings.calls.push({ method: 'ChooseCS2DataFile', args: [] });
    return Promise.resolve(chosenArchive);
  };
  bindings.MapPackService.ExportCS2Data = (dest) => {
    bindings.calls.push({ method: 'ExportCS2Data', args: [dest] });
    return Promise.resolve(exportAnswer);
  };
  bindings.MapPackService.ImportCS2Data = (src) => {
    bindings.calls.push({ method: 'ImportCS2Data', args: [src] });
    return Promise.resolve(importAnswer);
  };
  unmount(inst);
  const pRoot = document.createElement('div');
  document.body.appendChild(pRoot);
  mpStatusMock = { found: true, path: '/cs2', manual: false, maps: ['de_mirage'], shapes: true, packs: true, icons: true, sounds: true, weapons: true };
  let pInst = mount(mod.default, { target: pRoot, props: { openDocs: () => {} } });
  await sleep(150);
  check('P: Export data and Import data sit on the CS2 data card', !!cardBtn('Export data') && !!cardBtn('Import data'));
  check('P: Export is on with complete data', !!cardBtn('Export data') && !cardBtn('Export data').disabled);

  saveFileResult = '';
  const saves = callsOf('SaveFile').length;
  cardBtn('Export data').click();
  await sleep(60);
  check('P: export cancel asks for a file and writes nothing', callsOf('SaveFile').length === saves + 1 && callsOf('ExportCS2Data').length === 0, JSON.stringify(callsOf('ExportCS2Data')));
  check('P: export cancel says nothing', !cs2Card()?.querySelector('[role="status"]') && !cs2Card()?.querySelector('[role="alert"]'));

  saveFileResult = '/out/spectra-cs2-data.zip';
  exportAnswer = { path: '/out/spectra-cs2-data.zip', maps: ['de_mirage', 'de_nuke'], files: 12, bytes: 5 * 1024 * 1024, error: '' };
  cardBtn('Export data').click();
  await sleep(60);
  check('P: export success saves to the chosen path', JSON.stringify(callsOf('ExportCS2Data')) === '["/out/spectra-cs2-data.zip"]', JSON.stringify(callsOf('ExportCS2Data')));
  const doneLine = cs2Card()?.querySelector('[role="status"]')?.textContent || '';
  check('P: export success says where the zip was saved, its maps and its size', doneLine.includes('/out/spectra-cs2-data.zip') && doneLine.includes('2 maps') && doneLine.includes('5.0 MB'), doneLine);

  exportAnswer = { path: '/out/x.zip', maps: [], files: 0, bytes: 0, error: 'The CS2 data could not be exported: disk full' };
  cardBtn('Export data').click();
  await sleep(60);
  const expErr = cs2Card()?.querySelector('[role="alert"]');
  check('P: export failure shows its message', (expErr?.textContent || '').includes('disk full'), expErr?.textContent || '');
  const dismissExp = expErr?.querySelector('button[aria-label="Dismiss error"]');
  check('P: the error can be dismissed', !!dismissExp);
  dismissExp?.click();
  await sleep(20);
  check('P: dismissing clears it', !cs2Card()?.querySelector('[role="alert"]'));

  chosenArchive = '';
  cardBtn('Import data').click();
  await sleep(60);
  check('P: import cancel reads nothing', callsOf('ImportCS2Data').length === 0 && callsOf('ChooseCS2DataFile').length >= 1);

  chosenArchive = '/in/spectra-cs2-data.zip';
  importAnswer = { path: '/in/spectra-cs2-data.zip', maps: ['de_mirage'], files: 9, rulesChanged: false, geometryChanged: false, error: '' };
  cardBtn('Import data').click();
  await sleep(60);
  check('P: import success reads the chosen archive', JSON.stringify(callsOf('ImportCS2Data')) === '["/in/spectra-cs2-data.zip"]', JSON.stringify(callsOf('ImportCS2Data')));
  const impDone = cs2Card()?.querySelector('[role="status"]')?.textContent || '';
  check('P: import success says how many maps came in', impDone.includes('Imported 1 map from spectra-cs2-data.zip'), impDone);

  importAnswer = { path: '/in/x.zip', maps: [], files: 0, rulesChanged: false, geometryChanged: false, error: 'A read is running, so nothing was imported.' };
  cardBtn('Import data').click();
  await sleep(60);
  check('P: a refused import shows the refusal', (cs2Card()?.querySelector('[role="alert"]')?.textContent || '').includes('A read is running'));
  check('P: the buttons are free again after a refusal', !!cardBtn('Import data') && !cardBtn('Import data').disabled && !cardBtn('Export data').disabled);

  unmount(pInst);
  mpStatusMock = { found: false, path: '', manual: false, maps: [] };
  const pRoot2 = document.createElement('div');
  document.body.appendChild(pRoot2);
  pInst = mount(mod.default, { target: pRoot2, props: { openDocs: () => {} } });
  await sleep(150);
  check('P: Export is off while there is no complete data', !!cardBtn('Export data') && cardBtn('Export data').disabled);
  check('P: Import stays on without CS2 (it is the way to get the data here)', !!cardBtn('Import data') && !cardBtn('Import data').disabled);
  unmount(pInst);
  inst = mount(mod.default, { target: document.createElement('div'), props: { openDocs: () => {} } });
}

console.log('P2. an import that failed after its promote resets what a read resets; a refused one resets nothing');
{
  const services = await import(fileURL('src/lib/services.js'));
  let changedCalls = 0;
  const offChanged = services.onAssetsChanged(() => changedCalls++);
  bindings.MapPackService.ImportCS2Data = () =>
    Promise.resolve({ path: '/in/a.zip', maps: [], files: 0, changed: true, rulesChanged: false, geometryChanged: false, error: 'the database step failed' });
  const failed = await services.importCS2Data('/in/a.zip');
  check('P2: the failed import still reports its error', failed.error === 'the database step failed', String(failed.error));
  check('P2: a failed import past the promote runs the reset (assets changed once)', changedCalls === 1, String(changedCalls));
  bindings.MapPackService.ImportCS2Data = () =>
    Promise.resolve({ path: '/in/b.zip', maps: [], files: 0, changed: false, rulesChanged: false, geometryChanged: false, error: 'A read is running, so nothing was imported.' });
  await services.importCS2Data('/in/b.zip');
  check('P2: a refused import (changed false) runs no reset', changedCalls === 1, String(changedCalls));
  offChanged();
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
unmount();
console.log('V. Audio & voice: input device selector (missing device said), test microphone records, meters, plays back');
{
  // jsdom has no WebAudio: the test's playback needs only a context that decodes and starts a node.
  globalThis.AudioContext = class {
    constructor() {
      this.state = 'running';
      this.destination = {};
    }
    decodeAudioData() {
      return Promise.resolve({});
    }
    createBufferSource() {
      return { connect() {}, start() {}, stop() {} };
    }
    close() {}
  };
  const devices = [{ id: 'hw:1', name: 'Headset' }, { id: 'hw:2', name: 'Webcam' }];
  let pref = '';
  let missing = false;
  let micStatus = { recording: false, elapsedMs: 0, level: 0.4, error: '' };
  bindings.handlers.GetAudioInput = () => ({ device: pref, devices, missing, available: true });
  bindings.handlers.SetAudioInputDevice = (d) => {
    pref = d;
    return null;
  };
  bindings.handlers.StartTestRecording = () => ({ device: 'Headset', fellBack: false });
  bindings.handlers.Status = () => micStatus;
  bindings.handlers.StopTestRecording = () => btoa('RIFF');
  bindings.handlers.DiscardRecording = () => null;
  const t = document.createElement('div');
  document.body.appendChild(t);
  const vInst = mount(mod.default, { target: t, props: { openDocs: () => {} } });
  await sleep(200);
  const audioPanel = () => [...document.querySelectorAll('section.panel')].find((s) => s.querySelector('h2')?.textContent === 'Audio & voice');
  const select = () => audioPanel()?.querySelector('select[aria-label="Input device"]');
  const optionText = () => (select() ? [...select().options].map((o) => o.textContent).join('|') : '');
  check('the input device selector lists the system default and each device', optionText() === 'System default|Headset|Webcam', optionText());
  check('no missing-device note while the device is connected', !audioPanel().textContent.includes('Microphone not connected. Using the system default for now.'));
  pref = 'gone';
  missing = true;
  unmount(vInst);
  const v2 = mount(mod.default, { target: t, props: { openDocs: () => {} } });
  await sleep(200);
  check('a stored device that is not connected is said', audioPanel().textContent.includes('Microphone not connected. Using the system default for now.'));
  select().value = 'hw:2';
  select().dispatchEvent(new window.Event('change', { bubbles: true }));
  await sleep(40);
  check('choosing a device stores it', bindings.calls.filter((c) => c.method === 'SetAudioInputDevice').at(-1)?.args[0] === 'hw:2');
  const recordBtn = () => [...audioPanel().querySelectorAll('button')].find((b) => b.textContent.includes('Record test'));
  check('the test microphone button is offered', !!recordBtn());
  micStatus = { recording: true, elapsedMs: 1200, level: 0.4, error: '' };
  recordBtn().click();
  await sleep(250);
  check('the test starts a test recording', bindings.calls.filter((c) => c.method === 'StartTestRecording').length === 1);
  check('the test shows a live level meter', !!audioPanel().querySelector('[role="meter"]'));
  const stopBtn = [...audioPanel().querySelectorAll('button')].find((b) => b.textContent.trim() === 'Stop');
  stopBtn?.click();
  await sleep(120);
  check('stopping the test reads its bytes once', bindings.calls.filter((c) => c.method === 'StopTestRecording').length === 1);
  check('the test plays back and says it is not kept', audioPanel().textContent.includes('Playing the test recording. It is not kept.'));
  micStatus = { recording: false, elapsedMs: 0, level: 0, error: '' };
  bindings.handlers.StartTestRecording = () => {
    throw new Error('recording is not available');
  };
  recordBtn()?.click();
  await sleep(80);
  check('a platform without recording says so in the test', audioPanel().textContent.includes('Recording is not available on this computer.'));
  unmount(v2);
  delete globalThis.AudioContext;
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
