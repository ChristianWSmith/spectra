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
// A zone is { label, cx, cy, cz, poly }: poly is the world-space XY outline
// (counter-clockwise, [x, y] pairs); cx/cy/cz is the zone's centroid, the
// point its label sits on, and cz is what a floor band is tested against.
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

function isPair(p) {
  return Array.isArray(p) && p.length >= 2 && isFiniteN(p[0]) && isFiniteN(p[1]);
}

function isFiniteN(v) {
  return typeof v === 'number' && Number.isFinite(v);
}
