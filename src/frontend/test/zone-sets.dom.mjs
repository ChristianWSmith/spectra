import './compile-worker-node.mjs';
// jsdom driver for the Zone sets editor (views/ZoneSetEditor.svelte) — the real view and the
// shared service stubs (no Wails backend):
//   A. mount shape: the list panel and the right editor card (the Metric builder's structure);
//   B. the list spans every map: one row per set, with its map name;
//   C. the Origin filter hides a whole origin's rows (and shows them again);
//   D. the in-use chip comes from the server (the map's extracted set, no selection);
//   E. an extracted set is edited in place: Save shows edited and Restore default;
//   F. a plugin set is read-only (no Save) but offers Copy — the copy is how a locked set is edited;
//   G. first run: an empty list fills when a CS2 extraction finishes (the sets write, no library change);
//   H. New opens an unsaved set in the panel with the map picker in the header;
//   I. switching sets with unsaved edits asks first (the owner-ruled reversal of the old
//      "switches at once" pin): the confirm, Cancel/Escape keeping the edit, the confirm
//      dropping it, New exempt (it switches immediately, edits or not), a pristine New
//      set switching without asking, a half-drawn outline asking, a bare Add-zone click
//      not asking, and the open set's own row never asking;
//   J. right-click closes a drawn outline (no context menu, no double-click), the hint floats over the radar, Escape cancels it;
//   K. a game-hull zone's Bottom and Top are prefilled; the first typed end converts it to an
//      outline; the height section has no clear button and Bottom/Top sit side by side;
//   L. Restore default is offered for every loaded set and dimmed when it cannot act;
//   M. the editor card's expand toggle takes the panel to the window, Escape collapses it;
//      expanded the radar COVERS the stage box (fill, cover scale, centred offsets, picking
//      through the cover affine, the pan bound reaching the cropped edges) and collapsing
//      returns the contain fit.
//   N. the layer band filters the zones list AND the drawn radar (one derived list for both),
//      an empty layer gets its own copy, the selection clears when its zone leaves the band,
//      and the Floor… picker is gone;
//   O. the separator below the zones list sits above the Label input (never between the label
//      and the heights).
//
// Run (from frontend/):  node test/zone-sets.dom.mjs
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { installEsmDirHook } from './esm-dir-hook.mjs';
import { reachesSvelte } from './bundle-reach.mjs';
import { aliasHelpers } from './helpers-alias.mjs';

installEsmDirHook();

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
// svelte resolves to its CLIENT build (the browser condition), the same
// instance the runtime compiler loads (component-frame.dom.mjs shape).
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
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment',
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

const escaped = [];
// An escaped error is printed at once: the handler would otherwise end the run
// silently with exit 0 (the silent-exit-0 failure mode the sweep gates on).
process.on('uncaughtException', (e) => { escaped.push('uncaught: ' + (e && e.message)); console.log('  FAIL UNCAUGHT ' + String(e && (e.stack || e.message || e))); });
process.on('unhandledRejection', (e) => { escaped.push('rejection: ' + (e && e.message)); console.log('  FAIL UNCAUGHT rejection ' + String(e && (e.stack || e.message || e))); });

// --- bundling -----------------------------------------------------------------
// Every .svelte the view reaches is compiled into the cache dir; every .js
// stays where it is (imported by absolute URL), so the plain modules
// (services, the save gate, the registries) are the real ones.
const cacheDir = join('.dom-cache', 'zone-sets');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map(); // absolute .svelte path -> bundle path
let seq = 0;
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte.js')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    if (target.endsWith('.svelte')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    // A .js module that imports a .svelte file (the builtin panel registry) is
    // bundled too; every other .js stays where it is.
    // A .js that reaches a .svelte through its own imports (resolve.js → builtins/panels.js)
    // is rewritten like its importer; every other .js stays where it is.
    if (target.endsWith('.js') && reachesSvelte(target)) {
      return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    }
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  if (absPath.endsWith('.svelte')) writeFileSync(out, compile(src, { filename: absPath, generate: 'client' }).js.code);
  else if (/\.svelte\.js$/.test(absPath)) writeFileSync(out, compileModule(src, { filename: absPath, generate: 'client' }).js.code);
  else writeFileSync(out, src);
  return out;
}
const viewBundle = bundle(resolve('src/lib/views/ZoneSetEditor.svelte'));


const { mount, unmount, flushSync } = await import('svelte');
const bindings = await import('./stubs/bindings.mjs');
const S = await import(pathToFileURL(resolve('src/lib/strings/index.js')).href);
const View = (await import(pathToFileURL(viewBundle).href)).default;
// The view's own viewstate instance (the bundle rewrote the view's import
// to the compiled copy): pan/zoom pins seed and reset the registry the
// component actually reads.
const viewstate = await import(
  pathToFileURL(compiled.get(resolve('src/lib/viewstate.svelte.js')) || resolve('src/lib/viewstate.svelte.js')).href
);

// --- the scripted backend -----------------------------------------------------
const square = (x0, y0, n = 100) => [[x0, y0], [x0 + n, y0], [x0 + n, y0 + n], [x0, y0 + n]];
const zoneOf = (name, x0) => ({ name, label: name, polygon: square(x0, 0), zMin: null, zMax: null });
// The fixture sets (the list rows), keyed by id. An extracted set is edited when `edited` is true.
let SETS = [];
let ZONES = {};
const saveCalls = [];
const copyCalls = [];
const setActiveCalls = [];
bindings.handlers.ListMaps = () => [{ map: 'de_mirage' }, { map: 'de_dust2' }];
let listReads = 0;
bindings.handlers.ListZoneSets = () => {
  listReads++;
  return SETS.map((s) => ({ ...s, zones: undefined }));
};
bindings.handlers.GetZoneSet = (id) => {
  const s = SETS.find((x) => x.id === id);
  return { ...s, zones: (ZONES[id] || []).map((z) => ({ ...z, polygon: z.polygon.map((p) => [...p]) })) };
};
bindings.handlers.SaveZoneSet = (set) => {
  saveCalls.push(set);
  let s = SETS.find((x) => x.id === set.id);
  if (!s) {
    // SaveUserZoneSet's INSERT (zoneset_store.go): a new set (id 0) is stored under the
    // next id with its own name and map as the user's set. Without this row every
    // new-set save threw here (`undefined.edited`), so the editor's new-set save path
    // could not be exercised at all.
    s = {
      id: Math.max(...SETS.map((x) => x.id), 0) + 1,
      name: set.name,
      map: set.map,
      origin: 'user',
      pluginId: '',
      edited: false,
      active: false,
    };
    SETS.push(s);
  }
  // The stored name and map follow the save (the UPDATE writes `name = ?, map = ?`, and
  // GetZoneSet reads them back).
  s.name = set.name;
  s.map = set.map;
  s.edited = s.origin === 'extracted';
  ZONES[s.id] = set.zones;
  return { ...s, zones: set.zones };
};
bindings.handlers.SetActiveZoneSet = (map, id) => {
  setActiveCalls.push({ map, id });
  return null;
};
bindings.handlers.GetActiveZoneSet = () => null;
// CopyZoneSet stores a NEW user set from the source one (zoneset_store.go):
// same zones, origin user, the name the editor asked for.
bindings.handlers.CopyZoneSet = (id, name) => {
  copyCalls.push({ id, name });
  const src = SETS.find((x) => x.id === id);
  const created = {
    ...src,
    id: Math.max(...SETS.map((s) => s.id), 0) + 1,
    name,
    origin: 'user',
    pluginId: '',
    edited: false,
    active: false,
  };
  SETS.push(created);
  ZONES[created.id] = (ZONES[id] || []).map((z) => ({ ...z, polygon: z.polygon.map((p) => [...p]) }));
  return { ...created, zones: ZONES[created.id] };
};

// Every write that reaches Go is announced as spectra:zone-sets-changed once its transaction
// commits (zoneservice.go) — the harness's write stubs announce the same way, asynchronously,
// the way the bridge delivers the event to the webview (the call returns first, the event
// lands after). The editor's list refreshes through that event alone; a stub that stayed
// silent would let a removed direct refresh pass as working.
const { fire } = await import('./stubs/wails-runtime.mjs');
const announceWrite = (handler) => (...args) => {
  const out = handler ? handler(...args) : null;
  setTimeout(() => fire('spectra:zone-sets-changed', {}), 0);
  return out;
};
for (const method of [
  'SaveZoneSet',
  'SetActiveZoneSet',
  'ClearActiveZoneSet',
  'RestoreZoneSet',
  'DeleteZoneSet',
  'CopyZoneSet',
]) {
  bindings.handlers[method] = announceWrite(bindings.handlers[method]);
}

function fixtures() {
  SETS = [
    { id: 1, name: 'Mirage Ext', map: 'de_mirage', origin: 'extracted', pluginId: '', edited: false, active: false },
    { id: 2, name: 'Mine', map: 'de_mirage', origin: 'user', pluginId: '', edited: false, active: false },
    { id: 3, name: 'Dust Ext', map: 'de_dust2', origin: 'extracted', pluginId: '', edited: false, active: true },
    { id: 4, name: 'Plugged', map: 'de_dust2', origin: 'plugin', pluginId: 'demo.plugin', edited: false, active: false },
  ];
  ZONES = {
    1: [zoneOf('A', 0)],
    3: [zoneOf('Left', 0), zoneOf('Right', 200)],
    4: [zoneOf('Shared', 0)],
    // A game-hull zone: its planes span z 100 to 200 (the hull's height), as a zone from the game has.
    2: [{ name: 'Hull', label: 'Hull', polygon: square(0, 0), zMin: null, zMax: null,
      planes: [[1, 0, 0, 100], [-1, 0, 0, 0], [0, 1, 0, 100], [0, -1, 0, 0], [0, 0, 1, 200], [0, 0, -1, -100]],
      // The zone read carries the hull's height span (models.HullZRange over the planes).
      hullZMin: 100,
      hullZMax: 200,
      centroid: [50, 50, 150] }],
  };
  saveCalls.length = 0;
  setActiveCalls.length = 0;
}
fixtures();

// --- helpers -------------------------------------------------------------------
const sleep = (ms = 30) => new Promise((r) => setTimeout(r, ms));
const settle = async (rounds = 6) => {
  for (let i = 0; i < rounds; i++) {
    await sleep(30);
    flushSync();
  }
};
// The radars' burst coalescing (lib/rafcoalesce.js): a frame's first mark
// paints synchronously, and marks landing before that frame's requestAnimationFrame
// fires collapse into ONE coalesced draw. A pin that reads the canvas after
// MULTIPLE gestures therefore waits a frame first (jsdom's rAF runs on its
// ~16 ms clock; 40 ms is safely past it), so the coalesced draw has landed —
// this is a frame boundary, not a settle of the async reads.
const rafFrame = async () => {
  await sleep(40);
  flushSync();
};
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
const setText = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  flushSync();
  await settle(2);
};

// The canvas has no 2D context in jsdom: a no-op context lets the radar draw run.
const noopCtx = new Proxy({}, { get: (t, k) => (k in t ? t[k] : (k === 'measureText' ? () => ({ width: 0 }) : () => {})), set: (t, k, v) => ((t[k] = v), true) });
dom.window.HTMLCanvasElement.prototype.getContext = () => noopCtx;
// jsdom implements no pointer capture: onCanvasDown calls canvas.setPointerCapture before
// the drag starts, and the method is absent on Element too (the drag sections below would
// throw inside the handler instead of dragging).
dom.window.HTMLCanvasElement.prototype.setPointerCapture = () => {};
dom.window.HTMLCanvasElement.prototype.releasePointerCapture = () => {};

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
let root = null;
const mounted = async (props = {}) => {
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(View, { target, props: { openDocs: () => {}, ...props } });
  root = target;
  await settle(10);
};
const unmounted = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};
const q = (sel) => root.querySelector(sel);
const qa = (sel) => [...root.querySelectorAll(sel)];
// The set rows (the builder's .bld-row-main buttons) and the zone rows under the zones list.
const rows = () => qa('.bld-list .zs-rows .bld-row-main');
const rowNamed = (name) => rows().find((b) => b.querySelector('.bld-row-title-text')?.textContent.trim() === name);
const zoneRows = () => qa('.zs-zone-scroll .bld-row-main');
const actionBtn = (text) => qa('.bld-actions button').find((b) => b.textContent.trim().includes(text));
// Restore default: always rendered for a loaded set, disabled when it cannot act.
const restoreBtn = () => actionBtn(S.zoneEditor.restoreDefault);
const editorButtonNamed = (text) => qa('.bld-editor button').find((b) => b.textContent.trim() === text);
// The height rows (Bottom, Top) and their inputs.
const boundRows = () => qa('.zs-height .zs-bound');
const boundInput = (i) => boundRows()[i].querySelector('input');
// A change event (the bound inputs commit on change, not on each keystroke).
const commit = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(2);
};
// The Origin checkbox in the filter popover (the popover renders inside the filter host).
const originBox = (labelText) => {
  const label = qa('.bld-filter-pop label').find((l) => l.textContent.trim() === labelText);
  return label ? label.querySelector('input') : null;
};
const chipsOf = (row) => row.querySelector('.bld-row-sub')?.textContent || '';
// The shared ConfirmDialog renders into the document (not into the mount root), so its
// lookups go through document — the builder drivers' shape.
const cfOpen = () => !!document.querySelector('.cf-actions');
const cfBtn = (label) => {
  const bar = document.querySelector('.cf-actions');
  return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
};

// --- A. mount shape ------------------------------------------------------------
console.log('A. mount shape');
await mounted();
check('the list panel uses the builder list (.bld-list) and a LoadBox body', !!q('.bld-list .bld-list-body'));
check('the editor card sits in the builder right column (.bld-right > .bld-editor)', !!q('.bld-right > section.panel.bld-editor'));
check('the list draws its four rows once loaded', rows().length === 4, `rows=${rows().length}`);
check('a set row is a builder row (.bld-row with a .bld-row-main button)', !!q('.bld-list .bld-row .bld-row-main'));
// The default selection (owner ruling, 2026-12-11): with no ?set= in the URL the
// FIRST VISIBLE row is open on entry — the row carries .active and the editor
// shows that set, never the pick prompt. (?set= winning has its own pin in AX.)
check(
  'the first row is selected by default and its set is open (no ?set=)',
  rowNamed('Mirage Ext')?.parentElement.classList.contains('active') &&
    q('.zs-head-fields input')?.value === 'Mirage Ext' &&
    !(q('.bld-editor').textContent.includes(S.zoneEditor.pickSet)),
  `active=${rowNamed('Mirage Ext')?.parentElement.classList.contains('active')} head=${q('.zs-head-fields input')?.value}`,
);

// --- B. one list across maps ---------------------------------------------------
console.log('B. the list spans every map');
check('rows from both maps (the map is the logo, so the sets name each map)', !!rowNamed('Mirage Ext') && !!rowNamed('Dust Ext'));

// --- C. Origin filter ----------------------------------------------------------
console.log('C. the Origin filter hides an origin');
q('.bld-filter-btn').click();
await settle(4);
// Origin leads the popover (the Builder popover's order, Builder.svelte): the
// origin choice narrows the list before the per-map boxes do.
check(
  'Origin is the first filter group in the popover',
  qa('.bld-filter-pop .bld-filter-group')[0]?.getAttribute('aria-label') === S.zoneEditor.originGroup,
  qa('.bld-filter-pop .bld-filter-group').map((g) => g.getAttribute('aria-label')).join(' > '),
);
originBox(S.zoneEditor.originExtracted).click();
await settle(6);
check('unticking extracted hides the extracted rows', rows().length === 2 && !rowNamed('Mirage Ext') && !rowNamed('Dust Ext'), `rows=${rows().length}`);
originBox(S.zoneEditor.originExtracted).click();
await settle(6);
check('ticking extracted again shows them', rows().length === 4, `rows=${rows().length}`);
// The default selection is ONE-SHOT per list load: a filter change that moves
// the first visible row (hiding extracted leaves 'Mine' first) must NOT
// re-select — the pane keeps the set it opened with.
check(
  'a filter change does not re-select (the entry choice is one-shot)',
  q('.zs-head-fields input')?.value === 'Mirage Ext',
  `head=${q('.zs-head-fields input')?.value}`,
);
document.body.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true }));
await settle(4);

// --- D. in-use chip from the server --------------------------------------------
console.log('D. the in-use chip comes from the server');
check('the extracted set a map uses (no selection) shows in use', chipsOf(rowNamed('Dust Ext')).includes(S.zoneEditor.chipInUse));
check('a set the map does not use shows no in-use chip', !chipsOf(rowNamed('Mirage Ext')).includes(S.zoneEditor.chipInUse));

// --- E. an extracted set is edited in place -------------------------------------
console.log('E. an extracted set is edited in place');
click(rowNamed('Dust Ext'));
await settle(10);
check('the editor shows the opened set under the edit heading', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.editHeading);
check('the name is an input holding the set name', q('.zs-head-fields input')?.value === 'Dust Ext');
check('an extracted set name is read-only (as a built-in name)', q('.zs-head-fields input')?.readOnly === true);
check('the zones list lists the two zones', zoneRows().length === 2);
check('the name and map fields are on the head line', !!q('.zs-head-fields .zs-map-ctl'));
check('the map select is disabled on an extracted set', q('.zs-map-ctl').disabled === true);
check('the extracted set offers Copy, and it is not a trash glyph', !!editorButtonNamed('Copy') && !editorButtonNamed('Copy').querySelector('.codicon-trash'));
check('no edited chip before a save', !(q('.bld-editor .toolbar')?.textContent || '').includes(S.zoneEditor.chipEdited));
await setText(q('.zs-side .zs-field input'), 'Edited label');
const save = qa('.bld-actions .btn.primary')[0];
check('Save is enabled once the set is changed', !!save && !save.disabled);
click(save);
await settle(10);
check('Save writes the set once', saveCalls.length === 1 && saveCalls[0].id === 3, `calls=${saveCalls.length}`);
check('after save the set shows edited in the list', chipsOf(rowNamed('Dust Ext')).includes(S.zoneEditor.chipEdited));
check('after save the footer offers Restore default, enabled', !!restoreBtn() && !restoreBtn().disabled, restoreBtn() ? `disabled=${restoreBtn().disabled}` : 'absent');
// The edit still has unsaved changes waiting: restoring would drop them.
await setText(q('.zs-side .zs-field input'), 'Second label');
check('Restore default is dimmed while the extracted set has unsaved changes', !!restoreBtn() && restoreBtn().disabled);
// The pending edit is committed so section F starts from a CLEAN pane: a click on
// another set asks first while the pane holds unsaved work (section I), and F is
// about the plugin set, not about the prompt.
const save2 = qa('.bld-actions .btn.primary')[0];
click(save2);
await settle(10);
check('the second edit saves and the pane reads clean', saveCalls.length === 2 && saveCalls[1].id === 3, `saves=${saveCalls.length}`);
// The lock is the ORIGIN rule, not the zones rule: an extracted set keeps its picker even
// with no zones (removeZone guards only readOnly, and an extraction can ship zero zones).
// The zero-zone pane is reached by switching AWAY and back — a click on the set you already
// have open is a no-op (section I) — and the save above has just invalidated the read cache,
// so the re-open reads the emptied set rather than the copy it held.
// Reverting mapEditable to `!readOnly && zones.length === 0` enables the picker here while
// every other check in this section stays green — this one check is what notices.
const dustZones = ZONES[3];
ZONES[3] = [];
click(rowNamed('Plugged'));
await settle(10);
click(rowNamed('Dust Ext'));
await settle(10);
check('the map select is disabled on an extracted set with no zones', q('.zs-map-ctl')?.disabled === true, `disabled=${q('.zs-map-ctl')?.disabled}`);
ZONES[3] = dustZones;

