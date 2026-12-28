// The replay renderer draws the map from tiles when a layer has a tile set (radartiles.js),
// and from its radar image when it has none. These tests drive the real renderer headlessly:
// a recording 2D context (drawImage calls keep the tile URL), a controllable tile loader and
// a requestAnimationFrame stub that queues its callbacks.
//
// Run: node --test src/lib/replay/renderer-tiles.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer, fitTileParams } from './renderer.js';
import { createEngine } from './engine.js';
import { frameProbe } from './frameprobe.js';
import { makeTransform } from '../components/mapxform.js';
import {
  loadTileSet,
  invalidateTiles,
  setTileImageLoader,
  setTileCacheBytes,
  DEFAULT_CACHE_BYTES,
  BORDER,
} from '../components/radartiles.js';

const TILE = 512;
const SCALE = 4; // world units per frame px
const UPP = SCALE / 2; // level 0 is two px per frame px: level L is 2^(L-1) frame px per px
const LEVELS = 3;
const BASE = '/api/mappack/de_test';
const LAYERS = [
  { id: 'default', width: 1024, height: 1024 },
  { id: 'lower', width: 1024, height: 1024 },
];
const CSS_W = 800;
const dpr = 1;
const CSS_H = 600;

const realFetch = globalThis.fetch;

// A 2D context that records every call; drawImage keeps the tile URL of its image.
function recordingCanvas(w, h) {
  const log = [];
  const chain = new Proxy(() => {}, { get: () => chain, apply: () => chain });
  const target = { fillStyle: '', imageSmoothingEnabled: true, imageSmoothingQuality: 'low', globalAlpha: 1 };
  const ctx = new Proxy(target, {
    get(t, prop) {
      if (typeof prop !== 'string') return undefined;
      if (prop in t) return t[prop];
      if (prop === 'measureText') return (s) => ({ width: 40 * String(s).length });
      return (...args) => {
        if (prop === 'drawImage') {
          // An assembled level is a canvas that records its tile draws: its first tile names the level.
          const img = args[0];
          const url = img && img.ops && img.ops.length ? img.ops[0].url : (img && img.url) || 'image';
          log.push(['drawImage', url, ...args.slice(1)]);
        } else {
          log.push([prop, ...args.map((a) => (a !== null && typeof a === 'object' ? 'obj' : a))]);
        }
        return chain;
      };
    },
    set(t, prop, v) {
      t[prop] = v;
      return true;
    },
  });
  return { log, width: w, height: h, clientWidth: w, clientHeight: h, getContext: () => ctx };
}

function synthStore(frames) {
  const ticks = new Int32Array(frames);
  for (let i = 0; i < frames; i++) ticks[i] = i;
  const masks = new Uint8Array(frames).fill(1);
  const pos = new Float32Array(frames * 4);
  const flags = new Uint8Array(frames).fill(8);
  for (let f = 0; f < frames; f++) {
    pos[f * 4] = 100 + f * 0.05;
    pos[f * 4 + 1] = 100;
  }
  return {
    frames,
    ticks,
    masks,
    slots: [{ pos, flags }],
    bounds: { minX: 0, maxX: 1024 * SCALE, minY: 0, maxY: 1024 * SCALE },
  };
}

// Runs fn (sync or async) with a queued rAF and the globals the renderer reads, then restores them.
async function withStubs(fn) {
  const saved = {
    raf: globalThis.requestAnimationFrame,
    caf: globalThis.cancelAnimationFrame,
    window: globalThis.window,
    document: globalThis.document,
  };
  const probeWas = frameProbe.enabled;
  frameProbe.enabled = false;
  const queue = [];
  globalThis.requestAnimationFrame = (cb) => {
    queue.push(cb);
    return queue.length;
  };
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = { devicePixelRatio: 1 };
  globalThis.document = {
    // An assembled level records the tile images it draws (ops); the renderer's own canvases
    // (its radar cache) get the ordinary recording context.
    createElement: () => {
      const ops = [];
      const own = recordingCanvas(0, 0).getContext();
      const ctx = new Proxy(own, {
        get(t, prop) {
          // The probe of a canvas size reads its far corner back: an opaque pixel, as a canvas that holds pixels gives.
          if (prop === 'getImageData') return () => ({ data: new Uint8ClampedArray([0, 0, 0, 255]) });
          if (prop !== 'drawImage') return t[prop];
          return (img, ...args) => {
            if (img && img.url) ops.push({ url: img.url, args });
          };
        },
      });
      return { width: 0, height: 0, ops, getContext: () => ctx };
    },
  };
  try {
    return await fn(queue);
  } finally {
    globalThis.requestAnimationFrame = saved.raf;
    globalThis.cancelAnimationFrame = saved.caf;
    globalThis.window = saved.window;
    globalThis.document = saved.document;
    frameProbe.enabled = probeWas;
    globalThis.fetch = realFetch;
  }
}

