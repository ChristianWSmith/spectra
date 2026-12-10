import { unionRects, unionPieces, convexMinus, convexContains, isConvex, areaOf, centroidOf, pointInConvex } from './zoneunion.js';

// Zone outlines for the radar overlay. The zones are the map's ACTIVE zone set,
// converted to meta.places by components/zoneset.js (withActiveZones): an
// extracted set carries each zone's XY footprint (the convex hull of the zone's
// volume projected onto the radar plane); a user or plugin zone carries its
// polygon and optional height bounds. This module only reads those values and
// never derives or invents a zone.
//
// Status (what the zone layer can say about this pack):
//   'ok'        — at least one zone has a footprint to draw.
//   'reextract' — the pack has zone volumes but no footprints: it was
//                 extracted before footprints existed; re-extract to draw.
//   'missing'   — the pack has no zone geometry, or no pack at all. Vertigo
//                 is in this state. Working theory (owner ruling, not
//                 verified here): Valve never added official zone names for
//                 Vertigo, which left the official pool before they existed,
//                 so the extractor has no zones to read. Expected, not an
//                 extraction bug; do not chase it.

// zoneOutlines reads meta.places into drawable zones and a status.
// A zone is { name, label, cx, cy, cz, poly }: name is the place name (the
// key zones are merged by), label is what is shown and tinted; poly is the
// world-space XY outline (counter-clockwise, [x, y] pairs); cx/cy/cz is the
// zone's centroid, and cz is what a floor band is tested against.
export function zoneOutlines(meta) {
  const places = meta && Array.isArray(meta.places) ? meta.places : [];
  const zones = [];
  let hasVolume = false;
  for (const p of places) {
    if (!p || typeof p !== 'object') continue;
    if (Array.isArray(p.planes) && p.planes.length) hasVolume = true;
    const poly = Array.isArray(p.footprint) ? p.footprint.filter(isPair) : [];
    if (poly.length < 3) continue;
    const c = Array.isArray(p.centroid) ? p.centroid : p.origin;
    if (!Array.isArray(c) || !isFiniteN(c[0]) || !isFiniteN(c[1])) continue;
    zones.push({
      name: typeof p.name === 'string' ? p.name : '',
      label: typeof p.label === 'string' && p.label ? p.label : p.name || '',
      cx: c[0],
      cy: c[1],
      cz: isFiniteN(c[2]) ? c[2] : null,
      poly,
      volume: Array.isArray(p.planes) && p.planes.length > 0,
      zMin: isFiniteN(p.zMin) ? p.zMin : null,
      zMax: isFiniteN(p.zMax) ? p.zMax : null,
    });
  }
  let status = 'ok';
  if (!zones.length) status = hasVolume ? 'reextract' : 'missing';
  return { status, zones };
}

// zoneAt names the zone a point stands in. The test point is ZONE_PROBE_UP units above
// the given z: a player's feet are on the floor, and a zone's hull starts at its floor.
// Several zones contain the point: the one with the smallest hull (its bounding box).
// None does: the zone with the nearest centroid. A missing z tests the footprint in 2D.
// Returns the zone label (or name), or null when the map has no named zones or x/y is missing.
export const ZONE_PROBE_UP = 8;
const PLANE_EPS = 0.5;
const zoneCache = new WeakMap();

function hullBoxVolume(planes) {
  const verts = [];
  const n = planes.length;
  for (let i = 0; i < n; i++)
    for (let j = i + 1; j < n; j++)
      for (let k = j + 1; k < n; k++) {
        const [a, b, c] = [planes[i], planes[j], planes[k]];
        const bc = cross(b, c);
        const det = dot3(a, bc);
        if (Math.abs(det) < 1e-9) continue;
        const ca = cross(c, a);
        const ab = cross(a, b);
        const p = [0, 1, 2].map((t) => (a[3] * bc[t] + b[3] * ca[t] + c[3] * ab[t]) / det);
        if (planes.every((q) => dot3(q, p) <= q[3] + 1e-3)) verts.push(p);
      }
  if (!verts.length) return 0;
  const box = [0, 1, 2].map((t) => {
    const vs = verts.map((v) => v[t]);
    return Math.max(...vs) - Math.min(...vs);
  });
  return box[0] * box[1] * box[2];
}
const dot3 = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];

