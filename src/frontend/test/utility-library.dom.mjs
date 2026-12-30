// jsdom driver for the Utility library view (#/utility-library) and its pinned-throw detail popup:
// one table of every kind and map, the map and kind filters, the sortable columns, the map as the
// leftmost cell of the rows and the popup header; a row click (or Enter/Space) opens the popup, the
// popup header carries the row's fields, the Replay tab opens first (Render is the still, not yet
// rendered), a stale pin shows its notice and no replay, and a current detonated pin
// mounts the Replay tab. The view mounts with the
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
  'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent',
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
const ThrowChips = (await import(pathToFileURL(resolve('src/lib/components/ThrowChips.svelte')).href)).default;
const { parseThrow, throwChips } = await import(pathToFileURL(resolve('src/lib/throwfacts.js')).href);

const THROWER = '76561198000000001';
const pin = (over) => ({
  matchId: 7, throwSeq: 11, throwTick: 500, thrower: THROWER, throwerName: 'Alice', kind: 'flash',
  map: 'de_mirage', round: 3, zone: 'A Site', pos: [1, 2, 3], ang: [0, 90], pinnedAt: '2026-12-21T10:00:00Z',
  state: 'current', detTick: 600, damage: null, flashMs: 1500, affected: '["76561198000000002"]', eyeZ: 64.06, ...over,
});
const rows = [
  pin({ matchId: 7, throwTick: 500, throwSeq: 11, detail: JSON.stringify({ crouch: true, speed: 0, jump: false, dir: 'f', pos: [1, 2, 3], ang: [0, 90] }) }),
  pin({ matchId: 8, throwTick: 900, throwSeq: 12, state: 'stale', detTick: null, flashMs: null, affected: null, zone: '' }),
  pin({ matchId: 9, throwTick: 300, throwSeq: 13, detTick: null, map: '', throwerName: 'Bob' }),
  pin({ matchId: 10, throwTick: 700, throwSeq: 14, detTick: null, throwerName: 'Carol' }),
];
// The shared set reads every kind ('' = all), so the stub answers the all-kinds read with the same rows.
// The shared pin set reads every kind ('' = all); `current` is what the store would hold, so a test
// can change the pins and refresh the shared set the way a toggle does.
let current = rows;
bindings.handlers.ListUtilityPins = (kind) => (kind === 'flash' || kind === '' ? current : []);
// The map buttons are the EXTRACTED maps (MapPackStatus.maps), not the pinned ones: de_inferno is extracted
// with no pins in this harness, so it must still get a button.
let mpStatus = { found: true, path: '/cs2', manual: false, maps: ['de_mirage', 'de_dust2', 'de_inferno'], shapes: true, weapons: true, packs: true, icons: true, sounds: true };
bindings.MapPackService.GetMapPackStatus = () => Promise.resolve(mpStatus);

// The Render tab's still fetch is stubbed per mode: 'pending' never answers (it rejects with an
// AbortError when its signal aborts), 'png' answers a textured PNG, 'untextured' the same with the
// header false, and 'notfound' a 404. Every other URL (the Replay tab's sidecar reads) falls through
// to the real fetch, which fails for a relative URL in Node exactly as before.
const realFetch = globalThis.fetch;
globalThis.__stillMode = 'pending';
globalThis.__stillCalls = [];
globalThis.__revoked = [];
let blobSeq = 0;
URL.createObjectURL = () => `blob:stub/${++blobSeq}`;
URL.revokeObjectURL = (u) => globalThis.__revoked.push(u);
globalThis.fetch = (url, init = {}) => {
  // The icon manifest (the kind filter's icons): the canonical grenade names, one SVG each.
  if (String(url) === '/api/icons/manifest.json') {
    const icons = { Molotov: '/api/icons/molotov.svg', Flashbang: '/api/icons/flashbang.svg' };
    return Promise.resolve({ ok: true, status: 200, json: async () => ({ extracted: true, count: 2, icons, maps: {} }) });
  }
  if (!String(url).startsWith('/api/utility-still/')) return realFetch(url, init);
  const call = { url: String(url), signal: init.signal };
  globalThis.__stillCalls.push(call);
  const mode = globalThis.__stillMode;
  if (mode === 'pending') {
    return new Promise((_, reject) => {
      init.signal?.addEventListener('abort', () => reject(Object.assign(new Error('aborted'), { name: 'AbortError' })));
    });
  }
  if (mode === 'notfound') {
    return Promise.resolve({ ok: false, status: 404, headers: { get: () => null }, blob: async () => null });
  }
  const textured = mode === 'png' ? 'true' : 'false';
  return Promise.resolve({
    ok: true,
    status: 200,
    headers: { get: (h) => (h.toLowerCase() === 'x-utility-still-textured' ? textured : null) },
    blob: async () => new Blob([new Uint8Array([137, 80, 78, 71])], { type: 'image/png' }),
  });
};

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
    props: { query, nav: (h) => globalThis.__nav.push(h), openDocs: () => {} },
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
// The popup's route is the library's own address with the pin query (the kind is a filter now, not a path).
const pinRoute = `/utility-library?pin=7:500:${THROWER}`;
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
clickEl(bodyRows[0].querySelector('.util-match button'));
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
clickEl(bodyRows[0].querySelector('button.util-pin'));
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

