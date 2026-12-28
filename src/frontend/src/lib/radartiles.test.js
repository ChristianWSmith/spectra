// Radar tile reader (components/radartiles.js): level choice, the layers rule between levels (a coarse
// tile holds until its wanted group is ready; a fine tile holds until its coarse one is decoded), the visible tile
// range at the borders, the coarser fallback, no seams between neighbours,
// the LRU cap with pinning, neededReady, invalidation and the 404 answer.
// Run: node --test src/lib/radartiles.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  loadTileSet,
  drawTiles,
  neededReady,
  exactTilesReady,
  forgetFailedTiles,
  releaseTiles,
  tileLevel,
  onTilesChanged,
  invalidateTiles,
  setTileImageLoader,
  setTileCacheBytes,
  DEFAULT_CACHE_BYTES,
  cacheStats,
} from './components/radartiles.js';

const realFetch = globalThis.fetch;
const BASE = '/api/mappack/de_dust2';
const INDEX = `${BASE}/tiles/default/index.json`;
const UPP = 0.35;
const TILE = 512;
const TILE_BYTES = TILE * TILE * 4;

const tick = () => new Promise((r) => setTimeout(r, 0));

// A document with `levels` levels; `have` maps a level to its tile keys.
function doc(levels, have = {}) {
  const list = [];
  for (let l = 0; l < levels; l++) list.push(have[l] || []);
  return { tile: TILE, upp: UPP, width: 13312, height: 13312, levels, have: list };
}

// Serve index.json documents by URL, counting the reads; unknown URLs are 404.
function stubFetch(plan) {
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(String(url));
    // The URL carries the set's token (?v=), which the plan does not name.
    const body = plan[String(url).split('?')[0]];
    if (body === undefined) return { ok: false, status: 404, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => body };
  };
  return calls;
}

// A loader that answers at once for the URLs in `ready` and holds the others
// until release(url) is called. Every requested URL is recorded.
function fakeLoader(ready = []) {
  const requested = [];
  const held = new Map();
  const readySet = new Set(ready);
  // Tile URLs carry the set's token (?v=); the fixtures name the bare path.
  const bareOf = (u) => String(u).split('?')[0];
  setTileImageLoader((rawUrl) => {
    const url = bareOf(rawUrl);
    requested.push(url);
    const img = { url, width: TILE, height: TILE };
    if (readySet.has(url)) return Promise.resolve(img);
    return new Promise((res) => held.set(url, () => res(img)));
  });
  return {
    requested,
    release(url) {
      const go = held.get(url);
      assert.ok(go, `no pending load for ${url}`);
      held.delete(url);
      go();
    },
    pending: () => [...held.keys()],
  };
}

function ctxStub() {
  return {
    calls: [],
    drawImage(img, ...args) {
      this.calls.push({ url: img.url, args });
    },
  };
}

// The 1024 frame at scale 2.8 world units per frame px: level 3 (8 px of
// level 0 per level-3 px) is exactly one frame px per 512-px tile, so the
// full frame is a 2 x 2 grid of level-3 tiles.
const SCALE = 8 * UPP;
const FULL = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: SCALE };

function tileUrl(level, key) {
  return `${BASE}/tiles/default/${level}/${key}.webp`;
}

function reset() {
  invalidateTiles();
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
  // Until a test installs its own loader, nothing ever decodes.
  setTileImageLoader(() => new Promise(() => {}));
}

test('tileLevel: the coarsest level no larger than the device pixels', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7) });
  const set = await loadTileSet(BASE, 'default');
  // The full frame at dpr 1: level 3 (level px = 2.8 / 8 ... = device px).
  assert.equal(tileLevel(set, FULL), 3);
  // Same frame at dpr 2 (2048 device px): one level finer per doubling.
  assert.equal(tileLevel(set, { ...FULL, w: 1024, h: 1024, dpr: 2 }), 2);
  // Zoomed out to half size (512 device px for 1024 frame px): one coarser.
  assert.equal(tileLevel(set, { ...FULL, w: 512, h: 512 }), 4);
  // Zoomed in far past level 0: the finest level.
  assert.equal(tileLevel(set, { ...FULL, w: 40960, h: 40960 }), 0);
  // Tiny: clamped to the coarsest level the pyramid has.
  assert.equal(tileLevel(set, { ...FULL, w: 0.01, h: 0.01 }), 6);
});

test('drawTiles draws only the tiles that touch the visible part', async () => {
  reset();
  const have = {};
  // A 4 x 4 grid at level 3, all present.
  have[3] = [];
  for (let y = 0; y < 4; y++) for (let x = 0; x < 4; x++) have[3].push(`${x}_${y}`);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  const ld = fakeLoader(have[3].map((k) => tileUrl(3, k)));
  drawTiles(ctxStub(), set, FULL);
  await tick();
  const ctx = ctxStub();
  drawTiles(ctx, set, FULL);
  const drawn = ctx.calls.map((c) => c.url).sort();
  // The frame covers tiles 0..1 in each axis; tiles 2 and 3 stay off the canvas.
  assert.deepEqual(drawn, [tileUrl(3, '0_0'), tileUrl(3, '0_1'), tileUrl(3, '1_0'), tileUrl(3, '1_1')].sort());
  assert.ok(ld.requested.length >= 4);
});

