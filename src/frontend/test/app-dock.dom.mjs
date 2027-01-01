import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for App's replay keep-alive dock (the mini-player panel —
// src/App.svelte's .rp-keepalive wrapper): the wrapper's ONE expand path
// (click + Enter/Space on the collapsed panel), the close (X) button's
// event isolation (it must close and NEVER also fire the wrapper's
// expand handlers) and the keep-alive transitions around them.
//
// Section A — off the replay route there is no dock; the replay route
// mounts the instance EXPANDED (no DOCK X: the top bar owns its own
// Close · Minimize · Theater cluster — Replay's contract, pinned in
// replay.dom.mjs — while this .rp-keepalive-close dock X stays
// collapsed-only) and pins the fresh-entry mount count.
// Section B — a same-id match route COLLAPSES the same instance (no
// remount — the keep-alive), the X appears only while collapsed, and the
// wrapper's own handlers are the positive controls: a click or Enter on
// the WRAPPER itself expands (so the isolation pins below are
// meaningful — the harness can see an expansion when one happens).
// Section C — the X's isolation: Enter dispatched on the X never
// reaches the wrapper's onDockKey (the hash does not move), and a
// click closes (alive = null → the wrapper unmounts, the route stays).
// Section D — reopening after a close is a FRESH entry (the kept
// instance was really destroyed: the stub Replay re-mounts), the
// onClose prop App hands Replay IS this teardown (invoking it destroys,
// never docks), and style.css carries the .rp-keepalive-close rule
// (jsdom has no layout,
// so the rule's APPLICATION is what is pinned — never pixel geometry).
// Section E — the collapsed dock's caption-flush CSS: the inherited
// 10px column gap the mini panel zeroes (frame flush to .rp-mini-bar),
// characterized against the expanded rhythm it must not change.
// Section F — the displaced-view overlay (App's derived viewRoute): the
// view beneath the expanded replay stays MOUNTED + inert, minimize
// hands it back with NO remount (the section's THE pin), close tears
// down only the overlay/instance, back-absent entries keep today's
// nothing-beneath behavior, and the overlay/collapsed CSS rules are
// source-pinned (jsdom has no layout AND does not reflect el.inert to
// an attribute, so the IDL property + the rules are the observables).
// Section G — the Match sidebar tab (L4, 2026-11-16): the session memory
// (App's lastMatchHash) resolves the tab's click back to the FULL
// remembered hash — path AND query — and style.css's disabled/hover
// rules are source-pinned (jsdom has no layout and never applies :hover).
// The BOOT leg of the same feature (the tab disabled while no match has
// been opened — the one moment the memory is empty) is pinned right
// after the mount, before section A.
// Section I — the floating background-work indicator (owner 2026-11-17):
// App's .wk-pill over lib/workstate.svelte.js — job-progress brings the
// pill up with its determinate chip point, the ✕ hides the INDICATOR
// while the job keeps running (same-source updates never re-show a
// dismissed pill), a NEW source does re-show it (a non-metric one —
// metric work sits behind its 2 s spool, pinned below), the metric spool
// keeps a burst hidden inside its window and then shows the steady
// indeterminate "computing" chip, the last job-done hides
// only after the settle window (resetting dismissal so the next run
// shows fresh), a held failure opens the pill with the failed chip and
// is never settled away (the ✕ dismisses it), and style.css's fixed
// bottom-right corner default, its keep-alive → bottom-left step-aside
// and the z-45 ladder are source-pinned (jsdom has no layout —
// the rules are the pin).
//
// SCOPE: App's wiring only. The views are inert stubs (Replay's stub
// counts mounts and mirrors the App-passed props as data attributes) —
// every view's own contract lives in its own driver (replay.dom.mjs,
// library.dom.mjs, …). The nav/router/keepalive layer is the REAL pure
// source, copied verbatim with its relative layout intact.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it. From frontend/ run:
//   node --test test/app-dock.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';

const { JSDOM } = await import('jsdom');
const { compile, compileModule } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync, readdirSync, existsSync } = await import('node:fs');
const { join } = await import('node:path');
const { pathToFileURL } = await import('node:url');

// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable") — the
// same redirect replay.dom.mjs uses, applied before any compiled
// component imports svelte. The generated bindings App.svelte links
// (AppService) resolve through the shared test stub — this driver never
// calls into them (only the resize report would, and jsdom never fires
// it). Hooks are per-process; this file runs under `node --test` in its
// own process.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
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

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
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

// Inert stand-ins: nothing in this driver's stub graph draws or fetches,
// but the copied lib tree may reference them — surprises become no-ops.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
globalThis.fetch = async () => ({ ok: false, arrayBuffer: async () => new ArrayBuffer(0) });

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// --- Build App's module tree in a cache dir ---------------------------------
const dir = freshCache('app-dock');
mkdirSync(join(dir, 'lib', 'views'), { recursive: true });
mkdirSync(join(dir, 'lib', 'components'), { recursive: true });

// The REAL pure layer App links (router/nav/keepalive + their transitive
// imports — nav → router + replay/landmarks → rounds/fmt/teams, all
// pure): the whole src/lib .js tree is copied with its relative layout
// intact, so every relative import resolves without import chasing. No
// real view source goes in — the views are stubbed below.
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

// Stub views/components — inert markup. runes:true so `export const`
// (the maybePrompt App calls) and $props() are unambiguous; the props
// App passes are either declared (Replay) or read straight off the props
// object (the openDocs wiring the header `?` rides in on).
const compileSvelte = (src, filename, out, opts = {}) =>
  writeFileSync(out, compile(src, { filename, generate: 'client', ...opts }).js.code);
