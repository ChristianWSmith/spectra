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
//     seed() shallow-copies its defaults);
//   * clampPan, THE pan bound: the exact per-axis bounds at z 0.5 / 1 /
//     8, the fit state legal at every z, in-bounds views untouched, and
//     the two composition properties — panView→clampPan and
//     zoomAt→clampPan can never leave the drawn image without overlap
//     with the backing store; and the COVER fit (the expanded zone-set
//     editor's 4th argument): the drawn-rect bounds, the centred state
//     legal at every z, and every cropped edge reachable at every zoom.
import test from 'node:test';
import assert from 'node:assert/strict';
import { resetView, viewTf, zoomAt, panView, clampPan, camPanBounds, clampCamCenter, panSlack } from './radarview.js';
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

// The pan bound (clampPan): the drawn image rect [tx, tx + bw·z] must keep
// overlapping the backing store [0, bw] by at least slack per axis. A
// non-square stage pins the two axes apart.
const BW = 1024;
const BH = 768;
const slackOf = (size, z) => Math.min(0.25 * size, (size * z) / 2);
const overlapX = (v) => Math.min(v.tx + BW * v.z, BW) - Math.max(v.tx, 0);
const overlapY = (v) => Math.min(v.ty + BH * v.z, BH) - Math.max(v.ty, 0);
const inBound = (v) =>
  overlapX(v) >= slackOf(BW, v.z) - 1e-9 && overlapY(v) >= slackOf(BH, v.z) - 1e-9;

test('clampPan: exact bounds at z 0.5, 1 and 8; identity when in bounds', () => {
  // slack = min(0.25·size, size·z/2): throughout z ∈ [0.5, 8] the first
  // term wins (0.25·size ≤ size·z/2 ⟺ z ≥ 0.5), so slack is a quarter of
  // the stage and the bound is [slack − size·z, size − slack].
  for (const [z, loX, hiX] of [
    [0.5, -256, 768], // slack − bw·z = 256 − 512, bw − slack = 1024 − 256
    [1, -768, 768],
    [8, -7936, 768],
  ]) {
    const loY = 192 - BH * z;
    const hiY = BH - 192;
    // Exactly at the bound: unchanged (a drag stops smoothly ON it).
    assert.deepEqual(clampPan({ z, tx: hiX, ty: hiY }, BW, BH), { z, tx: hiX, ty: hiY });
    assert.deepEqual(clampPan({ z, tx: loX, ty: loY }, BW, BH), { z, tx: loX, ty: loY });
    // One step past each edge: clamped TO the edge.
    assert.equal(clampPan({ z, tx: hiX + 1, ty: 0 }, BW, BH).tx, hiX);
    assert.equal(clampPan({ z, tx: loX - 1, ty: 0 }, BW, BH).tx, loX);
    assert.equal(clampPan({ z, tx: 0, ty: hiY + 1 }, BW, BH).ty, hiY);
    assert.equal(clampPan({ z, tx: 0, ty: loY - 1 }, BW, BH).ty, loY);
  }
  // In bounds: a fresh view with the same values (pure — the input is
  // never mutated, views are shared through the viewstate registry).
  const inside = { z: 2, tx: 100, ty: -50 };
  assert.deepEqual(clampPan(inside, BW, BH), inside);
  assert.deepEqual(inside, { z: 2, tx: 100, ty: -50 });
  // The fit state is legal at EVERY z in [0.5, 8] — the property the
  // zoom-out recovery ("zoom back out, see everything") rests on.
  for (let z = 0.5; z <= 8.0001; z += 0.05) {
    const fit = clampPan({ z, tx: 0, ty: 0 }, BW, BH);
    assert.equal(fit.tx, 0, `z=${z}`);
    assert.equal(fit.ty, 0, `z=${z}`);
  }
  // At z 8 every part of the image is reachable without the bound
  // moving it: the left edge at the stage's left (tx 0), the right edge
  // at the stage's right (tx = bw − 8·bw), both inside [lo, hi].
  assert.deepEqual(clampPan({ z: 8, tx: 0, ty: 0 }, BW, BH), { z: 8, tx: 0, ty: 0 });
  assert.deepEqual(clampPan({ z: 8, tx: BW - 8 * BW, ty: BH - 8 * BH }, BW, BH), {
    z: 8,
    tx: BW - 8 * BW,
    ty: BH - 8 * BH,
  });
});

