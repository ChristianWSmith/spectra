// Appear animations (lib/appear.js): one observer on the body animates the outermost arrivals and
// nothing else. jsdom has no element.animate, so the test stubs it and records the calls.
// Run: node --test src/lib/appear.test.js   (from frontend/; jsdom is a devDependency)
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();
// services.js → the generated bindings: redirect them to the test stubs before the graph loads.
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><body></body>', { url: 'http://localhost/' });
const { window } = dom;
globalThis.window = window;
globalThis.document = window.document;
globalThis.Element = window.Element;
globalThis.MutationObserver = window.MutationObserver;
globalThis.getComputedStyle = window.getComputedStyle.bind(window);
globalThis.localStorage = window.localStorage;
globalThis.matchMedia = () => ({ matches: reduced });
let reduced = false;

// Every element.animate call, in order: the element and its frames.
const calls = [];
const animate = function (frames, opts) {
  calls.push({ el: this, frames, opts });
  return {};
};
window.Element.prototype.animate = animate;

const { startAppear, applyAppear, getAppear, normalizeAppear } = await import('./appear.js');
startAppear();
applyAppear('system');

const flush = () => new Promise((r) => setTimeout(r, 0));

// A fresh host per test, appended and let settle, so the host's own arrival is not counted and
// each host starts with an empty repeat window.
async function makeHost(tag = 'section') {
  const host = document.createElement(tag);
  document.body.appendChild(host);
  await flush();
  calls.length = 0;
  return host;
}

test('normalizeAppear: system, on, off; unset and corrupt read as system', () => {
  assert.equal(normalizeAppear('on'), 'on');
  assert.equal(normalizeAppear('off'), 'off');
  assert.equal(normalizeAppear('system'), 'system');
  assert.equal(normalizeAppear(undefined), 'system');
  assert.equal(normalizeAppear(null), 'system');
  assert.equal(normalizeAppear(false), 'system', 'the old boolean pref is not migrated');
});

test('applyAppear mirrors the choice into the cache and getAppear reads it back', () => {
  assert.equal(applyAppear('off'), 'off');
  assert.equal(localStorage.getItem('spectra:animations'), 'off');
  assert.equal(getAppear(), 'off');
  assert.equal(applyAppear('system'), 'system');
  assert.equal(getAppear(), 'system');
});

test('an arrival with children animates once, as the outermost node', async () => {
  const host = await makeHost();
  const page = document.createElement('div');
  page.innerHTML = '<p>a</p><p>b</p><ul><li>c</li></ul>';
  host.appendChild(page);
  await flush();
  assert.equal(calls.length, 1, 'one animation for the page, none for its children');
  assert.equal(calls[0].el, page);
  assert.deepEqual(calls[0].frames[0], { opacity: 0, translate: '0 6px' });
  assert.deepEqual(calls[0].frames[1], { opacity: 1, translate: '0 0' });
  assert.equal(calls[0].opts.duration, 160);
  assert.equal(calls[0].opts.fill, 'backwards', 'hidden until its turn, nothing left behind');
});

test('siblings that arrive together all animate, staggered within the cap', async () => {
  const host = await makeHost();
  const rows = [];
  for (let i = 0; i < 5; i++) {
    const row = document.createElement('div');
    rows.push(row);
    host.appendChild(row);
  }
  await flush();
  assert.equal(calls.length, 5, 'every sibling of the batch animates');
  assert.deepEqual(calls.map((c) => c.el), rows);
  const delays = calls.map((c) => c.opts.delay);
  assert.equal(delays[0], 0);
  assert.ok(delays.every((d, i) => i === 0 || d >= delays[i - 1]), 'delays rise');
  assert.ok(Math.max(...delays) <= 200, 'the stagger ends within 200 ms');
});

test('a node moved within one batch is a reorder, not an arrival', async () => {
  const host = await makeHost();
  const a = document.createElement('div');
  const b = document.createElement('div');
  host.append(a, b);
  await flush();
  calls.length = 0;
  // Remove and re-insert in the same task: one batch with a removal and an addition of the same node.
  host.insertBefore(b, a);
  await flush();
  assert.equal(calls.length, 0);
});

