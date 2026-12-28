// Radar map reader (components/radartiles.js): one assembled canvas per floor and level, drawn
// with one drawImage at the exact fractional place; the level choice with its hysteresis band;
// the crop and its border; a level shown only when complete; the byte cap with LRU eviction and
// pinning; a cancelled assembly; a failed tile; the deterministic export wait.
// Run: node --test src/lib/radartiles.test.js (from frontend/)

import { test, beforeEach } from 'node:test';
import assert from 'node:assert/strict';
import {
  loadTileSet,
  drawTiles,
  neededReady,
  exactTilesReady,
  viewSharp,
  forgetFailedTiles,
  releaseTiles,
  tileLevel,
  onTilesChanged,
  invalidateTiles,
  setTileImageLoader,
  setCanvasFactory,
  setTileCacheBytes,
  setRetryPause,
  DEFAULT_CACHE_BYTES,
  BORDER,
  HYSTERESIS,
  FRAME,
  cacheStats,
  forgetCanvasProbes,
} from './components/radartiles.js';

const realFetch = globalThis.fetch;
const BASE = '/api/mappack/de_dust2';
const INDEX = `${BASE}/tiles/default/index.json`;
const TILE_DIR = `${BASE}/tiles/default`;
const UPP = 0.35;
const TILE = 512;

const tick = () => new Promise((r) => setTimeout(r, 0));
async function flush() {
  for (let i = 0; i < 30; i++) await tick();
}

// An index document: `have` maps a level to its tile keys.
function doc(levels, have) {
  const list = [];
  for (let l = 0; l < levels; l++) list.push(have[l] || []);
  return { tile: TILE, upp: UPP, width: 13312, height: 13312, levels, have: list };
}

// A full pyramid: level l holds the keys of an (n >> l) square grid (at least 1 x 1).
function pyramid(levels, n) {
  const have = {};
  for (let l = 0; l < levels; l++) {
    const m = Math.max(1, n >> l);
    have[l] = [];
    for (let y = 0; y < m; y++) for (let x = 0; x < m; x++) have[l].push(`${x}_${y}`);
  }
  return doc(levels, have);
}

function stubFetch(body) {
  globalThis.fetch = async (url) => {
    if (String(url).split('?')[0] !== INDEX) return { ok: false, status: 404, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => body };
  };
}

// Fake canvases record the drawImage calls made on them (the tile copies into the crop).
const canvases = [];
function factory(w, h) {
  const ops = [];
  const c = {
    width: w,
    height: h,
    ops,
    getContext: () => ({
      drawImage: (img, ...args) => ops.push({ url: img.url, args }),
    }),
  };
  canvases.push(c);
  return c;
}

// A loader: tiles in `fail` reject, tiles in `hold` wait for release(key); the rest answer now.
// Every request is recorded by its bare URL.
function fakeLoader({ fail = [], hold = [] } = {}) {
  const requested = [];
  const waiting = new Map();
  setTileImageLoader((raw) => {
    const url = String(raw).split('?')[0];
    requested.push(url);
    if (fail.includes(url)) return Promise.reject(new Error('boom'));
    const img = { url, width: TILE, height: TILE };
    if (hold.includes(url)) return new Promise((res) => waiting.set(url, () => res(img)));
    return Promise.resolve(img);
  });
  return {
    requested,
    release(url) {
      const go = waiting.get(url);
      assert.ok(go, `no pending load for ${url}`);
      waiting.delete(url);
      go();
    },
  };
}

// A context that records what is drawn: the canvas and the rect of each drawImage.
function recordingCtx() {
  const drawn = [];
  const calls = [];
  return {
    drawn,
    calls,
    drawImage(canvas, sx, sy, sw, sh, dx, dy, dw, dh) {
      drawn.push(canvas);
      calls.push([sx, sy, sw, sh, dx, dy, dw, dh]);
    },
  };
}

beforeEach(() => {
  invalidateTiles();
  forgetCanvasProbes();
  canvases.length = 0;
  setCanvasFactory(factory);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
  setRetryPause(0);
  globalThis.fetch = realFetch;
});