// 1c. Live: a pin change elsewhere (the shared set refreshes) adds or removes only that row. The
// kept rows are the same DOM nodes, so the table is not redrawn.
const utilPins = await import(pathToFileURL(resolve('src/lib/utilitypins.svelte.js')).href);
// A pin write flushes the read cache (pinUtility/unpinUtility call services.js invalidate()). The stub
// changes below stand in for a write elsewhere, so each one flushes the same way before the refresh.
const { invalidate } = await import(pathToFileURL(resolve('src/lib/services.js')).href);
// setPins: the store's pin list changes the way a write elsewhere does (the stub list, then a flushed read).
const setPins = async (list) => {
  current = list;
  invalidate();
  utilPins.refreshUtilPins();
  await settle();
};
await show(undefined);
{
  const before = [...target.querySelectorAll('tbody tr')];
  current = rows.filter((r) => r.throwSeq !== 12);
  invalidate();
  utilPins.refreshUtilPins();
  await settle();
  const after = [...target.querySelectorAll('tbody tr')];
  check('a pin removed elsewhere removes only its row', after.length === before.length - 1, `${before.length} -> ${after.length}`);
  check('the kept rows are the same nodes (no redraw)', after.every((tr) => before.includes(tr)));
  current = rows;
  invalidate();
  utilPins.refreshUtilPins();
  await settle();
  const again = [...target.querySelectorAll('tbody tr')];
  check('a pin added elsewhere adds only that row', again.length === before.length, `${after.length} -> ${again.length}`);
  check('the rows kept across the add are the same nodes', after.every((tr) => again.includes(tr)));
}

// 2. A current pin opens the popup: the clicked row's info is in the header, no Details tab,
// and the popup is fullscreen (its panel carries the utility-pin-panel class).
await show({ pin: `7:500:${THROWER}` });
check('a current pin in the route opens the popup', dialog() !== null);
const closeBtn = dialog() && dialog().querySelector('header button[aria-label="Close"]');
globalThis.__nav = [];
if (closeBtn) clickEl(closeBtn);
await settle();
check('the close X closes the popup (navigates to the library without a pin)',
  globalThis.__nav.includes(`/utility-library`), JSON.stringify(globalThis.__nav));
await show({ pin: `7:500:${THROWER}` });
const fieldText = dialog() ? dialog().textContent : '';
const head = dialog() && dialog().querySelector('header');
// The header's fields are the row's fields for the same pin, in the row's order and text: the match
// (with its state note), kind chip, thrower with its throw chips, damage, blind, affected, detonation
// zone and throw position. Both read the same cells (utilRowCells), so the check compares the texts.
const normText = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const pinRow = target.querySelector('tbody tr');
const rowFields = pinRow ? [...pinRow.children].map(normText) : [];
const headerFields = head ? [...head.querySelectorAll('dl dd')].map(normText) : [];
check('the header carries the match, thrower, chips, detonation zone and copy button',
  head && head.textContent.includes('Alice') && head.textContent.includes('A Site') && head.querySelector('.utility-pin-thrower .util-throw-chip, .utility-pin-thrower .util-dir') !== null
    && head.querySelector('.utility-pin-position button[aria-label]') !== null,
  head ? head.textContent.slice(0, 200) : 'no header');
// The header leads with the map (the row's leftmost cell), so the header has nine fields: map, match,
// kind, thrower, damage, blind, affected, detonation zone and throw position.
check('the header fields equal the row fields for the same pin (map, match, kind, thrower, values, zones)',
  pinRow && headerFields.length > 0 && JSON.stringify(headerFields) === JSON.stringify(rowFields.slice(0, headerFields.length)) && headerFields.length === 9,
  JSON.stringify({ rowFields, headerFields }));
check('the header has no throw tick field', head && !/Throw tick/.test(head.textContent));
check('the popup has no "Pinned throw" title', !fieldText.includes('Pinned throw'));
check('the header kind chip is the row kind chip', dialog() && dialog().querySelector('.utility-pin-fields .util-kind') !== null
  && normText(dialog().querySelector('.utility-pin-fields .util-kind')) === normText(pinRow && pinRow.querySelector('.util-kind')));
