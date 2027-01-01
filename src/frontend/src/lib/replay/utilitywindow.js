// utilitywindow.js — the pure rules of the utility library's pinned-throw replay (the detail
// popup's Replay tab): the loop window, the pin query the route carries, and the narrowing of the
// match's world to one throw. No DOM, no service reads: the Svelte wrapper feeds these.
import { LOOP_SECS } from '../nav.js';
import { normTickRate } from '../fmt.js';
import { fireCellKey } from './firecells.js';
import { smokeVoxKey } from './smokevoxels.js';
import { SMOKE_RADIUS } from '../thresholds.generated.js';

// Utility rows of the world that belong to a throw's flight, its rest and its detonation (the
// renderer's landmark buckets). 'land' is a decoy's rest: the renderer pairs it with the throw's
// flight (the trajectory's end point) and draws the rest icon from the decoy plan. Anything else
// the thrower did in the window (kills, deaths) is not this throw.
const THROW_BUCKETS = new Set(['detonation', 'smoke', 'fire', 'flash', 'he', 'throw', 'land']);

// The utility SOUND kinds the popup's replay plays (sfx.js's utility bus): the detonation, the
// flight's throw, the bounce, and the fire cues (extinguish, the air-burst failure, the fade). They
// are fed to the sound engine ONLY, so a bounce or a fire cue makes sound without drawing: the
// bounce and fire-cue kinds map to buckets outside THROW_BUCKETS, and the drawn scene stays as it is.
const UTILITY_SOUND_KINDS = new Set(['grenade', 'grenade_throw', 'grenade_bounce', 'extinguish', 'start_failed', 'fade_out']);
const FIRE_CUE_KINDS = new Set(['extinguish', 'start_failed', 'fade_out']);

// utilityThrowWindow(throwTick, detTick, tickRate): the loop in ticks, from LOOP_SECS before the
// throw to LOOP_SECS after the detonation. null when the throw has no detonation to end on, or
// the detonation precedes the throw (no honest window).
export function utilityThrowWindow(throwTick, detTick, tickRate) {
  if (!Number.isFinite(throwTick) || !Number.isFinite(detTick) || detTick < throwTick) return null;
  const pad = Math.round(LOOP_SECS * normTickRate(tickRate));
  return { from: Math.max(0, throwTick - pad), to: detTick + pad };
}

// parsePinQuery reads the route's ?pin=<match_id>:<throw_tick>:<thrower> value. The kind is the
// tab the route names, so the query carries only the triple. null for anything else.
export function parsePinQuery(s) {
  const m = /^(\d+):(-?\d+):(\d+)$/.exec(String(s || ''));
  if (!m) return null;
  return { matchId: Number(m[1]), throwTick: Number(m[2]), thrower: m[3] };
}

// pinQuery writes the triple parsePinQuery reads back.
export function pinQuery(p) {
  return `${p.matchId}:${p.throwTick}:${p.thrower}`;
}

// utilityFlightTrack(tracks, throwTick): the flight track of this throw out of the isolated
// world's tracks (isolateWorld keeps only the thrower's throw-bucket entities). The track whose
// first sample is nearest the throw tick; null when there is none.
export function utilityFlightTrack(tracks, throwTick) {
  if (!(tracks instanceof Map) || !tracks.size) return null;
  let best = null;
  let bestGap = Infinity;
  for (const pts of tracks.values()) {
    if (!Array.isArray(pts) || !pts.length) continue;
    const gap = Math.abs(pts[0].tick - throwTick);
    if (gap < bestGap) {
      best = pts;
      bestGap = gap;
    }
  }
  return best;
}

