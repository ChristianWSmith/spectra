import { inPoly } from './zonefootprint.js';

// Zone label placement for the radar overlay. Pure geometry, no DOM: the caller
// passes everything in PIXEL space and a measure function, and gets back where
// each label goes and at which font size.
//
// groups: [{ label, holes: [loop], areas: [{ loops: [loop], anchor: [x, y], size }] }]
//   loops/holes are outlines in pixel space (drawn even-odd). One group is one
//   zone name; its areas are its separate labelled areas (size: any value that
//   orders them, the largest first). A group's holes are shared by its areas.
// measure(text, px): the text width in pixels for a font of px pixels.
// dpr: device pixel ratio; the font runs from 11 css px down to 8 css px.
//
// Returns [{ g, x, y, px }]: one entry per label drawn, g the index into groups,
// (x, y) the centre of the text box, px the font size in pixels. Deterministic.

const FONT_CSS_PX = 11;
const FONT_MIN_CSS_PX = 8;
// Search stops when no remaining cell can beat the best point by this much
// (gauge units: 1 is exactly a box touching the nearest edge).
const PREC = 0.02;
// Cap on cells expanded per search: the search is a refinement, not an exact solve.
const MAX_STEPS = 600;

export function placeZoneLabels(groups, { measure, dpr = 1 }) {
  const sizes = [];
  for (let s = FONT_CSS_PX; s >= FONT_MIN_CSS_PX; s--) sizes.push(Math.round(s * dpr));
  const items = [];
  groups.forEach((g, gi) => {
    if (!g.label) return;
    let largest = -1;
    g.areas.forEach((a, ai) => {
      if (a.loops.length && (largest < 0 || a.size > g.areas[largest].size)) largest = ai;
    });
    g.areas.forEach((a, ai) => {
      if (a.loops.length) items.push({ gi, a, largest: ai === largest });
    });
  });
  items.sort((p, q) => q.a.size - p.a.size || p.gi - q.gi);

  const placed = []; // {x, y, hw, hh} of every box drawn so far
  const out = [];
  for (const it of items) {
    const g = groups[it.gi];
    const shape = { loops: it.a.loops, holes: g.holes, anchor: it.a.anchor };
    let hit = fitFont(g.label, shape, sizes, measure, placed);
    if (!hit && it.largest) {
      // The largest area of a group always keeps its label: an overlapping
      // fit, else its best-clearance point at the smallest font.
      hit = fitFont(g.label, shape, sizes, measure, []);
      if (!hit) {
        const px = sizes[sizes.length - 1];
        const hw = Math.max(1, measure(g.label, px)) / 2;
        const r = search(shape, hw, px / 2, []);
        if (r) hit = { x: r.x, y: r.y, px, hw, hh: px / 2 };
      }
    }
    if (!hit) continue;
    placed.push({ x: hit.x, y: hit.y, hw: hit.hw, hh: hit.hh });
    out.push({ g: it.gi, x: hit.x, y: hit.y, px: hit.px });
  }
  return out;
}

// translatePlacements — move placements by (dx, dy). placeZoneLabels is
// translation-equivariant (pinned by the invariance pin in
// zonelabel.test.js): feeding it the same geometry shifted by (dx, dy)
// yields exactly these placements shifted by (dx, dy).
export function translatePlacements(placed, dx, dy) {
  if (!dx && !dy) return placed;
  return placed.map((p) => ({ ...p, x: p.x + dx, y: p.y + dy }));
}

// placeZoneLabelsCached — THE pan fast path over placeZoneLabels for a
// radar whose view changes mostly by translation: the zones radar and
// the heatmap layer re-place their labels on EVERY draw, and a
// middle-drag used to re-run the whole grid search (plus a measureText
// per font step) per pointermove.
//
//   groups    the geometry at translation ZERO (the cache's base)
//   tx, ty    the current translation — the result is the base
//             placement translated by exactly (tx, ty)
//   scale     the current zoom — the base centres are scaled by it BEFORE
//             the translation, so a zoom moves the labels with the zones
//             and never re-places them (the groups are built unzoomed)
//   sig       everything else that can change the placement (the zone
//             set, the transform, the drawn scale, …) — an ARRAY, NOT the
//             zoom,
//             compared elementwise against the cached one (=== for a
//             non-array); any difference re-places
//   cache     a caller-owned slot ({ sig, dpr, placed } | null) — a
//             plain object kept as component state, never rendered.
//             null degrades to a plain placeZoneLabels call.
//
// The groups must be built WITHOUT the translation and WITHOUT the zoom on
// purpose: the invariance pin says placing them and then translating equals
// placing the translated geometry, so the search runs once per (sig, dpr)
// and a pan only shifts the boxes. A zoom is the same kind of move for the
// centres (scale), so it too reuses the placement; only the font stays put.
export function placeZoneLabelsCached(groups, { measure, dpr = 1, tx = 0, ty = 0, scale = 1, sig = null }, cache) {
  if (cache && cache.dpr === dpr && sameSig(cache.sig, sig)) {
    return translatePlacements(scalePlacements(cache.placed, scale), tx, ty);
  }
  const placed = placeZoneLabels(groups, { measure, dpr });
  if (cache) {
    cache.sig = sig;
    cache.dpr = dpr;
    cache.placed = placed;
  }
  return translatePlacements(scalePlacements(placed, scale), tx, ty);
}

