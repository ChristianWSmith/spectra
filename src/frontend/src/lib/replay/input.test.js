// Pins the pointer-pan release contract (lib/replay/input.js): a throw from
// the pan path must never leave the drag stuck (panning set, pointer
// captured), so later moves/ups still behave. Run from src/frontend:
//   node --test src/lib/replay/input.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { installBindingStubs } from '../../../test/install-binding-stubs.mjs';

// input.js reaches services.js (via download.js); the Wails bindings exist
// only after `wails3 generate bindings`, so redirect them to the test stubs
// before the first import of input.js.
installBindingStubs();
const { attachReplayInput } = await import('./input.js');

function fakeCanvas() {
  const listeners = new Map();
  const captured = new Set();
  return {
    listeners,
    captured,
    addEventListener(type, fn) {
      listeners.set(type, fn);
    },
    removeEventListener(type) {
      listeners.delete(type);
    },
    setPointerCapture(id) {
      captured.add(id);
    },
    releasePointerCapture(id) {
      if (!captured.has(id)) throw new Error('not captured');
      captured.delete(id);
    },
    getBoundingClientRect() {
      return { left: 0, top: 0 };
    },
    fire(type, ev) {
      listeners.get(type)?.(ev);
    },
  };
}

function setup({ panThrows = false } = {}) {
  const winListeners = new Map();
  globalThis.window = {
    addEventListener: (t, fn) => winListeners.set(t, fn),
    removeEventListener: (t) => winListeners.delete(t),
  };
  const canvas = fakeCanvas();
  const errors = [];
  const origError = console.error;
  console.error = (...args) => errors.push(args);
  let panCalls = 0;
  const calls = { panned: [], zoomed: [], draw: 0, requestDraw: 0 };
  const renderer = {
    panBy(dx, dy) {
      panCalls++;
      calls.panned.push([dx, dy]);
      if (panThrows) throw new Error('spatial boom');
    },
    draw() {
      calls.draw++;
    },
    requestDraw() {
      calls.requestDraw++;
    },
    zoomAt(factor, sx, sy) {
      calls.zoomed.push([factor, sx, sy]);
    },
  };
  let toggles = 0;
  const engine = {
    state: { followSlot: null, tick: 0 },
    onChange: () => () => {},
    setFollow() {},
    toggle() {
      toggles++;
    },
  };
  const input = attachReplayInput({
    canvas,
    engine,
    renderer,
    matchId: 'm',
    slotCount: 10,
  });
  return {
    canvas,
    input,
    errors,
    calls,
    keydown: (e) => winListeners.get('keydown')?.(e),
    get toggles() {
      return toggles;
    },
    restore() {
      console.error = origError;
      delete globalThis.window;
    },
    get panCalls() {
      return panCalls;
    },
  };
}

const ev = (x, y) => ({ button: 0, pointerId: 1, clientX: x, clientY: y });

test('a throwing pan move releases the drag: pointerup still releases capture', () => {
  const t = setup({ panThrows: true });
  try {
    t.canvas.fire('pointerdown', ev(10, 10));
    assert.ok(t.canvas.captured.has(1), 'pointer captured on down');
    assert.doesNotThrow(() => t.canvas.fire('pointermove', ev(20, 20)));
    assert.equal(t.canvas.captured.has(1), false, 'capture released after the throw');
    assert.equal(t.errors.length, 1, 'the failure is logged once');
    // A later pointerup after the failure must be a clean no-op.
    assert.doesNotThrow(() => t.canvas.fire('pointerup', ev(20, 20)));
    assert.equal(t.canvas.captured.size, 0);
  } finally {
    t.restore();
  }
});

test('a move after a failed pan does not re-enter the pan path', () => {
  const t = setup({ panThrows: true });
  try {
    t.canvas.fire('pointerdown', ev(10, 10));
    t.canvas.fire('pointermove', ev(20, 20));
    const before = t.panCalls;
    assert.doesNotThrow(() => t.canvas.fire('pointermove', ev(30, 30)));
    assert.equal(t.panCalls, before, 'panning is cleared, so no further panBy');
  } finally {
    t.restore();
  }
});

test('pointercancel after a failure also clears the drag without throwing', () => {
  const t = setup({ panThrows: true });
  try {
    t.canvas.fire('pointerdown', ev(10, 10));
    t.canvas.fire('pointermove', ev(20, 20));
    assert.doesNotThrow(() => t.canvas.fire('pointercancel', ev(20, 20)));
    assert.equal(t.canvas.captured.size, 0);
  } finally {
    t.restore();
  }
});