const writeStub = (rel, src) => {
  const sveltePath = join(dir, rel);
  writeFileSync(sveltePath, src);
  compileSvelte(src, rel, sveltePath.replace(/\.svelte$/, '.js'), { runes: true });
};
for (const name of [
  'Library', 'Match', 'Settings', 'Builder', 'SqlConsole', 'Explorer',
  'Reports', 'ReportsBuilder', 'ComponentBuilder', 'Profiles', 'PlayerProfile',
  'ZoneSetEditor', 'AnalysisPrimitives', 'Maps', 'MapView',
]) {
  // Per-view MOUNT counter (section F): the displaced-view overlay's
  // THE pin is that an expand → minimize round trip does NOT remount
  // the view beneath the overlay — the counter is the observable (it
  // survives unmounts; it counts construction, not presence).
  writeStub(
    `lib/views/${name}.svelte`,
    `<script>
  let props = $props();
  globalThis.__viewMounts = globalThis.__viewMounts || {};
  globalThis.__viewMounts['${name}'] = (globalThis.__viewMounts['${name}'] || 0) + 1;
  // Which App-passed props the mount received: the header \`?\` handler
  // (openDocs) is undefined until App hands the view its own copy.
  globalThis.__viewOpenDocs = globalThis.__viewOpenDocs || {};
  globalThis.__viewOpenDocs['${name}'] = typeof props.openDocs === 'function';
</script>
<div class="stub-view stub-${name}" />
`,
  );
}
// Replay — the kept-alive component: the mount counter is THE observable
// of fresh-vs-kept (a close must destroy the instance; a keep-alive
// round trip must not remount), and the App-passed props surface as data
// attributes (active flips across the dock round trip).
writeStub(
  'lib/views/Replay.svelte',
  `<script>
  let { id = 0, query = {}, nav = () => {}, active = true, onClose = null, onMinimize = null, miniStep = 0 } = $props();
  globalThis.__replayMounts = (globalThis.__replayMounts || 0) + 1;
  // The teardown half of the TOPBAR Close: App hands Replay its own
  // closeReplay through this prop (replay.dom.mjs pins the real button
  // calling it; section D here exercises the prop against App's wiring).
  globalThis.__replayClose = (e) => onClose?.(e);
  // The Minimize half (Replay's minimize(): the dock hook, then the nav
  // back to the origin — the harness drives the hook, then the nav).
  globalThis.__replayMinimize = () => onMinimize?.();
</script>
<div class="stub-replay" data-id={String(id)} data-active={String(active)} data-ministep={String(miniStep)} />
`,
);
// MapPackPrompt — App calls mapPackPrompt?.maybePrompt() on mount (the
// real component exports it; the stub's export is a no-op).
// Each maybePrompt call is counted on globalThis.__maybePromptCalls: section
// H pins that App makes it exactly once, AFTER the health answer (the
// prompt is mounted only inside the healthy shell).
writeStub(
  'lib/components/MapPackPrompt.svelte',
  `<script>
  export const maybePrompt = () => {
    globalThis.__maybePromptCalls = (globalThis.__maybePromptCalls || 0) + 1;
  };
</script>
<div class="stub-mappackprompt" />
`,
);
// Degraded — App mounts it INSTEAD of the shell when the health check
// reports a damaged library (section H).
writeStub(
  'lib/components/Degraded.svelte',
  `<script>
  let { health = null } = $props();
</script>
<div class="stub-degraded" data-ok={String(health?.ok ?? '')} />
`,
);
// DocsPopup — App mounts it unconditionally with the transient
// open/section/token/onClose props (this driver stubs every overlay;
// the popup's own contract lives in test/docs.dom.mjs). Without this
// stub App's blanket `./lib/components/*.svelte → .js` rewrite would
// point at a bundle this cache never writes and the mount would fail.
writeStub(
  'lib/components/DocsPopup.svelte',
  `<script>
  let { open = false, section = null, token = 0, onClose = () => {} } = $props();
</script>
{#if open}<div class="stub-docspopup" data-section={section ?? ''} />{/if}
`,
);

// UpdateDialog — App mounts it once, held back by setupActive; this driver
// stubs it (the dialog's own contract lives in test/update-dialog.dom.mjs).
writeStub(
  'lib/components/UpdateDialog.svelte',
  `<script>
  let { blocked = false } = $props();
</script>
<div class="stub-updatedialog" data-blocked={String(blocked)} />
`,
);

// SavingDialog — App mounts it once, always; this driver stubs it the same
// way (the dialog's own contract lives in test/saving-dialog.dom.mjs).
writeStub(
  'lib/components/SavingDialog.svelte',
  `<div class="stub-savingdialog" />
`,
);

// App.svelte → its ./lib/**/*.svelte imports resolve to the stubs above
// (rewritten to .js like every other harness); everything else (svelte,
// the bindings, the real pure lib files) resolves through the hooks /
// the copied tree. StatusChip is the ONE real component App links now —
// the floating background-work indicator renders it inline (a leaf, no
// imports → local bundle, exactly builder.dom.mjs's discipline), written
// where the blanket rewrite points (lib/components/StatusChip.js).
compileSvelte(
  readFileSync('src/lib/components/StatusChip.svelte', 'utf8'),
  'StatusChip.svelte',
  join(dir, 'lib', 'components', 'StatusChip.js'),
);
// Every other view or component App imports gets the same inert stub. The list above is
// hand-written, so App's own import list is the source of truth: a view App gains (the
// Utility library) is stubbed here rather than missing from the cache.
for (const [, kind, name] of readFileSync('src/App.svelte', 'utf8').matchAll(/from '\.\/lib\/(views|components)\/(\w+)\.svelte'/g)) {
  const rel = `lib/${kind}/${name}.svelte`;
  if (existsSync(join(dir, rel.replace(/\.svelte$/, '.js')))) continue;
  writeStub(rel, `<div class="stub-${name.toLowerCase()}" />\n`);
}
const appSrc = readFileSync('src/App.svelte', 'utf8').replace(
  /from '(\.\/lib\/(?:views|components)\/\w+)\.svelte'/g,
  "from '$1.js'",
);
compileSvelte(appSrc, 'App.svelte', join(dir, 'App.js'));

// --- Mount and drive the router ---------------------------------------------
const { mount } = await import('svelte');
const sleep = (ms = 60) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const pressEnter = (el) =>
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
// One navigation: set the hash and let App's hashchange handler flush.
const go = async (hash) => {
  location.hash = hash;
  await sleep();
};
// minimize: Replay's Minimize = the dock hook, then the back-origin nav.
const minimizeTo = async (hash) => {
  globalThis.__replayMinimize?.();
  await go(hash);
};
const wrapper = () => document.querySelector('.rp-keepalive');
const closeBtn = () => wrapper()?.querySelector('.rp-keepalive-close');
const stubReplay = () => document.querySelector('.stub-replay');
const mounts = () => globalThis.__replayMounts || 0;
const viewHost = () => document.querySelector('.app-views');
const viewMounts = (name) => (globalThis.__viewMounts || {})[name] || 0;

// Section H drives the library health answer by hand: GetLibraryHealth
// stays pending until the test resolves it, so the boot order is observable.
// APP_HEALTH=degraded runs the damaged-library variant (a separate process:
// the rest of this driver assumes the healthy shell).
const DEGRADED = process.env.APP_HEALTH === 'degraded';
const { handlers: bindingHandlers } = await import(
  pathToFileURL(join('test', 'stubs', 'bindings.mjs')).href
);
let answerHealth;
bindingHandlers.GetLibraryHealth = () =>
  new Promise((resolve) => {
    answerHealth = resolve;
  });

// Compile/link/mount failure below would otherwise be swallowed by the
// uncaughtException handler and exit 0 — fail loudly instead.
try {
  const mod = await import(pathToFileURL(join(dir, 'App.js')).href);
  const target = document.createElement('div');
  document.body.appendChild(target);
  mount(mod.default, { target });
} catch (e) {
  console.error('APP MOUNT FAILED: ' + (e && e.stack ? e.stack : e));
  process.exit(1);
}
await sleep(); // onMount: the hashchange listener is registered

