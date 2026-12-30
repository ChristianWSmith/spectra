import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for the top-level match switch cost (owner report: a visible delay when
// switching top-level tabs to and from the match view; other tabs unaffected).
//
// It boots the REAL App.svelte (the app-dock.dom.mjs build: real pure lib, stubbed views)
// and mounts, as the Match view, a stub that renders REAL EChart and LoadBox components
// (the charts a warm Match carries). Every ResizeObserver is a layout model: an observed
// element's box is "zero" while an ancestor has inline display:none and "laid" otherwise,
// and an observer's callback fires once per flush when any observed element changed
// state (the browser's batched RO). jsdom has no layout, so this is the only size signal:
// the count measures what the code does in response to the DOM changes App makes on a
// route switch, not pixels or time.
//
// Counters (src/lib/resizeprobe.js): echart.observer / echart.resize (one per chart
// observer callback; the resize is the full re-render), loadbox.observer, match.observer.
//
// Run (from frontend/): node test/tab-resize.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync, readdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier.includes('bindings/github.com')) {
      return { url: pathToFileURL(join('test', 'stubs', 'bindings.mjs')).href, shortCircuit: true };
    }
    if (specifier === '@wailsio/runtime') {
      return { url: pathToFileURL(join('test', 'stubs', 'wails-runtime.mjs')).href, shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of [
  'window', 'document', 'navigator', 'location', 'history', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'DOMParser',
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
globalThis.fetch = async () => ({ ok: false, arrayBuffer: async () => new ArrayBuffer(0) });

// --- layout model for ResizeObserver ----------------------------------------------
// An element is zero-sized while an ancestor (or itself) has inline display:none.
const laidOut = (el) => {
  for (let n = el; n && n.nodeType === 1; n = n.parentElement) {
    if (n.style && n.style.display === 'none') return false;
  }
  return el.isConnected;
};
const observers = new Set();
globalThis.ResizeObserver = class {
  constructor(cb) {
    this.cb = cb;
    this.els = new Map();
    observers.add(this);
  }
  observe(el) {
    this.els.set(el, laidOut(el));
  }
  unobserve(el) {
    this.els.delete(el);
  }
  disconnect() {
    this.els.clear();
    observers.delete(this);
  }
};
// One browser layout step: every observer whose observed boxes changed size fires once.
const flushLayout = () => {
  for (const ro of [...observers]) {
    let changed = false;
    for (const [el, was] of ro.els) {
      const now = laidOut(el);
      if (now !== was) {
        ro.els.set(el, now);
        changed = true;
      }
    }
    if (changed) ro.cb([], ro);
  }
};

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// --- App's module tree (as app-dock.dom.mjs) ------------------------------------------
const dir = freshCache('tab-resize');
mkdirSync(join(dir, 'lib', 'views'), { recursive: true });
mkdirSync(join(dir, 'lib', 'components'), { recursive: true });
function copyJs(srcDir, destDir) {
  for (const e of readdirSync(srcDir, { withFileTypes: true })) {
    if (e.isDirectory()) {
      copyJs(join(srcDir, e.name), join(destDir, e.name));
      continue;
    }
    if (!e.name.endsWith('.js')) continue;
    mkdirSync(destDir, { recursive: true });
    // A rune module (.svelte.js) is compiled, everything else is copied as it is.
    const text = readFileSync(join(srcDir, e.name), 'utf8');
    writeFileSync(join(destDir, e.name), e.name.endsWith('.svelte.js') ? compileModule(text, { filename: e.name, generate: 'client' }).js.code : text);
  }
}
copyJs('src/lib', join(dir, 'lib'));

const compileSvelte = (src, filename, out, opts = {}) =>
  writeFileSync(out, compile(src, { filename, generate: 'client', ...opts }).js.code);
const writeStub = (rel, src) => {
  const sveltePath = join(dir, rel);
  writeFileSync(sveltePath, src);
  compileSvelte(src, rel, sveltePath.replace(/\.svelte$/, '.js'), { runes: true });
};

// The REAL leaf components the Match stub mounts (their imports are copied .js).
for (const name of ['EChart', 'LoadBox']) {
  compileSvelte(
    readFileSync(join('src', 'lib', 'components', `${name}.svelte`), 'utf8'),
    `${name}.svelte`,
    join(dir, 'lib', 'components', `${name}.js`),
  );
}
// The Match stub: N real charts and M real LoadBoxes (globalThis.__stub sizes them).
writeStub(
  'lib/views/Match.svelte',
  `<script>
  import EChart from '../components/EChart.js';
  import LoadBox from '../components/LoadBox.js';
  let { id = 0 } = $props();
  const n = globalThis.__stubCharts ?? 12;
  const m = globalThis.__stubBoxes ?? 6;
  const idx = (k) => Array.from({ length: k }, (_, i) => i);
  const option = { xAxis: { type: 'category', data: ['a', 'b'] }, yAxis: {}, series: [{ type: 'bar', data: [1, 2] }] };
</script>
<div class="stub-match" data-id={String(id)}>
  {#each idx(n) as i (i)}
    <EChart {option} summary={'chart ' + i} height={120} />
  {/each}
  {#each idx(m) as i (i)}
    <LoadBox name={'box-' + i}><span>box {i}</span></LoadBox>
  {/each}
</div>
`,
);
const realViews = new Set(['Match']);
const names = ['Library', 'Settings', 'Builder', 'SqlConsole', 'Explorer', 'Reports', 'ReportsBuilder', 'ComponentBuilder', 'Profiles', 'PlayerProfile', 'ZoneSetEditor', 'AnalysisPrimitives', 'Maps', 'MapView'];
for (const name of names) {
  writeStub(`lib/views/${name}.svelte`, `<div class="stub-view stub-${name}" />\n`);
}
writeStub('lib/views/Replay.svelte', `<script>
  let { id = 0, active = true, onClose = null, onMinimize = null, miniStep = 0 } = $props();
</script>
<div class="stub-replay" data-id={String(id)} />
`);
writeStub('lib/components/MapPackPrompt.svelte', `<script>
  export const maybePrompt = () => {};
</script>
<div class="stub-mappackprompt" />
`);
writeStub('lib/components/Degraded.svelte', `<div class="stub-degraded" />\n`);
writeStub('lib/components/DocsPopup.svelte', `<div class="stub-docspopup" />\n`);
writeStub('lib/components/UpdateDialog.svelte', `<div class="stub-updatedialog" />\n`);
writeStub('lib/components/SavingDialog.svelte', `<div class="stub-savingdialog" />\n`);
compileSvelte(
  readFileSync('src/lib/components/StatusChip.svelte', 'utf8'),
  'StatusChip.svelte',
  join(dir, 'lib', 'components', 'StatusChip.js'),
);
for (const [, kind, name] of readFileSync('src/App.svelte', 'utf8').matchAll(/from '\.\/lib\/(views|components)\/(\w+)\.svelte'/g)) {
  const rel = `lib/${kind}/${name}.svelte`;
  if (realViews.has(name) || existsSync(join(dir, rel.replace(/\.svelte$/, '.js')))) continue;
  writeStub(rel, `<div class="stub-${name.toLowerCase()}" />\n`);
}
const appSrc = readFileSync('src/App.svelte', 'utf8').replace(/from '(\.\/lib\/(?:views|components)\/\w+)\.svelte'/g, "from '$1.js'");
compileSvelte(appSrc, 'App.svelte', join(dir, 'App.js'));

// --- drive ----------------------------------------------------------------------------
const { mount } = await import('svelte');
const { handlers: bindingHandlers } = await import(pathToFileURL(join('test', 'stubs', 'bindings.mjs')).href);
const { resizeProbeCounts } = await import(pathToFileURL(join(dir, 'lib', 'resizeprobe.js')).href);
bindingHandlers.GetLibraryHealth = async () => ({ ok: true, message: '', detail: '', canReset: false, restart: false });
const sleep = (ms = 60) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
// One route switch: set the hash, let App's handler run, then one layout step and the
// chart rAF frames. Returns the probe counts this switch added.
const RESIZE_KEYS = ['echart.observer', 'echart.resize', 'loadbox.observer', 'match.observer'];
const total = (c) => RESIZE_KEYS.reduce((s, k) => s + (c[k] || 0), 0);
async function switchTo(hash) {
  const before = resizeProbeCounts();
  location.hash = hash;
  await sleep();
  flushLayout();
  await sleep(80);
  const after = resizeProbeCounts();
  const delta = {};
  for (const k of RESIZE_KEYS) delta[k] = (after[k] || 0) - (before[k] || 0);
  return delta;
}
const wrapper = () => document.querySelector('.kept-match');

try {
  const mod = await import(pathToFileURL(join(dir, 'App.js')).href);
  const target = document.createElement('div');
  document.body.appendChild(target);
  mount(mod.default, { target });
} catch (e) {
  console.error('APP MOUNT FAILED: ' + (e && e.stack ? e.stack : e));
  process.exit(1);
}
await sleep();

await switchTo('#/match/3');
flushLayout();
await sleep(80);
const charts = document.querySelectorAll('.stub-match figure.echart').length;
check('the match view mounts its charts', charts === 12, `charts=${charts}`);

const SWITCHES = 2;
const leaves = [];
const returns = [];
for (let i = 0; i < SWITCHES; i++) {
  leaves.push(await switchTo('#/library'));
  check(`switch ${i + 1} away: the kept match is hidden, not removed`, !!wrapper() && wrapper().style.display !== 'contents' && (wrapper().style.display === 'none' || wrapper().classList.contains('warm-hidden')), `display=${wrapper()?.style.display} class=${wrapper()?.className}`);
  returns.push(await switchTo('#/match/3'));
}
const show = (d) => `observer=${d['echart.observer'] + d['loadbox.observer'] + d['match.observer']} echartResize=${d['echart.resize']}`;
leaves.forEach((d, i) => console.log(`RESIZE away#${i + 1}: ${show(d)} total=${total(d)}`));
returns.forEach((d, i) => console.log(`RESIZE back#${i + 1}: ${show(d)} total=${total(d)}`));

// Hidden match: no clicks, no focus. The wrapper carries the warm-hidden rule (visibility:hidden,
// pointer-events:none, out of flow) and inert, so its controls are unreachable.
await switchTo('#/library');
check('away: the hidden match wrapper is inert', wrapper()?.inert === true, `inert=${wrapper()?.inert}`);
check('away: the hidden match wrapper is aria-hidden', wrapper()?.getAttribute('aria-hidden') === 'true', `aria=${wrapper()?.getAttribute('aria-hidden')}`);
await switchTo('#/match/3');
check('back: the match wrapper is interactive again', wrapper()?.inert !== true && wrapper()?.getAttribute('aria-hidden') === null);

// A burst (five observer callbacks per observer, as a window drag reports) coalesces: one
// resize per chart, not one per callback.
{
  const before = resizeProbeCounts();
  for (let k = 0; k < 5; k++) for (const ro of [...observers]) ro.cb([], ro);
  await sleep(80);
  const after = resizeProbeCounts();
  const burstResizes = (after['echart.resize'] || 0) - (before['echart.resize'] || 0);
  check('a 5-callback burst per chart does one resize per chart (rAF coalescing)', burstResizes === charts, `resizes=${burstResizes} charts=${charts}`);
}

// The per-switch bound (the fix): a route switch causes at most a small number of resize
// callbacks and chart resizes, however many charts the match carries.
const BOUND = 2;
for (const [i, d] of [...leaves, ...returns].entries()) {
  check(`switch ${i + 1}: resize callbacks + chart resizes <= ${BOUND}`, total(d) <= BOUND, `total=${total(d)}`);
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
