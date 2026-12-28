// Radar map reader: the sharp map art the extractor renders into the map pack
// (<pack>/tiles/<section>/index.json, then <level>/<x>_<y>.webp, 512 px square tiles).
// One reader for every Canvas 2D view (live replay, video export, heatmaps, zones, the
// zone set editor), so they all share the cache and the same pixels.
//
// Geometry. The 1024 frame (or view.src, a part of it) maps onto the pyramid: level 0 is
// `upp` world units per px, and one frame px is `scale` world units. Level L has 2^L times
// fewer px: F = 2^L * upp / scale frame px per level-L px. Tile (x, y) starts at level-L px
// (x * tile, y * tile).
//
// Merged levels. A (floor, level) is put together ONCE into one off-screen canvas, cropped to
// the used area (the index "have" lists) plus a transparent border of BORDER px, with its
// tiles drawn 1:1 at whole px (so there are no seams). A view then draws that canvas with
// ONE drawImage at its exact fractional place and size: no rounding anywhere, so the map
// and the entities drawn over it share one camera in every frame.
//  - Tiles decode with at most PARALLEL loads at once; the drawing into the canvas yields to
//    the event loop after SLICE_MS, so a big assembly never stalls the page.
//  - A level is shown only when it is complete. Until then the best complete level is drawn
//    (the nearest coarser one first), so there is never a mixture of levels within one
//    picture. A level with a tile that failed for good is not complete: the next coarser one
//    is drawn instead.
//  - Order: the coarsest two levels are assembled with the set; a view's level is assembled
//    at once (required); the next finer neighbour then starts in idle time, so a zoom in
//    usually finds it ready.
//  - Memory: 4 bytes per px of the cropped canvas. Cached entries are kept in an LRU capped by
//    bytes (DEFAULT_CACHE_BYTES), shared by all views. An entry a view draws or waits for is
//    pinned by its holder, and a canvas is freed (width 0) when it is evicted, dropped or
//    invalidated. A speculative level is not started when it would not fit.
//
// Direct levels. A level is drawn tile by tile instead of merged when (a) its crop is larger
// than the cache cap by itself, (b) a canvas of its size cannot really hold pixels here (the
// canvas is probed once per size: a 1 px write at the far corner must read back; the probe
// uses its own canvas, so the drawing canvas is never read back and stays accelerated), or
// (c) making or drawing its canvas throws. The decision is made once per set and level and
// logged with one console.warn. A direct level keeps only its visible tiles, loaded through the
// same queue and retries, each one a record in the same LRU and byte cap (pinned while a view
// draws or waits for it). Each tile is drawn at its exact fractional place, with 1 px strips of
// its right and bottom edge drawn over the neighbour's first row and column (and the corner), so
// neighbouring tiles leave no seam. The coarser merged level is drawn under the tiles while they
// load. A tile that failed for good keeps the coarser level there.
//
// Level choice. The coarsest level whose pixels are no larger than the device pixels (the
// same rule as before), with a hysteresis band per view (HYSTERESIS, log2 units, about 5.6 %
// zoom): a view keeps its level while the zoom wobbles within the band, so the level never
// flips back and forth. The band is per holder and per set, so it follows the frame
// sequence alone (a video export gets the same frames on every run).
//
// Views. A view is { x, y, w, h, dpr, scale, src?, holder?, exact? }: x, y, w, h is the rect
// (ctx units) the frame part draws into; src is the visible part of the frame in frame px
// ({x, y, w, h}, default the whole 1024 frame). holder is any object, one per view instance
// (its level band and its pins), default a shared holder.
//
// Use (live view, repainted when tiles arrive):
//   const off = onTilesChanged(() => repaint());
//   const set = await loadTileSet(`/api/mappack/${map}`, 'default'); // null: no tiles
//   // in draw(): drawTiles(ctx, set, { x, y, w, h, dpr, scale, src, holder }) when set
//
// Use (video export, before each frame; the frame is then exact):
//   const set = await loadTileSet(base, section);
//   for (const frame of frames) {
//     await exactTilesReady(set, view);              // the level the frame needs is ready
//     drawTiles(ctx, set, { ...view, exact: true }); // draws exactly that level
//     // read the canvas
//   }
//
// Exact draws (view.exact, a video export): the level the view chooses, or the nearest
// coarser complete one when that level failed; nothing else. A direct level waits for its
// visible tiles and for the coarser merged level under them, so an export frame never shows a
// level it did not wait for, and two runs draw the same pixels.
//
// Invalidation. invalidateTiles() drops every set and every cached entry, the same signal the
// views' onAssetsChanged handlers send when an extraction or a render rewrites the pack files.
// The pack files keep their paths, so every URL carries a token: a per-page-load value and the
// generation the set was read under (`?v=`). The index and all its tiles share the set's token.
// A set read before the invalidation is stale: its draws and waits do nothing, and a running
// load of it stops. The onTilesChanged listeners are told, so a view on screen reloads its set
// (reloadTileSet).
//
// Run the tests: node --test src/lib/radartiles.test.js (from frontend/)

