// Telestration marks in the renderer: the overlay pass draws through each mark's floor, the
// screenToWorld inverse, the radar layer cache is not touched by marks (radarLayerKey), the high vis
// outline follows the latched mode, the draft is drawn last and cleared, and an empty list costs
// nothing. The canvas is recorded; the radar cache is observed through its blit (a hit draws the
// cached raster in one drawImage, a miss redraws the layer).
// Run: node --test src/lib/replay/renderer-marks.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';
import { makeTransform } from '../components/mapxform.js';
import { projectOnPanel, panelLayout, worldToScreen as worldToScreenView, screenToWorld as screenToWorldView } from '../annotations/geometry.js';
import { HV_OUTER } from './outline.js';

const CSS_W = 800;
const CSS_H = 600;
const ID = '0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e70';

// A 2D context that records every call and property write (the highvis identity test's recorder).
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

// Two floors: the lower one overrides its transform. No tile sets: each floor is the plain backdrop.
const TWO_FLOOR_META = {
  transform: { pos_x: -2000, pos_y: 3000, scale: 10 },
  layers: [
    { id: 'default', width: 1024, height: 1024, z_min: 0, z_max: 500 },
    { id: 'lower', width: 900, height: 800, z_min: -500, z_max: 0, transform: { pos_x: -1900, pos_y: 2950, scale: 9.5 } },
  ],
};
const ONE_FLOOR_META = { transform: { pos_x: -2000, pos_y: 3000, scale: 10 } };

function makeRenderer({ meta = TWO_FLOOR_META, highVis = false } = {}) {
  const data = synthStore(60, 2);
  const engine = createEngine(data, 64);
  const canvas = recordingCanvas(CSS_W, CSS_H);
  const savedRaf = globalThis.requestAnimationFrame;
  const savedCaf = globalThis.cancelAnimationFrame;
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  const r = createRenderer(canvas, {
    engine,
    data,
    players: PLAYERS,
    clock: () => 0,
    viewport: () => ({ width: CSS_W, height: CSS_H, dpr: 1 }),
    theme: { dataHighVis: highVis ? 'on' : 'off' },
  });
  r.setPack(meta, makeTransform(meta), []);
  r.resize();
  r.setCameraMode('free');
  return { r, canvas, engine, meta, finish: () => { globalThis.requestAnimationFrame = savedRaf; globalThis.cancelAnimationFrame = savedCaf; } };
}

const circle = (layer, center, radius) => ({ id: ID, kind: 'circle', layer, color: 'c1', center, radius });
const label = (layer, at) => ({ id: ID, kind: 'label', layer, color: 'c3', at, text: '4' });

// The ops of one paint: the log entries the frame added.
function paint(ctx, r, tick = 10) {
  const from = ctx.log.length;
  frameProbe.enabled = false;
  r.renderFrame(tick);
  return ctx.log.slice(from);
}

const arcs = (ops) => ops.filter((e) => e[0] === 'arc');

test('a mark is drawn at its floor projection, on the two-floor pack', () => {
  const { r, canvas, finish } = makeRenderer();
  try {
    r.setAnnotations([circle('lower', [-1000, 2000], 30), circle('default', [-1000, 2000], 30)]);
    const ops = paint(canvas, r);
    const cam = r.getCam();
    const lay = panelLayout(makeTransform(TWO_FLOOR_META));
    const low = projectOnPanel(lay.panels[1], cam, CSS_W, CSS_H, -1000, 2000);
    const up = projectOnPanel(lay.panels[0], cam, CSS_W, CSS_H, -1000, 2000);
    const centres = arcs(ops).map((e) => [e[1], e[2]]);
    assert.ok(centres.some(([x, y]) => Math.abs(x - low.x) < 1e-6 && Math.abs(y - low.y) < 1e-6), 'lower floor');
    assert.ok(centres.some(([x, y]) => Math.abs(x - up.x) < 1e-6 && Math.abs(y - up.y) < 1e-6), 'upper floor');
  } finally {
    finish();
  }
});

test('the renderer projection and the geometry projection are the same formula, over many cameras', () => {
  const { r, finish } = makeRenderer();
  try {
    const layout = panelLayout(makeTransform(TWO_FLOOR_META));
    const cam = r.getCam();
    let n = 0;
    for (const zoom of [1, 1.7, 4, 9.5]) {
      for (const fit of [0.21, 0.6]) {
        for (const [cx, cy] of [[0, 0], [412.5, 333.25], [1000, 700]]) {
          Object.assign(cam, { zoom, fit, cx, cy });
          const view = { layout, cam, cssW: CSS_W, cssH: CSS_H };
          for (const [x, y, z] of [[-1000, 2000, 100], [-1500, 2500, -200], [-1850, 2650, -10]]) {
            const idx = z < 0 ? 1 : 0;
            const a = r.worldToScreen(x, y, z);
            const b = worldToScreenView(view, idx, x, y);
            assert.equal(a.x, b.x);
            assert.equal(a.y, b.y);
            const back = screenToWorldView(view, a.x, a.y);
            assert.ok(Math.abs(back.x - x) < 1e-6 && Math.abs(back.y - y) < 1e-6);
            n++;
          }
          const s = r.screenToWorld(CSS_W / 2, CSS_H / 2);
          assert.deepEqual(s, screenToWorldView(view, CSS_W / 2, CSS_H / 2));
        }
      }
    }
    assert.equal(n, 72);
  } finally {
    finish();
  }
});

