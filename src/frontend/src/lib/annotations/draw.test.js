// Telestration drawing (lib/annotations/draw.js): where each kind lands on one-floor and two-floor
// packs (with a per-layer transform), pixel sizes at every zoom, high vis, the label badge, the arrow,
// and the empty list. The canvas is a recording context; the geometry is checked against
// projectOnPanel, the same projection the renderer uses.
// Run: node --test src/lib/annotations/draw.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { makeTransform } from '../components/mapxform.js';
import { drawMark, drawMarks, STROKE_PX, LABEL_PX, ARROW_PX, DRAFT_ALPHA } from './draw.js';
import { panelLayout, projectOnPanel } from './geometry.js';
import { HV_INNER, HV_OUTER } from '../replay/outline.js';

const ID = '0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e70';

// A 2D context that records every call (name + args) and every property write, the renderer tests' pattern.
function recordingCtx() {
  const log = [];
  const chain = new Proxy(() => {}, { get: () => chain, apply: () => chain });
  const target = {
    fillStyle: '', strokeStyle: '', font: '', globalAlpha: 1, lineWidth: 1, lineCap: 'butt',
    lineJoin: 'miter', textAlign: 'start', textBaseline: 'alphabetic',
  };
  const ctx = new Proxy(target, {
    get(t, prop) {
      if (typeof prop !== 'string') return undefined;
      if (prop in t) return t[prop];
      return (...args) => {
        log.push([prop, ...args]);
        return chain;
      };
    },
    set(t, prop, v) {
      t[prop] = v;
      if (typeof prop === 'string') log.push(['set', prop, v]);
      return true;
    },
  });
  return { ctx, log };
}

// A one-floor pack: one transform, 1024 image px square.
const oneFloor = makeTransform({ transform: { pos_x: -2000, pos_y: 3000, scale: 10 } });
// A two-floor pack: the lower floor overrides its transform (a different scale and origin).
const twoFloor = makeTransform({
  transform: { pos_x: -2000, pos_y: 3000, scale: 10 },
  layers: [
    { id: 'default', width: 1024, height: 1024, z_min: 0, z_max: 500 },
    { id: 'lower', width: 900, height: 800, z_min: -500, z_max: 0, transform: { pos_x: -1900, pos_y: 2950, scale: 9.5 } },
  ],
});

const cam = (zoom = 1) => ({ cx: 300, cy: 180, zoom, fit: 0.37 });
const CSS_W = 800;
const CSS_H = 600;

const circle = (layer, center, radius, extra = {}) => ({ id: ID, kind: 'circle', layer, color: 'c1', center, radius, ...extra });
const label = (layer, at, text = '7') => ({ id: ID, kind: 'label', layer, color: 'c3', at, text });
const line = (layer, points, extra = {}) => ({ id: ID, kind: 'line', layer, color: 'c2', curved: false, arrow: false, points, ...extra });

const panelsOf = (tf) => panelLayout(tf).panels;
const arcOf = (log) => log.find((e) => e[0] === 'arc');

test('a circle lands at its panel projection, its radius in world units times the screen scale', () => {
  const panels = panelsOf(oneFloor);
  const c = cam(1);
  const { ctx, log } = recordingCtx();
  assert.equal(drawMark(ctx, panels, c, CSS_W, CSS_H, circle('default', [100, 200], 40), false), true);
  const centre = projectOnPanel(panels[0], c, CSS_W, CSS_H, 100, 200);
  const arc = arcOf(log);
  assert.ok(Math.abs(arc[1] - centre.x) < 1e-9 && Math.abs(arc[2] - centre.y) < 1e-9, 'centre');
  // 40 world units = 40 / 10 image px = 4 image px, at fit * zoom = 0.37 CSS px each.
  assert.ok(Math.abs(arc[3] - 4 * 0.37) < 1e-9, 'radius in CSS px');
});

test('a mark on the upper floor is drawn through the lower floor transform when its layer says so', () => {
  const panels = panelsOf(twoFloor);
  const c = cam(1.5);
  const { ctx, log } = recordingCtx();
  drawMarks(ctx, panels, c, CSS_W, CSS_H, [circle('lower', [-1000, 2000], 30)], false);
  const p = panels.find((q) => q.id === 'lower');
  const want = projectOnPanel(p, c, CSS_W, CSS_H, -1000, 2000);
  const arc = arcOf(log);
  assert.ok(Math.abs(arc[1] - want.x) < 1e-9 && Math.abs(arc[2] - want.y) < 1e-9, 'lower floor projection');
  // The same world point through the upper floor's transform lands somewhere else.
  const upper = projectOnPanel(panels[0], c, CSS_W, CSS_H, -1000, 2000);
  assert.ok(Math.abs(upper.x - want.x) > 1 || Math.abs(upper.y - want.y) > 1);
});

test('a mark whose layer the pack does not have draws nothing, on any floor', () => {
  const panels = panelsOf(twoFloor);
  const { ctx, log } = recordingCtx();
  assert.equal(drawMark(ctx, panels, cam(), CSS_W, CSS_H, circle('missing', [0, 0], 10), true), false);
  assert.equal(log.length, 0);
});

test('one-floor pack: the layer id default draws, and a layer id the pack lacks draws nothing', () => {
  const panels = panelsOf(oneFloor);
  const { ctx, log } = recordingCtx();
  drawMark(ctx, panels, cam(), CSS_W, CSS_H, circle('lower', [0, 0], 10), false);
  assert.equal(log.length, 0);
  drawMark(ctx, panels, cam(), CSS_W, CSS_H, circle('default', [0, 0], 10), false);
  assert.ok(arcOf(log));
});