// --- F. a plugin set is read-only ----------------------------------------------
console.log('F. a plugin set is read-only');
click(rowNamed('Plugged'));
await settle(10);
check('a plugin set has no Save', !qa('.bld-actions .btn.primary').length);
check('a plugin set offers Copy — the copy is how a locked set becomes yours', !!editorButtonNamed('Copy'));
check('a plugin set shows Restore default, dimmed', !!restoreBtn() && restoreBtn().disabled);
check('the plugin set shows its read-only chip', !!q('.bld-editor .toolbar') && q('.bld-editor .toolbar').textContent.includes(S.common.chipReadOnly));

// --- F2. Copy stores a new set of your own and opens it -----------------------
console.log('F2. Copy stores a new set of your own and opens it');
const copyBtn = editorButtonNamed('Copy');
check('the Copy control is enabled and carries no trash glyph', !!copyBtn && !copyBtn.disabled && !copyBtn.querySelector('.codicon-trash'));
click(copyBtn);
await settle(10);
check(
  'Copy calls CopyZoneSet with the source id and the copy name',
  copyCalls.length === 1 && copyCalls[0].id === 4 && copyCalls[0].name === 'Plugged-copy',
  JSON.stringify(copyCalls),
);
check(
  'the copy opens in the editor as your own set (Save available)',
  q('.zs-head-fields input')?.value === 'Plugged-copy' && !!qa('.bld-actions .btn.primary').length,
  q('.zs-head-fields input')?.value,
);
check('the copy is offered again under its own name', !!editorButtonNamed('Copy') && editorButtonNamed('Copy').getAttribute('aria-label') === 'Copy Plugged-copy', editorButtonNamed('Copy')?.getAttribute('aria-label'));
unmounted();
fixtures(); // the copy leaves the list again: the next section starts from the four fixture sets
// --- G. first run: the list fills when an extraction finishes ----------------------
console.log('G. an extraction that writes zone sets refreshes the list');
const savedSets = SETS;
const savedMaps = bindings.handlers.ListMaps;
SETS = [];
bindings.handlers.ListMaps = () => []; // no ready match yet: the map list is empty too
bindings.handlers.ExtractAll = () => {
  SETS = savedSets;
  return { cs2Dir: '', steps: [] };
};
// The view's services.js is the bundled copy (the view reaches Svelte through its helpers): drive that instance.
const services = await import(pathToFileURL(compiled.get(resolve('src/lib/services.js')) || resolve('src/lib/services.js')).href);
services.invalidate(); // the read cache holds the last section's sets: a first run has none
await mounted();
check('first run: the list is empty before the extraction', rows().length === 0, `rows=${rows().length}`);
// The list re-reads its sets when the extraction ends (the reads are cached: count the reads).
const readsBefore = listReads;
await services.extractAll('');
await settle(12);
check('the extraction end makes the view read its sets again', listReads > readsBefore, `reads ${readsBefore} -> ${listReads}`);
check('after the extraction completes the rows appear', rows().length === 4, `rows=${rows().length}`);
unmounted();
bindings.handlers.ExtractAll = undefined;
bindings.handlers.ListMaps = savedMaps;
SETS = savedSets;
// --- H. New opens a set in the panel -------------------------------------------
console.log('H. New opens an unsaved set with the map picker in the header');
fixtures();
await mounted();
const newBtn = qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet));
check('New is enabled', !!newBtn && !newBtn.disabled);
click(newBtn);
await settle(10);
check('New shows the new-set heading', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading);
check('New has a map picker in the header', !!q('.zs-head-fields select'));
check('New has no Delete icon', !qa('.bld-actions .codicon-trash').length);
check('a new set shows Restore default, dimmed (nothing saved to restore)', !!restoreBtn() && restoreBtn().disabled);
unmounted();

// --- I. switching sets with unsaved edits asks first ---------------------------------
// Owner ruling (2026-12-11): this section is a DELIBERATE REVERSAL of its earlier form,
// which pinned the exact opposite — "switching sets with unsaved edits switches at once
// (no discard confirmation)". The metric/reports/component builders got the same
// treatment in the same wave: replacing the open document while it holds unsaved work
// asks first, and only the confirm drops the work. The old checks are gone on purpose —
// do not "fix" this back to switching at once.
console.log('I. switching with unsaved edits asks first');
{
  const headName = () => q('.zs-head-fields input')?.value;
  const sideLabel = () => q('.zs-side .zs-field input')?.value;
  const saveBtn = () => qa('.bld-actions .btn.primary')[0];
  const newBtn = () => qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet));
  const drawing = () => !!q('.zs-draw-hint');
  const addZone = () => qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone));

  fixtures();
  await mounted();

  // An unsaved edit, then another set's row: the switch asks first.
  click(rowNamed('Dust Ext'));
  await settle(10);
  await setText(q('.zs-side .zs-field input'), 'Unsaved label');
  click(rowNamed('Plugged'));
  await settle(10);
  check('clicking another set while the pane holds an unsaved edit asks first', cfOpen(), `open=${cfOpen()} head=${headName()}`);
  check('the prompt names what confirming would lose', document.body.textContent.includes(S.zoneEditor.switchConfirmMessage));
  check(
    'nothing switched yet: the edited set is still open with its edit',
    headName() === 'Dust Ext' && sideLabel() === 'Unsaved label' && rowNamed('Dust Ext')?.parentElement.classList.contains('active'),
    `head=${headName()} label=${sideLabel()}`,
  );
  check('nothing was written', saveCalls.length === 0, `saves=${saveCalls.length}`);

  // Cancel, Escape and a backdrop click are the other way out: stay put, keep everything.
  click(cfBtn(S.common.confirmDialogCancel));
  await settle(10);
  check('Cancel closes the prompt and keeps the same set with its edit', !cfOpen() && headName() === 'Dust Ext' && sideLabel() === 'Unsaved label', `open=${cfOpen()} head=${headName()}`);
  click(rowNamed('Plugged'));
  await settle(10);
  document.querySelector('.dlg-panel')?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await settle(10);
  check('Escape dismisses the prompt and stays on the edited set', !cfOpen() && headName() === 'Dust Ext' && sideLabel() === 'Unsaved label', `open=${cfOpen()} head=${headName()}`);
  click(rowNamed('Plugged'));
  await settle(10);
  click(document.querySelector('.dlg-back'));
  await settle(10);
  check('a backdrop click dismisses the prompt and stays too', !cfOpen() && headName() === 'Dust Ext', `open=${cfOpen()} head=${headName()}`);

  // The confirm is the way through: it drops the edit and switches.
  click(rowNamed('Plugged'));
  await settle(10);
  click(cfBtn(S.zoneEditor.switchConfirmLabel));
  await settle(10);
  check('the confirm switches to the other set', !cfOpen() && headName() === 'Plugged', `open=${cfOpen()} head=${headName()}`);
  check('the unsaved edit is gone with it (dropped, never saved)', saveCalls.length === 0 && headName() === 'Plugged', `saves=${saveCalls.length}`);
  check('the switched-to row is the open one', rowNamed('Plugged')?.parentElement.classList.contains('active'));

  // New is EXEMPT from the confirm (the owner's "exempt New" ruling, 2026-12-11 —
  // the same rule the builders carry): its label already means "throw this away
  // and start over", so it switches immediately, unsaved edits or not.
  click(newBtn());
  await settle(10);
  check('New opens the new-set heading', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading);
  check('Save is dimmed on the pristine new set (its name is empty)', !!saveBtn() && saveBtn().disabled, `disabled=${saveBtn()?.disabled}`);
  // A typed name IS unsaved work for a SET SWITCH: another set's row asks.
  await setText(q('.zs-head-fields input'), 'Named set');
  check('Save arms as soon as the new set is named', !!saveBtn() && !saveBtn().disabled, `disabled=${saveBtn()?.disabled}`);
  click(rowNamed('Mine'));
  await settle(10);
  check('a typed name makes the switch to another set ask', cfOpen(), `open=${cfOpen()} head=${headName()}`);
  click(cfBtn(S.common.confirmDialogCancel));
  await settle(10);
  check('Cancel keeps the typed name on the new set', !cfOpen() && q('.zs-head-fields input')?.value === 'Named set', `head=${headName()}`);
  // ...and New takes that same open edit without asking.
  click(newBtn());
  await settle(10);
  check(
    'New switches immediately with unsaved edits and shows no dialog',
    !cfOpen() && q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading,
    `open=${cfOpen()} head=${q('.bld-editor h2')?.textContent.trim()}`,
  );
  check('the fresh New set starts empty (the typed name went with the old document)', headName() === '', `head=${JSON.stringify(headName())}`);
  // From that pristine new set another set's row still needs no confirm: a brand-new
  // set with nothing typed and nothing drawn reads CLEAN (the dirty flag's false
  // positive — startNew left the saved key empty against a non-empty map, so this
  // pane read dirty with nothing to lose and the row asked anyway).
  click(rowNamed('Mine'));
  await settle(10);
  check('a pristine New set switches to another set with no prompt at all', !cfOpen() && headName() === 'Mine', `open=${cfOpen()} head=${headName()}`);

  // A bare Add-zone click has thrown nothing away yet: it switches without asking.
  click(addZone());
  await settle(4);
  check('Add zone starts a draft (the draw hint is up, no corner yet)', drawing());
  click(rowNamed('Plugged'));
  await settle(10);
  check('a bare Add-zone click (no corner yet) switches without asking', !cfOpen() && headName() === 'Plugged', `open=${cfOpen()} head=${headName()}`);

  // A half-drawn outline IS unsaved work: its corners exist nowhere else.
  click(rowNamed('Mine'));
  await settle(10);
  click(addZone());
  await settle(4);
  const draftCanvas = q('canvas.zs-canvas');
  draftCanvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: draftCanvas.width, height: draftCanvas.height, right: draftCanvas.width, bottom: draftCanvas.height });
  draftCanvas.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: 100, clientY: 100 }));
  await settle(4);
  check('the draft holds one corner', drawing());
  click(rowNamed('Dust Ext'));
  await settle(10);
  check('a half-drawn outline makes the switch ask', cfOpen(), `open=${cfOpen()} head=${headName()}`);
  click(cfBtn(S.common.confirmDialogCancel));
  await settle(10);
  check('Cancel keeps the half-drawn outline on the open set', !cfOpen() && headName() === 'Mine' && drawing(), `open=${cfOpen()} head=${headName()} hint=${drawing()}`);
  click(rowNamed('Dust Ext'));
  await settle(10);
  click(cfBtn(S.zoneEditor.switchConfirmLabel));
  await settle(10);
  check('the confirm switches and takes the outline with it', !cfOpen() && headName() === 'Dust Ext' && !drawing(), `head=${headName()} hint=${drawing()}`);

  // The open set's own row is a no-op: never a prompt, never a re-adopt.
  await setText(q('.zs-side .zs-field input'), 'Keep me');
  click(rowNamed('Dust Ext'));
  await settle(10);
  check('clicking the open set never prompts', !cfOpen(), `open=${cfOpen()}`);
  check('the open set keeps its edit (the click changed nothing)', headName() === 'Dust Ext' && sideLabel() === 'Keep me', `label=${sideLabel()}`);
  check('Save is armed by that edit (the document flag still gates Save)', !!saveBtn() && !saveBtn().disabled, `disabled=${saveBtn()?.disabled}`);
  unmounted();
}

// --- J. right-click closes a drawn outline -------------------------------------------
console.log('J. right-click closes a drawn outline; the hint floats over the radar');
fixtures();
await mounted();
click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
await settle(10);
click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
await settle(4);
const hint = q('.zs-draw-hint');
check('drawing shows the hint text inside the radar stage', !!hint && hint.textContent.trim() === S.zoneEditor.drawHint && !!hint.closest('.zs-stage'));
check('no Cancel button in the side column while drawing', !qa('.zs-side button').some((b) => b.textContent.trim() === 'Cancel'));
// Escape cancels the draft — the draw hint promises it — before the window key
// handler would reach the expand toggle's own key.
document.body.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle(4);
check('Escape cancels the drawing', !q('.zs-draw-hint'));
click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
await settle(4);
check('drawing starts again after the cancel', !!q('.zs-draw-hint'));
const canvasEl = q('canvas.zs-canvas');
canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
at(100, 100);
at(200, 100);
at(200, 200);
flushSync();
canvasEl.dispatchEvent(new dom.window.MouseEvent('dblclick', { bubbles: true, cancelable: true }));
await settle(4);
check('a double-click no longer closes the outline', !!q('.zs-draw-hint') && zoneRows().length === 0);
const ctxEv = new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 });
canvasEl.dispatchEvent(ctxEv);
await settle(10);
check('right-click prevents the context menu while drawing', ctxEv.defaultPrevented);
check('right-click closes the outline into a zone', zoneRows().length === 1, `zones=${zoneRows().length}`);
check('the hint goes away with the drawing', !q('.zs-draw-hint'));
unmounted();

// --- K. game-hull heights: prefilled, and the first typed end converts the zone -------------
console.log('K. a game-hull zone is prefilled; the first typed end makes it an outline');
fixtures();
await mounted();
click(rowNamed('Mine'));
await settle(10);
check('Bottom is prefilled with the hull z range', boundInput(0).value === '100', `bottom=${boundInput(0).value}`);
check('Top is prefilled with the hull z range', boundInput(1).value === '200', `top=${boundInput(1).value}`);
check('no Set-height-manually button and no floor block', !qa('.zs-height button').some((b) => b.textContent.includes('manually')));
check('the height section has no buttons at all (the clear × is gone)', qa('.zs-height button').length === 0, `buttons=${qa('.zs-height button').length}`);
check('the clear-limit string is gone with the button', S.zoneEditor.clearBound === undefined);
check(
  'Bottom and Top sit side by side in one row of the height section',
  boundRows().length === 2 &&
    boundRows()[0].parentElement === boundRows()[1].parentElement &&
    boundRows()[0].parentElement.classList.contains('zs-bounds') &&
    boundRows()[0].parentElement.parentElement.classList.contains('zs-height'),
  JSON.stringify(boundRows().map((r) => r.parentElement.className)),
);
await commit(boundInput(0), '120');
check('a typed Bottom converts the hull zone (Top keeps its hull value)', boundInput(1).value === '200' && boundInput(0).value === '120');
// The crouch-jump step height — 65 over the hull's Top — typed by hand: the same
// conversion the height row's step buttons used to make.
await commit(boundInput(1), '265');
check('typing the crouch-jump height moves Top 65 over its value', boundInput(1).value === '265', `top=${boundInput(1).value}`);
click(qa('.bld-actions .btn.primary')[0]);
await settle(10);
const typedSaved = saveCalls[saveCalls.length - 1];
check('the typed edit is saved as zMin 120, zMax 265, planes dropped', !!typedSaved && typedSaved.zones[0].zMin === 120 && typedSaved.zones[0].zMax === 265 && !typedSaved.zones[0].planes, JSON.stringify(typedSaved && typedSaved.zones[0]));
unmounted();

fixtures();
await mounted();
click(rowNamed('Dust Ext'));
await settle(10);
check('an outline with no heights shows both ends empty', boundInput(0).value === '' && boundInput(1).value === '');
unmounted();

// --- L. Restore default: offered always, dimmed when it cannot act -------------------------
console.log('L. Restore default is offered for every loaded set and dimmed when it cannot act');
fixtures();
await mounted();
click(rowNamed('Mine'));
await settle(10);
check('a clean user set shows Restore default, dimmed', !!restoreBtn() && restoreBtn().disabled);
await setText(q('.zs-side .zs-field input'), 'My hull edit');
check('a user set with unsaved changes can restore them', !!restoreBtn() && !restoreBtn().disabled);
click(restoreBtn());
await settle(10);
check('restoring drops the edit back to the saved label', q('.zs-side .zs-field input')?.value === 'Hull', q('.zs-side .zs-field input')?.value);
check('the restored set offers Restore default dimmed again', !!restoreBtn() && restoreBtn().disabled);
unmounted();

// --- M. the editor card's expand toggle ----------------------------------------------------
console.log('M. the editor card owns the expand toggle');
// The expand growth chain's re-measure leg: jsdom has no ResizeObserver and no
// layout, so a shim delivers size changes and a stubbed stage box stands in for
// the layout the expanded card gives the stage. The pin reads canvasStyle back
// off the canvas before and after the expand: expand → stage box → observer →
// canvasStyle must GROW the radar, not leave it at its old square.
const roShim = [];
class StageRO {
  constructor(cb) {
    this.cb = cb;
    this.observed = [];
    roShim.push(this);
  }
  observe(el) {
    this.observed.push(el);
  }
  unobserve(el) {
    this.observed = this.observed.filter((e) => e !== el);
  }
  disconnect() {
    this.observed = [];
  }
}
const realRO = globalThis.ResizeObserver;
globalThis.ResizeObserver = StageRO;
const fireRO = () => {
  for (const inst of [...roShim]) inst.cb([], inst);
  flushSync();
};
// A recording context for the whole section: the frame's FIT RECT (drawImage's
// image rect, or the grid fallback's frame rect — the same (x, y, w, h) shape,
// and section M draws only the grid) and the setTransform view (the pane's
// pan/zoom the clamped drags below move). The pins read the LAST of each.
const prevCtxM = dom.window.HTMLCanvasElement.prototype.getContext;
const fitDraws = []; // drawImage / fillRect → [x, y, w, h]
const viewXfs = []; // setTransform(z, 0, 0, z, tx, ty)
dom.window.HTMLCanvasElement.prototype.getContext = () =>
  new Proxy(
    {},
    {
      get: (t, k) =>
        k in t
          ? t[k]
          : k === 'measureText'
            ? () => ({ width: 0 })
            : (...a) => {
                if (k === 'setTransform') viewXfs.push(a);
                else if (k === 'drawImage' || k === 'fillRect') {
                  const o = k === 'fillRect' ? 0 : 1;
                  fitDraws.push([a[o], a[o + 1], a[o + 2], a[o + 3]]);
                }
              },
      set: (t, k, v) => ((t[k] = v), true),
    },
  );