// A full pyramid: every tile of every level exists (level 0 is 4 x 4 tiles).
function fullHave() {
  const have = [];
  for (let l = 0; l < LEVELS; l++) {
    const n = Math.max(1, 4 >> l);
    const list = [];
    for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) list.push(`${x}_${y}`);
    have.push(list);
  }
  return have;
}

// Stubs the index.json of each section.
function stubIndex(sections) {
  const plan = {};
  for (const s of sections) {
    plan[`${BASE}/tiles/${s}/index.json`] = { tile: TILE, upp: UPP, width: 1024, height: 1024, levels: LEVELS, have: fullHave() };
  }
  globalThis.fetch = async (url) => {
    const body = plan[String(url).split('?')[0]]; // the index URL's ?v= token is not in the plan
    if (body === undefined) return { ok: false, status: 404, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => body };
  };
}

// A controllable tile loader: tiles resolve only when released (or at once with auto), and
// fail when listed in `failing`.
function tileLoader({ auto = false, failing = [] } = {}) {
  const held = new Map();
  const requested = [];
  let open = null; // after release(match), the tiles matching it answer at once
  setTileImageLoader((url) => {
    requested.push(url);
    if (failing.some((f) => url.includes(f))) return Promise.reject(new Error('no such tile'));
    if (auto || (open !== null && url.includes(open))) return Promise.resolve({ url, width: TILE, height: TILE });
    return new Promise((resolve) => held.set(url, resolve));
  });
  return {
    requested,
    release(match = '') {
      open = match;
      for (const [url, resolve] of [...held]) {
        if (url.includes(match)) {
          held.delete(url);
          resolve({ url, width: TILE, height: TILE });
        }
      }
    },
    pending: () => held.size,
  };
}

// The pack: two layers side by side (LAYER_GAP 32 between them), both 1024 frame px.
function packOf() {
  const meta = {
    transform: { pos_x: 0, pos_y: 1024 * SCALE, scale: SCALE },
    layers: LAYERS.map((l) => ({ ...l })),
  };
  return { meta, transform: makeTransform(meta) };
}

// A renderer over the two-layer pack with both tile sets attached, in free camera mode.
async function makeTiledRenderer({ clock = () => 0, exact = false, mode = 'free' } = {}) {
  stubIndex(LAYERS.map((l) => l.id));
  const sets = [];
  for (const l of LAYERS) sets.push(await loadTileSet(BASE, l.id));
  const data = synthStore(60);
  const engine = createEngine(data, 64);
  const canvas = recordingCanvas(CSS_W, CSS_H);
  const r = createRenderer(canvas, {
    engine,
    data,
    players: [],
    clock,
    viewport: () => ({ width: CSS_W, height: CSS_H, dpr: 1 }),
    radarTilesExact: exact,
  });
  const { meta, transform } = packOf();
  r.setPack(meta, transform, sets);
  r.resize();
  r.setCameraMode(mode);
  return { r, canvas, sets, engine };
}

// The tile draws of the log: the log row is [name, url, sx, sy, sw, sh, dx, dy, dw, dh].
function tileDraws(log) {
  const out = [];
  for (const e of log) {
    if (e[0] !== 'drawImage' || !String(e[1]).includes('/tiles/')) continue;
    const m = /tiles\/([a-z]+)\/(\d+)\/(\d+)_(\d+)\.webp/.exec(e[1]);
    out.push({
      url: e[1],
      layer: m[1],
      level: Number(m[2]),
      sx: e[2],
      sy: e[3],
      sw: e[4],
      sh: e[5],
      dx: e[6],
      dy: e[7],
      dw: e[8],
      dh: e[9],
    });
  }
  return out;
}

// The css position of image px (ix, iy) of layer `li` at the camera cam (renderer's fit layout).
function layerOffset(li) {
  return LAYERS.slice(0, li).reduce((x, l) => x + l.width + 32, 0);
}
function cssOf(cam, li, ix, iy) {
  const s = cam.fit * cam.zoom;
  return {
    x: CSS_W / 2 + (layerOffset(li) + ix - cam.cx) * s,
    y: CSS_H / 2 + (iy - cam.cy) * s,
  };
}

