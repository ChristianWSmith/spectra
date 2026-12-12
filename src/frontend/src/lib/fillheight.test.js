// fillheight.test.js — the fillHeight action's measure, in Node with a small
// element fake (no jsdom): the narrow-screen clear, the window and scroller
// height math, the hidden-chain bail (a display:none or visibility:hidden pane
// never writes a height from its zeroed rect — and clears one an earlier
// visible pass wrote, re-measuring when the pane shows), and the observer walk
// every box from the panel up to the scroller — the re-measure an error line
// appearing or dismissed above the panel depends on (fitradar.js documents the
// same walk).
// Run: node --test src/lib/fillheight.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { fillHeight, NARROW_PX } from './fillheight.js';

// A minimal element: a parent chain, a rect, an inline style and the one
// closest() query fillHeight makes. `display`/`visibility` feed the fake
// getComputedStyle below, standing in for what a stylesheet computes.
const makeEl = ({ display = 'block', visibility = 'visible', top = 0, className = '' } = {}) => ({
  parentElement: null,
  className,
  display,
  visibility,
  top,
  clientHeight: 0,
  scrollTop: 0,
  style: {},
  getBoundingClientRect() {
    return { top: this.top };
  },
  closest(sel) {
    if (sel !== '.content') return null;
    for (let el = this; el; el = el.parentElement) {
      if (el.className.split(/\s+/).includes('content')) return el;
    }
    return null;
  },
});

// The observed elements of every observer a fillHeight action created during
// one test, in creation order.
let observers = [];
class RecordingRO {
  constructor(cb) {
    this.cb = cb;
    this.observed = [];
    observers.push(this);
  }
  observe(el) {
    this.observed.push(el);
  }
  unobserve(el) {
    this.observed = this.observed.filter((e) => e !== el);
  }
  disconnect() {
    this.observed = [];
  }
}

// The window/getComputedStyle/ResizeObserver environment one test runs in;
// restored afterwards so the next test starts from Node's own globals.
const withEnv = (win, fn) => {
  const prev = {
    window: globalThis.window,
    getComputedStyle: globalThis.getComputedStyle,
    ResizeObserver: globalThis.ResizeObserver,
    hadWindow: 'window' in globalThis,
  };
  globalThis.window = win;
  globalThis.getComputedStyle = (el) => ({ display: el.display, visibility: el.visibility });
  globalThis.ResizeObserver = RecordingRO;
  observers = [];
  try {
    return fn();
  } finally {
    if (prev.hadWindow) globalThis.window = prev.window;
    else delete globalThis.window;
    if (prev.getComputedStyle === undefined) delete globalThis.getComputedStyle;
    else globalThis.getComputedStyle = prev.getComputedStyle;
    if (prev.ResizeObserver === undefined) delete globalThis.ResizeObserver;
    else globalThis.ResizeObserver = prev.ResizeObserver;
  }
};

const fakeWindow = (over = {}) => ({
  innerWidth: 1200,
  innerHeight: 900,
  addEventListener() {},
  removeEventListener() {},
  ...over,
});

test('a narrow window leaves the panel to its content (the height is cleared)', () => {
  withEnv(fakeWindow({ innerWidth: NARROW_PX }), () => {
    const node = makeEl({ top: 50 });
    fillHeight(node);
    assert.equal(node.style.height, '', 'no height is written at the breakpoint');
    assert.deepEqual(observers[0].observed, [node], 'the walk still observed the panel itself');
  });
});

test('with no content scroller the height runs from the window bottom', () => {
  withEnv(fakeWindow(), () => {
    const node = makeEl({ top: 100 });
    fillHeight(node);
    // 900 (innerHeight) − 100 (top) − 20 (the default gap).
    assert.equal(node.style.height, '780px');
    // No scroller to stop at: the walk runs to the document root.
    const root = makeEl();
    const mid = makeEl();
    mid.parentElement = root;
    const scoped = makeEl({ top: 100 });
    scoped.parentElement = mid;
    fillHeight(scoped, 20);
    assert.deepEqual(observers[1].observed, [scoped, mid, root]);
  });
});

test('with a content scroller the height runs from the scroller bottom, floored at 240', () => {
  withEnv(fakeWindow(), () => {
    const scroller = makeEl({ className: 'content', top: 40 });
    scroller.clientHeight = 600;
    scroller.scrollTop = 0;
    const node = makeEl({ top: 100 });
    node.parentElement = scroller;
    fillHeight(node);
    // offset = 100 − 40 + 0 = 60; 600 − 60 − 20 = 520.
    assert.equal(node.style.height, '520px');

    scroller.clientHeight = 100; // less room than the floor allows
    fillHeight(node, 20);
    assert.equal(node.style.height, '240px', 'the 240px floor holds');
  });
});

test('a hidden chain never writes a height from its zeroed rect, and re-measures on the show', () => {
  withEnv(fakeWindow(), () => {
    const scroller = makeEl({ className: 'content', top: 40 });
    scroller.clientHeight = 600;
    const mid = makeEl({ display: 'none' }); // the collapsed sub-tab pane
    mid.parentElement = scroller;
    const node = makeEl({ top: 100 });
    node.parentElement = mid;
    fillHeight(node);
    assert.equal(node.style.height, '', 'the hidden pass writes nothing (the garbage height it used to)');

    // The pane shows: its box changes, the observer re-measures, the height lands.
    mid.display = 'block';
    observers[0].cb([]);
    assert.equal(node.style.height, '520px', 'the visible pass writes the real height');

    // visibility:hidden is caught by the same spelling, and clears the written height.
    mid.visibility = 'hidden';
    observers[0].cb([]);
    assert.equal(node.style.height, '', 'a hidden pane clears the height an earlier pass wrote');
  });
});

test('the observer walks every box from the panel up to the scroller, stopping there', () => {
  withEnv(fakeWindow(), () => {
    const above = makeEl(); // a box ABOVE the scroller: not part of the walk
    const scroller = makeEl({ className: 'content', top: 0 });
    scroller.clientHeight = 600;
    scroller.parentElement = above;
    const mid = makeEl({ top: 60 });
    mid.parentElement = scroller;
    const node = makeEl({ top: 100 });
    node.parentElement = mid;
    fillHeight(node);
    // node, mid and the scroller itself — the error line's box (mid) is what
    // changes when a warning above the panel is added or dismissed.
    assert.deepEqual(observers[0].observed, [node, mid, scroller]);
    assert.ok(!observers[0].observed.includes(above), 'the walk stops at the scroller');
  });
});