// No pan/zoom record from an earlier section: the cover pins start from the
// fit state (and the section resets the registry again on its way out, so the
// drags below never leak into a later section's mount).
viewstate.resetViewState();
fixtures();
await mounted();
click(rowNamed('Dust Ext'));
await settle(10);
const card = q('.bld-editor');
const expandTg = card?.querySelector('.card-expand');
check('the editor card carries the expand toggle', !!expandTg);
check(
  'the collapsed toggle is labelled Expand',
  !!expandTg && expandTg.getAttribute('aria-expanded') === 'false' && expandTg.getAttribute('aria-label') === S.common.expandEditor,
);
// --- the radar's growth on expand (the stage-observer leg of the chain) ---
const stageEl = q('.zs-stage');
let stageBox = { w: 300, h: 300 };
stageEl.getBoundingClientRect = () => ({ x: 0, y: 0, left: 0, top: 0, width: stageBox.w, height: stageBox.h, right: stageBox.w, bottom: stageBox.h });
check(
  'the stage sits on the resize observer (the growth chain re-measures it)',
  roShim.some((inst) => inst.observed.includes(stageEl)),
);
fireRO();
const canvasPx = () => {
  // jsdom serializes cssText with a space after the colon ("width: 300px; …").
  const m = /width:\s*(\d+)\s*px/.exec(q('canvas.zs-canvas').getAttribute('style') || '');
  return m ? Number(m[1]) : 0;
};
const beforePx = canvasPx();
check('the radar sizes itself to the stage box', beforePx === 300, `w=${beforePx}`);
click(expandTg);
await settle(2);
check('the toggle expands the whole editor card', !!card?.classList.contains('editor-expanded'));
check(
  'the expanded toggle is labelled Collapse',
  !!expandTg && expandTg.getAttribute('aria-expanded') === 'true' && expandTg.getAttribute('aria-label') === S.common.collapseEditor,
);
// The expanded card hands the stage a bigger box; the observer leg delivers it
// and canvasStyle recomputes — THE growth pin (a stage the expand never grows
// leaves the radar at its old square). Expanded the radar now COVERS the box
// (the owner's ruling, 2026-12-12), so the width is the box width exactly.
stageBox = { w: 900, h: 700 };
fireRO();
const afterPx = canvasPx();
check(
  'the expanded radar takes the stage box (canvasStyle recomputes to the larger box)',
  afterPx === 900,
  `w ${beforePx} -> ${afterPx}`,
);
// --- COVER: the expanded radar fills the stage ------------------------------
// The stage box is 900×700 and the grid frame is 1024×1024: cover draws it at
// s = max(900/1024, 700/1024) = 900/1024 — a 900×900 rect centred at
// (0, −100). Contain would have banded it to 700×700; the pins read the DRAW.
const cvM = q('canvas.zs-canvas');
const cssBox = () => {
  const st = cvM.getAttribute('style') || '';
  const w = /width:\s*(\d+)\s*px/.exec(st);
  const h = /height:\s*(\d+)\s*px/.exec(st);
  return { w: w ? Number(w[1]) : 0, h: h ? Number(h[1]) : 0 };
};
{
  const css = cssBox();
  check(
    'the expanded radar fills the stage box (CSS width AND height)',
    css.w === 900 && css.h === 700,
    JSON.stringify(css),
  );
  check(
    'the backing store is the stage box (CSS 1:1 — cover never distorts)',
    cvM.width === 900 && cvM.height === 700,
    `${cvM.width}×${cvM.height}`,
  );
  const draw = fitDraws[fitDraws.length - 1];
  check(
    'the map covers both stage axes (drawn rect ≥ stage — no bands)',
    !!draw && draw[2] >= 900 && draw[3] >= 700,
    JSON.stringify(draw),
  );
  check(
    'the cover scale is max (contain would band the square frame to 700×700)',
    !!draw && draw[2] === 900 && draw[3] === 900,
    JSON.stringify(draw),
  );
  check(
    'the cover rect is centred (offsets are (stage − drawn)/2)',
    !!draw && draw[0] === (900 - draw[2]) / 2 && draw[1] === (700 - draw[3]) / 2,
    JSON.stringify(draw),
  );
}
// --- picking under cover: a click lands on what is drawn --------------------
// The canvas box IS the stage (identity rect): client px = backing px. The
// cover maps backing → image through the SAME affine the draw recorded
// (setTransform over the cover rect), so each expected world point reads off
// the draw: stage centre (450, 350) = image (512, 512) = world (0, 0) (the
// cover centres the map); image (612, 512) = backing (537.890625, 350) →
// world (400, 0); image (512, 612) = backing (450, 437.890625) → (0, −400).
cvM.getBoundingClientRect = () => ({ left: 0, top: 0, width: 900, height: 700, right: 900, bottom: 700 });
click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
await settle(4);
for (const [x, y] of [
  [450, 350],
  [537.890625, 350],
  [450, 437.890625],
]) {
  cvM.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
}
flushSync();
cvM.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 450, clientY: 437.890625 }));
await settle(6);
check('right-click closes the outline drawn under cover', zoneRows().length === 3, `zones=${zoneRows().length}`);
click(qa('.bld-actions .btn.primary')[0]);
await settle(12);
{
  const placed = saveCalls[saveCalls.length - 1];
  const drawn = placed && placed.zones.find((z) => z.polygon.length === 3);
  const want = [
    [0, 0],
    [400, 0],
    [0, -400],
  ];
  check(
    'a corner placed under cover lands at the composed world coordinates',
    !!drawn && want.every((p, i) => drawn.polygon[i][0] === p[0] && drawn.polygon[i][1] === p[1]),
    JSON.stringify(drawn && drawn.polygon),
  );
}
// --- pan reaches the crop: the bound re-derived for cover -------------------
// At fit the cover rect is [−100, 800] over the 700 px stage (both y edges
// cropped; x fits exactly). clampPan's fit rect keeps the DRAWN rect overlapping
// the stage by slack = min(0.25·stage, drawn/2) → tx ∈ [−675, 675],
// ty ∈ [−625, 625] at z 1 — so a hard drag brings each cropped edge back in.
{
  const lastXfM = () => viewXfs[viewXfs.length - 1];
  // Fit first: the crop exists (that is what the two drags must reach).
  const fitXf = lastXfM();
  check(
    'at fit the cover crops the stage (the overflow is what the pan must reach)',
    fitXf[0] === 1 && fitXf[5] - 100 < 0 && fitXf[5] - 100 + 900 > 700,
    JSON.stringify(fitXf),
  );
  // Drag DOWN hard: the map's TOP edge lands at ty + oy = 525 ∈ [0, 700].
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, cancelable: true, button: 1, clientX: 100, clientY: 100 }));
  cvM.dispatchEvent(new dom.window.MouseEvent('pointermove', { bubbles: true, clientX: 100, clientY: 20000 }));
  flushSync();
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, button: 1, clientX: 100, clientY: 20000 }));
  {
    const xf = lastXfM();
    const top = xf[5] - 100;
    check(
      'a hard drag down stops at the cover bound with the map top edge in view',
      xf[5] === 625 && top >= 0 && top <= 700,
      `ty=${xf[5]} top=${top}`,
    );
  }
  // Drag UP hard: the map's BOTTOM edge lands at ty + oy + 900 = 175 ∈ [0, 700].
  await rafFrame(); // let the previous gesture's frame land so this drag's first mark paints sync
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, cancelable: true, button: 1, clientX: 100, clientY: 100 }));
  cvM.dispatchEvent(new dom.window.MouseEvent('pointermove', { bubbles: true, clientX: 100, clientY: -20000 }));
  flushSync();
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, button: 1, clientX: 100, clientY: -20000 }));
  {
    const xf = lastXfM();
    const bottom = xf[5] - 100 + 900;
    check(
      'a hard drag up stops at the cover bound with the map bottom edge in view',
      xf[5] === -625 && bottom >= 0 && bottom <= 700,
      `ty=${xf[5]} bottom=${bottom}`,
    );
  }
  // Drag RIGHT hard: the map's LEFT edge lands at tx + ox = 675 ∈ [0, 900].
  await rafFrame(); // let the previous gesture's frame land so this drag's first mark paints sync
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, cancelable: true, button: 1, clientX: 100, clientY: 100 }));
  cvM.dispatchEvent(new dom.window.MouseEvent('pointermove', { bubbles: true, clientX: 20000, clientY: 100 }));
  flushSync();
  cvM.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, button: 1, clientX: 20000, clientY: 100 }));
  {
    const xf = lastXfM();
    const left = xf[4];
    check(
      'a hard drag right stops at the cover bound with the map left edge in view',
      xf[4] === 675 && left >= 0 && left <= 900,
      `tx=${xf[4]} left=${left}`,
    );
  }
}
// The stage centres the radar: a square source's leftover space splits evenly
// instead of pooling below it (read off the source the way section O reads the
// separator rule — jsdom has no layout to observe it in).
const stageCss = (/\.zs-stage \{([^}]*)\}/.exec(readFileSync(resolve('src/lib/views/ZoneSetEditor.svelte'), 'utf8')) || [,''])[1];
check('the stage centres the radar vertically (align-items: center)', /align-items:\s*center/.test(stageCss), stageCss.trim());
card?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle(2);
check('Escape collapses the expanded editor card', !card?.classList.contains('editor-expanded'));
// Back to CONTAIN: re-deliver the collapsed stage box through the observer
// (the real app's resize does), and the radar must return to the contain fit —
// backing store at the CSS box (times the pixel ratio) with the image drawn to
// fill it, no cover offsets.
stageBox = { w: 300, h: 300 };
fireRO();
{
  const css = cssBox();
  check(
    'collapsed, the radar returns to the contain fit (the stage box again)',
    css.w === 300 && css.h === 300 && css.w === beforePx,
    JSON.stringify(css),
  );
  check(
    'collapsed, the backing store is the CSS box at the pixel ratio (300 at dpr 1; was the image size)',
    cvM.width === 300 && cvM.height === 300,
    `${cvM.width}×${cvM.height}`,
  );
  const draw = fitDraws[fitDraws.length - 1];
  check(
    'collapsed, the image fills the backing store (the contain draw at the CSS box)',
    !!draw && draw.join() === '0,0,300,300',
    JSON.stringify(draw),
  );
}
unmounted();
globalThis.ResizeObserver = realRO;
dom.window.HTMLCanvasElement.prototype.getContext = prevCtxM;
// The cover section's drags left a pan record behind: drop it so no later
// section ever seeds its view from it.
viewstate.resetViewState();

// --- N. the layer band filters the list and the radar --------------------------
console.log('N. the layer band filters the zones list and the drawn radar');
fixtures();
// This section reads its OWN fixtures (the band zones below), not the previous
// section's cache: the entry default now reads the first set on every mount, so
// without the invalidation the pane would be served the cached payload the last
// section left behind.
services.invalidate();
// Set 1 (Mirage Ext) on a three-layer pack: two zones, each inside one band.
ZONES[1] = [
  { name: 'Upper', label: 'Upper', polygon: square(0, 0), zMin: 400, zMax: 450, centroid: [50, 50, 425] },
  { name: 'Lower', label: 'Lower', polygon: square(400, 0), zMin: -900, zMax: -800, centroid: [450, 50, -850] },
];
// The pack fetch (mapxform.loadMapPack) is the only stub this section needs: three
// radar layers, each with its own world-Z band (the third holds no zone).
const realFetch = globalThis.fetch;
globalThis.fetch = async (url) =>
  String(url).includes('de_mirage/meta.json')
    ? {
        ok: true,
        json: async () => ({
          transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
          radar: { width: 1024, height: 1024 },
          layers: [
            { id: 'upper', name: 'Upper', z_min: 300, z_max: 500 },
            { id: 'lower', name: 'Lower', z_min: -1000, z_max: -500 },
            { id: 'roof', name: 'Roof', z_min: 600, z_max: 800 },
          ],
        }),
      }
    : { ok: false, json: async () => null };
// The radar draws through this recording context: each clearRect starts a frame and
// every fillText in it is a drawn zone label. Assertions read the LAST frame — the
// draw the current layer produced (a frame precedes the pack load, when no band
// exists yet and every zone is drawn).
const frames = [];
const frame = () => frames[frames.length - 1] || [];
dom.window.HTMLCanvasElement.prototype.getContext = () =>
  new Proxy(
    {},
    {
      get: (t, k) =>
        k in t
          ? t[k]
          : k === 'measureText'
            ? () => ({ width: 0 })
            : (...a) => {
                if (k === 'clearRect') frames.push([]);
                else if (k === 'fillText') frame().push(a[0]);
              },
      set: (t, k, v) => ((t[k] = v), true),
    },
  );
await mounted();
click(rowNamed('Mirage Ext'));
await settle(12);
const layerBtn = (name) => qa('.zs-layers button').find((b) => b.textContent.trim() === name);
const zoneTitles = () => zoneRows().map((r) => r.querySelector('.bld-row-title-text')?.textContent.trim());
check('the layer group offers every layer of the pack', qa('.zs-layers button').length === 3, `buttons=${qa('.zs-layers button').length}`);
check('the first layer starts selected', !!layerBtn('Upper')?.classList.contains('primary'));
check('the zones list keeps only the zone of the layer on screen', zoneTitles().length === 1 && zoneTitles()[0] === 'Upper', JSON.stringify(zoneTitles()));
check('the radar draws only the zone of the layer on screen', frame().includes('Upper') && !frame().includes('Lower'), JSON.stringify(frame()));
check('the band\'s zone is the selected one', !!q('.zs-zone-scroll .bld-row.active'));
click(layerBtn('Lower'));
await settle(6);
check('switching the layer lists the other band\'s zone alone', zoneTitles().length === 1 && zoneTitles()[0] === 'Lower', JSON.stringify(zoneTitles()));
check('the radar draws the other band\'s zone alone', frame().includes('Lower') && !frame().includes('Upper'), JSON.stringify(frame()));
check(
  'a selection whose zone leaves the band clears (no hidden edit target)',
  !q('.zs-zone-scroll .bld-row.active') && q('.zs-side .zs-field input')?.value === '',
);
click(layerBtn('Roof'));
await settle(6);
check('a layer with no zones says so with its own copy', q('.zs-zones p.muted')?.textContent.trim() === S.zoneEditor.noZonesOnLayer, q('.zs-zones p.muted')?.textContent);
check('the zones list is not rendered when the layer has none', !q('.zs-zone-scroll'));
check('the radar draws no zone on that layer', frame().length === 0, JSON.stringify(frame()));
check('the Floor… picker never renders', qa('.zs-floor-pick').length === 0 && qa('.zs-height select').length === 0);
check('the Floor… strings are gone', S.zoneEditor.floorPick === undefined && S.zoneEditor.floorPickTitle === undefined);
click(layerBtn('Upper'));
await settle(6);
check('back on the first layer its zone returns', zoneTitles().length === 1 && zoneTitles()[0] === 'Upper', JSON.stringify(zoneTitles()));
unmounted();
globalThis.fetch = realFetch;
fixtures();

// --- O. the separator below the zones list -------------------------------------
console.log('O. the separator sits below the zones list, above the Label');
await mounted();
click(rowNamed('Dust Ext'));
await settle(10);
const sideKids = [...q('.zs-side').children];
const idxOf = (sel) => sideKids.findIndex((el) => el.matches(sel));
check(
  'the side column reads zones list, then Label, then the heights',
  idxOf('.zs-zones') >= 0 && idxOf('.zs-zones') < idxOf('.zs-field') && idxOf('.zs-field') < idxOf('.zs-height'),
  JSON.stringify(sideKids.map((el) => el.className)),
);
// The separator is a CSS rule (no element moves): the pin reads which block carries it.
const editorSrc = readFileSync(resolve('src/lib/views/ZoneSetEditor.svelte'), 'utf8');
const cssBlock = (re) => (re.exec(editorSrc) || [,''])[1];
check('the separator rule is off the heights section', !/border-top/.test(cssBlock(/\.zs-height \{([^}]*)\}/)));
check('the separator rule sits on the Label field', /border-top/.test(cssBlock(/\.zs-side > \.zs-field \{([^}]*)\}/)));
unmounted();

// --- P. a zone-set change announced from Go re-reads the set list ------------------
// The plugin ops announce spectra:zone-sets-changed and fire no library and no assets change,
// and this pane stays mounted while hidden — without the subscription the list would keep the
// stale rows until the next import.
const announceZoneSetsChanged = async () => {
  const { fire } = await import('./stubs/wails-runtime.mjs');
  fire('spectra:zone-sets-changed', {});
};
console.log('P. a zone-set change from Go re-reads the set list');
{
  fixtures();
  await mounted();
  const readsBefore = listReads;
  SETS = [...SETS, { id: 5, name: 'Plugged Two', map: 'de_inferno', origin: 'plugin', pluginId: 'demo.plugin', edited: false, active: false }];
  await announceZoneSetsChanged();
  await settle(12);
  check('the announced change re-reads the set list', listReads > readsBefore, `reads ${readsBefore} -> ${listReads}`);  check('the plugin set announced from Go appears in the list', !!rowNamed('Plugged Two'),
    JSON.stringify(rows().map((b) => b.textContent.trim()).slice(0, 6)));
  unmounted();
  SETS = SETS.filter((s) => s.id !== 5);
}

// --- Q. one announcement per editor write -------------------------------------------
// The editor used to notify directly after its writes, on top of Go's own announcement of the
// same committed write: every subscriber then re-read the change twice (two meta reads, two
// values reads, two list refetches in an open heat popup).
console.log('Q. an editor write announces exactly once (the event, not a second direct notify)');
{
  fixtures();
  await mounted();
  const az = await import(pathToFileURL(bundle(resolve('src/lib/activezones.svelte.js'))).href);
  let deliveries = 0;
  const off = az.subscribeActiveZones('de_mirage', () => {
    deliveries++;
  });
  await settle(12); // the subscription's own first delivery
  const before = deliveries;
  click(rowNamed('Mine'));
  await settle(10);
  await setText(q('.zs-head-fields input'), 'Mine Renamed');
  const saveBtn = qa('.bld-editor button').find((b) => b.textContent.trim() === 'Save');
  check('the save button is enabled once the set is edited', !!saveBtn && !saveBtn.disabled);
  click(saveBtn);
  await settle(12);
  // The save's own announcement is the stub's (announceWrite above): the write announces once,
  // the way zoneservice.go does — no manual fire here, which would be a second delivery.
  check('one subscriber delivery per save (the direct notify is gone)', deliveries === before + 1,
    `${before} -> ${deliveries}`);
  off();
  unmounted();
}

// --- R. one list read per write -----------------------------------------------------
// Go's announcement is the route for the list refresh (the editor's direct refresh after a
// write is gone): a save must reach ListZoneSets exactly once. Every other check here only
// asks for `>`, which a duplicate read cannot fail — only an exact count can.
console.log('R. a save refreshes the set list exactly once');
{
  fixtures();
  // The fixtures replace the backing store: read them fresh, rather than through the
  // previous section's cached list (whose generation fixtures() just discarded).
  services.invalidate();
  await mounted();
  const before = listReads;
  click(rowNamed('Mine'));
  await settle(10);
  await setText(q('.zs-head-fields input'), 'Once');
  const saveBtn = qa('.bld-editor button').find((b) => b.textContent.trim() === 'Save');
  check('the save button is enabled once the set is edited', !!saveBtn && !saveBtn.disabled);
  click(saveBtn);
  await settle(12);
  check('one ListZoneSets read across the save (the announcement is the only route)',
    listReads === before + 1, `reads ${before} -> ${listReads}`);
  unmounted();
}

