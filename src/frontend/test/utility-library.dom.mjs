// jsdom driver for the Utility library view (#/utility-library/<kind>) and its pinned-throw
// detail popup: a row click (or Enter/Space) opens the popup, the popup header carries the row's
// fields, the Replay tab opens first (Render is the still, not yet rendered), a stale pin shows its notice and no replay, a missing pin shows the snapshot
// with its notice, and a current detonated pin mounts the Replay tab. The view mounts with the
// real Svelte compiler (the load hook below), and the service is the bindings stand-in.
//
// From frontend/ run:   node --test test/utility-library.dom.mjs   (or: node test/utility-library.dom.mjs)
import { registerHooks } from 'node:module';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === '@wailsio/runtime') {
      return { url: pathToFileURL(resolve('test/stubs/wails-runtime.mjs')).href, shortCircuit: true };
    }
    if (specifier.includes('bindings/github.com')) {
      return { url: pathToFileURL(resolve('test/stubs/bindings.mjs')).href, shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
  load(url, context, nextLoad) {
    const filename = url.startsWith('file:') ? new URL(url).pathname : '';
    const inSrc = filename.startsWith(process.cwd() + '/src/');
    if (inSrc && url.endsWith('.svelte.js')) {
      const { compileModule } = globalThis.__svelteCompiler;
      return { format: 'module', source: compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'client' }).js.code, shortCircuit: true };
    }
    if (inSrc && url.endsWith('.svelte')) {
      const { compile } = globalThis.__svelteCompiler;
      const source = compile(readFileSync(filename, 'utf8'), { filename, generate: 'client', css: 'injected', runes: true }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});

const { JSDOM } = await import('jsdom');
globalThis.__svelteCompiler = await import('svelte/compiler');
const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of ['window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLButtonElement',
  'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment', 'getComputedStyle',
  'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent',
  'MutationObserver']) {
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
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
dom.window.HTMLCanvasElement.prototype.getContext = () => null;

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const { mount, unmount, flushSync } = await import('svelte');
const bindings = await import('./stubs/bindings.mjs');
const UtilityLibrary = (await import(pathToFileURL(resolve('src/lib/views/UtilityLibrary.svelte')).href)).default;

const THROWER = '76561198000000001';
const pin = (over) => ({
  matchId: 7, throwSeq: 11, throwTick: 500, thrower: THROWER, throwerName: 'Alice', kind: 'flash',
  map: 'de_mirage', round: 3, zone: 'A Site', pos: [1, 2, 3], ang: [0, 90], pinnedAt: '2026-12-21T10:00:00Z',
  state: 'current', detTick: 600, damage: null, flashMs: 1500, affected: '["76561198000000002"]', ...over,
});
const rows = [
  pin({ matchId: 7, throwTick: 500, throwSeq: 11 }),
  pin({ matchId: 8, throwTick: 900, throwSeq: 12, state: 'stale', detTick: null, flashMs: null, affected: null, zone: '' }),
  pin({ matchId: 9, throwTick: 300, throwSeq: 13, state: 'missing', detTick: null, map: '', throwerName: 'Bob' }),
  pin({ matchId: 10, throwTick: 700, throwSeq: 14, detTick: null, throwerName: 'Carol' }),
];
bindings.handlers.ListUtilityPins = (kind) => (kind === 'flash' ? rows : []);

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ': ' + detail : ''}`);
  }
}
const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
async function settle(n = 10) {
  for (let i = 0; i < n; i++) {
    await sleep(25);
    flushSync();
  }
}

let inst = null;
let target = null;
async function show(query) {
  if (inst) {
    unmount(inst);
    inst = null;
  }
  if (target) target.remove();
  globalThis.__nav = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  inst = mount(UtilityLibrary, {
    target,
    props: { kind: 'flash', query, nav: (h) => globalThis.__nav.push(h), openDocs: () => {} },
  });
  await settle();
}
const dialog = () => document.querySelector('[role="dialog"]');
const tabButton = (label) => [...document.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === label);
const clickEl = (el) => el.dispatchEvent(new window.MouseEvent('click', { bubbles: true, cancelable: true }));

// 1. The rows render, no row has a Details button, and the subtitle is the short hint.
await show(null);
const detailButtons = [...target.querySelectorAll('button')].filter((b) => b.textContent.trim() === 'Details');
check('no row has a Details button', detailButtons.length === 0, String(detailButtons.length));
const hint = document.querySelector('.view-header .muted');
check('the subtitle is exactly "Grenades you pinned."', hint && hint.textContent.trim() === 'Grenades you pinned.',
  hint ? hint.textContent : 'no hint');
const bodyRows = [...target.querySelectorAll('tbody tr')];
check('the library lists one row per pin', bodyRows.length === rows.length, String(bodyRows.length));
check('no popup opens without a pin in the route', dialog() === null);

// 1b. Clicking a row opens its popup; Enter and Space do too; the match and unpin buttons do not.
const pinRoute = `/utility-library/flash?pin=7:500:${THROWER}`;
globalThis.__nav = [];
clickEl(bodyRows[0]);
await settle();
check('clicking a row navigates to its pin route', globalThis.__nav.includes(pinRoute), JSON.stringify(globalThis.__nav));
for (const key of ['Enter', ' ']) {
  globalThis.__nav = [];
  bodyRows[0].dispatchEvent(new window.KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
  await settle();
  check(`the ${key === ' ' ? 'Space' : key} key on a row opens its popup`, globalThis.__nav.includes(pinRoute),
    JSON.stringify(globalThis.__nav));
}
globalThis.__nav = [];
clickEl([...bodyRows[0].querySelectorAll('button')].find((b) => b.textContent.includes('#7')));
await settle();
check('the match button does not open the popup', !globalThis.__nav.some((h) => h.includes('?pin=')),
  JSON.stringify(globalThis.__nav));
check('the match button still opens its match', globalThis.__nav.includes('/match/7'), JSON.stringify(globalThis.__nav));
globalThis.__nav = [];
// Unpin from the library calls UnpinUtility, never PinUtility. The stub refuses a pin the way the
// store does for an already-pinned throw, so the old toggle path would show that duplicate error.
bindings.handlers.PinUtility = () => Promise.reject(new Error('this throw is already pinned'));
const unpinBefore = bindings.callCount('UnpinUtility');
const pinBefore = bindings.callCount('PinUtility');
clickEl(bodyRows[0].querySelector('button[aria-label]'));
await settle();
check('unpinning from the library calls unpinUtility', bindings.callCount('UnpinUtility') === unpinBefore + 1,
  String(bindings.callCount('UnpinUtility') - unpinBefore));
check('unpinning from the library never calls pinUtility', bindings.callCount('PinUtility') === pinBefore,
  String(bindings.callCount('PinUtility') - pinBefore));
check('unpinning from the library shows no "already pinned" error',
  !(target.querySelector('.error') && target.querySelector('.error').textContent.includes('already pinned')),
  target.querySelector('.error') ? target.querySelector('.error').textContent : '');
check('the unpin button does not open the popup', !globalThis.__nav.some((h) => h.includes('?pin=')),
  JSON.stringify(globalThis.__nav));
delete bindings.handlers.PinUtility;

// 2. A current pin opens the popup: the clicked row's info is in the header, no Details tab,
// and the popup is fullscreen (its panel carries the utility-pin-panel class).
await show({ pin: `7:500:${THROWER}` });
check('a current pin in the route opens the popup', dialog() !== null);
const closeBtn = dialog() && dialog().querySelector('header button[aria-label="Close"]');
globalThis.__nav = [];
if (closeBtn) clickEl(closeBtn);
await settle();
check('the close X closes the popup (navigates to the library without a pin)',
  globalThis.__nav.includes(`/utility-library/flash`), JSON.stringify(globalThis.__nav));
await show({ pin: `7:500:${THROWER}` });
const fieldText = dialog() ? dialog().textContent : '';
const head = dialog() && dialog().querySelector('header');
check('the header carries the row info: thrower, map, zone, round and throw tick',
  head && ['Alice', 'de_mirage', 'A Site', '500'].every((t) => head.textContent.includes(t)), head ? head.textContent.slice(0, 200) : 'no header');
check('the popup has no "Pinned throw" title', !fieldText.includes('Pinned throw'));
check('the popup has no kind chip', dialog() && dialog().querySelector('.chip') === null);
check('the popup panel is the fullscreen utility-pin panel', dialog() && dialog().classList.contains('utility-pin-panel'));
check('a current pin shows its live damage as a dash (no damage stored)', fieldText.includes('—'));
check('there is no Details tab', tabButton('Details') === undefined);
check('the Replay tab is first and selected by default', tabButton('Replay')?.getAttribute('aria-selected') === 'true');
const popTabs = () => [...dialog().querySelectorAll('[role="tab"]')].map((b) => b.textContent.trim()).join('|');
check('the popup keeps its Render|Replay tab order', dialog() && popTabs() === 'Render|Replay', dialog() ? popTabs() : 'no dialog');
check('the popup has a close X in its header', dialog() && dialog().querySelector('header button[aria-label="Close"]') !== null);
check('the removed "Live values read as dashes" text is absent',
  dialog() && !dialog().textContent.includes('Live values read as dashes'));
if (tabButton('Render')) clickEl(tabButton('Render'));
await settle();
check('the Render tab shows a progress indicator, not only text',
  dialog() && dialog().querySelector('.utility-still-pending .chip-ring') !== null && dialog().querySelector('.utility-still-pending .chip-detail') !== null,
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');
check('the Render tab progress caption is sentence case',
  dialog() && dialog().querySelector('.chip-detail') && dialog().querySelector('.chip-detail').textContent.trim() === 'Rendering the still…');
check('the Render tab mounts no replay canvas', dialog() && dialog().querySelector('canvas') === null);

// 3. A stale pin shows its notice and no replay.
await show({ pin: `8:900:${THROWER}` });
check('a stale pin opens the popup', dialog() !== null);
clickEl(tabButton('Replay'));
await settle();
check('a stale pin shows the changed notice on the Replay tab',
  dialog().textContent.includes('This throw changed after it was pinned'), dialog().textContent.slice(0, 200));
check('a stale pin mounts no replay canvas', dialog().querySelector('canvas') === null);

// 4. A missing pin shows the snapshot with its notice.
await show({ pin: `9:300:${THROWER}` });
check('a missing pin shows the snapshot fields', dialog() && dialog().textContent.includes('Bob'));
check('a missing pin shows the match-deleted notice',
  dialog() && dialog().textContent.includes('The match was deleted'));

// 5. A current throw that never detonated has no replay window.
await show({ pin: `10:700:${THROWER}` });
clickEl(tabButton('Replay'));
await settle();
check('an undetonated throw shows the nothing-to-replay notice',
  dialog() && dialog().textContent.includes('never detonated'));

// 6. A current, detonated pin mounts the Replay pane (its data is not in this harness, so the
// pane settles on its empty or error notice, never on a canvas that would need a real replay).
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Replay'));
await settle(30);
const replayNotice = dialog() ? /Loading the replay|no replay data|could not be loaded/.test(dialog().textContent) : false;
check('a current detonated pin mounts the replay pane', replayNotice || dialog().querySelector('canvas') !== null,
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');

// 7. The replay pane's controls (source contract: the ready state needs a real replay, which this
// harness does not carry). The play control is the regular replay's: its play/pause labels and
// codicons, floating bottom-centre over the radar; the loop caption is gone from the pane and the strings.
const replayPaneSrc = readFileSync(resolve('src/lib/components/UtilityThrowReplay.svelte'), 'utf8');
const utilityStrings = readFileSync(resolve('src/lib/strings/utility.js'), 'utf8');
check('the replay play control uses the regular replay labels and codicons',
  /class="btn primary utility-replay-play"/.test(replayPaneSrc) &&
  /aria-label=\{playing \? S\.replay\.pause : S\.replay\.play\}/.test(replayPaneSrc) &&
  /codicon-debug-pause' : 'codicon-play'/.test(replayPaneSrc));
check('the replay play control floats bottom-centre over the radar',
  /\.utility-replay-play \{[^}]*position: absolute;[^}]*bottom: 0\.75rem;[^}]*left: 50%;/.test(replayPaneSrc));
check('the loop caption is absent from the pane and the strings',
  !/popReplayWindow|Loops 5 s/.test(replayPaneSrc + utilityStrings));
check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
