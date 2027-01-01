import './compile-worker-node.mjs';
import { copyClosure, freshCache } from './copy-closure.mjs';
// jsdom driver for MapPackPrompt: the REQUIRED first-run CS2 data screen
// (IMPLEMENTATION.md Part 5). Gate logic (any kind missing → open; a stale
// map pack → open even with every kind present; Map data
// needs the map packs AND the map shapes), the not-found variant (only
// "Choose folder…"), no dismissal of any kind (no "Not now", Escape and
// backdrop do nothing), the screen staying open until the read finishes
// and the pack reads current,
// the active binding App uses to hide the work pill, and failures staying
// on the screen.
//
// jsdom is a declared devDependency; from frontend/ run:
//   node --conditions browser test/map-pack-prompt.dom.mjs
// (the hook below makes the browser condition stick under a plain
// `node --test test/*.mjs` too — without it svelte resolves to the
// SERVER build and mount() throws, which the runner reports as a bare
// "pass 1" with zero checks executed).
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable"), so
// the driver adds it for every svelte specifier before anything imports
// one (the same hook combat.dom.mjs installs).
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser',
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

const dir = freshCache('map-pack-prompt');
// The modules the components reach are copied by closure (test/copy-closure.mjs). The harness's own
// compiles below overwrite the entries it customizes, so its rewrites still win.
copyClosure({
  dir,
  entries: [
  'components/MapPackPrompt.svelte',
  'components/Dialog.svelte',
  'assets.js',
  ],
});
mkdirSync(dir, { recursive: true });

// The services stub: every function MapPackPrompt (and lib/assets.js)
// pulls from lib/services.js reads its behaviour from globalThis.__stub,
// which the driver swaps per case. setCS2Dir calls are recorded — the
// prompt must only ever call it for a real folder pick, never for a
// dismissal (the retired suppression write is gone).
writeFileSync(
  join(dir, 'services-stub.js'),
  `const stub = () => globalThis.__stub;

// The Go status carries the one completeness answer (MapPackStatus.complete),
// derived here from its per-family flags the way assetgate.go does, and the
// pack staleness answer (MapPackStatus.stalePacks) rides the status verbatim.
export async function getMapPackStatus() {
  const s = stub().status;
  return { ...s, complete: !!(s.packs && s.shapes && s.icons && s.sounds && s.weapons) };
}
export async function getIconManifest() { return stub().icons; }
export async function getSoundManifest() { return stub().sounds; }
export async function extractAll(cs2Dir) { return stub().extractAll(cs2Dir); }
export async function setCS2Dir(path) {
  const s = stub();
  (s.setCS2DirCalls ||= []).push(path);
}
// Import data (the CS2 data archive): the picker answers the case's chooseArchive ('' = cancel), the
// import records its source, waits on importHold (optional) and answers the case's importOutcome.
export async function chooseCS2DataFile() { return stub().chooseArchive || ''; }
export async function importCS2Data(src) {
  const s = stub();
  (s.importCalls ||= []).push(src);
  if (s.importHold) await s.importHold();
  return s.importOutcome ? s.importOutcome(src) : { error: '', maps: [], run: null };
}
export async function chooseCS2Dir() { return stub().chooseDir || ''; }
export function onAssetProgress(cb) {
  const subs = (globalThis.__progressSubs ||= []);
  subs.push(cb);
  return () => {
    const i = subs.indexOf(cb);
    if (i >= 0) subs.splice(i, 1);
  };
}
// The Go run state (onAssetRun): the getter's snapshot at subscribe time, then
// every run snapshot the test emits (emitRun). The lock follows it.
export function onAssetRun(cb) {
  const subs = (globalThis.__runSubs ||= []);
  subs.push(cb);
  cb(globalThis.__stub?.run ?? null);
  return () => {
    const i = subs.indexOf(cb);
    if (i >= 0) subs.splice(i, 1);
  };
}
// settleAssetRun: the read of the run state once a call has returned (the call's final run, or none).
// The stub's run is the case's own answer, so there is nothing to close here.
export async function settleAssetRun() {}
// holdAssetRunPoll: the poll of the run state while a call runs. The stub answers by its cases, so no poll.
export function holdAssetRunPoll() { return () => {}; }
export function errText(e) { return String((e && e.message) || e); }
// The start question (the backend's rule): lowMemory(cs2Dir) answers it per case.
export async function lowMemoryWarning(cs2Dir) {
  const s = stub();
  return s.lowMemory ? !!s.lowMemory(cs2Dir) : false;
}
// The map list (MapChoices): the probe is the stub's choices() and a save is
// recorded in setMapsCalls, then applied to the stub's own selection.
export async function getMapChoices(cs2Dir) {
  const s = stub();
  (s.mapChoiceCalls ||= []).push(cs2Dir);
  // holdChoices (optional) parks this probe until the test releases it.
  if (s.holdChoices) await s.holdChoices();
  return s.choices ? s.choices() : { cs2Dir, found: true, selected: 0, maps: [] };
}
// The start-up crash notice: the driver sets the store itself; closing is recorded.
export async function getCrashNotice() {
  return { show: false, jobs: [] };
}
export async function dismissCrashNotice() {
  globalThis.__crashDismissed = (globalThis.__crashDismissed || 0) + 1;
}
export async function getTileDetail() { return stub().tileDetail || 'fhd'; }
export async function setTileDetail(key) {
  const s = stub();
  (s.setTileDetailCalls ||= []).push(key);
  if (s.failSetTileDetail) throw new Error('The detail could not be saved.');
  s.tileDetail = key;
}
// The extracted maps (ExtractedMaps): the case's list, copied per call.
export async function extractedMaps() { return (stub().extracted || []).map((m) => ({ ...m })); }
// RenderMaps for one batch: one call carries every map of the batch. The case answers each map through
// s.render (a promise the test resolves per map); a clean answer gives each map its render, as Go does.
// The first failure is the call's error. The run rows go out as Go emits them: every map of the batch queued,
// each one running as its draw starts, then done or failed as it ends, and the closing snapshot inactive.
export async function renderMaps(cs2Dir, names) {
  const s = stub();
  (s.renderCalls ||= []).push([...names]);
  const state = new Map(names.map((n) => [n, 'queued']));
  const errs = new Map();
  const emitRows = (active) => {
    const items = names.map((n) => ({ id: 'map:' + n, kind: 'map', name: n, state: state.get(n), error: errs.get(n) || '', fraction: 0, done: 0, total: 0 }));
    [...(globalThis.__runSubs || [])].forEach((cb) => cb({ kind: 'render', active, fraction: 0, items }));
  };
  emitRows(true);
  const outs = await Promise.all(
    names.map((n) => {
      state.set(n, 'running');
      emitRows(true);
      const pending = s.render ? s.render(n) : Promise.resolve({ error: '', run: null });
      return pending.then((out) => {
        // As Go: a clean render is on disk before its row says done, so a reader of the list sees it then.
        if (out.error) {
          state.set(n, 'failed');
          errs.set(n, out.error);
        } else {
          state.set(n, 'done');
          const m = (s.extracted || []).find((x) => x.name === n);
          if (m) m.render = s.renderResolution || 'fhd';
        }
        emitRows(true);
        return out;
      });
    }),
  );
  emitRows(false);
  const failure = outs.find((out) => out.error);
  return { error: failure ? failure.error : '', run: null };
}
// cancelRenderMap: the backend takes a waiting map out of its batch (the case records the cancel).
export async function cancelRenderMap(name) {
  const s = stub();
  (s.cancelCalls ||= []).push(name);
  return true;
}
export async function setMapsSelected(cs2Dir, names, selected) {
  const s = stub();
  (s.setMapsCalls ||= []).push({ names: [...names], selected });
  // holdSave (optional) parks this save until the test releases it.
  if (s.holdSave) await s.holdSave();
  if (s.applyMaps) s.applyMaps(names, selected);
}
`,
);

import { compileModule } from 'svelte/compiler';
mkdirSync(join(dir, 'components'), { recursive: true });
// .svelte.js modules (runes) are compiled as modules; the dialog's own state
// store (cs2setup) rides along the same way.
writeFileSync(
  join(dir, 'cs2setup.js'),
  compileModule(readFileSync('src/lib/cs2setup.svelte.js', 'utf8'), { generate: 'client' }).js.code,
);
writeFileSync(
  join(dir, 'assetrunrows.js'),
  readFileSync('src/lib/assetrunrows.js', 'utf8').replace("'./replay/exportprogress.js'", `'${pathToFileURL('src/lib/replay/exportprogress.js').href}'`),
);
// Every relative import of a compiled component points at the real tree.
const toRealTree = (src, from) =>
  src.replace(/'\.\.\/([\w./-]+)'/g, (m, rel) => `'${pathToFileURL(join('src/lib', rel)).href}'`);

