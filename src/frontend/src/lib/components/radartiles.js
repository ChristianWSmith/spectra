// Tiled radar pyramid reader: the sharp map art the extractor renders into
// the map pack (<pack>/tiles/<section>/index.json, then <level>/<x>_<y>.webp).
// One reader for every Canvas 2D view (live replay, video export, heatmaps,
// zones, the zone set editor), so they all share the cache and the same pixels.
//
// Geometry. The 1024 frame (or view.src, a part of it) maps onto the pyramid:
// level 0 is `upp` world units per px, and one frame px is `scale` world units
// (scale comes from the pack transform, makeTransform(meta).scale). Level L has
// 2^L times fewer px, each tile is `tile` px square, and tile (x, y) starts at
// level-L px (x*tile, y*tile); x runs right, y runs down from the frame origin.
//
// Drawing. drawTiles picks the coarsest level whose pixels are still no larger
// than the device pixels, draws only the tiles that touch the visible part,
// and draws the nearest coarser decoded tile (a sub-rect of it) for a tile that
// is still loading. Edges lie on whole device px and neighbours share one edge: no
// seams. The map's origin is rounded once and every edge from there, so at one zoom
// the tile grid is rigid: a slow pan moves the whole map by whole px and never changes
// a tile's width (that would resample it anew on each frame, a shimmer). An edge is at
// most one device px off the exact mapping. Coordinates passed to
// ctx are CSS px (device px / dpr), so the ctx must carry the dpr transform the
// way drawRadar does; a ctx without it (export at dpr 1) passes dpr 1.
//
// Views. A view is { x, y, w, h, dpr, scale, src? }: x, y, w, h is the CSS
// rect the frame part draws into; src is the visible part of the frame in frame
// px ({x, y, w, h}, default the whole 1024 frame, so a zoomed camera passes its
// visible window). Everything is a pure function of the view, so the same view
// always draws the same tiles.
//
// Use (live view, repainted when tiles arrive):
//   const off = onTilesChanged(() => repaint());
//   const set = await loadTileSet(`/api/mappack/${map}`, 'default'); // null: no tiles
//   // in draw(): drawTiles(ctx, set, { x, y, w, h, dpr, scale, src }) when set
//
// Use (video export, before each frame; the frame is then exact):
//   const set = await loadTileSet(base, section);
//   for (const frame of frames) {
//     await neededReady(set, view);                  // every tile this frame needs is decoded
//     drawTiles(ctx, set, { ...view, exact: true }); // draws exactly those tiles
//     // read the canvas
//   }
// (The replay renderer does this per frame: prepareFrame(tick) stamps the camera, its
// tilesReady is the neededReady wait, renderFrame(tick) draws with radarTilesExact.)
//
// Memory. Decoded tiles sit in an LRU capped by bytes (default 256 MB). A 512
// px RGBA tile is 1 MB, and an 8K frame shows about 160 tiles at its level, so
// the cap holds that frame, its coarser fallbacks and the tiles just panned
// past. Tiles the last drawTiles drew and tiles a pending neededReady waits on
// are pinned and never evicted, so a frame keeps its pixels even when it needs
// more than the cap. The two coarsest levels of each set are loaded with the
// set and kept (a few tiles), so a fallback always exists.
//
// Exact draws. view.exact (set by a video export, which awaited neededReady before
// the frame) draws only tiles that are decoded: no coarser fallback, so no frame
// carries a blurrier tile. A failed tile leaves its rect empty.
//
// Holders. A view passes view.holder (any object, one per view instance; default
// a shared holder) so that its pins are its own: two views on one set keep their
// own tiles pinned, and one view's draw never releases the other's. A holder that
// stops drawing releases its pins with releaseTiles.
//
// Invalidation. invalidateTiles() drops every set and decoded tile, the same
// signal invalidateRadarImages() carries when an extraction rewrites the pack
// behind an unchanged URL. A set read before it is stale: its draws and waits
// do nothing (no loads, no pins), so it can never unpin what a new set pinned. The
// onTilesChanged listeners are told, so a view on screen reloads its set (reloadTileSet).
//
// Run the tests: node --test src/lib/radartiles.test.js (from frontend/)

// The overview frame in radar px (Valve's 1024 x 1024). A view
// without src draws this whole frame.
export const FRAME = 1024;

// Default cap on decoded tile bytes (see the Memory note above).
export const DEFAULT_CACHE_BYTES = 256 * 1024 * 1024;

let cacheBytes = DEFAULT_CACHE_BYTES;

