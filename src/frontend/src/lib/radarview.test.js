// radarview.test.js — the shared pan/zoom view maths (lib/radarview.js).
// Pure numbers in, a new view or a composed transform out: this is where
// the geometry half is pinned, because a jsdom harness gets no layout
// (test/zone-sets.dom.mjs asserts the WIRED behaviour instead — the
// wheel/middle-button handlers and what the draw ends up doing).
//
// What is pinned here:
//   * viewTf composes AFTER baseTf.toImage and BEFORE baseTf.toWorld,
//     against a real makeTransform (mapxform.js, THE pack→transform
//     reader): world → view → world is the identity, the identity view
//     is a drop-in for the base, and the composition order is asserted
//     literally (scale then translate on the image side);
//   * zoomAt holds the image point under the cursor fixed;
//   * the z clamp is [0.5, 8] — the replay camera's floor, so a pan
//     that slid the image off-stage can always zoom back out — and at
//     a clamp the state does not move at all (the wheel handler's
//     exact no-op);
//   * panView is a pure translation; resetView is a fresh fit state
//     (never a shared module-level object — the viewstate registry's
//     seed() shallow-copies its defaults).
import test from 'node:test';
import assert from 'node:assert/strict';
import { resetView, viewTf, zoomAt, panView } from './radarview.js';
import { makeTransform } from './components/mapxform.js';

// A real pack transform (the bundled de_mirage shape): pos (-2048, 2048),
// scale 4, 1024×1024 radar. World (0, 0) is the image's centre (512, 512).
const baseTf = makeTransform({
  transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
  radar: { width: 1024, height: 1024 },
});
assert.ok(baseTf, 'the fixture transform must build');

test('viewTf: composes after toImage and before toWorld (world stays the truth)', () => {
  const view = { z: 2.5, tx: 37, ty: -12 };
  const tf = viewTf(baseTf, view);
  const w = { x: 100, y: -50 };
  // The literal composition: base image px scaled, then translated.
  const b = baseTf.toImage(w.x, w.y);
  const s = tf.toImage(w.x, w.y);
  assert.equal(s.x, b.x * 2.5 + 37);
  assert.equal(s.y, b.y * 2.5 - 12);
  // ...and the inverse un-translates, un-scales: world → view → world
  // is the identity, so every consumer may hand its hit tests the
  // composed transform while world coordinates keep their meaning.
  const back = tf.toWorld(s.x, s.y);
  assert.ok(Math.abs(back.x - w.x) < 1e-9, `x ${back.x}`);
  assert.ok(Math.abs(back.y - w.y) < 1e-9, `y ${back.y}`);
  // The identity view is a drop-in for the base transform itself.
  const fit = viewTf(baseTf, resetView());
  assert.deepEqual(fit.toImage(w.x, w.y), baseTf.toImage(w.x, w.y));
  assert.deepEqual(fit.toWorld(600, 400), baseTf.toWorld(600, 400));
});

test('zoomAt: the image point under the cursor stays fixed', () => {
  const view = { z: 2, tx: 100, ty: -50 };
  const cx = 300;
  const cy = 200;
  // The BASE image px (and hence the world point) under the cursor
  // before the zoom...
  const ix = (cx - view.tx) / view.z;
  const iy = (cy - view.ty) / view.z;
  const world = baseTf.toWorld(ix, iy);
  const next = zoomAt(view, 1.5, cx, cy);
  assert.equal(next.z, 3);
  // ...must sit under the SAME cursor after it: the invariant the
  // zoom-to-cursor wheel is about, read through the composed toImage.
  const after = viewTf(baseTf, next).toImage(world.x, world.y);
  assert.ok(Math.abs(after.x - cx) < 1e-9, `x ${after.x} vs ${cx}`);
  assert.ok(Math.abs(after.y - cy) < 1e-9, `y ${after.y} vs ${cy}`);
});

test('zoomAt: z clamps to [0.5, 8], and at a clamp the state does not move', () => {
  const fit = resetView();
  // Below fit the view still moves (the floor is 0.5, not fit)…
  const out = zoomAt(fit, 1 / 1.15, 400, 300);
  assert.equal(out.z, 1 / 1.15);
  assert.notDeepEqual(out, fit);
  // …until the 0.5 floor: clamped, never smaller (the recoverability
  // floor shared with the replay camera — zoom back out, pan back).
  assert.equal(zoomAt(fit, 0.01, 400, 300).z, 0.5);
  // Past 8: clamped to 8, never larger.
  const big = zoomAt({ z: 7.5, tx: 10, ty: 20 }, 4, 0, 0);
  assert.equal(big.z, 8);
  assert.equal(zoomAt({ z: 8, tx: 3, ty: 4 }, 1.15, 50, 60).z, 8);
  // The exact no-op at a clamp: z unchanged AND the translation bit for
  // bit (the wheel handler reads this as "the zoom did not apply" and
  // lets the wheel fall through to the page instead of swallowing it).
  const atMax = { z: 8, tx: -60.00000000000004, ty: 45.5 };
  assert.deepEqual(zoomAt(atMax, 1.15, 500, 500), atMax);
  const atMin = { z: 0.5, tx: 12.75, ty: -3 };
  assert.deepEqual(zoomAt(atMin, 1 / 1.15, 500, 500), atMin);
  // A custom band is honoured (the option object exists for it).
  assert.equal(zoomAt({ z: 2, tx: 0, ty: 0 }, 10, 0, 0, { max: 4 }).z, 4);
  assert.equal(zoomAt({ z: 2, tx: 0, ty: 0 }, 0.1, 0, 0, { min: 1 }).z, 1);
});

test('panView: a pure translation in canvas px; resetView: a fresh fit state', () => {
  const view = { z: 2, tx: 10, ty: 20 };
  assert.deepEqual(panView(view, 5, -7), { z: 2, tx: 15, ty: 13 });
  // Pure: the input is never mutated (views are shared through the
  // viewstate registry; an in-place write would leak across mounts).
  assert.deepEqual(view, { z: 2, tx: 10, ty: 20 });
  assert.deepEqual(resetView(), { z: 1, tx: 0, ty: 0 });
  // Fresh objects every call: seed() shallow-copies defaults, so a
  // shared default object would make two records one view.
  assert.notStrictEqual(resetView(), resetView());
});

test('zoomAt then viewTf: the composed transform still round-trips world', () => {
  const view = zoomAt({ z: 1, tx: 0, ty: 0 }, 1.15, 512, 512);
  const tf = viewTf(baseTf, view);
  for (const w of [
    { x: 0, y: 0 },
    { x: -1500, y: 1200 },
    { x: 333.3, y: -777.7 },
  ]) {
    const s = tf.toImage(w.x, w.y);
    const back = tf.toWorld(s.x, s.y);
    assert.ok(Math.abs(back.x - w.x) < 1e-6, `${w.x} → ${back.x}`);
    assert.ok(Math.abs(back.y - w.y) < 1e-6, `${w.y} → ${back.y}`);
  }
});