// placeZones: the named places with a footprint, each with its hull planes (or none), its size, and
// its height bounds zRange ([zMin, zMax] when both are set, else null; a planeless zone's bounds are
// checked against a known z, as models.ZoneAt does).
function placeZones(meta) {
  if (!meta || typeof meta !== 'object') return [];
  if (zoneCache.has(meta)) return zoneCache.get(meta);
  const out = [];
  for (const p of Array.isArray(meta.places) ? meta.places : []) {
    if (!p || typeof p !== 'object') continue;
    const name = typeof p.name === 'string' ? p.name : '';
    const label = typeof p.label === 'string' && p.label ? p.label : name;
    const poly = Array.isArray(p.footprint) ? p.footprint.filter(isPair) : [];
    const c = Array.isArray(p.centroid) ? p.centroid : p.origin;
    if (!label || poly.length < 3 || !Array.isArray(c) || !isFiniteN(c[0]) || !isFiniteN(c[1])) continue;
    const planes = Array.isArray(p.planes) ? p.planes.filter((q) => Array.isArray(q) && q.length >= 4 && q.slice(0, 4).every(isFiniteN)) : [];
    out.push({
      label,
      cx: c[0],
      cy: c[1],
      cz: isFiniteN(c[2]) ? c[2] : null,
      poly,
      planes,
      size: planes.length ? hullBoxVolume(planes) : Math.abs(areaOf(poly)),
      zRange: isFiniteN(p.zMin) && isFiniteN(p.zMax) ? [p.zMin, p.zMax] : null,
    });
  }
  zoneCache.set(meta, out);
  return out;
}

export function zoneAt(meta, x, y, z) {
  if (!isFiniteN(x) || !isFiniteN(y)) return null;
  const zones = placeZones(meta);
  if (!zones.length) return null;
  const has3 = isFiniteN(z);
  const pz = has3 ? z + ZONE_PROBE_UP : null;
  const p3 = has3 && zones.some((zn) => zn.planes.length);
  let best = null;
  for (const zn of zones) {
    const inside = p3
      ? zn.planes.length > 0 && zn.planes.every((q) => q[0] * x + q[1] * y + q[2] * pz <= q[3] + PLANE_EPS)
      : inOutline(zn.poly, [x, y]) && (!has3 || !zn.zRange || (z >= zn.zRange[0] && z <= zn.zRange[1]));
    if (inside && (!best || zn.size < best.size)) best = zn;
  }
  if (best) return best.label;
  let near = null;
  let nd = Infinity;
  for (const zn of zones) {
    const dz = p3 && pz !== null && zn.cz !== null ? pz - zn.cz : 0;
    const d = (x - zn.cx) ** 2 + (y - zn.cy) ** 2 + dz * dz;
    if (d < nd) {
      nd = d;
      near = zn;
    }
  }
  return near ? near.label : null;
}

// zonesInBand keeps the zones on a floor's world-Z band ([zMin, zMax], from the
// layer). A zone with planes is banded by its centroid Z. A planeless zone with
// both height bounds is banded by the overlap of [zMin, zMax] with the band.
// A layer without a band, or a zone it cannot place (no Z), is not filtered out:
// the band only hides zones it can place on another floor.
export function zonesInBand(zones, zMin, zMax) {
  if (!isFiniteN(zMin) || !isFiniteN(zMax)) return zones;
  return zones.filter((z) => {
    if (!z.volume && isFiniteN(z.zMin) && isFiniteN(z.zMax)) return z.zMin <= zMax && z.zMax >= zMin;
    return z.cz === null || (z.cz >= zMin && z.cz <= zMax);
  });
}

