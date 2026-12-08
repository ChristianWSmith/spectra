import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fitRadar, RADAR_MIN_PX } from './fitradar.js';

// A fake layout: the card's root has `chromeBottom` as its bottom edge while the radar is
// collapsed (--radar-h 0px), and grows with the radar's height otherwise. The scroller's content
// bottom is `limit`.
function fakeLayout({ limit, chromeBottom, radarPx = 0 }) {
  const vars = {};
  const node = {
    style: { setProperty: (k, v) => (vars[k] = v) },
    querySelector: () => ({}),
    closest: () => scroller,
    parentElement: null,
  };
  const scroller = {
    getBoundingClientRect: () => ({ bottom: limit }),
  };
  const root = {
    getBoundingClientRect: () => ({ bottom: chromeBottom + (vars['--radar-h'] === '0px' ? 0 : radarPx) }),
  };
  node.parentElement = root;
  return { node, vars, seen: [] };
}

test('fitRadar: the radar cap is the room from the card to the scroller bottom, measured with the radar collapsed', () => {
  globalThis.window = { innerHeight: 900, addEventListener() {}, removeEventListener() {} };
  globalThis.getComputedStyle = () => ({ paddingBottom: '16px' });
  const f = fakeLayout({ limit: 900, chromeBottom: 300, radarPx: 999 });
  const a = fitRadar(f.node);
  // limit (884) - the chrome bottom with the radar collapsed (300) = 584px, whatever the radar's own size.
  assert.equal(f.vars['--radar-h'], '584px');
  a.destroy();
});

test('fitRadar: the cap never drops under the minimum', () => {
  globalThis.window = { innerHeight: 900, addEventListener() {}, removeEventListener() {} };
  globalThis.getComputedStyle = () => ({ paddingBottom: '0px' });
  const f = fakeLayout({ limit: 500, chromeBottom: 480 });
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], `${RADAR_MIN_PX}px`);
});

test('fitRadar: a node with no radar in it sets nothing', () => {
  const vars = {};
  const node = { style: { setProperty: (k, v) => (vars[k] = v) }, querySelector: () => null, closest: () => null, parentElement: null };
  globalThis.window = { innerHeight: 900, addEventListener() {}, removeEventListener() {} };
  fitRadar(node);
  assert.deepEqual(vars, {});
});
