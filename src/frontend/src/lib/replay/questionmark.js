// Last-seen question marks for a hidden team (hide-colours). A hidden-team player
// gets a red '?' at the spot where they were last seen by ANY shown-team player,
// and only at the transition: seen by one or more shown players, then by none.
// The mark fades linearly to nothing over QUESTION_MARK_SECONDS of game time, and
// a re-sighting by any shown player removes it at once. This module is pure: the
// renderer calls it per hidden slot with that player's own visibility ranges.

export const QUESTION_MARK_SECONDS = 7;

// questionMarkAt(ranges, tick, tickRate) → null | { tick, alpha }.
//   ranges    one player's merged enemy-visibility ranges for the current round
//             (encounterwindows.rangesForPlayer). Ends are inclusive; the merge
//             leaves at least one non-visible tick between two ranges.
//   tick      the replay tick.
//   tickRate  ticks per second of game time (the engine's tickRate).
// The mark exists only when tick is strictly after the player's last visible
// tick (lastEnd) and the player is not visible at tick. Its alpha is
// 1 - age / QUESTION_MARK_SECONDS, where age is the game time since the
// transition tick (lastEnd + 1). It is null once age reaches the fade length.
// `tick` is lastEnd, the spot the player was last seen (the renderer samples the
// position there). No earlier sighting (first sighting, round start) → null.
//   gate      optional { roundStart, deathTicks }: roundStart is the round's first tick
//             (null for none); deathTicks are this player's death ticks. A mark whose
//             sighting is before roundStart is the previous round's: null. A death at
//             or after roundStart and at or before tick removes the mark from its death
//             tick on, and it does not come back for that death.
export function questionMarkAt(ranges, tick, tickRate, gate = null) {
  if (!(tickRate > 0) || !Number.isFinite(tick) || !ranges || !ranges.length) return null;
  let lastEnd = null;
  for (const r of ranges) {
    if (tick >= r.start_tick && tick <= r.end_tick) return null; // seen again: no mark
    if (r.end_tick < tick && (lastEnd === null || r.end_tick > lastEnd)) lastEnd = r.end_tick;
  }
  if (lastEnd === null) return null;
  if (gate) {
    const from = gate.roundStart ?? -Infinity;
    if (lastEnd < from) return null; // the previous round's mark: cleared at round start
    for (const d of gate.deathTicks || []) {
      if (d >= from && d <= tick) return null; // dead: gone at the death, not back for it
    }
  }
  const age = (tick - (lastEnd + 1)) / tickRate;
  if (age >= QUESTION_MARK_SECONDS) return null;
  return { tick: lastEnd, alpha: 1 - age / QUESTION_MARK_SECONDS };
}