test('data-no-animate exempts an element and everything inside it', async () => {
  const host = await makeHost();
  const frozen = document.createElement('div');
  frozen.setAttribute('data-no-animate', '');
  frozen.innerHTML = '<span>inside</span>';
  host.appendChild(frozen);
  const inner = document.createElement('div');
  frozen.appendChild(inner);
  await flush();
  assert.equal(calls.length, 0);
  const free = document.createElement('div');
  host.appendChild(free);
  await flush();
  assert.equal(calls.length, 1, 'a sibling outside the opt-out still animates');
});

test('Match system: reduced motion turns it off, and follows a change live', async () => {
  const host = await makeHost();
  applyAppear('system');
  reduced = true;
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 0);
  reduced = false;
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1);
});

test('On animates even when reduced motion is set; Off never does', async () => {
  const host = await makeHost();
  reduced = true;
  applyAppear('on');
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1, 'On overrides the system setting');
  applyAppear('off');
  reduced = false;
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1, 'Off stops it at once');
  applyAppear('system');
  reduced = false;
});

test('a click just before an arrival bypasses the repeat guard; a background refresh does not', async () => {
  const host = await makeHost();
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1);
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1, 'background arrival inside the window is held back');
  document.body.dispatchEvent(new window.Event('pointerdown', { bubbles: true }));
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 2, 'the user caused it, so it animates');
  // Let the 500 ms input window lapse, so later tests see a background refresh again.
  await new Promise((r) => setTimeout(r, 600));
});

test('the Settings switch off stops animation at once, and on resumes it', async () => {
  const host = await makeHost();
  applyAppear('off');
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 0);
  applyAppear('on');
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1);
});

test('a batch above the cap animates the parent once, not each row', async () => {
  const host = await makeHost();
  const table = document.createElement('table');
  const tbody = document.createElement('tbody');
  table.appendChild(tbody);
  host.appendChild(table);
  await flush();
  calls.length = 0;
  for (let i = 0; i < 70; i++) {
    const tr = document.createElement('tr');
    tr.innerHTML = '<td>' + i + '</td>';
    tbody.appendChild(tr);
  }
  await flush();
  assert.equal(calls.length, 1, 'one animation for the body of rows');
  assert.equal(calls[0].el, tbody, 'the rows share a parent, which animates instead of each row');
  assert.deepEqual(calls[0].frames[0], { opacity: 0 }, 'a table section moves nothing, only fades');
});

test('a parent that animated a child in the last second skips the next arrival', async () => {
  const host = await makeHost();
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1);
  host.appendChild(document.createElement('div'));
  await flush();
  assert.equal(calls.length, 1, 'the repeat within the window is skipped');
});

test('a node Svelte removes in the same batch is not animated and not put back', async () => {
  const host = await makeHost();
  const gone = document.createElement('div');
  host.appendChild(gone);
  gone.remove();
  await flush();
  assert.equal(calls.length, 0);
  assert.equal(gone.isConnected, false, 'never re-inserted');
});

test('built-in exclusions: SVG, canvas and their ancestors are left out', async () => {
  const host = await makeHost();
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  host.appendChild(svg);
  await flush();
  assert.equal(calls.length, 0, 'an svg arrival is not animated');
  const canvas = document.createElement('canvas');
  host.appendChild(canvas);
  await flush();
  assert.equal(calls.length, 0, 'a canvas arrival is not animated');
});

test('no animation while a text field is focused in the same region', async () => {
  const host = await makeHost('section');
  const input = document.createElement('input');
  host.appendChild(input);
  input.focus();
  const results = document.createElement('div');
  host.appendChild(results);
  await flush();
  assert.equal(calls.length, 0, 'search results beside the field do not animate while typing');
  input.blur();
});

test('missing element.animate is a no-op and does not throw', async () => {
  const host = await makeHost();
  const saved = window.Element.prototype.animate;
  delete window.Element.prototype.animate;
  try {
    host.appendChild(document.createElement('div'));
    await flush();
    assert.equal(calls.length, 0);
  } finally {
    window.Element.prototype.animate = saved;
  }
});