// H (boot order of the CS2 data screen): the prompt is NOT probed before the
// health answer (the shell is not mounted yet), then probed exactly once after
// a healthy answer, or never for a degraded library (no prompt is mounted).
{
  const probes = () => globalThis.__maybePromptCalls || 0;
  check('H: no shell or prompt probe before the health answer', probes() === 0 && !document.querySelector('.shell .sidebar'), `probes=${probes()}`);
  answerHealth(
    DEGRADED
      ? { ok: false, message: 'damaged', detail: '', canReset: true, restart: false }
      : { ok: true, message: '', detail: '', canReset: false, restart: false },
  );
  await sleep();
  if (DEGRADED) {
    check('H: degraded library mounts the Degraded panel, not the shell', !!document.querySelector('.stub-degraded') && !document.querySelector('.shell .sidebar'));
    check('H: degraded library probes no prompt (no MapPackPrompt mounted)', probes() === 0, `probes=${probes()}`);
    console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
    process.exit(failures || errors.length ? 1 : 0);
  }
  check('H: healthy library probes the prompt exactly once, after the answer', probes() === 1, `probes=${probes()}`);
  check('H: the shell mounts on the healthy answer', !!document.querySelector('.shell .sidebar'));
}

// L4 (R2, 2026-11-16): the Match sidebar tab's session memory — pinned at
// BOOT, the ONE moment the memory is still empty (once a match has been
// opened this session it never empties again; the empty/invalid legs of
// isNavEnabled are pure-unit pins in nav.test.js). The tab explains its
// disabled state in the tooltip (strings/common.js navMatchDisabled).
const navBtn = (label) =>
  [...document.querySelectorAll('.sidebar .nav-item')].find(
    (b) => b.getAttribute('aria-label') === label,
  );
{
  const match = navBtn('Match');
  const lib = navBtn('Library');
  check(
    'boot on the Library: the Match tab is DISABLED with its why-tooltip',
    match?.disabled === true && match?.getAttribute('title') === 'Open a match first',
    `${match?.disabled} / ${match?.getAttribute('title')}`,
  );
  check(
    'boot on the Library: the Library tab beside it is enabled',
    lib?.disabled === false,
    `disabled=${lib?.disabled}`,
  );
  check(
    'boot on the Library: the Profiles tab is enabled too (its memory policy is fallback — the directory is always a target)',
    navBtn('Profiles')?.disabled === false,
    `disabled=${navBtn('Profiles')?.disabled}`,
  );
}

// Boot adopts no match or profile warm target (lib/warm.js): the staggered view
// panes are the whole warm pass, so no Match is mounted at boot (an unbound Match
// would read with match id 0 and show "a match id is required"), and the first
// real match route mounts it once, with no stray error and no stuck busy.
console.log('Warm. an empty library mounts no Match at boot, and a real match route mounts one cleanly');
check(
  'boot on an empty library: no kept Match is mounted (boot adopts no warm target)',
  viewMounts('Match') === 0 && !document.querySelector('.stub-view.stub-Match'),
  `Match mounts=${viewMounts('Match')}`,
);
await go('#/match/3');
check('the real match route mounts the Match view once', viewMounts('Match') === 1, `Match mounts=${viewMounts('Match')}`);
check(
  'the match view opens with no "a match id is required" text on screen',
  !document.body.textContent.includes('a match id is required'),
  'error text present',
);
check('the match view opens with no stuck .load-busy', !document.querySelector('.load-busy'), 'a .load-busy is still shown');
check('the route landed on the match view', location.hash === '#/match/3', location.hash);

// The warm set (lib/warm.js): one pane mounts per adaptive step until every
// WARM_VIEWS entry has mounted hidden. The stub views count mounts, so the two
// list views the owner asked about are observable here — the Maps directory and
// the Analysis primitives view each mounted EXACTLY ONCE (nothing else in this driver
// routes to them), and, the route being a match, every warm pane is hidden. The
// stepper runs on real timers, so poll to completion instead of sleeping a fixed
// budget (a loaded machine stretches every step).
const { WARM_VIEWS: warmViews } = await import(
  pathToFileURL(join(dir, 'lib', 'warm.js')).href
);
console.log('Warm set: every view in WARM_VIEWS mounts hidden, one pane per step');
// A test wait budget, not a product timing: the adaptive gap has no fixed ms.
const warmDeadline = Date.now() + 15000;
while (
  document.querySelectorAll('.warm-pane').length < warmViews.length &&
  Date.now() < warmDeadline
) {
  await sleep(50);
}
check(
  'the warm pass mounted one pane per WARM_VIEWS entry',
  document.querySelectorAll('.warm-pane').length === warmViews.length,
  `${document.querySelectorAll('.warm-pane').length} of ${warmViews.length}`,
);
check(
  'every warm pane is hidden (the current route is a match, which is not one)',
  document.querySelectorAll('.warm-pane:not(.warm-hidden)').length === 0,
  `${document.querySelectorAll('.warm-pane:not(.warm-hidden)').length} shown`,
);
check('the Maps directory warmed (its stub mounted once)', viewMounts('Maps') === 1, `Maps mounts=${viewMounts('Maps')}`);
// The header `?` wiring: App must HAND each view the openDocs its
// HelpButton calls — without it the button is a dead affordance (the
// view's own default would swallow the click).
check(
  'App hands the Maps view its openDocs (the header `?` handler)',
  globalThis.__viewOpenDocs?.Maps === true,
  String(globalThis.__viewOpenDocs?.Maps),
);
check(
  'App hands the Profiles view its openDocs (the header `?` handler)',
  globalThis.__viewOpenDocs?.Profiles === true,
  String(globalThis.__viewOpenDocs?.Profiles),
);
check(
  'the Analysis primitives view warmed (its stub mounted once)',
  viewMounts('AnalysisPrimitives') === 1,
  `AnalysisPrimitives mounts=${viewMounts('AnalysisPrimitives')}`,
);

console.log('A. off the replay route there is no dock; the replay route mounts the instance (no DOCK X — the top bar cluster is Replay\'s own)');
check('no keep-alive wrapper on the library route', !wrapper(), wrapper() ? 'wrapper present' : '');
check(
  'the stub Replay is not mounted either',
  !stubReplay(),
  stubReplay() ? 'stub present' : '',
);
await go('#/replay/1');
check(
  'the replay route mounts the instance EXPANDED (no mini class)',
  !!wrapper() && !wrapper().classList.contains('rp-keepalive-mini'),
  wrapper() ? wrapper().className : 'no wrapper',
);
check('no DOCK close X on the full replay view (the top bar cluster is Replay\'s own — pinned in replay.dom.mjs)', !closeBtn(), closeBtn() ? 'X present' : '');
check('fresh entry: the stub Replay mounted once', mounts() === 1, `mounts=${mounts()}`);
check(
  'the instance reads ACTIVE on the replay route',
  stubReplay()?.getAttribute('data-active') === 'true',
  stubReplay()?.getAttribute('data-active'),
);