// Frame px per tile at a level: level L is 2^(L-1) frame px per px here (see UPP).
const tileFrame = (level) => TILE * 2 ** (level - 1);

const flushTimers = () => new Promise((resolve) => setTimeout(resolve, 5));

test('tile edges land on the projected image grid at several zooms and pans, for two layers', async () => {
  await withStubs(async () => {
    invalidateTiles();
    setTileCacheBytes(DEFAULT_CACHE_BYTES);
    tileLoader({ auto: true });
    const { r, canvas, sets } = await makeTiledRenderer();
    const cam = r.getCam();
    const views = [
      { zoom: 1, cx: 512, cy: 512 },
      { zoom: 2.5, cx: 300.4, cy: 700.2 },
      { zoom: 4, cx: 1200.7, cy: 150.1 },
    ];
    for (const v of views) {
      cam.zoom = v.zoom;
      cam.cx = v.cx;
      cam.cy = v.cy;
      r.draw();
      await flushTimers();
      canvas.log.length = 0;
      r.draw();
      const draws = tileDraws(canvas.log);
      assert.ok(draws.length > 0, `tiles are drawn at zoom ${v.zoom}`);
      for (const d of draws) {
        const li = d.layer === 'lower' ? 1 : 0;
        // The picture's window in frame px: canvas px p is level px p - BORDER (the crop starts at
        // tile 0_0), and level px is 2^(level-1) frame px here (see UPP).
        const F = 2 ** (d.level - 1);
        const f0x = (d.sx - BORDER) * F;
        const f1x = (d.sx + d.sw - BORDER) * F;
        const f0y = (d.sy - BORDER) * F;
        const f1y = (d.sy + d.sh - BORDER) * F;
        const left = cssOf(cam, li, f0x, 0).x * dpr;
        const right = cssOf(cam, li, f1x, 0).x * dpr;
        const top = cssOf(cam, li, 0, f0y).y * dpr;
        const bottom = cssOf(cam, li, 0, f1y).y * dpr;
        assert.ok(Math.abs(d.dx - left) <= 1e-6, `left edge of ${d.url} at zoom ${v.zoom}: ${d.dx} vs ${left}`);
        assert.ok(Math.abs(d.dx + d.dw - right) <= 1e-6, `right edge of ${d.url} at zoom ${v.zoom}`);
        assert.ok(Math.abs(d.dy - top) <= 1e-6, `top edge of ${d.url} at zoom ${v.zoom}`);
        assert.ok(Math.abs(d.dy + d.dh - bottom) <= 1e-6, `bottom edge of ${d.url} at zoom ${v.zoom}`);
      }
      assert.ok(sets.every(Boolean));
    }
  });
});

test('a layer without tiles has no picture (the plain backdrop, no tile load) and the tiled layer draws tiles', async () => {
  await withStubs(async () => {
    invalidateTiles();
    const loader = tileLoader({ auto: true });
    stubIndex(['default']); // the lower layer has no index: a 404
    const set = await loadTileSet(BASE, 'default');
    const lower = await loadTileSet(BASE, 'lower');
    assert.equal(lower, null);
    const data = synthStore(60);
    const engine = createEngine(data, 64);
    const canvas = recordingCanvas(CSS_W, CSS_H);
    const r = createRenderer(canvas, { engine, data, players: [], viewport: () => ({ width: CSS_W, height: CSS_H, dpr: 1 }) });
    const { meta, transform } = packOf();
    r.setPack(meta, transform, [set, null]);
    r.resize();
    r.draw();
    await flushTimers();
    canvas.log.length = 0;
    r.draw();
    const backdrops = canvas.log.filter((e) => e[0] === 'fillRect');
    assert.ok(tileDraws(canvas.log).every((d) => d.layer === 'default'), 'only the tiled layer draws tiles');
    assert.equal(backdrops.length, 1, 'the untiled layer has no picture: its frame is the plain backdrop');
    assert.ok(loader.requested.every((u) => u.includes('/tiles/default/')), 'no tile of the untiled layer is loaded');
  });
});

