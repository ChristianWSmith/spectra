// Radar gate for a hidden team (the per-column show/hide button). A shown team
// is drawn exactly as before; a hidden team's player is drawn on the radar while
// the enemy can see them (their encounter-visibility ranges cover the tick), or
// while no opposing player is alive (the opponent-dead override: the hidden
// team's last player must not vanish mid-round once the enemy is gone). Not
// visible to an enemy = hidden entirely, never dimmed. The view composes this
// with the card presence rule (playerConnected) and pushes the result as the
// renderer's per-slot presence gate.
import { isVisibleToEnemyAt } from './encounterwindows.js';

// radarShowsSlot: teamHidden false → always true; teamHidden true → true inside
// one of the player's own ranges (see rangesForPlayer), or when opponentDead is
// true. No ranges and no override → false. opponentDead defaults to false, so
// the three-argument form is the unchanged rule.
export function radarShowsSlot(teamHidden, ranges, tick, opponentDead = false) {
  return !teamHidden || opponentDead === true || isVisibleToEnemyAt(ranges, tick);
}

// toggledTeamHidden(hidden, col) → the new { left, right } hide state after the
// eye of column col is clicked. At most one team is hidden: col hidden → it is
// hidden and the other is shown; col already hidden → both shown. Never both hidden.
export function toggledTeamHidden(hidden, col) {
  const hide = !(hidden && hidden[col] === true);
  return { left: hide && col === 'left', right: hide && col === 'right' };
}

// opponentsAllDead(states): the opponent-dead override for one tick. states has
// one entry per opposing-team slot: 'dead' (sampled and not alive), 'alive'
// (sampled and alive), 'unknown' (connected but not yet sampled, or no frame),
// or 'absent' (not in the match at this tick). True only when at least one
// opponent is 'dead' and none is 'alive' or 'unknown'. 'absent' is ignored, and
// an empty or all-absent team never triggers the override.
export function opponentsAllDead(states) {
  let dead = 0;
  for (const s of states || []) {
    if (s === 'dead') dead++;
    else if (s === 'alive' || s === 'unknown') return false;
  }
  return dead > 0;
}