// groupZones groups zones by place name, then splits each name into clusters
// of pieces that are linked. Two same-name pieces are linked when their plan
// boxes overlap or touch, or when the gap between them is free: the gap box
// is the rectangle bridging their nearest edges (per axis, the span between
// the two pieces, or their shared span when they overlap on that axis), and
// the join brings no new collision there (see newGround). Same-name pieces
// need not touch.
// The caller passes the zones of the floor in view only, so the gap test sees
// one floor. Groups keep the order of first appearance. A group's label is its
// first piece's label; its cx, cy is the centroid of the largest piece by
// footprint area (finalizeZones adds the label points of each separate area). A group's outlines are the pieces' drawn outlines: a gap-bridged
// piece is stretched so the group is one shape (see stretchPieces). A zone
// without a name is a group of its own.
export function groupZones(zones) {
  const boxes = new Map(zones.map((z) => [z, boxOf(z.poly)]));
  const buckets = [];
  const byName = new Map();
  for (const z of zones) {
    if (!z.name) {
      buckets.push([z]);
      continue;
    }
    let b = byName.get(z.name);
    if (!b) {
      b = [];
      byName.set(z.name, b);
      buckets.push(b);
    }
    b.push(z);
  }
  const groups = [];
  for (const b of buckets) {
    for (const pieces of clusters(b, zones, boxes)) groups.push(makeGroup(pieces, zones, boxes, b));
  }
  return groups;
}

// makeGroup: outlines[i] is the drawn outline of pieces[i]: its own poly, or a
// stretched rectangle when the piece was bridged across a gap (see stretchPieces).
// own is every in-view piece of the group's name: the ground the group already covers.
function makeGroup(pieces, all, boxes, own) {
  let big = pieces[0];
  for (const z of pieces) if (polyArea(z.poly) > polyArea(big.poly)) big = z;
  return {
    pieces,
    outlines: stretchPieces(pieces, all, boxes, own),
    label: pieces[0].label,
    cx: big.cx,
    cy: big.cy,
  };
}

// stretchPieces: a same-name group bridged by a gap is one shape, so the
// smaller piece of each gap-bridged pair is stretched toward the bigger one
// until the two touch (the bigger piece is never changed). A pair that already
// touches is left alone. The stretch widens or lengthens the smaller piece
// along the gap axis to the bigger piece's near edge; when the pieces are apart
// on both axes, it reaches the bigger piece's near corner on each axis. The
// strip it adds must not bring new ground that overlaps a zone of a different
// name (see newGround); if it would, the pair stays apart. Non-rectangular
// pieces are never stretched.
function stretchPieces(pieces, all, boxes, own) {
  const name = pieces[0].name;
  const cur = pieces.map((z) => ({ box: boxOf(z.poly), area: polyArea(z.poly), rect: rectOf(z.poly), changed: false }));
  for (let i = 0; i < pieces.length; i++) {
    for (let j = i + 1; j < pieces.length; j++) {
      const a = cur[i];
      const b = cur[j];
      if (!a.rect || !b.rect || touching(a.box, b.box)) continue;
      if (!linked(boxes.get(pieces[i]), boxes.get(pieces[j]), name, all, boxes, own)) continue;
      const [small, big] = a.area <= b.area ? [a, b] : [b, a];
      const stretched = stretchBox(small.box, big.box, name, all, boxes, own);
      if (stretched) {
        small.box = stretched;
        small.changed = true;
      }
    }
  }
  return pieces.map((z, i) => (cur[i].changed ? rectPoly(cur[i].box) : z.poly));
}

