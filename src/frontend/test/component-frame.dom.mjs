import './compile-worker-node.mjs';
import { subscribeCompiles } from '../src/lib/componentruntime/compileclient.js';
// jsdom driver for ComponentFrame + the component runtime
// (lib/componentruntime/): a broken component shows its own dismissible
// frame while the rest of the surface keeps rendering; render, $effect,
// event-handler, guarded async and read-API failures all land in the
// frame; a render failure retries in place; a syntax error shows its line; the compiler is not loaded until
// a user source mounts.
//
// Run (from frontend/):  node test/component-frame.dom.mjs
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { copyClosure, freshCache } from './copy-closure.mjs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte resolves to its SERVER build without the browser condition.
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

const dom = new JSDOM('<!doctype html><html><head></head><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment', 'getComputedStyle',
  'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent',
  'MouseEvent', 'MutationObserver', 'location',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, { value: dom.window[k], configurable: true, writable: true });
  }
}

// Anything that escapes a frame is a failure of the frame.
const escaped = [];
// Printed as they happen: a module that fails to load reaches this handler
// (not the test), and a silent handler would end the run with exit 0.
process.on('uncaughtException', (e) => {
  escaped.push('uncaught: ' + (e && e.message));
  console.log('UNCAUGHT ' + (e && e.stack));
});
process.on('unhandledRejection', (e) => {
  escaped.push('rejection: ' + (e && e.message));
  console.log('UNCAUGHT rejection ' + (e && e.message));
});
dom.virtualConsole?.on?.('jsdomError', (e) => escaped.push('jsdom: ' + e.message));

const dir = freshCache('component-frame');
mkdirSync(dir, { recursive: true });
// The frame and everything it reaches are copied by closure (test/copy-closure.mjs), so a new
// import in the app is copied with no edit here. Three modules stay stubs: the compile client is
// re-exported from the real module (one compile seam, test/compile-worker-node.mjs), the panel
// registry is empty (this driver mounts no shipped panel), and the read services are a recorder
// (the driver passes its own reads).
const compileClientUrl = pathToFileURL(join(process.cwd(), 'src/lib/componentruntime/compileclient.js')).href;
copyClosure({
  dir,
  entries: [
    'components/ComponentFrame.svelte',
    'components/ChildFrame.svelte',
    'componentruntime/compile.js',
    'componentruntime/resolve.js',
    'componentruntime/readapi.js',
    'componentruntime/eventerrors.js',
    'componentruntime/frameContext.js',
    'componentruntime/sizememory.js',
    'componentbuiltins.js',
  ],
  skip: new Map([
    ['componentruntime/compileclient.js', `export * from '${compileClientUrl}';\n`],
    ['componentruntime/reads.js', 'export const serviceReads = {};\nexport const serviceWrites = { freeDemoCopy: (id) => { globalThis.__freeCopies.push(id); return 42; } };\nexport function metricsByMatch() { return Promise.resolve(null); }\n'],
    ['builtins/panels.js', 'export function builtinPanelById() { return null; }\nexport function builtinChromeById() { return \'panel\'; }\n'],
  ]),
});
const svelteCompile = (src, filename, out) =>
  // Runes-only, as the app compiles builtins and user components.
  writeFileSync(out, compile(src, { filename, generate: 'client', css: 'injected', runes: true }).js.code);
svelteCompile(readFileSync('test/component-frame.harness.svelte', 'utf8'), 'harness.svelte', join(dir, 'harness.js'));
// A builtin: app source the bundler compiles (here: the driver), reading
// a metric through the read API it receives.
svelteCompile(
  `<script>
    let { spectra, label } = $props();
  </script>
  <p class="builtin-ok">{label}</p>
  {#await spectra.metric('match_adr', { match_id: 1, steam_id: 'a' }) then r}
    <span class="builtin-state">{r.state} {r.value}</span>
  {/await}`,
  'Builtin.svelte',
  join(dir, 'Builtin.js'),
);
// A host whose context the driver switches live (spectra.state's cell must
// follow its frame's context without a remount — a frame is not remounted
// when its match or player changes).
svelteCompile(
  `<script>
    import ComponentFrame from './components/ComponentFrame.js';
    let { source, reads } = $props();
    let ctx = $state({ matchId: 1 });
  </script>
  <div data-slot="ctxswitch"><ComponentFrame {source} {reads} name="alpha" context={ctx} /></div>
  <button class="ctx-next" onclick={() => (ctx = { matchId: 2 })}>next</button>
  <button class="ctx-back" onclick={() => (ctx = { matchId: 1 })}>back</button>`,
  'CtxHost.svelte',
  join(dir, 'CtxHost.js'),
);