// utilityFollowTarget(track, {throwTick, to}, tick): what the replay camera follows at a tick.
// { kind: 'player' } before the throw, and whenever there is no flight track (the thrower stays
// followed). From the throw on, { kind: 'point', x, y, z }: the utility's sample at or before the
// tick (the first sample before the track starts; the last one once it has come to rest, held to
// the loop end and past it). Pure: the renderer's point provider reads it per draw.
export function utilityFollowTarget(track, { throwTick, to }, tick) {
  if (!Array.isArray(track) || !track.length || !Number.isFinite(tick) || tick < throwTick) {
    return { kind: 'player' };
  }
  let lo = 0;
  let hi = track.length - 1;
  let idx = 0; // the last sample with s.tick <= tick, clamped to the track's ends
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (track[mid].tick <= tick) {
      idx = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  const s = track[idx];
  return { kind: 'point', x: s.x, y: s.y, z: s.z };
}

// isolateWorld narrows a loaded world (replay/world.js loadWorld) to one throw: the thrower's
// utility rows inside [from, to], their grenade flight tracks, the inferno cell streams and the
// smoke voxel journals of the fires and smokes those rows name, and none of the other match-wide
// streams (doors, kit evidence, bomb actions, alive counts). `rows` feeds pushWorldToRenderer
// unchanged, so the renderer draws only this throw. A row names its fire or smoke by the
// `fireEntity` / `smokeEntity` stamp (world.js); the cell maps are keyed `${round}:${entity}`
// (firecells.js / smokevoxels.js), so the filter takes exactly those keys and nothing else.
// `soundRows` is the same window's utility sound rows (UTILITY_SOUND_KINDS, any bucket): the
// sound engine's only input in the popup, so it plays the utility bus and nothing else. A row the
// thrower did names them as its attacker. A bounce names no player, only its projectile entity
// (the throw row's entity), so it is this throw's when that entity is one of its drawn rows. A
// fire cue names neither, so the window is its only link and it is kept in the window.
export function isolateWorld(world, { from, to, thrower }) {
  if (!world) return null;
  const inWindow = (world.rows || []).filter((r) => r && r.tick >= from && r.tick <= to);
  const rows = inWindow.filter((r) => r.steamId === thrower && THROW_BUCKETS.has(r.bucket));
  const keep = new Set(rows.filter((r) => Number.isFinite(r.entity)).map((r) => String(r.entity)));
  const soundRows = inWindow.filter((r) => {
    const kind = String(r.kind || '');
    if (!UTILITY_SOUND_KINDS.has(kind)) return false;
    if (r.steamId === thrower) return true;
    if (r.steamId) return false;
    if (kind === 'grenade_bounce') return Number.isFinite(r.entity) && keep.has(String(r.entity));
    return FIRE_CUE_KINDS.has(kind);
  });
  const tracks = world.tracks instanceof Map
    ? new Map([...world.tracks].filter(([id]) => keep.has(String(id))))
    : null;
  const fireKeys = new Set();
  const smokeKeys = new Set();
  for (const r of rows) {
    if (Number.isFinite(r.fireEntity)) fireKeys.add(fireCellKey(r.round, r.fireEntity));
    if (Number.isFinite(r.smokeEntity)) smokeKeys.add(smokeVoxKey(r.round, r.smokeEntity));
  }
  return {
    rows,
    soundRows,
    tracks,
    fires: keyedSubset(world.fires, fireKeys),
    smokeVoxels: keyedSubset(world.smokeVoxels, smokeKeys),
    doors: null,
    kitEv: null,
    bombActions: null,
    aliveCounts: null,
  };
}

// keyedSubset(map, keys): the entries of a world stream Map whose key is in `keys`. null stays
// null (no stream: the renderer's fixed-radius fallback, never a guess); a stream with no matching
// entry is an empty Map (this throw has no cells of its own in that stream).
function keyedSubset(map, keys) {
  if (!(map instanceof Map)) return null;
  return new Map([...map].filter(([k]) => keys.has(k)));
}

// utilityReplayScreenScale(widthPx, mapScale): the canvas px per image px (the renderer's fit * zoom)
// that spans SIX fallback smoke diameters across a canvas widthPx wide (zoomed out 3x from two). A
// smoke diameter is 2 * SMOKE_RADIUS world units, so the width is 12 * SMOKE_RADIUS world units:
// canvas px per world unit is widthPx / (12 * SMOKE_RADIUS), and one image px is mapScale world
// units, so canvas px per image px is that times mapScale.
export const UTILITY_REPLAY_SPAN_WORLD = 12 * SMOKE_RADIUS;
export function utilityReplayScreenScale(widthPx, mapScale) {
  if (!(widthPx > 0) || !(mapScale > 0)) return null;
  return (widthPx / UTILITY_REPLAY_SPAN_WORLD) * mapScale;
}
