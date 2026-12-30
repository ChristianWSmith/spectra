import { unionRects, unionPieces, convexMinus, convexContains, isConvex, areaOf, centroidOf, pointInConvex } from './zoneunion.js';

// Zone outlines for the radar overlay. The zones are the map's ACTIVE zone set,
// converted to meta.places by components/zoneset.js (withActiveZones): an
// extracted set carries each zone's XY footprint (the convex hull of the zone's
// volume projected onto the radar plane); a user or plugin zone carries its
// polygon and optional height bounds. This module only reads those values and
// never derives or invents a zone.
//
// Every zone carries `key`: its INDEX IN meta.places — the zone_key a stored
// zone value is dimmed by ("<map>|<zone_key>"), so a consumer that draws a
// zone can look its figure up. zoneOutlines skips places with no drawable
// geometry, so a shape's key is NOT its position in the shapes array: it
// rides along instead of being re-derived (a label match would break on the
// duplicate names zone sets carry freely).
//
// Status (what the zone layer can say about this pack):
//   'ok'        — at least one zone has a footprint to draw.
//   'reextract' — the pack has zone volumes but none has an outline to draw
//                 (a volume with no area in the top-down view, so no footprint).
//   'missing'   — the pack has no zone geometry, or no pack at all. Vertigo
//                 reads this way only because it is a RESERVES map group in
//                 the install (gamemodes.txt grouptype; CS2.md "Competitive
//                 template map groups"), so it is outside the default map
//                 selection (mappack.DefaultMapSet) and no pack is extracted
//                 for it. Its zones exist: TestEntityPlacesRealInstallVertigo
//                 reads all 50 of them from a real install (internal/mappack).
//                 Select the map in Map choices and extract to draw them.