const S = await import(pathToFileURL(join(dir, 'strings', 'index.js')).href);
const runtime = await import(pathToFileURL(join(dir, 'componentruntime', 'compile.js')).href);
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
const { mount, flushSync } = await import('svelte');
const Harness = (await import(pathToFileURL(join(dir, 'harness.js')).href)).default;
const Builtin = (await import(pathToFileURL(join(dir, 'Builtin.js')).href)).default;
const CtxHost = (await import(pathToFileURL(join(dir, 'CtxHost.js')).href)).default;

const reads = {
  listMetrics: async () => [{ id: 1, name: 'match_adr' }],
  getMetricValuesForMatch: async () => [{ metricId: 1, subjectKey: 'a', dim: '', value: 81.5, valueKey: '', n: 20 }],
  getMetricValuesForPlayer: async () => [],
  getMetricComputeState: async () => [{ metricId: 1, state: 'fresh' }],
  getMetricStates: async () => [{ metricId: 1, state: 'fresh' }],
  componentQuery: async (sql) => (sql.includes('bad') ? { err: 'no such table: nope' } : { columns: ['x'], rows: [[1]] }),
};

// The held read's own source: kept out of SOURCES, so the surface B mounts never shows it.
const HELD_SOURCE = `<script>
    let { spectra } = $props();
  </script>
  <p class="held-alive">alive</p>
  {#await spectra.metric('match_adr', { match_id: 999, steam_id: 'a' })}
    <span class="pending-dot held-pending" role="img" aria-label="pending"></span>
  {:then r}
    <span class="held-value">{r.value}</span>
  {/await}`;

const SOURCES = {
  ok: `<script>
    let n = $state(0);
  </script>
  <style>p { color: rgb(1, 2, 3); }</style>
  <p class="ok-count">{n}</p>
  <button class="ok-inc" onclick={() => n++}>+</button>`,
  render: `<script>
    if (globalThis.__renderBoom) throw new Error('render boom');
  </script>
  <p class="render-ok">recovered</p>`,
  effect: `<script>
    $effect(() => { throw new Error('effect boom'); });
  </script>
  <p>eff</p>`,
  handler: `<p class="handler-alive">alive</p>
  <button class="handler-btn" onclick={() => { throw new Error('handler boom'); }}>x</button>`,
  async: `<script>
    let { spectra } = $props();
  </script>
  <button class="async-btn" onclick={spectra.guard(async () => { await Promise.resolve(); throw new Error('async boom'); })}>x</button>`,
  read: `<script>
    let { spectra } = $props();
  </script>
  <button class="read-btn" onclick={spectra.guard(() => spectra.query('select * from bad'))}>x</button>`,
  syntax: `<script>
    let x = ;
  </script>`,
  legacy: `<script>
    export let x = 1;
  </script>
  <p>{x}</p>`,
  // The one write: it asks the frame's confirm, so the answer (and the write)
  // is the component's own to show.
  free: `<script>
    let { spectra } = $props();
    let out = $state('');
  </script>
  <button class="free-btn" onclick={async () => (out = String(await spectra.freeDemoCopy(7)))}>free</button>
  <span class="free-out">{out}</span>`,
};

// The component-scoped persistence cell (spectra.state): kept out of SOURCES
// like HELD_SOURCE, so section B's surface never mounts them; the driver gives
// each mount its component name and context through the harness's meta.
const STATE_SOURCE = `<script>
    let { spectra } = $props();
    const cell = spectra.state('pick', 'one');
  </script>
  <p class="state-value">{cell.get()}</p>
  <button class="state-set" onclick={() => cell.set('two')}>set</button>`;
