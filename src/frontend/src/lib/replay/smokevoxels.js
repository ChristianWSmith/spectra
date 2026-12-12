import { SMOKE_RADIUS } from '../thresholds.generated.js';

// lib/replay/smokevoxels.js — the SMOKE VOXEL journal's read model: the
// sidecar's smokevoxels.json (sidecar/smokevoxels.go, captured verbatim
// per smoke in extract/smokevox.go) parsed into the renderer's lookup
// shape and queried per playhead tick. Pure, no fetches, no app state —
// world.js loads the document (fail-soft 404) and the renderer calls
// journalCellsAt.
//
// Wire format (the file header of sidecar/smokevoxels.go is the
// statement):
//
//	{"smokes":[{"r":<round>,"e":<entityId>,"dt":<detTick>,
//	            "et":<expTick>,"p":[x,y,z],"log":"<base64>",
//	            "cells":[[tick,[idx…],[idx…]],…]},…]}
//
// `log` is the networked CSmokeGrenadeProjectile.m_VoxelFrameData journal
// VERBATIM: an append-only walk of frames
// `u16 ordinal | u16 payloadLen | payload` whose payload layout is pinned
// on golden (extract TestGoldenSmokeVoxelFormat §C):
//
//	payload[0] stop-seeding flag (0/1), payload[1] section flags
//	bit0 set → u8 count + count × 8-byte cells [x y z state×5], x,y,z < 32
//	          (the seed occupancy list — frame 0 only on golden)
//	bit1 set → u16 count + count × 10-byte words
//	          [u16 wordIndex < 512][u64 rejection mask, little-endian]
//	tail     → u8 extraCount + extraCount × 20-byte aux records
//	          (golden: 0 everywhere)
//
// `cells` is the RESOLVED delta stream the canonical Go reconstruction
// (internal/smokevox) materialized at import — decode → growth → HE
// carve — as [tick, added, removed] entries of Morton indices (idx =
// spread5(x) | spread5(y)<<1 | spread5(z)<<2). It PREFERRED when
// present: the replay then draws exactly the cells visibility stamped
// against (the marriage — owner 2026-12-06). A record with only `log`
// (predating the stream) reconstructs below — uncarved, since old
// sidecars carry no blast data; absence is ordinary, never a version
// branch.
//
// SIMULATION (the reconstruction gate's verdict — extract
// TestGoldenSmokeVoxelReconstruction pins it on golden): the journal
// carries the smoke's simulation INPUTS, never the filled cloud. This
// module replays them the way that gate established:
//
//   - cell index → (word, bit): MORTON over the 32³ grid with X as the
//     least-significant axis — idx = spread5(x) | spread5(y)<<1 |
//     spread5(z)<<2, word = idx>>6, bit = idx&63. The gate chose it from
//     24 candidates by the blocked envelope's spatial coherence (0.684 vs
//     0.360 for every linear order) and zero seed rejection (0 of 1,680
//     seed cells; every other permutation rejects 210+).
//   - the blocked envelope = every frame's rejection words UNIONED over
//     the journal's life (each cell's refusal is transmitted once), with
//     the SEED subtracted (filled is filled — the seed wins).
//   - growth = one 6-neighbour flood LAYER PER FRAME (the networked
//     7-tick heartbeat: frame n lands at detTick + 7n — the journal
//     carries no per-frame ticks, and heartbeat drift over a smoke's life
//     only shifts the inert tail, since growth finishes in the first
//     ~10 frames), adding only TRAVEL-ELIGIBLE cells (the ≤144 u reach
//     is spent on travel: horizontal distance from the detonation plus the
//     detour around blocked cells, ≤ the replay's SMOKE_RADIUS; an open
//     smoke has no detour, so it is the plain horizontal disc) and within
//     the SEED's own z-envelope (the seed spans the cloud's
//     height at frame 0 — pinned 60–260 u — so growth fills it and never
//     extends it; growing below the seed's lowest cell is not modeled —
//     the journal carries no floor data beneath the cloud's own bottom).
//   - expansion HALTS at the first stop-seeding frame (pinned at 86–96 %
//     of frame life, after growth has long finished — the flag is the
//     journal's own end-of-growth signal).
//
// OPEN ITEM (grid orientation): the journal gives no world frame. The
// seed's barycentre pins bytes 0/1 as the horizontal axes and byte 2 as
// up (95.6 % of cells at/above det height), but WHICH horizontal byte is
// world X, and whether either is mirrored, is unverified — this module
// reads byte0 → X, byte1 → Y, both positive (the natural reading, and
// sign-invariant under every reconstruction pin). A displaced footprint
// against map walls would be the tell; never guess further than that.

