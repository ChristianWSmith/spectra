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

// Drawing (the layers rule). drawTiles picks the coarsest level whose pixels are still no
// larger than the device pixels, and draws the visible tiles of that level. Each device-px
// area gets exactly ONE source, so levels never stack (tile edges are half-transparent):
//  - a wanted tile that is decoded is drawn at once, except where this view shows a coarser
//    tile over it and the group of wanted tiles inside that coarse tile is still loading: the
//    coarse tile holds until every visible wanted tile in its group is decoded, failed or
//    missing from the pyramid, then the area switches at once. A group of 4 or of 16 (a jump
//    over two levels) waits the same way.
//  - a wanted tile that is not decoded is covered by the finer tiles this view shows inside it
//    (a zoom out keeps them on screen until the coarse tile is decoded), recursively, and the
//    rest by the nearest coarser decoded tile (a sub-rect of it). Pieces never overlap.
//  - a tile missing from the pyramid draws nothing and counts as ready; a failed tile does not
//    hold its group, and only its own area keeps the coarser picture.
// "What this view shows" is the memory a holder keeps per set: the sources its last draw used
// (set.pinned, a list of { url, level, kx, ky }). It is per holder and per set, and it is
// dropped by releaseTiles, and with the set on invalidateTiles. A sharp tile this holder
// already shows stays sharp (no hold, no step back when a neighbour comes into view). A wanted
// tile still loading is pinned with the rest, but is not counted as shown (drawn: false).
// Loads: a draw starts only the visible wanted tiles, never tiles of another level, so a fast
// zoom through many levels queues no unwanted loads here (the browser's own decode queue is the
// only other queue). Edges: an edge is k * tile * 2^level level-0 px mapped to device px by one
// formula (edgeX/edgeY), so two tiles of different levels that meet share the same device px
// and the grid is rigid at one zoom: a slow pan moves whole px and never changes a tile's width.
// Coordinates passed to ctx are CSS px (device px / dpr), so the ctx must carry the dpr
// transform the way drawRadar does; a ctx without it (export at dpr 1) passes dpr 1.
// Cost: a draw allocates per visible tile and per holder-shown tile only, never per tile of the
// pyramid.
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
// px RGBA tile is 1 MB, and a 4K frame shows about 50 tiles at its level, so
// the cap holds that frame, its coarser fallbacks and the tiles just panned
// past. Tiles the last drawTiles drew and tiles a pending neededReady waits on
// are pinned and never evicted, so a frame keeps its pixels even when it needs
// more than the cap. The two coarsest levels of each set are loaded with the
// set and kept (a few tiles), so a fallback always exists.
//
// Exact draws. view.exact (set by a video export, which awaited neededReady before
// the frame) draws only tiles that are decoded: no coarser fallback, so no frame
// carries a blurrier tile. A tile that failed is retried by exactTilesReady (the export
// frame wait): after two retries it draws the nearest coarser tile that decodes, the same on
// every run; with none, its rect stays empty, and the export is told once (see exactTilesReady).
//
// Holders. A view passes view.holder (any object, one per view instance; default
// a shared holder) so that its pins are its own: two views on one set keep their
// own tiles pinned, and one view's draw never releases the other's. A holder that
// stops drawing releases its pins with releaseTiles.
//
// Invalidation. invalidateTiles() drops every set and decoded tile, the same
// signal the views' onAssetsChanged handlers send when an extraction or a render rewrites
// the pack files. The pack files keep their paths, so every URL carries a token: a
// per-page-load value and the generation the set was read under (`?v=`). The index and
// all its tiles share the set's token; after an invalidation the same tile is asked for
// under a new URL, so the web view's image cache can never answer it with an old picture.
// The index is fetched with no-store. A set read before the invalidation is stale: its
// draws and waits do nothing (no loads, no pins), so it can never unpin what a new set
// pinned. The onTilesChanged listeners are told, so a view on screen reloads its set
// (reloadTileSet).
//
// Run the tests: node --test src/lib/radartiles.test.js (from frontend/)

// The overview frame in radar px (Valve's 1024 x 1024). A view
// without src draws this whole frame.
export const FRAME = 1024;

// Default cap on decoded tile bytes (see the Memory note above).
export const DEFAULT_CACHE_BYTES = 256 * 1024 * 1024;

let cacheBytes = DEFAULT_CACHE_BYTES;