const APPKEY_SOURCE = `<script>
    let { spectra } = $props();
    const cell = spectra.state('reports', 'mine');
  </script>
  <p class="appkey-value">{cell.get()}</p>`;

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const sleep = (ms = 30) => new Promise((r) => setTimeout(r, ms));
// A user component compiles in the worker (ruling 47): settle waits until no
// compile is pending, then lets the mounted component render.
let compilePending = false;
subscribeCompiles((on) => {
  compilePending = on;
});
const settle = async () => {
  for (let i = 0; i < 6; i++) {
    await sleep(30);
    flushSync();
  }
  for (let i = 0; i < 3000 && compilePending; i++) {
    await sleep(10);
    flushSync();
  }
  for (let i = 0; i < 3; i++) {
    await sleep(30);
    flushSync();
  }
};
const slot = (name) => document.querySelector(`[data-slot="${name}"]`);
const alertText = (name) => {
  const a = slot(name) && slot(name).querySelector('[role="alert"]');
  if (!a) return '';
  const copy = a.cloneNode(true); // the message only, never the buttons' labels
  for (const b of copy.querySelectorAll('button')) b.remove();
  return copy.textContent.trim();
};
const failedCopy = (err) => S.fill(S.components.frameFailed, { err });
const dismiss = (name) => slot(name).querySelector(`[role="alert"] button[aria-label="${S.components.frameDismiss}"]`);
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
// The frame's write recorder: the reads.js skip stub pushes here (no write
// happens anywhere else in this driver).
globalThis.__freeCopies = [];
const cfPanel = () => document.querySelector('.cf-prompt');
const cfBtn = (label) =>
  [...document.querySelectorAll('.cf-actions .btn')].find((b) => b.textContent.trim() === label);

console.log('A. a surface with only builtin and missing frames never loads the compiler');
const first = document.createElement('div');
document.body.appendChild(first);
mount(Harness, { target: first, props: { builtin: Builtin, reads } });
await settle();
// Registered after the first frame mounted, so it runs after the frames'
// own window listener: an error the frames routed is defaultPrevented.
dom.window.addEventListener('error', (e) => {
  if (!e.defaultPrevented) escaped.push('window: ' + (e.error && e.error.message));
});
check('compiler not requested', runtime.compilerRequested() === false);
check('builtin renders with its props', slot('builtin').querySelector('.builtin-ok')?.textContent === 'built');
check(
  'builtin reads a metric through the read API',
  slot('builtin').querySelector('.builtin-state')?.textContent.trim() === 'fresh 81.5',
  slot('builtin').textContent,
);
check(
  'a missing component shows its frame',
  alertText('missing').startsWith(S.fill(S.components.frameMissing, { name: 'My overview' })),
  alertText('missing'),
);
click(dismiss('missing'));
flushSync();
check('the missing frame dismisses in place', alertText('missing') === '');
first.remove();

console.log('B. user sources: each failure stays in its own frame');
const target = document.createElement('div');
document.body.appendChild(target);
globalThis.__renderBoom = true;
mount(Harness, { target, props: { withUser: true, sources: SOURCES, builtin: Builtin, reads } });
await settle();
check('compiler requested once a user source mounts', runtime.compilerRequested() === true);
check('probe outside the frames still renders', document.querySelector('#probe')?.textContent === 'surface still renders');
check('the healthy user component renders', slot('ok').querySelector('.ok-count')?.textContent === '0');
click(slot('ok').querySelector('.ok-inc'));
flushSync();
check('it reacts on the app runtime', slot('ok').querySelector('.ok-count')?.textContent === '1');
const okP = slot('ok').querySelector('.ok-count');
check('its scoped style applies', dom.window.getComputedStyle(okP).color === 'rgb(1, 2, 3)', dom.window.getComputedStyle(okP).color);
check('render error → frame', alertText('render') === failedCopy('render boom'), alertText('render'));
check('$effect error → frame', alertText('effect') === failedCopy('effect boom'), alertText('effect'));
check('builtin beside them still renders', slot('builtin').querySelector('.builtin-ok')?.textContent === 'built');
const syntax = alertText('syntax');
check('syntax error → frame with its line', syntax.startsWith(failedCopy(S.fill(S.components.sourceAtLine, { line: 2, err: '' }))), syntax);
const legacy = alertText('legacy');
check(
  'legacy syntax (export let) → frame with its line',
  legacy.startsWith(failedCopy(S.fill(S.components.sourceAtLine, { line: 2, err: '' }))) &&
    legacy.includes(S.fill(S.components.legacyRefused, { err: '' })),
  legacy,
);