import { expOn } from '../replay/expflags.js';

// The overview frame in radar px (Valve's 1024 x 1024). A view without src draws this whole frame.
export const FRAME = 1024;

// Default cap on the cached pixels, in bytes: merged canvases and direct tiles together. 512 MB
// holds the finest level of the biggest floor (about 240 MB at 4K, Nuke's upper floor) with the
// next coarser level and the other views of the same map; the 16 to 60 MB FHD levels of the
// other floors fit beside it. Pinned entries may exceed it while a view draws them.
export const DEFAULT_CACHE_BYTES = 512 * 1024 * 1024;

// The index.json format (the "version" key; Go's radartiles.IndexVersion). A set without the
// key reads as 1. Another number is an unusable set.
export const TILE_INDEX_VERSION = 1;

// Transparent px around a level's crop, so smoothing at the crop's edge does not bleed.
export const BORDER = 4;

// Hysteresis band of the level choice, in log2 units of zoom (0.08 = 5.6 %): larger than a
// 5 % zoom wobble, so the level does not flip around a threshold.
export const HYSTERESIS = 0.08;

const PARALLEL = 4; // tile loads at once, all sets
const SLICE_MS = 4; // time between two yields to the event loop while assembling
const RETRIES = 2; // a failed tile is tried again this many times
const LOAD_LIMIT_MS = 20000; // a tile load that has not answered by then counts as failed
let retryPauseMs = 250;

const PRIO_REQUIRED = 0; // a view draws or waits for the level
const PRIO_NEAR = 1; // the coarsest levels, with the set
const PRIO_IDLE = 2; // the finer neighbour of a level a view drew

// Dev-only seam (replay probe session, `exp=tiledirect`): every level that is not one of the
// two coarsest is drawn tile by tile, as if its canvas could not be made.
const FORCE_DIRECT = expOn('tiledirect');

let cacheBytes = DEFAULT_CACHE_BYTES;
let heldBytes = 0; // bytes reserved by the entries (merged canvases and direct tiles)
let generation = 0; // bumped by invalidateTiles: stale sets and loads do nothing
// abortAll resolves when the generation ends (invalidateTiles): a tile load still running
// then is left behind, so it cannot hold one of the PARALLEL slots.
let abortAll;
let resolveAbort;
function newAbort() {
  abortAll = new Promise((r) => (resolveAbort = r));
}
newAbort();
let nextSetId = 1;
// pageToken is new on every page load: a picture of an earlier page (the web view's image
// cache outlives a reload) never answers a URL of this one.
const pageToken = Math.random().toString(36).slice(2, 10) + Date.now().toString(36);

const sets = new Map(); // index URL -> Promise<set | null>
// Every cached thing, in LRU order (oldest first): a merged level (key `${set.id}:${level}`)
// or a direct tile (key `${set.id}:${level}:${x}_${y}`).
const entries = new Map();
const queue = []; // pending tasks { entry | rec, prio }, sorted by prio
let active = 0; // tile tasks running
const listeners = new Set();
let notifyQueued = false;
// The canvas sizes probed so far: a size inside a proven one works, one that contains a failed
// one does not. Kept for the page's life (the answer does not change).
const proven = [];
const failedSizes = [];

// The image loader: a URL to a decoded image-like (width, height, drawable). Tests replace
// it; the default is an <img> that decodes.
function defaultLoadImage(url) {
  const img = new Image();
  img.src = url;
  return img.decode().then(() => img);
}
let loadImage = defaultLoadImage;

// setTileImageLoader swaps the image loader (tests: no DOM in node). Returns the previous
// loader; call with no argument to restore the default.
export function setTileImageLoader(fn) {
  const prev = loadImage;
  loadImage = fn || defaultLoadImage;
  return prev;
}

// The canvas a level is assembled into: a plain canvas (the web view draws it 1:1 at whole
// px; see the measurement note in AGENTS.md).
function defaultMakeCanvas(w, h) {
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  return c;
}
let makeCanvas = defaultMakeCanvas;

// setCanvasFactory swaps the canvas maker (tests: no DOM in node). Returns the previous one.
export function setCanvasFactory(fn) {
  const prev = makeCanvas;
  makeCanvas = fn || defaultMakeCanvas;
  return prev;
}

// setTileCacheBytes changes the cap on the cached pixels and evicts down to it.
export function setTileCacheBytes(n) {
  cacheBytes = n;
  evict(0);
}

// setRetryPause changes the pause between the tries of a failed tile (tests).
export function setRetryPause(ms) {
  retryPauseMs = ms;
}

// forgetCanvasProbes drops the canvas sizes probed so far (tests: each test may use its own canvas).
export function forgetCanvasProbes() {
  proven.length = 0;
  failedSizes.length = 0;
}

