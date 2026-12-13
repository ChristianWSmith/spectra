// lib/replay/world.js — THE replay WORLD dataset: the match-static half
// of the replay, decoupled from the landmark feed (the product owner's
// top priority — the two products share one event vocabulary and
// nothing else).
//
//   OWNS  · the once-per-match fetch: the kinds:DRAW_KINDS anchor read
//           + its side channels (the death-drop payload projection, the
//           per-kill victimHelmet stamp from the state stream, the
//           grenade-entity hydration, the buytime_ended boundary the
//           kit evidence needs, the recorded lingering-area ends
//           — smokegrenade_expired / inferno_expire paired to their
//           start rows and stamped as `areaEndTick` — and the per-tick
//           projectile flight tracks (sidecar tracks.json: the true
//           grenade paths the renderer draws over the stored endpoints);
//         · the canonical world NORMALIZATION (landmarks.normalizeWorld
//           — no claim gate, no round policy, no category stamp: the
//           feed's rules never reach the world);
//         · the world PUSHES at startEngine: renderer.setGrenadeTracks
//           + setLandmarks + setKitEvidence + setDecoyPlan, and the sfx
//           engine's setLandmarks + setDecoyPlan — both halves take the
//           SAME world object, so the two consumers can never see
//           different rows.
//
//   LOADS ONCE, PUSHES ONCE: load() creates the world once per match
//   load; the pushes run in startEngine (and the sfx microtask), never
//   on a filter edit — the dataset has no filter dependency to react
//   with. Its identity is the session's: the live-stats cursor and the
//   kit evidence key off it (Replay's drawNorm/kitEv deriveds are
//   aliases of world.rows / world.kitEv).
//
//   DOES NOT OWN: the decoy plan's DERIVATION (decoy.js is pure, but
//   the plan needs Replay's engine/sideAt closures — Replay computes it
//   and passes it into the pushes), the live-stats rows (a $derived over
//   world.rows), and the pre-engine fail-soft decoy re-push in load()
//   (rows may not exist yet; startEngine re-pushes the real one).
//
// Every read here is fail-soft: a failed side channel yields its empty
// value (no stamps → no drop markers, no helmet cues, "no buy evidence")
// and never a load error — the exact contract the inline code had.
import { getEvents, getGenericEvents, getEventDetails } from '../services.js';
import { DRAW_KINDS, normalizeWorld } from './landmarks.js';
import { slotAliveHelmetAt } from './sfx.js';
import { buildKitEvidence, buyEndsFromRows } from './kits.js';
import { parseFiresDoc, parseFireOuts, fireCellKey } from './firecells.js';
import { parseSmokeVoxDoc } from './smokevoxels.js';
import { parseDoorRuns } from './doors.js';
import { frameProbe } from './frameprobe.js';

// The grenade kinds whose rows carry a projectile entity (the bulk
// EventDetail read hydrates it — see hydrateGrenadeEntities).
const GRENADE_KINDS = new Set(['grenade_throw', 'grenade', 'grenade_bounce']);

// BULK_CHUNK — the ids per GetEventDetails IPC call: the same number as
// the store's IN-list chunk (internal/store inListChunk), so one call is
// one SQL statement and neither side has to split the other's payload.
// Exported for world-hydration.test.js, which pins the chunk boundary.
export const BULK_CHUNK = 400;

// AREA_END_JOBS — the recorded lingering-area END pairs stamped onto the
// typed smoke/fire rows (`areaEndTick` — the renderer's OWN end for the
// roundcut 'area' policy). Each job pairs its two GENERIC rows by
// entityid + round — the verified pairing (CS2.md "Smoke ⇄ fire
// interactions": 707 smokegrenade_detonate → smokegrenade_expired pairs,
// 626 inferno_startburn → inferno_expire fires with identical positions)
// — then bridges the pair to the typed row by (bucket, round, tick): the
// typed row and its generic START row are the SAME game event, demoinfocs
// dispatching the typed handler and then GenericGameEvent inside ONE
// handleGameEvent call (game_events.go), while blastFor (extract) and the
// generic writer both read IngameTick() there — so their ticks are equal
// by construction, never matched by guesswork (measured on the dev
// library: 123/123 smokegrenade_detonate and 111/111 inferno_startburn
// rows have their typed `grenade` row at the SAME tick+round). A pair
// that cannot honestly match (missing entityid, no preceding start, a
// round mismatch, a non-positive span) stamps NOTHING: the row keeps NO
// field and the renderer falls back to its measured natural lifetime.
const AREA_END_JOBS = [
  { bucket: 'smoke', start: 'smokegrenade_detonate', end: 'smokegrenade_expired' },
  { bucket: 'fire', start: 'inferno_startburn', end: 'inferno_expire' },
];