// smokeVoxKey — the Map key of one smoke's journal: the stored round plus
// the projectile entity id (the generic smokegrenade_detonate row's
// `entityid` — the world stamps it as `smokeEntity`, the same stamp the
// fire side uses).
export function smokeVoxKey(round, entity) {
  return `${round}:${entity}`;
}

// VOX_DIM / VOX_CELL_U / VOX_CENTER — the 32³ grid of 20 u cells centred
// on the detonation position (world = det + (cell − 15.5) · 20 per axis,
// pinned on all 127 golden smokes).
export const VOX_DIM = 32;
export const VOX_CELL_U = 20;
export const VOX_CENTER = 15.5;
// VOX_RADIUS_U — the horizontal growth bound (the registry's SMOKE_RADIUS).
export const VOX_RADIUS_U = SMOKE_RADIUS;
// VOX_FRAME_TICKS — the networked heartbeat (m_nVoxelUpdate: fixed 7-tick
// cadence, pinned on golden; frame n lands at detTick + n · this).
export const VOX_FRAME_TICKS = 7;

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

// decodeLog — one journal's bytes → frame records
// {ord, stop, cells: [{x,y,z}], rejs: [{word, lo, hi}]} (masks split into
// two 32-bit halves — JS has no u64). Returns null on ANY structural
// violation (never a guessed frame): the renderer then treats the whole
// record as absent and draws the fixed-radius circle.
export function decodeLog(bytes) {
  if (!bytes || !bytes.length) return null;
  const frames = [];
  let pos = 0;
  while (pos < bytes.length) {
    if (pos + 4 > bytes.length) return null;
    const pl = bytes[pos + 2] | (bytes[pos + 3] << 8);
    if (pos + 4 + pl > bytes.length) return null;
    const p = bytes.subarray(pos + 4, pos + 4 + pl);
    if (p.length < 2 || p[0] > 1) return null;
    const flags = p[1];
    if (flags & ~3) return null;
    const frame = { ord: frames.length, stop: p[0] === 1, cells: [], rejs: [] };
    let off = 2;
    if (flags & 1) {
      if (p.length < 3) return null;
      const cnt = p[2];
      off = 3;
      if (off + cnt * 8 > p.length) return null;
      for (let i = 0; i < cnt; i++) {
        const x = p[off + i * 8];
        const y = p[off + i * 8 + 1];
        const z = p[off + i * 8 + 2];
        if (x >= 32 || y >= 32 || z >= 32) return null;
        frame.cells.push({ x, y, z });
      }
      off += cnt * 8;
    }
    if (flags & 2) {
      if (off + 2 > p.length) return null;
      const cnt = p[off] | (p[off + 1] << 8);
      off += 2;
      if (off + cnt * 10 > p.length) return null;
      for (let i = 0; i < cnt; i++) {
        const word = p[off + i * 10] | (p[off + i * 10 + 1] << 8);
        if (word >= 512) return null;
        const base = off + i * 10 + 2;
        const lo = (p[base] | (p[base + 1] << 8) | (p[base + 2] << 16) | (p[base + 3] << 24)) >>> 0;
        const hi = (p[base + 4] | (p[base + 5] << 8) | (p[base + 6] << 16) | (p[base + 7] << 24)) >>> 0;
        frame.rejs.push({ word, lo, hi });
      }
      off += cnt * 10;
    }
    if (off >= p.length) return null;
    const ec = p[off];
    off++;
    if (off + ec * 20 > p.length) return null;
    off += ec * 20;
    if (off !== p.length) return null;
    frames.push(frame);
    pos += 4 + pl;
  }
  return frames.length ? frames : null;
}

