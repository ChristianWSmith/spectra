// zoneheights.js — the zone editor's height math (pure, no DOM).
//
// A zone's bounds are absolute world Z (zMin / zMax, null = unbounded). The editor
// never asks the user for a raw Z: it asks for a FLOOR (a confirmed floor height
// from /api/elevation/<map>, see floorCandidates) and then a bound expressed as
// jump primitives relative to that floor: "+1 jump", "+1 crouch jump", "-1 jump",
// "-1 crouch jump". A bound is a pair of signed net counts {jumps, crouches}; its
// offset from the floor is jumps * JUMP_UNITS + crouches * CROUCH_JUMP_UNITS.
//
// The two step sizes are the ratified movement heights (CS2.md, "Jump height:
// 56 moving vs 65 stationary crouch", owner 2026-12-05): a normal jump tops out
// at 56 units, a stationary crouch jump at 65. Do not add other step sizes here.

// CS2.md "Jump height: 56 moving vs 65 stationary crouch" (owner 2026-12-05).
export const JUMP_UNITS = 56;
// CS2.md "Jump height: 56 moving vs 65 stationary crouch" (owner 2026-12-05).
export const CROUCH_JUMP_UNITS = 65;

// A floor's columns within this radius (world units) of a point are its candidates.
// Columns are 16 units wide on a grid of `cell` units; 128 covers a room's worth.
export const FLOOR_SEARCH_RADIUS = 128;

// Two heights at least this far apart are different floors (CS2's crouched player
// height, the same split the replay uses: replay/elevation.js LEVEL_GAP).
const FLOOR_GAP = 54;

// The primitives, in the order the buttons show them.
export const PRIMITIVES = [
  { id: 'jump-up', kind: 'jumps', delta: 1, label: '+1 jump' },
  { id: 'crouch-up', kind: 'crouches', delta: 1, label: '+1 crouch jump' },
  { id: 'jump-down', kind: 'jumps', delta: -1, label: '−1 jump' },
  { id: 'crouch-down', kind: 'crouches', delta: -1, label: '−1 crouch jump' },
];

// boundOffset({jumps, crouches}) → units above the floor.
export function boundOffset(bound) {
  if (bound.exact === false) return bound.units;
  return (bound.jumps || 0) * JUMP_UNITS + (bound.crouches || 0) * CROUCH_JUMP_UNITS;
}

// adjustBound(bound, primitiveId) → a new bound with one primitive applied.
export function adjustBound(bound, primitiveId) {
  const p = PRIMITIVES.find((x) => x.id === primitiveId);
  if (!p) throw new Error(`unknown height primitive ${primitiveId}`);
  // An inexact stored height restarts from the floor: a primitive is a jump count.
  const base = bound.exact === false ? { jumps: 0, crouches: 0 } : bound;
  const next = { jumps: base.jumps || 0, crouches: base.crouches || 0, exact: true };
  next[p.kind] += p.delta;
  return next;
}

// decomposeOffset(units) → the fewest-step {jumps, crouches} whose offset is exactly
// `units`, or null when none exists within ±MAX_STEPS per kind (a stored height that
// is not a jump combination; the editor then shows it in units).
const MAX_STEPS = 8;
const EPS = 1e-6;
export function decomposeOffset(units) {
  if (!Number.isFinite(units)) return null;
  let best = null;
  for (let c = -MAX_STEPS; c <= MAX_STEPS; c++) {
    for (let j = -MAX_STEPS; j <= MAX_STEPS; j++) {
      if (Math.abs(j * JUMP_UNITS + c * CROUCH_JUMP_UNITS - units) > EPS) continue;
      const cost = Math.abs(j) + Math.abs(c);
      if (!best || cost < best.cost) best = { jumps: j, crouches: c, cost };
    }
  }
  return best ? { jumps: best.jumps, crouches: best.crouches } : null;
}

// termWord(n, singular) → "+2 crouch jumps", "−1 jump": one signed count.
function termWord(n, singular) {
  const a = Math.abs(n);
  return `${n < 0 ? '−' : '+'}${a} ${singular}${a === 1 ? '' : 's'}`;
}

// describeOffset(units) → the phrase for a height `units` above the floor, from the
// jump counts when it has them ("floor +2 crouch jumps (+130 units)"), else in units
// ("floor +22.5 units"). Zero is "floor + 0".
export function describeOffset(units) {
  const dec = decomposeOffset(units);
  if (dec) return describeBound(dec);
  const rounded = Math.round(units * 10) / 10;
  return `floor ${rounded < 0 ? '−' : '+'} ${Math.abs(rounded)} units`;
}