// GENERIC_PAGE — an EXPLICIT page for these reads: the store's default is
// 500 rows (hard cap 5000) and one match can hold more of a single name
// than that (the dev pool's densest name tops out at 774), so the default
// would silently truncate pairs. 5000 is the store's cap: one call per
// name covers every match, and even a beyond-cap name degrades to fewer
// pairs (rows come back in rowid order, so a truncated page can only MISS
// a pair, never cross one).
const GENERIC_PAGE = 5000;

// HYDRATION_UNIT — the onProgress unit for the hydration denominator,
// lowercase-plural like the preload ledger's other units ('images' in
// the pack stage, 'bytes' in positions): one unit per unique grenade
// detail id ATTEMPTED. 'grenade reads' names the work the denominator
// actually counts — the bulk GetEventDetails reads, not rows or bytes.
const HYDRATION_UNIT = 'grenade reads';

// loadWorld — the ONE match-static world fetch. Sequential like the
// inline code it replaces: the anchor read and its side channel first,
// then the grenade hydration, then the buytime boundary (the kit
// evidence's second input) and the recorded area ends — so startEngine's
// pushes always see a complete world.
//
//   matchId   — the match to load.
//   players   — meta.players (the sidecar slot table): the victimHelmet
//               stamp resolves the victim's STEAM id through it to a
//               slot (EventRow carries no slot).
//   stateIndex— the parsed position stream (null = no stream): the
//               helmet read needs it, and without it every kill stamps
//               helmet null → silence, never a guess.
//   ticks     — data.ticks: the LAST frame ≤ the kill tick (the stamp's
//               binary search); null → no stamps.
//   tickRate  — meta.tickRate: the kit evidence's window arithmetic.
//   onProgress — OPTIONAL, additive: {done, total, unit} reports in the
//               preload ledger's vocabulary (preload.js: the pack stage
//               reports unit 'images', positions unit 'bytes'; this one
//               reports unit 'grenade reads' — one unit per unique
//               grenade detail id ATTEMPTED). Absent (default) = zero
//               reports, exactly today's behavior. It fires ONCE with
//               {done: 0, total: <unique grenade ids>, unit} immediately
//               BEFORE the bulk chunk reads start — and only when they
//               WILL run: a match with no bounce rows reports NOTHING
//               (indeterminate is honest; claiming work that never ran
//               is not; the binding resolves statically with the module
//               graph, so there is no runtime import that could fail
//               here) — then once per
//               chunk SETTLE: each chunk adds its own length to done
//               whether it RESOLVED or REJECTED (fail-soft contract: a
//               failed chunk's ids were attempted work, so done reaches
//               total even when every chunk rejects — the bar never
//               sticks below 100%). The anchor/drop/buytime/area-end
//               reads are IPC calls with no honest count → never reported
//               (an invented step denominator is the fake-stage this
//               ledger refuses). The bar may reach 100% while the
//               trailing buytime + area-end reads and normalize still
//               finish — the denominator counts the hydration reads; the
//               stage completes when the whole load resolves — honest,
//               since every counted id was really attempted.
// frameprobe: the world-load span (every path, success or throw) — the
// body is unchanged in loadWorldBody below.
export async function loadWorld(opts) {
  const worldT0 = performance.now();
  try {
    return await loadWorldBody(opts);
  } finally {
    frameProbe.mark('world.load', performance.now() - worldT0);
  }
}

// dropPayload reads one weapon_drop row's detail JSON into the drop fields the
// renderer draws: cat ("gun" | "util" | "kit", "" when absent) and the gun's
// mag/reserve (null when the payload carries none, never 0).
function dropPayload(detailJson) {
  let p;
  try {
    p = JSON.parse(detailJson || '{}');
  } catch {
    return { cat: '', mag: null, reserve: null };
  }
  const int = (v) => (Number.isInteger(v) ? v : null);
  return { cat: typeof p.cat === 'string' ? p.cat : '', mag: int(p.mag), reserve: int(p.reserve) };
}

