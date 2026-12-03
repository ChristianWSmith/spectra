// Radar gate for a hidden team (the per-column show/hide button). A shown team
// is drawn exactly as before; a hidden team's player is drawn on the radar ONLY
// while the enemy can see them (their encounter-visibility ranges cover the
// tick). Not visible to an enemy = hidden entirely, never dimmed. The view
// composes this with the card presence rule (playerConnected) and pushes the
// result as the renderer's per-slot presence gate.
import { isVisibleToEnemyAt } from './encounterwindows.js';

// radarShowsSlot: teamHidden false → always true; teamHidden true → true only
// inside one of the player's own ranges (see rangesForPlayer). No ranges → false.
export function radarShowsSlot(teamHidden, ranges, tick) {
  return !teamHidden || isVisibleToEnemyAt(ranges, tick);
}