test('a view panned to a tile edge draws the tiles on both sides, and no others', async () => {
  reset();
  const have = { 3: ['1_0', '2_0', '3_0'] };
  fakeLoader([tileUrl(3, '1_0'), tileUrl(3, '2_0'), tileUrl(3, '3_0')]);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  // Frame x 1000..1100 spans tile 1 (512..1024) and tile 2 (1024..1536);
  // tile 3 starts at 1536 and stays off the canvas.
  const view = { ...FULL, src: { x: 1000, y: 0, w: 100, h: 100 }, w: 100, h: 100 };
  const ctx = ctxStub();
  drawTiles(ctx, set, view);
  await tick();
  ctx.calls.length = 0;
  drawTiles(ctx, set, view);
  const urls = [...new Set(ctx.calls.map((c) => c.url))].sort();
  assert.deepEqual(urls, [tileUrl(3, '1_0'), tileUrl(3, '2_0')].sort());
});

test('no seams: neighbouring tiles share one device edge', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1', '1_1'] };
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  fakeLoader(have[3].map((k) => tileUrl(3, k)));
  // A fractional frame scale: the tile edges fall on non-integer device px.
  const view = { x: 10.3, y: 0, w: 1000.7, h: 1000.7, dpr: 1, scale: SCALE * 1.37 };
  const ctx = ctxStub();
  drawTiles(ctx, set, view);
  await tick();
  ctx.calls.length = 0;
  drawTiles(ctx, set, view);
  assert.equal(ctx.calls.length, 4);
  const byUrl = new Map(ctx.calls.map((c) => [c.url, c.args]));
  // drawImage args: source (sx, sy, sw, sh), then destination (dx, dy, dw, dh).
  const left = byUrl.get(tileUrl(3, '0_0')).slice(4);
  const right = byUrl.get(tileUrl(3, '1_0')).slice(4);
  const below = byUrl.get(tileUrl(3, '0_1')).slice(4);
  // Left tile's right edge is the right tile's left edge, to the px.
  assert.equal(left[0] + left[2], right[0]);
  assert.equal(left[1] + left[3], below[1]);
  // Whole device px, and the two edges on each side are exact.
  for (const v of [left[0], left[2], right[0], below[1]]) assert.equal(v, Math.round(v));
});

test('a tile still loading draws the nearest coarser decoded tile', async () => {
  reset();
  // Level 5 is one of the two coarsest levels: it loads with the set.
  const have = { 3: ['0_0', '1_0'], 5: ['0_0'] };
  const ld = fakeLoader([tileUrl(5, '0_0')]);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  await tick();
  assert.ok(ld.requested.includes(tileUrl(5, '0_0')));
  const ctx = ctxStub();
  drawTiles(ctx, set, FULL);
  // Level 3 tiles are still loading: each shows its quarter of the level-5 tile
  // (level-3 tile 1_0 sits in the second quarter, sx 128).
  const calls = ctx.calls.filter((c) => c.url === tileUrl(5, '0_0'));
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[0].args.slice(0, 4), [0, 0, 128, 128]);
  assert.deepEqual(calls[1].args.slice(0, 4), [128, 0, 128, 128]);
  // The level-3 tile itself was requested (the view asked for it).
  assert.ok(ld.requested.includes(tileUrl(3, '0_0')));
});

test('an absent tile is transparent: no fallback is drawn for it', async () => {
  reset();
  const have = { 3: ['1_1'], 5: ['0_0'] };
  fakeLoader([tileUrl(5, '0_0')]);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  await tick();
  const ctx = ctxStub();
  drawTiles(ctx, set, FULL);
  // Tile 0_0 is absent at level 3: nothing is drawn over its place (0, 0).
  assert.equal(ctx.calls.length, 1);
  assert.deepEqual(ctx.calls[0].args.slice(4, 6), [512, 512]);
});

test('neededReady resolves once the exact tiles are decoded, and the draw then uses them', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1', '1_1'], 5: ['0_0'] };
  const ld = fakeLoader([tileUrl(5, '0_0')]);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  let done = false;
  const ready = neededReady(set, FULL).then(() => {
    done = true;
  });
  await tick();
  assert.equal(done, false);
  for (const k of ['0_0', '1_0', '0_1']) ld.release(tileUrl(3, k));
  await tick();
  assert.equal(done, false);
  ld.release(tileUrl(3, '1_1'));
  await ready;
  assert.equal(done, true);
  // The frame now draws exactly the four level-3 tiles, no fallback.
  const ctx = ctxStub();
  drawTiles(ctx, set, FULL);
  assert.equal(ctx.calls.length, 4);
  assert.ok(ctx.calls.every((c) => c.url.includes('/3/')));
});

test('neededReady of a view with no tiles resolves at once', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7, {}) });
  const set = await loadTileSet(BASE, 'default');
  await neededReady(set, FULL);
});

test('a failed tile does not hold neededReady', async () => {
  reset();
  const have = { 3: ['0_0'] };
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  setTileImageLoader(() => Promise.reject(new Error('network')));
  await neededReady(set, FULL);
  assert.equal(cacheStats().tiles, 0);
});

test('the LRU cap evicts the oldest unpinned tiles and keeps the pinned ones', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1', '1_1', '2_0'] };
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  fakeLoader(have[3].map((k) => tileUrl(3, k)));
  setTileCacheBytes(TILE_BYTES + TILE_BYTES / 2); // one tile and a half
  // Four tiles decoded and pinned by the draw: the cap is exceeded, none evicted.
  drawTiles(ctxStub(), set, FULL);
  await tick();
  assert.equal(cacheStats().tiles, 4);
  // A draw that uses no tile releases the pins.
  drawTiles(ctxStub(), set, { ...FULL, src: { x: 5000, y: 0, w: 10, h: 10 } });
  // The next tile (2_0) arrives and is pinned by its draw: everything else goes.
  drawTiles(ctxStub(), set, { ...FULL, src: { x: 1024, y: 0, w: 512, h: 512 }, w: 512, h: 512 });
  await tick();
  assert.equal(cacheStats().tiles, 1);
  assert.ok(cacheStats().bytes <= TILE_BYTES * 2);
});