// The image loader: a URL to a decoded image-like (width, height, drawable).
// Tests replace it; the default is an <img> that decodes.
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
// pageToken is new on every page load: a picture of an earlier page (the web view's image cache
// outlives a reload) never answers a URL of this one.
const pageToken = Math.random().toString(36).slice(2, 10) + Date.now().toString(36);
const listeners = new Set();
let notifyQueued = false;

// loadTileSet resolves the tile set of one section of one map, or null when the
// pack has no index.json for it (a 404 is normal: a map without tiles). base is
// the pack URL prefix, e.g. /api/mappack/de_dust2; the index is
// <base>/tiles/<section>/index.json. Cached per URL; a null answer is cached too
// until invalidateTiles(), while a network failure is retried on the next call.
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

// TILE_INDEX_VERSION is the index.json format (the "version" key; Go's
// radartiles.IndexVersion). A set without the key reads as 1. Another number is
// an unusable set: buildSet answers null and says why on the console.
export const TILE_INDEX_VERSION = 1;

// buildSet validates an index.json document and starts the coarsest levels'
// loads. A malformed document, or one of another index version, answers null
// (no usable tiles).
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
    token, // the URL token of its index and tiles (see invalidateTiles)
    pinned: new Map(), // holder -> draw entries that holder's last drawTiles (or neededReady) used
    gone: new Map(), // tile url -> its stand-in (or null) once it failed for good (exactTilesReady)
    subs: new Map(), // holder -> (tile url -> stand-in) for an exact frame's failed tiles (exactTilesReady)
  };
  for (let l = Math.max(0, levels - 2); l < levels; l++) {
    for (const key of have[l]) startTile(set, l, key, true);
  }
  return set;
}

