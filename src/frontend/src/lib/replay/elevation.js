// Elevation marks ("above" / "below") for the replay's radar picture.
//
// Where two floors overlap on one radar picture, a player or item stood
// on one of them and the mark says which. The floors are not drawn by
// hand: the server learns them from the players' confirmed stands in
// the imported matches and Replay reads the document from the analysis
// stream's `floors` block — the same bytes GET /api/elevation/<map>
// serves (see preload.js startElevation) — one column per 2D grid cell
// that has two or more floor heights:
//   {"cell":16,"offX":<num>,"offY":<num>,"columns":[[gx,gy,[z,...]], ...]}
// Column (gx,gy) is centred at (gx*cell+offX, gy*cell+offY); z values are
// floor heights (feet level), ascending. Nothing here is map-specific:
// every number below is a CS2 engine fact (or the geometry of a player
// box against a column), and the same rule runs on every map.
//
// Pure module: buildElevation runs once per replay open (fresh — see
// preload.js startElevation's header); elevationAt runs
// about 20 times a frame and allocates nothing.

import { layerIndexForZ } from './layers.js';
import { CROUCH_HEIGHT, FLOOR_REACH, FLOOR_STEP_HEIGHT } from '../thresholds.generated.js';

// The three geometry constants below are the threshold registry's values
// (internal/thresholds — the one home for shared code constants; the Go
// consumers are internal/floors' clearance probe and floorlearn's scan).
// Re-exported under their rule names so every reader of this module keeps
// one import path.

// Two floor heights closer than this are one floor: CS2's crouched player
// height is 54 units, so nobody can stand between them. Heights at least
// this far apart belong to different levels (a split at gap >= 54).
export const LEVEL_GAP = CROUCH_HEIGHT;

// The most a player can step up onto a floor without jumping: CS2's step
// height is 18 units. A floor counts as the one an entity stands on when
// it is at most 18 units above the entity's feet. Someone jumping, or a
// decoy at rest, takes the floor below them.
export const STEP_HEIGHT = FLOOR_STEP_HEIGHT;

// A player's collision box is 32 units wide and a column is 16 wide, so
// the two overlap (touch) while their centres are less than
// (32 + 16) / 2 = 24 units apart on an axis. The comparison is strict:
// exactly 24 apart is not touching.
export const TOUCH_RADIUS = FLOOR_REACH;

// Packed column key: gx * KEY_SPAN + gy. KEY_SPAN exceeds the range of
// gy (validated to |g| < 32768 below), so every (gx, gy) pair, negative
// indices included, maps to a distinct integer.
const KEY_SPAN = 65536;
const INDEX_LIMIT = 32768;

function isGridIndex(v) {
  return Number.isInteger(v) && v > -INDEX_LIMIT && v < INDEX_LIMIT;
}