test('a mark on a floor the pack lacks draws nothing', () => {
  const { r, canvas, finish } = makeRenderer({ meta: ONE_FLOOR_META });
  try {
    r.setAnnotations([circle('lower', [0, 0], 30)]);
    const withMark = paint(canvas, r);
    r.setAnnotations([]);
    const without = paint(canvas, r);
    assert.deepEqual(withMark, without);
  } finally {
    finish();
  }
});

test('screenToWorld is the inverse of worldToScreen on the live camera, and null in the gap', () => {
  const { r, finish } = makeRenderer();
  try {
    for (const [x, y, z] of [[-1000, 2000, 100], [-1500, 2500, -200], [-1800, 2700, 400]]) {
      const s = r.worldToScreen(x, y, z);
      const w = r.screenToWorld(s.x, s.y);
      assert.ok(w, 'a point on a panel');
      assert.ok(Math.abs(w.x - x) < 1e-6 && Math.abs(w.y - y) < 1e-6, `round trip ${x},${y}`);
      assert.equal(w.id, z < 0 ? 'lower' : 'default');
    }
    const cam = r.getCam();
    const s = cam.fit * cam.zoom;
    const gapX = CSS_W / 2 + (1024 + 16 - cam.cx) * s; // 16 image px into the 32 px gutter
    assert.equal(r.screenToWorld(gapX, CSS_H / 2), null, 'the gap between floors');
  } finally {
    finish();
  }
});

test('marks do not change the radar layer or the paint around them, op for op', () => {
  const { r, canvas, finish } = makeRenderer();
  try {
    paint(canvas, r);
    paint(canvas, r);
    paint(canvas, r);
    const before = paint(canvas, r);
    r.setAnnotations([circle('default', [-1000, 2000], 30), label('lower', [-1000, 2000])]);
    const after = paint(canvas, r);
    // The marks are the only extra ops: everything before them (the radar blit, the entities) and
    // everything after them (the HUD, the kill feed, the chat) is the unmarked paint, op for op.
    let i = 0;
    while (i < before.length && JSON.stringify(after[i]) === JSON.stringify(before[i])) i++;
    const tail = before.length - i;
    assert.ok(after.length > before.length, 'the marks add ops');
    assert.deepEqual(after.slice(after.length - tail), before.slice(i), 'the overlays after the marks are unchanged');
    assert.ok(i > 0, 'the radar and the entities paint before the marks, unchanged');
    const first = projectMarkArc(r, circle('default', [-1000, 2000], 30));
    assert.ok(after.some((e) => e[0] === 'arc' && Math.abs(e[1] - first.x) < 1e-6 && Math.abs(e[2] - first.y) < 1e-6), 'the mark is drawn');
  } finally {
    finish();
  }
});

function projectMarkArc(r, m) {
  const lay = panelLayout(makeTransform(TWO_FLOOR_META));
  const p = lay.panels.find((q) => q.id === m.layer);
  return projectOnPanel(p, r.getCam(), CSS_W, CSS_H, m.center[0], m.center[1]);
}

test('high vis on: the outline is drawn; off: no outline; the stored colour never changes', () => {
  const on = makeRenderer({ highVis: true });
  const off = makeRenderer({ highVis: false });
  try {
    on.r.setAnnotations([circle('default', [-1000, 2000], 30)]);
    off.r.setAnnotations([circle('default', [-1000, 2000], 30)]);
    const onStrokes = paint(on.canvas, on.r).filter((e) => e[0] === 'set' && e[1] === 'strokeStyle').map((e) => e[2]);
    const offStrokes = paint(off.canvas, off.r).filter((e) => e[0] === 'set' && e[1] === 'strokeStyle').map((e) => e[2]);
    assert.ok(onStrokes.includes(HV_OUTER));
    assert.equal(offStrokes.includes(HV_OUTER), false);
    assert.equal(onStrokes.at(-1), '#ff4fa0');
    assert.equal(offStrokes.at(-1), '#ff4fa0');
  } finally {
    on.finish();
    off.finish();
  }
});

test('the draft is drawn last, translucent, and cleared by setAnnotationDraft(null)', () => {
  const { r, canvas, finish } = makeRenderer();
  try {
    r.setAnnotations([label('default', [-1000, 2000])]);
    r.setAnnotationDraft(circle('default', [-1100, 2100], 20));
    const ops = paint(canvas, r);
    const draftAt = ops.findIndex((e) => e[0] === 'arc' && e[3] > 0 && Math.abs(e[1] - projectMarkArc(r, circle('default', [-1100, 2100], 20)).x) < 1e-6);
    assert.ok(draftAt > 0, 'the draft is drawn');
    const alphas = ops.filter((e) => e[0] === 'set' && e[1] === 'globalAlpha').map((e) => Number(e[2]));
    assert.ok(alphas.some((a) => a > 0 && a < 1), 'translucent');
    assert.ok(!ops.slice(draftAt + 1).some((e) => e[0] === 'arc' && e[1] !== undefined && e[3] === 0), 'nothing after it');
    r.setAnnotationDraft(null);
    const cleared = paint(canvas, r);
    assert.equal(arcs(cleared).some((e) => Math.abs(e[1] - projectMarkArc(r, circle('default', [-1100, 2100], 20)).x) < 1e-6), false);
  } finally {
    finish();
  }
});

test('an empty list and no draft add no canvas calls', () => {
  const { r, canvas, finish } = makeRenderer();
  try {
    const plain = paint(canvas, r);
    r.setAnnotations([]);
    r.setAnnotationDraft(null);
    const empty = paint(canvas, r);
    assert.deepEqual(empty, plain);
  } finally {
    finish();
  }
});
