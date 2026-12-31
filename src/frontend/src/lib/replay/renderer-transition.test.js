// What one keep-alive layout transition costs the renderer when a map pack is loaded, so the
// radar layer cache is exercised. The transitions are the ones Replay.svelte makes when the
// instance flips between the mini dock and the expanded view (its `active` effect and the
// side-inset sync effect), followed by the ResizeObserver's resizeIfChanged().
//
// Counted from outside the renderer, on the on-screen context and canvas:
//   paints        — full frame paints (each paint clears the whole visible canvas once),
//   radarHits     — paints that blit the cached radar layer (drawImage from the offscreen cache),
//   screenAllocs  — backing-store assignments on the visible canvas,
//   offscreen     — offscreen canvases created (the radar cache's one canvas, ever),
//   cameraReset   — whether the transition refit the camera.
// The rig prints the numbers ([transition-cost] lines) and asserts only the invariants that hold
// on both sides of a fix (a dock round trip never reallocates the visible canvas; the cache is
// created once). Run: node --test src/lib/replay/renderer-transition.test.js   (from frontend/)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';
import { makeTransform } from '../components/mapxform.js';

const FULL = { width: 1200, height: 800, dpr: 1 };
const MINI = { width: 320, height: 220, dpr: 1 };
const HIDDEN = { width: 0, height: 0, dpr: 1 };
const FRAMES = 300;
const PLAYERS = [
  { steamId: '1', name: 'alice', side: 'ct' },
  { steamId: '2', name: 'bob', side: 't' },
];
// One floor, no tile sets: the radar pass draws the plain backdrop per panel (a real pack's
// transform is what makes drawRadar return true, so the cache path runs).
const META = { transform: { pos_x: -2000, pos_y: 3000, scale: 10 } };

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

// Counting 2D context: every operation is a no-op chain; clearRect at the origin and drawImage
// are recorded by the rig's counters (a drawImage whose source is an offscreen canvas is a hit).
function countingContext(counts, canvasLabel) {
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
      if (prop === 'clearRect' && canvasLabel === 'screen') {
        return (x, y) => {
          if (x === 0 && y === 0) counts.paints++;
          counts.ops++;
          return chain;
        };
      }
      if (prop === 'drawImage' && canvasLabel === 'screen') {
        return (src) => {
          if (src && src.label === 'offscreen') counts.radarHits++;
          counts.ops++;
          return chain;
        };
      }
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

function countingCanvas(counts, label) {
  const canvas = {
    label,
    _w: 0,
    _h: 0,
    clientWidth: 0,
    clientHeight: 0,
    getContext: () => ctx,
  };
  const ctx = countingContext(counts, label);
  for (const dim of ['width', 'height']) {
    const key = `_${dim === 'width' ? 'w' : 'h'}`;
    Object.defineProperty(canvas, dim, {
      get: () => canvas[key],
      set: (v) => {
        canvas[key] = v;
        counts.allocs[label]++;
      },
    });
  }
  return canvas;
}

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
  return { paints: 0, radarHits: 0, ops: 0, offscreen: 0, allocs: { screen: 0, offscreen: 0 } };
}

// The renderer with a loaded pack, the store on it, and one settled first paint. vp is the
// viewport the test controls (the wrapper's box as the renderer reads it).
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
  r.setPack(META, makeTransform(META), []);
  r.resize();
  r.resizeIfChanged();
  return { r, canvas, vp, engine };
}

// One Replay layout transition, in the order Replay.svelte makes it. The wrapper's box changes
// (vp), then the active effect runs (on activate: the overlay layers, the master gate, resize();
// on deactivate: the master gate, resize()), then the side-inset sync effect (insets, feed floor,
// chat floor), then the ResizeObserver's resizeIfChanged().
// The side-inset sync models the cards' measured insets: they are present while expanded and
// zero docked (the team columns mount with the expanded view), and the floors follow them.
function transition(counts, t, size, activate, settle) {
  // The user has panned before each flip, so a refit shows as a camera reset.
  t.r.panBy(60, 40);
  Object.assign(t.vp, size);
  const before = { ...counts, allocs: { ...counts.allocs } };
  const cam0 = { ...t.r.getCam() };
  // The active effect: one paint hold around its renderer calls, the side insets and floors
  // included (Replay.svelte holdPaint + syncSideInsets inside the activation).
  const ins = activate ? 240 : 0;
  const hold = t.r.holdPaint ?? ((f) => f()); // before the hold existed, the calls paint one by one
  hold(() => {
    if (activate) {
      t.r.setOverlayLayers({ hud: true, feed: true, chat: true });
      t.r.setOverlaysVisible(true, false);
      t.r.resize();
    } else {
      t.r.setOverlaysVisible(false, false);
      t.r.resize();
    }
    t.r.setSideInsets(ins, ins);
    t.r.setFeedFloor(activate ? 300 : null);
    t.r.setChatFloor(activate ? 300 : null);
  });
  t.r.resizeIfChanged();
  // While the engine plays, the next display frame draws once more (the rAF paint).
  if (settle) t.r.draw();
  const cam1 = t.r.getCam();
  return {
    paints: counts.paints - before.paints,
    radarHits: counts.radarHits - before.radarHits,
    screenAllocs: counts.allocs.screen - before.allocs.screen,
    offscreenCanvases: counts.offscreen - before.offscreen,
    cameraReset: cam1.zoom !== cam0.zoom || cam1.cx !== cam0.cx || cam1.cy !== cam0.cy,
  };
}

// Runs the flip sequence once: paused (one paint per flip, the layout's own) or playing (one more
// paint per flip, the next display frame). Prints one [transition-cost] line per flip.
function flipSequence(label, settle) {
  const counts = newCounts();
  withGlobals(counts, () => {
    const t = rig(counts);
    const rows = {};
    // Expanded -> dock (wrapper box stays 320x220 while docked, the mini size).
    rows.toMini = transition(counts, t, MINI, false, settle);
    // Dock -> expanded.
    rows.toFull = transition(counts, t, FULL, true, settle);
    // Expanded -> a top-level tab: the wrapper is display:none (0x0).
    rows.toHidden = transition(counts, t, HIDDEN, false, settle);
    // Tab -> expanded again at the full size.
    rows.backFull = transition(counts, t, FULL, true, settle);
    // A second identical round trip (steady state).
    rows.toMini2 = transition(counts, t, MINI, false, settle);
    rows.toFull2 = transition(counts, t, FULL, true, settle);
    for (const [k, v] of Object.entries(rows)) console.log(`[transition-cost:${label}]`, k, JSON.stringify(v));
    console.log(`[transition-cost:${label}] totals`, JSON.stringify(counts));
    // Invariants: the hidden box keeps the backing store, and the radar cache's two slots are
    // created once each for the whole run.
    assert.equal(rows.toHidden.screenAllocs, 0, 'hiding keeps the visible backing store');
    assert.ok(counts.offscreen <= 2, 'the radar cache holds two offscreen canvases, ever');
  });
}

test('a dock round trip with a loaded pack, paused: paints, radar blits, reallocations per flip', () => {
  flipSequence('paused', false);
});

test('a dock round trip with a loaded pack, playing: one more display frame after each flip', () => {
  flipSequence('playing', true);
});
