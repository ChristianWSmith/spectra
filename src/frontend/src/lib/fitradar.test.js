import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fitRadar, radarCapPx, trailingPx, RADAR_MIN_PX } from './fitradar.js';

// A fake layout in the scroll area's coordinates. The scroll area is a 900px box at the viewport's top
// with 16px bottom padding, so its content ends at 884 at scroll offset 0. The radar's top is
// `wrapContentTop` in content coordinates (the viewport position is that less the scroll offset), its
// bottom follows the cap it is given, the card's root ends `belowRoot` under the radar, and the chain of
// boxes from the root up to the scroll area adds the panel's padding and border under the card.
// `hidden` marks an ancestor between the card and the scroll area as hidden ({ display: 'none' } for the
// collapsed-pane case, { visibility: 'hidden' } for the other spelling) — the state fitRadar must never
// measure from; `observed` records the boxes fitRadar watches; `fire()` delivers their size changes to it.
function fakeLayout({ wrapContentTop = 300, belowRoot = 0, panel = { paddingBottom: '12px', borderBottomWidth: '1px' }, hidden = null } = {}) {
  const vars = {};
  const queue = [];
  const observed = [];
  let callback = null;
  const cs = (o) => ({ paddingBottom: '0px', borderBottomWidth: '0px', marginBottom: '0px', ...o });
  const state = { wrapContentTop, scrollTop: 0, belowRoot };
  const wrapBottom = () => state.wrapContentTop - state.scrollTop + (parseFloat(vars['--radar-h']) || 0);
  const wrap = { getBoundingClientRect: () => ({ top: state.wrapContentTop - state.scrollTop, bottom: wrapBottom() }) };
  const scroller = {
    cs: cs({ paddingBottom: '16px' }),
    clientTop: 0,
    clientHeight: 900,
    get scrollTop() {
      return state.scrollTop;
    },
    getBoundingClientRect: () => ({ top: 0, bottom: 900 }),
    parentElement: null,
  };
  const outer = panel ? { cs: cs(panel), parentElement: scroller, getBoundingClientRect: () => ({ top: 0, bottom: 0 }) } : null;
  const root = {
    cs: cs(),
    parentElement: outer ?? scroller,
    getBoundingClientRect: () => ({ top: 0, bottom: wrapBottom() + state.belowRoot }),
  };
  if (hidden) Object.assign((outer ?? root).cs, hidden);
  const node = {
    cs: cs(),
    style: {
      setProperty: (k, v) => (vars[k] = v),
      removeProperty: (k) => {
        delete vars[k];
      },
    },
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
      callback = cb;
    }
    observe(el) {
      observed.push(el);
    }
    disconnect() {}
  };
  const flush = () => {
    while (queue.length) queue.shift()();
  };
  // A box's size changed: the observer delivers, the write waits for the frame.
  const fire = () => callback([]);
  return { node, root, outer, scroller, vars, observed, flush, fire, state, wrapBottom };
}

test('radarCapPx: the radar top to the limit, less what sits under the radar; never under the minimum', () => {
  assert.equal(radarCapPx({ limit: 884, top: 300, chromeBelow: 13 }), 571);
  assert.equal(radarCapPx({ limit: 884, top: 300, chromeBelow: 13.6 }), 570);
  assert.equal(radarCapPx({ limit: 500, top: 480, chromeBelow: 0 }), RADAR_MIN_PX);
});

test('the hidden-pane residual: the CSS fallback geometry the show no longer paints', () => {
  // While --radar-h is unset (a pane hidden at mount, before the show writes), the
  // radar sizes to the stylesheet fallback: 60vh of the viewport (style-m3a.css,
  // .heat-canvas-wrap). The show no longer paints it at all: the hidden→shown
  // transition writes synchronously in the observer's delivery (pinned below), so
  // these numbers now document why the OLD frame path was wrong — under this file's
  // realistic rects (900px viewport, the radar 300px down with 13px under it) the
  // fallback is SMALLER than the correct cap (one under-sized frame per show), and
  // one geometry where it is TALLER follows.
  const viewport = 900;
  const fallback = 0.6 * viewport;
  const correct = radarCapPx({ limit: 884, top: 300, chromeBelow: 13 });
  assert.equal(correct, 571);
  assert.ok(fallback < correct, `fallback ${fallback}px < correct ${correct}px`);
  // The one geometry where the fallback IS taller: a very tall header floors the cap
  // at RADAR_MIN_PX, which 60vh exceeds — one frame too tall there under the frame
  // path, gone with the synchronous transition write.
  assert.ok(fallback > RADAR_MIN_PX, `fallback ${fallback}px > floor ${RADAR_MIN_PX}px`);
});