async function loadWorldBody({ matchId, players, stateIndex, ticks, tickRate, onProgress }) {
  const rows = await getEvents({ matchId, kinds: DRAW_KINDS, offset: 0, limit: 0 }).catch(() => []);
  // The drop payload (cat, mag, reserve) rides each weapon_drop row's own
  // detail: one bulk read by the rows' ids (a drop id is negative and names
  // its death_drops row). Keyed by id, so a kill row can never take a drop's
  // payload. Fail-soft: a rejected read means no drop carries a payload.
  const dropIds = (rows || []).filter((r) => r && r.kind === 'weapon_drop').map((r) => r.id);
  const dropDetails = dropIds.length ? await getEventDetails(dropIds).catch(() => []) : [];
  const dropsById = new Map((dropDetails || []).map((d) => [d.id, dropPayload(d.detailJson)]));
  // The slot table the helmet stamp resolves through (meta.players — the
  // SAME table buildStateIndex numbers slots by).
  const slotBySteam = new Map();
  (players || []).forEach((p, i) => {
    if (p && p.steamId != null) slotBySteam.set(String(p.steamId), i);
  });
  const stamped = (rows || []).map((r) => {
    const d = dropsById.get(r.id);
    const withDrop = d
      ? { ...r, dropCat: d.cat, dropAmmo: { mag: d.mag, reserve: d.reserve } }
      : r;
    return stampVictimHelmet(withDrop, { slotBySteam, stateIndex, ticks });
  });
  const hydrated = await hydrateGrenadeEntities(stamped, onProgress);
  // buytime_ended — the ONE generic read the defuse-kit evidence needs:
  // the per-round buy-window boundary that separates a kit bought on the
  // buy menu from one taken off a dead CT (both are the SAME item_pickup
  // row — only buytime tells them apart, lib/replay/kits.js). Round -1 =
  // all rounds in ONE call; limit 0 = the store's default page (500).
  // Fail-soft: an error → [] → an EMPTY boundary map, and a round with
  // no row reads as "no buy evidence" (never an invented buy window).
  const bt = await getGenericEvents(matchId, 'buytime_ended', -1, 0, 0).catch(() => []);
  // The recorded lingering-area ends (AREA_END_JOBS): fail-soft like
  // every side channel — a rejected read yields an EMPTY map and every
  // smoke/fire row keeps NO `areaEndTick`, so the renderer falls back to
  // its measured natural lifetime (never an invented end).
  const { starts: areaStarts } = await loadAreaEnds(matchId);
  // The per-tick projectile flight tracks (sidecar tracks.json): fetched
  // with the recorded area ends — both are fail-soft side channels that
  // only shape what the replay draws. null (no stream / failed read) →
  // the renderer draws the stored-endpoint chords it draws today.
  const tracks = await loadGrenadeTracks(matchId);
  // The per-frame inferno cell streams (sidecar fires.json): the third
  // fail-soft side channel — null (404 / failed read / malformed) → the
  // renderer draws the fixed-radius fire circle it draws today. Both
  // projections of the one document ride together: the cell streams and
  // the per-fire flame-out stamps (`o`).
  const fires = await loadFireCells(matchId);
  // The per-smoke voxel journals (sidecar smokevoxels.json): the fourth
  // fail-soft side channel — null (404 / failed read / malformed) → the
  // renderer draws the fixed-radius smoke circle it draws today.
  const smokeVox = await loadSmokeVoxels(matchId);
  // The per-match door pose timeline (sidecar doors.json): the fifth
  // fail-soft side channel — null (404 / failed read / malformed, e.g.
  // a demo with no door entities) → the renderer draws every door of
  // the map at its closed lump pose.
  const doors = await loadDoors(matchId);
  return buildWorld(
    hydrated,
    buyEndsFromRows(bt),
    areaStarts,
    tickRate,
    tracks,
    fires,
    smokeVox,
    doors,
  );
}