// stretchBox returns the small box extended toward the big box, or null when a
// strip it would add brings new ground that overlaps a zone of another name.
function stretchBox(s, b, name, all, boxes, own) {
  const n = { ...s };
  const strips = [];
  const sharesX = s.x0 <= b.x1 && b.x0 <= s.x1;
  const sharesY = s.y0 <= b.y1 && b.y0 <= s.y1;
  const extendX = () => {
    const old = { ...n };
    if (n.x1 < b.x0) n.x1 = b.x0;
    else if (b.x1 < n.x0) n.x0 = b.x1;
    strips.push({ x0: Math.min(old.x0, n.x0), x1: Math.max(old.x1, n.x1), y0: n.y0, y1: n.y1 });
  };
  const extendY = () => {
    const old = { ...n };
    if (n.y1 < b.y0) n.y1 = b.y0;
    else if (b.y1 < n.y0) n.y0 = b.y1;
    strips.push({ x0: n.x0, x1: n.x1, y0: Math.min(old.y0, n.y0), y1: Math.max(old.y1, n.y1) });
  };
  if (sharesY && !sharesX) extendX();
  else if (sharesX && !sharesY) extendY();
  else {
    const gapX = Math.max(0, Math.max(s.x0, b.x0) - Math.min(s.x1, b.x1));
    const gapY = Math.max(0, Math.max(s.y0, b.y0) - Math.min(s.y1, b.y1));
    if (gapX <= gapY) {
      extendX();
      extendY();
    } else {
      extendY();
      extendX();
    }
  }
  for (const k of strips) {
    for (const c of all) {
      if (c.name === name) continue;
      if (newGround(c, k, own, boxes)) return null;
    }
  }
  return n;
}

function touching(a, b) {
  return a.x0 <= b.x1 && b.x0 <= a.x1 && a.y0 <= b.y1 && b.y0 <= a.y1;
}

// rectOf is the box of a four-corner axis-aligned outline, or null.
function rectOf(poly) {
  const b = boxOf(poly);
  const corners = poly.length === 4 && poly.every(([x, y]) => (x === b.x0 || x === b.x1) && (y === b.y0 || y === b.y1));
  const distinct = new Set(poly.map((p) => p[0] + ',' + p[1])).size === 4;
  return corners && distinct && b.x1 > b.x0 && b.y1 > b.y0 ? b : null;
}

function rectPoly(b) {
  return [[b.x0, b.y0], [b.x1, b.y0], [b.x1, b.y1], [b.x0, b.y1]];
}

function boxOf(poly) {
  const xs = poly.map((p) => p[0]);
  const ys = poly.map((p) => p[1]);
  return { x0: Math.min(...xs), x1: Math.max(...xs), y0: Math.min(...ys), y1: Math.max(...ys) };
}

// clusters splits one name's pieces into connected clusters (see linked).
// Clusters keep first-piece order. all and boxes hold every in-view zone, so a
// gap can be checked against the zones of other names. list is the name's pieces.
function clusters(list, all, boxes) {
  const parent = list.map((_, i) => i);
  const find = (i) => (parent[i] === i ? i : (parent[i] = find(parent[i])));
  for (let i = 0; i < list.length; i++) {
    for (let j = i + 1; j < list.length; j++) {
      if (linked(boxes.get(list[i]), boxes.get(list[j]), list[i].name, all, boxes, list)) parent[find(j)] = find(i);
    }
  }
  const out = new Map();
  list.forEach((z, i) => {
    const r = find(i);
    if (!out.has(r)) out.set(r, []);
    out.get(r).push(z);
  });
  return [...out.values()];
}

// linked: two same-name pieces (boxes a, b) join when they overlap or touch,
// or when the gap box between them brings no new collision (see newGround). The
// gap box bridges the nearest edges: on each axis, the span between the two
// pieces when they are apart there, else their shared span.
function linked(a, b, name, all, boxes, own) {
  if (a.x0 <= b.x1 && b.x0 <= a.x1 && a.y0 <= b.y1 && b.y0 <= a.y1) return true;
  const [gx0, gx1] = axisGap(a.x0, a.x1, b.x0, b.x1);
  const [gy0, gy1] = axisGap(a.y0, a.y1, b.y0, b.y1);
  const gap = { x0: gx0, x1: gx1, y0: gy0, y1: gy1 };
  for (const c of all) {
    if (c.name === name) continue;
    if (newGround(c, gap, own, boxes)) return false;
  }
  return true;
}