console.log('C. event-handler and async errors are routed into the frame');
check('handler slot starts clean', alertText('handler') === '');
click(slot('handler').querySelector('.handler-btn'));
await settle();
check('unguarded handler error → frame banner', alertText('handler') === failedCopy('handler boom'), alertText('handler'));
check('the component keeps running under the banner', !!slot('handler').querySelector('.handler-alive'));
click(dismiss('handler'));
flushSync();
check('the banner dismisses, the component stays', alertText('handler') === '' && !!slot('handler').querySelector('.handler-btn'));
click(slot('async').querySelector('.async-btn'));
await settle();
check('guarded async error → frame banner', alertText('async') === failedCopy('async boom'), alertText('async'));
click(slot('read').querySelector('.read-btn'));
await settle();
check('a refused query → frame banner', alertText('read') === failedCopy('no such table: nope'), alertText('read'));
check('other frames untouched by these errors', alertText('ok') === '' && alertText('builtin') === '');

console.log('D. a render failure retries in place');
const retry = slot('render').querySelector(`[role="alert"] button:not([aria-label])`);
check('render frame offers Try again', retry?.textContent.trim() === S.components.frameRetry, retry?.textContent);
click(retry);
await settle();
check('Try again while still failing shows the frame again', alertText('render') === failedCopy('render boom'), alertText('render'));
globalThis.__renderBoom = false;
click(slot('render').querySelector(`[role="alert"] button:not([aria-label])`));
await settle();
check('Try again after the cause clears re-renders the component', alertText('render') === '' && !!slot('render').querySelector('.render-ok'), slot('render').innerHTML);

console.log('E. every frame dismisses in place');
for (const name of ['effect', 'syntax', 'legacy', 'async', 'read']) {
  click(dismiss(name));
  flushSync();
  check(`${name} frame dismissed`, alertText(name) === '');
}
check('the surface still renders after all of it', document.querySelector('#probe') && slot('ok').querySelector('.ok-count')?.textContent === '1');

console.log('F. a held data read does not hold the component body (one data path)');
// Every metric read this frame makes never settles: the component must still draw, with its pending marker.
const heldReads = {
  ...reads,
  listMetrics: () => new Promise(() => {}),
  getMetricValuesForMatch: () => new Promise(() => {}),
  getMetricValuesForPlayer: () => new Promise(() => {}),
  getMetricComputeState: () => new Promise(() => {}),
  getMetricStates: () => new Promise(() => {}),
};
globalThis.__renderBoom = false;
const heldTarget = document.createElement('div');
document.body.appendChild(heldTarget);
mount(Harness, { target: heldTarget, props: { withUser: true, sources: { held: HELD_SOURCE }, reads: heldReads } });
await settle();
check('F the held component draws its body', !!slot('held')?.querySelector('.held-alive'), slot('held')?.innerHTML.slice(0, 160));
check('F the frame body is not busy (no .load-busy, aria-busy not true)', !slot('held')?.querySelector('.load-busy') && slot('held')?.querySelector('.frame-panel')?.getAttribute('aria-busy') !== 'true', slot('held')?.querySelector('.load-busy')?.className);
check('F the held read shows its pending marker', !!slot('held')?.querySelector('.held-pending'), slot('held')?.innerHTML.slice(0, 400));
heldTarget.remove();

console.log('G. freeDemoCopy asks the frame’s confirm before it writes');
check('G nothing freed before any ask', globalThis.__freeCopies.length === 0, JSON.stringify(globalThis.__freeCopies));
click(slot('free').querySelector('.free-btn'));
await settle();
check('G the frame opens its confirm', !!cfPanel(), cfPanel() ? cfPanel().textContent : 'no panel');
check(
  'G the confirm carries the shared copy for the operation',
  !!cfPanel() &&
    cfPanel().textContent.includes('Free Spectra’s copy of the demo?') &&
    cfPanel().textContent.includes('Deletes Spectra’s copy. Your original file and match data stay.') &&
    !!cfBtn('Free copy'),
  cfPanel() ? cfPanel().textContent.replace(/\s+/g, ' ') : '',
);
check('G nothing written while the ask is open', globalThis.__freeCopies.length === 0, JSON.stringify(globalThis.__freeCopies));
click(cfBtn('Cancel'));
await settle();
check('G cancel closes the confirm', !cfPanel());
check(
  'G cancel resolves false and writes nothing',
  slot('free').querySelector('.free-out')?.textContent === 'false' && globalThis.__freeCopies.length === 0,
  `${slot('free').querySelector('.free-out')?.textContent} / ${JSON.stringify(globalThis.__freeCopies)}`,
);
click(slot('free').querySelector('.free-btn'));
await settle();
click(cfBtn('Free copy'));
await settle();
check(
  'G confirm → exactly one write carrying the id',
  globalThis.__freeCopies.length === 1 && globalThis.__freeCopies[0] === 7,
  JSON.stringify(globalThis.__freeCopies),
);
check(
  'G the write’s result reaches the component',
  slot('free').querySelector('.free-out')?.textContent === '42',
  slot('free').querySelector('.free-out')?.textContent,
);
check('G the confirm closed after confirming', !cfPanel());