test('coarsest levels are kept: eviction skips them', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '2_0'], 5: ['0_0'] };
  fakeLoader([tileUrl(5, '0_0'), tileUrl(3, '0_0'), tileUrl(3, '1_0'), tileUrl(3, '2_0')]);
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  await tick();
  setTileCacheBytes(1);
  // Tile 2_0 is drawn (pinned) and decoded; the kept level-5 tile stays beside it.
  drawTiles(ctxStub(), set, { ...FULL, src: { x: 1024, y: 0, w: 512, h: 512 }, w: 512, h: 512 });
  await tick();
  assert.equal(cacheStats().tiles, 2);
  // Drawing 0_0 instead unpins 2_0; its arrival evicts 2_0 and keeps level 5.
  drawTiles(ctxStub(), set, { ...FULL, src: { x: 0, y: 0, w: 512, h: 512 }, w: 512, h: 512 });
  await tick();
  assert.equal(cacheStats().tiles, 2);
  assert.equal(cacheStats().bytes, 2 * TILE_BYTES);
});

test('onTilesChanged is told once per batch of arrivals', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1'] };
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  const ld = fakeLoader();
  let calls = 0;
  const off = onTilesChanged(() => {
    calls++;
  });
  drawTiles(ctxStub(), set, FULL);
  for (const k of ['0_0', '1_0', '0_1']) ld.release(tileUrl(3, k));
  // The notice is a timer of its own, queued after the arrivals: wait past it.
  await tick();
  await tick();
  assert.equal(calls, 1);
  off();
  drawTiles(ctxStub(), set, FULL);
});

test('a missing index.json is null, and the answer is cached', async () => {
  reset();
  const calls = stubFetch({});
  assert.equal(await loadTileSet(BASE, 'default'), null);
  assert.equal(await loadTileSet(BASE, 'default'), null);
  assert.equal(calls.length, 1);
});

test('a malformed index.json is null', async () => {
  reset();
  stubFetch({ [INDEX]: { tile: 0, upp: UPP, levels: 7 } });
  assert.equal(await loadTileSet(BASE, 'default'), null);
});

test('loadTileSet is cached per URL until invalidateTiles', async () => {
  reset();
  const calls = stubFetch({ [INDEX]: doc(7) });
  const a = await loadTileSet(BASE, 'default');
  const b = await loadTileSet(BASE, 'default');
  assert.equal(a, b);
  assert.equal(calls.length, 1);
  invalidateTiles();
  const c = await loadTileSet(BASE, 'default');
  assert.notEqual(c, a);
  assert.equal(calls.length, 2);
});

test('invalidateTiles drops the decoded tiles', async () => {
  reset();
  const have = { 3: ['0_0'] };
  stubFetch({ [INDEX]: doc(7, have) });
  const set = await loadTileSet(BASE, 'default');
  fakeLoader([tileUrl(3, '0_0')]);
  drawTiles(ctxStub(), set, FULL);
  await tick();
  assert.equal(cacheStats().tiles, 1);
  invalidateTiles();
  assert.equal(cacheStats().tiles, 0);
  assert.equal(cacheStats().bytes, 0);
});

test('tiles awaited by neededReady survive other arrivals until they are drawn', async () => {
  reset();
  const upper = `${BASE}/tiles/upper/index.json`;
  const ld = fakeLoader([tileUrl(3, '0_0'), tileUrl(3, '1_0')]);
  stubFetch({
    [INDEX]: doc(7, { 3: ['0_0', '1_0'] }),
    [upper]: doc(7, { 3: ['0_0'] }),
  });
  const a = await loadTileSet(BASE, 'default');
  const b = await loadTileSet(BASE, 'upper');
  // One tile of room: the other section's arrival would evict unpinned tiles.
  setTileCacheBytes(TILE_BYTES + 1);
  await neededReady(a, FULL);
  const other = `${BASE}/tiles/upper/3/0_0.webp`;
  const pending = neededReady(b, FULL);
  ld.release(other);
  await pending;
  const ctx = ctxStub();
  drawTiles(ctx, a, FULL);
  assert.deepEqual(
    ctx.calls.map((c) => c.url).sort(),
    [tileUrl(3, '0_0'), tileUrl(3, '1_0')].sort(),
  );
});

test('a set from before invalidateTiles has no effect on pins', async () => {
  reset();
  const all = [tileUrl(3, '0_0'), tileUrl(3, '1_0'), tileUrl(3, '0_1'), tileUrl(3, '1_1')];
  const ld = fakeLoader(all);
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const old = await loadTileSet(BASE, 'default');
  await neededReady(old, FULL);
  drawTiles(ctxStub(), old, FULL);
  invalidateTiles();
  const fresh = await loadTileSet(BASE, 'default');
  await neededReady(fresh, FULL);
  drawTiles(ctxStub(), fresh, FULL);
  // The stale set's next draw must not release the fresh set's pins: with one tile
  // of room, the four pinned tiles survive the eviction and need no new load.
  drawTiles(ctxStub(), old, FULL);
  setTileCacheBytes(TILE_BYTES);
  const before = ld.requested.length;
  const ctx = ctxStub();
  drawTiles(ctx, fresh, FULL);
  assert.equal(ld.requested.length, before);
  assert.equal(ctx.calls.length, 4);
});