// newGround: whether a join that adds a region (a strip or a gap box) brings
// NEW ground that overlaps zone c. The new ground is the region minus the boxes
// of the group's own pieces (what the group already covers); it collides when
// the part of c inside it is more than one square unit. So a zone that already
// overlaps the group, and whose overlap lies under the group's existing ground,
// is not a new collision: the join adds nothing there. Touching edges and
// slivers do not count.
function newGround(c, region, own, boxes) {
  const k = boxes.get(c);
  const r = {
    x0: Math.max(k.x0, region.x0),
    x1: Math.min(k.x1, region.x1),
    y0: Math.max(k.y0, region.y0),
    y1: Math.min(k.y1, region.y1),
  };
  if (!(r.x1 > r.x0 && r.y1 > r.y0)) return false;
  return uncoveredArea(r, own.map((p) => boxes.get(p))) > 1;
}

// uncoveredArea: the area of box r that no box in covers reaches (exact, by
// compressing r and the covering boxes' edges that fall inside r).
function uncoveredArea(r, covers) {
  const hits = covers.filter((o) => o.x0 < r.x1 && r.x0 < o.x1 && o.y0 < r.y1 && r.y0 < o.y1);
  const inside = (v, lo, hi) => v >= lo && v <= hi;
  const xs = [...new Set([r.x0, r.x1, ...hits.flatMap((o) => [o.x0, o.x1]).filter((v) => inside(v, r.x0, r.x1))])].sort((a, b) => a - b);
  const ys = [...new Set([r.y0, r.y1, ...hits.flatMap((o) => [o.y0, o.y1]).filter((v) => inside(v, r.y0, r.y1))])].sort((a, b) => a - b);
  let area = 0;
  for (let i = 0; i + 1 < xs.length; i++) {
    for (let j = 0; j + 1 < ys.length; j++) {
      const cx = (xs[i] + xs[i + 1]) / 2;
      const cy = (ys[j] + ys[j + 1]) / 2;
      if (!hits.some((o) => cx > o.x0 && cx < o.x1 && cy > o.y0 && cy < o.y1)) area += (xs[i + 1] - xs[i]) * (ys[j + 1] - ys[j]);
    }
  }
  return area;
}

// axisGap returns the interval bridging two intervals on one axis: the span
// between them when apart, else their overlap.
function axisGap(a0, a1, b0, b1) {
  if (a1 < b0) return [a1, b0];
  if (b1 < a0) return [b1, a0];
  return [Math.max(a0, b0), Math.min(a1, b1)];
}

// finalizeZones: the drawn shape of each group on one floor (zones already
// filtered by zonesInBand). Overlap rule: where two zones overlap on the same
// floor, the SMALLER zone wins. Zones are taken smallest first (by summed
// outline area, ties by first appearance). A zone's region is its outlines
// minus the regions of the smaller zones it overlaps (convexMinus, so the
// result is a set of convex pieces, not a hull). A smaller zone whose
// footprint lies fully inside this one is not subtracted: it becomes a HOLE
// (an inner subpath), so the outer zone is drawn as one path with the inner
// one cut out. Holes are only the maximal contained zones (a zone inside
// another contained zone is already inside that hole). A hole that does not
// lie in the zone's remaining region (its area went to a smaller zone) is
// dropped. Same-name pieces of one group are made disjoint the same way.
// Returns [{ name, label, anchors, loops }] in groupZones order; loops are
// drawn together with even-odd fill, so no point lies in two zones. anchors
// are the label points: one per separate area of the group (pieces that touch
// are one area), each inside its area and outside the group's holes (see
// labelAnchors). A group's label is drawn at each anchor.
export function finalizeZones(zones) {
  const cur = groupZones(zones).map((g, i) => ({
    g,
    i,
    area: g.outlines.reduce((s, p) => s + polyArea(p), 0),
    region: [],
    holes: [],
    pos: -1,
  }));
  const order = [...cur].sort((a, b) => a.area - b.area || a.i - b.i);
  const done = [];
  for (const z of order) {
    const contained = done.filter((h) => insideGroup(h.g.outlines, z.g.outlines));
    const partial = done.filter((h) => !contained.includes(h));
    const maximal = contained.filter(
      (h) => !contained.some((k) => k !== h && insideGroup(h.g.outlines, k.g.outlines) && (!insideGroup(k.g.outlines, h.g.outlines) || k.pos > h.pos)),
    );
    const pieces = [];
    for (const o of z.g.outlines) {
      let cs = [o];
      if (isConvex(o)) {
        for (const h of partial) for (const r of h.region) if (isConvex(r)) cs = cs.flatMap((c) => convexMinus(c, r));
        for (const q of pieces) if (isConvex(q)) cs = cs.flatMap((c) => convexMinus(c, q));
      }
      pieces.push(...cs);
    }
    z.region = pieces.filter((p) => areaOf(p) > 1); // under a square unit is a rounding sliver
    z.holes = maximal
      .flatMap((h) => h.region)
      .filter((q) => z.region.some((p) => pointInConvex(p, centroidOf(q))));
    z.pos = done.length;
    done.push(z);
  }
  return cur.map((z) => {
    const areas = labelAreas(z.region, z.holes);
    return {
      name: z.g.pieces[0].name,
      label: z.g.label,
      anchors: areas.map((a) => a.anchor),
      // Each label area: its own outline loops (world space), its anchor and its
      // world-space size. The label placer (zonelabel.js) reads these.
      areas: areas.map((a) => ({ loops: regionLoops(a.pieces), anchor: a.anchor, size: a.size })),
      holes: z.holes,
      loops: regionLoops(z.region).concat(z.holes),
    };
  });
}