test('typing in a text field or a textarea swallows the replay keys; elsewhere Space plays', () => {
  const t = setup();
  try {
    const space = (target) => ({ key: ' ', target, preventDefault() {} });
    t.keydown(space({ tagName: 'TEXTAREA' }));
    t.keydown(space({ tagName: 'INPUT', type: 'text' }));
    t.keydown(space({ tagName: 'DIV', isContentEditable: true }));
    assert.equal(t.toggles, 0, 'typing must not play or pause');
    t.keydown(space({ tagName: 'INPUT', type: 'range' }));
    t.keydown(space({ tagName: 'DIV' }));
    assert.equal(t.toggles, 2, 'a slider and the page itself still take Space');
  } finally {
    t.restore();
  }
});

test('a normal drag is unchanged when nothing throws', () => {
  const t = setup({ panThrows: false });
  try {
    t.canvas.fire('pointerdown', ev(10, 10));
    t.canvas.fire('pointermove', ev(20, 20));
    assert.equal(t.panCalls, 1);
    assert.equal(t.errors.length, 0);
    t.canvas.fire('pointerup', ev(20, 20));
    assert.equal(t.canvas.captured.size, 0);
  } finally {
    t.restore();
  }
});

test('snapshot: a sharp frame is copied at once, with the tick it shows', async () => {
  const { snapshot } = await import('./input.js');
  let live = 0;
  const canvas = { toBlob() { live += 1; } };
  const copy = { toBlob(cb) { this.read = true; cb(null); } };
  let settled = 0;
  const renderer = {
    sharpSnapshot: () => ({ canvas: copy, tick: 9 }),
    settleSnapshot: () => {
      settled += 1;
      return new Promise(() => {});
    },
  };
  const seen = [];
  snapshot(canvas, 'm1', 9, (e) => seen.push(e), renderer);
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(copy.read, true, 'the copy is read at the press');
  assert.equal(live, 0, 'the live canvas is not read');
  assert.equal(settled, 0, 'no wait when the frame is sharp');
  assert.match(seen[0].message, /no data/);
});

test('snapshot: a frame not yet sharp waits for the first sharp paint, then reads the live canvas', async () => {
  const { snapshot } = await import('./input.js');
  let taken = 0;
  const canvas = {
    toBlob(cb) {
      taken += 1;
      cb(null); // no encoder here: the save fails, and the test reads the order only
    },
  };
  let release = null;
  const renderer = {
    sharpSnapshot: () => null,
    settleSnapshot: () => new Promise((resolve) => {
      release = () => resolve(42);
    }),
  };
  const seen = [];
  snapshot(canvas, 'm1', 7, (e) => seen.push(e), renderer);
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(taken, 0, 'nothing is read while the tiles settle');
  release();
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(taken, 1);
  assert.equal(seen.length, 1);
  assert.match(seen[0].message, /no data/);
});

test('a burst of pointer moves moves the camera by the full sum and asks for one paint each, never a synchronous draw', () => {
  const t = setup();
  try {
    t.canvas.fire('pointerdown', ev(100, 100));
    for (let k = 1; k <= 50; k++) t.canvas.fire('pointermove', ev(100 + k * 2, 100 - k));
    assert.equal(t.calls.panned.length, 50, 'every move reaches panBy (no move is dropped)');
    const sum = t.calls.panned.reduce((a, [dx, dy]) => [a[0] + dx, a[1] + dy], [0, 0]);
    assert.deepEqual(sum, [100, -50], 'the camera gets the whole drag');
    assert.equal(t.calls.requestDraw, 50, 'each move schedules the shared frame paint');
    assert.equal(t.calls.draw, 0, 'no synchronous full repaint per pointer move');
  } finally {
    t.restore();
  }
});

test('a wheel tick zooms synchronously and schedules the frame paint, not a draw', () => {
  const t = setup();
  try {
    t.canvas.fire('wheel', { deltaY: -1, clientX: 40, clientY: 30, preventDefault() {} });
    assert.equal(t.calls.zoomed.length, 1);
    assert.equal(t.calls.requestDraw, 1);
    assert.equal(t.calls.draw, 0);
  } finally {
    t.restore();
  }
});
