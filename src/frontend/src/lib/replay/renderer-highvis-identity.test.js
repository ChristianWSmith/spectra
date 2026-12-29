// High vis replay, off: the drawing is pixel-identical to the renderer before the mode existed.
// The check hashes the canvas op stream of a fixed scene (12 frames, two players, a smart camera, a door, a decoy and a blind)
// with the mode off, and compares it with the hash the pre-change renderer produced for the same
// scene (commit d04d57d6). An identical op stream draws identical pixels. The mode on must differ.
// Run: node --test src/lib/replay/renderer-highvis-identity.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';

// sha256 of the 12 frames' op streams from the pre-change renderer (d04d57d6) on this scene (doors, decoy, blind added).
const PRE_CHANGE_SHA256 = '1c04ffd5b1fc19a7007e36875a1fd97fcbef44a934a0714894dcf30822b93454';

// A 2D context that records every call (name + args) and every property write.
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

const PLAYERS = [
  { steamId: '1', name: 'alice', side: 'ct' },
  { steamId: '2', name: 'bob', side: 't' },
];

// addMarks(r): the marks the 12 frames otherwise miss, so the pin covers them too: a door that
// is open at tick 2 and damaged at tick 6 (doors), a decoy that lands at tick 4 and detonates at 10
// (decoy bloom and HE-style ring), and a blind on slot 1 at tick 6 (flash core and pop).
function addMarks(r) {
  r.setDoorGeom([{ c: 'door-1', o: [60, 40, 0], y: 0, p: [[0, -8], [0, 8], [-30, 8], [-30, -8]] }]);
  r.setDoorRuns([{ c: 'door-1', o: [60, 40, 0], runs: [{ s: 0, e: 1000, y: 30 }], gone: [], damaged: [{ s: 6, e: 1000 }] }]);
  r.setDecoyPlan([{ landTick: 4, detTick: 10, x: 90, y: 60, z: 0, side: 't', slot: 1, weapon: 'Decoy Grenade', shots: [{ tick: 5 }] }]);
  r.setBlinds([{ tick: 6, slot: 1, ms: 1500 }]);
}

// runScene(highVis): the op streams of 12 frames. highVis sets data-highvis="on" on <html>.
function runScene(highVis) {
  const saved = {
    raf: globalThis.requestAnimationFrame,
    caf: globalThis.cancelAnimationFrame,
    win: globalThis.window,
    doc: globalThis.document,
  };
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    createElement: () => ({ width: 0, height: 0, getContext: () => recordingCanvas(0, 0).getContext() }),
    documentElement: { getAttribute: (k) => (k === 'data-highvis' && highVis ? 'on' : null) },
  };
  try {
    const data = synthStore(1300, 2);
    const engine = createEngine(data, 64);
    const canvas = recordingCanvas(800, 600);
    let fi = 0;
    const r = createRenderer(canvas, { engine, data, players: PLAYERS, clock: () => (fi * 1000) / 30 });
    r.resize();
    r.setCameraMode('smart');
    addMarks(r);
    const frames = [];
    for (let f = 0; f < 12; f++) {
      const mark = canvas.log.length;
      r.renderFrame(f * 2);
      frames.push(JSON.stringify(canvas.log.slice(mark)));
      fi += 1;
    }
    r.destroy();
    return frames;
  } finally {
    globalThis.requestAnimationFrame = saved.raf;
    globalThis.cancelAnimationFrame = saved.caf;
    globalThis.window = saved.win;
    globalThis.document = saved.doc;
    frameProbe.enabled = probeWas;
  }
}

const sha = (frames) => createHash('sha256').update(frames.join('\n')).digest('hex');

test('high vis off: the op stream is the pre-change renderer\'s, byte for byte', () => {
  assert.equal(sha(runScene(false)), PRE_CHANGE_SHA256);
});

test('high vis on: the op stream differs (the outlines are drawn)', () => {
  const on = runScene(true);
  assert.notEqual(sha(on), PRE_CHANGE_SHA256);
  assert.ok(on.some((f) => f.includes('"#000000"')), 'a black outline stroke is in the stream');
});