// buildWorld — raw (stamped) anchor rows → THE world object: the
// canonical normalization once (plus the recorded area-end stamp, which
// needs the bucket normalizeWorld computes) and the match-static kit
// evidence built from it (all inputs are match-static, so it never
// rebuilds). kitEv stays null while there is no boundary at all — an
// unknown answer, never a guessed one — exactly the tri-state the cards
// read.
function buildWorld(rawRows, buyEnds, areaStarts, tickRate, tracks, fires, smokeVox, doors) {
  const fireOuts = (fires && fires.outs) || null;
  const rows = (rawRows || [])
    .map((r) => normalizeWorld(r))
    .filter(Boolean)
    .map((r) => stampFireOut(stampAreaEntity(stampAreaEnd(r, areaStarts), areaStarts), fireOuts));
  return {
    rows,
    buyEnds: buyEnds || null,
    kitEv: buyEnds ? buildKitEvidence(rows, buyEnds, tickRate) : null,
    // Per-tick projectile flight tracks (loadGrenadeTracks): a Map
    // entityId → [{tick,x,y,z}…], or null when the match has no track
    // stream — the renderer then draws the stored-endpoint chord (never
    // a guessed path). A world key like the rest: absent = unknown.
    tracks: tracks || null,
    // Per-frame inferno cell streams (loadFireCells → sidecar
    // fires.json): a Map `${round}:${infernoEntity}` → the inferno's
    // cells with their change events, or null when the match has no
    // stream — the renderer then draws the fixed-radius circle (never
    // a guessed footprint). Same absent = unknown world key. (The
    // document's flame-out stamps are NOT here: they were merged into
    // the fire ROWS by stampFireOut, which is where the end is read.)
    fires: (fires && fires.cells) || null,
    // Per-smoke voxel journals (loadSmokeVoxels → sidecar
    // smokevoxels.json): a Map `${round}:${projectileEntity}` → the
    // smoke's reconstructed cloud steps, or null when the match has no
    // stream — the renderer then draws the fixed-radius circle (never
    // a guessed footprint). Same absent = unknown world key.
    smokeVoxels: smokeVox || null,
    // Per-match door pose timeline (loadDoors → sidecar doors.json): the
    // track list ({c, o, runs}), or null when the match has no stream —
    // a demo without door entities, or a parse before the stream
    // existed. The renderer then draws the map's doors at their CLOSED
    // LUMP POSE (never a guessed open pose). Same absent = unknown
    // world key as every side channel here.
    doors: doors || null,
  };
}

// stampAreaEnd — the recorded-end stamp on ONE normalized row: a smoke or
// fire row whose generic START row paired (loadAreaEnds) gets
// `areaEndTick` — the absolute tick the demo recorded the area ending at
// (a smoke's smokegrenade_expired, an extinguished fire's early
// inferno_expire). Everything else keeps NO field: unknown is an ABSENT
// field, never a stamped 0 (the world contract's unknown-stamp rule),
// and the renderer's areaOwnEndTick then applies its measured fallback.
// An end at/before the row's own tick is nonsense → not stamped (never a
// backwards window). The end comes from the SAME start pickAreaStart
// chooses for the entity stamp. Pure — unit-tested by world-area-ends.test.js.
function stampAreaEnd(row, areaStarts) {
  if (row.bucket !== 'smoke' && row.bucket !== 'fire') return row;
  const start = pickAreaStart(areaStarts, row);
  const end = start && start.endTick;
  if (!Number.isFinite(end) || end <= row.tick) return row;
  return { ...row, areaEndTick: end };
}

// pickAreaStart — the ONE generic START a typed smoke/fire row pairs with,
// shared by the entity and the end stamps (so they can never disagree).
// One start in the (bucket, round, tick) slot → that start, whatever its
// position. Several → the start nearest the typed row's detonation x/y;
// unknown (null) when the row or any candidate lacks a finite position,
// or when the nearest is tied (an exact distance tie is never a coin
// flip). No start → null.
function pickAreaStart(areaStarts, row) {
  const list = areaStarts && areaStarts.get(`${row.bucket}:${row.round}:${row.tick}`);
  if (!list || list.length === 0) return null;
  if (list.length === 1) return list[0];
  if (!Number.isFinite(row.x) || !Number.isFinite(row.y)) return null;
  let best = null;
  let bestD = Infinity;
  let tie = false;
  for (const rec of list) {
    if (!Number.isFinite(rec.x) || !Number.isFinite(rec.y)) return null;
    const d = (rec.x - row.x) ** 2 + (rec.y - row.y) ** 2;
    if (d < bestD) {
      best = rec;
      bestD = d;
      tie = false;
    } else if (d === bestD) {
      tie = true;
    }
  }
  return tie ? null : best;
}

// stampAreaEntity — the START row's entity id on the typed smoke/fire
// row: BOTH sidecar cell streams (fires.json's inferno cells,
// smokevoxels.json's smoke journals) are keyed (round, entity), and the
// id lives only on the generic START row (payload `entityid`; extract
// stamps the TYPED blast row with the PROJECTILE id instead — handlers.go,
// why the two differ for startburn). The world reads it from the same
// start rows loadAreaEnds already fetched, so no extra read. Several
// starts on one round+tick (two fires or two smokes) are told apart by
// position through pickAreaStart. The stamp's FIELD is the bucket's own
// (`fireEntity`, `smokeEntity` — the criterion is the sidecar key, not
// the stream). A row with no chosen start keeps NO field → the renderer
// draws the fixed-radius circle (unknown, never a guessed id). Pure —
// only smoke and fire rows are candidates, like stampAreaEnd. Runs BEFORE
// stampFireOut, which reads `fireEntity`.
function stampAreaEntity(row, areaStarts) {
  if (row.bucket !== 'fire' && row.bucket !== 'smoke') return row;
  const start = pickAreaStart(areaStarts, row);
  const id = start && start.entity;
  if (!Number.isFinite(id) || id <= 0) return row;
  return row.bucket === 'fire'
    ? { ...row, fireEntity: id }
    : { ...row, smokeEntity: id };
}

