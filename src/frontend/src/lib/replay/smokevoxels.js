// lib/replay/smokevoxels.js — the SMOKE VOXEL cloud's read model. The replay
// stream (analysis.json, the `smokes` block: sidecar/analysis.go) carries each
// smoke's RESOLVED cell delta stream, computed by the producer
// (internal/smokerule: the journal pairing, the canonical reconstruction in
// internal/smokevox, and the HE carve). This module parses those rows into the
// renderer's lookup shape and answers the cloud at a playhead tick. It applies
// no rule of its own: no journal is decoded here, and a smoke with no cells in
// the stream has no cloud (the renderer draws its fixed-radius circle).
//
// Row shape (one per smoke generation):
//
//	[round, entityId, detTick, expTick|null, x, y, z, cells]
//
// `cells` is the delta stream: ascending [tick, added, removed] entries of
// Morton indices (idx = spread5(x) | spread5(y)<<1 | spread5(z)<<2, word order
// as the Go encoder writes it). `removed` covers the HE carve's temporary
// removals; a later `added` restores them (regrow). The first entry carries
// the seed.
//
// Grid mapping (pinned on golden, extract TestGoldenSmokeVoxelReconstruction):
// cell index → (x, y, z) over the 32³ grid, X least significant; the world
// position is det + (cell − 15.5) · 20 per axis.

// smokeVoxKey — the Map key of one smoke's journal: the stored round plus
// the projectile entity id (the generic smokegrenade_detonate row's
// `entityid` — the world stamps it as `smokeEntity`, the same stamp the
// fire side uses).
export function smokeVoxKey(round, entity) {
  return `${round}:${entity}`;
}

// VOX_CELL_U / VOX_CENTER — the 32³ grid of 20 u cells centred on the
// detonation position (world = det + (cell − 15.5) · 20 per axis).
export const VOX_CELL_U = 20;
export const VOX_CENTER = 15.5;

// spread5 — interleave the low 5 bits of v across a 15-bit Morton index.
function spread5(v) {
  let r = 0;
  for (let i = 0; i < 5; i++) if (v & (1 << i)) r |= 1 << (3 * i);
  return r;
}

// mortonEncode — the pinned cell → linear index (X least-significant).
export function mortonEncode(x, y, z) {
  return spread5(x) | (spread5(y) << 1) | (spread5(z) << 2);
}

// decodeTable — idx → [x, y, z] for the pinned mapping, built once.
let decodeTable = null;
function idxToCell(idx) {
  if (!decodeTable) {
    decodeTable = new Uint8Array(32768 * 3);
    for (let z = 0; z < 32; z++) {
      for (let y = 0; y < 32; y++) {
        for (let x = 0; x < 32; x++) {
          const i = mortonEncode(x, y, z);
          decodeTable[i * 3] = x;
          decodeTable[i * 3 + 1] = y;
          decodeTable[i * 3 + 2] = z;
        }
      }
    }
  }
  return [decodeTable[idx * 3], decodeTable[idx * 3 + 1], decodeTable[idx * 3 + 2]];
}


// parseSmokeVoxRows — the analysis stream's `smokes` rows → Map<smokeVoxKey,
// journal>, each journal {round, entity, detTick, expTick, det: {x,y,z},
// steps, _cache}. A malformed row (not an array of the row shape, a bad
// identity or position, an empty or structurally odd cell stream) is DROPPED:
// absence is the renderer's fixed-radius fallback, never a fabricated cloud.
// null (no rows, not an array) when no row survives.
export function parseSmokeVoxRows(rows) {
  if (!Array.isArray(rows)) return null;
  const out = new Map();
  for (const r of rows) {
    if (!Array.isArray(r) || r.length !== 8) continue;
    const [round, entity, detTick, expTick, x, y, z, cells] = r;
    if (![round, entity, detTick, x, y, z].every(Number.isFinite)) continue;
    if (expTick !== null && !Number.isFinite(expTick)) continue;
    if (!Array.isArray(cells)) continue;
    const steps = deltaSteps(cells);
    if (!steps) continue;
    out.set(smokeVoxKey(round, entity), {
      round,
      entity,
      detTick,
      expTick: expTick === null ? 0 : expTick,
      det: { x, y, z },
      steps,
      _cache: { upto: -1, set: new Set() },
    });
  }
  return out.size ? out : null;
}

