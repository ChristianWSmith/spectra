// The replay's free camera stays inside its pan bound: a drag far in any direction stops at the
// edge (radarview.js camPanBounds, the clampPan rule on the centre), a wheel zoom-out at an edge
// pulls the centre back inside, and a view framed outside the bound is only pulled nearer. Drives
// the real renderer headlessly, like renderer-export-camera.test.js (node has no canvas).

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { camPanBounds } from '../radarview.js';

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

const W = 800;
const H = 600;

function withRenderer(fn) {
  const realWindow = globalThis.window;
  const realDocument = globalThis.document;
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = { createElement: () => ({ width: 0, height: 0, getContext: () => recordingCanvas(0, 0).getContext() }) };
  try {
    const data = synthStore(10, 1);
    const engine = createEngine(data, 64);
    const r = createRenderer(recordingCanvas(W, H), { engine, data, players: [{ steamId: '1', name: 'a', side: 'ct' }], clock: () => 0 });
    r.resize();
    r.setCameraMode('free');
    const ext = extentOf(r.getCam());
    return fn(r, ext);
  } finally {
    globalThis.window = realWindow;
    globalThis.document = realDocument;
  }
}

// The camera's extent is the laid-out picture: fit() centres the camera on it (cam.cx = extW / 2).
const extentOf = (cam) => ({ w: 2 * cam.cx, h: 2 * cam.cy });
const boundsOf = (cam, ext) => {
  const s = cam.fit * cam.zoom;
  return {
    x: camPanBounds({ ext: ext.w, s, stage: W }),
    y: camPanBounds({ ext: ext.h, s, stage: H }),
  };
};

test('a drag far in every direction stops at the pan bound', () => {
  withRenderer((r, ext) => {
    for (const [dx, dy] of [[1e6, 0], [-1e6, 0], [0, 1e6], [0, -1e6]]) {
      r.panBy(dx, dy);
      const cam = r.getCam();
      const b = boundsOf(cam, ext);
      const onEdge = dx
        ? Math.min(Math.abs(cam.cx - b.x.lo), Math.abs(cam.cx - b.x.hi)) < 1e-6
        : Math.min(Math.abs(cam.cy - b.y.lo), Math.abs(cam.cy - b.y.hi)) < 1e-6;
      assert.ok(onEdge, `drag ${dx},${dy} ends on a bound`);
      assert.ok(cam.cx >= b.x.lo - 1e-6 && cam.cx <= b.x.hi + 1e-6, 'x inside');
      assert.ok(cam.cy >= b.y.lo - 1e-6 && cam.cy <= b.y.hi + 1e-6, 'y inside');
    }
    // the far drag to the right stops at hi, not beyond it
    r.panBy(-1e6, 0);
    assert.ok(Math.abs(r.getCam().cx - boundsOf(r.getCam(), ext).x.hi) < 1e-6);
    r.panBy(1e6, 0);
    assert.ok(Math.abs(r.getCam().cx - boundsOf(r.getCam(), ext).x.lo) < 1e-6);
  });
});

test('a wheel zoom-out with the cursor at an edge leaves the centre inside the new bound', () => {
  withRenderer((r, ext) => {
    r.panBy(-1e6, -1e6); // dragged to the bottom-right limit
    r.zoomAt(0.5, W, H); // zoom out with the cursor on the same corner
    const cam = r.getCam();
    const b = boundsOf(cam, ext);
    assert.ok(cam.cx <= b.x.hi + 1e-6 && cam.cx >= b.x.lo - 1e-6, 'x inside the bound after the zoom');
    assert.ok(cam.cy <= b.y.hi + 1e-6 && cam.cy >= b.y.lo - 1e-6, 'y inside the bound after the zoom');
  });
});

test('a view framed outside the bound is not snapped by a small drag toward it', () => {
  withRenderer((r) => {
    r.zoomAt(4, W / 2, H / 2); // zoom in: the bound is tight
    r.panBy(1e6, 0); // to the left bound
    const cam0 = r.getCam();
    const before = cam0.cx;
    r.panBy(-5, 0); // a small drag to the right: moves it nearer the inside, never back out
    assert.ok(r.getCam().cx >= before, 'the drag moved toward the inside');
  });
});