// bitset helpers over the 32768-cell grid (Uint32Array of 1024 words).
function bitHas(set, idx) {
  return (set[idx >> 5] & (1 << (idx & 31))) !== 0;
}
function bitSet(set, idx) {
  set[idx >> 5] |= 1 << (idx & 31);
}
function bitClear(set, idx) {
  set[idx >> 5] &= ~(1 << (idx & 31));
}

// growNeighbors — the cell's 6-neighbourhood as Morton indices (resolved
// per axis: Morton is not translation-invariant, so offsets are encoded
// fresh).
function growNeighbors(x, y, z, out) {
  if (x > 0) out.push(mortonEncode(x - 1, y, z));
  if (x < 31) out.push(mortonEncode(x + 1, y, z));
  if (y > 0) out.push(mortonEncode(x, y - 1, z));
  if (y < 31) out.push(mortonEncode(x, y + 1, z));
  if (z > 0) out.push(mortonEncode(x, y, z - 1));
  if (z < 31) out.push(mortonEncode(x, y, z + 1));
}

// reconstruct — the journal's frames → growth STEPS: the seed at frame 0,
// then one bounded flood layer per frame (see the module header for the
// semantics). Returns {steps: [{tick, added: number[]}], final: number[]}
// of Morton cell indexes; tick = detTick + 7 · frame ordinal. A journal
// whose frames carry no seed decodes to null (absence — the renderer
// draws the circle; a cloud with no start is never invented).
export function reconstruct(frames, detTick) {
  if (!frames || !frames.length) return null;
  const seedFrame = frames.find((f) => f.cells.length > 0);
  if (!seedFrame) return null;

  // blocked envelope: union of every frame's rejection words, seed-wins.
  const blocked = new Uint32Array(1024);
  for (const f of frames) {
    for (const r of f.rejs) {
      for (let b = 0; b < 64; b++) {
        const half = b < 32 ? r.lo : r.hi;
        if (half & (1 << (b & 31))) bitSet(blocked, r.word * 64 + b);
      }
    }
  }
  const seed = [];
  let seedZLo = 31;
  let seedZHi = 0;
  for (const c of seedFrame.cells) {
    const idx = mortonEncode(c.x, c.y, c.z);
    bitClear(blocked, idx); // the seed wins over a rejection mention
    seed.push(idx);
    if (c.z < seedZLo) seedZLo = c.z;
    if (c.z > seedZHi) seedZHi = c.z;
  }

  // growth bounds (the gate's model constants): horizontal ≤144 u from
  // the detonation centre, vertical inside the seed's own z-envelope.
  const inBounds = (x, y, z) => {
    const dx = (x - VOX_CENTER) * VOX_CELL_U;
    const dy = (y - VOX_CENTER) * VOX_CELL_U;
    if (dx * dx + dy * dy > VOX_RADIUS_U * VOX_RADIUS_U) return false;
    return z >= seedZLo && z <= seedZHi;
  };

  // travel-budget eligibility (the canonical rule, mirrored from
  // smokevox.go travelEligible): the ≤144 u reach is spent on travel.
  const elig = travelEligible(seed, blocked, inBounds);

  const filled = new Uint32Array(1024);
  const steps = [];
  let seeded = false;
  const neigh = [];
  for (const f of frames) {
    if (!seeded) {
      if (!f.cells.length) continue;
      const added = [];
      for (const idx of seed) {
        if (!bitHas(filled, idx)) {
          bitSet(filled, idx);
          added.push(idx);
        }
      }
      seeded = true;
      if (added.length) steps.push({ tick: detTick + VOX_FRAME_TICKS * f.ord, added });
      continue;
    }
    if (f.stop) break; // stop-seeding: growth's own end-of-growth signal
    const layer = [];
    for (let idx = 0; idx < 32768; idx++) {
      if (!bitHas(filled, idx)) continue;
      const [x, y, z] = idxToCell(idx);
      neigh.length = 0;
      growNeighbors(x, y, z, neigh);
      for (const ni of neigh) {
        if (bitHas(filled, ni) || !bitHas(elig, ni)) continue;
        layer.push(ni);
      }
    }
    // An empty layer means every reachable, eligible cell is
    // already filled — the graph and bounds are static, so no later frame
    // can ever add again. Growth is done; skip the remaining ~190 frames
    // (the load-time cost of scanning the grid per frame).
    if (!layer.length) break;
    const added = [];
    for (const ni of layer) {
      if (!bitHas(filled, ni)) {
        bitSet(filled, ni);
        added.push(ni);
      }
    }
    if (added.length) steps.push({ tick: detTick + VOX_FRAME_TICKS * f.ord, added });
  }
  const final = [];
  for (let idx = 0; idx < 32768; idx++) if (bitHas(filled, idx)) final.push(idx);
  return { steps, final };
}