check('the popup panel is the fullscreen utility-pin panel', dialog() && dialog().classList.contains('utility-pin-panel'));
check('a current pin shows its live damage as a dash (no damage stored)', fieldText.includes('—'));
check('there is no Details tab', tabButton('Details') === undefined);
check('the Replay tab is first and selected by default', tabButton('Replay')?.getAttribute('aria-selected') === 'true');
const popTabs = () => [...dialog().querySelectorAll('[role="tab"]')].map((b) => b.textContent.trim()).join('|');
check('the popup has its Replay|Lineup tab order', dialog() && popTabs() === 'Replay|Lineup', dialog() ? popTabs() : 'no dialog');
check('the popup has a close X in its header', dialog() && dialog().querySelector('header button[aria-label="Close"]') !== null);
check('the removed "Live values read as dashes" text is absent',
  dialog() && !dialog().textContent.includes('Live values read as dashes'));
if (tabButton('Lineup')) clickEl(tabButton('Lineup'));
await settle();
check('the Render tab shows a progress indicator, not only text',
  dialog() && dialog().querySelector('.utility-still-frame .utility-still-overlay .chip-ring') !== null && dialog().querySelector('.utility-still-frame .utility-still-overlay .chip-detail') !== null,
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

// 4. A pin always has its match (a delete removes the pin), so a pin reads its snapshot and
// its own undetonated notice, never a match-deleted one.
await show({ pin: `9:300:${THROWER}` });
check('a pin shows the snapshot fields', dialog() && dialog().textContent.includes('Bob'));
check('a pin never reads as its match deleted', dialog() && !dialog().textContent.includes('The match was deleted'));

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
// 8. The Render tab's still: the request, the image, the cache, the abort, the error and the untextured note.
const ALT = 'First-person still of this throw';
const ERR = 'The still could not be rendered for this throw.';
const UNTEXTURED = 'Drawn without textures because the CS2 install was not found.';
const stillCalls = () => globalThis.__stillCalls;
check('a still fetch left pending is aborted when its popup unmounts',
  stillCalls().length > 0 && stillCalls()[0].signal.aborted === true);
globalThis.__stillMode = 'png';
let callsBefore = stillCalls().length;
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
const stillCall = stillCalls()[callsBefore];
check('the still is requested from the utility still route with the pin values',
  stillCall && stillCall.url === '/api/utility-still/de_mirage?x=1&y=2&z=3&yaw=90&pitch=0&eye=64.06', stillCall ? stillCall.url : 'no request');
const stillImg = dialog() && dialog().querySelector('img');
check('the still shows as an image with the alt text',
  stillImg && stillImg.getAttribute('alt') === ALT && stillImg.getAttribute('src').startsWith('blob:'),
  stillImg ? stillImg.outerHTML : 'no img');
// The crosshair is baked into the server's PNG (so saved images carry it), not a DOM overlay.
check('the Render still has no DOM crosshair overlay (the mark is in the PNG)', dialog() && dialog().querySelector('.utility-still-cross') === null);
const saveBtn = dialog() && dialog().querySelector('.utility-still-save');
check('the Save button shows a save codicon before its "Save" label',
  saveBtn && saveBtn.firstElementChild && saveBtn.firstElementChild.classList.contains('codicon-save') && saveBtn.textContent.trim() === 'Save',
  saveBtn ? saveBtn.textContent : 'no save button');
// Save goes through the native dialog (SaveFile picks the path, WriteFile lands the PNG bytes as base64),
// never an anchor download. The default name carries the thrower, so two pins at one tick do not collide.
const dialogSvc = bindings.DialogService;
dialogSvc.SaveFile = (name, exts) => {
  bindings.calls.push({ method: 'SaveFile', args: [name, exts] });
  return Promise.resolve('/out/' + name);
};
dialogSvc.WriteFile = (path, data) => {
  bindings.calls.push({ method: 'WriteFile', args: [path, data] });
  return Promise.resolve();
};
const saveBefore = bindings.callCount('SaveFile');
const writeBefore = bindings.callCount('WriteFile');
clickEl(saveBtn);
await settle();
const saveCall = bindings.calls.filter((c) => c.method === 'SaveFile').pop();
const writeCall = bindings.calls.filter((c) => c.method === 'WriteFile').pop();
check('Save opens the native save dialog once with the default still name and a PNG filter',
  bindings.callCount('SaveFile') === saveBefore + 1 &&
    saveCall.args[0] === `utility-7-500-${THROWER}.png` && JSON.stringify(saveCall.args[1]) === '["png"]',
  JSON.stringify(saveCall && saveCall.args));
check('Save writes the still bytes (non-empty base64) to the chosen path',
  bindings.callCount('WriteFile') === writeBefore + 1 && writeCall.args[0] === `/out/utility-7-500-${THROWER}.png` &&
    typeof writeCall.args[1] === 'string' && writeCall.args[1].length > 0,
  JSON.stringify(writeCall && writeCall.args));
check('a textured still shows no untextured note', dialog() && !dialog().textContent.includes('Drawn without textures'));
check('the progress indicator is gone once the still is in', dialog() && dialog().querySelector('.utility-still-overlay') === null && dialog().querySelector('.utility-still-frame .utility-still-img') !== null);
clickEl(tabButton('Replay'));
await settle();
clickEl(tabButton('Lineup'));
await settle();
check('re-opening the Render tab reuses the cached still (no second request)',
  stillCalls().length === callsBefore + 1, String(stillCalls().length - callsBefore));
check('the cached still is shown again', dialog() && dialog().querySelector('img') !== null);

// The eye height is the pin's own: a pin the demo recorded a crouched eye for (46.3) requests the still with
// that eye, and the still makes no detail_json lookup of its own (the eye is the pin row's, not the throw's).
const lookupsBefore = bindings.callCount('ComponentQuery');
await setPins([pin({ matchId: 7, throwTick: 500, throwSeq: 11, eyeZ: 46.3 })]);
globalThis.__stillMode = 'png';
callsBefore = stillCalls().length;
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
const crouchCall = stillCalls()[callsBefore];
check('a crouched pin requests the still with its own eye height', crouchCall && crouchCall.url.endsWith('&eye=46.3') && !crouchCall.url.includes('crouched'),
  crouchCall ? crouchCall.url : 'no request');
check('the still makes no detail_json lookup', bindings.callCount('ComponentQuery') === lookupsBefore,
  String(bindings.callCount('ComponentQuery') - lookupsBefore));
await setPins(rows);

globalThis.__stillMode = 'notfound';
callsBefore = stillCalls().length;
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
check('a failed still shows the sentence-case error', dialog() && dialog().textContent.includes(ERR),
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');
check('a failed still shows no raw error text', dialog() && !/404|Not Found|HTTP/.test(dialog().textContent));
check('a failed still shows no image', dialog() && dialog().querySelector('img') === null);

globalThis.__stillMode = 'untextured';
await show({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
check('an untextured still shows the CS2 install note', dialog() && dialog().textContent.includes(UNTEXTURED),
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');
check('an untextured still still shows the image', dialog() && dialog().querySelector('img') !== null);
const revokedBefore = globalThis.__revoked.length;
if (inst) unmount(inst);
inst = null;
check('the still object URLs are revoked on unmount', globalThis.__revoked.length > revokedBefore,
  String(globalThis.__revoked.length - revokedBefore));

// 8b. The still is keyed by its pin and outlives the popup. The route query is a signal here, so a change
// re-derives the popup inside one mounted view, the way a route change does.
const { state: sig, set: sigSet, get: sigGet } = await import('svelte/internal/client');
function mountRouted(initial) {
  const q = sig(initial);
  const t = document.createElement('div');
  document.body.appendChild(t);
  const app = mount(UtilityLibrary, {
    target: t,
    props: { get query() { return sigGet(q); }, nav: () => {}, openDocs: () => {} },
  });
  return { app, t, go: async (v) => { sigSet(q, v); await settle(); } };
}
globalThis.__stillMode = 'pending';
let base = stillCalls().length;
const routedA = mountRouted({ pin: `7:500:${THROWER}` });
await settle();
clickEl(tabButton('Lineup'));
await settle();
const pendingFirst = stillCalls()[base];
check('a pending still is in flight for the first pin', pendingFirst && pendingFirst.signal.aborted === false);
await routedA.go({ pin: `10:700:${THROWER}` });
check('a second pin aborts the superseded still fetch', pendingFirst && pendingFirst.signal.aborted === true);
check('the second pin requests its own still', stillCalls().length === base + 2, String(stillCalls().length - base));
check('the second pin\'s still shows the progress overlay while it is pending',
  dialog() && dialog().querySelector('.utility-still-overlay') !== null);
unmount(routedA.app);
routedA.t.remove();

globalThis.__stillMode = 'png';
base = stillCalls().length;
const routedB = mountRouted({ pin: `7:500:${THROWER}` });
await settle();
clickEl(tabButton('Lineup'));
await settle();
const afterFirst = stillCalls().length;
check('the first open of a pin requests its still once', afterFirst === base + 1, String(afterFirst - base));
await routedB.go(null);
check('closing the popup removes it from the view', dialog() === null);
await routedB.go({ pin: `7:500:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
check('reopening the same pin makes no new still request', stillCalls().length === afterFirst, String(stillCalls().length - afterFirst));
check('reopening the same pin shows its cached still', dialog() && dialog().querySelector('img') !== null);
await routedB.go({ pin: `10:700:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
check('a different pin requests its own still', stillCalls().length === afterFirst + 1, String(stillCalls().length - afterFirst));
unmount(routedB.app);
routedB.t.remove();

// A pin the demo recorded no eye height for has no still: no request to the route, the plain unavailable
// text in the same overlay, no Save button and no error state. Switching from it to a pin with an eye loads
// the still.
const NO_EYE = 'No eye height recorded for this throw, so no picture.';
await setPins([
  pin({ matchId: 30, throwTick: 400, throwSeq: 31, eyeZ: null, throwerName: 'Hal' }),
  pin({ matchId: 31, throwTick: 450, throwSeq: 32, eyeZ: 64.06, throwerName: 'Ivy' }),
]);
globalThis.__stillMode = 'png';
callsBefore = stillCalls().length;
const noEyeRoute = mountRouted({ pin: `30:400:${THROWER}` });
await settle();
clickEl(tabButton('Lineup'));
await settle();
const noEyeCalls = stillCalls().slice(callsBefore).filter((c) => c.url.startsWith('/api/utility-still/'));
check('a pin without an eye height sends no request to the utility still route', noEyeCalls.length === 0, String(noEyeCalls.length));
check('a pin without an eye height shows the unavailable text', dialog() && dialog().textContent.includes(NO_EYE),
  dialog() ? dialog().textContent.slice(0, 200) : 'no dialog');
check('a pin without an eye height shows no Save button', dialog() && dialog().querySelector('.utility-still-save') === null);
check('a pin without an eye height shows no error state', dialog() && dialog().querySelector('.utility-still-overlay .error') === null
  && !dialog().textContent.includes(ERR));
check('a pin without an eye height shows no still image', dialog() && dialog().querySelector('img') === null);
await noEyeRoute.go({ pin: `31:450:${THROWER}` });
clickEl(tabButton('Lineup'));
await settle();
const eyedCall = stillCalls().slice(callsBefore).find((c) => c.url.startsWith('/api/utility-still/'));
check('switching to a pin with an eye height requests its still', eyedCall && eyedCall.url.endsWith('&eye=64.06'),
  eyedCall ? eyedCall.url : 'no request');
check('switching to a pin with an eye height shows its still', dialog() && dialog().querySelector('img') !== null
  && !dialog().textContent.includes(NO_EYE));
unmount(noEyeRoute.app);
noEyeRoute.t.remove();
await setPins(rows);

// 9. A pin row carries the throw's full state: its chips are the chips the match view's ThrowChips draws
// for the same grenade_throw detail (the same component, the same labels), not only the stance chip.
const fullDetail = JSON.stringify({ strength: 'left', crouch: true, jump: true, speed: 250, dir: 'fl', pos: [1, 2, 3], ang: [0, 90] });
const chipLabels = (root) => [...root.querySelectorAll('.util-throw-chip, .util-dir')].map((el) => (el.classList.contains('util-dir') ? 'dir:' + el.title : el.textContent.trim()));
current = [pin({ matchId: 21, throwSeq: 21, throwTick: 800, detail: fullDetail })];
invalidate();
await show(null);
const libRow = target.querySelector('tbody tr');
const libLabels = libRow ? chipLabels(libRow) : [];
const matchRef = document.createElement('div');
document.body.appendChild(matchRef);
const refInst = mount(ThrowChips, { target: matchRef, props: { t: parseThrow(fullDetail) } });
flushSync();
const matchLabels = chipLabels(matchRef);
unmount(refInst);
matchRef.remove();
check('a pin row with a full throw detail shows the match view chips', libLabels.length > 0 && JSON.stringify(libLabels) === JSON.stringify(matchLabels),
  `library ${JSON.stringify(libLabels)} vs match ${JSON.stringify(matchLabels)}`);
check('the pin chips are more than the stance chip', libLabels.length === throwChips(parseThrow(fullDetail)).length && libLabels.length >= 4,
  JSON.stringify(libLabels));

// 10. The popup's utility volume and mute (UtilityReplayVolume, the Replay tab's own control). It starts
// at the saved utility_volume and mute_utility, a slider change applies live and persists utility_volume,
// and the mute toggle persists MUTE_PREFS.utility (the same keys Settings and the regular replay use).
// The pane reaches its ready state only with a real replay, so the control is mounted on its own here.
const VolumeControl = (await import(pathToFileURL(resolve('src/lib/components/UtilityReplayVolume.svelte')).href)).default;
bindings.handlers.GetPref = (key) => (key === 'utility_volume' ? 0.35 : key === 'mute_utility' ? true : null);
const sfxCalls = { vol: [], mute: [] };
const sfxStub = {
  setUtilityVolume: (v) => sfxCalls.vol.push(v),
  setMuted: (b, m) => {
    if (b === 'utility') sfxCalls.mute.push(m);
  },
};
const volTarget = document.createElement('div');
document.body.appendChild(volTarget);
const volInst = mount(VolumeControl, { target: volTarget, props: { sfx: sfxStub } });
await settle();
const slider = volTarget.querySelector('input[type="range"]');
const muteBtn = volTarget.querySelector('button[aria-pressed]');
check('the volume control is a labelled group', volTarget.querySelector('[role="group"][aria-label]') !== null);
check('the volume slider starts at the saved utility_volume (35)', slider && slider.value === '35', slider ? slider.value : 'no slider');
check('the mute toggle starts at the saved mute_utility (pressed)', muteBtn && muteBtn.getAttribute('aria-pressed') === 'true');
const setBefore = bindings.callCount('SetPref');
slider.value = '60';
slider.dispatchEvent(new window.Event('input', { bubbles: true }));
slider.dispatchEvent(new window.Event('change', { bubbles: true }));
await settle();
check('a slider change applies the utility level live', sfxCalls.vol.at(-1) === 0.6, JSON.stringify(sfxCalls.vol));
const volSet = bindings.calls.filter((c) => c.method === 'SetPref' && c.args[0] === 'utility_volume').pop();
check('a slider change persists utility_volume (the Settings and replay key)', bindings.callCount('SetPref') > setBefore && volSet && volSet.args[1] === 0.6,
  JSON.stringify(volSet && volSet.args));
clickEl(muteBtn);
await settle();
check('the mute toggle unmutes the utility bus live', sfxCalls.mute.at(-1) === false, JSON.stringify(sfxCalls.mute));
check('the mute toggle persists mute_utility', bindings.calls.some((c) => c.method === 'SetPref' && c.args[0] === 'mute_utility' && c.args[1] === false));
check('the mute toggle shows unpressed', muteBtn.getAttribute('aria-pressed') === 'false');
volInst && unmount(volInst);
volTarget.remove();
delete bindings.handlers.GetPref;

// 11. The filters, the map column and the sort, over a mixed set: two maps, three kinds (incendiary is
// the fire group with molotov), one stale pin with no live values. Thrower names identify each row.
const mixed = [
  pin({ matchId: 31, throwSeq: 31, throwTick: 100, map: 'de_mirage', kind: 'flash', throwerName: 'Dana', zone: 'Palace',
    detZone: 'Mid', damage: null, flashMs: 900, affected: '["a","b"]', state: 'current', detTick: 150 }),
  pin({ matchId: 32, throwSeq: 32, throwTick: 200, map: 'de_dust2', kind: 'molotov', throwerName: 'Eve', zone: 'Tunnels',
    detZone: 'B Site', damage: 40, flashMs: null, affected: '["a"]', state: 'current', detTick: 260 }),
  pin({ matchId: 33, throwSeq: 33, throwTick: 300, map: 'de_mirage', kind: 'incendiary', throwerName: 'Fox', zone: 'Window',
    detZone: '', damage: 10, flashMs: 0, affected: '[]', state: 'current', detTick: 330 }),
  pin({ matchId: 34, throwSeq: 34, throwTick: 400, map: 'de_dust2', kind: 'smoke', throwerName: 'Gus', zone: 'Long',
    detZone: null, damage: null, flashMs: null, affected: null, state: 'stale', detTick: null }),
];
current = mixed;
invalidate();
utilPins.refreshUtilPins();
await show(null);
const mixedRows = () => [...target.querySelectorAll('tbody tr')];
const throwerOf = (tr) => tr.children[3].textContent.trim();
const namesOf = () => mixedRows().map((tr) => throwerOf(tr).replace(/\s.*$/, ''));
// The filter buttons are icon-only (no visible text), so they are found by their accessible names: the kind
// label, and the map's title ("Show throws on <map>") for a map tile, which has no visible name either.
const filterButton = (group, label) => [...target.querySelectorAll(`${group} button`)].find((b) => b.getAttribute('aria-label') === label);
const mapTile = (map) => [...target.querySelectorAll('.util-map-filter button')].find((b) => (b.getAttribute('aria-label') || '').includes(map));
const headerTh = (label) => [...target.querySelectorAll('thead th')].find((th) => th.textContent.trim() === label);

check('the mixed set renders one table, no kind tabs', target.querySelectorAll('[role="tab"]').length === 0
  && mixedRows().length === 4, String(mixedRows().length));
check('the row carries the map as its leftmost cell', mixedRows().every((tr) => tr.firstElementChild.classList.contains('util-map')));
check('the map cell shows the pin\'s map', JSON.stringify(mixedRows().map((tr) => tr.firstElementChild.textContent.trim()))
  === JSON.stringify(['de_mirage', 'de_dust2', 'de_mirage', 'de_dust2']));
check('the table head leads with the Map column', [...target.querySelectorAll('thead th')][0].textContent.trim() === 'Map');
check('a pin with no map shows a dash in the map cell', bodyRows[2].firstElementChild.textContent.trim() === '\u2014',
  bodyRows[2].firstElementChild.textContent);

// 11a. The map filter: one tile per map with pins, all on; toggling de_dust2 off hides its rows, on again shows them.
check('the map filter has a tile per map, all pressed', mapTile('de_mirage') && mapTile('de_dust2')
  && [...target.querySelectorAll('.util-map-filter button')].every((b) => b.getAttribute('aria-pressed') === 'true'));
check('the map filter tiles use the Maps tile class', target.querySelector('.util-map-filter .maps-tile') !== null);
clickEl(mapTile('de_dust2'));
await settle();
check('toggling a map off hides its rows', mixedRows().length === 2 && mixedRows().every((tr) => tr.firstElementChild.textContent.trim() === 'de_mirage'),
  String(mixedRows().length));
check('the toggled-off map tile reads unpressed', mapTile('de_dust2').getAttribute('aria-pressed') === 'false');
clickEl(mapTile('de_dust2'));
await settle();
check('toggling the map back on shows its rows', mixedRows().length === 4);
// (a) An extracted map with NO pins gets a button; toggling it changes no pinned row (the filter applies to pinned rows only).
check('an extracted map with no pins has a map button, pressed', mapTile('de_inferno') !== undefined
  && mapTile('de_inferno').getAttribute('aria-pressed') === 'true');
clickEl(mapTile('de_inferno'));
await settle();
check('toggling a map with no pins hides no pinned row', mixedRows().length === 4, String(mixedRows().length));
clickEl(mapTile('de_inferno'));
await settle();
// (c) The map buttons list the extracted maps in sorted order.
const mapButtonNames = () => [...target.querySelectorAll('.util-map-filter button')].map((b) => (b.getAttribute('aria-label') || '').replace('Show throws on ', ''));
check('the map filter lists the extracted maps in sorted order', JSON.stringify(mapButtonNames()) === JSON.stringify(['de_dust2', 'de_inferno', 'de_mirage']),
  JSON.stringify(mapButtonNames()));

// 11b. The kind filter: a kind group with its icon; fire is molotov and incendiary and draws the molotov icon.
const fireToggle = filterButton('.util-kind-filter', 'Fire');
check('the fire kind toggle uses the molotov icon', fireToggle && fireToggle.querySelector('img') !== null
  && fireToggle.querySelector('img').getAttribute('src') === '/api/icons/molotov.svg',
  fireToggle ? fireToggle.innerHTML.slice(0, 160) : 'no fire toggle');
check('the kind toggles are pressed by default', [...target.querySelectorAll('.util-kind-filter button')].every((b) => b.getAttribute('aria-pressed') === 'true'));
clickEl(fireToggle);
await settle();
check('toggling fire off hides the molotov and incendiary rows', JSON.stringify(namesOf()) === JSON.stringify(['Dana', 'Gus']),
  JSON.stringify(namesOf()));
check('the fire toggle reads unpressed', fireToggle.getAttribute('aria-pressed') === 'false');
clickEl(fireToggle);
await settle();
check('toggling fire on shows the fire rows', mixedRows().length === 4);
clickEl(filterButton('.util-kind-filter', 'Flash'));
await settle();
check('toggling flash off hides the flash rows only', JSON.stringify(namesOf()) === JSON.stringify(['Eve', 'Fox', 'Gus']),
  JSON.stringify(namesOf()));
// Two kind groups off together hide both groups' rows; turning one back on restores only its own rows.
clickEl(fireToggle);
await settle();
check('two kind groups off together leave only the other group (smoke)', JSON.stringify(namesOf()) === JSON.stringify(['Gus']),
  JSON.stringify(namesOf()));
clickEl(fireToggle);
await settle();
check('turning fire back on while flash stays off restores only the fire rows', JSON.stringify(namesOf()) === JSON.stringify(['Eve', 'Fox', 'Gus']),
  JSON.stringify(namesOf()));
clickEl(filterButton('.util-kind-filter', 'Flash'));
await settle();

// 11c. Sorting: a header click sorts (its first direction is the column's default), a second click reverses,
// the active header shows its arrow and aria-sort, and a missing value (no live damage) sorts last in both
// directions. A zero is a value: the blind time of 0 sorts before the missing ones, not after everything.
const dmgTh = headerTh('Dmg');
clickEl(dmgTh.querySelector('button'));
await settle();
check('a first header click sorts the number column largest first', JSON.stringify(namesOf()) === JSON.stringify(['Eve', 'Fox', 'Dana', 'Gus']),
  JSON.stringify(namesOf()));
check('the sorted header shows its arrow and descending aria-sort', headerTh('Dmg').getAttribute('aria-sort') === 'descending'
  && headerTh('Dmg').querySelector('.th-sort.sorted .codicon-arrow-down') !== null);
check('the other headers are unsorted', headerTh('Map').getAttribute('aria-sort') === 'none');
clickEl(headerTh('Dmg').querySelector('button'));
await settle();
check('a second click on the same header reverses the sort, missing still last', JSON.stringify(namesOf()) === JSON.stringify(['Fox', 'Eve', 'Dana', 'Gus']),
  JSON.stringify(namesOf()));
check('the reversed header shows ascending aria-sort', headerTh('Dmg').getAttribute('aria-sort') === 'ascending');
clickEl(headerTh('Blind').querySelector('button'));
await settle();
check('a zero blind time sorts as a value, ahead of the missing ones', JSON.stringify(namesOf()) === JSON.stringify(['Dana', 'Fox', 'Eve', 'Gus']),
  JSON.stringify(namesOf()));
clickEl(headerTh('Map').querySelector('button'));
await settle();
check('the text column sorts A to Z on its first click', JSON.stringify(mixedRows().map((tr) => tr.firstElementChild.textContent.trim()))
  === JSON.stringify(['de_dust2', 'de_dust2', 'de_mirage', 'de_mirage']));
clickEl(headerTh('Detonation position').querySelector('button'));
await settle();
const detCells = () => mixedRows().map((tr) => tr.querySelector('.util-zone').textContent.trim());
check('a missing detonation zone sorts last, never first (A to Z)', JSON.stringify(detCells()) === JSON.stringify(['B Site', 'Mid', '\u2014', '\u2014']),
  JSON.stringify(detCells()));
clickEl(headerTh('Detonation position').querySelector('button'));
await settle();
check('a missing detonation zone still sorts last when reversed', JSON.stringify(detCells()) === JSON.stringify(['Mid', 'B Site', '\u2014', '\u2014']),
  JSON.stringify(detCells()));

// 11d. The popup header leads with the map.
await show({ pin: `31:100:${THROWER}` });
const mapDt = dialog() && dialog().querySelector('.utility-pin-fields dt');
check('the popup header leads with the map', mapDt && mapDt.textContent.trim() === 'Map'
  && dialog().querySelector('.utility-pin-fields dd').textContent.trim() === 'de_mirage');

// 11e. The filter rows are centred (source contract: jsdom has no layout, and the global .util-filters rule of
// style-m3a.css is not loaded here). The view's own .util-filters sets align-items: stretch, so the global
// flex-end does not pin each row to the right; each row centres its buttons.
const libSrc = readFileSync(resolve('src/lib/views/UtilityLibrary.svelte'), 'utf8');
const ruleBody = (sel) => {
  const m = libSrc.match(new RegExp(`(?:^|\\n)\\s*${sel.replace('.', '\\.')} \\{([^}]*)\\}`));
  return m ? m[1] : '';
};
const filtersRule = ruleBody('.util-filters');
const filterRowRule = ruleBody('.util-filter-row');
check('the filter column does not align its rows to the end', /align-items:\s*stretch\s*;/.test(filtersRule)
  && !/align-items:\s*flex-end/.test(filtersRule), filtersRule.trim());
check('each filter row centres its buttons', /justify-content:\s*center\s*;/.test(filterRowRule), filterRowRule.trim());

// 11f. The table fills the height below the controls and scrolls only its content (source contract: jsdom has
// no layout, so the rules the component sets are read from its source). The root is the height chain's
// start (its height is the content box; min-height 0), the table wrapper is the one scroller (overflow-y auto,
// min-height 0, flex 1), and the thead is sticky so the header never scrolls away.
const scopedRule = (sel) => {
  const m = libSrc.match(new RegExp(`${sel.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{([^}]*)\\}`));
  return m ? m[1] : '';
};
const rootRule = scopedRule('.view.utility-library-view');
const wrapRule = scopedRule('.view.utility-library-view > :global(.utility-library-results)');
const theadRule = scopedRule('.view.utility-library-view > :global(.utility-library-results) :global(thead th)');
check('the view root fills the content height and can shrink (min-height 0)',
  /height:\s*calc\(100vh - 32px\)\s*;/.test(rootRule) && /min-height:\s*0\s*;/.test(rootRule), rootRule.trim());
check('the table wrapper takes the remaining height (flex 1, min-height 0)',
  /flex:\s*1\s+1\s+0\s*;/.test(wrapRule) && /min-height:\s*0\s*;/.test(wrapRule), wrapRule.trim());
check('the table wrapper is the scroll container (overflow-y auto)', /overflow-y:\s*auto\s*;/.test(wrapRule)
  && !/max-height:(?!\s*none\s*;)/.test(wrapRule), wrapRule.trim());
check('the thead is sticky at the top of the scroller, with an opaque background',
  /position:\s*sticky\s*;/.test(theadRule) && /top:\s*0\s*;/.test(theadRule) && /background:\s*var\(--panel\)\s*;/.test(theadRule),
  theadRule.trim());

// 11g. A pinned map that is NOT extracted has no map button, and its pins still show: the map filter hides a
// row only when its map is toggled off, and an unextracted map has no button to toggle.
const unextracted = pin({ matchId: 41, throwSeq: 41, throwTick: 150, map: 'de_nuke', kind: 'flash', throwerName: 'Hal',
  zone: 'Ramp', detZone: 'Ramp', damage: null, flashMs: 500, affected: '[]', state: 'current', detTick: 180 });
current = [...mixed, unextracted];
invalidate();
utilPins.refreshUtilPins();
await show(null);
check('a pin on an unextracted map still shows its row', namesOf().includes('Hal'), JSON.stringify(namesOf()));
check('an unextracted pinned map gets no map button', mapTile('de_nuke') === undefined);
check('the map buttons stay the extracted maps', JSON.stringify(mapButtonNames()) === JSON.stringify(['de_dust2', 'de_inferno', 'de_mirage']),
  JSON.stringify(mapButtonNames()));

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