// --- S. an announced change re-opens the open set (the owner's ruling) -------------
// "Re-open when there are no unsaved edits": an announced change to the set open on the
// right (a re-extraction rewriting the extracted set, a plugin op) re-opens it, so the pane
// shows the external change instead of retired zones kept on screen as current while a Save
// would write that stale content over the change. With unsaved edits the pane is left alone
// — the user's work wins, and the refreshed list still shows the row. Each announcement here
// comes through announceWrite (above) — the way a committed write reaches the webview — never
// a hand-fired event, which would deliver it synchronously the way no bridge write does.
console.log('S. an announced change re-opens the open set when it has no unsaved edits');
{
  fixtures();
  services.invalidate(); // this section reads its own fixtures, not the previous section's cache
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  const openZoneTitles = () => zoneRows().map((r) => r.querySelector('.bld-row-title-text')?.textContent.trim());
  check(
    'the open set lists its shipped zones',
    JSON.stringify(openZoneTitles()) === JSON.stringify(['Left', 'Right']),
    JSON.stringify(openZoneTitles()),
  );
  // An external writer (a re-extraction) commits a rewrite of the open set's zones.
  const rewrite = announceWrite(() => {
    ZONES[3] = [zoneOf('Rewritten A', 0), zoneOf('Rewritten B', 300), zoneOf('Rewritten C', 600)];
  });
  rewrite();
  await settle(12);
  check(
    'the announced rewrite re-opens the pane (the zones shown are the new ones)',
    openZoneTitles().length === 3 && openZoneTitles()[0] === 'Rewritten A' && !openZoneTitles().includes('Left'),
    JSON.stringify(openZoneTitles()),
  );
  unmounted();
}

// --- T. unsaved edits survive an announced change --------------------------------
// The other half of the same ruling: an announced change never clobbers an open edit. The
// pane keeps the user's zones and label, and a Save afterwards writes THEIR content over the
// external change (the row in the refreshed list is what tells them the set moved).
console.log('T. unsaved edits survive an announced change (the pane is left alone)');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  await setText(q('.zs-side .zs-field input'), 'My unsaved label');
  const rewrite = announceWrite(() => {
    ZONES[3] = [zoneOf('Rewritten', 0)];
  });
  rewrite();
  await settle(12);
  const openZoneTitles = () => zoneRows().map((r) => r.querySelector('.bld-row-title-text')?.textContent.trim());
  check(
    'with unsaved edits the announced rewrite leaves the pane alone',
    JSON.stringify(openZoneTitles()) === JSON.stringify(['My unsaved label', 'Right']) &&
      q('.zs-side .zs-field input')?.value === 'My unsaved label',
    JSON.stringify(openZoneTitles()),
  );
  const saveBtn = qa('.bld-actions .btn.primary')[0];
  check('Save stays enabled with the unsaved edit', !!saveBtn && !saveBtn.disabled);
  click(saveBtn);
  await settle(12);
  check(
    "saving afterwards writes the user's content, never the external rewrite",
    saveCalls.length === 1 &&
      saveCalls[0].zones.length === 2 &&
      saveCalls[0].zones[0].label === 'My unsaved label',
    JSON.stringify(saveCalls[0] && saveCalls[0].zones.map((z) => z.label)),
  );
  unmounted();
}

// --- U. a set deleted externally clears the pane to the first remaining row ---------
// No phantom document: when the refreshed list no longer holds the open set, the pane
// clears it and re-selects the first VISIBLE row (the entry default's twin, owner ruling
// 2026-12-11); with the list empty it falls back to the pick-a-set prompt. Only while it
// has no unsaved edits — see V.
console.log('U. a set deleted externally clears the pane and re-selects the first row');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  check('the set is open under the edit heading', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.editHeading);
  const remove = announceWrite(() => {
    SETS = SETS.filter((s) => s.id !== 3);
    delete ZONES[3];
  });
  remove();
  await settle(12);
  check('the deleted row leaves the list', !rowNamed('Dust Ext'));
  check(
    'the pane re-selects the first remaining row (no phantom document)',
    !!q('.bld-editor') &&
      !q('.bld-editor').textContent.includes(S.zoneEditor.pickSet) &&
      q('.zs-head-fields input')?.value === 'Mirage Ext' &&
      rowNamed('Mirage Ext')?.parentElement.classList.contains('active'),
    q('.bld-editor')?.textContent.slice(0, 80),
  );
  unmounted();
}

// --- V. an unsaved edit survives an external deletion ------------------------------
// The dirty half of the ruling: an open edit is never dropped, not even by a deletion the
// editor learns about — the row's disappearance from the refreshed list is the feedback.
console.log('V. an external deletion never drops an unsaved edit');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  await setText(q('.zs-side .zs-field input'), 'Still editing');
  const remove = announceWrite(() => {
    SETS = SETS.filter((s) => s.id !== 3);
    delete ZONES[3];
  });
  remove();
  await settle(12);
  check(
    'with unsaved edits the pane keeps the open edit (never clobbered)',
    !!q('.zs-head-fields') && q('.zs-side .zs-field input')?.value === 'Still editing' && zoneRows().length === 2,
    q('.zs-side .zs-field input')?.value,
  );
  unmounted();
}

// --- W. an external rewrite during an in-flight editor write still re-opens the pane ----
// The editor used to decide self-vs-external with a consume-once flag set around its own
// writes: an external announcement landing while one was in flight was taken for the pane's
// own event (whose event never comes when the write rejects), so the list refreshed while
// the pane kept retired zones and a Save would write them over the external change. The
// decision is content-based now: while the pane is clean, ANY announcement re-fetches the
// open set and adopts it only when its content differs — the writer's identity and the
// timing of a failing write no longer matter. The write here is a Use (SetActive): it never
// changes the pane's content, so the pane is clean throughout — a Save in flight would hold
// unsaved edits, which the ruling says never to clobber (section T).
console.log('W. an external rewrite lands while an editor write is in flight and still re-opens the pane');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const openZoneTitles = () => zoneRows().map((r) => r.querySelector('.bld-row-title-text')?.textContent.trim());
  check(
    'the open set lists its stored zones',
    JSON.stringify(openZoneTitles()) === JSON.stringify(['Hull']),
    JSON.stringify(openZoneTitles()),
  );
  // The Use write never settles on its own: the external rewrite announces while it is in
  // flight, and the write rejects afterwards — the sequence the flag mis-attributed.
  const useHandler = bindings.handlers.SetActiveZoneSet;
  let rejectUse;
  bindings.handlers.SetActiveZoneSet = () => new Promise((_, rej) => { rejectUse = rej; });
  click(actionBtn('Use'));
  const rewrite = announceWrite(() => {
    ZONES[2] = [zoneOf('External', 400)];
  });
  rewrite();
  await settle(12);
  check(
    'the clean pane re-opens to the external rewrite while its own write is still in flight',
    JSON.stringify(openZoneTitles()) === JSON.stringify(['External']),
    JSON.stringify(openZoneTitles()),
  );
  rejectUse(new Error('write refused'));
  await settle(8);
  check(
    'the failed write reports its error and leaves the rewritten content in place',
    !!q('[role="alert"]') && JSON.stringify(openZoneTitles()) === JSON.stringify(['External']),
    `alert=${!!q('[role="alert"]')} zones=${JSON.stringify(openZoneTitles())}`,
  );
  bindings.handlers.SetActiveZoneSet = useHandler;
  unmounted();
}

// --- X. two back-to-back saves keep the Saved notice and the selection ------------------
// The other side of the same flag: two rapid saves raced it — the first save's announcement
// consumed the flag the SECOND save had just set, so the second announcement arrived
// "unattributed" and re-opened the pane on its own content, wiping the Saved notice and
// resetting the selection (the exact side effect the flag existed to prevent). Nothing may
// re-open a pane whose content the announcement just confirmed unchanged: the notice and
// the selection survive both announcements.
console.log('X. two back-to-back saves keep the Saved notice and the selected zone');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  // Select the SECOND zone: a re-open resets the selection to the first one, so a reset
  // is observable in the DOM (aria-current), not just in the component's state.
  click(zoneRows()[1]);
  flushSync();
  const secondSelected = () => zoneRows()[1]?.getAttribute('aria-current') === 'true';
  check('the second zone starts selected', secondSelected());
  await setText(q('.zs-side .zs-field input'), 'Renamed zone');
  const saveBtn = editorButtonNamed('Save');
  // Both saves are driven inside one microtask chain: each write's announcement is a timer
  // the bridge delivers later, so the second save starts while the first announcement is
  // still in flight — the interleaving that broke the flag.
  click(saveBtn);
  await null;
  await null;
  await null; // save A landed; its announcement has NOT (timers have not run)
  const labelInput = q('.zs-side .zs-field input');
  labelInput.value = 'Renamed again';
  labelInput.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  flushSync();
  click(saveBtn);
  await null;
  await null;
  await null; // save B landed too; both announcements now reach the pane together
  await settle(12);
  check(
    'the Saved notice survives both announcements',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check(
    'the selected zone survives both announcements (no re-open on own content)',
    secondSelected(),
    JSON.stringify(zoneRows().map((r) => r.getAttribute('aria-current'))),
  );
  unmounted();
}

