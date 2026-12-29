// The pointer pan and wheel paint at most once per display frame: input.js moves the camera at
// once (panBy, zoomAt) and asks for the shared rAF paint (requestDraw), so a burst of pointer
// moves in one frame costs one paint of the latest camera, with the whole drag's movement in it.
// Drives the real renderer headlessly, like renderer-hud-coalesce.test.js.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';

// A 2D context that records every call (name + args) and every property write. Methods it does
// not model return a chainable no-op, so gradients and paths never throw.
function recordingCanvas(w, h) {
  const log = [];
  const chain = new Proxy(() => {}, { get: () => chain, apply: () => chain });
  const target = {
    fillStyle: '', strokeStyle: '', font: '', globalAlpha: 1, lineWidth: 1, lineCap: 'butt',
    lineJoin: 'miter', textAlign: 'start', textBaseline: 'alphabetic', lineDashOffset: 0,
    globalCompositeOperation: 'source-over', shadowColor: '', shadowBlur: 0,
    imageSmoothingEnabled: true, imageSmoothingQuality: 'low',
  };
  const ctx = new Proxy(target, {
    get(t, prop) {
      if (typeof prop !== 'string') return undefined;
      if (prop in t) return t[prop];
      if (prop === 'measureText') return (s) => ({ width: 40 * String(s).length });
      return (...args) => {
        log.push([prop, ...args.map((a) => (a !== null && typeof a === 'object' ? 'obj' : a))]);
        return chain;
      };
    },
    set(t, prop, v) {
      t[prop] = v;
      if (typeof prop === 'string') log.push(['set', prop, String(v)]);
      return true;
    },
  });
  return { log, width: w, height: h, clientWidth: w, clientHeight: h, getContext: () => ctx };
}

function synthStore(frames, slotCount) {
  const ticks = new Int32Array(frames);
  for (let i = 0; i < frames; i++) ticks[i] = i;
  const masks = new Uint8Array(frames).fill((1 << slotCount) - 1);
  const slots = [];
  for (let s = 0; s < slotCount; s++) {
    const pos = new Float32Array(frames * 4);
    const flags = new Uint8Array(frames);
    for (let f = 0; f < frames; f++) {
      pos[f * 4] = 10 + s * 40 + f * 0.05;
      pos[f * 4 + 1] = 10 + s * 40;
      flags[f] = s === 0 ? 8 : 4;
    }
    slots.push({ pos, flags });
  }
  return { frames, ticks, masks, slots, bounds: { minX: 0, maxX: 200, minY: 0, maxY: 100 } };
}

const FPS = 30;
const FRAMES = 8;
const PLAYERS = [
  { steamId: '1', name: 'alice', side: 'ct' },
  { steamId: '2', name: 'bob', side: 't' },
];
const HUD = {
  score: { ct: 1, t: 0 },
  teamNames: { ct: 'alice', t: 'bob' },
  round: null,
  tickRate: 64,
};

// Runs fn with a stubbed rAF queue and the globals the renderer reads; restores them after.
// The rAF stub queues callbacks instead of running them, so a test decides when a frame lands.
function withStubs(fn) {
  const realRaf = globalThis.requestAnimationFrame;
  const realCancel = globalThis.cancelAnimationFrame;
  const realWindow = globalThis.window;
  const realDocument = globalThis.document;
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  const queue = [];
  globalThis.requestAnimationFrame = (cb) => {
    queue.push(cb);
    return queue.length;
  };
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    createElement: () => ({ width: 0, height: 0, getContext: () => recordingCanvas(0, 0).getContext() }),
  };
  try {
    return fn(queue);
  } finally {
    globalThis.requestAnimationFrame = realRaf;
    globalThis.cancelAnimationFrame = realCancel;
    globalThis.window = realWindow;
    globalThis.document = realDocument;
    frameProbe.enabled = probeWas;
  }
}

// A fresh renderer over a synthetic store, sized and in free camera mode.
function makeRenderer(clock) {
  const data = synthStore(1300, 2);
  const engine = createEngine(data, 64);
  const canvas = recordingCanvas(800, 600);
  const r = createRenderer(canvas, { engine, data, players: PLAYERS, clock });
  r.resize();
  r.setCameraMode('free');
  return { r, canvas };
}

// Every draw starts by clearing the canvas, so clearRect calls count paints.
const clears = (canvas) => canvas.log.filter((e) => e[0] === 'clearRect').length;

test('a burst of pointer pans in one frame schedules one rAF and paints nothing synchronously', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    queue.length = 0;
    const before = clears(canvas);
    for (let k = 0; k < 40; k++) {
      r.panBy(2, -1);
      r.requestDraw();
    }
    assert.equal(queue.length, 1, 'one rAF for the whole burst');
    assert.equal(clears(canvas), before, 'no synchronous paint per pointer move');
  });
});

test('a burst of pointer pans paints exactly one frame, of the latest camera', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    const b0 = clears(canvas);
    r.draw();
    const perPaint = clears(canvas) - b0;
    assert.ok(perPaint > 0);

    queue.length = 0;
    const b1 = clears(canvas);
    for (let k = 0; k < 40; k++) {
      r.panBy(2, -1);
      r.requestDraw();
    }
    queue.splice(0).forEach((cb) => cb());
    assert.equal(clears(canvas) - b1, perPaint, 'the frame paints once, not once per move');
  });
});

test('a wheel zoom in one frame paints nothing synchronously and one frame later', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    queue.length = 0;
    const before = clears(canvas);
    r.zoomAt(1.15, 300, 200);
    r.requestDraw();
    assert.equal(clears(canvas), before, 'no synchronous paint from the wheel');
    assert.equal(queue.length, 1);
  });
});
