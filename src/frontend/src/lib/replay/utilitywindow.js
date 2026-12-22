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
