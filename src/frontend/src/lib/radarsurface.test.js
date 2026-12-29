// Tile surfaces (components/radarsurface.js): the section of a layer, the visible
// window of a surface at several zooms, pans and pixel ratios, its alignment with the
// overlay's mapping, the fallback without tiles and the stale answers.
// Run: node --test src/lib/radarsurface.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  loadTileSet,
  invalidateTiles,
  isCurrentSet,
  setTileImageLoader,
  setTileCacheBytes,
  setCanvasFactory,
  DEFAULT_CACHE_BYTES,
  FRAME,
} from './components/radartiles.js';
import {
  tileSection,
  tileView,
  drawSurfaceTiles,
  loadSurfaceTiles,
  followSurfaceTiles,
  settleSurfaceTiles,
  fillNoPicture,
  NO_PICTURE_BACKDROP,
} from './components/radarsurface.js';

const realFetch = globalThis.fetch;
const BASE = '/api/mappack/de_nuke';
const TILE = 512;
const UPP = 0.35;
const BORDER_PX = 4; // the crop's transparent border (radartiles.js BORDER)
const SCALE = 8 * UPP; // level 3 is one frame px per tile: a 2 x 2 grid over the frame

function reset() {
  invalidateTiles();
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
  setTileImageLoader(() => new Promise(() => {}));
  setCanvasFactory((w, h) => {
    const ops = [];
    return { width: w, height: h, ops, getContext: () => ({ drawImage: (img, ...a) => ops.push(a) }) };
  });
}

function stubFetch(plan) {
  globalThis.fetch = async (url) => {
    const body = plan[String(url).split('?')[0]]; // the index URL's ?v= token is not in the plan
    if (body === undefined) return { ok: false, status: 404, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => body };
  };
}

function doc(levels, have = {}) {
  const list = [];
  for (let l = 0; l < levels; l++) list.push(have[l] || []);
  return { tile: TILE, upp: UPP, width: 13312, height: 13312, levels, have: list };
}

// Surface params for a backing store of bw x bh showing an image of W x H at zoom z
// with translation (tx, ty) in backing px: the drawImage mapping of the views.
function params({ bw = 1024, bh = 1024, W = FRAME, H = FRAME, z = 1, tx = 0, ty = 0 } = {}) {
  return { kx: (bw / W) * z, ky: (bh / H) * z, dx: tx, dy: ty, bw, bh, W, H, scale: SCALE };
}

test('tileSection: the layer id, and "default" without a layer', () => {
  assert.equal(tileSection({ id: 'lower' }), 'lower');
  assert.equal(tileSection({ id: 'default' }), 'default');
  assert.equal(tileSection({}), 'default');
  assert.equal(tileSection(null), 'default');
});

test('tileView at fit covers the whole frame', () => {
  const v = tileView(params());
  assert.deepEqual(v.src, { x: 0, y: 0, w: FRAME, h: FRAME });
  assert.equal(v.x, 0);
  assert.equal(v.w, 1024);
  assert.equal(v.dpr, 1);
  assert.equal(v.scale, SCALE);
});

test('tileView at zoom 4 panned so the window starts at frame px 500', () => {
  // Image px 500 is at backing px 0: dx = -500 * 4.
  const v = tileView(params({ z: 4, tx: -2000, ty: -2000 }));
  assert.deepEqual(v.src, { x: 500, y: 500, w: 256, h: 256 });
  assert.equal(v.x, 0);
  assert.equal(v.w, 1024);
});

test('tileView with a pan that leaves the frame edge in view shows the edge at its backing px', () => {
  const v = tileView(params({ z: 2, tx: 300 }));
  assert.equal(v.src.x, 0);
  assert.equal(v.x, 300);
  assert.equal(v.src.w, (1024 - 300) / 2);
  assert.equal(v.w, v.src.w * 2);
});

test('tileView with the frame fully off the backing store is null', () => {
  assert.equal(tileView(params({ z: 2, tx: -5000 })), null);
  assert.equal(tileView(params({ z: 2, tx: 5000 })), null);
});

test('tileView at a pixel ratio of 2 (a 2048 backing store over the frame) keeps the window in backing px', () => {
  const v = tileView(params({ bw: 2048, bh: 2048 }));
  assert.deepEqual(v.src, { x: 0, y: 0, w: FRAME, h: FRAME });
  assert.equal(v.w, 2048);
  assert.equal(v.h, 2048);
});