function tileURL(set, level, key) {
  return `${set.dir}/${level}/${key}.webp?v=${set.token}`;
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

// pinEntries / unpinEntries pin the tiles of a list of draw entries ({ url, level, kx, ky }).
function pinEntries(list) {
  for (const e of list) pins.set(e.url, (pins.get(e.url) || 0) + 1);
}

function unpinEntries(list) {
  for (const e of list) {
    const n = (pins.get(e.url) || 0) - 1;
    if (n > 0) pins.set(e.url, n);
    else pins.delete(e.url);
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
    tile: set.tile,
    dxu: (kx * set.upp) / view.scale, // device px per level-0 px
    dyu: (ky * set.upp) / view.scale,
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

// edgeX/edgeY: the device-px edge of tile edge k at `level`, counted from the frame's
// rounded origin. The edge is k * tile * 2^level level-0 px, so every level maps the
// same frame edge to the same device px: a fine tile and the coarse tile beside it
// share their edge exactly, whatever the zoom (no seams between levels).
function edgeX(g, level, k) {
  return g.ox + Math.round(k * g.tile * 2 ** level * g.dxu);
}

function edgeY(g, level, k) {
  return g.oy + Math.round(k * g.tile * 2 ** level * g.dyu);
}

// visibleTiles lists the tiles at the view's level that touch the visible part
// and exist in the pyramid (a missing tile is transparent, never a fallback).
function visibleTiles(set, g) {
  const out = [];
  for (let ty = g.y0; ty < g.y1; ty++) {
    for (let tx = g.x0; tx < g.x1; tx++) {
      const key = `${tx}_${ty}`;
      if (!set.have[g.level].has(key)) continue;
      const dx0 = edgeX(g, g.level, tx);
      const dx1 = edgeX(g, g.level, tx + 1);
      const dy0 = edgeY(g, g.level, ty);
      const dy1 = edgeY(g, g.level, ty + 1);
      if (dx1 <= dx0 || dy1 <= dy0) continue;
      out.push({ tx, ty, key, dx0, dx1, dy0, dy1 });
    }
  }
  return out;
}

// nearestCoarse finds the nearest coarser decoded tile covering tile (kx, ky) of
// `level`: the ancestor's sub-rect, in its px. Null when no ancestor is decoded.
// An ancestor missing from the pyramid is skipped, not final.
function nearestCoarse(set, level, kx, ky) {
  for (let m = level + 1; m < set.levels; m++) {
    const div = 2 ** (m - level);
    const ax = Math.floor(kx / div);
    const ay = Math.floor(ky / div);
    const key = `${ax}_${ay}`;
    if (!set.have[m].has(key)) continue; // absent here: a coarser level may still cover it
    const entry = decoded.get(tileURL(set, m, key));
    if (!entry) continue;
    touch(entry.url);
    const sub = set.tile / div;
    return {
      entry,
      level: m,
      kx: ax,
      ky: ay,
      sx: (kx - ax * div) * sub,
      sy: (ky - ay * div) * sub,
      sw: sub,
      sh: sub,
    };
  }
  return null;
}

// drawPiece draws the source rect (sx, sy, sw, sh) of a decoded tile into the device-px
// rect [x0, x1) x [y0, y1) of the view. Returns true (something was drawn).
function drawPiece(ctx, g, entry, sx, sy, sw, sh, x0, x1, y0, y1) {
  ctx.drawImage(entry.img, sx, sy, sw, sh, x0 / g.dpr, y0 / g.dpr, (x1 - x0) / g.dpr, (y1 - y0) / g.dpr);
  return true;
}

// remember records what a holder drew: its pins move to the new list (the next draw
// reads it as "what is on screen").
function remember(set, view, used) {
  const holder = holderOf(view);
  unpinEntries(set.pinned.get(holder) || []);
  set.pinned.set(holder, used);
  pinEntries(used);
}

// drawExact draws the awaited tiles only (view.exact): decoded tiles at the view's
// level, no coarser fallback, no stand-ins. A failed or missing tile leaves its rect empty.
function drawExact(ctx, set, g, view) {
  const used = [];
  let drew = false;
  const subs = set.subs.get(holderOf(view));
  for (const t of visibleTiles(set, g)) {
    const url = tileURL(set, g.level, t.key);
    used.push({ url, level: g.level, kx: t.tx, ky: t.ty });
    const own = decoded.get(url);
    if (own) {
      touch(url);
      drawPiece(ctx, g, own, 0, 0, own.img.width, own.img.height, t.dx0, t.dx1, t.dy0, t.dy1);
      drew = true;
      continue;
    }
    startTile(set, g.level, t.key, false);
    // A tile that failed for good (exactTilesReady) draws its stand-in, if one decoded.
    const pick = subs && subs.get(url);
    const e = pick && decoded.get(pick.url);
    if (e) {
      drawPiece(ctx, g, e, pick.sx, pick.sy, pick.sw, pick.sh, t.dx0, t.dx1, t.dy0, t.dy1);
      used.push(pick);
      drew = true;
    }
  }
  remember(set, view, used);
  return drew;
}

// heldAncestor: the coarse tile this holder shows over tile (tx, ty) of `level` while
// the group it belongs to is still waiting (see drawTiles). Null when none holds.
function heldAncestor(set, level, tx, ty, shown, waiting) {
  for (let m = level + 1; m < set.levels; m++) {
    const div = 2 ** (m - level);
    const ax = Math.floor(tx / div);
    const ay = Math.floor(ty / div);
    const url = tileURL(set, m, `${ax}_${ay}`);
    if (!shown.has(url) || !(waiting.get(url) > 0)) continue;
    const entry = decoded.get(url);
    if (!entry) continue;
    touch(url);
    const sub = set.tile / div;
    return {
      entry,
      level: m,
      kx: ax,
      ky: ay,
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
// drawn. Each device-px area gets exactly one source (the layers rule in the header):
//  - a decoded wanted tile is drawn, unless this holder shows a coarser tile over it
//    whose group of visible wanted tiles is still loading (the coarse one holds);
//  - a tile not decoded is covered by the finer tiles this holder shows inside it
//    (a zoom out), each recursively, and the rest by the nearest coarser decoded tile.
// Tiles missing from the pyramid draw nothing (ready at once).
export function drawTiles(ctx, set, view) {
  if (!set || set.gen !== generation) return false;
  const g = geometry(set, view);
  if (!g) return false;
  if (view.exact) return drawExact(ctx, set, g, view);
  const L = g.level;
  // What this holder showed last draw: its own urls, and the finer cells (level:key)
  // that contain a tile it showed, up to the wanted level.
  const prev = set.pinned.get(holderOf(view)) || [];
  const shown = new Set();
  const finer = new Set();
  for (const e of prev) {
    if (e.drawn === false) continue; // a load this holder waits for, not on screen
    shown.add(e.url);
    if (e.level < L) {
      for (let m = e.level + 1; m <= L; m++) {
        const d = 2 ** (m - e.level);
        finer.add(`${m}:${Math.floor(e.kx / d)}_${Math.floor(e.ky / d)}`);
      }
    }
  }
  const vis = visibleTiles(set, g);
  // waiting: per coarse tile the holder shows, how many visible wanted tiles inside it
  // are not ready yet. Its group switches only when that count is zero.
  const waiting = new Map();
  for (const t of vis) {
    const url = tileURL(set, L, t.key);
    if (decoded.has(url) || failed.has(url)) continue;
    for (let m = L + 1; m < set.levels; m++) {
      const div = 2 ** (m - L);
      const au = tileURL(set, m, `${Math.floor(t.tx / div)}_${Math.floor(t.ty / div)}`);
      if (shown.has(au)) waiting.set(au, (waiting.get(au) || 0) + 1);
    }
  }
  const used = [];
  let drew = false;
  // cover draws the device rect of tile (m, kx, ky) with exactly one source.
  const cover = (m, kx, ky) => {
    const key = `${kx}_${ky}`;
    const finerInside = m > 0 && finer.has(`${m}:${key}`);
    if (!set.have[m].has(key)) {
      // Missing from the pyramid: transparent, but a finer tile this holder showed inside it still counts.
      if (finerInside) for (let dy = 0; dy < 2; dy++) for (let dx = 0; dx < 2; dx++) cover(m - 1, 2 * kx + dx, 2 * ky + dy);
      return;
    }
    const x0 = edgeX(g, m, kx);
    const x1 = edgeX(g, m, kx + 1);
    const y0 = edgeY(g, m, ky);
    const y1 = edgeY(g, m, ky + 1);
    if (x1 <= x0 || y1 <= y0) return;
    const url = tileURL(set, m, key);
    const own = decoded.get(url);
    if (own) {
      touch(url);
      drawPiece(ctx, g, own, 0, 0, own.img.width, own.img.height, x0, x1, y0, y1);
      used.push({ url, level: m, kx, ky });
      drew = true;
      return;
    }
    if (finerInside) {
      for (let dy = 0; dy < 2; dy++) {
        for (let dx = 0; dx < 2; dx++) cover(m - 1, 2 * kx + dx, 2 * ky + dy);
      }
      return;
    }
    const fb = nearestCoarse(set, m, kx, ky);
    if (!fb) return;
    drawPiece(ctx, g, fb.entry, fb.sx, fb.sy, fb.sw, fb.sh, x0, x1, y0, y1);
    used.push({ url: fb.entry.url, level: fb.level, kx: fb.kx, ky: fb.ky });
    drew = true;
  };
  for (const t of vis) {
    const url = tileURL(set, L, t.key);
    const own = decoded.get(url);
    if (own) {
      // A hold can only come from a group still waiting: with none, skip the lookup.
      const hold = shown.has(url) || waiting.size === 0 ? null : heldAncestor(set, L, t.tx, t.ty, shown, waiting);
      if (hold) {
        drawPiece(ctx, g, hold.entry, hold.sx, hold.sy, hold.sw, hold.sh, t.dx0, t.dx1, t.dy0, t.dy1);
        used.push({ url: hold.entry.url, level: hold.level, kx: hold.kx, ky: hold.ky });
        drew = true;
      } else {
        touch(url);
        drawPiece(ctx, g, own, 0, 0, own.img.width, own.img.height, t.dx0, t.dx1, t.dy0, t.dy1);
        used.push({ url, level: L, kx: t.tx, ky: t.ty });
        drew = true;
      }
      continue;
    }
    if (!failed.has(url)) startTile(set, L, t.key, false);
    used.push({ url, level: L, kx: t.tx, ky: t.ty, drawn: false }); // pinned while it loads
    cover(L, t.tx, t.ty);
  }
  remember(set, view, used);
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
  const urls = tiles.map((t) => ({ url: tileURL(set, g.level, t.key), level: g.level, kx: t.tx, ky: t.ty }));
  pinEntries(urls);
  // Once settled, the pin passes to the holder (its next drawTiles releases it), so
  // the frame that awaited these tiles still finds them when it draws.
  const holder = holderOf(view);
  const hand = () => {
    set.pinned.set(holder, (set.pinned.get(holder) || []).concat(urls));
    pinEntries(urls);
    unpinEntries(urls);
  };
  return Promise.all(tiles.map((t) => startTile(set, g.level, t.key, false))).then(hand, hand);
}

// exactTilesReady(set, view, opts): the wait of a video export frame. It decodes the view's
// visible tiles like neededReady, but a tile that failed is tried again (opts.retries, default
// 2, each after a pause of opts.pauseMs, default 250). A tile that still fails takes the nearest
// coarser tile that decodes: that tile is awaited too, and drawTiles (view.exact) draws its
// sub-rect for the holder, so the frame is the same on every run. Resolves to the number of
// tiles that failed for good (their areas show the stand-in, or stay empty when no coarser
// tile decodes). Tiles that load are unchanged.
export async function exactTilesReady(set, view, opts = {}) {
  if (!set || set.gen !== generation) return 0;
  const g = geometry(set, view);
  if (!g) return 0;
  const retries = opts.retries ?? 2;
  const pauseMs = opts.pauseMs ?? 250;
  const holder = holderOf(view);
  const tiles = visibleTiles(set, g);
  const urls = tiles.map((t) => ({ url: tileURL(set, g.level, t.key), level: g.level, kx: t.tx, ky: t.ty }));
  pinEntries(urls);
  const extra = [];
  try {
    // A tile that failed for good (its retries spent) is remembered with its stand-in:
    // later frames take the stand-in at once, with no wait (forgetFailedTiles lifts it).
    const gone = set.gone;
    const fresh = tiles.filter((t) => !gone.has(tileURL(set, g.level, t.key)));
    await Promise.all(fresh.map((t) => startTile(set, g.level, t.key, false)));
    let bad = fresh.filter((t) => failed.has(tileURL(set, g.level, t.key)));
    for (let r = 0; r < retries && bad.length > 0; r++) {
      await new Promise((res) => setTimeout(res, pauseMs));
      if (set.gen !== generation) return 0;
      for (const t of bad) failed.delete(tileURL(set, g.level, t.key));
      await Promise.all(bad.map((t) => startTile(set, g.level, t.key, false)));
      bad = bad.filter((t) => failed.has(tileURL(set, g.level, t.key)));
    }
    if (set.gen !== generation) return 0;
    const subs = new Map();
    for (const t of bad) {
      const url = tileURL(set, g.level, t.key);
      const pick = await coarserStandIn(set, g.level, t);
      gone.set(url, pick);
      if (pick) extra.push(pick);
    }
    let failedCount = bad.length;
    for (const t of tiles) {
      const url = tileURL(set, g.level, t.key);
      if (!gone.has(url)) continue;
      if (!bad.includes(t)) failedCount += 1;
      const pick = gone.get(url);
      if (pick) {
        subs.set(url, pick);
        if (!extra.includes(pick)) extra.push(pick);
      }
    }
    set.subs.set(holder, subs);
    return failedCount;
  } finally {
    const list = urls.concat(extra);
    set.pinned.set(holder, (set.pinned.get(holder) || []).concat(list));
    pinEntries(list);
    unpinEntries(urls);
  }
}

// coarserStandIn awaits the nearest coarser tile of t that decodes, as a draw entry
// (sub-rect included), or null when none does.
async function coarserStandIn(set, level, t) {
  for (let m = level + 1; m < set.levels; m++) {
    const div = 2 ** (m - level);
    const ax = Math.floor(t.tx / div);
    const ay = Math.floor(t.ty / div);
    const key = `${ax}_${ay}`;
    if (!set.have[m].has(key)) continue;
    const entry = await startTile(set, m, key, false);
    if (!entry) continue;
    const sub = set.tile / div;
    return {
      url: entry.url,
      level: m,
      kx: ax,
      ky: ay,
      sx: (t.tx - ax * div) * sub,
      sy: (t.ty - ay * div) * sub,
      sw: sub,
      sh: sub,
    };
  }
  return null;
}

// forgetFailedTiles lifts the "failed for good" memory of every set: a new export may
// try those tiles once more (its first frame retries them as any tile).
export function forgetFailedTiles() {
  for (const p of sets.values()) {
    p.then((set) => {
      if (!set || !set.gone) return;
      for (const url of set.gone.keys()) failed.delete(url);
      set.gone.clear();
    });
  }
}

// viewSharp: every visible tile of the view is decoded, or failed for good (its stand-in is
// what a draw shows). The check a settle makes after its paint.
export function viewSharp(set, view) {
  if (!set || set.gen !== generation) return true;
  const g = geometry(set, view);
  if (!g) return true;
  for (const t of visibleTiles(set, g)) {
    const url = tileURL(set, g.level, t.key);
    if (!decoded.has(url) && !failed.has(url) && !set.gone.has(url)) return false;
  }
  return true;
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
// on their next repaint (the views call it on onAssetsChanged).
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
  unpinEntries(set.pinned.get(holder) || []);
  set.pinned.delete(holder);
  set.subs.delete(holder);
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
