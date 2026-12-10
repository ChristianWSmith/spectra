import './compile-worker-node.mjs';
// jsdom driver for the Zone sets editor (views/ZoneSetEditor.svelte) — the real view and the
// shared service stubs (no Wails backend):
//   A. mount shape: the list panel and the right editor card (the Metric builder's structure);
//   B. the list spans every map: one row per set, with its map name;
//   C. the Origin filter hides a whole origin's rows (and shows them again);
//   D. the in-use chip comes from the server (the map's extracted set, no selection);
//   E. an extracted set is edited in place: Save shows edited and Restore default;
//   F. a plugin set is read-only: no Save, Copy is offered.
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
// silently with exit 0 (the driver-liveness guard's failure mode).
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

// --- the scripted backend -----------------------------------------------------
const square = (x0, y0, n = 100) => [[x0, y0], [x0 + n, y0], [x0 + n, y0 + n], [x0, y0 + n]];
const zoneOf = (name, x0) => ({ name, label: name, polygon: square(x0, 0), zMin: null, zMax: null });
// The fixture sets (the list rows), keyed by id. An extracted set is edited when `edited` is true.
let SETS = [];
let ZONES = {};
const saveCalls = [];
const setActiveCalls = [];
bindings.handlers.ListMaps = () => [{ map: 'de_mirage' }, { map: 'de_dust2' }];
bindings.handlers.ListZoneSets = () => SETS.map((s) => ({ ...s, zones: undefined }));
bindings.handlers.GetZoneSet = (id) => {
  const s = SETS.find((x) => x.id === id);
  return { ...s, zones: (ZONES[id] || []).map((z) => ({ ...z, polygon: z.polygon.map((p) => [...p]) })) };
};
bindings.handlers.SaveZoneSet = (set) => {
  saveCalls.push(set);
  const s = SETS.find((x) => x.id === set.id);
  s.edited = s.origin === 'extracted';
  ZONES[set.id] = set.zones;
  return { ...s, zones: set.zones };
};
bindings.handlers.SetActiveZoneSet = (map, id) => {
  setActiveCalls.push({ map, id });
  return null;
};
bindings.handlers.GetActiveZoneSet = () => null;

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
const mounted = async () => {
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(View, { target, props: { openDocs: () => {} } });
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
const rows = () => qa('.zs-row');
const rowNamed = (name) => rows().find((b) => b.querySelector('.zs-row-name')?.textContent.trim() === name);
const actionBtn = (text) => qa('.bld-actions button').find((b) => b.textContent.trim().includes(text));
// The Origin checkbox in the filter popover (the popover renders inside the filter host).
const originBox = (labelText) => {
  const label = qa('.bld-filter-pop label').find((l) => l.textContent.trim() === labelText);
  return label ? label.querySelector('input') : null;
};
const chipsOf = (row) => row.querySelector('.zs-chips')?.textContent || '';

// --- A. mount shape ------------------------------------------------------------
console.log('A. mount shape');
await mounted();
check('the list panel uses the builder list (.bld-list) and a LoadBox body', !!q('.bld-list .bld-list-body'));
check('the editor card sits in the builder right column (.bld-right > .bld-editor)', !!q('.bld-right > section.panel.bld-editor'));
check('the list draws its four rows once loaded', rows().length === 4, `rows=${rows().length}`);
check('no set open: the editor shows its pick prompt', q('.bld-editor') && q('.bld-editor').textContent.includes(S.zoneEditor.pickSet));

// --- B. one list across maps ---------------------------------------------------
console.log('B. the list spans every map');
const mapsShown = new Set(rows().map((r) => r.querySelector('.zs-row-map')?.textContent.trim()));
check('rows from both maps', mapsShown.has('de_mirage') && mapsShown.has('de_dust2'), [...mapsShown].join(','));

// --- C. Origin filter ----------------------------------------------------------
console.log('C. the Origin filter hides an origin');
q('.bld-filter-btn').click();
await settle(4);
originBox(S.zoneEditor.originExtracted).click();
await settle(6);
check('unticking extracted hides the extracted rows', rows().length === 2 && !rowNamed('Mirage Ext') && !rowNamed('Dust Ext'), `rows=${rows().length}`);
originBox(S.zoneEditor.originExtracted).click();
await settle(6);
check('ticking extracted again shows them', rows().length === 4, `rows=${rows().length}`);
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
check('the editor shows the opened set', q('.bld-editor h2')?.textContent.trim() === 'Dust Ext');
check('the zones list lists the two zones', qa('.zs-zone-scroll .zs-row').length === 2);
check('no edited chip before a save', !(q('.bld-editor .toolbar')?.textContent || '').includes(S.zoneEditor.chipEdited));
await setText(q('.zs-editor input'), 'Renamed');
const save = qa('.bld-actions .btn.primary')[0];
check('Save is enabled once the set is changed', !!save && !save.disabled);
click(save);
await settle(10);
check('Save writes the set once', saveCalls.length === 1 && saveCalls[0].id === 3, `calls=${saveCalls.length}`);
check('after save the set shows edited in the list', chipsOf(rowNamed('Dust Ext')).includes(S.zoneEditor.chipEdited));
check('after save the footer offers Restore default', !!actionBtn(S.zoneEditor.restoreDefault));

// --- F. a plugin set is read-only ----------------------------------------------
console.log('F. a plugin set is read-only');
click(rowNamed('Plugged'));
await settle(10);
check('a plugin set has no Save', !qa('.bld-actions .btn.primary').length);
check('a plugin set offers Copy to edit', !!actionBtn(S.zoneEditor.copy));
check('the plugin set shows its read-only chip', !!q('.bld-editor .toolbar') && q('.bld-editor .toolbar').textContent.includes(S.common.chipReadOnly));
unmounted();

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