test('trailingPx: the bottom padding, bottom border and bottom margin of a box', () => {
  assert.equal(trailingPx({ paddingBottom: '12px', borderBottomWidth: '1px', marginBottom: '4px' }), 17);
  assert.equal(trailingPx({ paddingBottom: 'auto', borderBottomWidth: '0px', marginBottom: '0px' }), 0);
});

test('fitRadar: the radar ends at the scroller limit, less the trailing padding and border of the panel around the card', () => {
  const f = fakeLayout();
  fitRadar(f.node);
  // The content ends at 884. The panel adds 13px under the card: the cap is 884 - 300 - 13 = 571px.
  assert.equal(f.vars['--radar-h'], '571px');
  assert.equal(f.wrapBottom() + 13, 884);
});

test('fitRadar: a card with no panel around it has only its own remainder under the radar', () => {
  const f = fakeLayout({ panel: null, belowRoot: 40 });
  fitRadar(f.node);
  // 884 - 300 - 40 = 544px.
  assert.equal(f.vars['--radar-h'], '544px');
});

test('fitRadar: the cap is the same at any scroll offset of the scroll area', () => {
  const f = fakeLayout();
  f.state.scrollTop = 120;
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], '571px');
});

test('fitRadar: content that fills in above the card re-measures it, with no resize of the card', () => {
  const f = fakeLayout();
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], '571px');
  // A warnings panel lands above the tab bar: the card moves down 200px, its size and the scroll area's do not change.
  f.state.wrapContentTop += 200;
  f.fire();
  f.flush();
  assert.equal(f.vars['--radar-h'], '371px');
  assert.equal(f.wrapBottom() + 13, 884);
});

test('fitRadar: every box from the card up to the scroll area is observed', () => {
  const f = fakeLayout();
  fitRadar(f.node);
  assert.ok(f.observed.includes(f.node));
  assert.ok(f.observed.includes(f.root));
  assert.ok(f.observed.includes(f.outer));
  assert.ok(f.observed.includes(f.scroller));
});

test('fitRadar: a pane measured while hidden writes no cap, and the show writes the real one SYNCHRONOUSLY', () => {
  const f = fakeLayout({ wrapContentTop: 40, hidden: { display: 'none' } });
  fitRadar(f.node);
  // Hidden: the pane's collapsed rect would measure an 831px cap (the item-1 finding —
  // that write painted one stale too-tall frame when the pane showed), so nothing is
  // written at all and no value rides into the show.
  assert.equal(f.vars['--radar-h'], undefined);
  // The pane shows: the observer's delivery IS the hidden→shown transition, and it
  // writes the real cap right there — no frame of the smaller CSS fallback (60vh)
  // paints first (the match-view undersized-then-fits finding, 2026-12-11).
  f.outer.cs.display = 'block';
  f.state.wrapContentTop = 300;
  f.fire();
  assert.equal(f.vars['--radar-h'], '571px', 'the transition writes synchronously inside the delivery');
  // The write changed the card's box, so the observer delivers again: that follow-up
  // falls back to the frame path and, finding the value unchanged, writes nothing.
  f.vars['--radar-h'] = 'marker';
  f.fire();
  f.flush();
  assert.equal(f.vars['--radar-h'], 'marker', 'the follow-up delivery writes nothing (no loop)');
});

test('fitRadar: a cap written while visible is cleared when the pane hides, so the show cannot paint it stale', () => {
  const f = fakeLayout();
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], '571px');
  // The pane hides again (the other spelling of hidden, which inherits): the cap from
  // the visible pass is dropped rather than left to ride into the next show.
  f.outer.cs.visibility = 'hidden';
  f.fire();
  f.flush();
  assert.equal(f.vars['--radar-h'], undefined, 'the stale cap is cleared while hidden');
  f.outer.cs.visibility = 'visible';
  f.fire();
  f.flush();
  assert.equal(f.vars['--radar-h'], '571px');
});

test('fitRadar: a re-measure while visible is not made inside the ResizeObserver callback, and an unchanged value is not written again', () => {
  const f = fakeLayout();
  fitRadar(f.node);
  assert.equal(f.vars['--radar-h'], '571px');
  // A header grows: the observer delivers. The new cap waits for the frame.
  f.state.wrapContentTop += 200;
  f.fire();
  assert.equal(f.vars['--radar-h'], '571px');
  f.flush();
  assert.equal(f.vars['--radar-h'], '371px');
  // Delivered again with nothing changed: no write.
  f.vars['--radar-h'] = 'marker';
  f.fire();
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