// deltaSteps — the stored `cells` stream → the journal's step shape
// ({tick, added, removed} of Morton indices). Each entry is
// [tick, added?, removed?] (removed omitted when the entry only adds).
// A structurally odd entry (no tick, non-array payload) makes the whole
// record absent — never a half-applied stream.
function deltaSteps(cells) {
  const steps = [];
  for (const e of cells) {
    if (!Array.isArray(e) || !Number.isFinite(e[0])) return null;
    const step = { tick: e[0], added: e[1] || [], removed: e[2] || [] };
    if (!Array.isArray(step.added) || !Array.isArray(step.removed)) return null;
    steps.push(step);
  }
  return steps.length ? steps : null;
}


// journalExtentU — the far-edge distance (world u) from `origin` to the
// outermost point of ANY cell the journal ever adds, over its whole life
// (a later-removed cell still counts: the lifetime timer is sized to the
// shape's largest extent, so it only ever shrinks). 0 for an empty
// journal. The renderer caches the result per journal.
export function journalExtentU(journal, origin) {
  if (!journal || !journal.steps) return 0;
  const det = journal.det;
  let max = 0;
  for (const s of journal.steps) {
    for (const idx of s.added || []) {
      const [x, y] = idxToCell(idx);
      const dx = det.x + (x - VOX_CENTER) * VOX_CELL_U - origin.x;
      const dy = det.y + (y - VOX_CENTER) * VOX_CELL_U - origin.y;
      const d = Math.hypot(dx, dy);
      if (d > max) max = d;
    }
  }
  // the cell's far corner: half its side times sqrt 2
  return max ? max + VOX_CELL_U * Math.SQRT1_2 : 0;
}

// journalCellsAt — ONE smoke's cloud at tick T: apply every step at or
// before T (binary search over the steps' ticks), then map the set to
// WORLD positions (det + (cell − 15.5) · 20 per axis — the pinned grid
// mapping; see the header's orientation note). Steps carry added AND
// removed cells (the HE carve's removals and their regrows), so a step
// applies both — the set is replayed in order, never unioned blind.
// Returns [] before the detonation, and after the last step the final
// set (hold — the journal carries no decay; the renderer's existing end
// fade handles the visual death). A small forward cache keeps the
// per-frame cost to the delta: scrubbing backwards rebuilds from the
// seed (cheap — one smoke's whole life is a few thousand adds).
export function journalCellsAt(journal, tick) {
  if (!journal || !Number.isFinite(tick)) return [];
  const steps = journal.steps;
  // last step with step.tick <= tick
  let lo = 0;
  let hi = steps.length - 1;
  let found = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (steps[mid].tick <= tick) {
      found = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  const cache = journal._cache;
  if (found < cache.upto) {
    cache.upto = -1;
    cache.set.clear();
  }
  for (let i = cache.upto + 1; i <= found; i++) {
    const s = steps[i];
    for (const idx of s.removed || []) cache.set.delete(idx);
    for (const idx of s.added || []) cache.set.add(idx);
  }
  cache.upto = found;
  if (cache.set.size === 0) return [];
  const det = journal.det;
  const out = [];
  for (const idx of cache.set) {
    const [x, y, z] = idxToCell(idx);
    out.push({
      x: det.x + (x - VOX_CENTER) * VOX_CELL_U,
      y: det.y + (y - VOX_CENTER) * VOX_CELL_U,
      z: det.z + (z - VOX_CENTER) * VOX_CELL_U,
    });
  }
  return out;
}
