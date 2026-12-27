// Radar tile reader (components/radartiles.js): level choice, the visible tile
// range at the borders, the coarser fallback, no seams between neighbours,
// the LRU cap with pinning, neededReady, invalidation and the 404 answer.
// Run: node --test src/lib/radartiles.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  loadTileSet,
  drawTiles,
  neededReady,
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
    const body = plan[String(url)];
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
  setTileImageLoader((url) => {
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
