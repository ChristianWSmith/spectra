import { invalidateTiles } from './radartiles.js';

// Side, in logical units, of the square the overview transform is defined on
// (see makeTransform). Mirrors mapFrame in internal/mappack/zonesuffix.go.
const MAP_FRAME = 1024;

// Shared world↔image transform for map-pack consumers (heatmap layer,
// round-compare ghost, any overlay). World coords are CS2 Z-up units; the
// radar image is a top-down X/Y projection with inverted Y — formula:
// px=(wx-pos_x)/scale, py=(pos_y-wy)/scale.
//
// This is THE pack→transform reader: multi-floor packs ride along on the
// same call. `meta.layers` (when present) come back as `out.layers` —
// one entry per radar panel, default first — each carrying its world-Z
// band, display name, image file/size, and its own `tf` (a full
// per-layer transform when meta.layers[i].transform is a complete
// {pos_x,pos_y,scale} override, else the pack's shared transform —
// layers INHERIT by default, per the pack contract). A pack without `layers` builds no
// `layers` key — consumers treat that as one default layer (renderer.js
// synthesizes the single panel; today's single-layer behavior is
// untouched).
export function makeTransform(meta) {
  const t = meta && meta.transform;
  // The frame is the constant square, not the texture's size: the overview
  // transform is defined on it whatever the radar image's size.
  const w = MAP_FRAME;
  const h = MAP_FRAME;
  if (!t) return null;
  const mk = (posX, posY, scale, mw = w, mh = h) => ({
    posX,
    posY,
    scale,
    width: mw,
    height: mh,
    toImage(x, y) {
      return { x: (x - posX) / scale, y: (posY - y) / scale };
    },
    toWorld(px, py) {
      return { x: px * scale + posX, y: posY - py * scale };
    },
  });
  const shared = mk(t.pos_x, t.pos_y, t.scale);
  const out = {
    posX: shared.posX,
    posY: shared.posY,
    scale: shared.scale,
    width: w,
    height: h,
    toImage: shared.toImage,
    toWorld: shared.toWorld,
  };
  // Additive optional keys — a pack without them is the single-layer
  // layout (the contract lives in frontend/public/maps/README.md). Stale
  // elevation keys (`elevation_regions`, top-level or per layer) are
  // deliberately NOT read: elevation marks come from the learned floors.
  if (Array.isArray(meta.layers) && meta.layers.length) {
    out.layers = meta.layers.map((l) => {
      const lw = (l && Number.isFinite(l.width) && l.width) || w;
      const lh = (l && Number.isFinite(l.height) && l.height) || h;
      // Per-layer transform override: ONLY a complete, finite
      // {pos_x, pos_y, scale} replaces the shared transform — a partial
      // or malformed override inherits the shared transform (a half-
      // applied transform would silently misplace the layer; inheritance
      // is the documented default, not a guess).
      let tf = shared;
      const o = l && l.transform;
      if (
        o &&
        Number.isFinite(o.pos_x) &&
        Number.isFinite(o.pos_y) &&
        Number.isFinite(o.scale) &&
        o.scale > 0
      ) {
        tf = mk(o.pos_x, o.pos_y, o.scale, lw, lh);
      }
      return {
        id: (l && l.id) || 'default',
        name: (l && l.name) || null,
        file: (l && l.file) || null,
        width: lw,
        height: lh,
        zMin: l && Number.isFinite(l.z_min) ? l.z_min : null,
        zMax: l && Number.isFinite(l.z_max) ? l.z_max : null,
        tf,
      };
    });
  }
  return out;
}

// Load a map pack: the user-extracted pack (from the local CS2 install,
// served at /api/mappack/) wins over the bundled copy at /maps/. The
// bundle ships numeric metadata only (a transform-only meta.json, e.g.
// de_mirage) — no radar art ever ships (frontend/public/maps/README.md).
// Returns { meta, transform, base } or null when neither source has the
// map; callers then fall back to a plain world-coordinate grid.
// base is the URL prefix for meta.radar.file.
// loadMapNotice is one map's content notice, as the asset route answers it
// (/api/mappack/<map>/notice.json: the pack on disk, its stored extractor
// version — a pack an older Spectra wrote reads stale — and the CS2 install).
// Returns {kind, name, missing, stale} or null when the map needs no notice;
// a failed read is null (no notice), never an error.
export async function loadMapNotice(map) {
  if (!map) return null;
  try {
    const res = await fetch(`/api/mappack/${encodeURIComponent(map)}/notice.json`);
    if (!res.ok) return null;
    const doc = await res.json();
    return doc.notice || null;
  } catch {
    return null;
  }
}

export async function loadMapPack(map) {
  if (!map) return null;
  const enc = encodeURIComponent(map);
  for (const base of [`/api/mappack/${enc}`, `/maps/${enc}`]) {
    try {
      const res = await fetch(`${base}/meta.json`);
      if (!res.ok) continue;
      const meta = await res.json();
      return { meta, transform: makeTransform(meta), base };
    } catch {
      // try the next source
    }
  }
  return null;
}

// Per-map cache of loadMapPack's promise, for the panels that mount often
// (ZonesRadar, HeatmapCard): a remount of the same map reuses the parsed pack
// instead of re-reading meta.json. A null or rejected load is dropped at once,
// so the next call retries. Every consumer calls invalidateCachedMapPacks()
// from its onAssetsChanged listener (the pack files are written by the
// extractor and announced there), before it bumps its own packTick.
const packCache = new Map();

export function loadCachedMapPack(map) {
  if (!map) return Promise.resolve(null);
  const hit = packCache.get(map);
  if (hit) return hit;
  const p = loadMapPack(map);
  packCache.set(map, p);
  const drop = () => {
    if (packCache.get(map) === p) packCache.delete(map);
  };
  p.then((v) => {
    if (!v) drop();
  }, drop);
  return p;
}

export function invalidateCachedMapPacks() {
  packCache.clear();
}

// Decoded radar images, per URL (the same Image source the radar always drew:
// no resampling, no re-encode). Cleared with the pack cache on the same signal,
// since an extraction can rewrite the file behind an unchanged URL. A failed
// decode is dropped so a retry decodes again.
const radarImages = new Map();

export function loadRadarImage(src) {
  const hit = radarImages.get(src);
  if (hit) return hit;
  const img = new Image();
  img.src = src;
  const p = img.decode().then(
    () => img,
    (e) => {
      if (radarImages.get(src) === p) radarImages.delete(src);
      throw e;
    },
  );
  radarImages.set(src, p);
  return p;
}

export function invalidateRadarImages() {
  radarImages.clear();
  // The radar tile pyramid is rewritten by the same extraction: drop it too.
  invalidateTiles();
}