test('clampPan: slack is capped at half the image below the zoom floor', () => {
  // z 0.1 is below zoomAt's 0.5 floor — clampPan must not assume the
  // floor: there 0.25·size would exceed half the image, so the cap
  // (size·z/2) wins and the bound stays sane.
  const z = 0.1;
  const slackX = (BW * z) / 2; // 51.2 < 256 — the cap, not 0.25·bw
  const slackY = (BH * z) / 2; // 38.4 < 192
  const v = clampPan({ z, tx: 99999, ty: -99999 }, BW, BH);
  assert.equal(v.tx, BW - slackX);
  assert.equal(v.ty, slackY - BH * z);
  // …and it still keeps that much of the stage showing the image.
  assert.ok(overlapX(v) >= slackX - 1e-9);
  assert.ok(overlapY(v) >= slackY - 1e-9);
});

test('clampPan: panView→clampPan never yields zero overlap', () => {
  // Whatever the drag (any magnitude, any direction, any zoom), the
  // clamped view keeps at least slack of the stage showing the image —
  // the radar can never be panned off-stage (the recovery gesture the
  // bound replaces: before it, an off-stage radar was lost until restart).
  for (const z of [0.5, 1, 2, 8]) {
    for (const d of [-1e6, -50000, -5000, -1, 0, 1, 5000, 50000, 1e6]) {
      const v = clampPan(panView({ z, tx: 0, ty: 0 }, d, -d), BW, BH);
      assert.ok(inBound(v), `z=${z} d=${d} → ${JSON.stringify(v)}`);
      assert.ok(overlapX(v) > 0 && overlapY(v) > 0, `z=${z} d=${d}`);
    }
  }
});

test('clampPan: zoomAt→clampPan preserves the invariant through a wheel+pan session', () => {
  // The wheel handler's composition (defensive clamp after zoomAt) and
  // the pan handler's (clamp after panView), driven through a long
  // session from the fit state: zoom in past the ceiling, pan hard at
  // every step, zoom back out to the floor.
  let v = resetView();
  const step = () => {
    assert.ok(inBound(v), JSON.stringify(v));
    assert.ok(overlapX(v) > 0 && overlapY(v) > 0, JSON.stringify(v));
  };
  step();
  for (let i = 0; i < 40; i++) {
    v = clampPan(zoomAt(v, 1.15, 500, 400), BW, BH);
    step();
    v = clampPan(panView(v, 9000, -7000), BW, BH);
    step();
    v = clampPan(panView(v, -3000, 4000), BW, BH);
    step();
  }
  for (let i = 0; i < 80; i++) {
    v = clampPan(zoomAt(v, 1 / 1.15, 100, 700), BW, BH);
    step();
    v = clampPan(panView(v, -12000, 9000), BW, BH);
    step();
  }
  assert.equal(v.z, 0.5, 'the session ends at the zoom floor');
});

// The COVER fit (the zone-set editor's expanded stage, radarview.js clampPan's
// 4th argument): the backing store is the STAGE box and the map (1024² here) is
// drawn at s = max(stage/image) and centred — stage 900×700 → s = 900/1024, a
// drawn 900×900 rect at (0, −100), so the y edges are cropped while x fits
// exactly. The bound must keep the crop pan-reachable.
const CBW = 900;
const CBH = 700;
const coverFit = { w: 900, h: 900, ox: 0, oy: -100 };