console.log('B. a same-id match route collapses the SAME instance (keep-alive) and the X appears only while collapsed');
await minimizeTo('#/match/1');
check(
  'collapsed: the wrapper wears the mini class',
  wrapper()?.classList.contains('rp-keepalive-mini'),
  wrapper() ? wrapper().className : 'no wrapper',
);
check(
  'keep-alive: the SAME instance survives the round trip (no remount)',
  mounts() === 1,
  `mounts=${mounts()}`,
);
check(
  'the instance reads INACTIVE over the match view',
  stubReplay()?.getAttribute('data-active') === 'false',
  stubReplay()?.getAttribute('data-active'),
);
check(
  'the wrapper keeps its expand affordance (role=button + label)',
  wrapper()?.getAttribute('role') === 'button' &&
    wrapper()?.getAttribute('aria-label') === 'Expand replay',
  `${wrapper()?.getAttribute('role')} / ${wrapper()?.getAttribute('aria-label')}`,
);
check('the close X renders ONLY while collapsed', !!closeBtn(), closeBtn() ? 'X present' : 'no X');
check(
  'the X is labelled Close replay and explains the reload',
  closeBtn()?.getAttribute('aria-label') === 'Close replay' &&
    /reloads when reopened/.test(closeBtn()?.getAttribute('title') || ''),
  `${closeBtn()?.getAttribute('aria-label')} / ${closeBtn()?.getAttribute('title')}`,
);
check('the X carries the codicon glyph', !!closeBtn()?.querySelector('.codicon-close'));
// Positive controls: the wrapper's OWN handlers expand (click and
// Enter/Space) — so section C's "nothing happened" pins prove the X's
// isolation, not a dead handler.
click(wrapper());
await sleep();
check(
  'positive control: clicking the wrapper expands (hash → #/replay/1?back=…)',
  location.hash.startsWith('#/replay/1') && !closeBtn(),
  location.hash,
);
check('expanding keeps the SAME instance (no remount)', mounts() === 1, `mounts=${mounts()}`);
await minimizeTo('#/match/1');
pressEnter(wrapper());
await sleep();
check(
  'positive control: Enter on the wrapper expands (onDockKey)',
  location.hash.startsWith('#/replay/1') && !closeBtn(),
  location.hash,
);
check('Enter-expanding keeps the SAME instance', mounts() === 1, `mounts=${mounts()}`);

console.log("C. the X's event isolation: Enter closes-never-expands, a click closes and stays");
await minimizeTo('#/match/1');
const xBefore = closeBtn();
check('the X is there for the isolation round', !!xBefore, 'no X');
pressEnter(xBefore);
await sleep();
check(
  "Enter on the X never reaches the wrapper's onDockKey (hash unchanged)",
  location.hash === '#/match/1',
  location.hash,
);
check(
  'the dock is still collapsed after the keydown (no expand)',
  wrapper()?.classList.contains('rp-keepalive-mini'),
  wrapper() ? wrapper().className : 'no wrapper',
);
check(
  'the instance is still alive after the keydown (Enter closes only via the button click)',
  mounts() === 1 && !!stubReplay(),
  `mounts=${mounts()}`,
);
click(xBefore);
await sleep();
check('clicking the X closes the dock (alive = null → the wrapper unmounts)', !wrapper(), wrapper() ? 'wrapper present' : 'gone');
check('the instance was destroyed (the stub Replay unmounted)', !stubReplay(), stubReplay() ? 'stub present' : 'gone');
check('the user stays on the match route', location.hash === '#/match/1', location.hash);

console.log('D. reopening after a close is a FRESH entry (no instance ever existed); the onClose prop shares the teardown');
await go('#/replay/1');
check('the wrapper is back on the replay route', !!wrapper(), 'no wrapper');
check('FRESH: the stub Replay mounted a SECOND time', mounts() === 2, `mounts=${mounts()}`);
check('expanded again: no X', !closeBtn(), closeBtn() ? 'X present' : '');
check(
  'style.css pins .rp-keepalive-close to the panel top-right (jsdom has no layout — the rule is the pin)',
  /\.rp-keepalive-close\s*\{[^}]*position:\s*absolute[^}]*\btop:\s*6px[^}]*\bright:\s*6px/s.test(
    readFileSync('public/style.css', 'utf8'),
  ),
  'no absolute top:6px right:6px .rp-keepalive-close rule',
);