test('pins are per holder: one view never releases another view on the same set', async () => {
  reset();
  const all = [tileUrl(3, '0_0'), tileUrl(3, '1_0'), tileUrl(3, '0_1'), tileUrl(3, '1_1')];
  fakeLoader(all);
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const set = await loadTileSet(BASE, 'default');
  const a = { ...FULL, holder: {} };
  const b = { ...FULL, holder: {} };
  await neededReady(set, a);
  drawTiles(ctxStub(), set, a);
  drawTiles(ctxStub(), set, b);
  // B narrows to the top-left tile; A still holds all four.
  drawTiles(ctxStub(), set, { x: 0, y: 0, w: 512, h: 512, dpr: 1, scale: SCALE, src: { x: 0, y: 0, w: 512, h: 512 }, holder: b });
  setTileCacheBytes(TILE_BYTES);
  const ctx = ctxStub();
  drawTiles(ctx, set, a);
  assert.equal(ctx.calls.length, 4);
});

test('releaseTiles: a holder that stops drawing lets its tiles be evicted', async () => {
  reset();
  const all = [tileUrl(3, '0_0'), tileUrl(3, '1_0')];
  fakeLoader(all);
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0'] }) });
  const set = await loadTileSet(BASE, 'default');
  const h = {};
  const v = { x: 0, y: 0, w: 1024, h: 512, dpr: 1, scale: SCALE, src: { x: 0, y: 0, w: 1024, h: 512 }, holder: h };
  await neededReady(set, v);
  drawTiles(ctxStub(), set, v);
  releaseTiles(set, h);
  // Nothing pins the two tiles now, so the cap (one tile) evicts one of them at once.
  setTileCacheBytes(TILE_BYTES);
  assert.ok(cacheStats().tiles <= 1, `evicted down to the cap, ${cacheStats().tiles} left`);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

test.after(() => {
  globalThis.fetch = realFetch;
  reset();
});

test('an index that is not JSON answers null, not an error', async () => {
  const prev = globalThis.fetch;
  globalThis.fetch = async () => ({ ok: true, status: 200, json: async () => JSON.parse('<!doctype html>') });
  try {
    invalidateTiles();
    assert.equal(await loadTileSet('/maps/de_none', 'default'), null);
  } finally {
    globalThis.fetch = prev;
    invalidateTiles();
  }
});

// The draw calls view.exact made before the layers rule (recorded at c17a981f).
const EXACT_EXPECTED = [[["/api/mappack/de_dust2/tiles/default/3/0_0.webp",0,0,512,512,0,0,512,512],["/api/mappack/de_dust2/tiles/default/3/1_0.webp",0,0,512,512,512,0,512,512],["/api/mappack/de_dust2/tiles/default/3/0_1.webp",0,0,512,512,0,512,512,512]],[["/api/mappack/de_dust2/tiles/default/3/0_0.webp",0,0,512,512,10,0,365,365],["/api/mappack/de_dust2/tiles/default/3/1_0.webp",0,0,512,512,375,0,365,365],["/api/mappack/de_dust2/tiles/default/3/0_1.webp",0,0,512,512,10,365,365,365]],[["/api/mappack/de_dust2/tiles/default/3/1_0.webp",0,0,512,512,-488,0,512,512]],[]];

// ---- Layers between levels (see the Drawing note in radartiles.js) ----
// A view that draws the whole 1024 frame at level L: scale 2^L * upp, so a level-L
// tile is 512 frame px and the frame is a 2 x 2 grid of wanted tiles at any level.
function viewAt(L, extra = {}) {
  return { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: 2 ** L * UPP, ...extra };
}

// Shorthand: a fake loader whose loads the test finishes one by one, plus the set.
async function levelSet(have, ready = []) {
  const list = [];
  for (let l = 0; l < 7; l++) list.push(have[l] || []);
  stubFetch({ [INDEX]: { tile: TILE, upp: UPP, width: 13312, height: 13312, levels: 7, have: list } });
  const ld = fakeLoader(ready.map((k) => tileUrl(k[0], k[1])));
  const set = await loadTileSet(BASE, 'default');
  await tick();
  return { set, ld };
}

const urlsOf = (ctx) => ctx.calls.map((c) => c.url.split('?')[0].split('/tiles/default/')[1]);

// The device rects drawn: [x0, y0, x1, y1] per call (drawImage's destination).
function rectsOf(ctx) {
  return ctx.calls.map((c) => {
    const [dx, dy, dw, dh] = c.args.slice(4);
    return [dx, dy, dx + dw, dy + dh];
  });
}

function overlaps(a, b) {
  return a[0] < b[2] - 1e-9 && b[0] < a[2] - 1e-9 && a[1] < b[3] - 1e-9 && b[1] < a[3] - 1e-9;
}

test('zoom in: a coarse tile stays until all 4 wanted tiles are decoded, then switches at once', async () => {
  reset();
  const { set, ld } = await levelSet(
    { 4: ['0_0'], 3: ['0_0', '1_0', '0_1', '1_1'] },
    [[4, '0_0'], [3, '0_0'], [3, '1_0'], [3, '0_1']],
  );
  const ctx0 = ctxStub();
  drawTiles(ctx0, set, viewAt(4));
  await tick();
  drawTiles(ctxStub(), set, viewAt(4)); // the frame now shows 4/0_0
  const ctx1 = ctxStub();
  drawTiles(ctx1, set, viewAt(3));
  // Three of four are ready: all four areas still show the level-4 tile (one source each).
  assert.deepEqual(new Set(urlsOf(ctx1)), new Set(['4/0_0.webp']));
  assert.equal(ctx1.calls.length, 4);
  ld.release(tileUrl(3, '1_1'));
  await tick();
  const ctx2 = ctxStub();
  drawTiles(ctx2, set, viewAt(3));
  assert.equal(ctx2.calls.length, 4);
  assert.ok(urlsOf(ctx2).every((u) => u.startsWith('3/')), urlsOf(ctx2).join(' '));
});

test('zoom in over two levels: the coarse tile holds until the whole group is decoded', async () => {
  reset();
  const { set, ld } = await levelSet(
    { 5: ['0_0'], 3: ['0_0', '1_0', '0_1', '1_1'] },
    [[5, '0_0'], [3, '0_0'], [3, '1_0'], [3, '0_1']],
  );
  drawTiles(ctxStub(), set, viewAt(5));
  await tick();
  drawTiles(ctxStub(), set, viewAt(5));
  const held = ctxStub();
  drawTiles(held, set, viewAt(3));
  assert.ok(urlsOf(held).every((u) => u === '5/0_0.webp'), urlsOf(held).join(' '));
  ld.release(tileUrl(3, '1_1'));
  await tick();
  const sharp = ctxStub();
  drawTiles(sharp, set, viewAt(3));
  assert.ok(urlsOf(sharp).every((u) => u.startsWith('3/')));
});

test('zoom out: the finer tiles on screen stay until the coarse tile is decoded, then it replaces them', async () => {
  reset();
  // Zoom out from level 3 to 5: the frame's visible part is a quarter of tile (5, 0, 0).
  const { set, ld } = await levelSet(
    { 3: ['0_0', '1_0', '0_1', '1_1'], 5: ['0_0', '1_0', '0_1', '1_1'] },
    [[3, '0_0'], [3, '1_0'], [3, '0_1'], [3, '1_1']],
  );
  drawTiles(ctxStub(), set, viewAt(3));
  await tick();
  drawTiles(ctxStub(), set, viewAt(3));
  const waiting = ctxStub();
  drawTiles(waiting, set, viewAt(5));
  assert.ok(waiting.calls.length > 0);
  assert.ok(urlsOf(waiting).every((u) => u.startsWith('3/')), urlsOf(waiting).join(' '));
  ld.release(tileUrl(5, '0_0'));
  await tick();
  const coarse = ctxStub();
  drawTiles(coarse, set, viewAt(5));
  assert.ok(urlsOf(coarse).some((u) => u === '5/0_0.webp'));
  assert.ok(!urlsOf(coarse).some((u) => u.startsWith('3/')));
});

test('zoom out where the finer tiles cover only part: the rest comes from the nearest coarser tile, no overlap', async () => {
  reset();
  const all = ['0_0', '1_0', '0_1', '1_1'];
  const have = { 3: all, 4: all, 5: all, 6: ['0_0'] };
  const { set, ld } = await levelSet(have, [[3, '0_0'], [3, '1_0'], [3, '0_1'], [3, '1_1'], [6, '0_0']]);
  drawTiles(ctxStub(), set, viewAt(3));
  await tick();
  drawTiles(ctxStub(), set, viewAt(3));
  const ctx = ctxStub();
  drawTiles(ctx, set, viewAt(5));
  const rects = rectsOf(ctx);
  // The level-5 tile 0_0 is covered by its level-3 pieces in its top-left quarter and by level-6 pieces elsewhere.
  for (let i = 0; i < rects.length; i++) {
    for (let j = i + 1; j < rects.length; j++) assert.ok(!overlaps(rects[i], rects[j]), `overlap ${i} ${j}`);
  }
  const area = rects.reduce((s, r) => s + (r[2] - r[0]) * (r[3] - r[1]), 0);
  assert.equal(area, 1024 * 1024, 'the whole frame is covered once');
  assert.ok(urlsOf(ctx).some((u) => u.startsWith('3/')));
  assert.ok(urlsOf(ctx).some((u) => u.startsWith('6/')));
  void ld;
});

test('pan at a steady zoom: a sharp tile never goes back when a neighbour comes into view', async () => {
  reset();
  const { set, ld } = await levelSet(
    { 3: ['0_0', '1_0', '2_0'], 5: ['0_0'] },
    [[5, '0_0'], [3, '0_0'], [3, '1_0']],
  );
  drawTiles(ctxStub(), set, viewAt(3));
  await tick();
  drawTiles(ctxStub(), set, viewAt(3));
  // Frame x 512..1536 shows tiles 1 (sharp) and 2 (not loaded): 2 shows the level-5 stand-in.
  const panned = ctxStub();
  drawTiles(panned, set, viewAt(3, { src: { x: 512, y: 0, w: 1024, h: 1024 } }));
  assert.ok(urlsOf(panned).includes('3/1_0.webp'), 'the sharp tile stays sharp');
  assert.ok(urlsOf(panned).includes('5/0_0.webp'), 'the loading neighbour shows its coarse stand-in');
  ld.release(tileUrl(3, '2_0'));
  await tick();
  const sharp = ctxStub();
  drawTiles(sharp, set, viewAt(3, { src: { x: 512, y: 0, w: 1024, h: 1024 } }));
  assert.ok(urlsOf(sharp).includes('3/2_0.webp'));
  assert.ok(!urlsOf(sharp).includes('5/0_0.webp'));
});

test('missing tiles are transparent and ready; a failed tile keeps only its own coarse picture', async () => {
  reset();
  const { set } = await levelSet({ 3: ['0_0', '1_0', '1_1'], 4: ['0_0'] }, [[4, '0_0'], [3, '0_0'], [3, '1_1']]);
  drawTiles(ctxStub(), set, viewAt(4));
  await tick();
  // 0_1 is missing from the pyramid, so the group does not wait for it.
  drawTiles(ctxStub(), set, viewAt(3));
  await tick();
  const ctx = ctxStub();
  drawTiles(ctx, set, viewAt(3));
  assert.ok(!urlsOf(ctx).includes('3/0_1.webp'), 'a missing tile draws nothing');
  assert.equal(ctx.calls.length, 3, 'the three present tiles draw, the missing one stays empty');
});

test('a failed tile does not hold its group for ever', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0'] };
  const list = [];
  for (let l = 0; l < 7; l++) list.push(have[l] || []);
  stubFetch({ [INDEX]: { tile: TILE, upp: UPP, width: 13312, height: 13312, levels: 7, have: list } });
  const set = await loadTileSet(BASE, 'default');
  const ready = new Set([tileUrl(4, '0_0'), tileUrl(3, '0_0'), tileUrl(3, '1_0'), tileUrl(3, '0_1')]);
  setTileImageLoader((url) => {
    const bare = String(url).split('?')[0];
    return ready.has(bare) ? Promise.resolve({ url, width: TILE, height: TILE }) : Promise.reject(new Error('x'));
  });
  drawTiles(ctxStub(), set, viewAt(4));
  await tick();
  drawTiles(ctxStub(), set, viewAt(3));
  await tick();
  await tick();
  const ctx = ctxStub();
  drawTiles(ctx, set, viewAt(3));
  // The failed 1_1 keeps the level-4 picture in its own area; the others are sharp.
  assert.ok(urlsOf(ctx).includes('4/0_0.webp'));
  assert.equal(ctx.calls.filter((c) => c.url.includes('/3/')).length, 3);
});

test('quick reversal mid-loading shows the best thing on screen and loads the wanted tiles', async () => {
  reset();
  const { set, ld } = await levelSet({ 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0'] }, [[4, '0_0']]);
  drawTiles(ctxStub(), set, viewAt(4));
  await tick();
  drawTiles(ctxStub(), set, viewAt(3));
  drawTiles(ctxStub(), set, viewAt(4));
  const ctx = ctxStub();
  drawTiles(ctx, set, viewAt(4));
  assert.equal(ctx.calls.length, 1);
  assert.ok(urlsOf(ctx)[0] === '4/0_0.webp');
  assert.ok(ld.requested.includes(tileUrl(3, '0_0')));
});

test('two holders on one set keep their own pictures', async () => {
  reset();
  const { set } = await levelSet({ 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0'] }, [[4, '0_0'], [3, '0_0'], [3, '1_0'], [3, '0_1']]);
  drawTiles(ctxStub(), set, viewAt(4));
  await tick();
  const a = { ...viewAt(3), holder: {} };
  const b = { ...viewAt(3), holder: {} };
  drawTiles(ctxStub(), set, a); // A shows the level-4 tile over its whole group (1_1 still loading)
  await tick();
  const ca = ctxStub();
  drawTiles(ca, set, a);
  assert.deepEqual(urlsOf(ca), ['4/0_0.webp', '4/0_0.webp', '4/0_0.webp', '4/0_0.webp']);
  // B has no picture of its own: its three decoded tiles are sharp, only 1_1 falls back.
  const cb = ctxStub();
  drawTiles(cb, set, b);
  assert.equal(urlsOf(cb).filter((u) => u.startsWith('3/')).length, 3);
  assert.equal(urlsOf(cb).filter((u) => u === '4/0_0.webp').length, 1);
});

test('two sets do not share their picture memory', async () => {
  reset();
  const upper = `${BASE}/tiles/upper/index.json`;
  const list = [];
  for (let l = 0; l < 7; l++) list.push(l === 4 ? ['0_0'] : l === 3 ? ['0_0'] : []);
  stubFetch({
    [INDEX]: { tile: TILE, upp: UPP, width: 13312, height: 13312, levels: 7, have: list },
    [upper]: { tile: TILE, upp: UPP, width: 13312, height: 13312, levels: 7, have: list },
  });
  const ld = fakeLoader([tileUrl(4, '0_0')]);
  const a = await loadTileSet(BASE, 'default');
  const b = await loadTileSet(BASE, 'upper');
  await tick();
  const h = {};
  drawTiles(ctxStub(), a, { ...viewAt(4), holder: h });
  await tick();
  // The upper set has its own tiles: the holder's memory on the default set draws nothing there.
  const ctx = ctxStub();
  drawTiles(ctx, b, { ...viewAt(3), holder: h });
  assert.equal(ctx.calls.length, 0);
  void ld;
});

test('releaseTiles clears a holder memory', async () => {
  reset();
  const { set } = await levelSet({ 3: ['0_0'], 4: ['0_0'] }, [[4, '0_0'], [3, '0_0']]);
  const h = {};
  drawTiles(ctxStub(), set, { ...viewAt(4), holder: h });
  await tick();
  releaseTiles(set, h);
  assert.equal(set.pinned.get(h), undefined);
  // The first wanted draw requests 3/0_0 and shows the stand-in; once loaded, it is sharp.
  drawTiles(ctxStub(), set, { ...viewAt(3), holder: h });
  await tick();
  const ctx = ctxStub();
  drawTiles(ctx, set, { ...viewAt(3), holder: h });
  assert.deepEqual(urlsOf(ctx), ['3/0_0.webp']);
});

test('exact draws are unchanged: the same calls as before the layers rule', async () => {
  reset();
  const have = { 3: ['0_0', '1_0', '0_1', '1_1', '2_0', '2_1'], 5: ['0_0'] };
  const ready = [[5, '0_0'], [3, '0_0'], [3, '1_0'], [3, '0_1']];
  const { set } = await levelSet(have, ready);
  const views = [
    { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: SCALE },
    { x: 10.3, y: 0, w: 1000.7, h: 1000.7, dpr: 1, scale: SCALE * 1.37 },
    { x: 0, y: 0, w: 100, h: 100, dpr: 1, scale: SCALE, src: { x: 1000, y: 0, w: 100, h: 100 } },
    { x: 3, y: 7, w: 900, h: 640, dpr: 2, scale: SCALE * 0.61, src: { x: 200.5, y: 300, w: 700, h: 500 } },
  ];
  for (const v of views) drawTiles(ctxStub(), set, v);
  await tick();
  const got = views.map((v) => {
    const ctx = ctxStub();
    drawTiles(ctx, set, { ...v, exact: true });
    return ctx.calls.map((c) => [c.url, ...c.args]);
  });
  assert.deepEqual(got, EXACT_EXPECTED);
});

// The random check: over random view sequences and load orders, every device px
// that a decoded tile of the wanted level or coarser covers, or a tile this holder
// showed last frame covers, is drawn by exactly one source; no two sources overlap.
test('random views and load orders: no overlap, and no gap where a decoded tile covers the area', async () => {
  reset();
  let seed = 12345;
  const rnd = () => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff);
  const have = {};
  for (let l = 0; l < 7; l++) {
    have[l] = [];
    const n = Math.max(1, Math.ceil(4 / 2 ** l) + 1);
    for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) have[l].push(`${x}_${y}`);
  }
  const list = [];
  for (let l = 0; l < 7; l++) list.push(have[l]);
  stubFetch({ [INDEX]: { tile: TILE, upp: UPP, width: 13312, height: 13312, levels: 7, have: list } });
  const resolved = new Set();
  const held = new Map();
  setTileImageLoader((url) => new Promise((res) => {
    held.set(url, () => {
      resolved.add(url);
      res({ url, width: TILE, height: TILE });
    });
  }));
  const set = await loadTileSet(BASE, 'default');
  await tick();
  const holder = {};
  for (let step = 0; step < 300; step++) {
    // Finish a random pending load (or none).
    const keys = [...held.keys()];
    if (keys.length && rnd() < 0.5) {
      const u = keys[Math.floor(rnd() * keys.length)];
      const go = held.get(u);
      held.delete(u);
      go();
      await tick();
    }
    const L = Math.floor(rnd() * 5);
    const size = 128 + Math.floor(rnd() * 896);
    const sx = Math.floor(rnd() * (1024 - size));
    const sy = Math.floor(rnd() * (1024 - size));
    const view = { x: 0, y: 0, w: size, h: size, dpr: 1, scale: 2 ** L * UPP, src: { x: sx, y: sy, w: size, h: size }, holder };
    const ctx = ctxStub();
    drawTiles(ctx, set, view);
    const rects = rectsOf(ctx);
    for (let i = 0; i < rects.length; i++) {
      for (let j = i + 1; j < rects.length; j++) assert.ok(!overlaps(rects[i], rects[j]), `step ${step}: overlap`);
    }
    // Sample points: a point is covered when a decoded tile (level >= L, or a tile shown last frame) covers its frame px.
    const kx = 1; // device px per frame px
    for (let py = 2; py < size; py += 37) {
      for (let px = 2; px < size; px += 37) {
        const fx = sx + px / kx;
        const fy = sy + py / kx;
        let want = false;
        for (let m = L; m < 7 && !want; m++) {
          const span = 512 * 2 ** (m - L); // frame px per tile of level m at this view
          const tx = Math.floor(fx / span);
          const ty = Math.floor(fy / span);
          if (resolved.has(tileUrl(m, `${tx}_${ty}`))) want = true;
        }
        const hits = rects.filter((r) => px >= r[0] && px < r[2] && py >= r[1] && py < r[3]).length;
        if (want) assert.equal(hits, 1, `step ${step}: point (${px},${py}) drawn ${hits} times`);
        else assert.ok(hits <= 1, `step ${step}: point drawn ${hits} times`);
      }
    }
  }
});

// ---- Export frames and failed tiles (exactTilesReady) ----
// A loader for the tests below: fail(url, attempt) says whether a load fails; every other load
// answers at once. Returns the attempts per URL.
function failingLoader(fail) {
  const attempts = new Map();
  setTileImageLoader((rawUrl) => {
    const url = String(rawUrl).split('?')[0]; // the token is not part of the tile's identity here
    const n = (attempts.get(url) || 0) + 1;
    attempts.set(url, n);
    if (fail(url, n)) return Promise.reject(new Error('gone'));
    return Promise.resolve({ url, width: TILE, height: TILE });
  });
  return attempts;
}

test('exactTilesReady: a failed tile is tried again and draws when the retry loads', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'] }) });
  const set = await loadTileSet(BASE, 'default');
  const attempts = failingLoader((url, n) => url === tileUrl(3, '0_0') && n === 1);
  const bad = await exactTilesReady(set, FULL, { pauseMs: 0 });
  assert.equal(bad, 0);
  assert.equal(attempts.get(tileUrl(3, '0_0')), 2);
  const ctx = ctxStub();
  drawTiles(ctx, set, { ...FULL, exact: true });
  assert.equal(ctx.calls.length, 4);
});

test('exactTilesReady: a tile that fails twice draws the nearest coarser tile, and reports it once', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0'] }) });
  const set = await loadTileSet(BASE, 'default');
  const attempts = failingLoader((url) => url === tileUrl(3, '1_1'));
  const bad = await exactTilesReady(set, FULL, { pauseMs: 0 });
  assert.equal(bad, 1, 'one tile failed for good');
  assert.equal(attempts.get(tileUrl(3, '1_1')), 3, 'the first try and two retries');
  const ctx = ctxStub();
  drawTiles(ctx, set, { ...FULL, exact: true });
  // Three sharp tiles, and the failed area is the coarse tile's bottom-right quarter.
  assert.equal(ctx.calls.length, 4);
  const stand = ctx.calls.find((c) => c.url === tileUrl(4, '0_0'));
  assert.deepEqual(stand.args.slice(0, 4), [256, 256, 256, 256]);
  assert.deepEqual(stand.args.slice(4), [512, 512, 512, 512]);
});

test('exactTilesReady: a failed tile with no coarser tile leaves its area empty, and is reported', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_1'] }) });
  const set = await loadTileSet(BASE, 'default');
  failingLoader((url) => url === tileUrl(3, '1_1'));
  assert.equal(await exactTilesReady(set, FULL, { pauseMs: 0 }), 1);
  const ctx = ctxStub();
  drawTiles(ctx, set, { ...FULL, exact: true });
  assert.equal(ctx.calls.length, 1);
});

