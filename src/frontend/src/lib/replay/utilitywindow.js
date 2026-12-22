// utilitywindow.js — the pure rules of the utility library's pinned-throw replay (the detail
// popup's Replay tab): the loop window, the pin query the route carries, and the narrowing of the
// match's world to one throw. No DOM, no service reads: the Svelte wrapper feeds these.
import { LOOP_SECS } from '../nav.js';
import { normTickRate } from '../fmt.js';

// Utility rows of the world that belong to a throw's flight and its detonation (the renderer's
// landmark buckets). Anything else the thrower did in the window (kills, deaths) is not this throw.
const THROW_BUCKETS = new Set(['detonation', 'smoke', 'fire', 'flash', 'he', 'throw']);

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
// utility rows inside [from, to], their grenade flight tracks, and none of the match-wide streams
// (fire cells, smoke voxels, doors, kit evidence, bomb actions, alive counts). The result feeds
// pushWorldToRenderer unchanged, so the renderer draws only this throw.
export function isolateWorld(world, { from, to, thrower }) {
  if (!world) return null;
  const rows = (world.rows || []).filter(
    (r) => r && r.steamId === thrower && r.tick >= from && r.tick <= to && THROW_BUCKETS.has(r.bucket),
  );
  const keep = new Set(rows.map((r) => String(r.entity)));
  const tracks = world.tracks instanceof Map
    ? new Map([...world.tracks].filter(([id]) => keep.has(String(id))))
    : null;
  return {
    rows,
    tracks,
    fires: null,
    smokeVoxels: null,
    doors: null,
    kitEv: null,
    bombActions: null,
    aliveCounts: null,
  };
}