// The TOPBAR Close reaches the same teardown through the onClose prop
// App passes down (closeReplay — never forked): the exit half is
// Replay's goBack (its destination is pinned in replay.dom.mjs; it runs
// BEFORE onClose so query.back is still live), so here the teardown
// half alone must destroy exactly like the dock X did — NOT collapse (a
// dock would keep the wrapper alive), route untouched, next entry fresh.
await minimizeTo('#/match/1'); // compose with the exit half: land on the match route first
check(
  'collapsed for the prop-teardown leg (the keep-alive holds)',
  wrapper()?.classList.contains('rp-keepalive-mini'),
  wrapper() ? wrapper().className : 'no wrapper',
);
globalThis.__replayClose(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check(
  'the onClose prop IS the dock teardown (alive = null → the wrapper is GONE, not docked)',
  !wrapper(),
  wrapper() ? `wrapper "${wrapper().className}" survived` : 'gone',
);
check(
  'the prop itself never navigates (the exit half is Replay goBack)',
  location.hash === '#/match/1',
  location.hash,
);
await go('#/replay/1');
check(
  'entry after the prop teardown is FRESH again (a third mount)',
  mounts() === 3 && !!wrapper() && !wrapper().classList.contains('rp-keepalive-mini'),
  `mounts=${mounts()}`,
);

// --- (E): the collapsed dock's caption sits FLUSH against the frame -------
// jsdom has no layout, so the RULES are the pins (the .rp-keepalive-close
// precedent in section D). The dead gap between the frozen frame and
// .rp-mini-bar was .replay-main's inherited 10px flex gap: at full size
// it separates the topbar / stage / transport lines (harmless, wanted),
// but while collapsed those siblings unmount and it became dead space
// above the caption. The dock zeroes it INSIDE the mini panel only — the
// expanded rhythm is characterized right beside it, so a regression that
// moves the spacing in EITHER direction fails.
console.log('E. collapsed dock: the frame sits flush against the caption (CSS rules — jsdom has no layout)');
const cssE = readFileSync('public/style.css', 'utf8');
check(
  'the inherited spacing is characterized: .replay-main keeps its 10px column gap (the expanded rhythm)',
  /\.replay-main\s*\{[^}]*gap:\s*10px/s.test(cssE),
  'no .replay-main { gap: 10px } rule',
);
check(
  'the collapsed dock zeroes that gap WHEN THE FRAME IS PRESENT (flush frame → caption; the loading/error states keep their spacing)',
  /\.rp-keepalive-mini\s+\.replay-main:has\(>\s*\.replay-body\)\s*\{[^}]*gap:\s*0/s.test(cssE),
  'no .rp-keepalive-mini .replay-main:has(> .replay-body) { gap: 0 } rule',
);
check(
  'the caption styles its real play/pause control (the retired ▶ marker class is gone)',
  /\.rp-mini-toggle\s*\{/.test(cssE) && !/\.rp-mini-resume\s*\{/.test(cssE),
  'expected a .rp-mini-toggle rule and NO .rp-mini-resume rule',
);

// --- (F): the displaced-view overlay ---------------------------------------
// Option A: expanding the dock over a ?back= origin must NOT destroy the
// view beneath — it stays MOUNTED under .rp-keepalive-cover and inert
// (App's derived viewRoute), minimize hands it back with NO remount (THE
// pin), close tears down only the overlay/instance, and a back-absent
// entry keeps today's nothing-beneath behavior (minimize mounts fresh).
// jsdom has no layout AND does not implement inert's attribute
// reflection (el.inert = true is an expando there), so the IDL property
// — which both WebView targets reflect onto the attribute — is the
// observable, and the CSS rules are the source pins (section D/E
// precedent: the rule's APPLICATION is what is pinned, never pixels).
console.log('F. displaced-view overlay: the preserved view stays mounted + inert; minimize never remounts');
const host = viewHost();
check('the chain host exists (a persistent wrapper — never remounted)', !!host, host ? '' : 'no .app-views');
// The kept match and profile stay mounted in .app-views (inert while the
// overlay is up, never under .rp-keepalive): the overlay covers no view.
check(
  'back-absent entry: NO view is mounted under the overlay (kept views sit inert in .app-views)',
  !document.querySelector('.rp-keepalive .stub-view'),
  document.querySelector('.rp-keepalive .stub-view') ? 'a view stub is under the overlay' : '',
);
check(
  'back-absent entry: the empty host is still inert while the overlay is up',
  host?.inert === true,
  `host.inert=${host?.inert}`,
);

// back-absent minimize falls back to goBack's /match/:id. The match view is
// kept mounted, so the same match is reused — never remounted.
const mSameMatch = viewMounts('Match');
await minimizeTo('#/match/1');
check(
  'back-absent minimize reuses the kept match view (no remount)',
  viewMounts('Match') === mSameMatch,
  `Match mounts ${mSameMatch} → ${viewMounts('Match')}`,
);
check('inert is gone once the overlay is down', viewHost()?.inert !== true, `host.inert=${viewHost()?.inert}`);
check('the route landed on the match view', location.hash === '#/match/1', location.hash);

// THE round trip: expand over ?back= → the SAME Match instance is
// preserved beneath (expand never remounts it) and the host goes inert.
const mKept = viewMounts('Match');
wrapper()?.blur(); // make the focus pin meaningful (focus was parked on the dock)
await sleep();
click(wrapper());
await sleep();
check('expanded: the hash carries the back origin', location.hash.startsWith('#/replay/1?back='), location.hash);
check(
  'expanded: the displaced match view is still MOUNTED beneath the overlay',
  !!document.querySelector('.stub-view.stub-Match'),
  document.querySelector('.stub-view.stub-Match') ? '' : 'underlying unmounted',
);
check(
  'expanded: expand did NOT remount the underlying view (same instance)',
  viewMounts('Match') === mKept,
  `Match mounts ${mKept} → ${viewMounts('Match')}`,
);
check('expanded: the host is inert under the overlay', viewHost()?.inert === true, `host.inert=${viewHost()?.inert}`);
check(
  'expanded: focus landed on the overlay container (tabindex -1)',
  document.activeElement === wrapper(),
  `activeElement=${document.activeElement?.className || document.activeElement?.nodeName}`,
);

// THE pin: minimize (goBack's exact destination — '/' + back, the very
// string viewRoute parsed at expand) → same branch, same props → the
// displaced instance BECOMES the live view: no remount, inert off.
await minimizeTo('#/match/1');
check(
  'MINIMIZE: the underlying view did NOT remount (THE pin)',
  viewMounts('Match') === mKept,
  `Match mounts ${mKept} → ${viewMounts('Match')}`,
);
check('minimize: inert is gone', viewHost()?.inert !== true, `host.inert=${viewHost()?.inert}`);
check('minimize: the route is the back origin', location.hash === '#/match/1', location.hash);
check(
  'minimize: the instance collapsed into the dock (mini class, no overlay class)',
  wrapper()?.classList.contains('rp-keepalive-mini') && !wrapper()?.classList.contains('rp-keepalive-cover'),
  wrapper() ? wrapper().className : 'no wrapper',
);

// Close: the real order is Replay's Close = goBack FIRST (exit half) then
// the onClose teardown — by teardown time the underlying view is already
// the live route, so alive=null tears down ONLY the overlay/instance.
click(wrapper());
await sleep();
check('re-expanded for the close leg', location.hash.startsWith('#/replay/1?back='), location.hash);
check(
  're-expand again preserved the same underlying instance',
  viewMounts('Match') === mKept,
  `Match mounts ${mKept} → ${viewMounts('Match')}`,
);
await minimizeTo('#/match/1'); // Close's exit half (goBack)
const mBeforeClose = viewMounts('Match');
globalThis.__replayClose(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check(
  'close: the overlay/instance is torn down (wrapper + stub gone)',
  !wrapper() && !stubReplay(),
  `${wrapper() ? 'wrapper' : ''} ${stubReplay() ? 'stub' : ''}`.trim() || 'gone',
);
check(
  'close: the underlying view survived untouched (no remount, already live)',
  viewMounts('Match') === mBeforeClose && !!document.querySelector('.stub-view.stub-Match'),
  `Match mounts ${mBeforeClose} → ${viewMounts('Match')}, mounted=${!!document.querySelector('.stub-view.stub-Match')}`,
);
check('close: the route stays on the match view', location.hash === '#/match/1', location.hash);

// CSS source pins (jsdom has no layout — the RULES are the pins): the
// overlay rule exists with its fixed content-area geometry, and the
// collapsed dock rule keeps its own fixed panel (the wrapper gained a
// class; no existing rule was repurposed — sections A–E stay green).
const cssF = readFileSync('public/style.css', 'utf8');
check(
  'style.css: the overlay rule is position:fixed with the content-area numbers (left 52px = sidebar, padding 16/20 = .content)',
  /\.rp-keepalive\.rp-keepalive-cover\s*\{[^}]*position:\s*fixed[^}]*left:\s*52px[^}]*padding:\s*16px 20px/s.test(cssF),
  'no .rp-keepalive.rp-keepalive-cover { position:fixed; left:52px; padding:16px 20px } rule',
);
check(
  'style.css: the collapsed dock rule is its own fixed panel, width from the size variable (320px minimum)',
  /\.rp-keepalive\.rp-keepalive-mini\s*\{[^}]*position:\s*fixed[^}]*width:\s*var\(--rp-mini-w,\s*320px\)/s.test(cssF),
  'the .rp-keepalive.rp-keepalive-mini fixed panel rule changed',
);
check(
  'style.css: the base rule is still display:contents (the ACTIVE in-flow state survived)',
  /\.rp-keepalive\s*\{\s*display:\s*contents/s.test(cssF),
  'no .rp-keepalive { display: contents } rule',
);
// The hover cue covers the RENDER only: it is sized to its containing stage
// (inset 0), never from --rp-mini-h (the whole panel height, caption
// included), and it lights up on the stage's hover, not the panel's.
check(
  'style.css: the expand cue fills its stage (inset 0), is not sized from --rp-mini-h, and shows on .replay-stage:hover',
  /\.rp-mini-expand-cue\s*\{[^}]*inset:\s*0[^}]*\}/s.test(cssF) &&
    !/\.rp-mini-expand-cue\s*\{[^}]*rp-mini-h/s.test(cssF) &&
    /\.rp-keepalive-mini\s+\.replay-stage:hover\s+\.rp-mini-expand-cue\s*\{[^}]*opacity:\s*1/s.test(cssF),
  'the .rp-mini-expand-cue rules changed (stage-sized cue, stage hover trigger)',
);

