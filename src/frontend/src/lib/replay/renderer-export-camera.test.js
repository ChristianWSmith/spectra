// The export's smart camera is driven only by the export's injected clock (createRenderer's
// `clock` seam): no settle rAF is armed, and the ease advances only inside renderFrame. So the
// number of draws that run before frame 0 (a resize, a mode switch, a stray redraw) must not
// change the camera or any exported canvas. Drives the real renderer headlessly (node has no
// canvas): a recording 2D context and a requestAnimationFrame stub that counts its calls.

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

// Ticks of a synthetic 2-slot store: every frame alive, positions on a diagonal so the smart
// target moves between frames (the ease has real work to do).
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
const FRAMES = 12;
const PLAYERS = [
  { steamId: '1', name: 'alice', side: 'ct' },
  { steamId: '2', name: 'bob', side: 't' },
];

// runExport(earlyDraws): one export pass. `earlyDraws` extra draws run before frame 0, the way
// scene.start()'s resize and mode switch do, or a stray redraw would. Returns the canvas
// snapshot of every frame and the number of rAF requests the whole pass made.
function runExport(earlyDraws) {
  const realRaf = globalThis.requestAnimationFrame;
  const realCancel = globalThis.cancelAnimationFrame;
  const realWindow = globalThis.window;
  const realDocument = globalThis.document;
  // The frame probe samples a getImageData readback every Nth draw on a module-global schedule:
  // the readback is a diagnostic (it never changes pixels) but would make the recorded op list
  // depend on earlier passes. Off for the pass, restored after.
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  let rafCalls = 0;
  globalThis.requestAnimationFrame = () => ++rafCalls;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    createElement: () => ({ width: 0, height: 0, getContext: () => recordingCanvas(0, 0).getContext() }),
  };
  try {
    const data = synthStore(1300, 2);
    const engine = createEngine(data, 64);
    const canvas = recordingCanvas(800, 600);
    let frameIndex = 0;
    const clock = () => (frameIndex * 1000) / FPS;
    const r = createRenderer(canvas, { engine, data, players: PLAYERS, clock });
    r.resize();
    r.setCameraMode('smart');
    for (let k = 0; k < earlyDraws; k++) r.draw();
    const frames = [];
    for (let f = 0; f < FRAMES; f++) {
      const mark = canvas.log.length;
      r.renderFrame(f * 2);
      frames.push(JSON.stringify(canvas.log.slice(mark)));
      frameIndex += 1;
    }
    return { frames, rafCalls };
  } finally {
    globalThis.requestAnimationFrame = realRaf;
    globalThis.cancelAnimationFrame = realCancel;
    globalThis.window = realWindow;
    globalThis.document = realDocument;
    frameProbe.enabled = probeWas;
  }
}

test('export clock: no settle rAF is armed across an export pass', () => {
  assert.equal(runExport(0).rafCalls, 0);
  assert.equal(runExport(5).rafCalls, 0);
});

test('export clock: repeated passes give identical frames, frame 0 and later', () => {
  const a = runExport(0);
  const b = runExport(0);
  assert.deepEqual(b.frames, a.frames);
  assert.equal(b.frames[0], a.frames[0]);
  assert.equal(b.frames[FRAMES - 1], a.frames[FRAMES - 1]);
});

test('export clock: stray draws before frame 0 do not change the exported frames', () => {
  const base = runExport(0);
  const stray = runExport(5);
  assert.deepEqual(stray.frames, base.frames);
  // the camera did move during the export: later frames differ from frame 0
  assert.notEqual(base.frames[FRAMES - 1], base.frames[0]);
});