// buildElevation(payload, layers) → index | null.
//
// `layers` is the pack's radar layers (zMin/zMax bands, as makeTransform
// returns them); heights are grouped by layerIndexForZ so a floor on one
// radar panel never marks an entity on another. Within one layer the
// sorted heights are split into levels wherever two neighbours are
// LEVEL_GAP or more apart. A (column, layer) with fewer than two levels
// makes no mark, so it is not stored.
//
// Any malformed part (bad header, a non-array column, a non-integer or
// out-of-range index, a non-finite height) makes the whole payload null:
// a body we cannot fully read marks nothing, rather than a partial map.
// An empty column list is also null.
export function buildElevation(payload, layers) {
  if (!payload || typeof payload !== 'object') return null;
  const { cell, offX, offY, columns } = payload;
  if (!Number.isFinite(cell) || cell <= 0) return null;
  if (!Number.isFinite(offX) || !Number.isFinite(offY)) return null;
  if (!Array.isArray(columns) || columns.length === 0) return null;
  const nLayers = Array.isArray(layers) && layers.length ? layers.length : 1;

  const cols = new Map();
  for (const row of columns) {
    if (!Array.isArray(row) || row.length !== 3) return null;
    const [gx, gy, zs] = row;
    if (!isGridIndex(gx) || !isGridIndex(gy) || !Array.isArray(zs)) return null;
    const perLayer = new Array(nLayers).fill(null);
    const byLayer = new Map(); // layer index -> sorted heights
    // Sorting after validation: the contract sends ascending heights, but
    // a stable sort costs nothing and keeps the split below correct.
    const sorted = [];
    for (const z of zs) {
      if (!Number.isFinite(z)) return null;
      sorted.push(z);
    }
    sorted.sort((a, b) => a - b);
    for (const z of sorted) {
      const L = layerIndexForZ(z, layers);
      let hs = byLayer.get(L);
      if (!hs) {
        hs = [];
        byLayer.set(L, hs);
      }
      hs.push(z);
    }
    for (const [L, hs] of byLayer) {
      // Split into levels: a new level starts at each gap >= LEVEL_GAP.
      const lv = new Array(hs.length);
      let level = 0;
      for (let i = 0; i < hs.length; i++) {
        if (i > 0 && hs[i] - hs[i - 1] >= LEVEL_GAP) level++;
        lv[i] = level;
      }
      const n = level + 1;
      if (n < 2) continue; // one level here: nothing to mark
      perLayer[L] = { hs, lv, n };
    }
    if (perLayer.every((e) => e === null)) continue;
    cols.set(gx * KEY_SPAN + gy, {
      cx: gx * cell + offX,
      cy: gy * cell + offY,
      perLayer,
    });
  }
  if (cols.size === 0) return null;
  return { cell, offX, offY, layers: layers || null, cols };
}

// elevationAt(index, x, y, z) → 'above' | 'below' | null.
//
// Candidates are the columns whose centre is strictly within
// TOUCH_RADIUS on both axes that have two or more levels in the entity's
// radar layer. Each candidate's floor is the highest height in that layer
// at or below z + STEP_HEIGHT; a candidate with no such floor is skipped.
// The nearest candidate (by centre distance) decides: the top level
// gives 'above', the bottom level 'below', any middle level null.
// A null index, or a non-finite x, y or z, gives null.
export function elevationAt(index, x, y, z) {
  if (!index) return null;
  if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) return null;
  const L = layerIndexForZ(z, index.layers);
  const zTop = z + STEP_HEIGHT;
  const { cell, offX, offY, cols } = index;
  // Grid cells that can hold a centre within TOUCH_RADIUS: the floor and
  // ceiling of the window edges, widened by one to be safe at the edge.
  const gx0 = Math.floor((x - TOUCH_RADIUS - offX) / cell);
  const gx1 = Math.floor((x + TOUCH_RADIUS - offX) / cell) + 1;
  const gy0 = Math.floor((y - TOUCH_RADIUS - offY) / cell);
  const gy1 = Math.floor((y + TOUCH_RADIUS - offY) / cell) + 1;
  let best = null;
  let bestD = Infinity;
  for (let gx = gx0; gx <= gx1; gx++) {
    for (let gy = gy0; gy <= gy1; gy++) {
      const col = cols.get(gx * KEY_SPAN + gy);
      if (col === undefined) continue;
      const dx = col.cx - x;
      const dy = col.cy - y;
      if (!(Math.abs(dx) < TOUCH_RADIUS && Math.abs(dy) < TOUCH_RADIUS)) continue;
      const e = col.perLayer[L];
      if (e === null || e === undefined) continue;
      // Highest height at or below zTop (the heights are ascending).
      let i = e.hs.length - 1;
      while (i >= 0 && e.hs[i] > zTop) i--;
      if (i < 0) continue;
      const d = dx * dx + dy * dy;
      if (d < bestD) {
        bestD = d;
        const level = e.lv[i];
        best = level === e.n - 1 ? 'above' : level === 0 ? 'below' : null;
      }
    }
  }
  return best;
}