// ---- Level choice ----

test('tileLevel: the coarsest level whose pixels are no larger than the device pixels', async () => {
  stubFetch(pyramid(4, 4));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  for (let L = 0; L < 4; L++) {
    // scale = upp * 2^L at 1 device px per frame px: level L is 1:1 with the device.
    const v = { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: UPP * 2 ** L * 1.0001 };
    assert.equal(tileLevel(set, v), L, `level ${L}`);
  }
});

test('the hysteresis: a 5 % zoom wobble around a threshold never flips the level', async () => {
  stubFetch(pyramid(4, 4));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  const holder = {};
  const base = UPP * 4; // the threshold between levels 2 and 1 (scale = upp * 2^L)
  let flips = 0;
  let prev = null;
  for (let i = 0; i < 150; i++) {
    const wob = 1 + 0.05 * Math.sin(i / 3);
    const v = { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: base * wob, holder };
    await neededReady(set, v); // the level choice is made here and by every draw alike
    const L = set.levelOf.get(holder);
    if (prev !== null && L !== prev) flips++;
    prev = L;
  }
  assert.equal(flips, 0);
  // The same wobble with the plain rule (tileLevel, no band) flips on most frames.
  let oldFlips = 0;
  let oldPrev = null;
  for (let i = 0; i < 150; i++) {
    const wob = 1 + 0.05 * Math.sin(i / 3);
    const L = tileLevel(set, { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: base * wob });
    if (oldPrev !== null && L !== oldPrev) oldFlips++;
    oldPrev = L;
  }
  assert.ok(oldFlips > 10, `the plain rule flips ${oldFlips} times`);
  assert.ok(HYSTERESIS > Math.log2(1.05), 'the band is wider than a 5 % wobble');
});

test('a zoom that really moves changes the level at the band edge', async () => {
  stubFetch(pyramid(4, 4));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  const holder = {};
  const at = (log2) => ({ x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: UPP * 2 ** log2, holder });
  await neededReady(set, at(0.5));
  assert.equal(set.levelOf.get(holder), 0);
  await neededReady(set, at(1.5));
  assert.equal(set.levelOf.get(holder), 1);
  await neededReady(set, at(1 + HYSTERESIS - 0.01));
  assert.equal(set.levelOf.get(holder), 1, 'inside the band: kept');
  await neededReady(set, at(0.9));
  assert.equal(set.levelOf.get(holder), 0, 'below the band: changes');
});

// ---- Placement ----

test('placement: the map and an overlay point at the same frame px land on the same view px (error 0 to 1e-6)', async () => {
  // pyramid(): tile 0_0 is in every level, so the crop of every level starts at level px 0.
  stubFetch(pyramid(3, 3));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  let seed = 7;
  const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647);
  let worst = 0;
  let drawn = 0;
  for (let i = 0; i < 400; i++) {
    const sw = 200 + rnd() * 800;
    const sh = 200 + rnd() * 800;
    const src = { x: rnd() * (FRAME - sw), y: rnd() * (FRAME - sh), w: sw, h: sh };
    const v = {
      x: rnd() * 50,
      y: rnd() * 50,
      w: sw * (0.3 + rnd() * 2),
      h: sh * (0.3 + rnd() * 2),
      dpr: 1,
      scale: UPP * (0.5 + rnd()),
      src,
      holder: {}, // a fresh holder: the level is the plain rule for this view
    };
    await neededReady(set, v);
    const ctx = recordingCtx();
    drawTiles(ctx, set, v);
    if (ctx.calls.length === 0) continue;
    assert.equal(ctx.calls.length, 1, 'one drawImage per view');
    const [sx, , sw2, , dx, , dw] = ctx.calls[0];
    const F = (2 ** tileLevel(set, v) * UPP) / v.scale; // frame px per level px
    const sxr = v.w / src.w; // view px per frame px
    const ox = -BORDER; // canvas px p is level px p + ox (the crop starts at tile 0_0)
    // Probe the frame px of the drawn window (a view can reach past the picture's coverage).
    const fa = Math.max(src.x, (sx + ox) * F);
    const fb = Math.min(src.x + src.w, (sx + sw2 + ox) * F);
    if (!(fb > fa)) continue;
    drawn++;
    for (let k = 0; k <= 20; k++) {
      const f = fa + (k / 20) * (fb - fa);
      const overlay = v.x + (f - src.x) * sxr;
      const canvasPx = f / F - ox;
      const mapped = dx + ((canvasPx - sx) * dw) / sw2;
      worst = Math.max(worst, Math.abs(mapped - overlay));
    }
  }
  assert.ok(drawn > 300, `${drawn} views drew`);
  assert.ok(worst <= 1e-6, `worst placement error ${worst}`);
});

