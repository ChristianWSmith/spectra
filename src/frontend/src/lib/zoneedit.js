// zoneedit.js — pure edits to a zone's outline and a zone set's zone list (the zone
// editor's canvas and forms). No DOM. A polygon is [[x, y], ...] in world units.
//
// The backend rule (store/zoneset_store.go ValidateZoneSet) is the reference: a zone
// needs a label, at least 3 finite points and non-zero area. The editor refuses those
// before save too, so the server message is the second line, not the first.

// The outline is closed at 3 points: the least a polygon can be.
export const MIN_POINTS = 3;

// Vertex pick radius on the canvas, in world units (the editor converts a pixel
// tolerance to world units before calling).
export function hitVertex(points, p, tol) {
  let best = -1;
  let bestD = tol * tol;
  points.forEach(([x, y], i) => {
    const d = (x - p.x) ** 2 + (y - p.y) ** 2;
    if (d <= bestD) {
      best = i;
      bestD = d;
    }
  });
  return best;
}

export function addVertex(points, p) {
  return [...points, [p.x, p.y]];
}

export function moveVertex(points, i, p) {
  if (i < 0 || i >= points.length) return points;
  return points.map((v, j) => (j === i ? [p.x, p.y] : v));
}

// removeVertex keeps a polygon at MIN_POINTS: a delete that would drop below it is refused
// (the points are returned unchanged) so a zone never degenerates while being edited.
export function removeVertex(points, i) {
  if (i < 0 || i >= points.length || points.length <= MIN_POINTS) return points;
  return points.filter((_, j) => j !== i);
}

export function canClose(points) {
  return points.length >= MIN_POINTS;
}

// vertexMean(points) → {x, y}: the centre the editor uses for the floor lookup and label
// placement. null for an empty outline.
export function vertexMean(points) {
  if (!points.length) return null;
  let sx = 0;
  let sy = 0;
  for (const [x, y] of points) {
    sx += x;
    sy += y;
  }
  return { x: sx / points.length, y: sy / points.length };
}

// areaOf(points): the shoelace area; the server refuses a zero-area outline.
export function areaOf(points) {
  let a = 0;
  for (let i = 0; i < points.length; i++) {
    const [x1, y1] = points[i];
    const [x2, y2] = points[(i + 1) % points.length];
    a += x1 * y2 - x2 * y1;
  }
  return Math.abs(a) / 2;
}

// zoneProblem(zone) → a message key for the first problem, else null. A zone is named by its label
// (the radar text and the list row); the game's place key (name) is not shown, so a zone needs a
// label, not a name. Duplicate labels are allowed (a set you draw can repeat one; extraction now
// renames its repeats — mappack's dedupPlaceNames). The keys index the strings catalog
// (zoneEditor.problem*).
export function zoneProblem(zone) {
  if (!zone || !String(zone.label || zone.name || '').trim()) return 'labelRequired';
  if (!zone.polygon || zone.polygon.length < MIN_POINTS) return 'tooFewPoints';
  if (areaOf(zone.polygon) < 1e-9) return 'noArea';
  return null;
}

// Labels default to the name (mirrors ValidateZoneSet). A user or plugin zone is stored under its label
// (the store's name = label rule); an extracted zone keeps the game's place key as its name.
export function withLabel(zone) {
  const name = String(zone.name || '').trim();
  return { ...zone, name, label: zone.label && String(zone.label).trim() ? String(zone.label).trim() : name };
}

// nextZoneName(existingNames) → "Zone 1", "Zone 2", ... the first unused name.
export function nextZoneName(existingNames) {
  for (let n = 1; ; n++) {
    const name = `Zone ${n}`;
    if (!existingNames.includes(name)) return name;
  }
}

// ZONE_ORIGINS is the zone set origin vocabulary in the filter word's canonical order (the
// backend's zoneOriginTokens: extracted, user, plugin).
export const ZONE_ORIGINS = ['extracted', 'user', 'plugin'];

// zoneOriginWord(checked) → the ListZoneSets origin filter: every box checked "" (all), none
// checked "none", else the canonical subset in ZONE_ORIGINS order. checked is {extracted, user, plugin}.
export function zoneOriginWord(checked) {
  const on = ZONE_ORIGINS.filter((t) => checked[t]);
  if (on.length === ZONE_ORIGINS.length) return '';
  if (on.length === 0) return 'none';
  return on.join(',');
}

// filterZoneSets is the set list's filter: a set shows when its origin is checked, its map is not
// hidden, and the search text (case ignored) appears in its name or its map. Nothing is excluded by
// default: with every origin checked, no map hidden and an empty query, every set shows.
export function filterZoneSets(sets, { origins = {}, hiddenMaps = [], query = '' } = {}) {
  const q = String(query).trim().toLowerCase();
  return sets.filter((s) => {
    if (!origins[s.origin] || hiddenMaps.includes(s.map)) return false;
    return !q || `${s.name} ${s.map}`.toLowerCase().includes(q);
  });
}
