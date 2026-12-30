// Telestration geometry (lib/annotations/geometry.js): the projection round trip over shared and
// per-layer transforms, the gap between panels, hit tests, bounds and arrowheads.
// Run: node --test src/lib/annotations/geometry.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { makeTransform } from '../components/mapxform.js';
import {
  LAYER_GAP,
  arrowhead,
  boundsOf,
  boundsOfAll,
  hitMark,
  hitTest,
  panelLayout,
  projectOnPanel,
  screenToWorld,
  worldToScreen,
  worldUnitsPerPx,
} from './geometry.js';

const EPS = 1e-9;
// A label's badge radius in world units, as the caller passes it (the renderer's badge radius in px
// times worldUnitsPerPx; the tests use a fixed value).
const LABEL_R = 16;
const near = (a, b, msg) => assert.ok(Math.abs(a - b) < EPS, `${msg ?? ''} ${a} vs ${b}`);

// A single-layer pack (no layers key): one shared transform.
const sharedMeta = { transform: { pos_x: -2000, pos_y: 3000, scale: 10 } };

// A two-layer pack: the second layer overrides its transform, so the panels use two transforms.
const layeredMeta = {
  transform: { pos_x: -2000, pos_y: 3000, scale: 10 },
  layers: [
    { id: 'default', width: 1024, height: 1024, z_min: 0, z_max: 500 },
    { id: 'lower', width: 900, height: 800, z_min: -500, z_max: 0, transform: { pos_x: -1900, pos_y: 2950, scale: 9.5 } },
  ],
};

function viewOf(meta, cam = { cx: 300, cy: 180, zoom: 2, fit: 0.37 }, cssW = 800, cssH = 600) {
  return { layout: panelLayout(makeTransform(meta)), cam, cssW, cssH };
}

test('the layer gap is the renderer LAYER_GAP (32 image px)', () => {
  assert.equal(LAYER_GAP, 32);
});

test('a single-layer pack has one default panel at offset 0', () => {
  const layout = panelLayout(makeTransform(sharedMeta));
  assert.equal(layout.panels.length, 1);
  assert.equal(layout.panels[0].id, 'default');
  assert.equal(layout.panels[0].offsetX, 0);
  assert.equal(layout.extW, 1024);
});

test('layers sit side by side, LAYER_GAP apart, and inherit or override the transform', () => {
  const layout = panelLayout(makeTransform(layeredMeta));
  const [a, b] = layout.panels;
  assert.equal(a.offsetX, 0);
  assert.equal(b.offsetX, 1024 + LAYER_GAP);
  assert.equal(layout.extW, 1024 + LAYER_GAP + 900);
  assert.equal(layout.extH, 1024);
  assert.deepEqual(a.tf, { pos_x: -2000, pos_y: 3000, scale: 10 });
  assert.deepEqual(b.tf, { pos_x: -1900, pos_y: 2950, scale: 9.5 });
});

test('a missing transform has no layout', () => {
  assert.equal(panelLayout(null), null);
});

test('world -> screen -> world round trips on a shared transform', () => {
  const view = viewOf(sharedMeta);
  for (const [wx, wy] of [[-2000, 3000], [-1500.25, 2600], [-1000, 3400.5], [0, 0]]) {
    const s = worldToScreen(view, 0, wx, wy);
    const back = screenToWorld(view, s.x, s.y);
    assert.equal(back.panel, 0);
    near(back.x, wx, 'x');
    near(back.y, wy, 'y');
  }
});

test('world -> screen -> world round trips on each panel of a per-layer transform', () => {
  const view = viewOf(layeredMeta);
  const samples = [
    [0, -2000, 3000],
    [0, -1500.25, 2600],
    [1, -1900, 2950],
    [1, -1700.75, 2400.5],
  ];
  for (const [panel, wx, wy] of samples) {
    const s = worldToScreen(view, panel, wx, wy);
    const back = screenToWorld(view, s.x, s.y);
    assert.equal(back.panel, panel, 'panel');
    assert.equal(back.id, layeredMeta.layers[panel].id);
    near(back.x, wx, 'x');
    near(back.y, wy, 'y');
  }
});