test('tileView rejects a surface without a size or scale', () => {
  assert.equal(tileView({ ...params(), scale: 0 }), null);
  assert.equal(tileView({ ...params(), bw: 0 }), null);
});

// The tiles drawn land on the overlay's mapping: a tile edge at frame px k*512 is at
// backing px dx + k*512*kx (within one device px, the tile edges being snapped).
// Every level of the pyramid over the frame: level L has 16 / 2^L tiles per side
// (a 512 px tile is 64 * 2^L frame px at this scale).
function fullHave() {
  const have = {};
  for (let l = 0; l < 7; l++) {
    const n = Math.max(1, Math.ceil(16 / 2 ** l));
    have[l] = [];
    for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) have[l].push(`${x}_${y}`);
  }
  return have;
}

// The drawn picture lands on the overlay's mapping: a frame px of the map is at backing px
// dx + (f - src.x) * sx (the overlay's rule), at every zoom, pan and pixel ratio (error 1e-6).
test('the drawn picture sits on the overlay mapping at several zooms, pans and ratios', async () => {
  const cases = [
    params({ z: 1 }),
    params({ z: 2.5, tx: -333.4, ty: -120.2 }),
    params({ z: 4, tx: -1900.7, ty: -1500.1, bw: 1300, bh: 1100 }),
    params({ z: 1.37, tx: 40.6, ty: 10.3, bw: 2048, bh: 2048 }),
  ];
  const { loadTileSet, neededReady, tileLevel } = await import('./components/radartiles.js');
  for (const p of cases) {
    reset();
    setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
    stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, fullHave()) });
    const set = await loadTileSet(BASE, 'default');
    const v = tileView({ ...p, holder: {} });
    await neededReady(set, v);
    const calls = [];
    const ctx = { drawImage: (img, sx, sy, sw, sh, dx, dy, dw, dh) => calls.push({ sx, sw, dx, dw }) };
    drawSurfaceTiles(ctx, set, { ...p, holder: v.holder });
    assert.equal(calls.length, 1, `one picture for ${JSON.stringify(p)}`);
    const { sx, sw, dx, dw } = calls[0];
    const F = (2 ** tileLevel(set, v) * UPP) / SCALE; // frame px per level px
    const sxr = v.w / v.src.w; // view px per frame px
    for (let k = 0; k <= 10; k++) {
      const f = v.src.x + (k / 10) * v.src.w;
      const lx = f / F + BORDER_PX; // canvas px (the crop starts at tile 0_0)
      const mapped = dx + ((lx - sx) * dw) / sw;
      const overlay = v.x + (f - v.src.x) * sxr;
      assert.ok(Math.abs(mapped - overlay) <= 1e-6, `frame px ${f}: ${mapped} vs ${overlay}`);
    }
  }
  globalThis.fetch = realFetch;
});

test('no tiles: loadSurfaceTiles resolves null, the one answer for a map with no picture', async () => {
  reset();
  stubFetch({});
  assert.equal(await loadSurfaceTiles(BASE, 'default', () => params()), null);
  globalThis.fetch = realFetch;
});

test('a map whose tiles failed (tiles.unavailable: the folder is gone) has no picture too', async () => {
  reset();
  // The index is missing (a 404), the state a failed tile job leaves behind.
  stubFetch({ [`${BASE}/tiles/lower/index.json`]: { tile: TILE, upp: UPP, levels: 1, have: [[]] } });
  assert.equal(await loadSurfaceTiles(BASE, 'default', () => params()), null);
  globalThis.fetch = realFetch;
});

test('fillNoPicture paints the stage backdrop in the rect and leaves the context state as it was', () => {
  const ops = [];
  const ctx = {
    fillStyle: '#123456',
    save() {
      ops.push(['save', this.fillStyle]);
    },
    restore() {
      ops.push(['restore']);
      this.fillStyle = '#123456';
    },
    fillRect(x, y, w, h) {
      ops.push(['fillRect', this.fillStyle, x, y, w, h]);
    },
  };
  fillNoPicture(ctx, 10, 20, 300, 200);
  assert.deepEqual(ops, [
    ['save', '#123456'],
    ['fillRect', NO_PICTURE_BACKDROP, 10, 20, 300, 200],
    ['restore'],
  ]);
  assert.equal(ctx.fillStyle, '#123456', 'the caller’s fill style is restored');
});

