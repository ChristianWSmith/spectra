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

function setup({ panThrows = false, draw } = {}) {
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
  const follows = [];
  const engine = {
    state: { followSlot: null, tick: 0 },
    onChange: () => () => {},
    setFollow(v) {
      follows.push(v);
    },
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
    draw,
  });
  return {
    canvas,
    engine,
    input,
    errors,
    calls,
    follows,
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

// A pan is a middle-button drag (the pan of every radar view).
const ev = (x, y) => ({ button: 1, pointerId: 1, clientX: x, clientY: y, preventDefault() {} });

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

// Draw mode (the draw adapter of attachReplayInput): a left press is a mark's gesture, never a pan
// and never a follow release, Shift or not; a middle press pans; the held-back keys are refused;
// Escape and the undo and redo shortcuts go to the draw mode only while it is on.
function drawAdapter(on = true) {
  const log = [];
  return {
    log,
    adapter: {
      active: () => on,
      down: (x, y) => log.push(['down', x, y]),
      move: (x, y) => log.push(['move', x, y]),
      up: (x, y) => log.push(['up', x, y]),
      cancel: () => log.push(['cancel']),
      escape: () => {
        log.push(['escape']);
        return true;
      },
      undo: () => log.push(['undo']),
      redo: () => log.push(['redo']),
    },
  };
}

test('draw mode: a left press starts a mark, its moves and release go to the draw mode, no pan or follow release', () => {
  const { adapter, log } = drawAdapter(true);
  const s = setup({ draw: adapter });
  s.follows.length = 0;
  s.canvas.fire('pointerdown', { button: 0, pointerId: 1, clientX: 10, clientY: 20, shiftKey: false });
  s.canvas.fire('pointermove', { button: 0, pointerId: 1, clientX: 30, clientY: 25 });
  s.canvas.fire('pointerup', { button: 0, pointerId: 1, clientX: 40, clientY: 25 });
  assert.deepEqual(log, [['down', 10, 20], ['move', 30, 25], ['up', 40, 25]]);
  assert.equal(s.calls.panned.length, 0);
  assert.equal(s.follows.length, 0);
  s.restore();
});

test('draw mode: a middle press pans; a Shift+left press is a mark, not a pan', () => {
  const { adapter, log } = drawAdapter(true);
  const s = setup({ draw: adapter });
  s.canvas.fire('pointerdown', { button: 1, pointerId: 2, clientX: 0, clientY: 0, shiftKey: false, preventDefault() {} });
  s.canvas.fire('pointermove', { button: 1, pointerId: 2, clientX: 5, clientY: 6, preventDefault() {} });
  s.canvas.fire('pointerup', { button: 1, pointerId: 2, clientX: 5, clientY: 6, preventDefault() {} });
  assert.deepEqual(log, []);
  assert.deepEqual(s.calls.panned, [[5, 6]]);
  s.canvas.fire('pointerdown', { button: 0, pointerId: 3, clientX: 0, clientY: 0, shiftKey: true });
  s.canvas.fire('pointermove', { button: 0, pointerId: 3, clientX: 2, clientY: 0, shiftKey: true });
  s.canvas.fire('pointerup', { button: 0, pointerId: 3, clientX: 2, clientY: 0, shiftKey: true });
  assert.deepEqual(log, [['down', 0, 0], ['move', 2, 0], ['up', 2, 0]]);
  assert.deepEqual(s.calls.panned, [[5, 6]], 'Shift+drag does not pan while drawing');
  s.restore();
});

test('draw mode off: a left press is not a pan and the adapter hears nothing', () => {
  const { adapter, log } = drawAdapter(false);
  const s = setup({ draw: adapter });
  s.follows.length = 0;
  s.canvas.fire('pointerdown', { button: 0, pointerId: 4, clientX: 1, clientY: 1, shiftKey: false });
  s.canvas.fire('pointermove', { button: 0, pointerId: 4, clientX: 9, clientY: 9 });
  s.canvas.fire('pointerup', { button: 0, pointerId: 4, clientX: 9, clientY: 9 });
  assert.deepEqual(log, []);
  assert.equal(s.calls.panned.length, 0);
  assert.equal(s.follows.length, 0, 'a left press releases nothing');
  s.restore();
});

test('a plain left-button drag does not pan and does not release follow', () => {
  const s = setup();
  s.follows.length = 0;
  s.canvas.fire('pointerdown', { button: 0, pointerId: 6, clientX: 10, clientY: 10, shiftKey: false });
  s.canvas.fire('pointermove', { button: 0, pointerId: 6, clientX: 40, clientY: 40 });
  s.canvas.fire('pointerup', { button: 0, pointerId: 6, clientX: 40, clientY: 40 });
  assert.equal(s.calls.panned.length, 0);
  assert.equal(s.follows.length, 0);
  s.restore();
});

test('a middle-button press pans, releases follow and suppresses the browser autoscroll', () => {
  const s = setup();
  s.engine.state.followSlot = 3;
  s.follows.length = 0;
  let prevented = false;
  s.canvas.fire('pointerdown', { button: 1, pointerId: 7, clientX: 0, clientY: 0, preventDefault: () => (prevented = true) });
  s.canvas.fire('pointermove', { button: 1, pointerId: 7, clientX: 4, clientY: -3, preventDefault() {} });
  s.canvas.fire('pointerup', { button: 1, pointerId: 7, clientX: 4, clientY: -3, preventDefault() {} });
  assert.equal(prevented, true, 'the middle press prevents autoscroll');
  assert.deepEqual(s.calls.panned, [[4, -3]]);
  assert.deepEqual(s.follows, [null], 'the pan releases follow');
  s.restore();
});

test('Shift+left-button and a touch drag pan too (trackpad and touch screens)', () => {
  const s = setup();
  s.canvas.fire('pointerdown', { button: 0, pointerId: 8, clientX: 0, clientY: 0, shiftKey: true });
  s.canvas.fire('pointermove', { button: 0, pointerId: 8, clientX: 3, clientY: 1, shiftKey: true });
  s.canvas.fire('pointerup', { button: 0, pointerId: 8, clientX: 3, clientY: 1, shiftKey: true });
  s.canvas.fire('pointerdown', { button: 0, pointerId: 9, clientX: 0, clientY: 0, shiftKey: false, pointerType: 'touch' });
  s.canvas.fire('pointermove', { button: 0, pointerId: 9, clientX: 6, clientY: 2, shiftKey: false, pointerType: 'touch' });
  s.canvas.fire('pointerup', { button: 0, pointerId: 9, clientX: 6, clientY: 2, shiftKey: false, pointerType: 'touch' });
  assert.deepEqual(s.calls.panned, [[3, 1], [6, 2]]);
  s.restore();
});

test('draw mode: a pointer cancel drops the gesture, it does not commit it', () => {
  const { adapter, log } = drawAdapter(true);
  const s = setup({ draw: adapter });
  s.canvas.fire('pointerdown', { button: 0, pointerId: 5, clientX: 1, clientY: 1, shiftKey: false });
  s.canvas.fire('pointercancel', { button: 0, pointerId: 5, clientX: 1, clientY: 1 });
  assert.deepEqual(log, [['down', 1, 1], ['cancel']]);
  s.restore();
});

test('draw mode: Space, play-speed, loop, follow and round keys are refused; arrows still step', () => {
  const { adapter } = drawAdapter(true);
  const s = setup({ draw: adapter });
  const seen = [];
  for (const key of [' ', ',', '.', 'l', 'f', '[', ']', '3']) {
    const e = { key, preventDefault: () => seen.push(['prevent', key]), target: {} };
    s.keydown(e);
  }
  assert.equal(s.toggles, 0);
  assert.equal(seen.filter(([k]) => k === 'prevent').length, 8);
  s.restore();
});

test('draw mode: Escape, Ctrl+Z and Ctrl+Y / Ctrl+Shift+Z go to the draw mode; outside it they do not', () => {
  const on = drawAdapter(true);
  const s = setup({ draw: on.adapter });
  s.keydown({ key: 'Escape', preventDefault() {}, target: {} });
  s.keydown({ key: 'z', ctrlKey: true, preventDefault() {}, target: {} });
  s.keydown({ key: 'z', ctrlKey: true, shiftKey: true, preventDefault() {}, target: {} });
  s.keydown({ key: 'y', ctrlKey: true, preventDefault() {}, target: {} });
  assert.deepEqual(on.log, [['escape'], ['undo'], ['redo'], ['redo']]);
  s.restore();

  const off = drawAdapter(false);
  const t = setup({ draw: off.adapter });
  t.keydown({ key: 'Escape', preventDefault() {}, target: {} });
  t.keydown({ key: 'z', ctrlKey: true, preventDefault() {}, target: {} });
  assert.deepEqual(off.log, []);
  t.restore();
});