// scalePlacements — scale the box CENTRES by s (the zoom) about the origin.
// The font size px is a screen size and does not scale: a zoom moves the
// labels apart, it never grows them. s === 1 returns the input unchanged.
export function scalePlacements(placed, s) {
  if (s === 1) return placed;
  return placed.map((p) => ({ ...p, x: p.x * s, y: p.y * s }));
}

// sameSig — an array sig compares elementwise (callers rebuild the array
// every draw, so its identity never holds); anything else compares ===.
function sameSig(a, b) {
  if (Array.isArray(a) && Array.isArray(b)) {
    if (a === b) return true;
    if (a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
    return true;
  }
  return a === b;
}

// fitFont: the first (largest) font size at which the label's box fits inside
// the area and clears the placed boxes; null when none does.
function fitFont(text, shape, sizes, measure, placed) {
  for (const px of sizes) {
    const hw = Math.max(1, measure(text, px)) / 2;
    const hh = px / 2;
    const r = search(shape, hw, hh, placed);
    if (r && r.v >= 1) return { x: r.x, y: r.y, px, hw, hh };
  }
  return null;
}

// search: the box centre (half sizes hw, hh) with the most room inside the
// shape, avoiding the placed boxes. The box fits at (x, y) when its clearance
// v is at least 1. The seed is the area's anchor: it is kept whenever its box
// fits. Otherwise a polylabel-style branch and bound over square cells: a cell
// is bounded by the clearance at its centre plus its half size in gauge units.
function search(shape, hw, hh, placed) {
  const { loops, holes, anchor } = shape;
  const all = [...loops, ...holes];
  const edges = [];
  for (const loop of all) for (let i = 0; i < loop.length; i++) edges.push([loop[i], loop[(i + 1) % loop.length]]);
  if (!edges.length) return null;
  const blocked = ([x, y]) => placed.some((b) => Math.abs(x - b.x) < hw + b.hw && Math.abs(y - b.y) < hh + b.hh);
  // signed clearance: positive inside the shape, its gauge distance to the nearest edge.
  const signed = ([x, y]) => {
    let inside = false;
    for (const loop of all) if (inPoly([x, y], loop)) inside = !inside;
    let d = Infinity;
    for (const [a, b] of edges) d = Math.min(d, gaugeDist(a, b, x, y, hw, hh));
    return inside ? d : -d;
  };

  const seed = anchor && !blocked(anchor) ? signed(anchor) : -Infinity;
  if (seed >= 1) return { x: anchor[0], y: anchor[1], v: seed };

  let best = null;
  const consider = (c, v) => {
    if (v > 0 && !blocked(c) && (!best || v > best.v)) best = { x: c[0], y: c[1], v };
  };
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const loop of all) {
    for (const [x, y] of loop) {
      minX = Math.min(minX, x);
      minY = Math.min(minY, y);
      maxX = Math.max(maxX, x);
      maxY = Math.max(maxY, y);
    }
  }
  const spanX = maxX - minX;
  const spanY = maxY - minY;
  const side = Math.max(Math.min(spanX, spanY), Math.max(spanX, spanY) / 8, 1e-6);
  const m = Math.min(hw, hh);
  const cells = [];
  const cell = (x, y, e) => {
    const v = signed([x, y]);
    consider([x, y], v);
    return { x, y, e, b: v + e / m };
  };
  for (let x = minX + side / 2; x < maxX + side / 2; x += side) {
    for (let y = minY + side / 2; y < maxY + side / 2; y += side) cells.push(cell(x, y, side / 2));
  }
  for (let steps = 0; cells.length && steps < MAX_STEPS; steps++) {
    let k = 0;
    for (let i = 1; i < cells.length; i++) if (cells[i].b > cells[k].b) k = i;
    const c = cells[k];
    if (best && c.b <= best.v + PREC) break;
    cells.splice(k, 1);
    const e = c.e / 2;
    for (const [dx, dy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) cells.push(cell(c.x + dx * e, c.y + dy * e, e));
  }
  return best;
}

// gaugeDist: the distance from the box centre (the origin, after scaling by the
// box half sizes) to segment ab, in the box's gauge: 1 means the box edge. The
// box at the centre meets the segment exactly when this is at most 1. The
// minimum of the piecewise-linear max(|x|, |y|) along the segment lies at a
// segment end or where |x| = 0, |y| = 0, or |x| = |y|.
function gaugeDist(a, b, cx, cy, hw, hh) {
  const x0 = (a[0] - cx) / hw;
  const y0 = (a[1] - cy) / hh;
  const dx = (b[0] - cx) / hw - x0;
  const dy = (b[1] - cy) / hh - y0;
  const ts = [0, 1];
  if (dx) ts.push(-x0 / dx);
  if (dy) ts.push(-y0 / dy);
  if (dx - dy) ts.push((y0 - x0) / (dx - dy));
  if (dx + dy) ts.push((-y0 - x0) / (dx + dy));
  let best = Infinity;
  for (const t of ts) {
    if (!(t >= 0 && t <= 1)) continue;
    best = Math.min(best, Math.max(Math.abs(x0 + t * dx), Math.abs(y0 + t * dy)));
  }
  return best;
}