test('two equal exports give equal draw calls, failed tiles included', async () => {
  const run = async () => {
    reset();
    stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0', '0_1'] }) });
    const set = await loadTileSet(BASE, 'default');
    failingLoader((url, n) => url === tileUrl(3, '1_0') || (url === tileUrl(3, '0_1') && n === 1));
    const bad = await exactTilesReady(set, FULL, { pauseMs: 0 });
    const ctx = ctxStub();
    drawTiles(ctx, set, { ...FULL, exact: true });
    return { bad, calls: ctx.calls };
  };
  const a = await run();
  const b = await run();
  assert.equal(a.bad, 1);
  assert.deepEqual(b, a);
});

test('a tile that failed for good is not retried on later frames: 100 frames, the retries once, the same stand-in', async () => {
  reset();
  stubFetch({ [INDEX]: doc(7, { 3: ['0_0', '1_0', '0_1', '1_1'], 4: ['0_0'] }) });
  const set = await loadTileSet(BASE, 'default');
  const attempts = failingLoader((url) => url === tileUrl(3, '1_1'));
  const first = await (async () => {
    const t0 = Date.now();
    const bad = await exactTilesReady(set, FULL, { pauseMs: 20 });
    assert.equal(bad, 1);
    assert.ok(Date.now() - t0 >= 40, 'the first frame waited for the two retries');
    return bad;
  })();
  assert.equal(first, 1);
  const draw = () => {
    const ctx = ctxStub();
    drawTiles(ctx, set, { ...FULL, exact: true });
    return ctx.calls.map((c) => [c.url, ...c.args]);
  };
  const expected = draw();
  const t1 = Date.now();
  for (let i = 0; i < 100; i++) {
    assert.equal(await exactTilesReady(set, FULL, { pauseMs: 20 }), 1);
    assert.deepEqual(draw(), expected);
  }
  assert.ok(Date.now() - t1 < 200, 'later frames do not wait for the retries');
  assert.equal(attempts.get(tileUrl(3, '1_1')), 3, 'the bad tile was tried once with its two retries, never again');
  // A new export may try once more.
  forgetFailedTiles();
  await tick();
  await exactTilesReady(set, FULL, { pauseMs: 0 });
  assert.equal(attempts.get(tileUrl(3, '1_1')), 6);
});

