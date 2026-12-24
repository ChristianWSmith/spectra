// The smart camera's minimum-movement threshold (the deadband, renderer.js SMART_MOVE_* /
// SMART_STOP_*). The error is always taken against the CURRENT target; the thresholds only decide
// when the displayed camera eases toward it (release 1 device px / stop 0.5 device px for
// position, 0.5 / 0.25 device px at the canvas edge for zoom). Drives the real renderer headlessly
// through renderFrame with an injected clock, the same way renderer-export-camera.test.js does.
//
// Position lag is read from the projection: with two players the framed box's centre is their
// midpoint, so that point's screen offset from the canvas centre IS the position error in px.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';

const CSS_W = 800;
const CSS_H = 600;
const HALF_DIAG = Math.hypot(CSS_W, CSS_H) / 2;
const RELEASE_POS = 1;
const STOP_POS = 0.5;
const RELEASE_ZOOM = 0.5;
const STOP_ZOOM = 0.25;
const FRAME_MS = 1000 / 60;

// A 2D context that records calls; only the log length is read, and each frame clears it.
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
      return true;
    },
  });
  return { log, width: w, height: h, clientWidth: w, clientHeight: h, getContext: () => ctx };
}

// Two alive players at (80, 40) and (120, 60) world units, in the middle of the 0…200 × 0…100
// bounds: far enough from the map edge that smartCamTarget's extent clamp never engages (a clamped
// centre would be stationary while the box moves, and the camera rightly holds). Both shift along
// x by shift(tick), so the framed box translates without changing size (a pure position change).
// spread(tick) moves alice left and bob right by the same amount, which widens the box about its
// centre (a pure zoom change, since the fit is width-limited here).
function store({ shift = () => 0, spread = () => 0, frames = 1300 } = {}) {
  const ticks = new Int32Array(frames);
  const masks = new Uint8Array(frames).fill(3);
  const slots = [];
  for (let s = 0; s < 2; s++) {
    const pos = new Float32Array(frames * 4);
    const flags = new Uint8Array(frames);
    for (let f = 0; f < frames; f++) {
      ticks[f] = f;
      pos[f * 4] = (s === 0 ? 80 - spread(f) : 120 + spread(f)) + shift(f);
      pos[f * 4 + 1] = s === 0 ? 40 : 60;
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

// Canvas px per world unit at the settled camera of the static fixture. A shift leaves the box
// size, and so the camera scale, unchanged, so a creep rig can use this same number.
function settledPxPerWorld() {
  return withGlobals(() => {
    const probe = rig();
    probe.settle(100);
    return probe.pxPerWorld();
  });
}

// Runs fn with the DOM and rAF globals the renderer touches stubbed out, restored afterwards.
function withGlobals(fn) {
  const realRaf = globalThis.requestAnimationFrame;
  const realCancel = globalThis.cancelAnimationFrame;
  const realWindow = globalThis.window;
  const realDocument = globalThis.document;
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    createElement: () => ({ width: 0, height: 0, getContext: () => recordingCanvas(0, 0).getContext() }),
  };
  try {
    return fn();
  } finally {
    globalThis.requestAnimationFrame = realRaf;
    globalThis.cancelAnimationFrame = realCancel;
    globalThis.window = realWindow;
    globalThis.document = realDocument;
    frameProbe.enabled = probeWas;
  }
}

// A smart-mode renderer on a store, with an injected clock. frame(tick) paints one export-style
// frame at that tick and advances the clock by one display frame.
function rig(opts = {}) {
  const data = store(opts);
  const engine = createEngine(data, 64);
  const canvas = recordingCanvas(CSS_W, CSS_H);
  let now = 0;
  const r = createRenderer(canvas, { engine, data, players: PLAYERS, clock: () => now });
  r.resize();
  r.setCameraMode('smart');
  let lastTick = 0;
  const shift = opts.shift || (() => 0);
  const frame = (tick) => {
    canvas.log.length = 0;
    now += FRAME_MS;
    lastTick = tick;
    r.renderFrame(tick);
  };
  const settle = (tick, n = 400) => {
    for (let i = 0; i < n; i++) frame(tick);
  };
  const cam = () => {
    const c = r.getCam();
    return { cx: c.cx, cy: c.cy, zoom: c.zoom, s: c.fit * c.zoom };
  };
  // Canvas px per world unit along x at the current camera: the target's own screen scale.
  const pxPerWorld = () => Math.abs(r.worldToScreen(101, 50).x - r.worldToScreen(100, 50).x);
  // Position lag in device px (dpr 1): the framed box's midpoint against the canvas centre.
  const lagPx = () => {
    const p = r.worldToScreen(100 + shift(lastTick), 50);
    return Math.max(Math.abs(p.x - CSS_W / 2), Math.abs(p.y - CSS_H / 2));
  };
  return { r, frame, settle, cam, pxPerWorld, lagPx };
}

test('a target moving less than the release threshold does not move the camera', () => {
  withGlobals(() => {
    // Creep the whole box by 0.2 device px per frame from tick 100 (the rate is set after the
    // settle, from the settled camera's scale). Four frames give 0.8 px of error, still under the
    // 1 px release, so the camera must not move at all.
    const rate = 0.2 / settledPxPerWorld();
    const rg = rig({ shift: (f) => (f >= 100 ? rate * (f - 100) : 0) });
    rg.settle(100);
    const before = rg.cam();
    for (let k = 1; k <= 4; k++) rg.frame(100 + k);
    assert.deepEqual(rg.cam(), before, 'sub-release creep: the camera holds');
  });
});

test('once the error exceeds release the camera moves toward the CURRENT target and stops within the stop band', () => {
  withGlobals(() => {
    const rg = rig({ shift: (f) => (f >= 200 ? 20 : 0) });
    rg.settle(100);
    const start = rg.cam();
    rg.frame(200); // a 20-unit jump, far beyond release
    assert.notDeepEqual(rg.cam(), start, 'a jump beyond release starts the ease on the first frame');
    rg.settle(200, 300);
    assert.ok(rg.cam().cx > start.cx, 'the camera moved toward the new (right-hand) target');
    assert.ok(rg.lagPx() <= STOP_POS + 1e-6, `settled within the stop band (lag ${rg.lagPx()} px)`);
  });
});

test('a target that changes direction mid-ease is followed to its CURRENT position', () => {
  withGlobals(() => {
    const shift = (f) => (f >= 400 ? -20 : f >= 200 ? 20 : 0);
    const rg = rig({ shift });
    rg.settle(100);
    rg.frame(200); // the target jumps right
    rg.settle(200, 10); // partway into the ease
    const mid = rg.cam();
    rg.settle(400, 400); // the target jumps left before the first ease could finish
    const after = rg.cam();
    // A fresh renderer at the same final target, settled from the fit view, is the reference.
    const ref = rig({ shift });
    ref.settle(400, 400);
    const want = ref.cam();
    assert.ok(after.cx < mid.cx, 'the camera left the old target and went left');
    assert.ok(
      Math.abs(after.cx - want.cx) * after.s <= RELEASE_POS + STOP_POS,
      `after the redirect the camera sits on the new target (${Math.abs(after.cx - want.cx) * after.s} px)`,
    );
  });
});

test('over a long sub-threshold creep the camera never lags the target by more than the release threshold', () => {
  withGlobals(() => {
    // 0.05 device px per frame: every single step is far under release, but the total over 400
    // frames is 20 px, so the camera has to keep catching up in ease bursts.
    const rate = 0.05 / settledPxPerWorld();
    const rg = rig({ shift: (f) => (f >= 100 ? rate * (f - 100) : 0) });
    rg.settle(100);
    let worst = 0;
    for (let f = 101; f <= 500; f++) {
      rg.frame(f);
      worst = Math.max(worst, rg.lagPx());
      assert.ok(rg.lagPx() <= RELEASE_POS + 1e-6, `frame ${f}: lag ${rg.lagPx()} px exceeds release`);
    }
    assert.ok(worst > STOP_POS, 'the creep did drive the camera (the threshold was exercised)');
  });
});

test('zoom: a small framed-size change holds; a larger one is followed to within the zoom band', () => {
  withGlobals(() => {
    // Bob drifts along y: the box grows, which changes the zoom target, and nothing else.
    const grow = (f) => (f >= 300 ? 4 : 0);
    const rg = rig({ spread: grow });
    rg.settle(100);
    const steady = rg.cam();
    rg.frame(300); // a 4-unit spread: far beyond the zoom release
    assert.notEqual(rg.cam().zoom, steady.zoom, 'a zoom change beyond release starts the ease');
    rg.settle(300, 400);
    const eased = rg.cam();
    const ref = rig({ spread: grow });
    ref.settle(300, 400);
    const want = ref.cam();
    const edgeErr = Math.abs(Math.log(eased.s) - Math.log(want.s)) * HALF_DIAG;
    assert.ok(edgeErr <= STOP_ZOOM + RELEASE_ZOOM, `zoom settled near the reference target (${edgeErr} edge px)`);
  });
});

test('zoom: a sub-release creep of the framed size leaves the zoom exactly where it was', () => {
  withGlobals(() => {
    // A spread of 0.0005 world units per frame: far less than the zoom release in total.
    const rg = rig({ spread: (f) => (f >= 100 ? 0.0005 * (f - 100) : 0) });
    rg.settle(100);
    const before = rg.cam();
    for (let f = 101; f <= 110; f++) rg.frame(f);
    assert.equal(rg.cam().zoom, before.zoom, 'sub-release zoom creep: the zoom holds bitwise');
  });
});