test('no tiles at all: every frame is the plain backdrop, with no grid, and the players and their zones still draw', async () => {
  await withStubs(async () => {
    invalidateTiles();
    stubIndex([]); // no index for any section: the map has no picture
    const data = synthStore(60);
    const engine = createEngine(data, 64);
    const canvas = recordingCanvas(CSS_W, CSS_H);
    const r = createRenderer(canvas, {
      engine,
      data,
      players: [
        { steamId: '1', name: 'alice', side: 'ct' },
        { steamId: '2', name: 'bob', side: 't' },
      ],
      viewport: () => ({ width: CSS_W, height: CSS_H, dpr: 1 }),
    });
    const { meta, transform } = packOf();
    r.setPack(meta, transform, [null, null]);
    canvas.log.length = 0;
    r.resize(); // a cold frame: the layer is painted, not blitted from the cache
    // The backdrop fills each layer's frame (two panels), and nothing is tiled.
    const backdrops = canvas.log.filter((e) => e[0] === 'fillRect');
    assert.equal(backdrops.length, LAYERS.length, 'one backdrop per layer frame');
    assert.ok(
      backdrops.every((e) => e[3] < CSS_W && e[4] < CSS_H),
      'each backdrop is its layer frame, not the whole stage (no grid stand-in)',
    );
    assert.equal(tileDraws(canvas.log).length, 0, 'no tile is drawn');
    // The players draw on the backdrop as usual.
    assert.ok(canvas.log.some((e) => e[0] === 'arc'), 'the players are drawn');
    r.destroy();
  });
});

test('export frame: prepareFrame waits for the frame tiles, then draws only those (no coarser fallback)', async () => {
  await withStubs(async (queue) => {
    invalidateTiles();
    const loader = tileLoader();
    const { r, canvas } = await makeTiledRenderer({ exact: true });
    const frame = r.prepareFrame(0);
    let settled = false;
    frame.tilesReady.then(() => (settled = true));
    await flushTimers();
    assert.equal(settled, false, 'the frame waits while its tiles load');
    assert.ok(loader.pending() > 0);
    loader.release();
    await frame.tilesReady;
    canvas.log.length = 0;
    r.renderFrame(0);
    const draws = tileDraws(canvas.log);
    assert.ok(draws.length > 0, 'the frame draws its level');
    assert.equal(queue.length, 0, 'a synchronous export frame schedules no rAF');
    r.destroy();
  });
});

test('export frame: a failed tile does not hang the export (its rect stays empty)', async () => {
  await withStubs(async () => {
    invalidateTiles();
    // At fit zoom the frame is one tile of level 2, the coarsest level: that tile fails, so the
    // level fails and there is no coarser level to stand in. The frame resolves and draws nothing.
    tileLoader({ failing: ['/2/0_0.webp'] });
    const { r, canvas } = await makeTiledRenderer({ exact: true });
    const frame = r.prepareFrame(0);
    await frame.tilesReady; // resolves: the failed tile counts as done
    canvas.log.length = 0;
    r.renderFrame(0);
    assert.equal(tileDraws(canvas.log).length, 0, 'the failed level draws nothing: no coarser level exists');
    r.destroy();
  });
});

test('export frames are identical across two runs of the same clip', async () => {
  const run = async () =>
    withStubs(async () => {
      invalidateTiles(); // the loads of earlier tests (held, never answered) are dropped here
      await flushTimers();
      tileLoader({ auto: true });
      const { r, canvas } = await makeTiledRenderer({ exact: true, mode: 'free' });
      const frames = [];
      for (let f = 0; f < 4; f++) {
        const frame = r.prepareFrame(f * 5);
        await frame.tilesReady;
        canvas.log.length = 0;
        r.renderFrame(f * 5);
        // The tile URLs carry the generation token (?v=), which differs between the two runs: compare
        // what is drawn. A layer whose picture is unchanged is blitted from the renderer's cache
        // (the same pixels, another draw call), so the picture is compared by its rect where it is
        // drawn, and the rest of the frame (the overlay) call by call.
        const pictures = tileDraws(canvas.log).map((d) => [d.layer, d.level, d.sx, d.sy, d.sw, d.sh, d.dx, d.dy, d.dw, d.dh]);
        const overlay = canvas.log.filter((e) => !(e[0] === 'drawImage' && (String(e[1]).includes('/tiles/') || e[1] === 'image')));
        frames.push(JSON.stringify({ pictures, overlay }).replace(/\?v=[a-z0-9-]+/g, ''));
      }
      r.destroy();
      return frames;
    });
  const a = await run();
  const b = await run();
  assert.deepEqual(a, b);
});

