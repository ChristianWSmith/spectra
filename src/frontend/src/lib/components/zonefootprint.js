// Zone outlines for the radar overlay. Each extracted map pack carries its
// named zones (meta.places); the extractor writes each zone's XY footprint
// (internal/mappack PlaneFootprint: the convex hull of the zone's volume
// projected onto the radar plane). This module only reads those values and
// states what the pack can show: it never derives or invents a zone.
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
    });
  }
  let status = 'ok';
  if (!zones.length) status = hasVolume ? 'reextract' : 'missing';
  return { status, zones };
}

// zonesInBand keeps the zones whose centroid lies in a floor's world-Z band
// ([zMin, zMax], from the pack's layers[]). A layer without a band, or a zone
// without a Z, is not filtered out: the band only hides zones it can place
// on another floor.
export function zonesInBand(zones, zMin, zMax) {
  if (!isFiniteN(zMin) || !isFiniteN(zMax)) return zones;
  return zones.filter((z) => z.cz === null || (z.cz >= zMin && z.cz <= zMax));
}

// groupZones groups zones by place name, then splits each name into clusters
// of pieces that overlap or touch in plan view (XY, from above). Zones of the
// same name merge across floors too, when their footprints meet: the caller
// passes the in-band zones only. Same-name pieces that do not meet stay
// separate groups. Groups keep the order of first appearance. A group's
// label is its first piece's label (the key a zone value tints by); its anchor
// (cx, cy) is the centroid of the largest piece by footprint area, where the
// label is drawn once. A zone without a name is a group of its own.
export function groupZones(zones) {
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
    for (const pieces of touchClusters(b)) groups.push(makeGroup(pieces));
  }
  return groups;
}

function makeGroup(pieces) {
  let big = pieces[0];
  for (const z of pieces) if (polyArea(z.poly) > polyArea(big.poly)) big = z;
  return { pieces, label: pieces[0].label, cx: big.cx, cy: big.cy };
}

// touchClusters splits pieces into connected clusters: two pieces are linked
// when their bounding boxes overlap or touch. Clusters keep first-piece order.
function touchClusters(list) {
  const box = list.map((z) => {
    const xs = z.poly.map((p) => p[0]);
    const ys = z.poly.map((p) => p[1]);
    return { x0: Math.min(...xs), x1: Math.max(...xs), y0: Math.min(...ys), y1: Math.max(...ys) };
  });
  const parent = list.map((_, i) => i);
  const find = (i) => (parent[i] === i ? i : (parent[i] = find(parent[i])));
  for (let i = 0; i < list.length; i++) {
    for (let j = i + 1; j < list.length; j++) {
      const a = box[i];
      const b = box[j];
      if (a.x0 <= b.x1 && b.x0 <= a.x1 && a.y0 <= b.y1 && b.y0 <= a.y1) parent[find(j)] = find(i);
    }
  }
  const clusters = new Map();
  list.forEach((z, i) => {
    const r = find(i);
    if (!clusters.has(r)) clusters.set(r, []);
    clusters.get(r).push(z);
  });
  return [...clusters.values()];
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