// Geodesic step costs (world units, integer so Go and JS agree bit-for-bit):
// face 20, edge 28 (≈20√2), corner 35 (≈20√3). GEO_INF = unreachable.
const GEO_COST_FACE = 20;
const GEO_COST_EDGE = 28;
const GEO_COST_CORNER = 35;
const GEO_INF = 0x7fffffff;

// geodesic — least travel cost from the seed cells to every grid cell over
// the in-bounds cells (inB), 26-neighbour steps. blocked === null is the
// open field; otherwise a step may not enter a blocked cell nor cut between
// blocked cells (forbidden if any lattice point strictly inside its box is
// blocked). Mirrors smokevox.go geodesic.
function geodesic(seed, blocked, inB) {
  const dist = new Int32Array(32768).fill(GEO_INF);
  const hd = []; // binary min-heap of [cost, idx]
  const hpush = (d, idx) => {
    hd.push([d, idx]);
    let i = hd.length - 1;
    while (i > 0) {
      const p = (i - 1) >> 1;
      if (hd[p][0] <= hd[i][0]) break;
      [hd[p], hd[i]] = [hd[i], hd[p]];
      i = p;
    }
  };
  const hpop = () => {
    const top = hd[0];
    const last = hd.pop();
    if (hd.length) {
      hd[0] = last;
      let i = 0;
      for (;;) {
        const l = 2 * i + 1;
        const r = l + 1;
        let m = i;
        if (l < hd.length && hd[l][0] < hd[m][0]) m = l;
        if (r < hd.length && hd[r][0] < hd[m][0]) m = r;
        if (m === i) break;
        [hd[m], hd[i]] = [hd[i], hd[m]];
        i = m;
      }
    }
    return top;
  };
  for (const c of seed) {
    if (dist[c] !== 0) {
      dist[c] = 0;
      hpush(0, c);
    }
  }
  while (hd.length) {
    const [d, idx] = hpop();
    if (d !== dist[idx]) continue;
    const [x, y, z] = idxToCell(idx);
    for (let dz = -1; dz <= 1; dz++)
      for (let dy = -1; dy <= 1; dy++)
        for (let dx = -1; dx <= 1; dx++) {
          if (dx === 0 && dy === 0 && dz === 0) continue;
          const nx = x + dx;
          const ny = y + dy;
          const nz = z + dz;
          if (nx < 0 || ny < 0 || nz < 0 || nx > 31 || ny > 31 || nz > 31) continue;
          if (!inB(nx, ny, nz)) continue;
          const nc = mortonEncode(nx, ny, nz);
          if (blocked && (bitHas(blocked, nc) || squeezesBlocked(x, y, z, dx, dy, dz, blocked))) continue;
          const nz3 = (dx !== 0) + (dy !== 0) + (dz !== 0);
          const cost = nz3 === 1 ? GEO_COST_FACE : nz3 === 2 ? GEO_COST_EDGE : GEO_COST_CORNER;
          const nd = d + cost;
          if (nd < dist[nc]) {
            dist[nc] = nd;
            hpush(nd, nc);
          }
        }
  }
  return dist;
}

// squeezesBlocked — a diagonal step passes between blocked cells: any
// lattice point strictly inside its box (the non-empty proper subsets of its
// nonzero axis offsets) is blocked. Mirrors smokevox.go squeezesBlocked.
function squeezesBlocked(x, y, z, dx, dy, dz, blocked) {
  for (const ox of [0, dx])
    for (const oy of [0, dy])
      for (const oz of [0, dz]) {
        if ((ox === 0 && oy === 0 && oz === 0) || (ox === dx && oy === dy && oz === dz)) continue;
        const px = x + ox;
        const py = y + oy;
        const pz = z + oz;
        if (px < 0 || py < 0 || pz < 0 || px > 31 || py > 31 || pz > 31) continue;
        if (bitHas(blocked, mortonEncode(px, py, pz))) return true;
      }
  return false;
}