test('clampPan: the cover fit bounds the DRAWN rect, not the backing store', () => {
  // Exact per-axis bounds: drawn left = ox·z + tx ∈ [slack − drawnW, bw − slack],
  // drawn top likewise (slack = min(0.25·stage, drawn/2) = 225 / 175 here).
  for (const [z, loX, hiX, loY, hiY] of [
    [0.5, -225, 675, -225, 575],
    [1, -675, 675, -625, 625],
    [8, -6975, 675, -6225, 1325],
  ]) {
    assert.deepEqual(clampPan({ z, tx: hiX, ty: hiY }, CBW, CBH, coverFit), { z, tx: hiX, ty: hiY });
    assert.deepEqual(clampPan({ z, tx: loX, ty: loY }, CBW, CBH, coverFit), { z, tx: loX, ty: loY });
    assert.equal(clampPan({ z, tx: hiX + 1, ty: 0 }, CBW, CBH, coverFit).tx, hiX);
    assert.equal(clampPan({ z, tx: loX - 1, ty: 0 }, CBW, CBH, coverFit).tx, loX);
    assert.equal(clampPan({ z, tx: 0, ty: hiY + 1 }, CBW, CBH, coverFit).ty, hiY);
    assert.equal(clampPan({ z, tx: 0, ty: loY - 1 }, CBW, CBH, coverFit).ty, loY);
  }
  // The CENTRED state is legal at every z — zoom-out recovery from cover
  // (the same property the contain bound pins above).
  for (let z = 0.5; z <= 8.0001; z += 0.05) {
    const v = clampPan({ z, tx: 0, ty: 0 }, CBW, CBH, coverFit);
    assert.equal(v.tx, 0, `z=${z}`);
    assert.equal(v.ty, 0, `z=${z}`);
  }
  // At each bound a CROPPED edge sits inside the stage: the lower bound
  // brings the drawn rect's far edge to slack, the upper bound its near
  // edge to bw − slack — so both cropped edges come back into view.
  for (const z of [0.5, 1, 2, 8]) {
    const lo = clampPan({ z, tx: -1e9, ty: -1e9 }, CBW, CBH, coverFit);
    const hi = clampPan({ z, tx: 1e9, ty: 1e9 }, CBW, CBH, coverFit);
    const edges = [
      coverFit.ox * z + lo.tx + coverFit.w * z, // right edge at the tx lower bound
      coverFit.ox * z + hi.tx, // left edge at the tx upper bound
      coverFit.oy * z + lo.ty + coverFit.h * z, // bottom edge at the ty lower bound
      coverFit.oy * z + hi.ty, // top edge at the ty upper bound
    ];
    assert.ok(edges[0] >= 0 && edges[0] <= CBW, `right ${edges[0]} z=${z}`);
    assert.ok(edges[1] >= 0 && edges[1] <= CBW, `left ${edges[1]} z=${z}`);
    assert.ok(edges[2] >= 0 && edges[2] <= CBH, `bottom ${edges[2]} z=${z}`);
    assert.ok(edges[3] >= 0 && edges[3] <= CBH, `top ${edges[3]} z=${z}`);
  }
  // Every part of the map is reachable at every zoom: take any image point
  // (offset u of the drawn rect), clamp the drawn-left edge that would put
  // it at a stage edge into the bound, and the point must still land inside
  // the stage — the bound never strands the cropped overflow.
  for (const z of [0.5, 1, 2, 4, 8]) {
    const W = coverFit.w * z;
    const slackX = Math.min(0.25 * CBW, W / 2);
    for (const u of [0, W / 3, (2 * W) / 3, W]) {
      for (const t of [0, CBW]) {
        const want = Math.min(Math.max(t - u, slackX - W), CBW - slackX);
        const tx = want - coverFit.ox * z;
        const v = clampPan({ z, tx, ty: 0 }, CBW, CBH, coverFit);
        assert.equal(v.tx, tx, `legal tx unchanged z=${z} u=${u} t=${t}`);
        const pos = coverFit.ox * z + v.tx + u;
        assert.ok(pos >= 0 && pos <= CBW, `z=${z} u=${u} t=${t} pos=${pos}`);
      }
    }
  }
});

// The replay camera's pan bound (camPanBounds, clampCamCenter) is clampPan's rule on the
// centre: these pin the conversion, the drag stop, the wheel edge and the no-snap rule.
const camEdges = (ext, s, stage) => camPanBounds({ ext, s, stage });