test('a tile that arrives while paused repaints the layer with no engine tick', async () => {
  await withStubs(async (queue) => {
    invalidateTiles();
    const loader = tileLoader();
    const { r, canvas } = await makeTiledRenderer({ mode: 'free' });
    r.draw();
    assert.equal(tileDraws(canvas.log).length, 0, 'nothing is drawn while the tiles load');
    queue.length = 0;
    loader.release('/default/');
    await flushTimers();
    assert.ok(queue.length > 0, 'the arrival schedules a repaint');
    canvas.log.length = 0;
    queue.splice(0).forEach((cb) => cb());
    assert.ok(tileDraws(canvas.log).length > 0, 'the repaint draws the arrived tiles');
  });
});

test('prepareFrame steps the smart camera once: the frame paints the camera it prepared', async () => {
  await withStubs(async () => {
    invalidateTiles();
    tileLoader({ auto: true });
    let now = 0;
    const { r } = await makeTiledRenderer({ clock: () => now, mode: 'smart' });
    r.prepareFrame(0);
    const prepared = { ...r.getCam() };
    now = 5000; // a later clock must not move the prepared frame's camera
    r.renderFrame(0);
    const painted = { ...r.getCam() };
    assert.deepEqual(painted, prepared);
  });
});

test('fitTileParams: each layer at the fit camera, side by side, on the rounded device rects', () => {
  const { transform } = packOf();
  const fit = fitTileParams(transform, 800, 600, 1, {});
  assert.equal(fit.length, 2);
  // extW = 1024 + 32 + 1024 = 2080, extH = 1024: fit = min(800/2080, 600/1024)
  const s = Math.min(800 / 2080, 600 / 1024);
  const left0 = 400 + (0 - 1040) * s;
  const left1 = 400 + (1056 - 1040) * s;
  assert.equal(fit[0].id, 'default');
  assert.equal(fit[1].id, 'lower');
  assert.ok(Math.abs(fit[0].params.dx - Math.round(left0)) <= 0.5);
  assert.ok(Math.abs(fit[1].params.dx - Math.round(left1)) <= 0.5);
  assert.equal(fit[0].params.bw, 800);
  assert.equal(fit[0].params.bh, 600);
});

// The tile grid is rigid: at one zoom the distance between two tile edges never changes
// while the camera pans (a tile whose width flips by a px is resampled anew: a shimmer),
// and every edge stays within one device px of the exact mapping.
test('slow pans: the tile grid is rigid and within one device px of the exact mapping', async () => {
  await withStubs(async () => {
    invalidateTiles();
    tileLoader({ auto: true });
    const { r, canvas } = await makeTiledRenderer({ mode: 'free', exact: true });
    const cam = r.getCam();
    cam.zoom = 2.2;
    let worst = 0;
    const sizes = new Map();
    for (let i = 0; i < 200; i++) {
      cam.cx = 500 + i * 0.037; // 0.037 image px per frame ~ a slow pan
      cam.cy = 480 + i * 0.013;
      r.draw();
      await flushTimers();
      canvas.log.length = 0;
      r.draw();
      const s = cam.fit * cam.zoom;
      for (const d of tileDraws(canvas.log)) {
        const li = d.layer === 'lower' ? 1 : 0;
        const F = 2 ** (d.level - 1);
        const ideal = cssOf(cam, li, (d.sx - BORDER) * F, 0).x;
        worst = Math.max(worst, Math.abs(d.dx - ideal));
        // The picture's size is constant while its window lies inside the map (a window clipped
        // at the map's edge is the visible part of the map, so it is skipped).
        const n = Math.max(1, 4 >> d.level);
        const edge = n * TILE + BORDER;
        if (d.sx <= BORDER + 1e-9 || d.sx + d.sw >= edge - 1e-9) continue;
        const key = `${d.layer}:${d.level}`;
        const was = sizes.get(key);
        if (was !== undefined) assert.ok(Math.abs(d.dw - was) <= 1e-6, `${key} changed its size during a pan`);
        sizes.set(key, d.dw);
      }
    }
    assert.ok(sizes.size > 0);
    assert.ok(worst <= 1e-6, `worst edge error ${worst} device px`);
  });
});

test('an extraction while the replay is open: the panels take the new tile sets', async () => {
  await withStubs(async () => {
    invalidateTiles();
    const loader = tileLoader({ auto: true });
    const { r, canvas } = await makeTiledRenderer();
    r.draw();
    await flushTimers();
    loader.requested.length = 0;
    invalidateTiles(); // the pack was written again
    await flushTimers();
    r.draw();
    await flushTimers();
    assert.ok(loader.requested.length > 0, 'the new tiles are loaded');
    canvas.log.length = 0;
    r.draw();
    assert.ok(tileDraws(canvas.log).length > 0, 'the map is drawn again');
    r.destroy();
  });
});