console.log('G. the Match sidebar tab (L4): the session memory resolves the click, and the disabled state is styled');
// The remembered target is the FULL hash — tab AND query, so the return
// trip lands exactly where the user left off.
await go('#/match/5/scoreboard?roundFrom=3&roundTo=7');
const matchTab = navBtn('Match');
check(
  'on a match route the Match tab is enabled and lit',
  matchTab?.disabled === false && matchTab?.classList.contains('active'),
  `${matchTab?.disabled} / ${matchTab?.className}`,
);
await go('#/profiles');
check(
  'away from the match the tab stays ENABLED (the session memory holds) and only Profiles lights up',
  navBtn('Match')?.disabled === false && !navBtn('Match')?.classList.contains('active') &&
    navBtn('Profiles')?.classList.contains('active'),
  `${navBtn('Match')?.disabled} / ${navBtn('Match')?.className} / ${navBtn('Profiles')?.className}`,
);
click(navBtn('Match'));
await sleep();
check(
  'clicking it returns to the remembered FULL hash (tab + query, via resolveNavTarget)',
  location.hash === '#/match/5/scoreboard?roundFrom=3&roundTo=7',
  location.hash,
);
// jsdom has no layout and never applies :hover, so the RULES are the pins
// (the .rp-keepalive-close precedent in section D): a disabled action is
// greyed, and its hover wash is neutralized — WebKit matches :hover on a
// disabled button, hence the :not(:disabled) on the hover rule.
check(
  'style.css: a disabled nav item is greyed (muted, no pointer) after the active rule',
  /\.nav-item:disabled\s*\{[^}]*background:\s*none[^}]*color:\s*var\(--muted\)[^}]*cursor:\s*default/s.test(cssF),
  'no .nav-item:disabled { background:none; color:var(--muted); cursor:default } rule',
);
check(
  'style.css: the nav hover wash is neutralized for a disabled item',
  /\.nav-item:hover:not\(:disabled\)/.test(cssF),
  'no .nav-item:hover:not(:disabled) rule',
);

console.log('H. the Profiles sidebar tab (N7): the session memory remembers the last place in the tab');
// Enter the family with a full hash (path + query), leave it, then the
// click must return to that exact hash through the SAME resolveNavTarget
// the rail uses.
await go('#/player/76561198012345678?back=match/5/scoreboard');
await go('#/library');
click(navBtn('Profiles'));
await sleep();
check(
  'clicking Profiles away from the family returns to the remembered FULL hash (the player page + its query)',
  location.hash === '#/player/76561198012345678?back=match/5/scoreboard',
  location.hash,
);

console.log('I. the floating background-work indicator (workstate → App .wk-pill)');
// The SAME module instances App links: workstate from the copied tree,
// the event bus through the driver's @wailsio/runtime stub (fire()).
const work = await import(pathToFileURL(join(dir, 'lib', 'workstate.svelte.js')).href);
const { fire } = await import(pathToFileURL(join('test', 'stubs', 'wails-runtime.mjs')).href);
const cssI = readFileSync('public/style.css', 'utf8');
const pill = () => document.querySelector('.wk-pill');

work.resetWorkState();
await sleep();
check('no pill while nothing is running', !pill());

fire('spectra:job-progress', { jobId: 901, stage: 'parse', progress: 0.42 });
await sleep();
check('a job starting brings the pill up', !!pill());
check(
  'the chip carries the job’s determinate point',
  (pill()?.querySelector('.chip-pct')?.textContent || '').includes('42%'),
  pill()?.textContent || '',
);
check(
  'the pill carries its short catalog label',
  (pill()?.querySelector('.wk-label')?.textContent || '') === 'Background work',
  pill()?.textContent || '',
);
check(
  'the pill names the phase on the LEFT of the bar (not the status word)',
  (pill()?.querySelector('.chip')?.textContent || '').trimStart().startsWith('reading demo'),
  pill()?.querySelector('.chip')?.textContent || '',
);
check(
  'the right-hand text of the pill is the percent only (no stage)',
  !(pill()?.querySelector('.chip-pct')?.textContent || '').includes('reading demo'),
  pill()?.querySelector('.chip-pct')?.textContent || '',
);
fire('spectra:job-progress', { jobId: 901, stage: 'store', progress: 0.9, stagePoint: 0.5 });
await sleep();
check(
  'a new phase shows its own stagePoint, not the job-wide point',
  (pill()?.querySelector('.chip-pct')?.textContent || '').includes('50%') &&
    (pill()?.querySelector('.chip')?.textContent || '').trimStart().startsWith('saving'),
  pill()?.textContent || '',
);

// The ✕ hides the INDICATOR while the job keeps running (Q1).
const dismissBtn = pill()?.querySelector('.wk-dismiss');
check(
  'the icon-only ✕ carries its catalog aria-label + title',
  !!dismissBtn &&
    dismissBtn.getAttribute('aria-label') === 'Hide indicator' &&
    dismissBtn.getAttribute('title') === 'Hide the indicator — background work keeps running',
);
click(dismissBtn);
await sleep();
check('the ✕ hides the pill while the job is live', !pill());
fire('spectra:job-progress', { jobId: 901, stage: 'parse', progress: 0.7 });
await sleep();
check('same-source progress never re-shows a dismissed pill', !pill());

// A NEW source starting re-shows it (Q3) — a NON-metric source: metric
// work sits behind its 2 s spool now (owner 2026-12-13), so it is no
// longer this edge. The scan run is resolved after the checks below, so
// it stays a live source across them.
let releaseScan;
const scanRun = work.runWork('scan', new Promise((r) => (releaseScan = r)));
await sleep();
check('a NEW source re-shows the dismissed pill', !!pill());

releaseScan();
await scanRun;
check('the pill stays while the job is still live', !!pill());
fire('spectra:job-done', { jobId: 901 });
await sleep();
check('all work done → still up inside the settle window', !!pill());
await sleep(500);
check('settle window elapsed → hidden', !pill());
fire('spectra:job-progress', { jobId: 902, stage: 'hash', progress: 0 });
await sleep();
check('the next run shows fresh (dismissal reset at hide)', !!pill());
fire('spectra:job-done', { jobId: 902 });
await sleep(500);

// The metric spool (owner 2026-12-13): metric work is light read-path
// work, so a burst alone stays hidden inside the 2 s window; past it the
// pill shows a STEADY indeterminate bar with the existing "computing"
// label — never a figure (a metric's k/N belongs to its own cell chip).
fire('spectra:metric-progress', { metricId: 'wk2', stage: 'compute', done: 1, total: 4 });
await sleep();
check('a metric burst alone stays hidden inside the 2 s spool window', !pill());
await sleep(2100);
check(
  'past the spool the pill shows the indeterminate compute chip (no figure)',
  !!pill() &&
    !pill()?.querySelector('.chip-bar-fill:not(.indeterminate)') &&
    (pill()?.querySelector('.chip')?.textContent || '').trimStart().startsWith('computing') &&
    (pill()?.querySelector('.chip-pct')?.textContent || '') === '',
  pill()?.textContent || '',
);
fire('spectra:metric-done', { metricIds: ['wk2'] });
await sleep(500); // settle out before the hold section below