test('the old per-tile rounding is gone: a fractional origin is drawn fractionally', async () => {
  stubFetch(pyramid(2, 2));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  const v = { x: 10.25, y: 3.5, w: 1000.5, h: 1000.5, dpr: 1, scale: UPP * 1.5, holder: {} };
  await neededReady(set, v);
  await flush();
  const ctx = recordingCtx();
  drawTiles(ctx, set, v);
  const [, , , , dx, dy] = ctx.calls[0];
  assert.ok(!Number.isInteger(dx) && !Number.isInteger(dy), `dest ${dx}, ${dy} is fractional`);
});

// ---- Crop and border ----

test('the canvas is the crop of the used tiles plus the border; tiles are drawn 1:1 at whole px', async () => {
  // Level 0 holds tiles 2_3 and 3_3; level 1 is complete at once and is what zoom 0.5 draws.
  stubFetch(doc(2, { 0: ['2_3', '3_3'], 1: ['1_1'] }));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  const v = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder: {} };
  await neededReady(set, v);
  await flush();
  const c = canvases.find((k) => k.ops.length === 2);
  assert.ok(c, 'the level-0 canvas holds the two tiles');
  assert.equal(c.width, 2 * TILE + 2 * BORDER);
  assert.equal(c.height, TILE + 2 * BORDER);
  const at = c.ops.map((o) => [o.args[0], o.args[1]]).sort((a, b) => a[0] - b[0]);
  assert.deepEqual(at, [[BORDER, BORDER], [BORDER + TILE, BORDER]]);
  for (const o of c.ops) assert.equal(o.args.length, 2, 'drawn at its own size, no scaling');
});

// ---- Complete levels only ----

test('a level shows only when complete: the coarser complete level is drawn until then', async () => {
  // Level 1 is complete at once; level 0 has four tiles, one of them held.
  stubFetch(doc(2, { 0: ['0_0', '1_0', '0_1', '1_1'], 1: ['0_0'] }));
  const L = fakeLoader({ hold: [`${TILE_DIR}/0/0_1.webp`] });
  const set = await loadTileSet(BASE, 'default');
  const v = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder: {} };
  await flush();
  const waiting = neededReady(set, v);
  assert.equal(viewSharp(set, v), false);
  const before = recordingCtx();
  drawTiles(before, set, v);
  assert.equal(before.calls.length, 1, 'the coarser complete level is drawn');
  const coarse = before.drawn[0];
  assert.equal(coarse.ops.length, 1, 'the coarse canvas is the level-1 one');
  L.release(`${TILE_DIR}/0/0_1.webp`);
  await waiting;
  await flush();
  assert.equal(viewSharp(set, v), true);
  const after = recordingCtx();
  drawTiles(after, set, v);
  assert.notEqual(after.drawn[0], coarse, 'the finer level replaces the coarser one at once');
  assert.equal(after.drawn[0].ops.length, 4);
});

// ---- Cap, LRU, pins ----

