// jsdom driver for the Utility library view (#/utility-library/<kind>) and its pinned-throw
// detail popup: the Details button on a row opens the popup, the popup's snapshot fields come
// from the row, a stale pin shows its notice and no replay, a missing pin shows the snapshot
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
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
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

// 1. The rows render and a Details button navigates to the pin's route.
await show(null);
const detailButtons = [...target.querySelectorAll('button')].filter((b) => b.textContent.trim() === 'Details');
check('the library lists one Details button per pinned row', detailButtons.length === rows.length, String(detailButtons.length));
check('no popup opens without a pin in the route', dialog() === null);
clickEl(detailButtons[0]);
await settle();
check('Details navigates to the route with the pin triple', globalThis.__nav.includes('/utility-library/flash?pin=7:500:' + THROWER),
  JSON.stringify(globalThis.__nav));

// 2. A current pin opens the popup with its snapshot fields.
await show({ pin: `7:500:${THROWER}` });
check('a current pin in the route opens the popup', dialog() !== null);
const fieldText = dialog() ? dialog().textContent : '';
check('the popup shows the snapshot: thrower, map, round, throw tick and zone',
  ['Alice', 'de_mirage', 'A Site', '500'].every((t) => fieldText.includes(t)), fieldText.slice(0, 200));
check('a current pin shows its live damage as a dash (no damage stored)', fieldText.includes('—'));
check('the Details tab is selected first', tabButton('Details')?.getAttribute('aria-selected') === 'true');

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
check('a missing pin shows the match-deleted notice on Details',
  dialog() && dialog().textContent.includes('The match was deleted'));

// 5. A current throw that never detonated has no replay window.
await show({ pin: `10:700:${THROWER}` });
clickEl(tabButton('Replay'));
await settle();
check('an undetonated throw shows the nothing-to-replay notice',
  dialog() && dialog().textContent.includes('has not detonated'));

// 6. A current, detonated pin mounts the Replay pane (its data is not in this harness, so the
// pane settles on its empty or error notice, never on a canvas that would need a real replay).
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Replay'));
await settle(30);
const replayNotice = dialog() ? /Loading the replay|no replay data|could not be loaded/.test(dialog().textContent) : false;
check('a current detonated pin mounts the replay pane', replayNotice || dialog().querySelector('canvas') !== null,
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