// invalidateTiles after a pack is rewritten (a render, a setting): the pack files keep their paths, so
// the same tile must be asked for under a new URL, and the index and its tiles share one token. A cached
// picture under the old URL can then never answer the new set.
test('after invalidateTiles the same tile is asked for under a new URL; the index and its tiles share the token', async () => {
  const asked = [];
  setTileImageLoader((url) => {
    asked.push(String(url));
    return Promise.resolve({ url, width: TILE, height: TILE });
  });
  const tokenOf = (u) => new URL(String(u), 'http://spectra.test').searchParams.get('v');
  const fetched = stubFetch({ [INDEX]: doc(1, { 0: ['0_0'] }) });
  invalidateTiles();
  await loadTileSet(BASE, 'default');
  await tick();
  const tile1 = asked.at(-1);
  invalidateTiles();
  await loadTileSet(BASE, 'default');
  await tick();
  const tile2 = asked.at(-1);
  const [index1, index2] = fetched;
  assert.ok(tile1 && tile2, 'the tile was asked for both times');
  assert.equal(tile1.split('?')[0], tile2.split('?')[0], 'the same file');
  assert.notEqual(tile2, tile1, 'a new URL after the invalidation');
  assert.ok(tokenOf(index1) && tokenOf(tile1), 'index and tile carry a token');
  assert.equal(tokenOf(tile1), tokenOf(index1), 'the index and its tile share the token');
  assert.equal(tokenOf(tile2), tokenOf(index2), 'the second index and its tile share the token');
  assert.notEqual(tokenOf(index2), tokenOf(index1), 'the tokens differ across the invalidation');
});
