// radarsurface.js: the map picture of the radar surfaces (the heatmap layer, the
// zones radar, the zone set editor). The picture is the map's tiles (radartiles.js);
// a map or layer without tiles has NO picture, and every view then shows the same
// plain backdrop (fillNoPicture) with the line "No picture for this map.". This module
// maps a surface's backing store onto the tile frame, so the views share one answer for
// the section, the visible window and the settle rule.
//
// A surface draws the live floor's image space (W x H, the layer's own size) at
// backing px: image x lands at dx + x * kx, image y at dy + y * ky. The tile frame is
// that same image space, and `scale` is the live layer's world units per px (the
// pack transform's scale, or the layer's override), so a tile's world extent matches
// the overlay's mapping.
//
// Use (a view that repaints when tiles arrive):
//   const holder = {};
//   const off = onTilesChanged(() => repaint());          // in an effect, unsubscribe on cleanup
//   loadSurfaceTiles(base, tileSection(layer), () => paramsFor(holder)).then((set) => ...);
//   // in draw(): if (set) drawSurfaceTiles(ctx, set, paramsFor(holder)) else fillNoPicture(...)
//
// Run the tests: node --test src/lib/radarsurface.test.js (from frontend/)

import { loadTileSet, drawTiles, neededReady, viewSharp, onTilesChanged, isCurrentSet } from './radartiles.js';

// The backdrop of a surface with no picture: the stage colour the views already draw
// behind the tiles (the replay's grid stage, the export's backdrop).
export const NO_PICTURE_BACKDROP = '#0a0d12';

// fillNoPicture paints the backdrop over the rect (x, y, w, h) of ctx: the frame of a
// map that has no picture. The caller draws the players, zones and labels on top.
export function fillNoPicture(ctx, x, y, w, h) {
  ctx.save();
  ctx.fillStyle = NO_PICTURE_BACKDROP;
  ctx.fillRect(x, y, w, h);
  ctx.restore();
}

// The tile section of a map layer: its verticalsections name ("default" for the main
// level, "lower" for an overview section). A pack without layers has one level,
// "default" (makeTransform gives every layer an id, and the default one is "default").
export function tileSection(layer) {
  return layer && layer.id ? layer.id : 'default';
}

// tileView maps the visible part of a surface onto the tile frame. params:
//   kx, ky   backing px per image px (the surface's zoom included)
//   dx, dy   backing px of the image origin (its pan included)
//   bw, bh   the backing store, in backing px
//   W, H     the live layer's image size (the tile frame)
//   scale    world units per image px (the live layer's transform scale)
//   holder   the view's own pin holder (radartiles.js)
// Returns the drawTiles view: the visible window in image px as src, and the backing
// rect that window occupies, at dpr 1 (the surfaces draw in backing px). Null when
// nothing of the frame is visible.
export function tileView({ kx, ky, dx, dy, bw, bh, W, H, scale, holder }) {
  if (!(kx > 0 && ky > 0 && bw > 0 && bh > 0 && W > 0 && H > 0 && scale > 0)) return null;
  const x0 = Math.max(0, (0 - dx) / kx);
  const x1 = Math.min(W, (bw - dx) / kx);
  const y0 = Math.max(0, (0 - dy) / ky);
  const y1 = Math.min(H, (bh - dy) / ky);
  if (!(x1 > x0 && y1 > y0)) return null;
  const src = { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
  return {
    x: dx + src.x * kx,
    y: dy + src.y * ky,
    w: src.w * kx,
    h: src.h * ky,
    dpr: 1,
    scale,
    src,
    holder,
  };
}

// drawSurfaceTiles draws the visible tiles of a surface into its backing-px ctx.
// Returns true when anything was drawn (false: nothing visible, or no tiles drawn yet).
export function drawSurfaceTiles(ctx, set, params) {
  const view = tileView(params);
  if (!view) return false;
  return drawTiles(ctx, set, view);
}

// settleSurfaceTiles resolves once the tiles of params' view are ready (or failed), and
// once paint() has drawn the canvas with them. The Save path awaits it, so the saved
// picture is the sharp one. paint is the view's synchronous draw: a repaint is scheduled
// (rAF) and would land after the Save, and onTilesChanged is itself deferred, so the
// settle draws now.
// paramsOf is read at each pass (the view may have moved while the tiles loaded): after the
// paint, the painted view is checked, and the wait starts again until it is sharp. A limit
// (SETTLE_PASSES) bounds it, so a view that keeps moving cannot hold a Save for ever.
const SETTLE_PASSES = 4;
export async function settleSurfaceTiles(set, paramsOf, paint) {
  for (let pass = 0; pass < SETTLE_PASSES; pass++) {
    await neededReady(set, tileView(paramsOf()));
    if (paint) paint();
    const now = tileView(paramsOf());
    if (!now || viewSharp(set, now)) return;
  }
}

// loadSurfaceTiles resolves the tile set of base/section once it has answered and the
// tiles paramsOf() needs at this moment are ready (or failed). It resolves null when
// the map has no tiles. paramsOf runs when the set answers, so it reads the surface's
// current geometry; a caller drops the answer when its own map or layer moved on.
export function loadSurfaceTiles(base, section, paramsOf) {
  // A set invalidated while it answered, or while its visible tiles loaded, is read again: an
  // invalidation sends no further tile change, so the load itself must not hand out a stale set.
  return loadTileSet(base, section).then((set) => {
    if (!set) return null;
    if (!isCurrentSet(set)) return loadSurfaceTiles(base, section, paramsOf);
    return neededReady(set, tileView(paramsOf())).then(() =>
      isCurrentSet(set) ? set : loadSurfaceTiles(base, section, paramsOf),
    );
  });
}

// followSurfaceTiles keeps a view's tile set current. When the tiles change (an invalidation: the
// high-res setting, a render, an extraction) and the held set is stale or null, load() reads the
// view's set again and put() receives it (null: no picture). load() resolves undefined when the
// view moved on (another map or layer): that answer is dropped. A held set that is still loading
// (undefined) is left to its own load, which answers with the current tiles. A failed load puts
// null, so the next change tries again. Returns the unsubscribe function, for an effect's cleanup.
export function followSurfaceTiles(get, put, load) {
  let alive = true;
  const off = onTilesChanged(() => {
    const cur = get();
    if (!alive || cur === undefined) return;
    if (cur && isCurrentSet(cur)) return;
    const hold = () => alive && get() === cur;
    load().then(
      (next) => {
        if (next !== undefined && hold()) put(next);
      },
      () => {
        if (hold()) put(null);
      },
    );
  });
  return () => {
    alive = false;
    off();
  };
}
