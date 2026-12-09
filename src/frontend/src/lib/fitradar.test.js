import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fitRadar, radarCapPx, trailingPx, RADAR_MIN_PX } from './fitradar.js';

// A fake layout: the radar's top edge is fixed at `wrapTop`, its bottom follows the cap it is given
// (the radar fills its cap), the card's root ends `belowRoot` under the radar, and the chain of
// boxes up to the scroller (a panel, optionally) adds its trailing padding and border.
function fakeLayout({ limit = 900, wrapTop = 300, belowRoot = 0, panel = { paddingBottom: '12px', borderBottomWidth: '1px' } }) {
  const vars = {};
  const queue = [];
  const observers = [];
  const cs = (o) => ({ paddingBottom: '0px', borderBottomWidth: '0px', marginBottom: '0px', ...o });
  const wrapBottom = () => wrapTop + (parseFloat(vars['--radar-h']) || 0);
  const wrap = { getBoundingClientRect: () => ({ top: wrapTop, bottom: wrapBottom() }) };
  const state = { limit };
  const scroller = { cs: cs({ paddingBottom: '16px' }), getBoundingClientRect: () => ({ bottom: state.limit }), parentElement: null };
  const outer = panel ? { cs: cs(panel), parentElement: scroller, getBoundingClientRect: () => ({ bottom: 0 }) } : null;
  const root = {
    cs: cs(),
    parentElement: outer ?? scroller,
    getBoundingClientRect: () => ({ bottom: wrapBottom() + belowRoot }),
  };
  const node = {
    style: { setProperty: (k, v) => (vars[k] = v) },
    parentElement: root,
    querySelector: (sel) => (sel === '.heat-canvas-wrap' ? wrap : null),
    closest: () => scroller,
  };
  globalThis.getComputedStyle = (el) => el.cs;
  globalThis.window = { innerHeight: 900, addEventListener() {}, removeEventListener() {} };
  globalThis.requestAnimationFrame = (fn) => queue.push(fn);
  globalThis.cancelAnimationFrame = () => {};
  globalThis.ResizeObserver = class {
    constructor(cb) {
      this.cb = cb;
      observers.push(this);
    }
    observe() {}
    disconnect() {}
  };
  const flush = () => {
    while (queue.length) queue.shift()();
  };
  return { node, vars, observers, flush, wrapBottom, state };
}

test('radarCapPx: the radar top to the limit, less what sits under the radar; never under the minimum', () => {
  assert.equal(radarCapPx({ limit: 884, top: 300, chromeBelow: 13 }), 571);
  assert.equal(radarCapPx({ limit: 884, top: 300, chromeBelow: 13.6 }), 570);
  assert.equal(radarCapPx({ limit: 500, top: 480, chromeBelow: 0 }), RADAR_MIN_PX);
});

test('trailingPx: the bottom padding, bottom border and bottom margin of a box', () => {
  assert.equal(trailingPx({ paddingBottom: '12px', borderBottomWidth: '1px', marginBottom: '4px' }), 17);
  assert.equal(trailingPx({ paddingBottom: 'auto', borderBottomWidth: '0px', marginBottom: '0px' }), 0);
});

test('fitRadar: the radar ends at the scroller limit, less the trailing padding and border of the panel around the card', () => {
  const f = fakeLayout({ limit: 900 });
  fitRadar(f.node);
  // The scroller's content ends at 884 (900 less its 16px padding). The panel adds 13px under the card,
  // so the radar's cap is 884 - 300 - 13 = 571px and the panel's bottom lands exactly on 884.
  assert.equal(f.vars['--radar-h'], '571px');
  assert.equal(f.wrapBottom() + 13, 884);
});

test('fitRadar: a card with no panel around it has only its own remainder under the radar', () => {
  const f = fakeLayout({ limit: 900, panel: null, belowRoot: 40 });
  fitRadar(f.node);
  // 884 - 300 - 40 = 544px.
  assert.equal(f.vars['--radar-h'], '544px');
});

test('fitRadar: the write is not made inside the ResizeObserver callback, and an unchanged value is not written again', () => {
  const f = fakeLayout({ limit: 900 });
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], '571px');
  // The scroller shrinks; the observer delivers. The new cap waits for the frame.
  f.state.limit = 800;
  f.observers[0].cb([]);
  assert.equal(f.vars['--radar-h'], '571px');
  f.flush();
  assert.equal(f.vars['--radar-h'], '471px');
  // Delivered again with nothing changed: no write.
  f.vars['--radar-h'] = 'marker';
  f.observers[0].cb([]);
  f.flush();
  assert.equal(f.vars['--radar-h'], 'marker');
});

test('fitRadar: a node with no radar in it sets nothing', () => {
  const vars = {};
  const node = { style: { setProperty: (k, v) => (vars[k] = v) }, querySelector: () => null, closest: () => null, parentElement: null };
  globalThis.window = { innerHeight: 900, addEventListener() {}, removeEventListener() {} };
  fitRadar(node);
  assert.deepEqual(vars, {});
});