// A separate area this small (a share of the group's total area below this) is
// too thin to hold a name: it gets no label when the group has another one.
const LABEL_MIN_SHARE = 0.02;
// Two pieces touch when their outlines lie within this distance (world units).
const TOUCH_EPS = 0.5;

// labelAreas: the labelled areas of one group's final region. The region's
// pieces are split into areas (connected through touching pieces); each area
// gets one anchor, a point inside the area and outside the holes: the centroid
// of its largest piece that qualifies, else the best sampled point (the one
// farthest from every edge). An area with no such point gets none. The largest
// area always keeps its label; a smaller one keeps its label only when its
// share of the group's area reaches LABEL_MIN_SHARE. Returns [{ pieces, size,
// anchor }], largest first.
function labelAreas(region, holes) {
  if (!region.length) return [];
  const total = region.reduce((s, p) => s + areaOf(p), 0);
  const found = [];
  for (const pieces of touchingAreas(region)) {
    const anchor = areaAnchor(pieces, holes);
    if (anchor) found.push({ pieces, size: pieces.reduce((s, p) => s + areaOf(p), 0), anchor });
  }
  found.sort((a, b) => b.size - a.size);
  return found.filter((f, i) => i === 0 || f.size >= LABEL_MIN_SHARE * total);
}

// touchingAreas: the pieces grouped into connected areas (a piece joins every
// piece it touches). Areas keep the order of their first piece.
function touchingAreas(pieces) {
  const seen = new Array(pieces.length).fill(false);
  const out = [];
  for (let i = 0; i < pieces.length; i++) {
    if (seen[i]) continue;
    seen[i] = true;
    const comp = [];
    const stack = [i];
    while (stack.length) {
      const k = stack.pop();
      comp.push(pieces[k]);
      for (let j = 0; j < pieces.length; j++) {
        if (!seen[j] && polysTouch(pieces[k], pieces[j])) {
          seen[j] = true;
          stack.push(j);
        }
      }
    }
    out.push(comp);
  }
  return out;
}

// areaAnchor: a point inside the area's pieces and outside the holes.
function areaAnchor(pieces, holes) {
  const inArea = (pt) => pieces.some((p) => inPoly(pt, p)) && !holes.some((h) => inPoly(pt, h));
  const byArea = [...pieces].sort((a, b) => areaOf(b) - areaOf(a));
  for (const p of byArea) {
    const c = centroidOf(p);
    if (inArea(c)) return c;
  }
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const p of pieces) {
    for (const [x, y] of p) {
      minX = Math.min(minX, x);
      minY = Math.min(minY, y);
      maxX = Math.max(maxX, x);
      maxY = Math.max(maxY, y);
    }
  }
  const N = 24;
  const edges = [...pieces, ...holes];
  let best = null;
  let bestD = -1;
  for (let i = 0; i <= N; i++) {
    for (let j = 0; j <= N; j++) {
      const pt = [minX + ((maxX - minX) * i) / N, minY + ((maxY - minY) * j) / N];
      if (!inArea(pt)) continue;
      const d = Math.min(...edges.map((e) => edgeDist(pt, e)));
      if (d > bestD) {
        bestD = d;
        best = pt;
      }
    }
  }
  return best;
}

