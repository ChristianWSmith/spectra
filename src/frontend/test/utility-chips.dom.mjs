import './compile-worker-node.mjs';
// jsdom driver for the utility throw chips: ThrowChips (components/ThrowChips.svelte) renders the
// same chips as the match view's throw log row (UtilLogRow, which mounts ThrowChips for its
// thrower cell), in the same order and wording, for every throw state: stance, strength, jump,
// movement (the speed bands) and the direction glyph (only for a moving throw with a dir, with its
// rotation and its title). A throw with no state renders no chip.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node --conditions browser test/utility-chips.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { copyClosure, freshCache } from './copy-closure.mjs';

// svelte's package exports pick the SERVER build without the `browser` condition, so the driver
// adds it for every svelte specifier before anything imports one (as stat-card.dom.mjs does).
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
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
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

// ThrowChips and UtilLogRow (and their closure: strings, fmt, throwfacts, the pins store) are
// copied into the cache and compiled; services.js is the stub copyClosure writes.
const dir = freshCache('utility-chips');
mkdirSync(dir, { recursive: true });
copyClosure({
  dir,
  entries: ['components/ThrowChips.svelte', 'components/UtilLogRow.svelte'],
});

const { mount } = await import('svelte');
const { default: ThrowChips } = await import(pathToFileURL(join(dir, 'components', 'ThrowChips.js')).href);
const { default: UtilLogRow } = await import(pathToFileURL(join(dir, 'components', 'UtilLogRow.js')).href);
const S = await import(pathToFileURL(join(dir, 'strings', 'index.js')).href);
const U = S.utility;

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));

// The chip read: the same selector and mapping for both mounts, so the comparison is the rendered
// chips themselves. A direction chip reads as dir:<title> plus its codicon rotation.
function chipsIn(root) {
  return [...root.querySelectorAll('.util-throw-chip, .util-dir')].map((el) =>
    el.classList.contains('util-dir') ? 'dir:' + el.title + ':' + (el.querySelector('.codicon')?.className.match(/codicon-[\w-]+/)?.[0] ?? '') : el.textContent.trim(),
  );
}

// ThrowChips mounted on its own (the utility library's popup header).
function mountChips(t) {
  const target = document.createElement('div');
  document.body.appendChild(target);
  const app = mount(ThrowChips, { target, props: { t } });
  return { target, app };
}
// UtilLogRow mounted as the match view's row: only the thrower cell's chips are read.
function mountRow(throwState) {
  const target = document.createElement('table');
  document.body.appendChild(target);
  const tbody = document.createElement('tbody');
  target.appendChild(tbody);
  const r = {
    thrower: '76561198000000001',
    throwerName: 'Alice',
    round: 1,
    throwTick: 1000,
    kind: 'he',
    damage: 0,
    flashMsTotal: 0,
    affected: '[]',
    detZone: '',
    throwZone: '',
    throw: throwState,
  };
  mount(UtilLogRow, { target: tbody, props: { r, tickRate: 64, rounds: new Map() } });
  return tbody;
}

// The states: each a throw as the throw contract stores it (throwfacts.js parseThrow).
const STATES = {
  standingStill: { strength: 'middle', crouch: false, jump: false, speed: 0, dir: 'f' },
  crouchingWalkingForward: { strength: 'left', crouch: true, jump: false, speed: 100, dir: 'f' },
  jumpingRunningForwardLeft: { strength: 'right', crouch: false, jump: true, speed: 250, dir: 'fl' },
  walkingBackRight: { strength: 'middle', crouch: false, jump: false, speed: 130, dir: 'br' },
  runningLeftNoStance: { strength: 'left', speed: 131, dir: 'l' },
  noState: null,
};

const expected = {
  standingStill: ['middle', 'standing', 'still'],
  crouchingWalkingForward: ['left', 'crouching', 'walking', `dir:${U.dirForward}:codicon-arrow-up`],
  jumpingRunningForwardLeft: ['right', 'standing', 'jumping', 'running', `dir:${U.dirForwardLeft}:codicon-arrow-up`],
  walkingBackRight: ['middle', 'standing', 'walking', `dir:${U.dirBackRight}:codicon-arrow-up`],
  runningLeftNoStance: ['left', 'running', `dir:${U.dirLeft}:codicon-arrow-left`],
  noState: [],
};

console.log('A. ThrowChips renders the throw state, one chip per aspect, in order');
{
  const { target } = mountChips(STATES.jumpingRunningForwardLeft);
  check('jump, running and the diagonal direction render', JSON.stringify(chipsIn(target)) === JSON.stringify(expected.jumpingRunningForwardLeft), JSON.stringify(chipsIn(target)));
  check('the direction chip is a glyph, not a word (no util-throw-chip for it)', target.querySelectorAll('.util-throw-chip').length === 4 && target.querySelectorAll('.util-dir').length === 1);
  check('the glyph is rotated 45 degrees for fl', target.querySelector('.util-dir .codicon')?.style.transform === 'rotate(-45deg)', target.querySelector('.util-dir .codicon')?.style.transform);
  check('the direction chip carries its title and aria-label', target.querySelector('.util-dir')?.getAttribute('aria-label') === U.dirForwardLeft && target.querySelector('.util-dir')?.title === U.dirForwardLeft);
}
{
  const { target } = mountChips(STATES.standingStill);
  check('a standing, still throw shows no direction chip', JSON.stringify(chipsIn(target)) === JSON.stringify(expected.standingStill), JSON.stringify(chipsIn(target)));
}
{
  const { target } = mountChips(STATES.runningLeftNoStance);
  check('a throw with no stance flag shows no stance chip', JSON.stringify(chipsIn(target)) === JSON.stringify(expected.runningLeftNoStance), JSON.stringify(chipsIn(target)));
}
{
  const { target } = mountChips(STATES.noState);
  check('no throw renders no chips', target.childNodes.length === 0 || chipsIn(target).length === 0, JSON.stringify(chipsIn(target)));
}

console.log('B. the speed bands: 130 is walking, 131 is running, 0 is still');
{
  const walk = mountChips({ strength: 'middle', speed: 130, dir: 'f' });
  check('speed 130 reads walking with a direction', chipsIn(walk.target).includes(U.chipWalking), JSON.stringify(chipsIn(walk.target)));
  const run = mountChips({ strength: 'middle', speed: 131, dir: 'f' });
  check('speed 131 reads running', chipsIn(run.target).includes(U.chipRunning), JSON.stringify(chipsIn(run.target)));
  const still = mountChips({ strength: 'middle', speed: 0, dir: 'f' });
  check('speed 0 reads still and drops the direction', chipsIn(still.target).includes(U.chipStill) && !still.target.querySelector('.util-dir'), JSON.stringify(chipsIn(still.target)));
}

console.log('C. the match view row shows the same chips as ThrowChips');
for (const [name, st] of Object.entries(STATES)) {
  const row = mountRow(st);
  const rowChips = chipsIn(row);
  const own = mountChips(st);
  const standalone = chipsIn(own.target);
  check(`match row and ThrowChips agree: ${name}`, JSON.stringify(rowChips) === JSON.stringify(standalone), `row=${JSON.stringify(rowChips)} standalone=${JSON.stringify(standalone)}`);
  check(`match row chips match the pinned expectation: ${name}`, JSON.stringify(rowChips) === JSON.stringify(expected[name]), JSON.stringify(rowChips));
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
await sleep();
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