// loadTileSet resolves the tile set of one section of one map, or null when the pack has
// no index.json for it (a 404 is normal: a map without tiles). base is the pack URL prefix,
// e.g. /api/mappack/de_dust2; the index is <base>/tiles/<section>/index.json. Cached per
// URL; a null answer is cached too until invalidateTiles(), while a network failure is
// retried on the next call.
export function loadTileSet(base, section) {
  const gen = generation;
  const token = `${pageToken}-${gen}`;
  const url = `${base}/tiles/${section}/index.json?v=${token}`;
  const hit = sets.get(url);
  if (hit) return hit;
  const p = (async () => {
    let res;
    try {
      res = await fetch(url, { cache: 'no-store' });
    } catch {
      if (sets.get(url) === p) sets.delete(url);
      return null;
    }
    if (res.status === 404) return null;
    if (!res.ok) {
      if (sets.get(url) === p) sets.delete(url);
      return null;
    }
    // Not JSON (a dev server's fallback page, a cut file) is no usable set, like a malformed one.
    const doc = await res.json().catch(() => null);
    return buildSet(base, section, doc, gen, token);
  })();
  sets.set(url, p);
  return p;
}

// buildSet validates an index.json document and starts the assembly of the two coarsest
// levels. A malformed document, or one of another index version, answers null.
function buildSet(base, section, doc, gen, token) {
  if (doc && doc.version !== undefined && doc.version !== TILE_INDEX_VERSION) {
    console.warn(`tile set ${base}/tiles/${section} was written by a different version of Spectra, so it is not used`);
    return null;
  }
  const tile = doc && doc.tile;
  const upp = doc && doc.upp;
  const levels = doc && doc.levels;
  if (!Number.isInteger(tile) || tile <= 0) return null;
  if (!(upp > 0) || !Number.isInteger(levels) || levels < 1) return null;
  const have = [];
  for (let l = 0; l < levels; l++) {
    const list = doc.have && Array.isArray(doc.have[l]) ? doc.have[l] : [];
    have.push(list);
  }
  const set = {
    id: nextSetId++,
    base,
    section,
    dir: `${base}/tiles/${section}`,
    tile,
    upp,
    width: doc.width,
    height: doc.height,
    levels,
    have, // per level: the tile keys "x_y" that exist
    haveSet: have.map((list) => new Set(list)), // the same keys, for the lookups of direct tiles
    direct: new Set(), // levels drawn tile by tile (see the header)
    gen, // the generation it was read under (a stale set has no effect)
    token, // the URL token of its index and tiles
    holders: new Map(), // holder -> the entries that holder's last draw or wait uses (pinned)
    levelOf: new WeakMap(), // holder -> the level its last choice made (the hysteresis band)
  };
  for (let l = Math.max(0, levels - 2); l < levels; l++) entryFor(set, l, PRIO_NEAR);
  return set;
}

function tileURL(set, level, key) {
  return `${set.dir}/${level}/${key}.webp?v=${set.token}`;
}

function stale(set) {
  return set.gen !== generation;
}

// newEntry: the fields every cached thing has. ready resolves once, with its final status.
function newEntry(key, set, level, prio) {
  let resolveReady;
  const ready = new Promise((r) => (resolveReady = r));
  return {
    key,
    set,
    level,
    prio,
    status: 'pending', // 'pending' | 'done' | 'failed' | 'dropped'
    canvas: null,
    cw: 0,
    ch: 0,
    X0: 0, // level px of the crop's first tile column (the border is outside it)
    Y0: 0,
    bytes: 0,
    pins: 0,
    keep: false, // never evicted (the coarsest levels, a failed one until forgotten)
    pending: 0, // merged level: tile tasks not yet settled
    failed: 0, // merged level: tiles that failed for good
    dead: false, // freed: its tasks do nothing
    rec: false, // a direct tile record (not a merged level)
    k: '', // direct tile: its "x_y" key
    img: null, // direct tile: the decoded tile
    ready,
    resolveReady,
  };
}

// ---- Merged levels: one assembled canvas per (set, level) ----