// stampFireOut — the FLAME-OUT stamp on ONE normalized fire row
// (fires.json's optional `o` — the tick the fire's last cell died,
// events.InfernoFireOut): the demo's own record of when this fire was
// really over, keyed (round, inferno entity) exactly like its cell
// stream — the same `fireEntity` stampFireEntity writes, so no extra
// read. The renderer's areaOwnEndTick composes it with `areaEndTick`
// (the earlier of the two recorded ends). Pure and additive: a row the
// document does not stamp — an old parse without the field, a missing
// event, no cell stream at all — keeps NO field, and the end logic runs
// exactly as it does today (unknown stays an absent field, never a
// stamped 0). An end at/before the row's own tick is nonsense → not
// stamped, like stampAreaEnd.
function stampFireOut(row, fireOuts) {
  if (row.bucket !== 'fire') return row;
  if (!fireOuts || !Number.isFinite(row.fireEntity)) return row;
  const out = fireOuts.get(fireCellKey(row.round, row.fireEntity));
  if (!Number.isFinite(out) || out <= row.tick) return row;
  return { ...row, fireOutTick: out };
}

// genericEntityId — the pairing id out of one generic row's payload:
// `entityid`, the game event's OWN field (the CS2.md pairing key for
// smokegrenade_detonate/smokegrenade_expired and inferno_startburn/
// inferno_expire). null = absent / non-numeric / 0 — that row can never
// honestly pair (never a guessed id).
function genericEntityId(row) {
  if (!row || !row.payloadJson) return null;
  let raw;
  try {
    raw = JSON.parse(row.payloadJson).entityid;
  } catch {
    return null; // malformed payload → unknown, never a throw
  }
  const id = Number(raw);
  return Number.isFinite(id) && id > 0 ? id : null;
}

// genericPosition — the detonation x/y out of one generic START row's
// payload (the game event's own `x`/`y`, the same fields smokes.go reads).
// null = absent or non-numeric → that candidate cannot be told apart by
// position (pickAreaStart then leaves an ambiguous slot unstamped).
function genericPosition(row) {
  if (!row || !row.payloadJson) return null;
  let p;
  try {
    p = JSON.parse(row.payloadJson);
  } catch {
    return null;
  }
  if (!p || !Number.isFinite(p.x) || !Number.isFinite(p.y)) return null;
  return { x: p.x, y: p.y };
}

