// Enemy-visibility flag for the replay: "is this player inside an encounter
// window with any enemy at this tick?". The Go side (ReplayService.EnemyVisibility
// → store.ListEnemyVisibility) answers per player with MERGED tick ranges, so
// the flag is a short list lookup, never a re-derivation from pair windows.
// The loader that fetches those ranges lives in services.js (getEnemyVisibility);
// this module is pure so the node tests run without the Wails bindings.

// rangesForPlayer picks one player's ranges out of the match-wide list. round
// undefined or <= 0 keeps every round. Input order is preserved.
export function rangesForPlayer(all, steamId, round) {
  const scoped = round > 0;
  return (all || []).filter((r) => r.steam_id === steamId && (!scoped || r.round === round));
}

// isVisibleToEnemyAt answers for ONE player: true when tick lies inside any of
// the player's merged ranges (both ends inclusive). Ranges are the player's own,
// e.g. from rangesForPlayer. No ranges, or an unknown player, is not visible.
export function isVisibleToEnemyAt(ranges, tick) {
  if (!ranges || !ranges.length) return false;
  for (const r of ranges) {
    if (tick >= r.start_tick && tick <= r.end_tick) return true;
  }
  return false;
}