// describeBound({jumps, crouches}) → "floor +2 crouch jumps (+130 units)".
export function describeBound(bound) {
  if (bound.exact === false) return describeOffset(bound.units);
  const j = bound.jumps || 0;
  const c = bound.crouches || 0;
  const units = boundOffset(bound);
  if (j === 0 && c === 0) return 'floor + 0';
  const terms = [];
  if (c !== 0) terms.push(termWord(c, 'crouch jump'));
  if (j !== 0) terms.push(termWord(j, 'jump'));
  return `floor ${terms.join(' ')} (${units < 0 ? '−' : '+'}${Math.abs(units)} units)`;
}

// rangeWords(bottom, top) → "from floor + 0 to floor +2 crouch jumps (+130 units)".
// A null bound is an open side ("no lower limit" / "no upper limit"); both null is
// "No height limit". Bounds are {jumps, crouches} or null.
export function rangeWords(bottom, top) {
  if (!bottom && !top) return 'No height limit';
  const from = bottom ? describeBound(bottom) : 'no lower limit';
  const to = top ? describeBound(top) : 'no upper limit';
  return `from ${from} to ${to}`;
}

// zRange(floorZ, bottom, top) → {zMin, zMax} absolute, null where a bound is null.
// The top must not sit below the bottom (the editor refuses that before saving).
export function zRange(floorZ, bottom, top) {
  return {
    zMin: bottom ? floorZ + boundOffset(bottom) : null,
    zMax: top ? floorZ + boundOffset(top) : null,
  };
}

// boundsFromZ(floorZ, zMin, zMax) → {bottom, top} for a stored zone. A bound is
// {jumps, crouches, units, exact}: exact bounds are jump combinations; a stored height
// that is not one is kept as {exact: false, units} and shown in units (its offset
// stays exact until the user presses a primitive). null stays null (no limit).
export function boundsFromZ(floorZ, zMin, zMax) {
  const toBound = (z) => {
    if (z == null) return null;
    const units = z - floorZ;
    const dec = decomposeOffset(units);
    return dec ? { ...dec, units, exact: true } : { jumps: 0, crouches: 0, units, exact: false };
  };
  return { bottom: toBound(zMin), top: toBound(zMax) };
}

// validateRange(zMin, zMax) → null when ok, else a message key for the editor's strings.
export function validateRange(zMin, zMax) {
  if (zMin != null && zMax != null && zMax < zMin) return 'topBelowBottom';
  return null;
}

// floorCandidates(payload, point, radius) → [{z, label-less}] sorted ascending: the
// distinct confirmed floor heights of the columns within `radius` of the point
// (x, y). `payload` is the /api/elevation/<map> body ({cell, offX, offY, columns}).
// A column's centre is (gx*cell+offX, gy*cell+offY). Heights closer than FLOOR_GAP
// are one floor and collapse to their lowest value. Returns [] when the body is
// unusable or nothing is near the point.
export function floorCandidates(payload, point, radius = FLOOR_SEARCH_RADIUS) {
  if (!payload || typeof payload !== 'object') return [];
  const { cell, offX, offY, columns } = payload;
  if (!Number.isFinite(cell) || cell <= 0 || !Number.isFinite(offX) || !Number.isFinite(offY)) return [];
  if (!Array.isArray(columns) || !point) return [];
  const zs = [];
  const r2 = radius * radius;
  for (const row of columns) {
    if (!Array.isArray(row) || row.length !== 3 || !Array.isArray(row[2])) continue;
    const cx = row[0] * cell + offX;
    const cy = row[1] * cell + offY;
    if ((cx - point.x) ** 2 + (cy - point.y) ** 2 > r2) continue;
    for (const z of row[2]) if (Number.isFinite(z)) zs.push(z);
  }
  zs.sort((a, b) => a - b);
  const out = [];
  for (const z of zs) {
    if (out.length && z - out[out.length - 1].z < FLOOR_GAP) continue;
    out.push({ z });
  }
  return out;
}

// floorLabels(candidates) → the candidates with a label each: "Floor 1 (z≈-160)",
// numbered from the lowest.
export function floorLabels(candidates) {
  return candidates.map((c, i) => ({ ...c, label: `Floor ${i + 1} (z≈${Math.round(c.z)})` }));
}