// loadGrenadeTracks — the per-tick projectile flight tracks (the
// sidecar's tracks.json through its HTTP route): a Map entityId →
// [{tick,x,y,z}…] ascending, for the renderer's TRUE grenade paths
// (trackVerts). Fail-soft at two levels: a rejected fetch or a non-OK
// response (404 = a match without the stream — the ordinary case before
// the stream existed) yields null, and a malformed document drops only
// the bad tracks — never a load error, never a fabricated sample. The
// fetch is HTTP (sidecar bytes do not ride the bindings), exactly like
// the positions/meta/state reads in lib/replay.
async function loadGrenadeTracks(matchId) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/tracks`);
    if (!res.ok) return null; // 404 = no stream; anything else = fail soft
    const doc = await res.json();
    const out = new Map();
    for (const t of (doc && doc.tracks) || []) {
      if (!t || !Number.isFinite(t.e) || !Array.isArray(t.s)) continue;
      const pts = [];
      for (const s of t.s) {
        if (!Array.isArray(s) || s.length !== 4) continue;
        const [tick, x, y, z] = s;
        if (![tick, x, y, z].every(Number.isFinite)) continue;
        pts.push({ tick, x, y, z });
      }
      if (pts.length >= 2) out.set(t.e, pts);
    }
    return out.size ? out : null;
  } catch {
    return null; // a failed read draws chords, never fails the load
  }
}

// loadAreaEnds — the recorded lingering-area STARTS, each with its own
// recorded end, out of the AREA_END_JOBS generic reads:
//   · starts — `${bucket}:${round}:${startTick}` → the list of starts in
//     that slot, each `{tick, entity, x, y, endTick}`: `entity` is the generic
//     row's `entityid` (the id the sidecar cell streams are keyed by —
//     loadFireCells → fires.json `fireEntity`, loadSmokeVoxels →
//     smokevoxels.json `smokeEntity`, both by stampAreaEntity), x/y the
//     payload's detonation position (null when absent), and `endTick`
//     the recorded end paired to THIS start (null when none paired).
// Several starts can share one slot (two fires or two smokes on the same
// round+tick); pickAreaStart tells them apart for each typed row, so
// nothing is overwritten here.
// The four name reads run in parallel; a rejected read yields [] for
// that name (→ no pairs for that job), so one failed side channel can
// never fail the load or invent an end. Pairing is FIFO per entity:
// start/end rows come back in rowid order (chronological), a live
// entity id cannot repeat inside a round, and each end consumes only a
// start that PRECEDES it — an end before every waiting start is
// skipped, never force-matched.
async function loadAreaEnds(matchId) {
  const names = [];
  for (const job of AREA_END_JOBS) names.push(job.start, job.end);
  const lists = await Promise.all(
    names.map((n) => getGenericEvents(matchId, n, -1, GENERIC_PAGE, 0).catch(() => [])),
  );
  const byName = new Map(names.map((n, i) => [n, lists[i] || []]));
  const starts = new Map();
  for (const job of AREA_END_JOBS) {
    // entity key → the start records still waiting for their end (row order)
    const waiting = new Map();
    for (const s of byName.get(job.start)) {
      const id = genericEntityId(s);
      if (id == null || !Number.isFinite(s.tick)) continue;
      const pos = genericPosition(s);
      const rec = { tick: s.tick, entity: id, x: pos ? pos.x : null, y: pos ? pos.y : null, endTick: null };
      const slot = `${job.bucket}:${s.round}:${s.tick}`;
      const list = starts.get(slot);
      if (list) list.push(rec);
      else starts.set(slot, [rec]);
      const key = `${job.bucket}:${s.round}:${id}`;
      const q = waiting.get(key);
      if (q) q.push(rec);
      else waiting.set(key, [rec]);
    }
    for (const e of byName.get(job.end)) {
      const id = genericEntityId(e);
      if (id == null || !Number.isFinite(e.tick)) continue;
      const q = waiting.get(`${job.bucket}:${e.round}:${id}`);
      if (!q || q.length === 0) continue;
      const rec = q[0]; // the earliest waiting start (row order = chronological)
      if (e.tick <= rec.tick) continue; // end precedes its start → not this area's end
      q.shift();
      rec.endTick = e.tick;
    }
  }
  return { starts };
}

// loadFireCells — the per-frame inferno cell streams (the sidecar's
// fires.json through its HTTP route): {cells, outs}, the two projections
// firecells.js builds — the cells Map the renderer queries and the
// flame-out stamps world.js merges into the fire rows — or null. Fail-
// soft like every side channel — 404 (a parse before the stream existed,
// or no fire in a counted round), a rejected read and a malformed
// document all answer null, and the renderer then draws the fixed-radius
// circle it draws today (never a fabricated footprint).
async function loadFireCells(matchId) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/fires`);
    if (!res.ok) return null; // 404 = ordinary absence
    const doc = await res.json();
    const cells = parseFiresDoc(doc);
    if (!cells) return null; // malformed document = absence (its stamps too)
    return { cells, outs: parseFireOuts(doc) };
  } catch {
    return null;
  }
}

// loadSmokeVoxels — the per-smoke voxel journals (the sidecar's
// smokevoxels.json through its HTTP route): the smokevoxels.js Map
// (parse + reconstruction already run) or null. Fail-soft like every
// side channel — 404 (a parse before the stream existed, or no smoke in
// a counted round), a rejected read, a malformed document or a log that
// fails the pinned frame layout all answer null, and the renderer then
// draws the fixed-radius circle it draws today (never a fabricated
// footprint).
async function loadSmokeVoxels(matchId) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/smokevoxels`);
    if (!res.ok) return null; // 404 = ordinary absence
    const doc = await res.json();
    return parseSmokeVoxDoc(doc);
  } catch {
    return null;
  }
}

// loadDoors — the per-match door pose timeline (the sidecar's
// doors.json through its HTTP route): the track list replay/doors.js
// parses (parseDoorRuns — class, hinge origin, run-compressed absolute
// yaws) or null. Fail-soft like every side channel — 404 (a demo whose
// entity stream carried no doors — the common case — or a parse before
// the stream existed), a rejected read and a malformed document all
// answer null, and the renderer then draws the map's doors at their
// CLOSED LUMP POSE (the occluder's unknown default, render_policy.go).
async function loadDoors(matchId) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/doors`);
    if (!res.ok) return null; // 404 = ordinary absence
    const doc = await res.json();
    return parseDoorRuns(doc);
  } catch {
    return null;
  }
}