const svelteCompile = (src, filename, out) => {
  const code = compile(src, { filename, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
};

// Dialog (no imports) → local bundle; MapPackPrompt's imports rewritten
// to the local bundle/stub/assets copy; lib/assets.js (plain JS) rewritten
// to the stub services + a workstate stub (assets reports its aggregated
// failure there — the stub RECORDS the calls so the driver can pin the
// indicator wiring); harness → local bundle. MapPackPrompt no longer
// renders StatusChip (progress moved to the floating indicator), so no
// chip bundle is compiled here any more.
svelteCompile(
  readFileSync('src/lib/components/Dialog.svelte', 'utf8'),
  'Dialog.svelte',
  join(dir, 'dialog.js'),
);
writeFileSync(
  join(dir, 'workstate-stub.js'),
  `// Records the failure messages assets.js hands the work indicator.
export function runWork(source, promise) {
  return Promise.resolve(promise);
}
export function reportWorkError(msg) {
  (globalThis.__workErrors ||= []).push(String(msg));
}
`,
);
writeFileSync(
  join(dir, 'radartiles-stub.js'),
  `export function invalidateTiles() { globalThis.__tilesInvalidated = (globalThis.__tilesInvalidated || 0) + 1; }\n`,
);
writeFileSync(
  join(dir, 'assets.js'),
  readFileSync('src/lib/assets.js', 'utf8')
    .replace("'./services.js'", "'./services-stub.js'")
    .replace("'./workstate.svelte.js'", "'./workstate-stub.js'")
    .replace("'./components/radartiles.js'", "'./radartiles-stub.js'"),
);
const tileDetailSrc = readFileSync('src/lib/components/TileDetailChoice.svelte', 'utf8')
  .replace("'../services.js'", "'./services-stub.js'")
  .replace("from '../replay/exportSettings.js'", `from '${pathToFileURL('src/lib/replay/exportSettings.js').href}'`)
  .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`);
// The shared tile detail store (tiledetailstore.js) is written beside the bundles with the services stub, so the
// choice and the map list read and write one store, as in the app.
writeFileSync(
  join(dir, 'tiledetailstore.js'),
  readFileSync('src/lib/tiledetailstore.js', 'utf8')
    .replace("'./services.js'", "'./services-stub.js'")
    .replace("'./replay/exportSettings.js'", `'${pathToFileURL('src/lib/replay/exportSettings.js').href}'`),
);
svelteCompile(
  tileDetailSrc.replace("'../tiledetailstore.js'", "'./tiledetailstore.js'"),
  'TileDetailChoice.svelte',
  join(dir, 'tiledetail-bundle.js'),
);
const promptSrc = readFileSync('src/lib/components/MapPackPrompt.svelte', 'utf8')
  .replace("import TileDetailChoice from './TileDetailChoice.svelte';", "import TileDetailChoice from './tiledetail-bundle.js';")
  .replace("import MapRenderList from './MapRenderList.svelte';", "import MapRenderList from './components/MapRenderList.js';")
  .replace("'../services.js'", "'./services-stub.js'")
  .replace("'../assets.js'", "'./assets.js'")
  .replace("'./Dialog.svelte'", "'./dialog.js'")
  .replace("'./StatusChip.svelte'", "'./components/StatusChip.js'")
  .replace("'../cs2setup.svelte.js'", "'./cs2setup.js'")
  .replace("from '../fmt.js'", `from '${pathToFileURL('src/lib/fmt.js').href}'`)
  .replace("from '../assetrunorder.js'", `from '${pathToFileURL('src/lib/assetrunorder.js').href}'`)
  .replace("import SubTabs from './SubTabs.svelte';", "import SubTabs from './subtabs-bundle.js';")
  .replace("'./AssetRunList.svelte'", "'./components/AssetRunList.js'")
  .replace("'./ErrorBanner.svelte'", "'./components/ErrorBanner.js'")
  .replace("'./ConfirmDialog.svelte'", "'./confirm-bundle.js'")
  .replace("'./CrashNotice.svelte'", "'./crashnotice-bundle.js'")
  // plumbing (Strings Stage 3): the prompt imports the strings catalog —
  // resolve it from the real tree.
  .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`);
const mapChoicesSrc = readFileSync('src/lib/components/MapChoices.svelte', 'utf8')
  .replace("'../services.js'", "'./services-stub.js'")
  .replace("'../listnav.js'", `'${pathToFileURL('src/lib/listnav.js').href}'`)
  .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`)
  .replace("'./Popover.svelte'", "'./popover-bundle.js'");
svelteCompile(
  readFileSync('src/lib/components/Popover.svelte', 'utf8'),
  'Popover.svelte',
  join(dir, 'popover-bundle.js'),
);
svelteCompile(mapChoicesSrc, 'MapChoices.svelte', join(dir, 'mapchoices-bundle.js'));
svelteCompile(
  toRealTree(readFileSync('src/lib/components/AssetRunList.svelte', 'utf8'), 'components').replace("'./StatusChip.svelte'", "'./StatusChip.js'"),
  'AssetRunList.svelte',
  join(dir, 'components', 'AssetRunList.js'),
);
svelteCompile(
  toRealTree(readFileSync('src/lib/components/MapRenderList.svelte', 'utf8').replace("'../tiledetailstore.js'", "'__STORE__'"), 'components')
    .replace("'__STORE__'", "'../tiledetailstore.js'")
    .replace("'./StatusChip.svelte'", "'./StatusChip.js'"),
  'MapRenderList.svelte',
  join(dir, 'components', 'MapRenderList.js'),
);
writeFileSync(join(dir, 'renderqueue.js'), readFileSync('src/lib/renderqueue.js', 'utf8'));
svelteCompile(
  toRealTree(readFileSync('src/lib/components/StatusChip.svelte', 'utf8'), 'components'),
  'StatusChip.svelte',
  join(dir, 'components', 'StatusChip.js'),
);
svelteCompile(
  promptSrc.replace("'./MapChoices.svelte'", "'./mapchoices-bundle.js'"),
  'MapPackPrompt.svelte',
  join(dir, 'mappackprompt-bundle.js'),
);
// CrashNotice and its store (rune module) on the stub services.
writeFileSync(
  join(dir, 'crashnotice-store.js'),
  compileModule(readFileSync('src/lib/crashnotice.svelte.js', 'utf8').replace("'./services.js'", "'./services-stub.js'"), { generate: 'client' }).js.code,
);
svelteCompile(
  readFileSync('src/lib/components/CrashNotice.svelte', 'utf8')
    .replace("'../crashnotice.svelte.js'", "'./crashnotice-store.js'")
    .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`),
  'CrashNotice.svelte',
  join(dir, 'crashnotice-bundle.js'),
);
// ConfirmDialog (the low-memory question) rides the same way: its Dialog and strings from the real tree.
svelteCompile(
  readFileSync('src/lib/components/ConfirmDialog.svelte', 'utf8')
    .replace("'./Dialog.svelte'", "'./dialog.js'")
    .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`),
  'ConfirmDialog.svelte',
  join(dir, 'confirm-bundle.js'),
);
svelteCompile(
  readFileSync('src/lib/components/SubTabs.svelte', 'utf8'),
  'SubTabs.svelte',
  join(dir, 'subtabs-bundle.js'),
);
svelteCompile(
  readFileSync('test/map-pack-prompt.harness.svelte', 'utf8'),
  'harness.svelte',
  join(dir, 'harness.js'),
);

const { mount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);
const target = document.createElement('div');
document.body.appendChild(target);
mount(mod.default, { target });

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
await sleep();

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const $ = (sel) => [...document.querySelectorAll(sel)];
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const key = (el, k) =>
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
const panel = () => $('.dlg-panel')[0];
const backdrop = () => $('.dlg-back')[0];
const open = () => $('.dlg-back').length > 0;
const actions = () => $('.pk-actions button');
const actionLabels = () => actions().map((b) => b.textContent.trim());
const primary = () => actions().find((b) => b.classList.contains('primary'));
const byLabel = (t) => actions().find((b) => b.textContent.trim() === t);
const errorLine = () => panel()?.querySelector('p.error[role="alert"]')?.textContent.trim();
const kindStates = () =>
  $('.pk-kinds li').map((li) => [...li.children].map((c) => c.textContent.trim()).join(' '));
const emitProgress = (p) => [...(globalThis.__progressSubs || [])].forEach((cb) => cb(p));
// emitRun sends a snapshot as Go does: the run's kind (a read unless the case says otherwise) rides on it.
const emitRun = (snap) => [...(globalThis.__runSubs || [])].forEach((cb) => cb({ kind: 'read', ...snap }));
// The finished view (a read or import ended with the data ready): the screen stays open with Done and Back.
const finishedShown = () => (panel()?.querySelector('.pk-title')?.textContent || '') === 'CS2 data is ready';
const doneBtnOf = () => byLabel('Done');
const checkFinished = (tag) => {
  check(`${tag}: stays open after the success, in the finished view`, open() && finishedShown(), String(panel()?.querySelector('.pk-title')?.textContent));
  check(`${tag}: exactly Back and Done`, actionLabels().join('|') === 'Back|Done', actionLabels().join('|'));
  check(`${tag}: Done has the focus`, document.activeElement === doneBtnOf(), String(document.activeElement?.textContent));
};
// resetScreen leaves the screen closed whatever the section before left: complete data, a read when the
// screen still asks for one (the data is ready after it), then Done.
const resetScreen = async () => {
  globalThis.__stub = allPresent();
  await maybePrompt();
  if (open() && !doneBtnOf()) {
    click(primary());
    for (let i = 0; i < 100 && !doneBtnOf(); i++) await sleep(10);
  }
  if (doneBtnOf()) {
    click(doneBtnOf());
    await sleep();
  }
};
const maybePrompt = async () => {
  await globalThis.__prompt.maybePrompt();
  await sleep();
};

// Everything present: maps WITH shapes, icons, sounds — and every pack
// written by this build's extractor (stalePacks false).
const allPresent = () => ({
  status: {
    found: true,
    path: '/games/steam/steamapps/common/Counter-Strike Global Offensive',
    manual: false,
    maps: ['de_mirage', 'de_nuke'],
    shapes: true,
    weapons: true,
    packs: true,
    icons: true,
    sounds: true,
    stalePacks: false,
  },
  icons: { extracted: true, count: 120, icons: {} },
  sounds: { extracted: true, count: 45, sounds: {} },
  setCS2DirCalls: [],
  chooseDir: '',
  // One ExtractAll call runs every kind (Go's ExtractAllOutcome report).
  extractAll: async () => ({
    cs2Dir: '',
    steps: [
      { name: 'map packs', count: 1, items: ['de_mirage'], errors: [] },
      { name: 'render geometry', count: 1, items: [], errors: [] },
      { name: 'icons', count: 120, items: [], errors: [] },
      { name: 'sounds', count: 45, items: [], errors: [] },
      { name: 'weapons', count: 62, items: [], errors: [] },
    ],
  }),
});
// A stub whose status is a fresh copy, so one case cannot leak into the next.
const withStatus = (patch, base = allPresent()) => ({
  ...base,
  status: { ...base.status, ...patch },
});

console.log('A. every kind present, every pack fresh → no screen, not active');
globalThis.__stub = allPresent();
await maybePrompt();
check('closed', !open());
check('active is false (work pill shown)', globalThis.__active() === false);

console.log('A2. a stale map pack reopens the screen with every kind present, and the read clears it');
globalThis.__stub = withStatus({ stalePacks: true });
await maybePrompt();
check('opens for the stale pack', open());
check('active is true (work pill hidden)', globalThis.__active() === true);
check(
  'CS2 data reads Outdated (every part is present)',
  kindStates().includes('CS2 data Outdated'),
  JSON.stringify(kindStates()),
);
check('actions: Choose folder… and Read CS2 data', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));
key(panel(), 'Escape');
click(backdrop());
await sleep();
check('no dismissal for a stale pack either', open());
// The read brings the pack up to date: the run rewrites it with this build's
// extractor, so the next probe reads no staleness (Go: mapPackStateOf over
// mappack.ExtractorVersion).
globalThis.__stub.extractAll = async () => {
  globalThis.__stub.status = { ...globalThis.__stub.status, stalePacks: false };
  return {
    cs2Dir: '',
    steps: [
      { name: 'map packs', count: 1, items: ['de_mirage'], errors: [] },
      { name: 'render geometry', count: 1, items: [], errors: [] },
      { name: 'icons', count: 120, items: [], errors: [] },
      { name: 'sounds', count: 45, items: [], errors: [] },
      { name: 'weapons', count: 62, items: [], errors: [] },
    ],
  };
};
click(primary());
await sleep(120);
checkFinished('A2');
click(backdrop());
await sleep();
check('A2: a backdrop click in the finished view is a close (the data is ready)', !open());
globalThis.__stub.status = { ...globalThis.__stub.status, stalePacks: false };

console.log('B. maps without map shapes → the screen opens (Map data is incomplete)');
globalThis.__stub = withStatus({ shapes: false });
await maybePrompt();
check('opens', open());
check('active is true (work pill hidden)', globalThis.__active() === true);
check(
  'labelled CS2 data',
  panel()?.getAttribute('aria-label') === 'Set up CS2 data',
  panel()?.getAttribute('aria-label'),
);
check('found variant heading', panel()?.querySelector('.pk-title')?.textContent === 'Found Counter-Strike 2');
check('actions: Choose folder… and Read CS2 data', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));
check(
  'one CS2 data status: Missing while the map shapes are absent',
  JSON.stringify(kindStates()) === JSON.stringify(['CS2 data Missing']),
  JSON.stringify(kindStates()),
);

console.log('C. no dismissal of any kind');
check('no "Not now" control', !actionLabels().some((t) => /Not now/.test(t)));
key(panel(), 'Escape');
await sleep();
check('Escape does not close', open());
click(backdrop());
await sleep();
check('backdrop click does not close', open());

console.log('C2. weapon data missing keeps the screen up (weapon data is part of CS2 data)');
globalThis.__stub = withStatus({ weapons: false });
await maybePrompt();
check('opens with the rest present', open());
check('CS2 data reads Missing', kindStates().includes('CS2 data Missing'), JSON.stringify(kindStates()));

console.log('D. not found → only Choose folder…');
globalThis.__stub = { ...allPresent(), status: { found: false, path: '', maps: [] }, icons: { extracted: false }, sounds: { extracted: false } };
await maybePrompt();
check('opens', open());
check('title = not found', panel()?.querySelector('.pk-title')?.textContent === 'Counter-Strike 2 not found');
check('Choose folder… and Import data, no read', actionLabels().join('|') === 'Choose folder…|Import data', actionLabels().join('|'));
key(panel(), 'Escape');
click(backdrop());
await sleep();
check('still open after Escape and backdrop', open());

console.log('E. Choose folder validates, then the screen flips to Read');
globalThis.__stub = {
  ...allPresent(),
  status: { found: false, path: '', maps: [] },
  icons: { extracted: false },
  sounds: { extracted: false },
  chooseDir: '/picked/cs2',
};
await maybePrompt();
globalThis.__stub.status = withStatus({ found: true, path: '/picked/cs2', maps: [], shapes: false }).status;
click(byLabel('Choose folder…'));
await sleep(80);
check('setCS2Dir called with the picked folder', globalThis.__stub.setCS2DirCalls.join() === '/picked/cs2', String(globalThis.__stub.setCS2DirCalls));
check('flips to found variant with Read', byLabel('Read CS2 data') !== undefined, actionLabels().join('|'));
check('still open (kinds still missing)', open());

console.log('F. reading keeps the screen up until every kind is present');
let finish;
globalThis.__stub = withStatus({ maps: [], shapes: false, packs: false, icons: false, sounds: false }, allPresent());
globalThis.__stub.extractAll = async () => {
  // The map data kind's read gates the run; the other kinds land after it.
  await new Promise((r) => (finish = r));
  globalThis.__stub.status = {
    ...globalThis.__stub.status,
    maps: ['de_mirage'],
    shapes: true,
    packs: true,
    icons: true,
    sounds: true,
  };
  return {
    cs2Dir: '',
    steps: [
      { name: 'map packs', count: 1, items: ['de_mirage'], errors: [] },
      { name: 'render geometry', count: 1, items: [], errors: [] },
      { name: 'icons', count: 10, items: [], errors: [] },
      { name: 'sounds', count: 5, items: [], errors: [] },
      { name: 'weapons', count: 62, items: [], errors: [] },
    ],
  };
};
await maybePrompt();
check('opens for the read', open());
click(primary());
await sleep(10);
check('still open while the map data read runs', open());
check('the kinds row is hidden while the read runs (the title says it)', kindStates().length === 0, JSON.stringify(kindStates()));
check('Choose folder… hidden while reading (the list has the room)', byLabel('Choose folder…') === undefined);
emitProgress({ family: 'map-packs', stage: 'x', done: 1, total: 2 });
await sleep(10);
finish();
await sleep(120);
checkFinished('F');
click(doneBtnOf());
await sleep();
check('F: Done closes the screen', !open() && globalThis.__active() === false);

console.log('G. a failed read stays on the screen with its error');
globalThis.__stub = withStatus({ maps: [], packs: false, icons: false }, allPresent());
globalThis.__stub.extractAll = async () => {
  throw new Error('vpk open failed');
};
await maybePrompt();
click(primary());
await sleep(80);
check('still open after the failed read', open());
check('failure shown on the screen', (errorLine() || '').includes('map data'), String(errorLine()));

console.log('H. probe rejection surfaces on the screen, still not dismissable, Retry re-probes');
let probes = 0;
let probeHealthy = false;
globalThis.__stub = {
  get status() {
    probes++;
    if (!probeHealthy) throw new Error('status probe failed');
    return allPresent().status;
  },
  icons: allPresent().icons,
  sounds: allPresent().sounds,
  setCS2DirCalls: [],
};
await maybePrompt();
check('opens', open());
check(
  'error shown',
  errorLine() === 'Couldn’t check the CS2 data: status probe failed',
  JSON.stringify(errorLine()),
);
key(panel(), 'Escape');
await sleep();
check('still open after Escape', open());
check('Retry offered on probe error', byLabel('Retry') !== undefined, actionLabels().join('|'));
const probesBeforeRetry = probes;
probeHealthy = true;
click(byLabel('Retry'));
await sleep(80);
check('Retry calls the probe again', probes > probesBeforeRetry, `${probesBeforeRetry} → ${probes}`);
checkFinished('H');
click(doneBtnOf());
await sleep();
check('healthy retry with everything present → Done closes it', !open());

console.log('I. the dev-only skip flag hides the prompt for this launch; the status stays honest');
globalThis.__stub = withStatus({ packs: false, icons: false, skipFirstRunPrompt: true });
await maybePrompt();
check('closed with -skip-first-run-prompt', !open());
check('active is false with -skip-first-run-prompt', globalThis.__active() === false);

console.log('J. the post-promote closing payload re-probes: CS2 data that became complete reads Ready');
globalThis.__stub = withStatus({ icons: false, sounds: false });
await maybePrompt();
check('opens with icons and sounds missing', open());
check('CS2 data Missing before the promote', kindStates().includes('CS2 data Missing'), JSON.stringify(kindStates()));
globalThis.__stub = allPresent(); // every part is live now
emitProgress({ family: 'promote', stage: 'promote', done: 1, total: 1 });
await sleep();
check('the post-promote probe does not close an open screen (nothing closes it on its own)', open(), JSON.stringify(kindStates()));
check('J: the status reads Ready', kindStates().includes('CS2 data Ready'), JSON.stringify(kindStates()));
click(doneBtnOf());
await sleep();
check('J: Done closes it', !open());

console.log('K. CS2 data stays Reading… for the whole run, closing payloads included');
globalThis.__stub = withStatus({ icons: false, sounds: false });
let releaseRun;
const midRunLabels = [];
globalThis.__stub.extractAll = async () => {
  emitProgress({ family: 'icons', stage: 'extract', done: 1, total: 2 });
  await sleep();
  midRunLabels.push(document.querySelector('.pk-title')?.textContent.trim());
  emitProgress({ family: 'icons', stage: 'extract', done: 2, total: 2 });
  await sleep();
  midRunLabels.push(document.querySelector('.pk-title')?.textContent.trim());
  await new Promise((r) => (releaseRun = r));
  return { cs2Dir: '', steps: [{ name: 'icons', count: 2, items: [], errors: [] }] };
};
await maybePrompt();
check('opens for the icon read', open());
click(primary());
await sleep(150); // the stub reports both icon payloads, then parks on releaseRun
check('the title reads Reading Counter-Strike 2 data while the run is going', midRunLabels[0] === 'Reading Counter-Strike 2 data', JSON.stringify(midRunLabels));
check('the title still reads it after a closing payload (the run is not over)', midRunLabels[1] === 'Reading Counter-Strike 2 data', JSON.stringify(midRunLabels));
releaseRun();
await sleep(80);
check('the screen stays up with the run finished (sounds still missing)', open());
// The sounds arrive (a later read) and the data is ready: the finished view, then Done closes it.
globalThis.__stub.status = allPresent().status;
globalThis.__stub.extractAll = allPresent().extractAll;
click(primary());
await sleep(60);
checkFinished('K');
click(doneBtnOf());
await sleep();
check('K: Done closes the screen', !open());

// The map list: a fixed install with a pool (the active-duty maps), two other
// offered maps and one the install does not offer. selected is a mutable set
// the stub's applyMaps changes, as the Go save would.
const mapRows = [
  { name: 'de_ancient', activeDuty: true, groupType: 'active', offered: true, extracted: true },
  { name: 'de_dust2', activeDuty: true, groupType: 'active', offered: true, extracted: true },
  { name: 'de_mirage', activeDuty: true, groupType: 'active', offered: true, extracted: false },
  { name: 'de_nuke', activeDuty: false, groupType: 'reserves', offered: true, extracted: false },
  { name: 'de_cbble', activeDuty: false, groupType: 'reserves', offered: true, extracted: false },
  { name: 'de_zeta', activeDuty: false, groupType: '', offered: false, extracted: false },
];
const mapsFixture = (selectedNames) => {
  const sel = new Set(selectedNames);
  const st = {
    ...allPresent(),
    status: { ...allPresent().status, icons: false },
    choices: () => ({
      cs2Dir: '/games/cs2',
      found: true,
      selected: sel.size,
      maps: mapRows.map((m) => ({ ...m, selected: sel.has(m.name) })),
    }),
    applyMaps: (names, selected) => names.forEach((n) => (selected ? sel.add(n) : sel.delete(n))),
  };
  return st;
};

console.log('L. the map list: one collapsed line, expandable groups, shortcuts, saves at once');
// Close the screen first, so the next open mounts the list afresh (Dialog
// unmounts its content when closed, as it does in the app).
// A finished view left open by the section before: Done closes it.
if (open() && doneBtnOf()) {
  click(doneBtnOf());
  await sleep();
}
globalThis.__stub = allPresent();
await maybePrompt();
check('closed before the map cases', !open());
globalThis.__stub = mapsFixture(['de_ancient', 'de_dust2', 'de_mirage']);
await maybePrompt();
check('the prompt opens for the icon read', open());
const line = () => $('.maps-line')[0];
check('collapsed to one line naming the count', line()?.textContent.includes('Maps: 3 selected'), line()?.textContent);
check('collapsed: aria-expanded is false', line()?.getAttribute('aria-expanded') === 'false');
check('collapsed: no checkbox grid rendered', $('.maps-grid').length === 0);
click(line());
await sleep();
check('expanded: aria-expanded is true', line().getAttribute('aria-expanded') === 'true');
const groups = () => $('.maps-group').map((h) => h.textContent.trim());
check('two groups: Active Duty and Other maps', JSON.stringify(groups()) === '["Active Duty","Other maps"]', JSON.stringify(groups()));
check('six rows, one per offered or known map', $('.maps-grid input[type=checkbox]').length === 6);
check('the offered-but-unlisted map is disabled', $('.maps-grid input[type=checkbox]').some((i) => i.disabled && i.closest('label').textContent.includes('de_zeta')));
check('filter box hidden at six maps', $('.maps-filter').length === 0);
check('Read stays enabled with three selected', !primary().disabled);
const byShortcut = (t) => $('.maps-tools button').find((b) => b.textContent.trim() === t);
click(byShortcut('All'));
await sleep(60);
check('All saves the offered maps not yet selected, in one call', globalThis.__stub.setMapsCalls?.[0]?.selected === true && JSON.stringify(globalThis.__stub.setMapsCalls[0].names) === '["de_nuke","de_cbble"]', JSON.stringify(globalThis.__stub.setMapsCalls));
check('the line follows the save (5 selected)', line().textContent.includes('Maps: 5 selected'), line().textContent);
click(byShortcut('Active Duty only'));
await sleep(60);
check('Active Duty only turns the others off in one call', globalThis.__stub.setMapsCalls[1]?.selected === false && JSON.stringify(globalThis.__stub.setMapsCalls[1].names) === '["de_nuke","de_cbble"]', JSON.stringify(globalThis.__stub.setMapsCalls));
check('back to three selected', line().textContent.includes('Maps: 3 selected'), line().textContent);
// The popover floats: Escape closes it and leaves the dialog open (the Dialog's own Escape would dismiss it).
check('the popover takes focus when it opens', document.activeElement?.id === 'maps-choice-panel');
document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await sleep(20);
check('Escape closes the popover (aria-expanded false)', line().getAttribute('aria-expanded') === 'false' && $('.maps-panel').length === 0);
check('Escape leaves the dialog open', open());

console.log('L2. a toggle re-probes without greying the rows out');
// The refresh after a save is held open, so the rows are checked mid-refresh.
let releaseRefresh;
globalThis.__stub.holdChoices = () => new Promise((r) => (releaseRefresh = r));
click(line());
await sleep();
const rowBoxes = () => $('.maps-grid input[type=checkbox]');
const nukeBox = () => rowBoxes().find((i) => i.closest('label').textContent.includes('de_nuke'));
check('rows open before the toggle', rowBoxes().length === 6 && !nukeBox().disabled);
click(nukeBox());
await sleep(30);
check('the save went through while the refresh is pending', globalThis.__stub.setMapsCalls.at(-1)?.names[0] === 'de_nuke');
check('the refresh is still pending', typeof releaseRefresh === 'function' && globalThis.__stub.mapChoiceCalls.length >= 2);
check('rows stay on screen during the refresh', rowBoxes().length === 6);
check('no row is disabled during the refresh', rowBoxes().filter((i) => i.disabled).length === 1 && rowBoxes().find((i) => i.disabled).closest('label').textContent.includes('de_zeta'), rowBoxes().map((i) => i.disabled).join(','));
check('the bulk buttons are enabled during the refresh', $('.maps-tools button').every((b) => !b.disabled));
check('the count still shows the last probed value while pending', line().textContent.includes('Maps: 3 selected'), line().textContent);
releaseRefresh();
globalThis.__stub.holdChoices = null;
await sleep(40);
check('the count follows the refresh once it arrives (4 selected)', line().textContent.includes('Maps: 4 selected'), line().textContent);
check('rows still enabled after the refresh', !nukeBox().disabled && nukeBox().checked);
click(line());
await sleep(20);

console.log('L3. the bulk buttons stay enabled through a save; a bulk click waits for a save in flight');
// The save itself is held open (the refresh is not), so the buttons are checked mid-save.
let releaseSave;
globalThis.__stub.holdSave = () => new Promise((r) => (releaseSave = r));
const bulk = (t) => $('.maps-tools button').find((b) => b.textContent.trim() === t);
const saveCount = () => globalThis.__stub.setMapsCalls.length;
click(line());
await sleep();
const beforeToggle = saveCount();
click(nukeBox());
await sleep(30);
check('a single toggle is saving (the save is held)', saveCount() === beforeToggle + 1 && typeof releaseSave === 'function');
check('Active Duty only stays enabled while the save is pending', bulk('Active Duty only') && !bulk('Active Duty only').disabled);
check('All stays enabled while the save is pending', bulk('All') && !bulk('All').disabled);
click(bulk('All'));
await sleep(30);
check('a bulk click during a save starts no second save', saveCount() === beforeToggle + 1, JSON.stringify(globalThis.__stub.setMapsCalls.slice(beforeToggle)));
releaseSave();
globalThis.__stub.holdSave = null;
await sleep(40);
check('the bulk buttons are enabled once the save returns', !bulk('All').disabled && !bulk('Active Duty only').disabled);
click(bulk('All'));
await sleep(40);
check('a bulk click after the save returns runs again', saveCount() > beforeToggle + 1, JSON.stringify(globalThis.__stub.setMapsCalls.slice(beforeToggle)));
click(line());
await sleep(20);

console.log('M. zero selected is a valid read; None sets an empty selection');
globalThis.__stub = mapsFixture(['de_ancient', 'de_dust2', 'de_mirage']);
await maybePrompt();
await sleep();
click(line());
await sleep(20);
check('a None button sits next to All', !!bulk('None') && !!bulk('All'));
const before = globalThis.__stub.setMapsCalls?.length || 0;
click(bulk('None'));
await sleep(60);
const calls = (globalThis.__stub.setMapsCalls || []).slice(before);
check('None saves the selected maps as off in one save, nothing as on', calls.length === 1 && calls[0].selected === false && ['de_ancient', 'de_dust2', 'de_mirage'].every((n) => calls[0].names.includes(n)), JSON.stringify(calls));
check('after None the count is zero', line().textContent.includes('Maps: 0 selected'), line().textContent);
check('Read enabled at zero', primary()?.disabled === false);
check('no zero-map reason is shown', !$('.pk-fine').some((p) => p.textContent.includes('Select at least one map')));
click(line());
await sleep(20);

console.log('N. an optional map that did not read is named in a note');
globalThis.__stub = allPresent();
await maybePrompt();
globalThis.__stub = mapsFixture(['de_ancient', 'de_dust2', 'de_mirage']);
globalThis.__stub.extractAll = async () => ({
  cs2Dir: '',
  steps: [
    {
      name: 'map packs',
      count: 2,
      items: ['de_dust2'],
      errors: [],
      notes: ['de_nuke (not extracted; the other maps are unaffected): radar pack missing'],
    },
  ],
});
await maybePrompt();
check('the prompt opens for the note case', open());
click(primary());
await sleep(120);
check('the note names the map', $('[role=status]').some((p) => p.textContent.includes('Note: de_nuke')), JSON.stringify($('[role=status]').map((p) => p.textContent)));

console.log('P. one overall read: never backward, no 100% until the promote closes');
globalThis.__stub = withStatus({ icons: false, sounds: false });
const readPct = [];
const samplePct = () => {
  const d = panel()?.querySelector('.arl .chip-pct')?.textContent || '';
  const m = d.match(/(\d+)%/);
  if (m) readPct.push(Number(m[1]));
};
let releasePromote;
let parked = false;
globalThis.__stub.extractAll = async () => {
  const steps = [
    ['map-packs', 0, 0], ['map-packs', 0, 2], ['map-packs', 1, 2], ['map-packs', 2, 2],
    ['icons', 0, 2], ['icons', 1, 2], ['icons', 2, 2],
    ['sounds', 0, 2], ['sounds', 2, 2],
    ['weapons', 0, 1], ['weapons', 1, 1],
    ['promote', 0, 0],
  ];
  for (const [i, [family, done, total]] of steps.entries()) {
    emitProgress({ family, stage: family === 'promote' ? 'promote' : 'extract', done, total });
    // The overall value and the rows come from the Go run state (onAssetRun).
    emitRun({ active: true, fraction: ((i + 1) / steps.length) * 0.99, items: [{ id: 'map:de_mirage', kind: 'map', name: 'de_mirage', state: 'running', step: 'pack', fraction: 0.5, done: 0, total: 0 }] });
    await sleep();
    samplePct();
  }
  await new Promise((r) => {
    parked = true;
    releasePromote = r;
  });
  emitProgress({ family: 'promote', stage: 'promote', done: 1, total: 1 });
  await sleep();
  samplePct();
  return { cs2Dir: '', steps: [
    { name: 'map packs', count: 2, items: [], errors: [] },
    { name: 'render geometry', count: 2, items: [], errors: [] },
    { name: 'icons', count: 2, items: [], errors: [] },
    { name: 'sounds', count: 2, items: [], errors: [] },
    { name: 'weapons', count: 1, items: [], errors: [] },
  ] };
};
await maybePrompt();
click(primary());
for (let i = 0; i < 300 && !parked; i++) await sleep(10); // the steps before the promote park the run
check('the read shows a percentage while it runs', readPct.length > 0, JSON.stringify(readPct));
check('never backward', readPct.every((v, i) => i === 0 || v >= readPct[i - 1]), JSON.stringify(readPct));
check('no 100% before the promote closes', !readPct.includes(100), JSON.stringify(readPct));
check('the finishing step keeps a percentage under 100', readPct.at(-1) < 100 && readPct.at(-1) > 90, JSON.stringify(readPct));
releasePromote();
await sleep(120);
emitRun({ active: false, fraction: 1, items: [] }); // the run ends: the lock lifts
await sleep();

console.log('Q. opened from Settings: closable before a read, locked while it runs, closable after');
const cs2 = await import(pathToFileURL(join(dir, 'cs2setup.js')).href);
const closeBtn = () => byLabel('Close');
await resetScreen();
check('Q: closed with complete data (the launch state)', !open());
const settingsBtn = document.createElement('button');
document.body.appendChild(settingsBtn);
settingsBtn.focus();
cs2.openCS2Setup(settingsBtn);
await sleep();
check('Q: opens from Settings', open(), JSON.stringify(actionLabels()));
check('Q: the Close button is offered and enabled', !!closeBtn() && !closeBtn().disabled, JSON.stringify(actionLabels()) + ' ' + panel()?.outerHTML.slice(0,300));
key(panel(), 'Escape');
await sleep();
check('Q: Escape closes it before a read', !open());
check('Q: focus returns to the Settings button', document.activeElement === settingsBtn, String(document.activeElement?.tagName));
cs2.openCS2Setup(settingsBtn);
await sleep();
let finishRead;
globalThis.__stub.extractAll = async () => {
  emitRun({ active: true, fraction: 0.3, items: [{ id: 'icons', kind: 'icons', state: 'running', step: 'icons', fraction: 0.3, done: 1, total: 3 }] });
  await new Promise((r) => (finishRead = r));
  emitRun({ active: false, fraction: 1, items: [{ id: 'icons', kind: 'icons', state: 'done', fraction: 1, done: 3, total: 3 }] });
  return { cs2Dir: '', steps: [
    { name: 'map packs', count: 1, items: [], errors: [] },
    { name: 'render geometry', count: 1, items: [], errors: [] },
    { name: 'icons', count: 3, items: [], errors: [] },
    { name: 'sounds', count: 1, items: [], errors: [] },
    { name: 'weapons', count: 1, items: [], errors: [] },
  ] };
};
click(primary());
await sleep();
check('Q: locked during a read: Escape does not close', (key(panel(), 'Escape'), open()));
check('Q: locked during a read: backdrop click does not close', (click(backdrop()), open()));
check('Q: locked during a read: Close is disabled', closeBtn().disabled === true);
check('Q: the list shows the running row', $('.arl-row').length > 0);
finishRead();
await sleep(60);
checkFinished('Q');
key(panel(), 'Escape');
await sleep();
check('Q: Escape closes the finished view after the read', !open());
cs2.openCS2Setup(settingsBtn);
await sleep();
globalThis.__stub.extractAll = async () => {
  emitRun({ active: true, fraction: 0.1, items: [{ id: 'sounds', kind: 'sounds', state: 'running', step: 'sounds', fraction: 0.1, done: 0, total: 4 }] });
  await sleep(5);
  emitRun({ active: false, fraction: 0.1, items: [{ id: 'sounds', kind: 'sounds', state: 'failed', fraction: 0.1, done: 0, total: 4, error: 'VPK unreadable' }] });
  throw new Error('VPK unreadable');
};
click(primary());
await sleep(60);
check('Q: unlocked after a failed read: Close enabled', closeBtn() && !closeBtn().disabled);
check('Q: the failure stays on screen', (panel()?.textContent || '').includes('VPK unreadable'));
key(panel(), 'Escape');
await sleep();
check('Q: closed after the failed read', !open());

console.log('R. data missing: never dismissable, no Close button');
globalThis.__stub = withStatus({ icons: false });
await maybePrompt();
check('R: opens with data missing', open());
check('R: no Close button', !closeBtn());
key(panel(), 'Escape');
click(backdrop());
await sleep();
check('R: still open after Escape and backdrop', open());

console.log('S. a read running when the dialog is shown is locked');
await resetScreen();
globalThis.__stub = withStatus({ icons: true, sounds: true, weapons: true, packs: true, shapes: true });
globalThis.__stub.stalePacks = false;
await maybePrompt();
console.log('DBGSTART');
console.log('DBGS1', open(), finishedShown(), actionLabels().join('|'));
check('S: closed with complete data', !open());
emitRun({ active: true, fraction: 0.2, items: [{ id: 'map:de_mirage', kind: 'map', name: 'de_mirage', state: 'running', step: 'pack', fraction: 0.2, done: 0, total: 0 }] });
await sleep();
check('S: a run started elsewhere opens the dialog', open());
console.log('DBGS2', open(), finishedShown(), actionLabels().join('|'));
check('S: and hides the primary action while it runs', primary() === undefined);
emitRun({ active: true, waiting: 'imports', fraction: 0, items: [{ id: 'icons', kind: 'icons', state: 'queued', fraction: 0, done: 0, total: 0 }] });
await sleep();
check('W: the list says it waits for running imports', ($('.arl')[0]?.textContent || '').includes('Waiting for running imports to finish'));
emitRun({ active: true, waiting: '', fraction: 0.2, items: [{ id: 'map:de_mirage', kind: 'map', name: 'de_mirage', state: 'running', step: 'pack', fraction: 0.2, done: 0, total: 0 }] });
await sleep();
check('W: a running row names its step, not In progress', ($('.arl-state')[0]?.textContent || '') === 'Reading map data' && !($('.arl')[0]?.textContent || '').includes('In progress'));
check('W: no stray dash on the row progress', !($('.arl')[0]?.textContent || '').includes('—') && !($('.arl')[0]?.textContent || '').includes(' - '));
key(panel(), 'Escape');
await sleep();
check('S: Escape does not close during that run', open());
emitRun({ active: false, fraction: 1, items: [{ id: 'map:de_mirage', kind: 'map', name: 'de_mirage', state: 'done', fraction: 1, done: 0, total: 0 }] });
await sleep();

console.log('T. a user-started read asks nothing, even when the backend says memory is short');
const buttonNamed = (t) => [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === t);
const questionShown = () => (document.body.textContent || '').includes('Spectra may run out of memory. Close other programs first.');
const extractCalls = () => globalThis.__extractCalls || 0;
// A read that reports every family clean (Go's ExtractAllOutcome steps).
const READ_STEPS_OK = [
  { name: 'map packs', count: 1, items: ['de_mirage'], errors: [] },
  { name: 'render geometry', count: 1, items: [], errors: [] },
  { name: 'icons', count: 120, items: [], errors: [] },
  { name: 'sounds', count: 45, items: [], errors: [] },
  { name: 'weapons', count: 62, items: [], errors: [] },
];
const readStub = (lowMemory) => {
  globalThis.__extractCalls = 0;
  globalThis.__stub = withStatus({ stalePacks: true });
  globalThis.__stub.lowMemory = lowMemory;
  globalThis.__stub.extractAll = async () => {
    globalThis.__extractCalls += 1;
    globalThis.__stub.status = { ...globalThis.__stub.status, stalePacks: false };
    return { cs2Dir: '', steps: READ_STEPS_OK };
  };
};
await resetScreen();
readStub(() => true);
await maybePrompt();
check('T: opens for the stale pack', open());
click(primary());
await sleep(120);
check('T: no question for a read, even with short memory', !questionShown(), String(questionShown()));
check('T: the read starts at once', extractCalls() === 1, String(extractCalls()));
checkFinished('T');
click(doneBtnOf());
await sleep();
check('T: Done closes once the read reads fresh', !open());

console.log('U. the crash notice shows inside the open dialog, above the list, and closes');
const { crashNotice } = await import(pathToFileURL(join(process.cwd(), dir, 'crashnotice-store.js')).href);
readStub(() => false);
await maybePrompt();
check('U: no notice without a crash', open() && !document.querySelector('.crash-notice'));
crashNotice.jobs = ['de_dust2'];
crashNotice.show = true;
await sleep();
const crashBox = document.querySelector('.pk-head .crash-notice');
check('U: the notice is the first thing in the dialog head, above the tabs', !!crashBox && crashBox.parentElement.firstElementChild === crashBox);
check('U: it names the map', (crashBox?.textContent || '').includes('Maps being read: de_dust2.'));
crashBox?.querySelector('button').click();
await sleep();
check('U: closing removes it and the dialog stays', !document.querySelector('.crash-notice') && open() && globalThis.__crashDismissed === 1);

console.log('R. the high-res radars: the extracted maps, one render at a time, a queue, a lock, a failure');
const rowFor = (name) => $('.mrl-row').find((r) => r.querySelector('.mrl-name')?.textContent === name);
const rowState = (name) => rowFor(name)?.querySelector('.mrl-state')?.textContent.trim();
const rowBtn = (name) => rowFor(name)?.querySelector('.mrl-action button');
const rowErr = (name) => rowFor(name)?.querySelector('p.error')?.textContent.trim();
const titleText = () => panel()?.querySelector('.pk-title')?.textContent.trim();
const resOptions = () => [...document.querySelectorAll('.tdc select option')].map((o) => o.value).join(',');
const detailSel = () => document.querySelector('.tdc select');
const changeTo = (v) => {
  detailSel().value = v;
  detailSel().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
};
// Resolves the oldest render call the test is waiting on, then lets the queue move on.
const finishRender = async (error = '') => {
  const p = globalThis.__pending.shift();
  p.resolve({ error, run: null });
  await sleep(60);
};
await resetScreen();
globalThis.__pending = [];
globalThis.__stub = withStatus({ stalePacks: true });
globalThis.__stub.extracted = [
  { name: 'de_dust2', render: '' },
  { name: 'de_mirage', render: 'fhd' },
  { name: 'de_nuke', render: '' },
  // a radar at 1.20 game units per px: fhd (1.40) is no finer than it, uhd4k (0.70) is
  { name: 'de_train', render: '', sourceUpp: 1.2 },
];
globalThis.__stub.tileDetail = 'fhd';
globalThis.__stub.setTileDetailCalls = [];
globalThis.__stub.renderCalls = [];
globalThis.__stub.lowMemory = () => false;
globalThis.__stub.render = (name) => new Promise((resolve) => globalThis.__pending.push({ name, resolve }));
await maybePrompt();
await sleep(60);
// The renders sit on the second tab (High-res radars); this section opens it first.
const rendersTab = () => $('.subtabs .tab').find((b) => b.textContent.trim() === 'High-res radars');
check('R: the tab strip names the two tabs', $('.subtabs .tab').map((b) => b.textContent.trim()).join('|') === 'CS2 data|High-res radars', $('.subtabs .tab').map((b) => b.textContent.trim()).join('|'));
click(rendersTab());
await sleep(40);
check('R: the dialog opens and lists the four extracted maps', open() && $('.mrl-row').length === 4, String($('.mrl-row').length));
check(
  'R: the heading and the one hint are there',
  (panel()?.textContent || '').includes("Drawn from the game's 3D data."),
);
check(
  'R: each map shows its render state',
  rowState('de_dust2') === 'Game radar' && rowState('de_mirage') === 'High-res, FHD' && rowState('de_nuke') === 'Game radar',
  [rowState('de_dust2'), rowState('de_mirage'), rowState('de_nuke')].join(' | '),
);
check(
  'R: the buttons read Render, or Render again for a rendered map',
  rowBtn('de_dust2').textContent.trim() === 'Render' && rowBtn('de_mirage').textContent.trim() === 'Render again',
);
check('R: the resolution choice runs SD to 4K', resOptions() === 'sd,hd,fhd,qhd,uhd4k', resOptions());
check('R: the list is the one scroll area (no list of its own scrolls)', getComputedStyle(document.querySelector('.mrl')).overflow !== 'auto');
// A size that is no finer than a map's game radar has no usable Render button there, with the reason
// (the choice is FHD here; de_train's radar is 1.20). A finer size is offered again.
check(
  'R: a size no finer than the game radar is refused on its row, with the reason',
  rowState('de_train') === "The game's radar is already this fine; a render would add no detail." &&
    rowBtn('de_train').disabled === true &&
    rowBtn('de_dust2').disabled === false,
  rowState('de_train'),
);
changeTo('uhd4k');
await sleep(60);
check('R: a finer size is offered on that map again', rowState('de_train') === 'Game radar' && rowBtn('de_train').disabled === false, rowState('de_train'));
changeTo('fhd');
await sleep(60);

click(rowBtn('de_dust2'));
await sleep(60);
check('R: a render starts and the dialog locks under its heading', titleText() === 'Rendering high-res radars');
check('R: the running map shows In progress with its button disabled', rowState('de_dust2') === 'In progress' && rowBtn('de_dust2').disabled);
check('R: the other maps stay usable so more can be queued', !rowBtn('de_nuke').disabled && !rowBtn('de_mirage').disabled);
check('R: no read button and no folder button while it runs', !byLabel('Read CS2 data') && !byLabel('Choose folder…'));
check('R: the resolution choice is locked too', detailSel().disabled === true);

click(rowBtn('de_nuke'));
await sleep(40);
check('R: a queued map waits, and its button is Cancel', rowState('de_nuke') === 'Waiting' && rowBtn('de_nuke').textContent.trim() === 'Cancel');
click(rowBtn('de_nuke'));
await sleep(40);
check('R: a waiting map can be taken out again', rowState('de_nuke') === 'Game radar' && globalThis.__pending.length === 1);
click(rowBtn('de_mirage'));
await sleep(40);
check('R: Render again queues a rendered map too', rowState('de_mirage') === 'Waiting');

await finishRender('');
check('R: the finished map shows its render', rowState('de_dust2') === 'High-res, FHD' && rowBtn('de_dust2').textContent.trim() === 'Render again');
check('R: the next map starts at once and the lock stays', titleText() === 'Rendering high-res radars' && rowState('de_mirage') === 'In progress');
await finishRender('');
await sleep(60);
check('R: the queue ends and the dialog unlocks', titleText() !== 'Rendering high-res radars' && !rowBtn('de_nuke').disabled);
check(
  'R: one render call per map, in the order queued',
  JSON.stringify(globalThis.__stub.renderCalls) === '[["de_dust2"],["de_mirage"]]',
  JSON.stringify(globalThis.__stub.renderCalls),
);
check('R: the cached tiles are dropped after each map', (globalThis.__tilesInvalidated || 0) >= 2, String(globalThis.__tilesInvalidated));

console.log('R2. the low-memory question comes once, before the queue; a failed map names its reason and the queue goes on');
globalThis.__stub.lowMemory = () => true;
click(rowBtn('de_nuke'));
await sleep(60);
check('R2: the question comes first and nothing renders yet', questionShown() && globalThis.__stub.renderCalls.length === 2);
buttonNamed('Cancel').click();
await sleep(60);
check('R2: Cancel starts nothing', globalThis.__stub.renderCalls.length === 2 && rowState('de_nuke') === 'Game radar');
click(rowBtn('de_nuke'));
await sleep(60);
buttonNamed('Continue anyway').click();
await sleep(60);
check('R2: Continue starts the render', globalThis.__stub.renderCalls.length === 3);
click(rowBtn('de_dust2'));
await sleep(60);
check('R2: a map queued during a render asks nothing again', !questionShown() && rowState('de_dust2') === 'Waiting');
await finishRender('The render could not be written.');
check(
  'R2: the failed map says why under its row',
  rowState('de_nuke') === 'Failed' && (rowErr('de_nuke') || '').includes('The render could not be written.'),
  String(rowErr('de_nuke')),
);
check('R2: the queue goes on with the next map', rowState('de_dust2') === 'In progress');
await finishRender('');
await sleep(60);
check('R2: the queue ends with two maps done and one failed', !globalThis.__pending.length && globalThis.__stub.renderCalls.length === 4);
globalThis.__stub.lowMemory = () => false;

console.log('R3. a read locks the list, and the list is back when it ends');
emitRun({ active: true, fraction: 0.1, items: [{ id: 'icons', kind: 'icons', name: 'Icons', state: 'running', step: 'icons', fraction: 0.1, done: 0, total: 0 }] });
await sleep(40);
check('R3: the list is hidden while a read runs', $('.mrl').length === 0);
emitRun({ active: false, fraction: 1, items: [] });
await sleep(40);
check('R3: the list is back when the read ends', $('.mrl-row').length === 4);

console.log('R4. the resolution choice: saved once, a refused save rolls back and says so');
globalThis.__stub.setTileDetailCalls = []; // the R checks above chose sizes of their own
changeTo('qhd');
await sleep(40);
check('R4: a change is saved once', JSON.stringify(globalThis.__stub.setTileDetailCalls) === '["qhd"]', JSON.stringify(globalThis.__stub.setTileDetailCalls));
globalThis.__stub.failSetTileDetail = true;
changeTo('uhd4k');
await sleep(40);
check('R4: a refused save rolls the choice back', detailSel()?.value === 'qhd', detailSel()?.value);
check('R4: and says why', (panel()?.querySelector('.tdc-error')?.textContent || '').includes('could not be saved'));
globalThis.__stub.failSetTileDetail = false;

console.log('R5. the low-memory question: a read starts at once, a render asks first');
globalThis.__stub.lowMemory = () => true;
globalThis.__stub.renderCalls = [];
click(rowBtn('de_dust2'));
await sleep(60);
check('R5: a render asks the low-memory question first', questionShown() && globalThis.__stub.renderCalls.length === 0);
buttonNamed('Cancel').click();
await sleep(60);
check('R5: Cancel starts no render', globalThis.__stub.renderCalls.length === 0 && rowState('de_dust2') === 'High-res, FHD');
let readCount = 0;
const baseExtract = globalThis.__stub.extractAll;
globalThis.__stub.extractAll = async (d) => {
  readCount += 1;
  return baseExtract(d);
};
// The read sits on the first tab: go back to it.
click($('.subtabs .tab').find((b) => b.textContent.trim() === 'CS2 data'));
await sleep(40);
click(primary());
await sleep(60);
check('R5: a read starts at once with no question, even with little memory', readCount === 1 && !questionShown(), `reads=${readCount}`);
globalThis.__stub.lowMemory = () => false;

console.log('S. Import data on the first-start popup: beside the read (and Choose folder… when not found)');
const importBtn = () => byLabel('Import data');
const importCalls = () => globalThis.__stub.importCalls || [];
globalThis.__stub = { ...allPresent(), status: { found: false, path: '', maps: [] }, icons: { extracted: false }, sounds: { extracted: false } };
await maybePrompt();
check('S1: not found → Choose folder… and Import data, nothing else', actionLabels().join('|') === 'Choose folder…|Import data', actionLabels().join('|'));
globalThis.__stub = withStatus({ icons: false });
await maybePrompt();
check('S2: found with a kind missing → Choose folder…, Import data, Read CS2 data', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));
globalThis.__stub.chooseArchive = '';
click(importBtn());
await sleep(40);
check('S3: cancel of the picker imports nothing and changes nothing', importCalls().length === 0 && open() && !errorLine(), String(importCalls().length));
check('S3: the actions are back', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));

globalThis.__stub.chooseArchive = '/in/spectra-cs2-data.zip';
globalThis.__stub.importOutcome = () => ({ error: 'The CS2 data could not be imported: the archive is damaged.', maps: [], run: null });
click(importBtn());
await sleep(40);
check('S4: a failed import shows its message', (errorLine() || '').includes('could not be imported'), String(errorLine()));
check('S4: every action is available again', actionLabels().includes('Import data') && actionLabels().includes('Read CS2 data'), actionLabels().join('|'));
check('S4: the import was asked for the chosen file', importCalls().at(-1) === '/in/spectra-cs2-data.zip', String(importCalls().at(-1)));
const dismiss = panel()?.querySelector('button[aria-label="Dismiss error"]');
check('S4: the error can be dismissed', !!dismiss, '');
dismiss?.click();
await sleep(20);
check('S4: dismissing clears the line', !errorLine(), String(errorLine()));

globalThis.__stub.importOutcome = (src) => {
  globalThis.__stub.status = { ...allPresent().status };
  return { error: '', maps: ['de_mirage', 'de_nuke'], run: null, path: src };
};
click(importBtn());
await sleep(60);
checkFinished('S5');
click(doneBtnOf());
await sleep();
check('S5: Done closes the popup after an import', !open() && globalThis.__active() === false);

globalThis.__stub = withStatus({ icons: false });
await maybePrompt();
let releaseImport;
globalThis.__stub.chooseArchive = '/in/spectra-cs2-data.zip';
globalThis.__stub.importHold = () => new Promise((r) => (releaseImport = r));
click(importBtn());
await sleep(40);
check('S6: the popup is locked while the import runs', actionLabels().length === 0 && !byLabel('Read CS2 data'), actionLabels().join('|'));
check('S6: the title says the import runs', panel()?.querySelector('.pk-title')?.textContent === 'Importing CS2 data', String(panel()?.querySelector('.pk-title')?.textContent));
releaseImport();
await sleep(40);
check('S6: unlocked when the import ends', actionLabels().includes('Import data'), actionLabels().join('|'));
globalThis.__stub.importHold = null;

const cs2Mod = await import(pathToFileURL(join(dir, 'cs2setup.js')).href);
globalThis.__stub = withStatus({ icons: false });
cs2Mod.openCS2Setup(null);
await sleep(60);
check('S7: opened from Settings: no second Import data button', open() && !importBtn(), actionLabels().join('|'));
check('S7: Settings-opened popup keeps its own actions', actionLabels().includes('Read CS2 data'), actionLabels().join('|'));

console.log('V. tabs: CS2 data and High-res radars; the tab of the running work; errors on their tab; no tabs on the first start');
{
  await resetScreen();
  const tabBtn = (label) => $('.subtabs .tab').find((b) => b.textContent.trim() === label);
  const cs2Tab = () => tabBtn('CS2 data');
  const rendersTabBtn = () => tabBtn('High-res radars');
  const tabPanel = () => $('.pk-body')[0];
  const extractedFixture = () => {
    const st = withStatus({ icons: false });
    st.extracted = [
      { name: 'de_dust2', render: '' },
      { name: 'de_mirage', render: 'fhd' },
    ];
    st.tileDetail = 'fhd';
    st.setTileDetailCalls = [];
    st.renderCalls = [];
    st.render = (name) => new Promise((resolve) => globalThis.__pending.push({ name, resolve }));
    return st;
  };
  globalThis.__pending = [];
  globalThis.__stub = extractedFixture();
  await maybePrompt();
  check('V1: with maps the screen has two tabs, CS2 data first', $('.subtabs .tab').length === 2 && cs2Tab()?.getAttribute('aria-selected') === 'true', $('.subtabs .tab').map((b) => b.textContent).join('|'));
  check('V1: the tab panel is the one scroll area, named by its tab', tabPanel()?.getAttribute('role') === 'tabpanel' && tabPanel()?.getAttribute('tabindex') === '0' && tabPanel()?.getAttribute('aria-label') === 'CS2 data');
  check('V1: no Svelte a11y warning here, the list is not focusable on its own', !$('.arl-rows[tabindex]').length);
  check('V1: the CS2 tab has Choose folder, Import data and Read CS2 data', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));

  click(rendersTabBtn());
  await sleep(40);
  check('V2: the High-res tab shows its list and no read or folder button', rowFor('de_dust2') !== undefined && actionLabels().length === 0, actionLabels().join('|'));
  check('V2: the panel is named by the High-res tab', tabPanel()?.getAttribute('aria-label') === 'High-res radars');
  check('V2: the tab panel keeps the same size and panel class on both tabs', panel()?.classList.contains('pk-with-list'));

  click(cs2Tab());
  await sleep(40);
  let release;
  const baseExtract = allPresent().extractAll;
  globalThis.__stub.extractAll = () =>
    new Promise((resolve) => (release = () => {
      globalThis.__stub.status = { ...allPresent().status };
      resolve({ cs2Dir: '', steps: READ_STEPS_OK });
    }));
  click(primary());
  await sleep(40);
  check('V3: while a read runs the High-res tab is disabled', rendersTabBtn().disabled === true && cs2Tab().disabled === false);
  check('V3: and the read is on the CS2 data tab', cs2Tab().getAttribute('aria-selected') === 'true');
  release();
  await sleep(80);
  check('V3: after the read the finished view has no tabs and two actions', $('.subtabs').length === 0 && actionLabels().join('|') === 'Back|Done', actionLabels().join('|'));
  click(byLabel('Back'));
  await sleep(40);
  check('V3: Back shows both tabs again', $('.subtabs .tab').length === 2 && !rendersTabBtn().disabled);
  check('V3: and on Back the first start can close: Done is the closing action', !!byLabel('Done') && primary()?.textContent.trim() === 'Done');

  globalThis.__stub.extractAll = baseExtract;
  click(rendersTabBtn());
  await sleep(40);
  click(rowBtn('de_dust2'));
  await sleep(40);
  check('V4: a render starts on the High-res tab, which stays selected', rendersTabBtn().getAttribute('aria-selected') === 'true' && cs2Tab().disabled === true, String(cs2Tab()?.disabled));
  check('V4: the CS2 data tab is disabled while renders run', cs2Tab().disabled === true);
  globalThis.__pending.shift().resolve({ error: 'The render failed: out of memory.', run: null });
  await sleep(80);
  check('V4: a render error shows on the High-res tab, not on the CS2 data tab', (tabPanel()?.textContent || '').includes('out of memory') && tabPanel()?.getAttribute('aria-label') === 'High-res radars', String(tabPanel()?.getAttribute('aria-label')));
  click(cs2Tab());
  await sleep(40);
  check('V4: the CS2 data tab has no render error', !(tabPanel()?.textContent || '').includes('out of memory'));

  console.log('V5. the first start without any map: no tabs, the body still scrolls from the keyboard');
  await resetScreen();
  globalThis.__stub = withStatus({ icons: false });
  globalThis.__stub.extracted = [];
  await maybePrompt();
  check('V5: no tab strip without a read map', !$('.subtabs').length);
  check('V5: the body is the one focusable tab panel, named CS2 data, with no tab strip', tabPanel()?.getAttribute('tabindex') === '0' && tabPanel()?.getAttribute('role') === 'tabpanel' && tabPanel()?.getAttribute('aria-label') === 'CS2 data');
  check('V5: the actions are the first-start ones', actionLabels().join('|') === 'Choose folder…|Import data|Read CS2 data', actionLabels().join('|'));
}

console.log('X. a card export or import never opens or changes the CS2 data screen; a read or render still opens it');
{
  await resetScreen();
  emitRun({ kind: 'export', active: true, fraction: 0.5, items: [] });
  await sleep(20);
  check('X1: an export started elsewhere does not open the closed screen', !open());
  emitRun({ kind: 'export', active: false, fraction: 1, items: [] });
  await sleep(20);
  check('X2: an export ending while the screen is closed leaves it closed', !open());
  emitRun({ kind: 'import', active: true, fraction: 0.5, items: [] });
  await sleep(20);
  check('X3: an import from the Settings card does not open the closed screen', !open());
  emitRun({ kind: 'import', active: false, fraction: 1, items: [] });
  await sleep(20);
  check('X4: the card import ending leaves the screen closed and shows no finished view', !open());

  cs2.openCS2Setup(settingsBtn);
  await sleep();
  check('X5: the screen opens from Settings', open());
  emitRun({ kind: 'export', active: true, fraction: 0.5, items: [] });
  await sleep(20);
  check('X6: while an export runs, the screen is locked (Close disabled)', open() && closeBtn()?.disabled === true);
  check('X7: while an export runs, no read or render action is offered', !actionLabels().includes('Read CS2 data') || primary()?.disabled === true, actionLabels().join('|'));
  emitRun({ kind: 'export', active: false, fraction: 1, items: [] });
  await sleep(20);
  check('X8: an export ending with the screen open shows no finished view', !finishedShown());
  check('X9: the screen stays open after an export ends', open());

  key(panel(), 'Escape');
  await sleep();
  emitRun({ kind: 'read', active: true, fraction: 0.2, items: [] });
  await sleep(20);
  check('X10: a read started elsewhere still opens the closed screen', open());
  emitRun({ kind: 'read', active: false, fraction: 1, items: [] });
  await sleep(40);
  await resetScreen();
}

console.log('Y. the read settles from its own answer: the finished view needs no event and no second status check');
{
  await resetScreen();
  // The status a probe would read is still incomplete (no icons); the call's own answer carries the
  // complete status from the same moment and no event is sent. Only the answer can show the finished view.
  globalThis.__stub = withStatus({ icons: false });
  globalThis.__stub.extractAll = async () => ({ cs2Dir: '', steps: READ_STEPS_OK, status: allPresent().status });
  await maybePrompt();
  check('Y: the screen opens with the icons missing', open() && !doneBtnOf());
  click(primary());
  await sleep(60);
  checkFinished('Y1');
  check('Y1: the read has settled (no run is locked)', !(closeBtn()?.disabled));
  await resetScreen();
}

// Uncaught errors and rejections anywhere in the run fail it.
if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