// The free-memory addendum (owner 2026-12-07): while the gate is
// actually holding a job back, the pill carries its "system memory
// low" line; the count clearing takes the line — and, with nothing
// else running, the pill — with it.
fire('spectra:work-hold', 2);
await sleep();
check(
  'a held job brings the pill up with the memory addendum',
  !!pill() &&
    (pill()?.querySelector('.note-amber')?.textContent || '') ===
      'System memory low — work starts when memory frees',
  pill()?.textContent || '',
);
check(
  'the addendum carries its title explanation (what it means + that it resumes)',
  (pill()?.querySelector('.note-amber')?.getAttribute('title') || '') ===
    'Background work is waiting to start until enough memory is free above your Memory headroom setting.',
  pill()?.querySelector('.note-amber')?.getAttribute('title') || '',
);
// The structure: the header row holds the chip and the ✕ (top-right), and
// the addendum is the pill's own full-width line BELOW that row.
fire('spectra:work-hold', 2);
await sleep();
{
  const row = pill()?.querySelector(':scope > .wk-row');
  const note = pill()?.querySelector(':scope > .note-amber');
  check(
    'the hold addendum is a direct child of the pill, on the line BELOW the header row',
    !!row && !!note && row.nextElementSibling === note && !row.querySelector('.note-amber'),
    pill()?.innerHTML || '',
  );
  check(
    'the ✕ stays in the header row, as its last child (top-right), while the addendum shows',
    !!row && row.lastElementChild === row.querySelector('.wk-dismiss') && !!row.querySelector('.wk-dismiss'),
    row?.innerHTML || '',
  );
}
fire('spectra:work-hold', 0);
await sleep();
check('hold cleared → the addendum line is gone while the pill settles', !pill()?.querySelector('.note-amber') && !!pill());
check(
  'with no addendum the ✕ is still the last child of the header row (the same spot)',
  !!pill()?.querySelector(':scope > .wk-row > .wk-dismiss:last-child'),
  pill()?.innerHTML || '',
);
await sleep(500);
check('nothing held, nothing running → the pill settles away', !pill());

// A held failure (Q2): the failed chip + message, never settled away.
work.reportWorkError('icons: VPK unreadable.');
await sleep();
check(
  'a failure opens the pill with the failed chip + the message',
  !!pill() &&
    !!pill()?.querySelector('.chip.status.bad') &&
    (pill()?.querySelector('.wk-error')?.textContent || '') === 'icons: VPK unreadable.',
  pill()?.textContent || '',
);
await sleep(500);
check('the failure is never hidden by the settle window', !!pill());
click(pill()?.querySelector('.wk-dismiss'));
await sleep();
check('the ✕ dismisses the held failure', !pill());

// Positioning + the z ladder — the RULES are the pin (jsdom has no
// layout): fixed at the window's bottom-right corner (right 26 /
// bottom 26) by default, and while a keep-alive (.rp-keepalive, mini OR
// cover) is visible it STEPS ASIDE to the bottom-LEFT — right auto,
// left 78 (the 52px rail + the 26px gutter), bottom 26, width-capped
// for narrow windows (owner decisions A/B/C, 2026-12-13/14 — the
// conditional 264px raise this replaced is gone) — and 45 between the
// keep-alive cover (40) and the probe HUD (50).
check(
  'style.css: the pill sits at the window corner (fixed right 26px / bottom 26px / z-index 45) and steps aside to the bottom-left while .rp-keepalive is visible',
  /\.wk-pill\s*\{[^}]*position:\s*fixed[^}]*right:\s*26px[^}]*bottom:\s*26px[^}]*z-index:\s*45/s.test(cssI) &&
    /\.shell:has\(\.rp-keepalive:not\(\.rp-keepalive-hidden\)\)\s+\.wk-pill\s*\{[^}]*right:\s*auto;[^}]*left:\s*78px;[^}]*bottom:\s*26px;[^}]*max-width:\s*calc\(100vw - 440px\);[^}]*\}/s.test(
      cssI,
    ) &&
    !/\.wk-pill\s*\{[^}]*264px/s.test(cssI),
  'no corner-default .wk-pill rule, no bottom-left keep-alive step-aside rule, or a 264px raise survived',
);
check(
  'style.css: the ladder keeps cover 40 < pill 45 < probe HUD 50 < dialogs 60',
  /\.rp-keepalive\.rp-keepalive-cover\s*\{[^}]*z-index:\s*40/s.test(cssI) &&
    /\.probe-hud\s*\{[^}]*z-index:\s*50/s.test(cssI) &&
    /\.dlg-back\s*\{[^}]*z-index:\s*60/s.test(cssI),
  'cover/probe/dialog z-index literals moved',
);
check(
  'style.css: the pill stacks a header row (.wk-row: chip + ✕) over the memory addendum line',
  /\.wk-pill\s*\{[^}]*flex-direction:\s*column/s.test(cssI) &&
    /\.wk-row\s*\{[^}]*display:\s*flex/s.test(cssI) &&
    !/\.wk-pill\s*\{[^}]*flex-wrap/s.test(cssI),
  'the pill is not a column, the header row is missing, or the pill still wraps',
);

console.log('J. the power-user folder: collapsed by default, the code button reveals the five builder/console tabs in order');
// The folder's own button is the LAST direct child of .rail-folder (the
// toggle sits at the bottom of the group); the five entries mount only
// while expanded and stack ABOVE it, so they are every .nav-item but the last.
const folderBtn = () => document.querySelector('.rail-folder > .nav-item:last-child');
const folderEntries = () =>
  [...document.querySelectorAll('.rail-folder .nav-item')].slice(0, -1).map((b) => b.getAttribute('aria-label'));