test('loadSurfaceTiles waits for the visible tiles, and a tile failure does not hold it', async () => {
  reset();
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  setTileImageLoader(() => Promise.reject(new Error('gone')));
  const set = await loadSurfaceTiles(BASE, 'default', () => params());
  assert.ok(set);
  globalThis.fetch = realFetch;
});

test('a set from before invalidateTiles draws nothing', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const set = await loadSurfaceTiles(BASE, 'default', () => params());
  invalidateTiles();
  const calls = [];
  const ctx = { drawImage: () => calls.push(1) };
  assert.equal(drawSurfaceTiles(ctx, set, params()), false);
  assert.equal(calls.length, 0);
  globalThis.fetch = realFetch;
});

test.after(() => {
  globalThis.fetch = realFetch;
  reset();
});

// The Save settle: the paint runs after the late tile decoded, so the saved picture has it.
test('settleSurfaceTiles resolves only after a paint with the late tile', async () => {
  reset();
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  const held = new Map();
  setTileImageLoader((url) => new Promise((res) => held.set(url.split('?')[0], () => res({ url, width: TILE, height: TILE }))));
  const set = await loadTileSet(BASE, 'default');
  const drawn = [];
  const ctx = { calls: [], drawImage(img) { this.calls.push(img); } };
  let settled = false;
  const done = settleSurfaceTiles(set, () => params(), () => {
    drawn.push(drawSurfaceTiles(ctx, set, params()));
  }).then(() => {
    settled = true;
  });
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(settled, false);
  held.get(`${BASE}/tiles/default/3/0_0.webp`)();
  await done;
  assert.equal(drawn.length, 1, 'one paint, after the tile decoded');
  assert.equal(ctx.calls.length, 1, 'the paint draws the level picture once');
  assert.equal(ctx.calls[0].ops.length, 1, 'the picture holds the late tile');
  globalThis.fetch = realFetch;
});

test('settleSurfaceTiles checks the painted view: a pan to a level not yet assembled is waited for again', async () => {
  reset();
  // Levels 2 and 3 both have 2 x 2 tiles; their loads are held until the test releases them.
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 2: ['0_0', '1_0', '0_1', '1_1'], 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const held = new Map();
  setTileImageLoader((url) => new Promise((res) => held.set(url.split('?')[0], () => res({ url, width: TILE, height: TILE }))));
  const set = await loadTileSet(BASE, 'default');
  let zoom = 2; // level 3 at first (a 512 window at zoom 2)
  const paramsOf = () => params({ bw: 512, bh: 512, z: zoom });
  const ctx = { calls: 0, drawImage() { this.calls++; } };
  let passes = 0;
  const done = settleSurfaceTiles(set, paramsOf, () => {
    passes += 1;
    drawSurfaceTiles(ctx, set, paramsOf());
    if (passes === 1) zoom = 4; // the view moves to level 2, not assembled yet
  });
  let settled = false;
  done.then(() => {
    settled = true;
  });
  for (let i = 0; i < 10 && !settled; i++) {
    for (const [, go] of [...held]) go();
    held.clear();
    await new Promise((r) => setTimeout(r, 0));
  }
  await done;
  assert.equal(settled, true);
  assert.ok(passes >= 2, 'the moved view was waited for and painted again');
  globalThis.fetch = realFetch;
});

// followSurfaceTiles: a held set that an invalidation made stale is read again and handed back
// (put), and the picture draws again; a view that moved on, or one that unmounted, gets nothing.
const settle = () => new Promise((r) => setTimeout(r, 20));

test('followSurfaceTiles: a stale held set is read again and draws after an invalidation', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  let held = await loadSurfaceTiles(BASE, 'default', () => params());
  const puts = [];
  const off = followSurfaceTiles(() => held, (next) => { puts.push(next); held = next; }, () => loadSurfaceTiles(BASE, 'default', () => params()));
  invalidateTiles();
  await settle();
  assert.equal(puts.length, 1);
  assert.ok(held && isCurrentSet(held), 'the swapped-in set is current');
  const calls = [];
  assert.equal(drawSurfaceTiles({ drawImage: () => calls.push(1) }, held, params()), true);
  assert.ok(calls.length > 0);
  off();
  globalThis.fetch = realFetch;
});