// zoneOutlines reads meta.places into drawable zones and a status.
// A zone is { name, label, cx, cy, cz, poly }: name is the place name,
// label is what is shown and tinted; poly is the
// world-space XY outline (counter-clockwise, [x, y] pairs); cx/cy/cz is the
// zone's centroid, and cz is what a floor band is tested against.
export function zoneOutlines(meta) {
  const places = meta && Array.isArray(meta.places) ? meta.places : [];
  const zones = [];
  let hasVolume = false;
  for (let i = 0; i < places.length; i++) {
    const p = places[i];
    if (!p || typeof p !== 'object') continue;
    if (Array.isArray(p.planes) && p.planes.length) hasVolume = true;
    const poly = Array.isArray(p.footprint) ? p.footprint.filter(isPair) : [];
    if (poly.length < 3) continue;
    const c = Array.isArray(p.centroid) ? p.centroid : p.origin;
    if (!Array.isArray(c) || !isFiniteN(c[0]) || !isFiniteN(c[1])) continue;
    zones.push({
      key: i,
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

// Zone resolution does NOT live here: a point's zone is data, stored per event
// and grenade row against the map's active zone set at analyze time
// (event_zones; internal/zones holds the resolver). This module keeps only the
// DRAWING layer below — what a zone looks like on the radar.

// zonesInBand keeps the zones on a floor's world-Z band, HALF-OPEN [zMin, zMax) (the
// convention of the Go heatmap band, src/analyticservice.go, and layers.js layerIndexForZ).
// A zone with planes is banded by its centroid Z: zMin <= cz < zMax. A planeless zone with
// both height bounds is banded by the overlap of [z.zMin, z.zMax) with the band. Two half-open
// intervals overlap exactly when z.zMin < zMax && z.zMax > zMin (for a non-empty zone). A
// zero-height zone (z.zMin === z.zMax) sits at its one Z, so it is banded by that point.
// A layer without a band, or a zone it cannot place (no Z), is not filtered out: the band
// only hides zones it can place on another floor.
export function zonesInBand(zones, zMin, zMax) {
  if (!isFiniteN(zMin) || !isFiniteN(zMax)) return zones;
  return zones.filter((z) => {
    if (!z.volume && isFiniteN(z.zMin) && isFiniteN(z.zMax)) {
      if (z.zMin === z.zMax) return z.zMin >= zMin && z.zMin < zMax;
      return z.zMin < zMax && z.zMax > zMin;
    }
    return z.cz === null || (z.cz >= zMin && z.cz < zMax);
  });
}

// finalizeZones: the drawn shape of each zone on one floor (zones already
// filtered by zonesInBand). Each input zone is one outline and is drawn as its
// own shape; no two zones are merged, whatever their names. Overlap rule: where
// two zones overlap on the same floor, the SMALLER zone wins. Zones are taken
// smallest first (by outline area, ties by first appearance). A zone's region is
// its outline minus the regions of the smaller zones it overlaps (convexMinus,
// so the result is a set of convex pieces, not a hull). A smaller zone whose
// footprint lies fully inside this one is not subtracted: it becomes a HOLE (an
// inner subpath), so the outer zone is drawn as one path with the inner one cut
// out. Holes are only the maximal contained zones (a zone inside another
// contained zone is already inside that hole). A hole that does not lie in the
// zone's remaining region (its area went to a smaller zone) is dropped.
// Returns [{ key, name, label, anchors, areas, holes, loops }] in zone order; loops
// are drawn together with even-odd fill, so no point lies in two zones. key is the
// zone's index in meta.places (the stored value's zone_key) — see the header. anchors
// are the label points: one per separate area of the zone (pieces that touch
// are one area), each inside its area and outside the zone's holes (see
// labelAreas). When several zones share a label on this floor, only the largest
// carries the label, so each label is written once per floor (zones are grouped by
// label: the game's place key is not shown).
export function finalizeZones(zones) {
  const cur = zones.map((z, i) => ({
    key: z.key,
    name: z.name,
    label: z.label,
    poly: z.poly,
    i,
    area: polyArea(z.poly),
    region: [],
    holes: [],
    pos: -1,
  }));
  const order = [...cur].sort((a, b) => a.area - b.area || a.i - b.i);
  const done = [];
  for (const z of order) {
    const contained = done.filter((h) => insideOutline(h.poly, z.poly));
    const partial = done.filter((h) => !contained.includes(h));
    const maximal = contained.filter(
      (h) => !contained.some((k) => k !== h && insideOutline(h.poly, k.poly) && (!insideOutline(k.poly, h.poly) || k.pos > h.pos)),
    );
    let pieces = [z.poly];
    if (isConvex(z.poly)) {
      for (const h of partial) for (const r of h.region) if (isConvex(r)) pieces = pieces.flatMap((c) => convexMinus(c, r));
    }
    z.region = pieces.filter((p) => areaOf(p) > 1); // under a square unit is a rounding sliver
    z.holes = maximal
      .flatMap((h) => h.region)
      .filter((q) => z.region.some((p) => pointInConvex(p, centroidOf(q))));
    z.pos = done.length;
    done.push(z);
  }
  const labelled = new Map();
  for (const z of [...cur].sort((a, b) => b.area - a.area || a.i - b.i)) {
    if (!labelled.has(z.label)) labelled.set(z.label, z.i);
  }
  return cur.map((z) => {
    const areas = labelled.get(z.label) === z.i ? labelAreas(z.region, z.holes) : [];
    return {
      key: z.key,
      name: z.name,
      label: z.label,
      anchors: areas.map((a) => a.anchor),
      // Each label area: its own outline loops (world space), its anchor and its
      // world-space size. The label placer (zonelabel.js) reads these.
      areas: areas.map((a) => ({ loops: regionLoops(a.pieces), anchor: a.anchor, size: a.size })),
      holes: z.holes,
      loops: regionLoops(z.region).concat(z.holes),
    };
  });
}

// A separate area this small (a share of the zone's total area below this) is
// too thin to hold a name: it gets no label when the zone has another one.
const LABEL_MIN_SHARE = 0.02;
// Two pieces touch when their outlines lie within this distance (world units).
const TOUCH_EPS = 0.5;

// labelAreas: the labelled areas of one zone's final region. The region's
// pieces are split into areas (connected through touching pieces); each area
// gets one anchor, a point inside the area and outside the holes: the centroid
// of its largest piece that qualifies, else the best sampled point (the one
// farthest from every edge). An area with no such point gets none. The largest
// area always keeps its label; a smaller one keeps its label only when its
// share of the zone's area reaches LABEL_MIN_SHARE. Returns [{ pieces, size,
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

// inLoops: a point lies in a zone's shape when it is inside an ODD number of its
// loops (even-odd over every ring). A zone's loops are its carved region plus its
// holes (finalizeZones), so a hole counts twice and drops out: this is the exact
// membership the radar fills, not the raw footprint.
export function inLoops(pt, loops) {
  let n = 0;
  for (const loop of loops || []) if (loop.length >= 3 && inPoly(pt, loop)) n++;
  return n % 2 === 1;
}

// zoneAt: the drawn zone a world point falls in (the first shape whose loops hold
// it), or null. Zones of one floor are disjoint by construction (finalizeZones), so
// at most one matches; null when the point lies in no zone's shape.
export function zoneAt(shapes, pt) {
  for (const g of shapes || []) if (g.loops && g.loops.length && inLoops(pt, g.loops)) return g;
  return null;
}

// loopsBounds: the world-space rectangle that holds every vertex of a zone's loops,
// as { minX, minY, maxX, maxY }; null when there is no vertex.
export function loopsBounds(loops) {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const loop of loops || []) {
    for (const [x, y] of loop) {
      minX = Math.min(minX, x);
      minY = Math.min(minY, y);
      maxX = Math.max(maxX, x);
      maxY = Math.max(maxY, y);
    }
  }
  return minX === Infinity ? null : { minX, minY, maxX, maxY };
}

// regionLoops: the outline loops of one zone's carved region pieces (the pieces
// left after smaller zones are cut out), with no seam between pieces that touch.
// It only draws a zone's own shape; it never joins two zones.
function regionLoops(polys) {
  if (!polys.length) return [];
  return unionRects(polys) ?? unionPieces(polys);
}

// insideOutline: the convex outline inner lies inside the convex outline outer.
function insideOutline(inner, outer) {
  return isConvex(inner) && isConvex(outer) && convexContains(outer, inner);
}

// The final zone shapes, cached per map. The cache key is the map pack's URL
// (base) and its meta.json content (json): a re-extracted pack has different
// content, so it is never served stale, and identical content from a new
// fetch (each card mount fetches meta.json) is a hit. The floor filter runs
// once per floor band on a miss; a hit is a lookup. Not persisted to disk.
const finalCache = new Map();
export function finalZoneShapes(base, meta, zMin, zMax) {
  if (!meta) return [];
  let e = finalCache.get(base);
  if (!e || (e.meta !== meta && e.json !== JSON.stringify(meta))) {
    e = { meta, json: JSON.stringify(meta), zones: zoneOutlines(meta).zones, bands: new Map() };
    finalCache.set(base, e);
  }
  e.meta = meta;
  const key = `${zMin}|${zMax}`;
  let shapes = e.bands.get(key);
  if (!shapes) {
    shapes = finalizeZones(zonesInBand(e.zones, zMin, zMax));
    e.bands.set(key, shapes);
  }
  return shapes;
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