// stampVictimHelmet — the headshot-cue input: every kill row gets
// `victimHelmet` (true/false/null) from the sidecar state stream —
// sfx.js headshotKillCues keys its dink/bare pair off it, and
// normalizeWorld's `...ev` spread carries it onto the cue input.
// Resolve the victim's STEAM id to a slot (meta.players), map the kill
// tick onto the position stream's LAST frame ≤ tick (sideAtTick's binary
// search — the engine does not exist yet at load time) and read the
// helmet through slotAliveHelmetAt (sfx.js): the victim's last record
// while hp > 0, so the death sample's as-read zeroing (hp 0/helmet false
// on the killing blow — internal/sidecar state_test.go deadSample) can
// never flip a helmeted victim to bare. Unknown inputs (no stream, no
// victim slot, no frame, no alive sample) stamp null → silence — never
// a guess. Only kill rows carry it.
function stampVictimHelmet(row, { slotBySteam, stateIndex, ticks }) {
  if (String(row.kind || '') !== 'kill') return row;
  let helmet = null;
  const slot = slotBySteam.get(String(row.victim || ''));
  const t = Number(row.tick);
  if (stateIndex && slot != null && Number.isFinite(t) && ticks && ticks.length) {
    let lo = 0;
    let hi = ticks.length - 1;
    let frame = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (ticks[mid] <= t) {
        frame = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    if (frame >= 0) helmet = slotAliveHelmetAt(stateIndex, slot, frame);
  }
  return { ...row, victimHelmet: helmet };
}

// grenadeEntity — the projectile entity id out of one row's
// detail_json (extract stamps it on grenade_throw / grenade /
// grenade_bounce rows: the ONE id the throw, every bounce and the
// blast share — extract/handlers.go). models.EventRow stays
// payload-free, so the value reaches the view through the EventDetail
// read (BULK in hydrateGrenadeEntities); 0/absent = unknown and the
// renderer falls back to its round+weapon pairing (never a guessed id).
function grenadeEntity(detailJson) {
  if (!detailJson) return 0;
  try {
    const e = Number(JSON.parse(detailJson).entity);
    return Number.isFinite(e) && e > 0 ? e : 0;
  } catch {
    return 0; // malformed payload → unknown, never a throw
  }
}

// hydrateGrenadeEntities — stamps `entity` onto the draw rows the
// renderer's flight join reads (renderer.joinBounceVerts: throw →
// bounces → det by projectile). Worth doing ONLY when the match
// actually HAS bounce rows (a pre-bounce import has none → zero extra
// reads), because the payloads live on the detail read, not on the list
// read.
//
// The read is BULK — one GetEventDetails call per BULK_CHUNK ids, the
// chunks in parallel — instead of the one-IPC-round-trip-per-row N+1 it
// replaces (2,534 getEvent calls on the measured sample match, each a
// full binding call + JSON EventDetail on the load's critical path). The
// rows are fed through the SAME grenadeEntity normalization the per-row
// path used, so the output is byte-identical: a missing / malformed / 0
// payload leaves the row entity-less (the renderer's fallback pairing),
// an id with no detail row is skipped upstream (the store never
// fabricates one).
//
// Fail-soft, at the same granularity as before: the bulk read goes
// through services.js getEventDetails — a STATIC import, so an
// "unresolvable binding" can no longer happen at runtime (that failure
// mode is impossible-by-construction: it would fail the whole module
// graph at load, not this call; fail-soft here now means a REJECTED
// call, which the per-chunk catch below keeps covering) and each chunk
// catches its own failure, so a failed chunk leaves exactly its rows
// entity-less while the rest still stamp.
//
// onProgress (loadWorld's optional callback) reports the ONE honest
// denominator this phase has — the unique grenade detail ids, counted as
// ATTEMPTED work:
//   · {done: 0, total: ids.length, unit: 'grenade reads'} fires once,
//     right before the chunks run (the binding is already resolved with
//     the module graph — nothing lazy left to fail).
//   · every chunk adds its own length to done when it SETTLES, resolved
//     OR rejected — a failed chunk's ids were still attempted work, so
//     done always reaches total (even when every chunk rejects: the bar
//     never sticks below 100% forever).
//   · the no-bounce/no-target early return reports nothing at all.
// The other loadWorld phases (anchor read, drop details, buytime
// boundary, recorded area ends) are IPC calls with no honest count →
// never reported.
async function hydrateGrenadeEntities(rows, onProgress) {
  const targets = rows.filter((r) => GRENADE_KINDS.has(r.kind) && Number.isFinite(r.id));
  if (!targets.length || !rows.some((r) => r.kind === 'grenade_bounce')) return rows;
  const ids = [...new Set(targets.map((r) => r.id))];
  const chunks = [];
  for (let i = 0; i < ids.length; i += BULK_CHUNK) chunks.push(ids.slice(i, i + BULK_CHUNK));
  // The reads are about to run — the denominator lands now (total = the
  // UNIQUE ids after dedupe, done counting ids ATTEMPTED per settle).
  // The bulk read is services.js getEventDetails (a STATIC import): the
  // binding resolves with the module graph, so the old dynamic-import
  // "unresolvable binding" guard is impossible-by-construction — a
  // rejected call is the only failure left, covered per chunk below.
  const total = ids.length;
  let done = 0;
  if (onProgress) onProgress({ done: 0, total, unit: HYDRATION_UNIT });
  const lists = await Promise.all(
    chunks.map(async (chunk) => {
      try {
        return await getEventDetails(chunk);
      } catch {
        return []; // fail-soft: that chunk's rows stay entity-less
      } finally {
        // Attempted, not succeeded: a rejected chunk's ids were real
        // work, so done reaches total either way.
        done += chunk.length;
        if (onProgress) onProgress({ done, total, unit: HYDRATION_UNIT });
      }
    }),
  );
  const byId = new Map();
  for (const list of lists) {
    for (const d of list || []) {
      const e = grenadeEntity(d && d.detailJson);
      if (e > 0 && Number.isFinite(d.id)) byId.set(d.id, e);
    }
  }
  if (!byId.size) return rows;
  return rows.map((r) => (byId.has(r.id) ? { ...r, entity: byId.get(r.id) } : r));
}

// pushWorldToRenderer — THE renderer half of the world pushes (the
// startEngine site): landmarks + the defuse-kit evidence + the decoy
// plan, all from the ONE world object. The setters are additive and
// tolerate a repeat call (a startEngine rebuild re-pushes the same
// rows); they are never called from a filter edit — the dataset has no
// filter dependency. `decoyPlan` is computed by the caller (the plan
// needs Replay's engine/sideAt closures — see decoyPlanFor there).
// world.rows carry the recorded `areaEndTick` stamp (loadAreaEnds) and
// a fire's `fireOutTick` (fires.json `o`) — the inputs the renderer's
// areaOwnEndTick composes into the lingering area's own end.
export function pushWorldToRenderer(renderer, world, decoyPlan) {
  // Tracks BEFORE the rows: setLandmarks builds the throw flights, so
  // the true paths are already in hand when it pairs them (the setter
  // also rebuilds on a late arrival, so either order is correct — this
  // order just avoids the second pass).
  renderer.setGrenadeTracks(world.tracks);
  // The inferno cell streams ride with the tracks (the same fail-soft
  // contract: null = no stream → the fixed-radius fire circle).
  renderer.setFireCells(world.fires);
  // The per-smoke voxel journals ride with them (the same fail-soft
  // contract: null = no stream → the fixed-radius smoke circle).
  renderer.setSmokeVoxels(world.smokeVoxels);
  // The per-match door pose timeline: null (no stream) keeps every door
  // of the map at its closed lump pose — the same absent = unknown key.
  renderer.setDoorRuns(world.doors);
  renderer.setLandmarks(world.rows);
  // Defuse-kit evidence beside the landmarks (the same additive-setter
  // contract): the precomputed [from,to) windows the kit marker reads.
  // load() always resolves the buytime_ended read BEFORE startEngine,
  // so the world carries it; the setter still treats null/absent as an
  // EMPTY window map (no kit marker, never a guessed one).
  renderer.setKitEvidence(world.kitEv);
  renderer.setDecoyPlan(decoyPlan);
}

// pushWorldToSfx — THE sfx half: the SAME world rows and the SAME plan
// the renderer just got (the bullets.js one-derivation-two-consumers
// pattern), so a map marker and its sound can never disagree. Called
// from the sfx engine's construction microtask (engine exists then).
export function pushWorldToSfx(sfx, world, decoyPlan) {
  // world.rows' kill rows carry the pre-normalization victimHelmet
  // stamp (loadWorld's join), so the headshot cue list rebuilds from the
  // same rows as everything else.
  sfx.setLandmarks(world.rows);
  sfx.setDecoyPlan(decoyPlan);
}