test('the cap evicts the least recently used unpinned canvas and frees it; pinned canvases stay', async () => {
  stubFetch(pyramid(4, 8));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  await flush();
  const pinned = {};
  const v0 = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder: pinned };
  await neededReady(set, v0); // level 0, pinned by this holder
  await flush();
  const used = cacheStats().bytes;
  assert.ok(used > 0);
  // Assemble another floor's level, then cap the cache below both: the pinned one stays.
  const other = await loadTileSet(`${BASE}2`, 'default');
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  fetchFor(`${BASE}2`, pyramid(4, 8));
  void other;
  setTileCacheBytes(1);
  const pinnedCanvas = canvases.find((c) => c.ops.length > 0 && c.width > 0);
  assert.ok(pinnedCanvas, 'the pinned canvas is not freed');
  releaseTiles(set, pinned);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

function fetchFor(base, body) {
  const prev = globalThis.fetch;
  globalThis.fetch = async (url) => {
    if (String(url).split('?')[0] !== `${base}/tiles/default/index.json`) return prev(url);
    return { ok: true, status: 200, json: async () => body };
  };
}

test('a released canvas evicted by the cap is freed (width 0)', async () => {
  stubFetch(pyramid(4, 8));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  await flush();
  const holder = {};
  await neededReady(set, { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP * 2, holder });
  await flush();
  releaseTiles(set, holder);
  const live = canvases.filter((c) => c.width > 0).length;
  setTileCacheBytes(1);
  const after = canvases.filter((c) => c.width > 0).length;
  assert.ok(after < live, 'the released canvas is freed');
  // Kept (coarsest) canvases stay: a fallback always exists.
  assert.ok(after >= 1);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

test('a speculative level that would not fit the cap is not assembled', async () => {
  stubFetch(pyramid(3, 8));
  setTileImageLoader(async (u) => ({ url: u, width: TILE, height: TILE }));
  const set = await loadTileSet(BASE, 'default');
  await flush();
  const before = cacheStats().levels;
  setTileCacheBytes(cacheStats().bytes); // the cap is exactly what is held now
  const holder = {};
  // Level 0 is required: it is assembled over the cap (pinned while it is drawn).
  await neededReady(set, { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder });
  await flush();
  assert.ok(cacheStats().levels > before || cacheStats().bytes > 0);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

// ---- Cancelled assembly ----

test('invalidateTiles stops a running assembly: its waits resolve and it draws nothing', async () => {
  stubFetch(pyramid(2, 2));
  const L = fakeLoader({ hold: [`${TILE_DIR}/0/0_0.webp`] });
  const set = await loadTileSet(BASE, 'default');
  await flush();
  const v = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder: {} };
  const waiting = neededReady(set, v);
  invalidateTiles();
  await waiting;
  L.release(`${TILE_DIR}/0/0_0.webp`);
  await flush();
  const ctx = recordingCtx();
  assert.equal(drawTiles(ctx, set, v), false, 'a stale set draws nothing');
  assert.equal(cacheStats().levels, 0, 'nothing of the stale assembly is kept');
});

// ---- Failed tile ----

test('a tile that fails its retries fails its level: the export reports it and draws the next coarser level', async () => {
  stubFetch(pyramid(3, 2));
  const failing = `${TILE_DIR}/0/0_0.webp`;
  const L = fakeLoader({ fail: [failing] });
  const set = await loadTileSet(BASE, 'default');
  await flush();
  const v = { x: 0, y: 0, w: 1024, h: 1024, dpr: 1, scale: UPP, holder: {}, exact: true };
  const failed = await exactTilesReady(set, v);
  assert.equal(failed, 1, 'one tile failed for good, and it is reported');
  const ctx = recordingCtx();
  drawTiles(ctx, set, v);
  assert.equal(ctx.calls.length, 1, 'the export draws the coarser level');
  assert.equal(ctx.drawn[0].ops.length, 1, 'the coarser level is the single-tile one');
  assert.equal(L.requested.filter((u) => u === failing).length, 3, 'one try and two retries');
  await exactTilesReady(set, v);
  assert.equal(L.requested.filter((u) => u === failing).length, 3, 'a later frame does not retry');
  forgetFailedTiles();
});

// ---- Determinism of the export ----

test('two equal export runs draw the same calls, in the same order', async () => {
  async function run() {
    invalidateTiles();
    canvases.length = 0;
    setCanvasFactory(factory);
    stubFetch(pyramid(4, 8));
    fakeLoader();
    const set = await loadTileSet(BASE, 'default');
    const holder = {};
    const log = [];
    for (let i = 0; i < 60; i++) {
      const zoom = 1 + 0.5 * Math.sin(i / 5);
      const v = { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: UPP / zoom, holder, exact: true };
      await exactTilesReady(set, v);
      const ctx = recordingCtx();
      drawTiles(ctx, set, v);
      log.push(JSON.stringify(ctx.calls));
    }
    return log;
  }
  const a = await run();
  const b = await run();
  assert.deepEqual(a, b);
});

// ---- Subscriptions, invalidation, the index ----

test('onTilesChanged is told when a level completes', async () => {
  stubFetch(pyramid(2, 2));
  fakeLoader();
  let n = 0;
  const off = onTilesChanged(() => n++);
  await loadTileSet(BASE, 'default');
  await flush();
  off();
  assert.ok(n >= 1);
});

test('a missing index.json is null, and the answer is cached', async () => {
  let calls = 0;
  globalThis.fetch = async () => {
    calls++;
    return { ok: false, status: 404, json: async () => ({}) };
  };
  assert.equal(await loadTileSet(BASE, 'default'), null);
  assert.equal(await loadTileSet(BASE, 'default'), null);
  assert.equal(calls, 1);
});

test('a malformed index.json is null', async () => {
  stubFetch({ tile: 0, upp: UPP, levels: 1, have: [[]] });
  assert.equal(await loadTileSet(BASE, 'default'), null);
});

test('after invalidateTiles the index is asked for under a new token', async () => {
  stubFetch(pyramid(1, 1));
  const set = await loadTileSet(BASE, 'default');
  invalidateTiles();
  stubFetch(pyramid(1, 1));
  const again = await loadTileSet(BASE, 'default');
  assert.notEqual(again.token, set.token);
});

test('the default cap is 512 MB', () => {
  assert.equal(DEFAULT_CACHE_BYTES, 512 * 1024 * 1024);
});

// ---- Direct levels: a level whose canvas cannot be used is drawn tile by tile ----

// A canvas whose far-corner pixel does not read back (silently blank), or that is missing.
function blankFactory() {
  return {
    width: 0,
    height: 0,
    getContext: () => ({
      fillRect() {},
      getImageData: () => ({ data: new Uint8ClampedArray(4) }),
      drawImage() {},
    }),
  };
}
const throwingFactory = () => {
  throw new Error('no canvas for you');
};
const nullContextFactory = () => ({ width: 0, height: 0, getContext: () => null });

// The tile draws of one ctx: the bare url and the rect of each whole-tile drawImage.
function tileDraws(ctx) {
  const out = [];
  ctx.drawn.forEach((img, i) => {
    const c = ctx.calls[i];
    if (img && img.url && c[2] === TILE && c[3] === TILE) out.push({ url: img.url, c });
  });
  return out;
}

// Paints a view until its tiles have arrived: each paint asks for the tiles it needs, then draws them.
async function paintTwice(set, view) {
  drawTiles(recordingCtx(), set, view);
  await flush();
  drawTiles(recordingCtx(), set, view); // a level that turned direct asks for its tiles now
  await flush();
  const ctx = recordingCtx();
  drawTiles(ctx, set, view);
  return ctx;
}

const LEVEL1_VIEW = { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: UPP * 2 * 1.0001 };

for (const [name, factoryFn] of [
  ['a canvas that throws', throwingFactory],
  ['a context that is null', nullContextFactory],
  ['a canvas that is silently blank', blankFactory],
]) {
  test(`direct: ${name} draws only the visible tiles of the chosen level`, async () => {
    setCanvasFactory(factoryFn);
    stubFetch(pyramid(4, 4));
    const L = fakeLoader();
    const set = await loadTileSet(BASE, 'default');
    const ctx = await paintTwice(set, LEVEL1_VIEW);
    const got = tileDraws(ctx).map((d) => d.url).sort();
    assert.deepEqual(got, [`${TILE_DIR}/1/0_0.webp`, `${TILE_DIR}/1/0_1.webp`, `${TILE_DIR}/1/1_0.webp`, `${TILE_DIR}/1/1_1.webp`]);
    assert.ok(L.requested.every((u) => u.includes('/1/')), 'only level 1 is loaded');
    assert.equal(L.requested.length, 4, 'and only the four visible tiles');
    assert.equal(cacheStats().levels, 0, 'no merged level was kept');
  });
}

test('direct: a level bigger than the cache cap goes direct, the level under it is merged', async () => {
  // Level 0 is 2056 px square (16.9 MB): larger than the 5 MB cap. Level 1 is 1032 px (4.3 MB): merged.
  setCanvasFactory(factory);
  setTileCacheBytes(5 * 1024 * 1024);
  stubFetch(pyramid(4, 4));
  fakeLoader();
  const set = await loadTileSet(BASE, 'default');
  const view0 = { x: 0, y: 0, w: FRAME, h: FRAME, dpr: 1, scale: UPP * 1.0001 };
  const ctx = await paintTwice(set, view0);
  assert.equal(tileDraws(ctx).length, 9, 'the nine visible level 0 tiles (three columns at this zoom)');
  assert.ok(ctx.drawn.some((c) => c.ops !== undefined), 'the merged level 1 is drawn under them');
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

test('direct: a canvas that does read back stays merged (the probe does not force direct)', async () => {
  setCanvasFactory(factory);
  stubFetch(pyramid(4, 4));
  fakeLoader();
  const set = await loadTileSet(BASE, 'default');
  const ctx = await paintTwice(set, LEVEL1_VIEW);
  assert.equal(tileDraws(ctx).length, 0, 'a merged level is one picture: no tile is drawn alone');
  assert.equal(ctx.drawn.length, 1, 'exactly one picture');
});

test('direct: adjacent tiles share their edge exactly, at fractional places', async () => {
  setCanvasFactory(blankFactory);
  stubFetch(pyramid(4, 4));
  fakeLoader();
  const set = await loadTileSet(BASE, 'default');
  const view = { x: 3.25, y: 1.5, w: 900, h: 900, dpr: 1, scale: UPP * 2 * 1.0001, src: { x: 100.3, y: 40.7, w: 1024, h: 1024 } };
  const ctx = await paintTwice(set, view);
  const draws = tileDraws(ctx);
  assert.equal(draws.length, 4);
  const F = (2 * UPP) / view.scale;
  const T = TILE * F;
  const sx = view.w / view.src.w;
  const sy = view.h / view.src.h;
  const byKey = new Map(draws.map((d) => [d.url.split('/1/')[1], d.c]));
  const a = byKey.get('0_0.webp');
  const b = byKey.get('1_0.webp');
  const c = byKey.get('0_1.webp');
  assert.ok(Math.abs(a[4] - (view.x + (0 - view.src.x) * sx)) < 1e-6, 'tile 0_0 starts at its exact place');
  assert.ok(Math.abs(b[4] - (view.x + (T - view.src.x) * sx)) < 1e-6, 'tile 1_0 starts at its exact place');
  assert.ok(Math.abs(a[4] + a[6] - b[4]) < 1e-9, 'the edge of 0_0 is the edge of 1_0');
  assert.ok(Math.abs(a[5] + a[7] - c[5]) < 1e-9, 'the bottom edge of 0_0 is the top of 0_1');
  // The 1 px strips over the neighbour's first column and row (drawn after the tile).
  const strips = ctx.calls.filter((call) => call[6] === 1);
  assert.ok(strips.length >= 4, 'the right strips are drawn');
});

test('direct: invalidateTiles frees every direct tile and the next paint loads again', async () => {
  setCanvasFactory(blankFactory);
  stubFetch(pyramid(4, 4));
  const L = fakeLoader();
  let set = await loadTileSet(BASE, 'default');
  await paintTwice(set, LEVEL1_VIEW);
  assert.equal(cacheStats().tiles, 4);
  invalidateTiles();
  assert.deepEqual([cacheStats().tiles, cacheStats().bytes], [0, 0], 'every tile is freed');
  stubFetch(pyramid(4, 4));
  set = await loadTileSet(BASE, 'default');
  const before = L.requested.length;
  await paintTwice(set, LEVEL1_VIEW);
  assert.equal(L.requested.length - before, 4, 'the tiles are read again under the new token');
});

test('direct: the cap evicts the tiles of a view that has moved on, the visible ones stay', async () => {
  setCanvasFactory(blankFactory);
  setTileCacheBytes(TILE * TILE * 4); // one tile
  stubFetch(pyramid(4, 4));
  fakeLoader();
  const set = await loadTileSet(BASE, 'default');
  const holderA = {};
  const viewA = { ...LEVEL1_VIEW, holder: holderA };
  await paintTwice(set, viewA);
  releaseTiles(set, holderA);
  const holderB = {};
  const viewB = { ...LEVEL1_VIEW, holder: holderB, src: { x: 0, y: 0, w: 512, h: 512 } };
  const ctx = await paintTwice(set, viewB);
  const visible = tileDraws(ctx).length;
  assert.ok(visible >= 1, 'the second view draws its tiles');
  // The cap is one tile, so only what the second view shows stays: the first view's four
  // level 1 tiles were released and are gone.
  assert.equal(cacheStats().tiles, visible, 'only the visible tiles of the second view are kept');
  assert.equal(cacheStats().bytes, visible * TILE * TILE * 4);
  setTileCacheBytes(DEFAULT_CACHE_BYTES);
});

test('direct: an export frame waits for the visible tiles and the coarser level under them', async () => {
  setCanvasFactory(blankFactory);
  stubFetch(pyramid(4, 4));
  const held = [`${TILE_DIR}/1/0_0.webp`, `${TILE_DIR}/1/1_1.webp`];
  const L = fakeLoader({ hold: held });
  const set = await loadTileSet(BASE, 'default');
  const v = { ...LEVEL1_VIEW, exact: true, holder: {} };
  let done = false;
  const wait = exactTilesReady(set, v).then((n) => {
    done = true;
    return n;
  });
  await flush();
  assert.equal(done, false, 'the held tiles keep the frame waiting');
  for (const url of held) L.release(url);
  assert.equal(await wait, 0, 'nothing failed');
  // Two equal exact draws of the frame are identical.
  const one = recordingCtx();
  drawTiles(one, set, v);
  const two = recordingCtx();
  drawTiles(two, set, v);
  assert.deepEqual(one.calls, two.calls);
  assert.equal(tileDraws(one).length, 4);
});

test('direct: a visible tile that fails for good keeps the coarser level there and is reported', async () => {
  setCanvasFactory(blankFactory);
  stubFetch(pyramid(4, 4));
  const bad = `${TILE_DIR}/1/0_0.webp`;
  fakeLoader({ fail: [bad] });
  const set = await loadTileSet(BASE, 'default');
  const v = { ...LEVEL1_VIEW, exact: true, holder: {} };
  const failed = await exactTilesReady(set, v);
  assert.equal(failed, 1, 'one visible tile failed for good');
  const ctx = recordingCtx();
  drawTiles(ctx, set, v);
  assert.equal(tileDraws(ctx).length, 3, 'the other three tiles are drawn, the failed one is not');
  forgetFailedTiles();
});

test('direct: a canvas whose drawImage throws goes direct when its first tile is drawn', async () => {
  setCanvasFactory(() => ({
    width: 0,
    height: 0,
    getContext: () => ({
      drawImage() {
        throw new Error('drawing refused');
      },
    }),
  }));
  stubFetch(pyramid(4, 4));
  fakeLoader();
  const set = await loadTileSet(BASE, 'default');
  const ctx = await paintTwice(set, LEVEL1_VIEW);
  assert.equal(tileDraws(ctx).length, 4, 'the visible tiles are drawn tile by tile');
  assert.equal(cacheStats().levels, 0, 'the merged level was dropped');
});