test('pixel sizes stay constant across zoom, world sizes scale with it', () => {
  const panels = panelsOf(oneFloor);
  const seen = [1, 2, 8].map((zoom) => {
    const { ctx, log } = recordingCtx();
    drawMarks(ctx, panels, cam(zoom), CSS_W, CSS_H, [circle('default', [0, 0], 40), label('default', [0, 0])], false);
    const arc = log.filter((e) => e[0] === 'arc');
    const lw = log.filter((e) => e[0] === 'set' && e[1] === 'lineWidth').map((e) => e[2]);
    return { circleR: arc[0][3], badgeR: arc[1][3], lw: lw[0] };
  });
  for (const s of seen) {
    assert.equal(s.lw, STROKE_PX, 'stroke width is in CSS px');
    assert.equal(s.badgeR, LABEL_PX, 'the badge radius is in CSS px');
  }
  assert.ok(Math.abs(seen[2].circleR / seen[0].circleR - 8) < 1e-9, 'the shape scales with zoom');
});

test('a square, a triangle and a cross are outlines: stroked, never filled', () => {
  const panels = panelsOf(oneFloor);
  const shapes = [
    { id: ID, kind: 'square', layer: 'default', color: 'c4', center: [0, 0], size: 50 },
    { id: ID, kind: 'triangle', layer: 'default', color: 'c4', center: [0, 0], size: 50 },
    { id: ID, kind: 'cross', layer: 'default', color: 'c4', center: [0, 0], size: 50 },
  ];
  for (const m of shapes) {
    const { ctx, log } = recordingCtx();
    drawMark(ctx, panels, cam(), CSS_W, CSS_H, m, false);
    assert.ok(log.some((e) => e[0] === 'stroke'), `${m.kind} is stroked`);
    assert.equal(log.some((e) => e[0] === 'fill'), false, `${m.kind} is not filled`);
  }
});

test('a line with the arrow flag ends in a filled head whose tip is the projected end point', () => {
  const panels = panelsOf(oneFloor);
  const c = cam(1);
  const { ctx, log } = recordingCtx();
  drawMark(ctx, panels, c, CSS_W, CSS_H, line('default', [[0, 0], [200, 0]], { arrow: true }), false);
  const end = projectOnPanel(panels[0], c, CSS_W, CSS_H, 200, 0);
  // The head is the path tip, left, right: the tip is the projected end, and the first wing sits
  // at distance hypot(ARROW_PX, ARROW_PX / 2) from it (the head length along the line, the half width across).
  const head = log.slice(log.findIndex((e) => e[0] === 'fill') - 4, log.findIndex((e) => e[0] === 'fill'));
  const pts = head.filter((e) => e[0] === 'moveTo' || e[0] === 'lineTo').map((e) => [e[1], e[2]]);
  assert.equal(pts.length, 3, 'tip, left wing, right wing');
  assert.ok(Math.abs(pts[0][0] - end.x) < 1e-9 && Math.abs(pts[0][1] - end.y) < 1e-9, 'the tip is the projected end');
  const wing = Math.hypot(pts[1][0] - pts[0][0], pts[1][1] - pts[0][1]);
  assert.ok(Math.abs(wing - Math.hypot(ARROW_PX, ARROW_PX / 2)) < 1e-9, 'head length is ARROW_PX on screen');
  assert.ok(log.some((e) => e[0] === 'fill'), 'the head is filled');
});

test('a label is a filled badge in its colour, with its character centred on it', () => {
  const panels = panelsOf(oneFloor);
  const { ctx, log } = recordingCtx();
  drawMark(ctx, panels, cam(), CSS_W, CSS_H, label('default', [10, 20], 'Q'), false);
  assert.ok(log.some((e) => e[0] === 'fill'), 'the badge is filled');
  const text = log.find((e) => e[0] === 'fillText');
  assert.equal(text[1], 'Q');
  const fills = log.filter((e) => e[0] === 'set' && e[1] === 'fillStyle').map((e) => e[2]);
  assert.ok(fills.includes('#3ee06a'), 'the badge takes the mark colour (c3)');
});

test('high vis: the black outline goes under the colour, and high vis off draws no outline', () => {
  const panels = panelsOf(oneFloor);
  const m = circle('default', [0, 0], 40);
  const on = recordingCtx();
  drawMark(on.ctx, panels, cam(), CSS_W, CSS_H, m, true);
  const strokes = on.log.filter((e) => e[0] === 'set' && e[1] === 'strokeStyle').map((e) => e[2]);
  assert.ok(strokes.includes(HV_OUTER), 'black outline');
  assert.ok(strokes.includes(HV_INNER), 'white inner band (two-tone)');
  assert.equal(strokes.at(-1), '#ff4fa0', 'the colour stroke is last');
  const off = recordingCtx();
  drawMark(off.ctx, panels, cam(), CSS_W, CSS_H, m, false);
  const offStrokes = off.log.filter((e) => e[0] === 'set' && e[1] === 'strokeStyle').map((e) => e[2]);
  assert.deepEqual(offStrokes, ['#ff4fa0']);
});

test('the draft is drawn translucent and only when given; an empty list makes no canvas call', () => {
  const panels = panelsOf(oneFloor);
  const { ctx, log } = recordingCtx();
  drawMarks(ctx, panels, cam(), CSS_W, CSS_H, [], true);
  assert.equal(log.length, 0);
  drawMark(ctx, panels, cam(), CSS_W, CSS_H, circle('default', [0, 0], 10), false, DRAFT_ALPHA);
  const alphas = log.filter((e) => e[0] === 'set' && e[1] === 'globalAlpha').map((e) => e[2]);
  assert.ok(alphas.includes(DRAFT_ALPHA));
});