console.log('H. spectra.state: the component-scoped persistence cell');
// Two different components (names alpha and beta) carrying the same cell name
// never share a value, and a cell named like a view reaches its own cell, never
// the view's own record.
const stateTarget = document.createElement('div');
document.body.appendChild(stateTarget);
viewstate.remember('reports', { sel: 'app' });
mount(Harness, {
  target: stateTarget,
  props: {
    withUser: true,
    sources: { stateA: STATE_SOURCE, stateB: STATE_SOURCE, appkey: APPKEY_SOURCE },
    meta: {
      stateA: { name: 'alpha', context: { matchId: 1 } },
      stateB: { name: 'beta', context: { matchId: 1 } },
      appkey: { name: 'alpha', context: { matchId: 1 } },
    },
    reads,
  },
});
await settle();
const stateText = (s) => slot(s)?.querySelector('.state-value')?.textContent ?? '';
check('H the cell seeds its initial value', stateText('stateA') === 'one', stateText('stateA'));
check('H another component with the same cell name starts separate', stateText('stateB') === 'one', stateText('stateB'));
click(slot('stateA').querySelector('.state-set'));
await settle();
check('H a write notifies the display (read tracks, write notifies)', stateText('stateA') === 'two', stateText('stateA'));
check('H the other component with the same cell name is untouched', stateText('stateB') === 'one', stateText('stateB'));
const appkeyText = () => slot('appkey')?.querySelector('.appkey-value')?.textContent ?? '';
check(
  'H a cell cannot reach an app key (its own cell shows; the app record is untouched)',
  appkeyText() === 'mine' && viewstate.seed('reports', { sel: '' }).sel === 'app',
  `${appkeyText()} / ${viewstate.seed('reports', { sel: '' }).sel}`,
);
stateTarget.remove();

console.log('H2. a cell follows its frame’s context, and resetViewState clears it');
// The same component (name alpha) under a context the driver switches live: a
// frame is not remounted when its match changes, so the cell's key follows the
// context at every access — each match keeps its own value.
const ctxTarget = document.createElement('div');
document.body.appendChild(ctxTarget);
// A fresh mount starts from a clean registry (the driver-setup convention): the
// alpha cell section H left under match 1 must not pre-seed this section.
viewstate.resetViewState();
mount(CtxHost, { target: ctxTarget, props: { source: STATE_SOURCE, reads } });
await settle();
const ctxText = () => ctxTarget.querySelector('.state-value')?.textContent ?? '';
check('H2 the cell seeds its context’s value', ctxText() === 'one', ctxText());
click(ctxTarget.querySelector('.state-set'));
await settle();
check('H2 a write shows', ctxText() === 'two', ctxText());
click(ctxTarget.querySelector('.ctx-next'));
await settle();
check('H2 the same component on another match starts from initial', ctxText() === 'one', ctxText());
click(ctxTarget.querySelector('.ctx-back'));
await settle();
check('H2 coming back restores that match’s own value', ctxText() === 'two', ctxText());
// The registry is the value's home: clearing it is visible through a live cell
// (the next read re-seeds), with no remount.
viewstate.resetViewState();
click(ctxTarget.querySelector('.ctx-next'));
await settle();
click(ctxTarget.querySelector('.ctx-back'));
await settle();
check('H2 resetViewState clears it (the live cell re-reads the registry)', ctxText() === 'one', ctxText());
ctxTarget.remove();

check('nothing escaped a frame', escaped.length === 0, escaped.join(' | '));
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