test('the round trip holds at other zooms and camera centres', () => {
  for (const cam of [
    { cx: 0, cy: 0, zoom: 1, fit: 0.5 },
    { cx: 1100, cy: 512, zoom: 3.5, fit: 0.2 },
  ]) {
    const view = viewOf(layeredMeta, cam, 1280, 720);
    const s = worldToScreen(view, 1, -1800, 2700);
    const back = screenToWorld(view, s.x, s.y);
    near(back.x, -1800, 'x');
    near(back.y, 2700, 'y');
  }
});

test('a point in the gap between two panels is null', () => {
  const view = viewOf(layeredMeta);
  // Image x of the gap's middle: 1024 + 16 (the gap runs from 1024 to 1056).
  const cam = view.cam;
  const sx = view.cssW / 2 + (1024 + LAYER_GAP / 2 - cam.cx) * cam.fit * cam.zoom;
  assert.equal(screenToWorld(view, sx, view.cssH / 2), null);
});

test('a point left of the first panel and right of the last is null', () => {
  const view = viewOf(layeredMeta);
  const s = view.cam.fit * view.cam.zoom;
  assert.equal(screenToWorld(view, view.cssW / 2 + (-5 - view.cam.cx) * s, view.cssH / 2), null);
  const right = 1024 + LAYER_GAP + 900 + 5;
  assert.equal(screenToWorld(view, view.cssW / 2 + (right - view.cam.cx) * s, view.cssH / 2), null);
});

test('a camera with no scale maps nothing', () => {
  const view = viewOf(sharedMeta, { cx: 0, cy: 0, zoom: 0, fit: 1 });
  assert.equal(screenToWorld(view, 10, 10), null);
});

test('the projection moves up the screen for larger world Y', () => {
  const view = viewOf(sharedMeta);
  const low = worldToScreen(view, 0, -2000, 2000);
  const high = worldToScreen(view, 0, -2000, 3000);
  assert.ok(high.y < low.y);
});

// --- Hit tests (world units) ----------------------------------------------------

const ID = '0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e70';
const line = (over = {}) => ({ id: ID, kind: 'line', layer: 'default', color: 'c1', curved: false, arrow: false, points: [[0, 0], [100, 0]], ...over });

test('a straight line is hit within tolerance of the segment, not beyond it', () => {
  const m = line();
  assert.equal(hitMark(m, 50, 4, 5), true);
  assert.equal(hitMark(m, 50, 6, 5), false);
  assert.equal(hitMark(m, 105, 0, 5), true, 'past the end by 5');
  assert.equal(hitMark(m, 106, 0, 5), false);
});

test('a curved line is hit along its curve, not along its chord', () => {
  // Control point (50, 100): the curve's midpoint is (50, 50), well off the chord at y = 0.
  const m = line({ curved: true, points: [[0, 0], [50, 100], [100, 0]] });
  assert.equal(hitMark(m, 50, 50, 1), true);
  assert.equal(hitMark(m, 50, 0, 5), false, 'the chord is not the curve');
});

test('a circle is hit on its outline only', () => {
  const m = { id: ID, kind: 'circle', layer: 'default', color: 'c2', center: [0, 0], radius: 50 };
  assert.equal(hitMark(m, 50, 0, 1), true);
  assert.equal(hitMark(m, 52, 0, 3), true);
  assert.equal(hitMark(m, 0, 0, 3), false, 'centre is not on the outline');
  assert.equal(hitMark(m, 56, 0, 3), false);
});

test('a square is hit inside and on its edge', () => {
  const m = { id: ID, kind: 'square', layer: 'default', color: 'c3', center: [0, 0], size: 40 };
  assert.equal(hitMark(m, 0, 0, 0), true, 'inside, zero tolerance');
  assert.equal(hitMark(m, 20, 0, 0), true, 'on the edge');
  assert.equal(hitMark(m, 22, 0, 3), true, 'just outside, within tolerance');
  assert.equal(hitMark(m, 25, 0, 3), false);
});