// entryFor returns the merged entry of (set, level), creating it and queueing its tile loads.
// Null when there is none: the level is direct (set.direct), or a speculative request does not
// fit the cap. A level with no tiles is an entry with no canvas, complete at once.
function entryFor(set, level, prio) {
  if (set.direct.has(level)) return null;
  const key = `${set.id}:${level}`;
  const have = entries.get(key);
  if (have) {
    touch(have);
    if (prio < have.prio && have.status === 'pending') {
      have.prio = prio;
      for (const t of queue) if (t.entry === have) t.prio = prio;
      queue.sort((a, b) => a.prio - b.prio);
    }
    return have;
  }
  const keys = set.have[level];
  const e = newEntry(key, set, level, prio);
  e.keep = level >= set.levels - 2; // the two coarsest levels are kept (a fallback always exists)
  if (keys.length === 0) {
    e.status = 'done';
    e.resolveReady('done');
    entries.set(key, e);
    return e;
  }
  let minx = Infinity;
  let miny = Infinity;
  let maxx = -Infinity;
  let maxy = -Infinity;
  const parsed = keys.map((k) => {
    const [x, y] = k.split('_').map(Number);
    if (x < minx) minx = x;
    if (x > maxx) maxx = x;
    if (y < miny) miny = y;
    if (y > maxy) maxy = y;
    return { key: k, x, y };
  });
  e.X0 = minx * set.tile;
  e.Y0 = miny * set.tile;
  e.cw = (maxx + 1 - minx) * set.tile + 2 * BORDER;
  e.ch = (maxy + 1 - miny) * set.tile + 2 * BORDER;
  e.bytes = e.cw * e.ch * 4;
  if (FORCE_DIRECT && level < set.levels - 2) return markDirect(set, level, 'forced by the tiledirect dev flag');
  if (e.bytes > cacheBytes) return markDirect(set, level, 'its crop is larger than the cache cap');
  if (!canvasUsable(e.cw, e.ch)) return markDirect(set, level, `a ${e.cw} x ${e.ch} canvas cannot hold pixels here`);
  if (prio !== PRIO_REQUIRED && !fits(e.bytes)) return null;
  heldBytes += e.bytes;
  e.pending = parsed.length;
  entries.set(key, e);
  for (const p of parsed) queue.push({ entry: e, key: p.key, prio });
  queue.sort((a, b) => a.prio - b.prio);
  pump();
  return e;
}

// markDirect decides that a level is drawn tile by tile: its merged entry (if any) is freed, its
// queued tasks dropped, and one console.warn says why. Returns null (the caller's answer).
function markDirect(set, level, why) {
  const key = `${set.id}:${level}`;
  const old = entries.get(key);
  if (old) {
    freeEntry(old);
    entries.delete(key);
    old.resolveReady('failed');
    for (let i = queue.length - 1; i >= 0; i--) if (queue[i].entry === old) queue.splice(i, 1);
  }
  if (!set.direct.has(level)) {
    set.direct.add(level);
    console.warn(`radar tiles: level ${level} of ${set.section} is drawn tile by tile (${why})`);
  }
  scheduleNotify(); // a live view repaints now, and asks for its visible tiles
  return null;
}

// canvasUsable: whether a canvas of w x h px really holds pixels at its far corner. The probe
// is a separate canvas (the drawing canvas is never read back), freed at once, and memoized by
// size: a size inside a proven one is usable, one that contains a failed one is not. A canvas
// that cannot be read back (no getImageData, as in the node tests) is taken as usable.
function canvasUsable(w, h) {
  if (proven.some((p) => w <= p.w && h <= p.h)) return true;
  if (failedSizes.some((f) => w >= f.w && h >= f.h)) return false;
  let ok = false;
  let c = null;
  try {
    c = makeCanvas(w, h);
    const ctx = c && c.getContext ? c.getContext('2d') : null;
    if (!ctx) {
      ok = false;
    } else if (typeof ctx.getImageData !== 'function' || typeof ctx.fillRect !== 'function') {
      ok = true;
    } else {
      ctx.fillStyle = '#000';
      ctx.fillRect(w - 1, h - 1, 1, 1);
      ok = ctx.getImageData(w - 1, h - 1, 1, 1).data[3] === 255;
    }
  } catch {
    ok = false;
  } finally {
    if (c) c.width = 0;
  }
  (ok ? proven : failedSizes).push({ w, h });
  return ok;
}

// fits: whether `bytes` more would stay within the cap, evicting unpinned entries first.
function fits(bytes) {
  evict(bytes);
  return heldBytes + bytes <= cacheBytes;
}

function touch(e) {
  entries.delete(e.key);
  entries.set(e.key, e);
}

// evict frees the least recently used entries that nothing pins and that are settled, until
// `need` more bytes fit the cap. A pending (assembling or loading) or kept entry is never evicted.
function evict(need) {
  if (heldBytes + need <= cacheBytes) return;
  for (const [key, e] of entries) {
    if (heldBytes + need <= cacheBytes) break;
    if (e.pins > 0 || e.keep || e.status === 'pending') continue;
    freeEntry(e);
    entries.delete(key);
  }
}

function freeEntry(e) {
  e.dead = true;
  if (e.canvas) e.canvas.width = 0;
  e.canvas = null;
  e.img = null;
  if (e.bytes) heldBytes -= e.bytes;
  e.bytes = 0;
}

// pump starts queued tile tasks while fewer than PARALLEL run.
function pump() {
  while (active < PARALLEL && queue.length > 0) {
    const t = queue.shift();
    if (t.rec) {
      if (t.rec.dead || stale(t.rec.set)) {
        tileDone(t.rec, null, true);
        continue;
      }
    } else if (t.entry.dead || stale(t.entry.set) || t.entry.status !== 'pending') {
      settle(t.entry, null);
      continue;
    }
    active++;
    // A task that throws counts as a failed tile: the level then completes without it, and the
    // next coarser level is drawn for it.
    runTask(t)
      .catch(() => (t.rec ? tileDone(t.rec, null, false) : settle(t.entry, false)))
      .finally(() => {
        active--;
        pump();
      });
  }
}