// The image loader: a URL to a decoded image-like (width, height, drawable).
// Tests replace it; the default is an <img> that decodes, as loadRadarImage does.
function defaultLoadImage(url) {
  const img = new Image();
  img.src = url;
  return img.decode().then(() => img);
}
let loadImage = defaultLoadImage;

// setTileImageLoader swaps the image loader (tests: no DOM in node). Returns the
// previous loader; call with no argument to restore the default.
export function setTileImageLoader(fn) {
  const prev = loadImage;
  loadImage = fn || defaultLoadImage;
  return prev;
}

// setTileCacheBytes changes the decoded-tile cap and evicts down to it.
export function setTileCacheBytes(n) {
  cacheBytes = n;
  evict();
}

const sets = new Map(); // index URL -> Promise<set | null>
const decoded = new Map(); // tile URL -> entry; Map order is the LRU order (oldest first)
const loading = new Map(); // tile URL -> Promise<entry | null>
const failed = new Set(); // tile URLs that failed to load, until invalidation
const pins = new Map(); // tile URL -> number of holders that keep it
let held = 0; // decoded bytes in the cache
let generation = 0; // bumped by invalidateTiles: stale loads drop their results
const listeners = new Set();
let notifyQueued = false;

// loadTileSet resolves the tile set of one section of one map, or null when the
// pack has no index.json for it (a 404 is normal: a map without tiles). base is
// the pack URL prefix, e.g. /api/mappack/de_dust2; the index is
// <base>/tiles/<section>/index.json. Cached per URL; a null answer is cached too
// until invalidateTiles(), while a network failure is retried on the next call.
export function loadTileSet(base, section) {
  const url = `${base}/tiles/${section}/index.json`;
  const hit = sets.get(url);
  if (hit) return hit;
  const gen = generation;
  const p = (async () => {
    let res;
    try {
      res = await fetch(url);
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
    return buildSet(base, section, doc, gen);
  })();
  sets.set(url, p);
  return p;
}

// buildSet validates an index.json document and starts the coarsest levels'
// loads. A malformed document answers null (no usable tiles).
function buildSet(base, section, doc, gen) {
  const tile = doc && doc.tile;
  const upp = doc && doc.upp;
  const levels = doc && doc.levels;
  if (!Number.isInteger(tile) || tile <= 0) return null;
  if (!(upp > 0) || !Number.isInteger(levels) || levels < 1) return null;
  const have = [];
  for (let l = 0; l < levels; l++) {
    const list = doc.have && Array.isArray(doc.have[l]) ? doc.have[l] : [];
    have.push(new Set(list));
  }
  const set = {
    base,
    section,
    dir: `${base}/tiles/${section}`,
    tile,
    upp,
    width: doc.width,
    height: doc.height,
    levels,
    have,
    gen, // the generation it was read under: a stale set has no effect (see invalidateTiles)
    pinned: new Map(), // holder -> tile URLs that holder's last drawTiles (or neededReady) used
  };
  for (let l = Math.max(0, levels - 2); l < levels; l++) {
    for (const key of have[l]) startTile(set, l, key, true);
  }
  return set;
}

function tileURL(set, level, key) {
  return `${set.dir}/${level}/${key}.webp`;
}

// startTile returns a promise of the tile's entry (null when it failed), loading
// it when it is neither decoded nor already loading. keep marks the coarsest
// levels, which eviction skips.
function startTile(set, level, key, keep) {
  const url = tileURL(set, level, key);
  const done = decoded.get(url);
  if (done) return Promise.resolve(done);
  const busy = loading.get(url);
  if (busy) return busy;
  if (failed.has(url)) return Promise.resolve(null);
  const gen = generation;
  const p = loadImage(url).then(
    (img) => {
      if (gen !== generation) return null;
      loading.delete(url);
      const entry = { url, img, bytes: (img.width || 0) * (img.height || 0) * 4, keep };
      insert(entry);
      scheduleNotify();
      return entry;
    },
    () => {
      if (gen !== generation) return null;
      loading.delete(url);
      failed.add(url);
      return null;
    },
  );
  loading.set(url, p);
  return p;
}

function insert(entry) {
  decoded.set(entry.url, entry);
  held += entry.bytes;
  evict();
}

function touch(url) {
  const e = decoded.get(url);
  if (!e) return;
  decoded.delete(url);
  decoded.set(url, e);
}

// evict drops the least recently used tiles that nothing pins and that are not
// kept, until the cache is within its cap. A pinned tile stays even over the cap.
function evict() {
  if (held <= cacheBytes) return;
  for (const [url, e] of decoded) {
    if (held <= cacheBytes) break;
    if (e.keep || pins.has(url)) continue;
    decoded.delete(url);
    held -= e.bytes;
  }
}

function pin(urls) {
  for (const u of urls) pins.set(u, (pins.get(u) || 0) + 1);
}

function unpin(urls) {
  for (const u of urls) {
    const n = (pins.get(u) || 0) - 1;
    if (n > 0) pins.set(u, n);
    else pins.delete(u);
  }
}

const DEFAULT_HOLDER = {};
function holderOf(view) {
  return (view && view.holder) || DEFAULT_HOLDER;
}

// geometry derives everything a view draws from: the level, the frame-to-device
// mapping and the tile index range that touches the visible part. Null for an
// empty view or a view without a positive scale.
function geometry(set, view) {
  if (!set || !view) return null;
  const dpr = view.dpr > 0 ? view.dpr : 1;
  const src = view.src || { x: 0, y: 0, w: FRAME, h: FRAME };
  if (!(view.w > 0 && view.h > 0 && src.w > 0 && src.h > 0 && view.scale > 0)) return null;
  const level = tileLevel(set, view);
  const kx = (view.w * dpr) / src.w; // device px per frame px
  const ky = (view.h * dpr) / src.h;
  const F = 2 ** level * set.upp / view.scale; // frame px per level-`level` px
  const tf = set.tile * F; // frame px per tile
  return {
    level,
    dpr,
    src,
    kx,
    ky,
    tf,
    ox: Math.round(view.x * dpr - src.x * kx), // the frame's origin in device px (devX)
    oy: Math.round(view.y * dpr - src.y * ky),
    x0: Math.max(0, Math.floor(src.x / tf)),
    x1: Math.ceil((src.x + src.w) / tf),
    y0: Math.max(0, Math.floor(src.y / tf)),
    y1: Math.ceil((src.y + src.h) / tf),
  };
}

// tileLevel is the coarsest level whose pixels are no larger than the device
// pixels the view draws them at (on both axes), clamped to the set's levels.
// The view's scale and the level-0 upp fix the frame-to-pixel ratio.
export function tileLevel(set, view) {
  const dpr = view.dpr > 0 ? view.dpr : 1;
  const src = view.src || { x: 0, y: 0, w: FRAME, h: FRAME };
  const k = Math.max((view.w * dpr) / src.w, (view.h * dpr) / src.h);
  if (!(k > 0) || !(view.scale > 0)) return set.levels - 1;
  // Largest L with 2^L * upp / scale <= 1 / k, i.e. level px <= device px.
  const want = Math.floor(Math.log2(view.scale / (set.upp * k)) + 1e-9);
  return Math.min(set.levels - 1, Math.max(0, want));
}

// devX/devY: the device-px edge of tile edge index k (k * tf in frame px), counted from
// the frame's rounded origin: it depends on the zoom but not on the pan. Two neighbours
// share the same k, so they share the same device edge.
function devX(g, k) {
  return g.ox + Math.round(k * g.tf * g.kx);
}

function devY(g, k) {
  return g.oy + Math.round(k * g.tf * g.ky);
}

// visibleTiles lists the tiles at the view's level that touch the visible part
// and exist in the pyramid (a missing tile is transparent, never a fallback).
function visibleTiles(set, g) {
  const out = [];
  for (let ty = g.y0; ty < g.y1; ty++) {
    for (let tx = g.x0; tx < g.x1; tx++) {
      const key = `${tx}_${ty}`;
      if (!set.have[g.level].has(key)) continue;
      const dx0 = devX(g, tx);
      const dx1 = devX(g, tx + 1);
      const dy0 = devY(g, ty);
      const dy1 = devY(g, ty + 1);
      if (dx1 <= dx0 || dy1 <= dy0) continue;
      out.push({ tx, ty, key, dx0, dx1, dy0, dy1 });
    }
  }
  return out;
}

// coarserFallback finds the nearest coarser decoded tile covering tile (tx, ty)
// of level g.level: the ancestor's sub-rect, in its px. Null when no ancestor is
// decoded yet. An ancestor missing from the pyramid is skipped, not final.
function coarserFallback(set, g, tx, ty) {
  for (let m = g.level + 1; m < set.levels; m++) {
    const div = 2 ** (m - g.level);
    const ax = Math.floor(tx / div);
    const ay = Math.floor(ty / div);
    const key = `${ax}_${ay}`;
    if (!set.have[m].has(key)) continue; // absent here: a coarser level may still cover it
    const entry = decoded.get(tileURL(set, m, key));
    if (!entry) continue;
    touch(entry.url);
    const sub = set.tile / div;
    return {
      entry,
      sx: (tx - ax * div) * sub,
      sy: (ty - ay * div) * sub,
      sw: sub,
      sh: sub,
    };
  }
  return null;
}

// drawTiles draws the frame part of view (see the header) into ctx, from the
// tile set. It starts the loads it needs, and it returns true when anything was
// drawn. Tiles still loading show their nearest coarser decoded tile; onTilesChanged
// tells the view when they arrive.
export function drawTiles(ctx, set, view) {
  if (!set || set.gen !== generation) return false;
  const g = geometry(set, view);
  if (!g) return false;
  const used = [];
  let drew = false;
  for (const t of visibleTiles(set, g)) {
    const url = tileURL(set, g.level, t.key);
    used.push(url);
    const dx = t.dx0 / g.dpr;
    const dy = t.dy0 / g.dpr;
    const dw = (t.dx1 - t.dx0) / g.dpr;
    const dh = (t.dy1 - t.dy0) / g.dpr;
    const own = decoded.get(url);
    if (own) {
      touch(url);
      ctx.drawImage(own.img, 0, 0, own.img.width, own.img.height, dx, dy, dw, dh);
      drew = true;
      continue;
    }
    startTile(set, g.level, t.key, false);
    // view.exact (a video export frame, after neededReady): no coarser fallback, so a
    // frame never shows a blurrier tile than the one it asked for. A tile that
    // failed or is missing draws nothing there.
    const fb = view.exact ? null : coarserFallback(set, g, t.tx, t.ty);
    if (fb) {
      used.push(fb.entry.url);
      ctx.drawImage(fb.entry.img, fb.sx, fb.sy, fb.sw, fb.sh, dx, dy, dw, dh);
      drew = true;
    }
  }
  // Re-pin what this draw used, so the next eviction keeps it.
  const holder = holderOf(view);
  unpin(set.pinned.get(holder) || []);
  set.pinned.set(holder, used);
  pin(used);
  return drew;
}

// neededReady resolves once every tile the view needs at its exact level is
// decoded (a tile that failed or is missing from the pyramid counts as done).
// The tiles are pinned while it waits and until the holder's next drawTiles. A
// video export awaits it before each frame, and drawTiles then draws exactly
// those tiles.
export function neededReady(set, view) {
  if (!set || set.gen !== generation) return Promise.resolve();
  const g = geometry(set, view);
  if (!g) return Promise.resolve();
  const tiles = visibleTiles(set, g);
  const urls = tiles.map((t) => tileURL(set, g.level, t.key));
  pin(urls);
  // Once settled, the pin passes to the holder (its next drawTiles releases it), so
  // the frame that awaited these tiles still finds them when it draws.
  const holder = holderOf(view);
  const hand = () => {
    set.pinned.set(holder, (set.pinned.get(holder) || []).concat(urls));
    pin(urls);
    unpin(urls);
  };
  return Promise.all(tiles.map((t) => startTile(set, g.level, t.key, false))).then(hand, hand);
}

// onTilesChanged subscribes fn to "new tiles arrived" (a tile decoded). Calls
// are coalesced: one call per turn of the event loop, however many tiles
// arrived. Returns the unsubscribe function.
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
    for (const fn of [...listeners]) fn();
  }, 0);
}

// invalidateTiles drops every tile set and decoded tile. Views reload their set
// on their next repaint (the same signal as invalidateRadarImages).
export function invalidateTiles() {
  generation++;
  sets.clear();
  decoded.clear();
  loading.clear();
  failed.clear();
  pins.clear();
  held = 0;
  scheduleNotify();
}

// reloadTileSet: the current set for a stale one (same map and section), or null when
// the map has no tiles any more.
export function reloadTileSet(set) {
  return loadTileSet(set.base, set.section);
}

// releaseTiles(set, holder) drops the pins a holder's last neededReady or drawTiles
// left on a set, so the tiles are evictable again. A holder that will not draw again
// (the pack stage's first-view wait) calls it once its wait has settled.
export function releaseTiles(set, holder) {
  if (!set || !holder) return;
  unpin(set.pinned.get(holder) || []);
  set.pinned.delete(holder);
}

// isCurrentSet: a set read after the last invalidateTiles (a stale one draws nothing,
// so a view reloads its set when the pack is extracted again).
export function isCurrentSet(set) {
  return !!set && set.gen === generation;
}

// cacheStats reports the decoded tile count and bytes (diagnostics and tests).
export function cacheStats() {
  return { tiles: decoded.size, bytes: held };
}