const POWER_ORDER = ['Reports builder', 'Component builder', 'Metric builder', 'Analysis primitives', 'SQL console'];
{
  await go('#/library');
  check(
    'collapsed by default: the folder button is the code codicon with aria-expanded=false',
    !!folderBtn()?.querySelector('.codicon.codicon-code') && folderBtn()?.getAttribute('aria-expanded') === 'false',
    `${folderBtn()?.getAttribute('aria-expanded')}`,
  );
  check(
    'collapsed by default: none of the five power-user entries is in the DOM, and no outline class',
    POWER_ORDER.every((l) => navBtn(l) === undefined) &&
      !document.querySelector('.rail-folder')?.classList.contains('rail-folder-open'),
    POWER_ORDER.filter((l) => navBtn(l)).join(', '),
  );
  check(
    'the folder sits ABOVE Help in the rail, Help stays after it',
    (() => {
      const b = [...document.querySelectorAll('.sidebar > *')];
      return b.indexOf(document.querySelector('.rail-folder')) < b.findIndex((e) => e.getAttribute?.('aria-label') === 'Help');
    })(),
    'folder not above Help',
  );
  click(folderBtn());
  await sleep();
  check(
    'clicking the code button expands: aria-expanded=true and the outline class is present',
    folderBtn()?.getAttribute('aria-expanded') === 'true' &&
      document.querySelector('.rail-folder')?.classList.contains('rail-folder-open') === true,
    `${folderBtn()?.getAttribute('aria-expanded')}`,
  );
  check(
    'expanded: the five entries appear in the order Reports builder, Component builder, Metric builder, Analysis primitives, SQL console',
    JSON.stringify(folderEntries()) === JSON.stringify(POWER_ORDER),
    JSON.stringify(folderEntries()),
  );
  check(
    'expanded: the toggle is the last child of the folder group, and the five entries are its first five children in order',
    (() => {
      const kids = [...document.querySelector('.rail-folder').children];
      const last = kids[kids.length - 1];
      return (
        last === folderBtn() &&
        last?.querySelector('.codicon.codicon-code') !== null &&
        JSON.stringify(kids.slice(0, 5).map((b) => b.getAttribute('aria-label'))) === JSON.stringify(POWER_ORDER) &&
        kids.length === 6
      );
    })(),
    JSON.stringify([...document.querySelector('.rail-folder').children].map((b) => b.getAttribute('aria-label'))),
  );
  // Each folder entry is the SAME nav entry: it navigates to its own
  // route and lights up exactly its own action.
  const targets = {
    'Reports builder': '#/reportbuilder',
    'Component builder': '#/componentbuilder',
    'Analysis primitives': '#/zones',
    'Metric builder': '#/builder',
    'SQL console': '#/sql',
  };
  for (const label of POWER_ORDER) {
    click(navBtn(label));
    await sleep();
    check(
      `folder entry "${label}" navigates to ${targets[label]} and is the only lit action`,
      location.hash === targets[label] &&
        navBtn(label)?.classList.contains('active') &&
        navBtn(label)?.getAttribute('aria-current') === 'page' &&
        POWER_ORDER.filter((l) => l !== label).every((l) => !navBtn(l)?.classList.contains('active')),
      `${location.hash} / ${navBtn(label)?.className}`,
    );
  }
  click(folderBtn());
  await sleep();
  check(
    'clicking the code button again collapses: entries gone, aria-expanded=false, outline class removed',
    folderBtn()?.getAttribute('aria-expanded') === 'false' &&
      folderEntries().length === 0 &&
      !document.querySelector('.rail-folder')?.classList.contains('rail-folder-open'),
    JSON.stringify(folderEntries()),
  );
}

// The active marker: a folded route lights the folder button while the
// folder stays collapsed (no auto-expand), and leaving the folded family
// clears it.
{
  await go('#/sql');
  check(
    'on a folded route (SQL console) with the folder collapsed: the folder button is lit and stays collapsed',
    folderBtn()?.classList.contains('active') === true &&
      folderBtn()?.getAttribute('aria-expanded') === 'false' &&
      folderEntries().length === 0,
    `${folderBtn()?.className} / ${folderBtn()?.getAttribute('aria-expanded')}`,
  );
  await go('#/library');
  check(
    'off the folded routes the folder button is not lit',
    folderBtn()?.classList.contains('active') === false,
    `${folderBtn()?.className}`,
  );
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
// --- K: the keep-alive survives every route (owner items 9 and 12) --------
// Minimized, the dock follows the user to ANY view (a top-level tab, not
// only the match tab). Left from the EXPANDED replay through a top-level
// tab (no minimize), the instance is kept but hidden and paused, and
// returning to that replay restores the SAME instance (no remount).
console.log('K. the keep-alive survives every route: minimized docks everywhere; a tab left from the expanded replay hides');
await go('#/replay/1');
const kMounts = mounts();
const hidden = (w) => !!w && w.classList.contains('rp-keepalive-hidden') && !w.classList.contains('rp-keepalive-mini');
await go('#/library');
check('a top-level tab from the expanded replay keeps the instance (wrapper present)', !!wrapper(), 'wrapper gone');
check('...but HIDDEN (no dock shown): rp-keepalive-hidden, no mini class', hidden(wrapper()), wrapper() ? wrapper().className : 'no wrapper');
check('...the hidden instance reads INACTIVE (paused, not expanded)', stubReplay()?.getAttribute('data-active') === 'false', stubReplay()?.getAttribute('data-active'));
check('...the hidden instance is not destroyed (same mount)', mounts() === kMounts, `mounts ${kMounts} → ${mounts()}`);
await go('#/replay/1');
check('returning to the same match replay restores the SAME instance (no remount)', mounts() === kMounts && stubReplay()?.getAttribute('data-active') === 'true', `mounts ${kMounts} → ${mounts()}, active=${stubReplay()?.getAttribute('data-active')}`);
check('...and it is expanded again (no dock class)', !!wrapper() && !wrapper().classList.contains('rp-keepalive-mini') && !hidden(wrapper()), wrapper() ? wrapper().className : 'no wrapper');

await minimizeTo('#/library');
check('MINIMIZE from the replay docks the instance over the Library tab', !!wrapper() && wrapper().classList.contains('rp-keepalive-mini'), wrapper() ? wrapper().className : 'no wrapper');
check('...the dock carries the expand affordance (role=button)', wrapper()?.getAttribute('role') === 'button', wrapper()?.getAttribute('role'));
await go('#/settings');
check('the dock follows the user to Settings', !!wrapper() && wrapper().classList.contains('rp-keepalive-mini'), wrapper() ? wrapper().className : 'no wrapper');
await go('#/match/1');
check('the dock follows the user to a match tab too', !!wrapper() && wrapper().classList.contains('rp-keepalive-mini'), wrapper() ? wrapper().className : 'no wrapper');
check('the dock instance is the same mount (no remount across views)', mounts() === kMounts, `mounts ${kMounts} → ${mounts()}`);
click(wrapper());
await sleep();
check('clicking the dock over a match tab expands the same replay', location.hash.startsWith('#/replay/1') && !wrapper().classList.contains('rp-keepalive-mini'), location.hash);
check('...without remounting', mounts() === kMounts, `mounts ${kMounts} → ${mounts()}`);

await minimizeTo('#/library');
globalThis.__replayClose(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('the dock close (X) destroys the docked instance over any view', !wrapper() && !stubReplay(), wrapper() ? 'wrapper' : 'stub');
await go('#/replay/1');
check('FRESH after the close (a new mount)', mounts() === kMounts + 1, `mounts=${mounts()}`);
await go('#/library');
check('a replay record that is hidden is replaced by a DIFFERENT replay id (fresh instance)', hidden(wrapper()), wrapper() ? wrapper().className : 'no wrapper');
await go('#/replay/2');
check('a different replay id replaces the hidden instance (new mount, expanded)', mounts() === kMounts + 2 && stubReplay()?.getAttribute('data-id') === '2', `mounts=${mounts()}`);

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