test('camPanBounds is clampPan through the conversion at zooms 0.5, 1 and 8', () => {
  for (const [ext, stage] of [[1024, 800], [512, 1280]]) {
    for (const zoom of [0.5, 1, 8]) {
      const s = (Math.min(stage / ext, 1) || 1) * zoom; // a fit-relative scale, as the camera has
      const fit = { w: ext, h: ext, ox: 0, oy: 0 };
      const b = camEdges(ext, s, stage);
      const mid = (b.lo + b.hi) / 2; // inside: the old centre is not the one clamped
      for (const cx of [-5000, b.lo - 40, (b.lo + b.hi) / 2, b.hi + 40, 9000]) {
        const tx = stage / 2 - cx * s;
        const clamped = clampPan({ z: s, tx, ty: 0 }, stage, stage, fit).tx;
        const back = (stage / 2 - clamped) / s;
        assert.ok(Math.abs(clampCamCenter(cx, b, mid) - back) < 1e-9, `ext ${ext} stage ${stage} z ${zoom} cx ${cx}`);
      }
    }
  }
});

test('camPanBounds equals clampPan for a map smaller than the stage', () => {
  const ext = 300;
  const stage = 900;
  const s = 2; // the picture is 600 px: smaller than the stage
  const fit = { w: ext, h: ext, ox: 0, oy: 0 };
  const b = camEdges(ext, s, stage);
  for (const cx of [-1000, 0, 150, 1000]) {
    const tx = stage / 2 - cx * s;
    const back = (stage / 2 - clampPan({ z: s, tx, ty: 0 }, stage, stage, fit).tx) / s;
    assert.ok(Math.abs(clampCamCenter(cx, b, 0) - back) < 1e-9, `cx ${cx}`);
  }
});

test('a drag far in every direction stops at the bound', () => {
  const ext = 1024;
  const stage = 800;
  const s = 1.5;
  const bx = camEdges(ext, s, stage);
  const by = camEdges(ext, s, 600);
  // from inside, a huge drag either way lands on the edge and no further
  assert.equal(clampCamCenter(-1e7, bx, 512), bx.lo);
  assert.equal(clampCamCenter(1e7, bx, 512), bx.hi);
  assert.equal(clampCamCenter(-1e7, by, 512), by.lo);
  assert.equal(clampCamCenter(1e7, by, 512), by.hi);
  // the picture keeps its quarter of the stage on screen at the edge
  const slack = panSlack(stage, ext * s);
  assert.ok(Math.abs((ext - bx.hi) * s + stage / 2 - slack) < 1e-9);
});

test('wheel zoom-out at an edge: the centre is pulled back inside, not left past the bound', () => {
  const ext = 1024;
  const stage = 800;
  const sNew = 0.9; // zoomed out: the bound moves in
  const b = camEdges(ext, sNew, stage);
  const oldInside = b.hi - 1; // the view was inside at the old scale
  // the anchored centre after the zoom lands past the new bound
  assert.equal(clampCamCenter(b.hi + 300, b, oldInside), b.hi);
});

test('an outside view does not snap: a drag may only bring it nearer', () => {
  const ext = 1024;
  const stage = 800;
  const s = 4;
  const b = camEdges(ext, s, stage);
  const outside = b.lo - 200; // framed outside the bound (before this rule)
  assert.equal(clampCamCenter(outside, b, outside), outside, 'no move: no snap');
  assert.equal(clampCamCenter(outside + 50, b, outside), outside + 50, 'toward the bound: allowed');
  assert.equal(clampCamCenter(outside - 50, b, outside), outside, 'away from the bound: refused');
});

test('theatre mode insets move the bound with the visible band', () => {
  const ext = 1024;
  const stage = 1000;
  const s = 1;
  const plain = camPanBounds({ ext, s, stage });
  const insets = camPanBounds({ ext, s, stage, lead: 200, trail: 0 });
  // a left card covers 200 px: the picture's right edge must stay past it, so the centre's upper bound drops
  assert.ok(insets.hi < plain.hi, 'the picture stays right of the left card');
  const none = camPanBounds({ ext, s, stage, lead: 0, trail: 0 });
  assert.deepEqual(none, plain);
});
