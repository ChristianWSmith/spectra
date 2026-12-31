// Work done by renderer.resize() across the replay's layout transitions: the keep-alive dock
// hiding the replay (the wrapper goes display:none, so the viewport reads 0x0), restoring it at the
// same size, minimizing to the mini player, and maximizing again. Replay.svelte calls resize() on
// every active flip and resizeIfChanged() from its ResizeObserver; the counts below are what a
// transition costs in canvas reallocations and camera resets. The radar cache lives on a map pack,
// which this rig does not load, so its offscreen counts read 0 here.
//
// Counted from outside the renderer: backing-store assignments on the on-screen canvas, offscreen
// canvases created for the radar cache (document.createElement), the camera reset that fit() makes
// (zoom back to 1 and centre back to the extent middle, after a pan), and draw operations on the
// context. The panel rebuild (reproject) is not exported and this rig has no map pack, so it is not
// counted here; resize() reaches it only through fit(), and a size-only change must take fitCamera().

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';

const FULL = { width: 1200, height: 800, dpr: 1 };
const MINI = { width: 320, height: 180, dpr: 1 };
const HIDDEN = { width: 0, height: 0, dpr: 1 };

const FRAMES = 300;

function store() {
  const ticks = new Int32Array(FRAMES);
  const masks = new Uint8Array(FRAMES).fill(3);
  const slots = [];
  for (let s = 0; s < 2; s++) {
    const pos = new Float32Array(FRAMES * 4);
    const flags = new Uint8Array(FRAMES);
    for (let f = 0; f < FRAMES; f++) {
      ticks[f] = f;
      pos[f * 4] = s === 0 ? 80 : 120;
      pos[f * 4 + 1] = s === 0 ? 40 : 60;
      flags[f] = s === 0 ? 8 : 4;
    }
    slots.push({ pos, flags });
  }
  return { frames: FRAMES, ticks, masks, slots, bounds: { minX: 0, maxX: 200, minY: 0, maxY: 100 } };
}

const PLAYERS = [
  { steamId: '1', name: 'alice', side: 'ct' },
  { steamId: '2', name: 'bob', side: 't' },
];

// A 2D context that counts operations (the draw work) and ignores their arguments.
function countingContext(counts) {
  const chain = new Proxy(() => {}, { get: () => chain, apply: () => chain });
  const target = {
    fillStyle: '', strokeStyle: '', font: '', globalAlpha: 1, lineWidth: 1, lineCap: 'butt',
    lineJoin: 'miter', textAlign: 'start', textBaseline: 'alphabetic', lineDashOffset: 0,
    globalCompositeOperation: 'source-over', shadowColor: '', shadowBlur: 0,
    imageSmoothingEnabled: true, imageSmoothingQuality: 'low',
  };
  return new Proxy(target, {
    get(t, prop) {
      if (typeof prop !== 'string') return undefined;
      if (prop in t) return t[prop];
      if (prop === 'measureText') return (s) => ({ width: 40 * String(s).length });
      return () => {
        counts.ops++;
        return chain;
      };
    },
    set(t, prop, v) {
      t[prop] = v;
      return true;
    },
  });
}

// A canvas whose backing-store assignments are counted (assigning width or height clears and
// reallocates the store, even at the same value, so every assignment is a reallocation).
function countingCanvas(counts, label) {
  const ctx = countingContext(counts);
  const canvas = {
    _w: 0,
    _h: 0,
    clientWidth: 0,
    clientHeight: 0,
    getContext: () => ctx,
  };
  Object.defineProperty(canvas, 'width', {
    get: () => canvas._w,
    set: (v) => {
      canvas._w = v;
      counts.allocs[label]++;
    },
  });
  Object.defineProperty(canvas, 'height', {
    get: () => canvas._h,
    set: (v) => {
      canvas._h = v;
      counts.allocs[label]++;
    },
  });
  return canvas;
}