// seedFloor(candidates, band) → the floor a newly drawn zone's heights seed from.
// Among the candidates (floorCandidates, ascending) prefer the first whose z lies
// inside the layer band `band` — [zMin, zMax), the half-open convention
// layerIndexForZ applies (replay/layers.js); with several inside, the lowest of
// them. When the band holds none of them, when there is no band (a single-layer
// pack), or when the band's bounds are not finite (zonesInBand's own no-band
// case), the lowest candidate seeds — the behaviour before the layer filter
// existed. null when there are no candidates at all. The rule keeps a zone drawn
// while a layer is on screen inside that layer's band, so the editor's layer
// filter (shownZones) cannot hide the zone that was just drawn.
export function seedFloor(candidates, band) {
  if (!Array.isArray(candidates) || !candidates.length) return null;
  const lo = band ? band.zMin : null;
  const hi = band ? band.zMax : null;
  if (Number.isFinite(lo) && Number.isFinite(hi)) {
    for (const c of candidates) if (c && Number.isFinite(c.z) && c.z >= lo && c.z < hi) return c;
  }
  return candidates[0];
}

// nearestFloor(candidates, z) → the candidate at or below z (the floor a zone sits
// on), else the lowest candidate, else null.
export function nearestFloor(candidates, z) {
  if (!candidates.length) return null;
  let best = null;
  for (const c of candidates) {
    if (c.z <= z + 0.5 && (!best || c.z > best.z)) best = c;
  }
  return best || candidates[0];
}

// hullZRange(planes) → {zMin, zMax}: the height span of an exact game hull, given as its outward
// planes [nx, ny, nz, d] (a point p is inside iff n·p <= d). Every vertex is the meeting of three
// planes, so the lowest and highest vertices that satisfy all the planes are the span. null when the
// planes meet in no vertex (fewer than four planes, or all degenerate).
export function hullZRange(planes) {
  if (!Array.isArray(planes) || planes.length < 4) return null;
  const det3 = (m) =>
    m[0][0] * (m[1][1] * m[2][2] - m[1][2] * m[2][1]) -
    m[0][1] * (m[1][0] * m[2][2] - m[1][2] * m[2][0]) +
    m[0][2] * (m[1][0] * m[2][1] - m[1][1] * m[2][0]);
  let lo = Infinity;
  let hi = -Infinity;
  const n = planes.length;
  for (let i = 0; i < n; i++) {
    for (let j = i + 1; j < n; j++) {
      for (let k = j + 1; k < n; k++) {
        const rows = [planes[i], planes[j], planes[k]];
        const A = rows.map((r) => [r[0], r[1], r[2]]);
        const det = det3(A);
        if (Math.abs(det) < 1e-9) continue;
        const d = rows.map((r) => r[3]);
        // Cramer's rule: replace each column with the right-hand side in turn.
        const p = [0, 1, 2].map((c) => {
          const M = A.map((row, r) => row.map((v, cc) => (cc === c ? d[r] : v)));
          return det3(M) / det;
        });
        const inside = planes.every(([x, y, z, dd]) => x * p[0] + y * p[1] + z * p[2] <= dd + 1e-6);
        if (!inside) continue;
        lo = Math.min(lo, p[2]);
        hi = Math.max(hi, p[2]);
      }
    }
  }
  return Number.isFinite(lo) ? { zMin: lo, zMax: hi } : null;
}

// stepBase(own, other, floorZ) → the z a bound step starts from: the bound's own z, else the other
// bound's z, else the zone's floor. null when none of them is known (the step is unavailable).
export function stepBase(own, other, floorZ) {
  return own ?? other ?? floorZ ?? null;
}

// stepZ(base, primitiveId) → base moved by one jump (56 units) or one crouch jump (65), signed by the
// primitive's delta. null when there is no base.
export function stepZ(base, primitiveId) {
  if (base == null) return null;
  const p = PRIMITIVES.find((x) => x.id === primitiveId);
  if (!p) throw new Error(`unknown height primitive ${primitiveId}`);
  return base + p.delta * (p.kind === 'jumps' ? JUMP_UNITS : CROUCH_JUMP_UNITS);
}

// parseBound(text) → the typed z: null for an empty field (no limit), the number, or undefined for text
// that is not a number (the editor keeps the bound it had).
export function parseBound(text) {
  const t = String(text ?? '').trim();
  if (t === '') return null;
  const n = Number(t);
  return Number.isFinite(n) ? n : undefined;
}