// settle counts a merged level's tile task as done; the level completes with its last tile.
function settle(e, ok) {
  if (ok === false) e.failed++;
  e.pending--;
  if (e.pending === 0) finish(e);
}

// runTask loads one tile (with its retries), then draws it into its merged level's canvas or
// keeps it as a direct tile.
async function runTask(t) {
  const r = t.rec;
  const e = t.entry;
  const owner = r || e;
  const set = owner.set;
  const k = r ? r.k : t.key;
  const url = tileURL(set, owner.level, k);
  let img = null;
  for (let attempt = 0; attempt <= RETRIES; attempt++) {
    if (attempt > 0) await sleep(retryPauseMs);
    if (stale(set) || owner.dead) break;
    try {
      img = await loadLimited(url);
      break;
    } catch {
      img = null;
      if (stale(set) || owner.dead) break; // an outdated load stops at once
    }
  }
  if (r) return tileDone(r, img, stale(set) || r.dead);
  if (stale(set) || e.dead) return settle(e, null);
  if (!img) return settle(e, false);
  try {
    if (!e.canvas) e.canvas = makeCanvas(e.cw, e.ch);
    const ctx = e.canvas.getContext('2d');
    if (!ctx) throw new Error('no 2d context');
    const [x, y] = k.split('_').map(Number);
    // 1:1, whole px: the tile's own pixels, at its place in the crop.
    ctx.drawImage(img, x * set.tile - e.X0 + BORDER, y * set.tile - e.Y0 + BORDER);
  } catch (err) {
    // The canvas cannot be made or drawn: the level is drawn tile by tile from now on.
    markDirect(set, e.level, `its canvas failed: ${err && err.message ? err.message : err}`);
    return settle(e, null);
  }
  settle(e, true);
  await yieldIfBusy();
}

// tileDone settles a direct tile record: kept (done), failed for good (its bytes are freed and it
// stays failed until forgetFailedTiles or invalidateTiles), or dropped (freed or outdated).
function tileDone(r, img, dropped) {
  if (dropped || r.dead) {
    r.status = 'dropped';
    r.resolveReady('dropped');
    return;
  }
  if (!img) {
    r.status = 'failed';
    r.keep = true;
    heldBytes -= r.bytes;
    r.bytes = 0;
    r.resolveReady('failed');
    return;
  }
  r.img = img;
  r.status = 'done';
  r.resolveReady('done');
  scheduleNotify();
}

// loadLimited loads one tile, and rejects when it has not answered in LOAD_LIMIT_MS or when the
// generation ends first.
function loadLimited(url) {
  let timer;
  const limit = new Promise((_, rej) => {
    timer = setTimeout(() => rej(new Error('tile load timed out')), LOAD_LIMIT_MS);
  });
  const ended = abortAll.then(() => {
    throw new Error('tile set outdated');
  });
  return Promise.race([loadImage(url), limit, ended]).finally(() => clearTimeout(timer));
}