// travelEligible — the growth's fill set (seed cells excluded: always filled).
// A cell is eligible when the seed reaches it over in-bounds unblocked cells
// and horizontalDistance(cell, det) + detour ≤ VOX_RADIUS_U, detour =
// gFree − gOpen. Mirrors smokevox.go travelEligible.
function travelEligible(seed, blocked, inB) {
  const gOpen = geodesic(seed, null, inB);
  const gFree = geodesic(seed, blocked, inB);
  const elig = new Uint32Array(1024);
  for (let idx = 0; idx < 32768; idx++) {
    if (gFree[idx] === GEO_INF) continue;
    const [x, y] = idxToCell(idx);
    const dx = (x - VOX_CENTER) * VOX_CELL_U;
    const dy = (y - VOX_CENTER) * VOX_CELL_U;
    const hdist = Math.sqrt(dx * dx + dy * dy);
    const detour = gFree[idx] - gOpen[idx];
    if (hdist + detour <= VOX_RADIUS_U) bitSet(elig, idx);
  }
  return elig;
}

// base64Bytes — one wire `log` string → bytes. Browsers and node both
// provide atob; a malformed string answers null (absence).
function base64Bytes(s) {
  if (typeof s !== 'string' || !s.length) return null;
  try {
    const bin = atob(s);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  } catch {
    return null;
  }
}

// parseSmokeVoxDoc — one smokevoxels.json document → Map<smokeVoxKey,
// journal>, each journal {round, entity, detTick, expTick, det: {x,y,z},
// steps, final}. Fail-soft per record, per document: a malformed record
// (bad field, undecodable log, no seed) is DROPPED — absence is the
// renderer's circle-fallback signal, never a fabricated journal — and a
// malformed document (not an object, no `smokes` array) yields null (the
// same answer as a 404).
//
// TWO input paths, one output shape (the marriage — owner 2026-12-06):
//
//   - `cells` — the RESOLVED delta stream the canonical Go reconstruction
//     (internal/smokevox) materialized at import: [tick, added, removed]
//     entries of Morton indices, the HE carve already applied (removed =
//     carved cells, a later added = regrow). Preferred when present: the
//     replay draws exactly what visibility stamped against.
//   - `log` only — a record predating the stream: reconstruct here (the
//     pinned model below), uncarved — old sidecars carry no blast data,
//     and pre-migration absence is ordinary, never a version branch.
export function parseSmokeVoxDoc(doc) {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.smokes)) return null;
  const out = new Map();
  for (const s of doc.smokes) {
    if (!s || !Number.isFinite(s.r) || !Number.isFinite(s.e) || !Number.isFinite(s.dt)) continue;
    if (!Array.isArray(s.p) || s.p.length !== 3 || !s.p.every(Number.isFinite)) continue;
    const base = {
      round: s.r,
      entity: s.e,
      detTick: s.dt,
      expTick: Number.isFinite(s.et) ? s.et : 0,
      det: { x: s.p[0], y: s.p[1], z: s.p[2] },
      _cache: { upto: -1, set: new Set() },
    };
    if (Array.isArray(s.cells) && s.cells.length) {
      const steps = deltaSteps(s.cells);
      if (steps) {
        out.set(smokeVoxKey(s.r, s.e), { ...base, steps, final: null });
        continue;
      }
    }
    const bytes = base64Bytes(s.log);
    if (!bytes) continue;
    const frames = decodeLog(bytes);
    if (!frames) continue;
    const sim = reconstruct(frames, s.dt);
    if (!sim) continue;
    out.set(smokeVoxKey(s.r, s.e), { ...base, steps: sim.steps, final: sim.final });
  }
  return out.size ? out : null;
}

// deltaSteps — the stored `cells` stream → the journal's step shape
// ({tick, added, removed} of Morton indices). Each entry is
// [tick, added?, removed?] (removed omitted when the entry only adds).
// A structurally odd entry (no tick, non-array payload) makes the whole
// record fall back to the log path — never a half-applied stream.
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