// --- Y. a user set's own save keeps the Saved notice and the selection ----------------
// The user-set half of the content comparison. A user zone is STORED under its label (the
// name = label rule), but the pane keeps the name it was opened with and the label field
// writes only `label`, so the just-saved content differed from the pane's own: the save's
// own announcement then re-opened the pane — content-based adoption has no writer to
// exempt — wiping the Saved notice and jumping the selection to the first zone. The save
// mirrors the stored form into the pane, so its own announcement compares equal. Two more
// shapes of the same root: a label typed with spaces (the store trims it, the pane keeps
// the raw keystrokes) and a set opened from a copy (CopyZoneSet keeps the source's zones
// as they are, so `name` can be the place key while `label` differs — every save of it
// re-opened it).
console.log('Y. a user set save keeps the Saved notice and the selected zone');
{
  fixtures();
  services.invalidate();
  // Two zones with name = label, the way a user set stores them.
  ZONES[2] = [zoneOf('Hull', 0), zoneOf('Second', 200)];
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const secondSelected = () => zoneRows()[1]?.getAttribute('aria-current') === 'true';
  click(zoneRows()[1]);
  flushSync();
  check('the second zone starts selected', secondSelected());
  await setText(q('.zs-side .zs-field input'), 'Renamed zone');
  click(editorButtonNamed('Save'));
  await settle(12);
  check(
    'the Saved notice survives the save of a renamed zone label',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check(
    'the selected zone survives the save (no re-open on the pane\'s own write)',
    secondSelected(),
    JSON.stringify(zoneRows().map((r) => r.getAttribute('aria-current'))),
  );
  unmounted();

  // The trimming trigger: withLabel trims the stored label, the pane keeps the raw
  // keystrokes — the same divergence on any origin, with the same lost notice and jump.
  fixtures();
  services.invalidate();
  ZONES[2] = [zoneOf('Hull', 0), zoneOf('Second', 200)];
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  click(zoneRows()[1]);
  flushSync();
  await setText(q('.zs-side .zs-field input'), '  Padded  ');
  click(editorButtonNamed('Save'));
  await settle(12);
  check(
    'a label typed with spaces is stored trimmed and the pane mirrors the stored form',
    q('.zs-side .zs-field input')?.value === 'Padded',
    JSON.stringify(q('.zs-side .zs-field input')?.value),
  );
  check(
    'the trimmed save keeps the Saved notice',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check(
    'the trimmed save keeps the selected zone',
    zoneRows()[1]?.getAttribute('aria-current') === 'true',
    JSON.stringify(zoneRows().map((r) => r.getAttribute('aria-current'))),
  );
  unmounted();

  // The copied-set shape: a user set can open with name != label (the place key the copy
  // carried), and any save of it re-opened the pane even without a rename.
  fixtures();
  services.invalidate();
  ZONES[2] = [{ name: 'place_key', label: 'Hull', polygon: square(0, 0), zMin: null, zMax: null }];
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  // A change that is not a label edit: the set must be dirty to be saveable at all.
  await commit(boundInput(0), '5');
  const copySave = editorButtonNamed('Save');
  check('the copied shape is saveable once anything changed', !!copySave && !copySave.disabled);
  click(copySave);
  await settle(12);
  check(
    'saving a set whose zones keep their place key keeps the Saved notice',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  unmounted();
}

// --- Z. Use never reports "Saved" over content this pane never saved --------------------
// Use writes the map's choice, not the pane's content. Its success message used to land
// unconditionally, so an announced rewrite adopted while the write was in flight
// (syncOpenSet clears the notice for whatever it re-opens) had "Saved" written back over
// it — for content the user never saved.
console.log('Z. a Use landing after an adopted rewrite reports no Saved notice');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const openTitles = () => zoneRows().map((r) => r.querySelector('.bld-row-title-text')?.textContent.trim());
  const useHandler = bindings.handlers.SetActiveZoneSet;
  let resolveUse;
  bindings.handlers.SetActiveZoneSet = () => new Promise((res) => { resolveUse = res; });
  click(actionBtn('Use'));
  const rewrite = announceWrite(() => {
    ZONES[2] = [zoneOf('External', 400)];
  });
  rewrite();
  await settle(12);
  check(
    'the clean pane re-opens to the rewrite while Use is still in flight',
    JSON.stringify(openTitles()) === JSON.stringify(['External']),
    JSON.stringify(openTitles()),
  );
  resolveUse(null);
  await settle(8);
  check(
    'the Use landing afterwards writes no Saved notice over the adopted content',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  bindings.handlers.SetActiveZoneSet = useHandler;
  unmounted();
}

// --- AA. an edit landing while a save is in flight survives it --------------------
// save() built its payload, awaited the write, then force-wrote the pane afterwards:
// it mirrored the payload back, took savedKey from that mirror, and rendered Saved —
// even when the pane had MOVED while the write was in flight. Two things move it: a
// human edit (the label field stays live while saving) and seedHeights, whose
// floorsFor fetch resolves whenever it likes. The mirror discarded the edit and the
// fresh savedKey read clean, so the work vanished with no dirty state left to re-save
// it — the pane said Saved over content the user's edit never reached. The
// continuation now takes the pane's content as it was when the payload was built and
// leaves the pane alone when it no longer holds exactly that.
console.log('AA. an edit landing while the save is in flight survives it (the pane stays dirty)');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  // A held save: the write runs when this section releases it, so its response lands
  // after the edits below — the way a slow Wails invoke interleaves with the pane.
  const realSave = bindings.handlers.SaveZoneSet;
  let releaseSave;
  bindings.handlers.SaveZoneSet = (set) =>
    new Promise((res, rej) => {
      releaseSave = () => Promise.resolve(realSave(set)).then(res, rej);
    });
  // A held floor read: the drawn zone's seedHeights waits on it, so its heights land
  // inside the save's await window instead of whenever the network feels like it.
  const realFetch = globalThis.fetch;
  let releaseFloors;
  globalThis.fetch = (url) =>
    String(url).includes('/api/elevation/')
      ? new Promise((res) => {
          releaseFloors = () => res({ ok: true, json: async () => ({ cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] }) });
        })
      : realFetch(url);
  const labelInput = () => q('.zs-side .zs-field input');
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  // Draw a zone: Add zone, three corners, right-click closes it. seedHeights starts
  // on the close and parks on the held floor read above.
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
  check('the drawn zone is in the list and selected', zoneRows().length === 2 && zoneRows()[1]?.getAttribute('aria-current') === 'true', JSON.stringify(zoneRows().map((r) => r.textContent.trim())));
  check('Save is enabled with the drawn zone', !!saveButton() && !saveButton().disabled);
  click(saveButton());
  await null;
  await null;
  check('the save is in flight (no response yet)', saveCalls.length === 0, `saves=${saveCalls.length}`);
  // Inside the await: the floor read completes (the seeded heights land on the pane)
  // and a label is typed.
  releaseFloors();
  await settle(4);
  check('the seeded heights landed on the pane while the save was in flight', boundInput(0).value === '-160', `bottom=${boundInput(0).value}`);
  await setText(labelInput(), 'Typed during save');
  // Now the save response lands, carrying the payload built BEFORE both edits.
  releaseSave();
  await settle(12);
  check(
    'the label typed during the save survives it',
    labelInput()?.value === 'Typed during save',
    JSON.stringify(labelInput()?.value),
  );
  check(
    'the heights seeded during the save survive it',
    boundInput(0).value === '-160' && boundInput(1).value === '-95',
    `bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  check('Save is still enabled (the pane is dirty, not absorbed into Saved)', !!saveButton() && !saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  check(
    'no Saved notice is drawn over content the save never stored',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check('the save itself ran once (the write is not swallowed)', saveCalls.length === 1, `saves=${saveCalls.length}`);
  // The surviving edit re-saves: a second Save stores the heights and the label. The
  // held handler is back to the scripted one first, so this save reaches the server.
  bindings.handlers.SaveZoneSet = realSave;
  click(saveButton());
  await settle(12);
  check(
    'a second save stores the edit that survived the first',
    saveCalls.length === 2 &&
      saveCalls[1].zones[1].label === 'Typed during save' &&
      saveCalls[1].zones[1].zMin === -160,
    JSON.stringify(saveCalls[1] && saveCalls[1].zones[1]),
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AB. a successful Use reports Saved --------------------------------------------
// Z pins the negative half (a Use landing over adopted content reports nothing). The
// positive half keeps the guard honest: an unconditional early return in useSet's
// continuation would pass Z while breaking the ordinary Use.
console.log('AB. a successful Use reports Saved');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  check('the set is not in use yet', !chipsOf(rowNamed('Mine')).includes(S.zoneEditor.chipInUse));
  click(actionBtn('Use'));
  await settle(12);
  check('the Use reached the server', setActiveCalls.length === 1 && setActiveCalls[0].id === 2, JSON.stringify(setActiveCalls));
  check(
    'the successful Use reports Saved',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  unmounted();
}

// --- AC. a cleared user-zone label is stored under the zone's name -----------------
// zoneProblem reads `label || name` (the name the radar and the list row show), but the
// payload sent a user zone's LABEL as its name: clear the label and the client check
// passes while ValidateZoneSet refuses "zone needs a label". The payload now sends the
// same name the check and the display use.
console.log('AC. a cleared user-zone label saves under the zone name');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  await setText(q('.zs-side .zs-field input'), '');
  check(
    'clearing the label leaves the client check satisfied (the zone keeps its name)',
    !!saveButton() && !saveButton().disabled && !q('.bld-valid .error'),
    `disabled=${saveButton()?.disabled} problem=${q('.bld-valid .error')?.textContent}`,
  );
  click(saveButton());
  await settle(12);
  check('the save ran', saveCalls.length === 1, `saves=${saveCalls.length}`);
  check(
    'the zone is stored under its name (what the client check and the row show)',
    saveCalls[0]?.zones[0]?.name === 'Hull' && saveCalls[0]?.zones[0]?.label === 'Hull',
    JSON.stringify(saveCalls[0] && saveCalls[0].zones[0]),
  );
  check(
    'the save reports Saved (the server accepts what the client allowed)',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  unmounted();
}

// --- AD. a save landing after a document switch writes nothing onto the new one --------
// save()'s continuation may only touch the pane while it still holds the payload's zone
// list (the `zones !== zonesBefore` guard): opening another set and New both replace it,
// so a response landing after a switch must leave the switched-to document alone
// entirely — no id, no name, no mirror, no notice — while the write itself still lands
// on the set it was built for. Without the guard the continuation stamps the SOURCE
// set's id onto whatever document is open (branch 2's partial application), so the
// switched-to pane stops reading as a new set and its next save would write into the
// source set.
console.log('AD. a save landing after a document switch writes nothing onto the new pane');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  await setText(q('.zs-side .zs-field input'), 'Held save label');
  const realSave = bindings.handlers.SaveZoneSet;
  let releaseSave;
  bindings.handlers.SaveZoneSet = (set) =>
    new Promise((res, rej) => {
      releaseSave = () => Promise.resolve(realSave(set)).then(res, rej);
    });
  click(qa('.bld-actions .btn.primary')[0]);
  await null;
  await null;
  check('the save is in flight (no response yet)', saveCalls.length === 0, `saves=${saveCalls.length}`);
  // Inside the await the pane moves to another document: another set, then New.
  // The pane holds an unsaved edit (and the save is still in flight), so the switch
  // asks first — section I owns the prompt's behaviour, this is just the confirm
  // that lets the switch happen. Once Dust Ext is adopted the pane is clean, so New
  // follows without asking.
  click(rowNamed('Dust Ext'));
  await settle(6);
  check('the switch asks first (the pane holds unsaved work while the save is in flight)', cfOpen(), `open=${cfOpen()} head=${q('.zs-head-fields input')?.value}`);
  click(cfBtn(S.zoneEditor.switchConfirmLabel));
  await settle(6);
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(6);
  check('New is open while the save is still in flight', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading, q('.bld-editor h2')?.textContent.trim());
  releaseSave();
  await settle(12);
  check(
    'the response writes no id onto the switched-to pane (it still reads as New)',
    q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading,
    q('.bld-editor h2')?.textContent.trim(),
  );
  check(
    'the response writes no name onto the switched-to pane',
    q('.zs-head-fields input')?.value === '',
    JSON.stringify(q('.zs-head-fields input')?.value),
  );
  check(
    'no Saved notice over a document this save does not describe',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check('the save ran once, on the set it was built for (the write is not swallowed)', saveCalls.length === 1 && saveCalls[0].id === 2, `saves=${JSON.stringify(saveCalls.map((c) => c.id))}`);
  bindings.handlers.SaveZoneSet = realSave;
  // The SOURCE set still holds the save: reopening it shows the stored label.
  click(rowNamed('Mine'));
  await settle(10);
  check(
    'reopening the source set shows the save that landed on it',
    q('.zs-side .zs-field input')?.value === 'Held save label',
    JSON.stringify(q('.zs-side .zs-field input')?.value),
  );
  check(
    'the stored payload carries the label typed before the save',
    saveCalls[0].zones[0].label === 'Held save label',
    JSON.stringify(saveCalls[0].zones[0]),
  );
  unmounted();
}

// --- AE. a new set takes its stored id when an edit lands mid-save --------------------
// The continuation applies the server's id to the pane when the content moved while the
// write was in flight (branch 2): without `id: out.id` the pane still reads id 0, its
// next save INSERTs a SECOND row, and the first stored set is orphaned. (The save stub
// stores a new set the way SaveUserZoneSet's INSERT does — until it did, every new-set
// save threw in the stub and this path could be neither tested nor exercised.)
console.log('AE. a new set takes its stored id across an edit landing mid-save');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  await setText(q('.zs-head-fields input'), 'Fresh set');
  // Draw a zone: Add zone, three corners, right-click closes it.
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
  check('the drawn zone is in the new set', zoneRows().length === 1, `zones=${zoneRows().length}`);
  const realSave = bindings.handlers.SaveZoneSet;
  let releaseSave;
  bindings.handlers.SaveZoneSet = (set) =>
    new Promise((res, rej) => {
      releaseSave = () => Promise.resolve(realSave(set)).then(res, rej);
    });
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  click(saveButton());
  await null;
  await null;
  check('the first save is in flight (no response yet)', saveCalls.length === 0, `saves=${saveCalls.length}`);
  // Inside the await a label is typed: the pane's content moves, its zone LIST does not
  // (the label writes onto the zone object in place) — the branch-2 shape.
  await setText(q('.zs-side .zs-field input'), 'Typed during save');
  releaseSave();
  await settle(12);
  const stored = SETS.find((s) => s.name === 'Fresh set');
  check('the first save stored the set', !!stored && saveCalls.length === 1 && saveCalls[0].id === 0, JSON.stringify({ stored: stored && stored.id, saves: saveCalls.map((c) => c.id) }));
  check(
    'the pane took the stored id (it reads as an edit of the stored set)',
    q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.editHeading,
    q('.bld-editor h2')?.textContent.trim(),
  );
  check(
    'the open pane IS the stored row (loaded.id === the id the save returned)',
    !!stored && !!rowNamed('Fresh set')?.parentElement.classList.contains('active'),
    JSON.stringify({ stored: stored && stored.id, rows: rows().length }),
  );
  check(
    'exactly one stored set and one list row carry the new name (no duplicate)',
    SETS.filter((s) => s.name === 'Fresh set').length === 1 &&
      rows().filter((b) => b.querySelector('.bld-row-title-text')?.textContent.trim() === 'Fresh set').length === 1,
    JSON.stringify({ sets: SETS.filter((s) => s.name === 'Fresh set').length, rows: rows().length }),
  );
  check(
    'no Saved notice over content the save never stored',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  bindings.handlers.SaveZoneSet = realSave;
  click(saveButton());
  await settle(12);
  check(
    'the second save UPDATES the stored set (same id, no second row)',
    saveCalls.length === 2 && !!stored && saveCalls[1].id === stored.id &&
      SETS.filter((s) => s.name === 'Fresh set').length === 1,
    JSON.stringify({ saves: saveCalls.map((c) => c.id), stored: stored && stored.id, sets: SETS.filter((s) => s.name === 'Fresh set').length }),
  );
  check(
    'the second save reports Saved',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  unmounted();
}

// --- AF. heights seeded AFTER the save response land on the mirrored pane -------------
// The mirror applies the payload onto the zones the pane already holds IN PLACE instead
// of replacing the list: a seedHeights still in flight when the response lands holds the
// object it started on, so its `zones[i] !== z` guard does not fire and the heights
// survive onto the pane the mirror had just read clean. An array replacement
// (`zones = payload.zones.map(...)`) makes that guard bail and the heights vanish over
// a clean pane — the second seedHeights ordering (heights landing after the response).
// AA releases the floors BEFORE the response, so its heights case takes branch 2 and
// never reaches the mirror; this section releases the response first.
console.log('AF. heights seeded after the save response land on the mirrored pane');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const realSave = bindings.handlers.SaveZoneSet;
  let releaseSave;
  bindings.handlers.SaveZoneSet = (set) =>
    new Promise((res, rej) => {
      releaseSave = () => Promise.resolve(realSave(set)).then(res, rej);
    });
  const realFetch = globalThis.fetch;
  let releaseFloors;
  globalThis.fetch = (url) =>
    String(url).includes('/api/elevation/')
      ? new Promise((res) => {
          releaseFloors = () => res({ ok: true, json: async () => ({ cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] }) });
        })
      : realFetch(url);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  // Draw a zone: its seedHeights parks on the held floor read below.
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
  check('the drawn zone is in the list and its floor read is in flight', zoneRows().length === 2 && !!releaseFloors, `zones=${zoneRows().length} floorsHeld=${!!releaseFloors}`);
  click(saveButton());
  await null;
  await null;
  check('the save is in flight (no response yet)', saveCalls.length === 0, `saves=${saveCalls.length}`);
  // The RESPONSE lands first: nothing else moved, so the continuation mirrors in place
  // and reads the pane clean — while the heights are still in flight.
  releaseSave();
  await settle(12);
  check(
    'the save reports Saved with nothing else moved (the mirror ran)',
    q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved && !!saveButton() && saveButton().disabled,
    JSON.stringify({ status: q('[role="status"]')?.textContent, disabled: saveButton()?.disabled }),
  );
  // Now the floors land: seedHeights resumes on the zone object the mirror kept.
  releaseFloors();
  await settle(8);
  check(
    'the heights seeded after the response land on the pane',
    boundInput(0).value === '-160' && boundInput(1).value === '-95',
    `bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  check('Save is enabled again (the heights are not absorbed into Saved)', !!saveButton() && !saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  check(
    'no Saved notice over heights the save never stored',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  bindings.handlers.SaveZoneSet = realSave;
  click(saveButton());
  await settle(12);
  check(
    'a second save stores the heights',
    saveCalls.length === 2 && saveCalls[1].zones[1].zMin === -160 && saveCalls[1].zones[1].zMax === -95,
    JSON.stringify(saveCalls[1] && saveCalls[1].zones[1]),
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AG. a rejected save leaves the pane exactly as it was ----------------------------
// The continuation runs only on a RESPONSE: a failed write keeps the pane dirty (its
// savedKey untouched, Save re-enabled), stamps no id onto a new set, and reports the
// error. Force-writing the mirror and "Saved" over the failure (a continuation moved
// into `finally`) would absorb the edit the user must re-save — the exact U-7a loss the
// snapshot guard exists to prevent, re-entering through the failure path.
console.log('AG. a rejected save keeps the pane dirty and writes nothing');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  await setText(q('.zs-head-fields input'), 'Refused set');
  const realSave = bindings.handlers.SaveZoneSet;
  let rejectSave;
  bindings.handlers.SaveZoneSet = (set) => {
    // The invoke reached the server; the write itself is refused (zoneservice.go's error).
    saveCalls.push(set);
    return new Promise((_, rej) => {
      rejectSave = () => rej(new Error('save refused'));
    });
  };
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  click(saveButton());
  await null;
  await null;
  check('the save reached the server and is awaiting its verdict', saveCalls.length === 1 && saveCalls[0].id === 0, `saves=${JSON.stringify(saveCalls.map((c) => c.id))}`);
  rejectSave();
  await settle(8);
  check(
    'the error line reports the failed save',
    !!q('[role="alert"]') && q('[role="alert"]').textContent.includes('Could not save: save refused'),
    JSON.stringify(q('[role="alert"]')?.textContent),
  );
  check('the pane stays dirty (Save is enabled again)', !!saveButton() && !saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  check(
    'no Saved notice over a save that failed',
    q('[role="status"]')?.textContent.trim() !== S.zoneEditor.saved,
    JSON.stringify(q('[role="status"]')?.textContent),
  );
  check(
    'no id was written onto the new set (it still reads as New)',
    q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.newHeading,
    q('.bld-editor h2')?.textContent.trim(),
  );
  bindings.handlers.SaveZoneSet = realSave;
  click(saveButton());
  await settle(12);
  check(
    'a second save succeeds and reports Saved',
    saveCalls.length === 2 && saveCalls[1].id === 0 && q('[role="status"]')?.textContent.trim() === S.zoneEditor.saved,
    JSON.stringify({ saves: saveCalls.map((c) => c.id), status: q('[role="status"]')?.textContent }),
  );
  unmounted();
}

// --- AH. a saved set keeps its map (even with every zone deleted) ---------------------
// The owner's rule: only an UNsaved set takes a map — once saved, a set is on that map
// forever. What this section used to pin was the opposite flow: a stored set with NO
// zones offered an enabled picker, moved its map and saved the move. That flow is gone
// (the store still ACCEPTS such a move — its guard fires only for a set with zones — but
// the pane no longer offers it), and deleting every zone does NOT re-open the picker:
// the owner's snag was "delete all zones, switch maps, hand-craft new zones, save" —
// the zones would then belong to a map the set never was.
console.log('AH. a saved set keeps its map even after every zone is deleted');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine')); // a stored user set, opened with its hull zone selected
  await settle(10);
  check('a stored set opens with its map picker disabled', !!q('.zs-map-ctl') && q('.zs-map-ctl').disabled === true, `sel=${!!q('.zs-map-ctl')} disabled=${q('.zs-map-ctl')?.disabled}`);
  // Delete the only zone: the set is now zone-less, which used to re-enable the picker.
  const zoneDelBtn = () => qa('.zs-row-actions button').find((b) => b.textContent.includes(S.zoneEditor.zoneButton));
  click(zoneDelBtn());
  await settle(4);
  check('with every zone deleted the picker stays disabled', zoneRows().length === 0 && q('.zs-map-ctl')?.disabled === true, `zones=${zoneRows().length} disabled=${q('.zs-map-ctl')?.disabled}`);
  // A programmatic move is inert — the handler's own mapEditable guard, as AJ pins it.
  const sel = q('.zs-map-ctl');
  sel.value = 'de_dust2';
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(4);
  check('the move attempt is inert (the pane keeps the set\'s own map)', q('.zs-map-ctl option')?.value === 'de_mirage', `option=${q('.zs-map-ctl option')?.value}`);
  // Deleting a zone is an edit; the save that stores it carries the SAME map.
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check(
    'the save stores the deletion on the set\'s own map',
    saveCalls.length === 1 && saveCalls[0].map === 'de_mirage' && saveCalls[0].zones.length === 0,
    JSON.stringify(saveCalls.map((c) => ({ map: c.map, zones: c.zones.length }))),
  );
  unmounted();
}

// --- AI. a layer switch during the floor read does not re-seed from the other band ----
// seedHeights guards the DOCUMENT (`zones[i] !== z`) but read `band` after its await: the
// floor read is a real HTTP GET and the layer buttons never gate it, so a layer switch
// inside the read re-seeds the drawn zone from the band that took over. The seed belongs
// to the band the zone was DRAWN under; when the layer moved the seed bails, so the zone
// keeps no heights from a foreign band, stays in shownZones and keeps its selection. The
// control case (the read resolving with the layer unchanged) keeps the guard honest: the
// ordinary seed from the band's own floor still lands.
console.log('AI. a layer switch during the floor read does not re-seed from the other band');
{
  // The three-layer pack from N (Upper [300,500), Lower [-1000,-500), Roof [600,800)) and
  // a two-band floor payload: one learned floor per band (-800 in Lower, 400 in Upper), so
  // the two bands seed visibly different heights. The elevation read is held until this
  // section releases it — the window the layer switch lands in.
  const realFetch = globalThis.fetch;
  let releaseFloors;
  globalThis.fetch = (url) =>
    String(url).includes('de_mirage/meta.json')
      ? {
          ok: true,
          json: async () => ({
            transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
            radar: { width: 1024, height: 1024 },
            layers: [
              { id: 'upper', name: 'Upper', z_min: 300, z_max: 500 },
              { id: 'lower', name: 'Lower', z_min: -1000, z_max: -500 },
              { id: 'roof', name: 'Roof', z_min: 600, z_max: 800 },
            ],
          }),
        }
      : String(url).includes('/api/elevation/')
        ? new Promise((res) => {
            releaseFloors = () => res({ ok: true, json: async () => ({ cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-800, 400]]] }) });
          })
        : realFetch(url);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  // Add zone, three corners, right-click closes it: seedHeights starts on the close and
  // parks on the held elevation read above (AA's drawing recipe).
  const drawZone = async () => {
    click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
    await settle(4);
    const canvasEl = q('canvas.zs-canvas');
    canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
    const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
    at(100, 100);
    at(200, 100);
    at(200, 200);
    flushSync();
    canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
    await settle(4);
  };

  // Control: the read resolves with the layer unchanged. The zone seeds from its own
  // band's floor (400, the Upper-band floor of the payload) and stays listed and selected.
  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawZone();
  check('the drawn zone is in the list and its floor read is in flight', zoneRows().length === 1 && !!releaseFloors, `zones=${zoneRows().length} floorsHeld=${!!releaseFloors}`);
  releaseFloors();
  await settle(8);
  check(
    'with the layer unchanged the zone seeds from its own band\'s floor',
    boundInput(0).value === '400' && boundInput(1).value === '465',
    `bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  check(
    'the seeded zone stays in the band\'s list and selected',
    zoneRows().length === 1 && zoneRows()[0]?.getAttribute('aria-current') === 'true',
    JSON.stringify(zoneRows().map((r) => r.getAttribute('aria-current'))),
  );
  unmounted();

  // The window: the read is in flight, the layer moves, the read resolves.
  releaseFloors = undefined;
  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawZone();
  check('the drawn zone is in the list and its floor read is in flight', zoneRows().length === 1 && !!releaseFloors, `zones=${zoneRows().length} floorsHeld=${!!releaseFloors}`);
  click(layerBtn('Roof'));
  await settle(4);
  check('the layer moved while the floor read was in flight', !!layerBtn('Roof')?.classList.contains('primary'));
  releaseFloors();
  await settle(8);
  check(
    'the zone stays in the layer list (its heights were not re-seeded from another band)',
    zoneRows().length === 1,
    `zones=${zoneRows().length}`,
  );
  check(
    'the selection is not cleared by the seed landing',
    zoneRows()[0]?.getAttribute('aria-current') === 'true',
    JSON.stringify(zoneRows().map((r) => r.getAttribute('aria-current'))),
  );
  const bottom = boundInput(0);
  const top = boundInput(1);
  check(
    'the height fields hold no floor from the band that took over',
    !!bottom && !!top && bottom.value === '' && top.value === '',
    `bottom=${bottom && bottom.value} top=${top && top.value}`,
  );
  click(layerBtn('Upper'));
  await settle(6);
  check(
    'back on the drawn layer the zone is still listed and selected',
    zoneRows().length === 1 && zoneRows()[0]?.getAttribute('aria-current') === 'true',
    JSON.stringify(zoneRows().map((r) => r.textContent.trim())),
  );
  // The document itself: a foreign floor would be stored by the next save.
  click(saveButton());
  await settle(12);
  check(
    'the save stores no floor from the other band (the seed bailed)',
    saveCalls.length === 1 && saveCalls[0].zones[0].zMin === null && saveCalls[0].zones[0].zMax === null,
    JSON.stringify(saveCalls[0] && saveCalls[0].zones[0]),
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AJ. a new set's zones pin its map (the picker locks) ---------------------------
// The store keeps a set on its map once it has zones ("they are drawn for that map",
// zoneset_store.go's UPDATE refusal) and the manual says "Pick the map before you draw".
// A NEW set kept the picker for itself regardless of zones, so drawing on one map and
// then switching the header stored polygons authored in the OLD map's world coordinates
// under the new map — rendered in the wrong place on the new map's radar, heights seeded
// from the old map's floor doc, event_zones/heatmap attribution resolving against them —
// and nothing says so. The picker locks the moment the first zone exists (the store's own
// criterion), and the save carries the map the zones were drawn on.
console.log('AJ. a new set keeps the map its zones were drawn on');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  const drawnMap = q('.zs-map-ctl')?.value; // the map New opened on — where the zones will be drawn
  await setText(q('.zs-head-fields input'), 'Drawn map set');
  check('a new set offers an enabled map picker before any zone', !!q('.zs-map-ctl') && !q('.zs-map-ctl').disabled, `sel=${!!q('.zs-map-ctl')} disabled=${q('.zs-map-ctl')?.disabled}`);
  // Draw a zone: Add zone, three corners, right-click closes it (section AE's block).
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
  check('the drawn zone is in the new set', zoneRows().length === 1, `zones=${zoneRows().length}`);
  check('the map picker locks once the set has a zone', !!q('.zs-map-ctl') && q('.zs-map-ctl').disabled === true, `disabled=${q('.zs-map-ctl')?.disabled}`);
  // The switch attempt is inert: changeMap's guard is the same mapEditable as the
  // disabled attribute (a programmatic change event reaches the handler regardless of
  // the disabled state). The other map is the one the switch would have to take.
  const otherMap = drawnMap === 'de_mirage' ? 'de_dust2' : 'de_mirage';
  const sel = q('.zs-map-ctl');
  sel.value = otherMap;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(4);
  check('the switch attempt is inert (the select does not move off the drawn map)', q('.zs-map-ctl')?.value !== otherMap, `select=${JSON.stringify(q('.zs-map-ctl')?.value)} drawn=${drawnMap}`);
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check('the save carries the map the zones were drawn on', saveCalls.length === 1 && saveCalls[0].map === drawnMap, JSON.stringify({ drawn: drawnMap, saved: saveCalls.map((c) => c.map) }));
  unmounted();
}

// --- AJ2. an open DRAFT pins the map too (authoring starts at the first vertex) --------
// mapEditable measures COMMITTED zones, but authoring starts at Add zone: with the picker
// still enabled a draft could change the header select, and closing the draft then stored
// polygons in the OLD map's world coordinates under the NEW map — the exact corruption AJ's
// lock exists to prevent, through the INSERT path, which checks no geometry at all
// (ValidateZoneSet only requires a defuse map name and a finite, area'd polygon, both true
// of old-map coordinates). The window case: three clicks with the draft still OPEN (not
// closed), the switch attempt, then the close and the save.
console.log('AJ2. an open draft keeps the map picker locked');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  const drawnMap = q('.zs-map-ctl')?.value;
  await setText(q('.zs-head-fields input'), 'Draft map set');
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  // The discriminating state: addMode with an EMPTY draft — the window between this click
  // and the first vertex, where a draft-length formula would still read 0.
  check(
    'the map picker locks at the Add-zone click, before the first vertex',
    q('.zs-map-ctl')?.disabled === true && zoneRows().length === 0 && !!q('.zs-draw-hint'),
    `disabled=${q('.zs-map-ctl')?.disabled} zones=${zoneRows().length} hint=${!!q('.zs-draw-hint')}`,
  );
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  check('the draft is open with three vertices and no zone committed yet', !!q('.zs-draw-hint') && zoneRows().length === 0, `hint=${!!q('.zs-draw-hint')} zones=${zoneRows().length}`);
  check('the map picker is locked while the draft is open', !!q('.zs-map-ctl') && q('.zs-map-ctl').disabled === true, `disabled=${q('.zs-map-ctl')?.disabled}`);
  const otherMap = drawnMap === 'de_mirage' ? 'de_dust2' : 'de_mirage';
  const sel = q('.zs-map-ctl');
  sel.value = otherMap;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(4);
  check(
    'the switch attempt is inert while the draft is open (the pane keeps the drawn map)',
    q('.zs-map-ctl')?.value !== otherMap && q('.zs-map-ctl option')?.value === drawnMap,
    `select=${JSON.stringify(q('.zs-map-ctl')?.value)} option=${JSON.stringify(q('.zs-map-ctl option')?.value)} drawn=${drawnMap}`,
  );
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
  check('the draft closes into the set', zoneRows().length === 1, `zones=${zoneRows().length}`);
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check('the save carries the map the draft was drawn on', saveCalls.length === 1 && saveCalls[0].map === drawnMap, JSON.stringify({ drawn: drawnMap, saved: saveCalls.map((c) => c.map) }));
  unmounted();
}

// --- AK. a clean new-set save stores the returned id --------------------------------
// The ordinary new-set save takes branch 3 (nothing moved during the write), and its
// `id: out.id` is the same duplicate-insert guard section AE pins for branch 2: without
// it the pane keeps id 0 after the save — it still reads "New", no list row highlights,
// Save disabled once the mirror lands — so the next save sends `id: 0` and INSERTs a
// SECOND row, orphaning the first. (Section AE lands an edit mid-save; this is the plain
// New → name → Save path every new set actually takes.)
console.log('AK. a clean new-set save opens the stored set for editing');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  await setText(q('.zs-head-fields input'), 'Plain set');
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  click(saveButton());
  await settle(12);
  const stored = SETS.find((s) => s.name === 'Plain set');
  check('the first save stored the set', saveCalls.length === 1 && saveCalls[0].id === 0 && !!stored, JSON.stringify({ saves: saveCalls.map((c) => c.id), stored: stored && stored.id }));
  check('the pane reads as an edit of the stored set (heading)', q('.bld-editor h2')?.textContent.trim() === S.zoneEditor.editHeading, q('.bld-editor h2')?.textContent.trim());
  check('the open pane IS the stored row (loaded.id === the id the save returned)', !!stored && !!rowNamed('Plain set')?.parentElement.classList.contains('active'), JSON.stringify({ stored: stored && stored.id, rows: rows().length }));
  check('Save is disabled once the pane reads clean', !!saveButton() && saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  await setText(q('.zs-head-fields input'), 'Plain set renamed');
  check('the rename re-enables Save', !!saveButton() && !saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  click(saveButton());
  await settle(12);
  check(
    'the second save UPDATES the stored set (same id, no second row)',
    saveCalls.length === 2 && !!stored && saveCalls[1].id === stored.id &&
      SETS.filter((s) => s.name === 'Plain set renamed').length === 1 &&
      rows().filter((b) => b.querySelector('.bld-row-title-text')?.textContent.trim() === 'Plain set renamed').length === 1,
    JSON.stringify({ saves: saveCalls.map((c) => c.id), stored: stored && stored.id, plainSets: SETS.filter((s) => s.name.startsWith('Plain set')).length }),
  );
  unmounted();
}

// --- AL. every drawn zone reads the floor document fresh (there is no cache) -----------
// The zones audit's floor-document finding (2026-12-11): floorsFor USED to cache the map's floor document by
// map name and drop it on a library/assets change, and that was wrong twice over.
//   * The document's sources are TWO: the <map>.floors file (whose writer, extraction,
//     announces) and the floor_spots rows the background floor scan keeps writing — and
//     those writes announce NOTHING. The import kicks the scan and emits
//     spectra:library-changed BEFORE it, so for a multi-match import the scan (which
//     waits for imports to go idle) writes strictly AFTER the final library event; the
//     boot pass and the post-extraction kick fire no event at all. A cache dropped on
//     an event therefore served a MID-SCAN document for the rest of the visit, and a
//     zone drawn in that window STORED the wrong default heights.
//   * So the cache is GONE: every draw reads the current document by construction, and
//     the unannounced-writer class disappears instead of being chased writer by writer.
// The FIRST read below is ordinary; the discriminating one is the SECOND draw with NO
// event in between — restoring the per-map cache is exactly what fails it (the cached
// short-circuit serves the stored document and floorReads never moves).
console.log('AL. every drawn zone reads the floor document fresh (no cache across draws)');
{
  const realFetch = globalThis.fetch;
  const P1 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] };
  const P2 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-400]]] };
  let payload = P1;
  let floorReads = 0;
  const releases = [];
  globalThis.fetch = (url) =>
    String(url).includes('de_mirage/meta.json')
      ? {
          ok: true,
          json: async () => ({ transform: { pos_x: -2048, pos_y: 2048, scale: 4 }, radar: { width: 1024, height: 1024 } }),
        }
      : String(url).includes('/api/elevation/')
        ? new Promise((res) => {
            floorReads++;
            releases.push(() => res({ ok: true, json: async () => payload }));
          })
        : realFetch(url);

  const drawZone = async () => {
    click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
    await settle(4);
    const canvasEl = q('canvas.zs-canvas');
    canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
    const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
    at(100, 100);
    at(200, 100);
    at(200, 200);
    flushSync();
    canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
    await settle(4);
  };

  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawZone();
  check('the first draw reads the floor document', floorReads === 1 && zoneRows().length === 1, `reads=${floorReads} zones=${zoneRows().length}`);
  releases.shift()();
  await settle(8);
  check('the first draw seeds from the document it read', boundInput(0).value === '-160' && boundInput(1).value === '-95', `bottom=${boundInput(0).value} top=${boundInput(1).value}`);

  // THE pin: a second draw with NO event in between. Nothing dropped a cache here —
  // there is none — so the read must happen anyway (floorReads 1 → 2). With the old
  // per-map cache restored this check is the one that fails: the short-circuit serves
  // the stored document and the count stays at 1.
  await drawZone();
  check('the second draw with no event still reads the floor document', floorReads === 2, `reads=${floorReads}`);
  releases.shift()?.();
  await settle(8);
  check(
    'the unchanged document seeds the second draw identically (the control)',
    zoneRows().length === 2 && boundInput(0).value === '-160' && boundInput(1).value === '-95',
    `zones=${zoneRows().length} bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );

  // The library changes under the pane: the import's floor scan has grown the spot set,
  // so the document served for the map is now richer. The pane re-reads maps and sets on
  // it — and the next draw reads the GROWN document (the scan's growth is picked up
  // whether or not any event announced it).
  services.invalidate();
  fire('spectra:library-changed');
  await settle(8);

  await drawZone();
  check('the draw after the change reads the floor document again', floorReads === 3, `reads=${floorReads}`);
  payload = P2;
  if (releases.length) releases.shift()();
  await settle(8);
  check(
    'the draw after the change seeds from the document served after it',
    zoneRows().length === 3 && boundInput(0).value === '-400' && boundInput(1).value === '-335',
    `zones=${zoneRows().length} bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AM. a library change landing INSIDE an in-flight floor read ---------------------
// The old floor CACHE is gone (AL records why: its sources are announced inconsistently
// and the drop fired BEFORE the scan's writes), so the re-cache hazard this section was
// written for cannot exist any more. What remains real is the ordering the cache used to
// poison: a read in flight when the change lands answers with the document served BEFORE
// it, and the pane must not draw its future from that answer — the held read resolves
// with the pre-change document, the change bumps floorGen (seedHeights bails on it, AW),
// and the NEXT draw reads and seeds the post-change document. floorGen is the only
// machinery left here: there is no cache for a superseded read to have retired into.
const drawDraftZone = async () => {
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const at = (x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  at(100, 100);
  at(200, 100);
  at(200, 200);
  flushSync();
  canvasEl.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 150, clientY: 150 }));
  await settle(4);
};

console.log('AM. a library change landing inside the floor read leaves the next draw reading fresh');
{
  const realFetch = globalThis.fetch;
  const P1 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] };
  const P2 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-400]]] };
  let payload = P1;
  let floorReads = 0;
  const releases = [];
  globalThis.fetch = (url) =>
    String(url).includes('de_mirage/meta.json')
      ? { ok: true, json: async () => ({ transform: { pos_x: -2048, pos_y: 2048, scale: 4 }, radar: { width: 1024, height: 1024 } }) }
      : String(url).includes('/api/elevation/')
        ? new Promise((res) => {
            floorReads++;
            // The document THIS read was served, captured when the read started: the
            // pre-invalidation document, whatever the payload says by release time.
            const doc = payload;
            releases.push(() => res({ ok: true, json: async () => doc }));
          })
        : realFetch(url);

  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawDraftZone();
  check("the draw's floor read is held in flight", floorReads === 1 && releases.length === 1, `reads=${floorReads} held=${releases.length}`);
  // The change lands INSIDE that read, then the payload moves on and the held read
  // resolves with the document it was served (the pre-change one).
  fire('spectra:library-changed');
  await settle(4);
  payload = P2;
  releases.shift()();
  await settle(8);
  await drawDraftZone();
  check('the second draw reads the floor document again (the superseded read stored nothing)', floorReads === 2, `reads=${floorReads}`);
  if (releases.length) releases.shift()();
  await settle(8);
  check(
    'the second draw seeds from the document served after the change',
    zoneRows().length === 2 && boundInput(0).value === '-400' && boundInput(1).value === '-335',
    `zones=${zoneRows().length} bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AN. a FAILED floor read leaves the zone unseeded and is never remembered ---------
// fetchFloorPayload is fail-soft (null on a 404/503/500 or a network error), and the old
// floor cache used to commit that null with floorDocMap = m: the failure read as fresh, so
// no retry until an unrelated event, and seedHeights computed floorCandidates(null) → []
// → no bounds, silently. With the cache gone (AL) a failure cannot be stored at all: the
// draw stays unseeded and the next draw reads again — exactly what these checks pin.
console.log('AN. a failed floor read is not stored: the zone stays unseeded and the next draw reads again');
{
  const realFetch = globalThis.fetch;
  let floorReads = 0;
  globalThis.fetch = (url) =>
    String(url).includes('de_mirage/meta.json')
      ? { ok: true, json: async () => ({ transform: { pos_x: -2048, pos_y: 2048, scale: 4 }, radar: { width: 1024, height: 1024 } }) }
      : String(url).includes('/api/elevation/')
        ? new Promise((res) => {
            floorReads++;
            // The first read answers 503 (the endpoint has no document for the map yet);
            // from the second read on it serves one.
            if (floorReads === 1) res({ ok: false, status: 503, json: async () => null });
            else res({ ok: true, json: async () => ({ cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] }) });
          })
        : realFetch(url);

  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawDraftZone();
  await settle(6);
  check('the first draw reads the failure and stays unseeded', floorReads === 1 && zoneRows().length === 1 && boundInput(0).value === '', `reads=${floorReads} bottom=${boundInput(0).value}`);
  await drawDraftZone();
  check('the second draw reads again (a failure is never stored as a document)', floorReads === 2, `reads=${floorReads}`);
  await settle(6);
  check(
    'the second draw seeds from the document the endpoint then served',
    zoneRows().length === 2 && boundInput(0).value === '-160' && boundInput(1).value === '-95',
    `zones=${zoneRows().length} bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AO. an extraction reloads the pack the pane could not load before ---------------
// The pack effect read `map` alone, so pack and radarImg were only ever "left alone" by a
// change: a map with no pack yet (both meta.json sources 404 — every map outside the
// bundled ones, until extraction) stayed on the world grid with the no-radar note
// FOREVER, even after the extraction that created the pack fired onAssetsChanged; and a
// re-extraction that moved pos_x/pos_y/scale or the layers left this pane mapping clicks
// through the old transform. packTick is bumped by the assets listener alone, so the
// effect re-runs — one bounded meta.json read per event.
console.log('AO. an extraction reloads the pack the pane could not load before');
{
  const realFetch = globalThis.fetch;
  const prevGetContext = dom.window.HTMLCanvasElement.prototype.getContext;
  let metaReads = 0;
  let packed = false; // neither source has this map yet — the pre-extraction state
  let grids = 0;
  dom.window.HTMLCanvasElement.prototype.getContext = () =>
    new Proxy(
      {},
      {
        get: (t, k) =>
          k in t
            ? t[k]
            : k === 'measureText'
              ? () => ({ width: 0 })
              : (...a) => {
                  if (k === 'fillRect') grids++;
                },
        set: (t, k, v) => ((t[k] = v), true),
      },
    );
  globalThis.fetch = (url) => {
    const s = String(url);
    if (s.includes('meta.json')) {
      metaReads++;
      return Promise.resolve(
        packed
          ? {
              ok: true,
              json: async () => ({
                transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
                radar: { width: 1024, height: 1024 },
                layers: [
                  { id: 'upper', name: 'Upper', z_min: 300, z_max: 500 },
                  { id: 'lower', name: 'Lower', z_min: -1000, z_max: -500 },
                  { id: 'roof', name: 'Roof', z_min: 600, z_max: 800 },
                ],
              }),
            }
          : { ok: false, json: async () => null },
      );
    }
    if (s.includes('/api/elevation/')) return Promise.resolve({ ok: false, json: async () => null });
    return realFetch(url);
  };
  const realExtract = bindings.handlers.ExtractAll;
  bindings.handlers.ExtractAll = () => ({ cs2Dir: '', steps: [] });
  const noRadar = () => qa('.bld-editor p.muted').some((p) => p.textContent.trim() === S.zoneEditor.noRadar);

  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  check('with no pack the pane says so (the no-radar note)', noRadar(), JSON.stringify(qa('.bld-editor p.muted').map((p) => p.textContent.trim())));
  check('with no pack the pane draws the world grid', grids > 0, `grid fills=${grids}`);
  const readsBefore = metaReads;
  packed = true; // the extraction just produced the pack for this map
  await services.extractAll('');
  await settle(12);
  // One more round: the first source now ANSWERS, so the reload stops there (before the
  // extraction both sources were tried, hence two reads).
  check('the extraction re-read the pack (a second meta.json round)', metaReads === readsBefore + 1, `reads ${readsBefore} -> ${metaReads}`);
  check(
    'the pane loads the pack it could not load before (layers, no note)',
    qa('.zs-layers button').length === 3 && !noRadar(),
    `layers=${qa('.zs-layers button').length} note=${noRadar()}`,
  );
  bindings.handlers.ExtractAll = realExtract;
  globalThis.fetch = realFetch;
  dom.window.HTMLCanvasElement.prototype.getContext = prevGetContext;
  unmounted();
}

// --- AP. a vertex drag converts a game-hull zone (the pane's primary workflow) -------
// touchZone dropped planes/centroid WITHOUT storing the shown span, and it runs from
// vertex dragging — so after a one-pixel drag of an extracted hull zone the displayed
// Bottom/Top cleared, the save carried no z bounds, and in the band filter the zone
// flipped from volume+centroid banding to cz === null (kept on EVERY floor layer). setBound
// stores the span first; every edit path goes through that one helper now.
console.log('AP. dragging a hull zone\'s corner keeps its height span');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  check('the hull zone shows its span before the drag', boundInput(0).value === '100' && boundInput(1).value === '200', `bottom=${boundInput(0).value} top=${boundInput(1).value}`);
  click(zoneRows()[0]);
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  // No pack for this map: the plain world grid (4 units per pixel, origin (-2048, 2048))
  // puts the hull's first corner (0, 0) at canvas (512, 512).
  const pointer = (type, x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: x, clientY: y }));
  pointer('pointerdown', 512, 512);
  pointer('pointermove', 600, 512);
  pointer('pointerup', 600, 512);
  await settle(4);
  check('Bottom and Top keep the hull span after the drag', boundInput(0).value === '100' && boundInput(1).value === '200', `bottom=${boundInput(0).value} top=${boundInput(1).value}`);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  check('the drag made the set dirty', !!saveButton() && !saveButton().disabled, `save=${!!saveButton()} disabled=${saveButton()?.disabled}`);
  click(saveButton());
  await settle(12);
  const saved = saveCalls[saveCalls.length - 1];
  check(
    'the save carries zMin 100, zMax 200 with the hull dropped, and the moved corner',
    !!saved &&
      saved.zones[0].zMin === 100 &&
      saved.zones[0].zMax === 200 &&
      !saved.zones[0].planes &&
      !saved.zones[0].centroid &&
      saved.zones[0].polygon[0][0] === 352,
    JSON.stringify(saved && saved.zones[0]),
  );
  unmounted();
}

// --- AQ. a Corner delete converts a game-hull zone too -------------------------------
// The second edit path touchZone runs from (deleteCorner), with the same rule: the first
// edit stores the span and drops the hull. The Corner button itself had no harness
// coverage at all — the pick that arms it (a pointerdown on a vertex) and the delete are
// both pinned here.
console.log('AQ. deleting a corner keeps the hull zone\'s height span');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  click(zoneRows()[0]);
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const pointer = (type, x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: x, clientY: y }));
  // Pick the corner without moving it: vIndex arms the Corner button, the pointerup
  // releases the drag.
  pointer('pointerdown', 512, 512);
  pointer('pointerup', 512, 512);
  await settle(4);
  const cornerBtn = qa('.zs-row-actions button').find((b) => b.textContent.includes(S.zoneEditor.cornerButton));
  check('the picked corner arms the Corner delete', !!cornerBtn && !cornerBtn.disabled, cornerBtn ? `disabled=${cornerBtn.disabled}` : 'absent');
  click(cornerBtn);
  await settle(4);
  check(
    'the corner is gone (four corners become three)',
    zoneRows()[0]?.querySelector('.bld-row-sub')?.textContent.trim() === S.fill(S.zoneEditor.cornerCount, { n: 3 }),
    zoneRows()[0]?.querySelector('.bld-row-sub')?.textContent.trim(),
  );
  check('Bottom and Top keep the hull span after the Corner delete', boundInput(0).value === '100' && boundInput(1).value === '200', `bottom=${boundInput(0).value} top=${boundInput(1).value}`);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  click(saveButton());
  await settle(12);
  const saved = saveCalls[saveCalls.length - 1];
  check(
    'the save carries zMin 100, zMax 200 with the hull dropped and three corners',
    !!saved && saved.zones[0].zMin === 100 && saved.zones[0].zMax === 200 && !saved.zones[0].planes && saved.zones[0].polygon.length === 3,
    JSON.stringify(saved && saved.zones[0]),
  );
  unmounted();
}

// --- AR. the read-only guards and the Zone delete ------------------------------------
// Neither the vertex drag nor either delete button had any harness coverage: no
// pointerdown/move/up dispatch and no corner/zone button click existed in the driver, so
// onCanvasDown's `!readOnly` (drag) guard, onCanvasMove's, removeZone and the two buttons
// were all unpinned.
console.log('AR. the read-only editing guards and the Zone delete');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Plugged'));
  await settle(10);
  check('a read-only set offers no Zone or Corner buttons', qa('.zs-row-actions button').length === 0, `buttons=${qa('.zs-row-actions button').length}`);
  click(zoneRows()[0]);
  await settle(4);
  const copyBtn = () => editorButtonNamed('Copy');
  check('the read-only set starts clean (Copy armed)', !!copyBtn() && !copyBtn().disabled, `copy=${!!copyBtn()} disabled=${copyBtn()?.disabled}`);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const pointer = (type, x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: x, clientY: y }));
  pointer('pointerdown', 512, 512);
  pointer('pointermove', 600, 512);
  pointer('pointerup', 600, 512);
  await settle(4);
  check('a vertex drag on a read-only set changes nothing (Copy still armed)', !!copyBtn() && !copyBtn().disabled, `disabled=${copyBtn()?.disabled}`);
  unmounted();

  // The Zone delete on an editable set: offered, disabled with no selection, armed by one.
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext'));
  await settle(10);
  const zoneDelBtn = () => qa('.zs-row-actions button').find((b) => b.textContent.includes(S.zoneEditor.zoneButton));
  check('the Zone delete is offered on an editable set', !!zoneDelBtn(), zoneDelBtn() ? 'present' : 'absent');
  const pickCanvas = q('canvas.zs-canvas');
  pickCanvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: pickCanvas.width, height: pickCanvas.height, right: pickCanvas.width, bottom: pickCanvas.height });
  // A pointerdown on empty ground (world (-500, -500) under the plain grid) picks nothing
  // and clears the selection.
  pickCanvas.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, clientX: 387, clientY: 637 }));
  pickCanvas.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, clientX: 387, clientY: 637 }));
  await settle(4);
  check('with no selection the Zone delete is disabled', !!zoneDelBtn() && zoneDelBtn().disabled, zoneDelBtn() ? `disabled=${zoneDelBtn().disabled}` : 'absent');
  click(zoneRows()[0]);
  await settle(4);
  check('a selection arms the Zone delete', !!zoneDelBtn() && !zoneDelBtn().disabled, `disabled=${zoneDelBtn()?.disabled}`);
  click(zoneDelBtn());
  await settle(4);
  check('the Zone delete removes the zone', zoneRows().length === 1, `zones=${zoneRows().length}`);
  unmounted();
}

// --- AS. a new set picks its map, and its first save locks it -------------------------
// The owner's rule ("only an unsaved zone set should be allowed to switch maps; once
// it's saved, it's that map forever") collapses mapEditable to a NEW-set rule: the picker
// is offered while the set has no id, and the first save ends that for good — a saved set
// keeps its map even with no zones (AH), while the two geometry locks a new set still
// carries (a committed zone, an open draft) are unchanged.
console.log('AS. a new set picks its map, and its first save locks it');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  const sel = () => q('.zs-map-ctl');
  check('a new set offers an enabled map picker', !!sel() && sel().disabled === false, `sel=${!!sel()} disabled=${sel()?.disabled}`);
  // The control: before the first save the map is still the user's to choose.
  sel().value = 'de_dust2';
  sel().dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(4);
  check('a new set changes its map before its first save', sel()?.value === 'de_dust2', `select=${sel()?.value}`);
  // Save it with only a name: it is a STORED set now, so its map is fixed. (The old
  // formula kept the picker enabled here — zones.length is still 0.)
  await setText(q('.zs-head-fields input'), 'Map locked set');
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check(
    'the first save stores the new set on the picked map',
    saveCalls.length === 1 && saveCalls[0].map === 'de_dust2' && !!SETS.find((s) => s.name === 'Map locked set'),
    JSON.stringify(saveCalls.map((c) => ({ id: c.id, map: c.map }))),
  );
  check('after its first save the set keeps its map picker disabled', sel()?.disabled === true, `disabled=${sel()?.disabled}`);
  // Drawing and saving on the stored set: the same map, no move possible.
  await drawDraftZone();
  check('the saved set still draws its zone', zoneRows().length === 1, `zones=${zoneRows().length}`);
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check(
    'the save carrying the zone keeps the set\'s own map',
    saveCalls.length === 2 && saveCalls[1].map === 'de_dust2' && saveCalls[1].zones.length === 1,
    JSON.stringify(saveCalls.map((c) => ({ map: c.map, zones: c.zones.length }))),
  );
  unmounted();
}

// --- AT. a new set always holds a map (there is nothing to save without one) ----------
// The owner's rule "a new set shouldn't be able to be saved if it doesn't have a map
// selected" is satisfied BY CONSTRUCTION, so there is no validation branch to add:
// startNew refuses to open a set without one (`if (!m) return`, and New itself is
// disabled when the library offers no map), mapPick is only ever set to a name taken from
// mapOptions, and the select's options ARE mapOptions — there is no empty or placeholder
// option a user could pick. These checks pin that construction instead of a dead guard.
console.log('AT. a new set always holds a map to save');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(qa('.bld-list button').find((b) => b.textContent.trim().includes(S.zoneEditor.newSet)));
  await settle(10);
  const sel = q('.zs-map-ctl');
  const values = sel ? [...sel.options].map((o) => o.value) : [];
  check('a new set opens with a map already selected', !!sel && sel.value !== '' && values.includes(sel.value), `value=${JSON.stringify(sel?.value)} options=${JSON.stringify(values)}`);
  check('the picker offers no empty choice', values.length > 0 && values.every((v) => v !== ''), JSON.stringify(values));
  // The value stays a map across a change too: whatever is picked is one of the options.
  sel.value = values[values.length - 1];
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await settle(4);
  const after = q('.zs-map-ctl');
  check(
    'after a change the picker still holds one of the map options',
    !!after && after.value !== '' && [...after.options].some((o) => o.value === after.value),
    `value=${JSON.stringify(after?.value)}`,
  );
  unmounted();
}

// --- AU. a drag in flight dies with the document it started on ------------------------
// adopt (an external rewrite re-opening a clean pane) and clearEditing replace the pane's
// zones while a pointer can still be down: the stale {zone, vertex} would then move a
// corner of whatever zone sits at that index in the NEW document — or throw, when the new
// document has none. The control keeps the guard honest: a drag started AFTER the
// adoption still moves its corner (so check 2 cannot pass by dragging being broken).
console.log('AU. an adopted document drops the drag that started on the old one');
{
  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Dust Ext')); // two zones: Left at (0,0), Right at (200,0)
  await settle(10);
  click(zoneRows()[0]);
  await settle(4);
  const canvasEl = q('canvas.zs-canvas');
  canvasEl.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasEl.width, height: canvasEl.height, right: canvasEl.width, bottom: canvasEl.height });
  const pointer = (type, x, y) => canvasEl.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: x, clientY: y }));
  // Press on Left's corner (world (0,0) is canvas (512,512) under the plain grid) and
  // hold: the drag is open, nothing has moved, so the pane is still CLEAN — which is
  // exactly when an external rewrite is re-opened into it (syncOpenSet).
  pointer('pointerdown', 512, 512);
  services.invalidate(); // the open set re-reads its own fixtures through the cache
  const rewrite = announceWrite(() => {
    ZONES[3] = [{ name: 'Rewritten', label: 'Rewritten', polygon: square(400, 0), zMin: null, zMax: null }];
  });
  rewrite();
  await settle(12);
  check(
    'the external rewrite was adopted while the pointer was down',
    zoneRows().length === 1 && zoneRows()[0]?.textContent.includes('Rewritten'),
    JSON.stringify(zoneRows().map((r) => r.textContent.trim())),
  );
  // The pointer now moves: with the stale drag alive this would rewrite the adopted
  // zone's corner and make the pane dirty; with it dropped nothing changes.
  pointer('pointermove', 700, 512);
  pointer('pointerup', 700, 512);
  await settle(4);
  const saveButton = () => qa('.bld-actions .btn.primary')[0];
  check('the old drag moves nothing in the adopted document', !!saveButton() && saveButton().disabled, `save=${!!saveButton()} disabled=${saveButton()?.disabled}`);
  // Control: a drag STARTED on the adopted document still edits it.
  pointer('pointerdown', 612, 512); // the adopted zone's first corner (world (400,0))
  pointer('pointermove', 700, 512);
  pointer('pointerup', 700, 512);
  await settle(4);
  check('a fresh drag still edits the adopted document', !!saveButton() && !saveButton().disabled, `disabled=${saveButton()?.disabled}`);
  unmounted();
}

// --- AV. a zone-set write does not reload the radar pack ----------------------------
// refresh() bumped packTick for EVERY event it handled, so a zone-set write — this
// pane's own save or any external announcement (Use / Copy / Restore / delete, a plugin
// op) — re-ran the pack effect: pack and radarImg cleared synchronously (the no-radar
// note flashed, the view dropped to the world grid with the zones briefly re-projected)
// and meta.json plus the radar image were fetched back. A zone-set write cannot create
// or move the pack; only the extraction that WRITES it can (AO pins that side; this
// section's control repeats it so the kept listener cannot be dropped by accident). A
// library change cannot either: imports, reprocess and the rules recompute write matches
// and the floor scan's spots, never the pack files — so packTick is bumped by the assets
// listener alone. The mechanical read is the meta.json round: every bump costs one (the
// effect clears pack, then fetches), and a cleared pack would also show the note.
console.log('AV. a zone-set write does not reload the radar pack');
{
  const realFetch = globalThis.fetch;
  let metaReads = 0;
  globalThis.fetch = (url) => {
    const s = String(url);
    if (s.includes('meta.json')) {
      metaReads++;
      // The first source answers, so the reload stops at one read per round.
      return Promise.resolve({
        ok: true,
        json: async () => ({
          transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
          radar: { width: 1024, height: 1024 },
          layers: [
            { id: 'upper', name: 'Upper', z_min: 300, z_max: 500 },
            { id: 'lower', name: 'Lower', z_min: -1000, z_max: -500 },
            { id: 'roof', name: 'Roof', z_min: 600, z_max: 800 },
          ],
        }),
      });
    }
    if (s.includes('/api/elevation/')) return Promise.resolve({ ok: false, json: async () => null });
    return realFetch(url);
  };
  const realExtract = bindings.handlers.ExtractAll;
  bindings.handlers.ExtractAll = () => ({ cs2Dir: '', steps: [] });
  const noRadar = () => qa('.bld-editor p.muted').some((p) => p.textContent.trim() === S.zoneEditor.noRadar);

  fixtures();
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  const readsBefore = metaReads;
  check(
    'the pane loads the pack once (three layers, no note)',
    readsBefore >= 1 && qa('.zs-layers button').length === 3 && !noRadar(),
    `reads=${readsBefore} layers=${qa('.zs-layers button').length} note=${noRadar()}`,
  );
  // A real save: the pane's own write, announced by the harness's write stubs the way
  // zoneservice.go announces — asynchronously, after the call returns.
  const zoneDelBtn = () => qa('.zs-row-actions button').find((b) => b.textContent.includes(S.zoneEditor.zoneButton));
  click(zoneDelBtn());
  await settle(4);
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  check('the zone-set save landed and its announcement was delivered', saveCalls.length === 1, `saves=${saveCalls.length}`);
  check('the save did not reload the pack (no meta.json round)', metaReads === readsBefore, `reads ${readsBefore} -> ${metaReads}`);
  check(
    'the pack still stands after the save (layers, no note)',
    qa('.zs-layers button').length === 3 && !noRadar(),
    `layers=${qa('.zs-layers button').length} note=${noRadar()}`,
  );
  // An external announcement carrying no write of this pane's — the plugin-op event
  // shape, which reaches this pane through that event alone — reloads nothing either.
  fire('spectra:zone-sets-changed', {});
  await settle(8);
  check('a hand-fired zone-set event does not reload the pack', metaReads === readsBefore, `reads ${readsBefore} -> ${metaReads}`);
  // A library change (a fresh import) does not touch the pack files either.
  fire('spectra:library-changed');
  await settle(8);
  check('a library change does not reload the pack', metaReads === readsBefore, `reads ${readsBefore} -> ${metaReads}`);
  // Control: the extraction that writes the pack still reloads it (the kept listener).
  await services.extractAll('');
  await settle(12);
  check('an extraction still reloads the pack (the kept listener)', metaReads === readsBefore + 1, `reads ${readsBefore} -> ${metaReads}`);
  bindings.handlers.ExtractAll = realExtract;
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AW. a floor read superseded mid-flight does not seed the zone -------------------
// seedHeights used to seed from whatever its floor read answered, unconditionally: an
// import or extraction landing inside the read put the pre-change floors' heights on the
// zone, and the next save STORED them — not eventual, they persist until edited. It now
// re-checks floorGen after its await and bails the way the band guard bails: the zone
// stays unseeded, and the next draw reads the post-change document (with the cache gone
// — AL — that read is unconditional, not contingent on an event having dropped anything).
console.log('AW. a floor read superseded mid-flight leaves the zone unseeded');
{
  const realFetch = globalThis.fetch;
  const P1 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-160]]] };
  const P2 = { cell: 16, offX: 0, offY: 0, columns: [[-86, 95, [-400]]] };
  let payload = P1;
  let floorReads = 0;
  const releases = [];
  globalThis.fetch = (url) =>
    String(url).includes('de_mirage/meta.json')
      ? { ok: true, json: async () => ({ transform: { pos_x: -2048, pos_y: 2048, scale: 4 }, radar: { width: 1024, height: 1024 } }) }
      : String(url).includes('/api/elevation/')
        ? new Promise((res) => {
            floorReads++;
            // The document THIS read was served, captured when it started (AM's shape):
            // the pre-change document, whatever the payload says by release time.
            const doc = payload;
            releases.push(() => res({ ok: true, json: async () => doc }));
          })
        : realFetch(url);

  fixtures();
  ZONES[1] = [];
  services.invalidate();
  await mounted();
  click(rowNamed('Mirage Ext'));
  await settle(12);
  await drawDraftZone();
  check("the drawn zone's floor read is held in flight", floorReads === 1 && zoneRows().length === 1, `reads=${floorReads} zones=${zoneRows().length}`);
  // The change lands INSIDE that read (the library listener bumps floorGen with the
  // floor drop), the payload moves on, and the held read then answers with the document
  // it was served — the retired one, whose floors predate the change. A zone-set
  // announcement does NOT bump floorGen (it cannot change the document) — AF pins that
  // its own seed still lands.
  fire('spectra:library-changed');
  await settle(4);
  payload = P2;
  releases.shift()();
  await settle(8);
  check(
    'the zone stays unseeded (the retired document did not seed it)',
    zoneRows().length === 1 && boundInput(0).value === '',
    `zones=${zoneRows().length} bottom=${boundInput(0).value}`,
  );
  // Control: the next draw reads again (there is nothing else it could be served from)
  // and seeds from the document served after the change.
  await drawDraftZone();
  check('the next draw reads the floor document again', floorReads === 2, `reads=${floorReads}`);
  releases.shift()();
  await settle(8);
  check(
    'the next draw seeds from the document served after the change',
    zoneRows().length === 2 && boundInput(0).value === '-400' && boundInput(1).value === '-335',
    `zones=${zoneRows().length} bottom=${boundInput(0).value} top=${boundInput(1).value}`,
  );
  globalThis.fetch = realFetch;
  unmounted();
}

// --- AX. an explicit ?set= still wins over the default selection --------------------
// The entry default (section A) is the fallback of LAST resort: with ?set=<id> that
// set opens (never the first row), and with an explicit-but-missing id the one-shot
// is consumed with NO fallback to row one. The URL is never written by the editor.
console.log('AX. ?set= wins over the default selection');
{
  fixtures();
  services.invalidate();
  await mounted({ query: { set: '3' } });
  check(
    '?set=<id> opens that set, not the first row',
    q('.zs-head-fields input')?.value === 'Dust Ext' && !q('.bld-editor').textContent.includes(S.zoneEditor.pickSet),
    `head=${q('.zs-head-fields input')?.value}`,
  );
  unmounted();

  fixtures();
  services.invalidate();
  await mounted({ query: { set: '99' } });
  check(
    'an explicit-but-missing ?set= opens nothing (no fallback to the first row)',
    q('.bld-editor').textContent.includes(S.zoneEditor.pickSet) && !q('.zs-head-fields') && !q('.bld-list .bld-row.active'),
    `head=${q('.zs-head-fields input')?.value} active=${!!q('.bld-list .bld-row.active')}`,
  );
  unmounted();
}

// --- AY. no no-radar flash while a map-changing set click loads its pack -------------
// openSet → map changes → the pack effect nulls pack SYNCHRONOUSLY, so the note used
// to paint for one beat until the new map's meta.json landed (the chain the batch's
// item 11 found). The note now renders only when the read has SETTLED and found
// nothing (the packTried pattern HeatmapCard and ZonesRadar already carry): held in
// flight there is NO note; released as a 404 the note shows. Deliberately not
// stale-while-revalidate: the old pack's toWorld would map clicks onto the wrong map.
console.log('AY. no no-radar flash while the pack read is in flight');
{
  const realFetch = globalThis.fetch;
  const held = [];
  let metaReads = 0;
  globalThis.fetch = (url) => {
    const s = String(url);
    if (s.includes('meta.json')) {
      metaReads++;
      return new Promise((res) => held.push(() => res({ ok: false, json: async () => null })));
    }
    if (s.includes('/api/elevation/')) return Promise.resolve({ ok: false, json: async () => null });
    return realFetch(url);
  };
  const noRadar = () => qa('.bld-editor p.muted').some((p) => p.textContent.trim() === S.zoneEditor.noRadar);
  // The freeze spy: every draw clears the backing store first, so clearRect counts
  // redraws. The last coherent frame must stay on the canvas while the new map's
  // pack read is in flight, with exactly one redraw after it settles.
  const prevGetContext = dom.window.HTMLCanvasElement.prototype.getContext;
  let clears = 0;
  dom.window.HTMLCanvasElement.prototype.getContext = () =>
    new Proxy(
      {},
      {
        get: (t, k) =>
          k in t
            ? t[k]
            : k === 'measureText'
              ? () => ({ width: 0 })
              : (...a) => {
                  if (k === 'clearRect') clears++;
                },
        set: (t, k, v) => ((t[k] = v), true),
      },
    );

  fixtures();
  services.invalidate();
  await mounted(); // the entry default opens 'Mirage Ext' (de_mirage); its read is held
  const readsAtMount = metaReads;
  check(
    "the entry selection's pack read is in flight with no note",
    readsAtMount >= 1 && !noRadar(),
    `reads=${readsAtMount} note=${noRadar()}`,
  );
  const clearsAtFlight = clears; // the entry frame is painted; everything after it is gated
  click(rowNamed('Dust Ext')); // de_dust2: a map-changing click
  await settle(6);
  check(
    'the map-changing click lands on the new set with NO no-radar note while its read is in flight',
    q('.zs-head-fields input')?.value === 'Dust Ext' && !noRadar() && metaReads > readsAtMount,
    `head=${q('.zs-head-fields input')?.value} reads=${readsAtMount}->${metaReads} note=${noRadar()}`,
  );
  check(
    'the map-changing click draws NOTHING while the read is in flight (the last coherent frame stays)',
    clears === clearsAtFlight,
    `clears ${clearsAtFlight} -> ${clears}`,
  );
  // Drain the held reads: loadMapPack tries two sources in sequence, so each round
  // releases the current pair and the next pair appears; after the last one the
  // read has settled and the note shows (both sources 404 → no pack).
  for (let i = 0; i < 6 && held.length; i++) {
    const batch = held.splice(0);
    batch.forEach((release) => release());
    await settle(4);
  }
  check(
    'settled failure shows the no-radar note (the read is over, the pack is absent)',
    noRadar(),
    JSON.stringify(qa('.bld-editor p.muted').map((p) => p.textContent.trim())),
  );
  check(
    'exactly one redraw lands after the read settles (the frozen frame is replaced once)',
    clears === clearsAtFlight + 1,
    `clears ${clearsAtFlight} -> ${clears}`,
  );
  globalThis.fetch = realFetch;
  dom.window.HTMLCanvasElement.prototype.getContext = prevGetContext;
  unmounted();
}

// --- AZ. pan and zoom: middle-button drag and wheel zoom-to-cursor ----------
// The shared view (lib/radarview.js) applied by the editor. The owner's
// ruling: pan is MIDDLE-drag and zoom is the scroll wheel, both allowed
// while drawing zones (the old disabled-while-drawing rule is gone), and
// neither may ever dirty the document. The draw applies the view through
// ctx.setTransform — never a CSS transform (a CSS transform would move
// getBoundingClientRect and break the client → px mapping every hit test
// runs on) — so the RECORDED transform is exactly what the drawn
// coordinates scale and translate by: the cursor-point invariant below
// reads it back end to end.
console.log('AZ. pan and zoom: middle-button drag and wheel zoom-to-cursor');
{
  fixtures();
  services.invalidate();
  viewstate.resetViewState(); // no view (or layer) record from an earlier section
  const xfms = [];
  const lastXf = () => xfms[xfms.length - 1];
  // Ruling 2's recorders: every arc radius drawn (the corner handles)
  // and every font the draw sets (the on-canvas labels) — the chrome
  // that must keep a constant SCREEN size under the view transform.
  const arcs = [];
  const fonts = [];
  const prevGetContext = dom.window.HTMLCanvasElement.prototype.getContext;
  // A recording context that captures setTransform: each draw pushes the
  // identity clear first and then the view, so the LAST call is the view.
  dom.window.HTMLCanvasElement.prototype.getContext = () =>
    new Proxy(
      {},
      {
        get: (t, k) =>
          k in t
            ? t[k]
            : k === 'measureText'
              ? () => ({ width: 0 })
              : (...a) => {
                  if (k === 'setTransform') xfms.push(a);
                  else if (k === 'arc') arcs.push(a[2]);
                },
        set: (t, k, v) => {
          if (k === 'font') fonts.push(v);
          t[k] = v;
          return true;
        },
      },
    );
  const wheelOn = (c, clientX, clientY, deltaY) => {
    const ev = new dom.window.WheelEvent('wheel', { clientX, clientY, deltaY, bubbles: true, cancelable: true });
    c.dispatchEvent(ev);
    flushSync();
    return ev;
  };
  const pointerOn = (c, type, x, y, opts = {}) => {
    const ev = new dom.window.MouseEvent(type, { bubbles: true, clientX: x, clientY: y, ...opts });
    c.dispatchEvent(ev);
    flushSync();
    return ev;
  };

  // --- the view itself: wheel clamps, middle pan, no dirtiness ---------------
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  const canvasA = q('canvas.zs-canvas');
  // A rect that is NOT the canvas box (half size, offset): the client →
  // backing-store mapping has to carry the wheel's cursor and the pan's
  // deltas, and a handler that skipped the mapping fails the invariants.
  canvasA.getBoundingClientRect = () => ({
    left: 40,
    top: 20,
    width: canvasA.width / 2,
    height: canvasA.height / 2,
    right: 40 + canvasA.width / 2,
    bottom: 20 + canvasA.height / 2,
  });
  // The cursor sits at backing (400, 300) through this rect:
  // client (240, 170) → ((240−40)·1024)/512, ((170−20)·1024)/512.
  const ev1 = wheelOn(canvasA, 240, 170, -100);
  check('the wheel zoom is preventDefault-ed (the page never scrolls while zooming)', ev1.defaultPrevented);
  {
    const xf = lastXf();
    check(
      'the draw scales to 1.15 about the cursor (the image point under it stays put)',
      Math.abs(xf[0] - 1.15) < 1e-12 &&
        Math.abs(xf[0] * 400 + xf[4] - 400) < 1e-9 &&
        Math.abs(xf[0] * 300 + xf[5] - 300) < 1e-9,
      JSON.stringify(xf),
    );
  }
  // The ceiling: repeated wheels stop at exactly 8×...
  for (let i = 0; i < 20; i++) wheelOn(canvasA, 240, 170, -100);
  await rafFrame(); // burst: the coalesced draw has landed before the pin reads
  check('repeated wheel-in stops at the 8× ceiling', lastXf()[0] === 8, `z=${lastXf()[0]}`);
  const atMax = [...lastXf()];
  const evMax = wheelOn(canvasA, 240, 170, -100);
  const maxXf = lastXf();
  check(
    'a wheel past the ceiling changes nothing and is NOT preventDefault-ed (it falls through)',
    !evMax.defaultPrevented && maxXf[0] === atMax[0] && maxXf[4] === atMax[4] && maxXf[5] === atMax[5],
    `prevented=${evMax.defaultPrevented} z=${maxXf[0]}`,
  );
  // ...and the floor: down to exactly 0.5× — the replay camera's floor
  // (radarview's min), so a pan that slid the image off-stage can always
  // zoom back out to recover it (lead ruling; the first shipped floor was 1×).
  for (let i = 0; i < 30; i++) wheelOn(canvasA, 240, 170, 100);
  await rafFrame(); // burst: the coalesced draw has landed before the pin reads
  check('repeated wheel-out stops at the 0.5× floor', lastXf()[0] === 0.5, `z=${lastXf()[0]}`);
  const atMin = [...lastXf()];
  const evMin = wheelOn(canvasA, 240, 170, 100);
  const minXf = lastXf();
  check(
    'a wheel below the floor changes nothing and is NOT preventDefault-ed',
    !evMin.defaultPrevented && minXf[0] === atMin[0] && minXf[4] === atMin[4] && minXf[5] === atMin[5],
    `prevented=${evMin.defaultPrevented} z=${minXf[0]}`,
  );
  // Middle-button pan: the pointerdown default (autoscroll) is stopped...
  const pd = pointerOn(canvasA, 'pointerdown', 100, 100, { button: 1, cancelable: true });
  check('the middle-button pointerdown is preventDefault-ed (no autoscroll)', pd.defaultPrevented);
  const beforePan = [...lastXf()];
  pointerOn(canvasA, 'pointermove', 160, 140);
  {
    const xf = lastXf();
    // client (60, 40) through this rect → backing (120, 80).
    check(
      'a middle-drag translates the draw by the delta (in canvas px)',
      xf[4] === beforePan[4] + 120 && xf[5] === beforePan[5] + 80 && xf[0] === beforePan[0],
      `tx ${beforePan[4]} → ${xf[4]}, ty ${beforePan[5]} → ${xf[5]}, z ${xf[0]}`,
    );
  }
  const afterPan = [...lastXf()];
  pointerOn(canvasA, 'pointerup', 160, 140);
  pointerOn(canvasA, 'pointermove', 400, 400); // no button held: nothing to pan
  check(
    'pointerup ends the pan (later moves translate nothing)',
    lastXf()[4] === afterPan[4] && lastXf()[5] === afterPan[5],
    `tx ${afterPan[4]} → ${lastXf()[4]}`,
  );
  // --- the pan bound (radarview clampPan) --------------------------------
  // A large middle-drag stops at the bound instead of carrying the image
  // off-stage: the drawn rect keeps overlapping the backing store by at
  // least slack = min(0.25·bw, bw·z/2) per axis (a radar panned fully
  // off-canvas had no recovery gesture — 2026-12-11). The +120/+80 drag
  // above is inside the bound at z 0.5 and passes untouched; this one is
  // deliberately far outside it.
  await rafFrame(); // let the pan's frame land so this gesture's first mark paints sync
  {
    const zNow = lastXf()[0];
    const slackX = Math.min(0.25 * canvasA.width, (canvasA.width * zNow) / 2);
    const slackY = Math.min(0.25 * canvasA.height, (canvasA.height * zNow) / 2);
    pointerOn(canvasA, 'pointerdown', 100, 100, { button: 1, cancelable: true });
    pointerOn(canvasA, 'pointermove', 3000, 3000);
    pointerOn(canvasA, 'pointerup', 3000, 3000);
    const xf = lastXf();
    check(
      'a large middle-drag stops at the pan bound (the image can never leave the stage)',
      xf[4] === canvasA.width - slackX && xf[5] === canvasA.height - slackY,
      `tx ${xf[4]}, ty ${xf[5]}, want ${canvasA.width - slackX}/${canvasA.height - slackY} (z=${zNow})`,
    );
    check(
      'at the bound the drawn image still overlaps the backing store',
      Math.min(xf[4] + canvasA.width * xf[0], canvasA.width) - Math.max(xf[4], 0) >= slackX - 1e-9 &&
        Math.min(xf[5] + canvasA.height * xf[0], canvasA.height) - Math.max(xf[5], 0) >= slackY - 1e-9,
      JSON.stringify(xf),
    );
  }
  const saveA = qa('.bld-actions .btn.primary')[0];
  check(
    'pan and zoom never dirty the document (Save stays dimmed on a clean set)',
    !!saveA && saveA.disabled,
    saveA ? `disabled=${saveA.disabled}` : 'no Save',
  );
  unmounted();

  // --- the same view while drawing: placement and vertex picks scale with it -
  fixtures();
  services.invalidate();
  viewstate.resetViewState();
  await mounted();
  click(rowNamed('Mine'));
  await settle(10);
  click(qa('.zs-zones button').find((b) => b.textContent.includes(S.zoneEditor.addZone)));
  await settle(4);
  const canvasB = q('canvas.zs-canvas');
  canvasB.getBoundingClientRect = () => ({ left: 0, top: 0, width: canvasB.width, height: canvasB.height, right: canvasB.width, bottom: canvasB.height });
  for (let i = 0; i < 2; i++) wheelOn(canvasB, 512, 512, -100);
  await rafFrame(); // burst: the coalesced draw has landed before the pin reads
  check(
    'the wheel zooms while an outline is being drawn (the ruling removed the drawing gate)',
    lastXf()[0] > 1 && !!q('.zs-draw-hint'),
    `z=${lastXf()[0]} hint=${!!q('.zs-draw-hint')}`,
  );
  const prePan = [...lastXf()];
  pointerOn(canvasB, 'pointerdown', 100, 100, { button: 1, cancelable: true });
  pointerOn(canvasB, 'pointermove', 130, 120);
  pointerOn(canvasB, 'pointerup', 130, 120);
  {
    const xf = lastXf();
    check(
      'a middle-drag pans while an outline is being drawn',
      xf[4] === prePan[4] + 30 && xf[5] === prePan[5] + 20 && !!q('.zs-draw-hint'),
      `tx ${prePan[4]} → ${xf[4]}, ty ${prePan[5]} → ${xf[5]}, hint=${!!q('.zs-draw-hint')}`,
    );
  }
  const view = [...lastXf()];
  const [z] = view;
  const tx = view[4];
  const ty = view[5];
  // The composed world point a backing-store position lands on (the grid
  // fallback: world = image px · 4 − 2048, y inverted — the same ops
  // toWorldPoint runs, so the expectations below are bit-exact).
  const worldAt = (px, py) => [((px - tx) / z) * 4 - 2048, 2048 - (((py - ty) / z) * 4)];
  for (const [x, y] of [
    [600, 300],
    [650, 300],
    [650, 350],
  ]) {
    canvasB.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, clientX: x, clientY: y }));
  }
  flushSync();
  canvasB.dispatchEvent(new dom.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 650, clientY: 350 }));
  await settle(6);
  check('right-click closes the outline drawn while zoomed', zoneRows().length === 2, `zones=${zoneRows().length}`);
  click(qa('.bld-actions .btn.primary')[0]);
  await settle(12);
  const placed = saveCalls[saveCalls.length - 1];
  const want = worldAt(600, 300);
  check(
    'a corner placed while zoomed lands at the composed world coordinates',
    !!placed && placed.zones[1] && placed.zones[1].polygon[0][0] === want[0] && placed.zones[1].polygon[0][1] === want[1],
    JSON.stringify(placed && placed.zones[1] && placed.zones[1].polygon[0]) + ' want ' + JSON.stringify(want),
  );
  // The hull zone's first corner (world (0, 0)) sits at backing
  // (512, 512) through the current view: z·512 + t, the transform the
  // draw just recorded.
  arcs.length = 0; // record THIS draw alone (the chrome assertions below)
  fonts.length = 0;
  click(zoneRows()[0]);
  await settle(4);
  // Ruling 2 (the editor's chrome must not scale with zoom): the corner
  // handles and the on-canvas label are chrome — both divide by the SAME
  // z the draw transformed with, so a handle stays 3.5 screen px and the
  // label 12 screen px at any zoom, while the pick tolerance keeps its
  // 8 screen px reach. The handles grow to 5·z px and the label to
  // 12·z px without the division (40 px and 96 px at z 8), which is
  // what this records against.
  {
    const zSel = lastXf()[0];
    check('the selection draw is zoomed (the chrome assertions need z > 1)', zSel > 1, `z=${zSel}`);
    check(
      'corner handles are drawn at a constant screen radius (radius ÷ z)',
      arcs.length > 0 && arcs.every((r) => Math.abs(r * zSel - 3.5) < 1e-9),
      `arcs=${JSON.stringify(arcs)} z=${zSel}`,
    );
    check(
      'the on-canvas label font is zoom-compensated (12 ÷ z px)',
      fonts.length > 0 && fonts.every((f) => f.startsWith(`${12 / zSel}px `)),
      `fonts=${JSON.stringify(fonts)} want=${12 / zSel}px`,
    );
  }
  const vbX = z * 512 + tx;
  const vbY = z * 512 + ty;
  const saveBtn = () => qa('.bld-actions .btn.primary')[0];
  // A pick 6 canvas px off the corner MISSES once the tolerance divides
  // by the zoom (8 canvas px at any zoom — the corner handles' own
  // reach): with the old un-divided tolerance this same drag would grab
  // the corner, move it, and arm Save.
  pointerOn(canvasB, 'pointerdown', vbX + 6, vbY - 6, { cancelable: true });
  pointerOn(canvasB, 'pointermove', vbX + 60, vbY - 60);
  pointerOn(canvasB, 'pointerup', vbX + 60, vbY - 60);
  await settle(4);
  check(
    'at zoom a near-miss pick misses: the document never moves (Save stays dimmed)',
    !!saveBtn() && saveBtn().disabled,
    saveBtn() ? `disabled=${saveBtn().disabled}` : 'no Save',
  );
  // The corner itself, grabbed dead-on at zoom: the left-drag still
  // works and lands where the composed view says it should.
  pointerOn(canvasB, 'pointerdown', vbX, vbY, { cancelable: true });
  pointerOn(canvasB, 'pointermove', vbX + 40, vbY);
  pointerOn(canvasB, 'pointerup', vbX + 40, vbY);
  await settle(4);
  check('a left-drag on the corner at zoom still grabs and moves it', !!saveBtn() && !saveBtn().disabled, saveBtn() ? `disabled=${saveBtn().disabled}` : 'no Save');
  click(saveBtn());
  await settle(12);
  const dragged = saveCalls[saveCalls.length - 1];
  const wantMove = worldAt(vbX + 40, vbY);
  check(
    'the dragged corner lands at the composed world coordinates',
    !!dragged && dragged.zones[0].polygon[0][0] === wantMove[0] && dragged.zones[0].polygon[0][1] === wantMove[1],
    JSON.stringify(dragged && dragged.zones[0].polygon[0]) + ' want ' + JSON.stringify(wantMove),
  );
  unmounted();
  dom.window.HTMLCanvasElement.prototype.getContext = prevGetContext;
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
