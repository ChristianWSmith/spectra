import './compile-worker-node.mjs';
import { completeClosure, copyClosure, flatImports } from './copy-closure.mjs';
// jsdom driver for MatchPicker: open/close, filtering, keyboard nav,
// selection, click-outside — and section H's render cap (a 250-match
// library renders the first 200 rows plus the "type more to narrow" hint;
// the filter is applied to the whole set BEFORE the cap).
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`, which makes the next
// `npm ci` prune it). From frontend/ run:
//   node --conditions browser test/match-picker.dom.mjs
// (must be run with frontend/ as the working directory)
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

const dir = join('.dom-cache', 'match-picker');
// The modules the components reach are copied by closure (test/copy-closure.mjs). The harness's own
// compiles below overwrite the entries it customizes, so its rewrites still win.
copyClosure({
  dir,
  entries: [
  'components/MatchPicker.svelte',
  'components/Popover.svelte',
  'components/StatusChip.svelte',
  'listnav.js',
  ],
});
mkdirSync(dir, { recursive: true });

const svelteCompile = (src, filename, out) => {
  const code = compile(flatImports(src), { filename, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
};

// fmt.js (plain ESM) → local copy (+ its rounds.js dependency — fmt's
// chatClock applies the canonical isCounted rule from lib/rounds.js).
writeFileSync(join(dir, 'fmt.js'), readFileSync('src/lib/fmt.js', 'utf8'));
writeFileSync(join(dir, 'rounds.js'), readFileSync('src/lib/rounds.js', 'utf8'));

// StatusChip (no imports) → local bundle.
svelteCompile(
  readFileSync('src/lib/components/StatusChip.svelte', 'utf8').replace("from '../fmt.js'", "from './fmt.js'"),
  'StatusChip.svelte',
  join(dir, 'statuschip.js'),
);

// MatchPicker → rewrite its .svelte / ../fmt.js imports to local bundles.
const popSrc = readFileSync('src/lib/components/Popover.svelte', 'utf8');
svelteCompile(popSrc, 'Popover.svelte', join(dir, 'popover.js'));

const mpSrc = readFileSync('src/lib/components/MatchPicker.svelte', 'utf8')
  .replace("import { fmtDate, fmtDuration } from '../fmt.js';", "import { fmtDate, fmtDuration } from './fmt.js';")
  .replace("import StatusChip from './StatusChip.svelte';", "import StatusChip from './statuschip.js';")
  .replace("import Popover from './Popover.svelte';", "import Popover from './popover.js';")
  // plumbing (Strings Stage 3): the picker imports the strings catalog.
  .replace("from '../strings/index.js'", `from '${pathToFileURL('src/lib/strings/index.js').href}'`);
// The bundle sits at the cache root, so a top-level module (../listnav.js) is its sibling copy.
svelteCompile(mpSrc.replace(/from '\.\.\/([\w.-]+\.js)'/g, "from './$1'"), 'MatchPicker.svelte', join(dir, 'matchpicker-bundle.js'));

// Harness.
const harnessSrc = readFileSync('test/match-picker.harness.svelte', 'utf8');
const harnessOut = join(dir, 'harness.js');
svelteCompile(harnessSrc, 'harness.svelte', harnessOut);

// The hand-written files above import their src/lib modules; the closure walk copies what they reach.
completeClosure({ dir });
const { mount } = await import('svelte');
const mod = await import(pathToFileURL(harnessOut).href);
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
const trigger = () => $('.mp-trigger')[0];
const pop = () => $('.mp-pop')[0];
const rows = () => $('.mp-opt');
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const key = (el, k) =>
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));

console.log('A. trigger shows the current match');
check('trigger exists', !!trigger());
check('map shown', trigger().textContent.includes('de_cache'), trigger().textContent);
check('score shown', trigger().textContent.includes('10') && trigger().textContent.includes('13'));
check('id shown', trigger().textContent.includes('#2'));
check('aria-expanded false when closed', trigger().getAttribute('aria-expanded') === 'false');
check('id kept for the glossary', trigger().id === 'expl-match');

console.log('B. click opens the popover');
click(trigger());
await sleep();
check('popover open', !!pop());
check('3 options listed', rows().length === 3, String(rows().length));
check('aria-expanded true', trigger().getAttribute('aria-expanded') === 'true');
check('current row marked', !!$('.mp-opt.current'));
check(
  'current row is the selected match',
  $('.mp-opt.current')[0]?.id === 'mp-opt-2',
  $('.mp-opt.current')[0]?.id,
);
check('first row highlighted', rows()[0].classList.contains('active'));
check('status chip rendered', !!$('.mp-opt .chip.status'));
check(
  'matchup line present',
  $('.mp-opt')[0].textContent.includes('Team Alpha vs Team Beta'),
  $('.mp-opt')[0].textContent,
);
check(
  'missing matchup falls back gracefully',
  $('.mp-opt')[1].textContent.includes('#5'),
  $('.mp-opt')[1].textContent,
);
await sleep(30);
check('filter input focused', document.activeElement === $('.mp-search')[0]);

console.log('C. filtering');
const input = $('.mp-search')[0];
input.value = 'mirage';
input.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
await sleep();
check('one row after filter', rows().length === 1, String(rows().length));
check('filtered row is de_mirage', rows()[0].textContent.includes('de_mirage'));
input.value = 'zzz';
input.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
await sleep();
check('empty state message', document.body.textContent.includes('No matches match'), '');
check('no rows for no match', rows().length === 0);
input.value = '';
input.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
await sleep();
check('filter cleared restores list', rows().length === 3);

console.log('D. keyboard: arrows move, Enter selects');
key(input, 'ArrowDown');
await sleep(10);
check('arrow moves highlight to row 1', rows()[1].classList.contains('active'));
key(input, 'ArrowDown');
await sleep(10);
check('arrow moves highlight to row 2', rows()[2].classList.contains('active'));
key(input, 'Enter');
await sleep();
check('selection recorded', JSON.stringify(globalThis.__selected) === '[7]', JSON.stringify(globalThis.__selected));
check('popover closed after select', !pop());
check('trigger now shows de_nuke', trigger().textContent.includes('de_nuke'), trigger().textContent);
check(
  'focus returned to trigger',
  document.activeElement === trigger(),
  document.activeElement && document.activeElement.className,
);

console.log('E. Escape closes');
click(trigger());
await sleep();
check('reopened', !!pop());
key(document, 'Escape');
await sleep();
check('escape closed it', !pop());

console.log('F. click outside closes');
click(trigger());
await sleep();
check('reopened again', !!pop());
document.body.dispatchEvent(
  new dom.window.Event('pointerdown', { bubbles: true }),
);
await sleep();
check('outside pointerdown closed it', !pop());

console.log('G. clicking the trigger while open closes (no double toggle)');
click(trigger());
await sleep();
check('open', !!pop());
click(trigger());
await sleep();
check('closed by trigger click', !pop());

// ---------------------------------------------------------------------------
// Section H: the render cap. The same mounted picker is handed a
// 250-match library: only RENDER_CAP (200) rows mount, the muted hint
// names the cap and the total, and the SEARCH still runs over the whole
// set before the cap (a 250-hit filter is still capped; a narrow filter
// renders every hit with no hint).
console.log('H. render cap: 250 matches render 200 + hint');
const bigMatches = [];
for (let i = 249; i >= 0; i--) {
  bigMatches.push({
    id: 3000 + i,
    map: i % 50 === 0 ? 'de_mirage' : 'de_cache',
    scoreCT: 13,
    scoreT: 9,
    ctName: 'Team Alpha',
    tName: 'Team Beta',
    realRounds: 24,
    durationS: 2400,
    extractedAt: '2026-10-01T00:00:00Z',
    status: 'ready',
    path: '/demos/bulk.dem',
  });
}
globalThis.__setMatches(bigMatches);
click(trigger());
await sleep();
check('capped library renders 200 rows', rows().length === 200, String(rows().length));
check(
  'muted hint names the cap and the total',
  document.body.textContent.includes('Showing 200 of 250 — type more to narrow'),
  pop() ? pop().textContent.replace(/\s+/g, ' ').slice(-160) : 'no popover',
);
const capInput = $('.mp-search')[0];
const typeIn = (v) => {
  capInput.value = v;
  capInput.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
};
// Filtering happens BEFORE the cap: 'de_' matches all 250 rows.
typeIn('de_');
await sleep();
check('filter over 250 hits is still capped at 200', rows().length === 200, String(rows().length));
check(
  'hint stays while the cap still bites',
  document.body.textContent.includes('Showing 200 of 250'),
);
typeIn('mirage');
await sleep();
check('narrow filter renders every hit (5)', rows().length === 5, String(rows().length));
check(
  'hint gone when the cap does not bite',
  !document.body.textContent.includes('Showing 200 of 250'),
);
// Keyboard + Enter operate on the RENDERED list.
typeIn('');
await sleep();
key(capInput, 'ArrowDown');
await sleep(10);
check('arrow highlights the second rendered row', rows()[1].classList.contains('active'));
key(capInput, 'Enter');
await sleep();
check(
  'Enter selects a rendered (capped) row',
  globalThis.__selected.at(-1) === bigMatches[1].id,
  JSON.stringify(globalThis.__selected),
);
check('popover closed after the capped select', !pop());

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