test('followSurfaceTiles: a map without any picture answers null', async () => {
  reset();
  stubFetch({});
  let held = await loadSurfaceTiles(BASE, 'default', () => params());
  assert.equal(held, null);
  // a held set of the same map that has since lost its index (a null answer is cached per URL: read again)
  invalidateTiles();
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  held = await loadTileSet(BASE, 'default');
  const puts = [];
  const off = followSurfaceTiles(() => held, (next) => puts.push(next), () => loadSurfaceTiles(BASE, 'default', () => params()));
  stubFetch({});
  invalidateTiles();
  await settle();
  assert.deepEqual(puts, [null]);
  off();
  globalThis.fetch = realFetch;
});

test('followSurfaceTiles: two quick switches end on the current set; unmount stops the answers', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  let held = await loadSurfaceTiles(BASE, 'default', () => params());
  const puts = [];
  const off = followSurfaceTiles(() => held, (next) => { puts.push(next); held = next; }, () => loadSurfaceTiles(BASE, 'default', () => params()));
  invalidateTiles();
  invalidateTiles();
  await settle();
  assert.ok(held && isCurrentSet(held));
  off();
  const before = puts.length;
  invalidateTiles();
  await settle();
  assert.equal(puts.length, before, 'an unmounted view takes no answer');
  globalThis.fetch = realFetch;
});

test('followSurfaceTiles: an answer for a set the view has moved on from is dropped', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  let held = await loadSurfaceTiles(BASE, 'default', () => params());
  const puts = [];
  const off = followSurfaceTiles(() => held, (next) => puts.push(next), () => loadSurfaceTiles(BASE, 'default', () => params()));
  invalidateTiles();
  held = undefined; // the view's own effect cleared the set (another map): no answer lands
  await settle();
  assert.deepEqual(puts, []);
  off();
  globalThis.fetch = realFetch;
});

// Edge cases of the held set: a load that an invalidation overtakes, a view holding no picture
// while its own source has one, and a failed reload that the next change tries again.
test('loadSurfaceTiles: an invalidation during the first load does not hand out a stale set', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const pending = loadSurfaceTiles(BASE, 'default', () => params());
  invalidateTiles(); // no further tile change will follow this one
  const set = await pending;
  assert.ok(set && isCurrentSet(set), 'the answer is the current set, not a stale one');
  const calls = [];
  assert.equal(drawSurfaceTiles({ drawImage: () => calls.push(1) }, set, params()), true);
  globalThis.fetch = realFetch;
});

test('followSurfaceTiles: a view with no picture reloads from its own source when a change comes', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  const OTHER = '/api/mappack/de_other';
  stubFetch({ [`${OTHER}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  let held = null; // the view's own source had no picture when it loaded
  const puts = [];
  const off = followSurfaceTiles(
    () => held,
    (next) => { puts.push(next); held = next; },
    () => loadSurfaceTiles(OTHER, 'default', () => params()),
  );
  invalidateTiles();
  await settle();
  assert.ok(held && isCurrentSet(held), 'the view picked up its picture');
  assert.equal(held.base, OTHER);
  off();
  globalThis.fetch = realFetch;
});

test('followSurfaceTiles: a failed reload puts null, and the next change tries again', async () => {
  reset();
  setTileImageLoader((url) => Promise.resolve({ url, width: TILE, height: TILE }));
  stubFetch({ [`${BASE}/tiles/default/index.json`]: doc(7, { 3: ['0_0'] }) });
  let held = await loadSurfaceTiles(BASE, 'default', () => params());
  let calls = 0;
  const off = followSurfaceTiles(
    () => held,
    (next) => { held = next; },
    () => {
      calls++;
      if (calls === 1) return Promise.reject(new Error('network'));
      return loadSurfaceTiles(BASE, 'default', () => params());
    },
  );
  invalidateTiles();
  await settle();
  assert.equal(held, null, 'the failed reload leaves no picture');
  invalidateTiles();
  await settle();
  assert.equal(calls, 2, 'the next change asked again');
  assert.ok(held && isCurrentSet(held));
  off();
  globalThis.fetch = realFetch;
});