test('a triangle points its apex to +Y and is hit inside it', () => {
  const m = { id: ID, kind: 'triangle', layer: 'default', color: 'c4', center: [0, 0], size: 40 };
  assert.equal(hitMark(m, 0, 15, 0), true, 'near the apex, inside');
  assert.equal(hitMark(m, 0, -15, 0), true, 'near the base, inside');
  assert.equal(hitMark(m, 0, 25, 0), false, 'above the apex');
  assert.equal(hitMark(m, -18, 19, 0), false, 'beside the slanted side');
});

test('a cross is hit on either diagonal only', () => {
  const m = { id: ID, kind: 'cross', layer: 'default', color: 'c5', center: [0, 0], size: 40 };
  assert.equal(hitMark(m, 10, 10, 0.5), true, 'on the main diagonal');
  assert.equal(hitMark(m, 10, -10, 0.5), true, 'on the anti-diagonal');
  assert.equal(hitMark(m, 0, 15, 0.5), false, 'between the arms');
});

test('a label is hit within its badge radius plus tolerance', () => {
  const m = { id: ID, kind: 'label', layer: 'default', color: 'c6', at: [10, 10], text: '3' };
  assert.equal(hitMark(m, 10 + LABEL_R, 10, 0, LABEL_R), true);
  assert.equal(hitMark(m, 10 + LABEL_R + 2, 10, 1, LABEL_R), false);
  assert.equal(hitMark(m, 10 + LABEL_R + 2, 10, 2, LABEL_R), true);
});

test('hitTest returns the topmost mark on that layer, and ignores other layers', () => {
  const low = { id: ID, kind: 'circle', layer: 'default', color: 'c1', center: [0, 0], radius: 10 };
  const top = { id: ID.replace('70', '71'), kind: 'label', layer: 'default', color: 'c2', at: [0, 0], text: 'A' };
  const other = { id: ID.replace('70', '72'), kind: 'label', layer: 'lower', color: 'c3', at: [0, 0], text: 'B' };
  assert.equal(hitTest([low, top], 'default', 0, 0, 0, LABEL_R), top);
  assert.equal(hitTest([low, other], 'default', 10, 0, 0, LABEL_R), low, 'the circle answers on its own layer');
  assert.equal(hitTest([low, other], 'default', 0, 0, 0, LABEL_R), null, 'a label on another layer never answers');
  assert.equal(hitTest([low, other], 'lower', 0, 0, 0, LABEL_R), other);
  assert.equal(hitTest([low], 'default', 100, 100, 1, LABEL_R), null);
  assert.equal(hitTest([top], 'default', 20, 0, 0, 2), null, 'a label is hit only inside its caller radius');
  assert.equal(hitTest([top], 'default', 20, 0, 0, 25), top, 'a larger caller radius widens it');
});

// --- Bounds ---------------------------------------------------------------------

test('bounds of each kind', () => {
  assert.deepEqual(boundsOf(line({ points: [[3, 9], [-4, 2]] })), { minX: -4, minY: 2, maxX: 3, maxY: 9 });
  assert.deepEqual(boundsOf({ id: ID, kind: 'circle', layer: 'default', color: 'c1', center: [1, 1], radius: 2 }), { minX: -1, minY: -1, maxX: 3, maxY: 3 });
  assert.deepEqual(boundsOf({ id: ID, kind: 'square', layer: 'default', color: 'c1', center: [0, 0], size: 4 }), { minX: -2, minY: -2, maxX: 2, maxY: 2 });
  assert.deepEqual(boundsOf({ id: ID, kind: 'cross', layer: 'default', color: 'c1', center: [0, 0], size: 4 }), { minX: -2, minY: -2, maxX: 2, maxY: 2 });
  const label = boundsOf({ id: ID, kind: 'label', layer: 'default', color: 'c1', at: [5, 5], text: '1' }, LABEL_R);
  assert.deepEqual(label, { minX: 5 - LABEL_R, minY: 5 - LABEL_R, maxX: 5 + LABEL_R, maxY: 5 + LABEL_R });
});