// polysTouch: two outlines touch or overlap, by their edges (within TOUCH_EPS)
// or by one holding a vertex of the other.
function polysTouch(a, b) {
  if (a.some((p) => edgeDist(p, b) <= TOUCH_EPS)) return true;
  if (b.some((p) => edgeDist(p, a) <= TOUCH_EPS)) return true;
  return inPoly(a[0], b) || inPoly(b[0], a);
}

// edgeDist: the distance from a point to the nearest edge of an outline.
function edgeDist(pt, poly) {
  let d = Infinity;
  for (let i = 0; i < poly.length; i++) d = Math.min(d, segDist(pt, poly[i], poly[(i + 1) % poly.length]));
  return d;
}

function segDist([px, py], [ax, ay], [bx, by]) {
  const dx = bx - ax;
  const dy = by - ay;
  const len = dx * dx + dy * dy;
  const t = len ? Math.max(0, Math.min(1, ((px - ax) * dx + (py - ay) * dy) / len)) : 0;
  return Math.hypot(px - (ax + t * dx), py - (ay + t * dy));
}

// inOutline: whether a point lies in an XY outline. A convex outline (either winding) uses the
// edge half-plane test; any other uses even-odd, as models.ZoneAt (containsXY) does.
function inOutline(poly, pt) {
  return isConvex(poly) ? pointInConvex(poly, pt) : inPoly(pt, poly);
}

// inPoly: even-odd point-in-outline test (any simple outline, convex or not).
export function inPoly([x, y], poly) {
  let inside = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
    const [xi, yi] = poly[i];
    const [xj, yj] = poly[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

// regionLoops: the outline loops of disjoint region pieces, with no border
// between pieces that touch.
function regionLoops(polys) {
  if (!polys.length) return [];
  return unionRects(polys) ?? unionPieces(polys);
}

// insideGroup: every outline of a group lies in some outline of another
// (both convex), so the first group's footprint is inside the second's.
function insideGroup(inner, outer) {
  return inner.every((i) => isConvex(i) && outer.some((o) => isConvex(o) && convexContains(o, i)));
}

// The final zone shapes, cached per map. The cache key is the map pack's URL
// (base) and its meta.json content (json): a re-extracted pack has different
// content, so it is never served stale, and identical content from a new
// fetch (each card mount fetches meta.json) is a hit. The floor filter runs
// once per floor band on a miss; a hit is a lookup. Not persisted to disk.
const finalCache = new Map();
export function finalZoneGroups(base, meta, zMin, zMax) {
  if (!meta) return [];
  let e = finalCache.get(base);
  if (!e || (e.meta !== meta && e.json !== JSON.stringify(meta))) {
    e = { meta, json: JSON.stringify(meta), zones: zoneOutlines(meta).zones, bands: new Map() };
    finalCache.set(base, e);
  }
  e.meta = meta;
  const key = `${zMin}|${zMax}`;
  let groups = e.bands.get(key);
  if (!groups) {
    groups = finalizeZones(zonesInBand(e.zones, zMin, zMax));
    e.bands.set(key, groups);
  }
  return groups;
}

// polyArea is the absolute shoelace area of a [x, y] outline.
export function polyArea(poly) {
  let a = 0;
  for (let i = 0; i < poly.length; i++) {
    const [x1, y1] = poly[i];
    const [x2, y2] = poly[(i + 1) % poly.length];
    a += x1 * y2 - x2 * y1;
  }
  return Math.abs(a) / 2;
}

function isPair(p) {
  return Array.isArray(p) && p.length >= 2 && isFiniteN(p[0]) && isFiniteN(p[1]);
}

function isFiniteN(v) {
  return typeof v === 'number' && Number.isFinite(v);
}
