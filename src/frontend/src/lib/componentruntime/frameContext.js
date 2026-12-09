// The key a ComponentFrame provides to the frames nested inside it. Its value is
//   { reads, nav, depth, context: () => ctx, onMetricDone }
// where `context` is a getter (the parent's context changes while it
// lives) and `depth` counts the frames above this one.
export const FRAME_KEY = Symbol('spectra.componentFrame');

// The deepest a component chain may nest. A component that mounts itself
// would otherwise recurse without end; the child at this depth shows a
// refusal in its own frame instead of mounting.
export const MAX_NEST_DEPTH = 8;

// frozenContext is the one read-only context a frame hands its component:
// the four fields always present (null when the surface sets none), and
// the object frozen so a component cannot write it. mapName is the map id
// of a map surface (the Maps pillar); it is NOT a read bind (readapi.js
// CONTEXT_TO_BIND has no entry for it: the metric gate accepts no :map_name).
export function frozenContext(c) {
  return Object.freeze({
    matchId: c && c.matchId != null ? c.matchId : null,
    steamId: c && c.steamId != null && c.steamId !== '' ? String(c.steamId) : null,
    round: c && c.round != null ? c.round : null,
    mapName: c && typeof c.mapName === 'string' && c.mapName !== '' ? c.mapName : null,
  });
}