test('a curve bound contains every sampled point of the curve', () => {
  const m = line({ curved: true, points: [[0, 0], [50, 100], [100, 0]] });
  const b = boundsOf(m);
  for (let i = 0; i <= 20; i++) {
    const t = i / 20;
    const x = (1 - t) * (1 - t) * 0 + 2 * (1 - t) * t * 50 + t * t * 100;
    const y = 2 * (1 - t) * t * 100;
    assert.ok(x >= b.minX - EPS && x <= b.maxX + EPS && y >= b.minY - EPS && y <= b.maxY + EPS);
  }
});

test('boundsOfAll is the union, and null for no marks', () => {
  assert.equal(boundsOfAll([]), null);
  const u = boundsOfAll([line(), { id: ID, kind: 'circle', layer: 'default', color: 'c1', center: [0, 200], radius: 10 }]);
  assert.deepEqual(u, { minX: -10, minY: 0, maxX: 100, maxY: 210 });
});

// --- Arrowheads ---------------------------------------------------------------

test('a straight arrow points along the chord, its head length is the size passed in', () => {
  const a = arrowhead(line({ arrow: true, points: [[0, 0], [10, 0]] }), 4);
  assert.deepEqual(a.tip, [10, 0]);
  near(a.left[0], 6, 'base x');
  near(a.right[0], 6, 'base x');
  near(a.left[1], 2, 'left y');
  near(a.right[1], -2, 'right y');
});

test('a curved arrow points along the end tangent, not the chord', () => {
  // Chord is (0,0)->(100,0) but the end tangent runs up-right from control (50,0) to (100,50).
  const m = line({ curved: true, arrow: true, points: [[0, 0], [50, 0], [100, 50]] });
  const a = arrowhead(m, 10);
  assert.deepEqual(a.tip, [100, 50]);
  // The head's base is the midpoint of its two wings; tip minus base is the tangent direction, length size.
  const bx = (a.left[0] + a.right[0]) / 2;
  const by = (a.left[1] + a.right[1]) / 2;
  near(a.tip[0] - bx, a.tip[1] - by, 'direction is 45 degrees, as the tangent (50,50) is');
  near(Math.hypot(a.tip[0] - bx, a.tip[1] - by), 10, 'head length');
});

test('a curve whose control point sits on its end takes its direction from the chord', () => {
  // Control equals the end: the end tangent is zero, so the chord (0,0)->(100,0) sets the direction.
  const m = line({ curved: true, arrow: true, points: [[0, 0], [100, 0], [100, 0]] });
  const a = arrowhead(m, 3);
  assert.deepEqual(a.tip, [100, 0]);
  near(a.left[0], 97, 'base x');
});

test('no arrowhead without the arrow flag, for a shape, or for a non-positive size', () => {
  assert.equal(arrowhead(line({ arrow: false }), 4), null);
  assert.equal(arrowhead({ id: ID, kind: 'circle', layer: 'default', color: 'c1', center: [0, 0], radius: 3 }, 4), null);
  assert.equal(arrowhead(line({ arrow: true }), 0), null);
});

test('projectOnPanel is the formula worldToScreen uses, and writes into a scratch point', () => {
  const cam = { cx: 300, cy: 200, zoom: 2.5, fit: 0.7 };
  const view = viewOf(layeredMeta, cam, 640, 480);
  const layout = view.layout;
  const scratch = { x: 0, y: 0 };
  const got = projectOnPanel(layout.panels[0], cam, 640, 480, 100, 700, scratch);
  assert.equal(got, scratch, 'the scratch point is returned');
  const want = worldToScreen(view, 0, 100, 700);
  assert.equal(got.x, want.x);
  assert.equal(got.y, want.y);
});

test('worldUnitsPerPx: a constant screen length is a world length that shrinks as the view zooms in', () => {
  const low = viewOf(sharedMeta, { cx: 0, cy: 0, zoom: 1, fit: 1 }, 100, 100);
  const high = viewOf(sharedMeta, { cx: 0, cy: 0, zoom: 4, fit: 1 }, 100, 100);
  // One CSS px spans tf.scale (10) world units at fit * zoom = 1; at zoom 4 a quarter of that.
  assert.equal(worldUnitsPerPx(low, 0), 10);
  assert.equal(worldUnitsPerPx(high, 0), 2.5);
});
