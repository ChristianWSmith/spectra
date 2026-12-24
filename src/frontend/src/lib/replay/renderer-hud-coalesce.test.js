// The visible HUD paints at most once per display frame: setHud stores its payload and
// schedules the shared rAF draw (requestDraw), so a burst of engine ticks in one frame costs one
// paint. The export never calls setHud (it passes its HUD through renderFrame), so its frames
// must not depend on whether the live setHud path ran. Drives the real renderer headlessly with
// a recording 2D context and a requestAnimationFrame stub that queues its callbacks.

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

// A fresh renderer over a synthetic store, sized and in smart camera mode.
function makeRenderer(clock) {
  const data = synthStore(1300, 2);
  const engine = createEngine(data, 64);
  const canvas = recordingCanvas(800, 600);
  const r = createRenderer(canvas, { engine, data, players: PLAYERS, clock });
  r.resize();
  r.setCameraMode('smart');
  return { r, canvas };
}

// Every draw starts by clearing the canvas, so clearRect calls count paints.
const clears = (canvas) => canvas.log.filter((e) => e[0] === 'clearRect').length;

test('setHud: a burst of ticks in one frame schedules one rAF and paints nothing synchronously', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    const before = clears(canvas);
    queue.length = 0;
    for (let k = 0; k < 6; k++) r.setHud({ ...HUD, score: { ct: k, t: 0 } });
    assert.equal(queue.length, 1, 'one rAF for the whole burst');
    assert.equal(clears(canvas), before, 'no synchronous paint from setHud');
  });
});

test('setHud: the one frame paints exactly one HUD draw with the latest payload', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    // Cost of one standalone paint, measured on the same renderer.
    const b0 = clears(canvas);
    r.draw();
    const perPaint = clears(canvas) - b0;
    assert.ok(perPaint > 0);

    queue.length = 0;
    const b1 = clears(canvas);
    for (let k = 0; k < 6; k++) r.setHud({ ...HUD, score: { ct: k, t: 0 } });
    assert.equal(queue.length, 1);
    queue.shift()();
    assert.equal(clears(canvas) - b1, perPaint, 'one paint for the burst');
    assert.equal(queue.length, 0, 'the flush schedules nothing more');
  });
});

test('setHud: a setHud in the next frame schedules a fresh paint', () => {
  withStubs((queue) => {
    const { r } = makeRenderer(() => 0);
    queue.length = 0;
    r.setHud(HUD);
    queue.shift()();
    r.setHud(HUD);
    assert.equal(queue.length, 1, 'a new frame gets its own rAF');
  });
});

test('export path: renderFrame with a HUD payload paints synchronously and requests no rAF', () => {
  withStubs((queue) => {
    const { r, canvas } = makeRenderer(() => 0);
    queue.length = 0;
    const mark = canvas.log.length;
    r.renderFrame(4, HUD);
    assert.equal(queue.length, 0, 'renderFrame schedules no rAF');
    assert.ok(canvas.log.length > mark, 'renderFrame paints synchronously');
  });
});

test('export path: frames are identical whether or not the live setHud path ran first', () => {
  const exportPass = (liveSetHudBurst) =>
    withStubs((queue) => {
      let frameIndex = 0;
      const { r, canvas } = makeRenderer(() => (frameIndex * 1000) / FPS);
      r.resize();
      // The live path, if present: setHud bursts whose rAF is never run (a pending HUD paint).
      for (let k = 0; k < liveSetHudBurst; k++) r.setHud({ ...HUD, score: { ct: k, t: 0 } });
      const frames = [];
      for (let f = 0; f < FRAMES; f++) {
        const mark = canvas.log.length;
        r.renderFrame(f * 2, HUD);
        frames.push(JSON.stringify(canvas.log.slice(mark)));
        frameIndex += 1;
      }
      return { frames, rafCalls: queue.length };
    });

  const base = exportPass(0);
  const live = exportPass(5);
  assert.equal(base.rafCalls, 0);
  assert.deepEqual(live.frames, base.frames);
  assert.notEqual(base.frames[FRAMES - 1], base.frames[0], 'the frames really differ across the export');
});
