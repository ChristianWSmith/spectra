// The map's active zone set as the zone meta the zone helpers read. ZoneService.GetActiveZoneSet
// returns the set a map uses (the user's choice, else the extracted set); its zones are converted
// to the meta.places entries zonefootprint.js reads. A map uses exactly one set: withActiveZones
// replaces the places outright, never merges them with a pack's extracted places.

// placesOfZoneSet converts a zone set (models.ZoneSet JSON) to meta.places entries. Polygon is the
// footprint; planes and the centroid pass through (a planeless zone has no planes; a zone with no
// centroid is measured from its vertex mean, as models.ZoneAt does). zMin/zMax are carried when set.
export function placesOfZoneSet(set) {
  if (!set || !Array.isArray(set.zones)) return [];
  return set.zones.filter((z) => z && typeof z === 'object').map(placeOfZone);
}

function placeOfZone(z) {
  const name = typeof z.name === 'string' ? z.name : '';
  const poly = Array.isArray(z.polygon) ? z.polygon : [];
  const place = {
    name,
    label: typeof z.label === 'string' && z.label ? z.label : name,
    footprint: poly,
    planes: Array.isArray(z.planes) ? z.planes : [],
    centroid: Array.isArray(z.centroid) ? z.centroid : vertexMean(poly),
  };
  if (isFiniteN(z.zMin)) place.zMin = z.zMin;
  if (isFiniteN(z.zMax)) place.zMax = z.zMax;
  return place;
}

function vertexMean(poly) {
  const pts = poly.filter((p) => Array.isArray(p) && isFiniteN(p[0]) && isFiniteN(p[1]));
  if (!pts.length) return undefined;
  let x = 0;
  let y = 0;
  for (const [px, py] of pts) {
    x += px;
    y += py;
  }
  return [x / pts.length, y / pts.length];
}

// withActiveZones returns a shallow copy of meta whose places are the set's zones. A null set (the
// map has none) gives no places: the map has no zones to show. meta's other fields are kept.
export function withActiveZones(meta, set) {
  return { ...(meta && typeof meta === 'object' ? meta : {}), places: placesOfZoneSet(set) };
}

function isFiniteN(v) {
  return typeof v === 'number' && Number.isFinite(v);
}