let sliceStart = 0;
function now() {
  return typeof performance !== 'undefined' ? performance.now() : Date.now();
}
async function yieldIfBusy() {
  if (now() - sliceStart < SLICE_MS) return;
  await sleep(0);
  sliceStart = now();
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

// finish settles an assembled level: complete (shown from now on) or failed (freed, the next
// coarser level is drawn instead). A level a view needed starts its finer neighbour in idle time.
function finish(e) {
  if (e.dead) return;
  if (stale(e.set)) {
    // An assembly of an outdated set stops: its canvas is freed and nothing is shown from it.
    freeEntry(e);
    e.status = 'failed';
    e.resolveReady('stale');
    return;
  }
  if (e.failed > 0) {
    freeEntry(e);
    e.status = 'failed';
    e.keep = true; // stays failed until forgotten (no retry on every draw)
  } else {
    e.status = 'done';
  }
  e.resolveReady(e.status);
  // An idle level (a finer neighbour nobody waits for yet) changes nothing on screen: no
  // notice, so the frames of a view do not depend on when it finishes.
  if (e.prio !== PRIO_IDLE) scheduleNotify();
  if (e.status === 'done' && e.prio === PRIO_REQUIRED && e.level > 0 && !stale(e.set)) {
    entryFor(e.set, e.level - 1, PRIO_IDLE);
  }
}

// ---- Direct tiles ----

// tileRec: the record of one tile of a direct level, created and queued (required), or, when
// speculative, only if it fits the cap. Its bytes count while it loads and while it is kept.
function tileRec(set, level, k, prio) {
  const key = `${set.id}:${level}:${k}`;
  const have = entries.get(key);
  if (have) {
    touch(have);
    return have;
  }
  const bytes = set.tile * set.tile * 4;
  if (prio !== PRIO_REQUIRED && !fits(bytes)) return null;
  // A visible tile is always loaded: the cap is made room for, and pinned entries may exceed it.
  if (prio === PRIO_REQUIRED) evict(bytes);
  const r = newEntry(key, set, level, prio);
  r.rec = true;
  r.k = k;
  r.bytes = bytes;
  heldBytes += bytes;
  entries.set(key, r);
  queue.push({ rec: r, prio });
  queue.sort((a, b) => a.prio - b.prio);
  pump();
  return r;
}

// frameOf: the visible frame part and its css-per-frame-px factors. Null for an empty view.
function frameOf(view) {
  const src = view.src || { x: 0, y: 0, w: FRAME, h: FRAME };
  if (!(view.w > 0 && view.h > 0 && src.w > 0 && src.h > 0 && view.scale > 0)) return null;
  return { src, sx: view.w / src.w, sy: view.h / src.h };
}

// visibleKeys: the tile keys of level L that the visible part of the frame covers and that exist,
// row by row.
function visibleKeys(set, L, view, fr) {
  const T = (set.tile * 2 ** L * set.upp) / view.scale; // frame px per tile
  const { src } = fr;
  const x0 = Math.max(0, Math.floor(src.x / T));
  const x1 = Math.ceil((src.x + src.w) / T) - 1;
  const y0 = Math.max(0, Math.floor(src.y / T));
  const y1 = Math.ceil((src.y + src.h) / T) - 1;
  const out = [];
  for (let y = y0; y <= y1; y++) {
    for (let x = x0; x <= x1; x++) {
      const k = `${x}_${y}`;
      if (set.haveSet[L].has(k)) out.push(k);
    }
  }
  return out;
}

function tileRecsFor(set, L, view, fr, prio) {
  const out = [];
  for (const k of visibleKeys(set, L, view, fr)) {
    const r = tileRec(set, L, k, prio);
    if (r) out.push(r);
  }
  return out;
}

// drawTileRec draws one direct tile at its exact fractional place. Its right and bottom edges are
// repeated 1 px over the neighbour (drawn after it), and the corner too, so no background shows
// between two tiles.
function drawTileRec(ctx, set, r, view, fr) {
  const [x, y] = r.k.split('_').map(Number);
  const T = (set.tile * 2 ** r.level * set.upp) / view.scale;
  const { src, sx, sy } = fr;
  const dx = view.x + (x * T - src.x) * sx;
  const dy = view.y + (y * T - src.y) * sy;
  const dw = T * sx;
  const dh = T * sy;
  const img = r.img;
  const tw = set.tile;
  ctx.drawImage(img, 0, 0, tw, tw, dx, dy, dw, dh);
  ctx.drawImage(img, tw - 1, 0, 1, tw, dx + dw, dy, 1, dh);
  ctx.drawImage(img, 0, tw - 1, tw, 1, dx, dy + dh, dw, 1);
  ctx.drawImage(img, tw - 1, tw - 1, 1, 1, dx + dw, dy + dh, 1, 1);
}

// ---- Level choice ----

// zoomLevel: log2 of the level px per device px ratio for the view (level px at or below
// the device px is the sharp rule): the coarsest level L with L <= zoomLevel is the pick.
function zoomLevel(set, view) {
  const dpr = view.dpr > 0 ? view.dpr : 1;
  const src = view.src || { x: 0, y: 0, w: FRAME, h: FRAME };
  const k = Math.max((view.w * dpr) / src.w, (view.h * dpr) / src.h);
  if (!(k > 0) || !(view.scale > 0)) return NaN;
  return Math.log2(view.scale / (set.upp * k));
}

// tileLevel is the coarsest level whose pixels are no larger than the device pixels the
// view draws them at, clamped to the set's levels (no hysteresis: a pure function of the view).
export function tileLevel(set, view) {
  const t = zoomLevel(set, view);
  if (!Number.isFinite(t)) return set.levels - 1;
  return Math.min(set.levels - 1, Math.max(0, Math.floor(t + 1e-9)));
}

// chooseLevel: tileLevel with the holder's band. A holder keeps its level while the zoom
// stays within [prev - HYSTERESIS, prev + 1 + HYSTERESIS) (log2 units).
function chooseLevel(set, view, holder) {
  const t = zoomLevel(set, view);
  const want = Number.isFinite(t) ? Math.floor(t + 1e-9) : set.levels - 1;
  const prev = set.levelOf.get(holder);
  let L = want;
  if (prev !== undefined && Number.isFinite(t) && t >= prev - HYSTERESIS && t < prev + 1 + HYSTERESIS) L = prev;
  L = Math.min(set.levels - 1, Math.max(0, L));
  set.levelOf.set(holder, L);
  return L;
}

// pickEntry: the complete merged entry to draw for level L. Live: L, else the nearest coarser
// complete level, else the nearest finer one. Exact: L, else the nearest coarser one. A direct
// level has no merged entry, so its underlay is the nearest coarser merged level.
function pickEntry(set, L, exact) {
  const done = (l) => {
    const e = entries.get(`${set.id}:${l}`);
    return e && e.status === 'done' && e.canvas ? e : null;
  };
  for (let l = L; l < set.levels; l++) {
    const e = done(l);
    if (e) return e;
  }
  if (!exact) {
    for (let l = L - 1; l >= 0; l--) {
      const e = done(l);
      if (e) return e;
    }
  }
  return null;
}

// pinFor makes list the entries this holder keeps (empty: none); the previous ones are unpinned.
function pinFor(set, holder, list) {
  const old = set.holders.get(holder);
  if (old) for (const e of old) e.pins--;
  if (list.length) {
    for (const e of list) e.pins++;
    set.holders.set(holder, list.slice());
  } else {
    set.holders.delete(holder);
  }
}

const DEFAULT_HOLDER = {};
function holderOf(view) {
  return (view && view.holder) || DEFAULT_HOLDER;
}

// drawEntry draws the visible part of a merged level with ONE drawImage at its exact fractional
// place: canvas px (i, j) is level px (ox + i, oy + j), level px L is frame px L * F, frame px f
// is view px view.x + (f - src.x) * sx.
function drawEntry(ctx, set, e, view, fr) {
  const F = (2 ** e.level * set.upp) / view.scale;
  const ox = e.X0 - BORDER;
  const oy = e.Y0 - BORDER;
  const { src, sx, sy } = fr;
  const a = clamp(src.x / F - ox, 0, e.cw);
  const b = clamp((src.x + src.w) / F - ox, 0, e.cw);
  const c = clamp(src.y / F - oy, 0, e.ch);
  const d = clamp((src.y + src.h) / F - oy, 0, e.ch);
  if (!(b > a && d > c)) return false;
  const dx = view.x + ((ox + a) * F - src.x) * sx;
  const dy = view.y + ((oy + c) * F - src.y) * sy;
  ctx.drawImage(e.canvas, a, c, b - a, d - c, dx, dy, (b - a) * F * sx, (d - c) * F * sy);
  return true;
}

function clamp(v, lo, hi) {
  return v < lo ? lo : v > hi ? hi : v;
}

// ---- Public reader ----

// drawTiles draws the frame part of view (see the header) into ctx from the set. It starts the
// assembly or the tile loads the view needs and returns true when anything was drawn.
export function drawTiles(ctx, set, view) {
  if (!set || stale(set)) return false;
  const fr = frameOf(view);
  if (!fr) return false;
  const holder = holderOf(view);
  const L = chooseLevel(set, view, holder);
  if (!view.exact) entryFor(set, L, PRIO_REQUIRED);
  if (set.direct.has(L)) return drawDirect(ctx, set, L, view, fr, holder);
  const e = pickEntry(set, L, !!view.exact);
  pinFor(set, holder, e ? [e] : []);
  if (!e) return false;
  touch(e);
  return drawEntry(ctx, set, e, view, fr);
}

// drawDirect draws a direct level: the coarser merged level under it, then each visible tile that
// is loaded. The coarser level is requested (idle) so it is there under the tiles while they load.
function drawDirect(ctx, set, L, view, fr, holder) {
  if (!view.exact && L + 1 < set.levels) entryFor(set, L + 1, PRIO_NEAR);
  const recs = tileRecsFor(set, L, view, fr, PRIO_REQUIRED);
  const under = pickEntry(set, L, !!view.exact);
  pinFor(set, holder, under ? [under, ...recs] : recs);
  let drawn = false;
  if (under) {
    touch(under);
    drawn = drawEntry(ctx, set, under, view, fr);
  }
  for (const r of recs) {
    if (r.status !== 'done') continue;
    touch(r);
    drawTileRec(ctx, set, r, view, fr);
    drawn = true;
  }
  return drawn;
}

// neededReady resolves once the level the view chooses is ready: assembled (complete or failed),
// or, for a direct level, its visible tiles settled. The level is pinned for the holder meanwhile.
export function neededReady(set, view) {
  if (!set || stale(set)) return Promise.resolve();
  const fr = frameOf(view);
  if (!fr) return Promise.resolve();
  const holder = holderOf(view);
  const L = chooseLevel(set, view, holder);
  const first = set.direct.has(L) ? null : entryFor(set, L, PRIO_REQUIRED);
  if (!first) {
    const recs = tileRecsFor(set, L, view, fr, PRIO_REQUIRED);
    pinFor(set, holder, recs);
    return Promise.all(recs.map((r) => r.ready)).then(() => {});
  }
  pinFor(set, holder, [first]);
  return first.ready.then(() => {});
}

// awaitDirect: the export's wait for a direct level: its visible tiles settled, then the coarser
// merged level under them (always, so the frame does not depend on when that level arrived).
// Resolves to the number of visible tiles that failed for good.
async function awaitDirect(set, holder, view, L, fr) {
  const recs = tileRecsFor(set, L, view, fr, PRIO_REQUIRED);
  pinFor(set, holder, recs);
  await Promise.all(recs.map((r) => r.ready));
  if (stale(set)) return 0;
  const failed = recs.filter((r) => r.status === 'failed').length;
  for (let l = L + 1; l < set.levels; l++) {
    const e = entryFor(set, l, PRIO_REQUIRED);
    if (!e) continue;
    await e.ready;
    if (stale(set)) return 0;
    if (e.status === 'done') {
      pinFor(set, holder, [...recs, e]);
      break;
    }
  }
  return failed;
}

// exactTilesReady(set, view): the wait of a video export frame. It waits for the view's level
// like neededReady; a merged level that failed for good (a tile failed its retries) makes the
// export draw the next coarser complete level, which is awaited too. Resolves to the number of
// tiles that failed for good in the level the view chose (0 when none), so the export can
// report it.
export async function exactTilesReady(set, view) {
  if (!set || stale(set)) return 0;
  const fr = frameOf(view);
  if (!fr) return 0;
  const holder = holderOf(view);
  const L = chooseLevel(set, view, holder);
  const first = set.direct.has(L) ? null : entryFor(set, L, PRIO_REQUIRED);
  if (!first) return awaitDirect(set, holder, view, L, fr);
  pinFor(set, holder, [first]);
  await first.ready;
  if (stale(set)) return 0;
  if (set.direct.has(L)) return awaitDirect(set, holder, view, L, fr); // decided while it loaded
  if (first.status === 'done') return 0;
  for (let l = L + 1; l < set.levels; l++) {
    const e = entryFor(set, l, PRIO_REQUIRED);
    if (!e) continue;
    await e.ready;
    if (stale(set)) return 0;
    if (e.status === 'done') {
      pinFor(set, holder, [e]);
      break;
    }
  }
  return first.failed;
}

// viewSharp: the level the view chooses is ready (complete or failed; for a direct level, no
// visible tile is still loading). The check a settle makes after its paint.
export function viewSharp(set, view) {
  if (!set || stale(set)) return true;
  const fr = frameOf(view);
  if (!fr) return true;
  const L = chooseLevel(set, view, holderOf(view));
  if (set.direct.has(L)) {
    for (const k of visibleKeys(set, L, view, fr)) {
      const r = entries.get(`${set.id}:${L}:${k}`);
      if (r && r.status === 'pending') return false;
    }
    return true;
  }
  const e = entries.get(`${set.id}:${L}`);
  return !!e && e.status !== 'pending';
}

// releaseTiles(set, holder) drops the pins a holder keeps on a set (and its level band), so its
// entries can be evicted. A holder that stops drawing calls it.
export function releaseTiles(set, holder) {
  if (!set || !holder) return;
  pinFor(set, holder, []);
  set.levelOf.delete(holder);
}

// forgetFailedTiles lifts the "failed for good" state of every level and tile: a new export may
// try those tiles once more (they are loaded again when a view asks for them).
export function forgetFailedTiles() {
  for (const [key, e] of entries) {
    if (e.status !== 'failed') continue;
    entries.delete(key);
  }
}

// onTilesChanged subscribes fn to "new tiles arrived" (a level completed). Calls are coalesced:
// one call per turn of the event loop. Returns the unsubscribe function.
export function onTilesChanged(fn) {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

function scheduleNotify() {
  if (notifyQueued) return;
  notifyQueued = true;
  setTimeout(() => {
    notifyQueued = false;
    // A listener that throws must not stop the others (each view repaints on its own).
    for (const fn of [...listeners]) {
      try {
        fn();
      } catch (err) {
        console.error('tile listener failed', err);
      }
    }
  }, 0);
}

// invalidateTiles drops every tile set, every cached entry and every direct tile. Views reload
// their set on their next repaint (the views call it on onAssetsChanged).
export function invalidateTiles() {
  generation++;
  resolveAbort();
  newAbort();
  sets.clear();
  for (const e of entries.values()) {
    freeEntry(e);
    e.resolveReady('stale');
  }
  entries.clear();
  queue.length = 0;
  heldBytes = 0;
  scheduleNotify();
}

// reloadTileSet: the current set for a stale one (same map and section), or null when the map
// has no tiles any more.
export function reloadTileSet(set) {
  return loadTileSet(set.base, set.section);
}

// isCurrentSet: a set read after the last invalidateTiles (a stale one draws nothing, so a view
// reloads its set when the pack is extracted again).
export function isCurrentSet(set) {
  return !!set && !stale(set);
}

// cacheStats reports the cached merged levels, the direct tiles, the reserved bytes and the cap
// (diagnostics and tests).
export function cacheStats() {
  let levels = 0;
  let tiles = 0;
  for (const e of entries.values()) {
    if (e.rec) tiles++;
    else levels++;
  }
  return { levels, tiles, bytes: heldBytes, cap: cacheBytes };
}