// Runs fn with the DOM, rAF and window globals the renderer touches stubbed, restored afterwards.
// Offscreen canvases (the radar cache) are created through document.createElement.
function withGlobals(counts, fn) {
  const saved = {
    raf: globalThis.requestAnimationFrame,
    caf: globalThis.cancelAnimationFrame,
    window: globalThis.window,
    document: globalThis.document,
  };
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    createElement: () => {
      counts.offscreen++;
      return countingCanvas(counts, 'offscreen');
    },
  };
  try {
    return fn();
  } finally {
    globalThis.requestAnimationFrame = saved.raf;
    globalThis.cancelAnimationFrame = saved.caf;
    globalThis.window = saved.window;
    globalThis.document = saved.document;
    frameProbe.enabled = probeWas;
  }
}

function newCounts() {
  return { ops: 0, offscreen: 0, allocs: { screen: 0, offscreen: 0 } };
}

// One renderer on a viewport the test controls, with the same calls Replay makes on a layout
// change: resize() for the active flip, resizeIfChanged() for the ResizeObserver that follows it.
function rig(counts) {
  const data = store();
  const engine = createEngine(data, 64);
  const canvas = countingCanvas(counts, 'screen');
  const vp = { ...FULL };
  const r = createRenderer(canvas, {
    engine,
    data,
    players: PLAYERS,
    viewport: () => ({ width: vp.width, height: vp.height, dpr: vp.dpr }),
    clock: () => 0,
  });
  return { r, canvas, vp, data };
}

// Runs one layout transition: sets the viewport, then the resize() Replay makes on the active
// flip, then the ResizeObserver's resizeIfChanged() that follows it. Returns the work it cost.
function transition(counts, t, size) {
  Object.assign(t.vp, size);
  const before = { ...counts, allocs: { ...counts.allocs } };
  const cam0 = { ...t.r.getCam() };
  t.r.resize();
  t.r.resizeIfChanged();
  const cam1 = t.r.getCam();
  return {
    screenAllocs: counts.allocs.screen - before.allocs.screen,
    offscreenCanvases: counts.offscreen - before.offscreen,
    offscreenAllocs: counts.allocs.offscreen - before.allocs.offscreen,
    ops: counts.ops - before.ops,
    cameraReset: cam1.zoom !== cam0.zoom || cam1.cx !== cam0.cx || cam1.cy !== cam0.cy,
  };
}

// Pans the camera off the extent centre, so a fit() shows as a camera reset.
function pan(t) {
  t.r.panBy(60, 40);
}

test('a dock round trip at the same size costs no backing-store or radar work', () => {
  const counts = newCounts();
  withGlobals(counts, () => {
    const t = rig(counts);
    t.r.resize();
    t.r.resizeIfChanged();
    pan(t);
    // Dock: the wrapper goes display:none, so the viewport reads 0x0.
    const hide = transition(counts, t, HIDDEN);
    // Restore at the full size: nothing about the stage changed since it was last laid out.
    const restore = transition(counts, t, FULL);
    console.log('[resize-counts] hide to 0x0', JSON.stringify(hide));
    console.log('[resize-counts] restore to full', JSON.stringify(restore));
    assert.equal(hide.screenAllocs, 0, 'hiding (a 0x0 box) keeps the backing store');
    assert.equal(hide.ops, 0, 'hiding paints nothing');
    assert.equal(restore.screenAllocs, 0, 'restore at the same size reallocates nothing');
    assert.equal(restore.offscreenCanvases, 0, 'restore at the same size creates no offscreen canvas');
    assert.equal(restore.cameraReset, true, 'the return still refits the camera, as today');
  });
});

test('minimize and maximize report their own cost', () => {
  const counts = newCounts();
  withGlobals(counts, () => {
    const t = rig(counts);
    t.r.resize();
    t.r.resizeIfChanged();
    const minimize = transition(counts, t, MINI);
    const maximize = transition(counts, t, FULL);
    console.log('[resize-counts] minimize to mini', JSON.stringify(minimize));
    console.log('[resize-counts] maximize to full', JSON.stringify(maximize));
    assert.ok(minimize.screenAllocs > 0, 'a real size change reallocates the stage');
  });
});
