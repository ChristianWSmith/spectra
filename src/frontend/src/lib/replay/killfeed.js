// killfeed.js — the kill feed's row geometry and its row budget. The renderer
// (renderer.js killFeedLayout) is the only painter; the rule that decides how
// many rows fit below a floor lives here so it can be tested without a canvas.
//
// Entries stack from the top-right edge: row i's box spans
// [EDGE + i * PITCH, EDGE + i * PITCH + LH). The feed never draws a row whose
// box would reach below the floor (the stage y where the right-hand team's
// player cards start in theater or in the export).

export const KILL_FEED_MAX = 6; // entries shown — the NEWEST 6 (the cap drops the
//                                 OLDEST, so a new kill never evicts a fresh row)
export const KILL_FEED_LH = 18; // px per entry line (the box's HEIGHT)
export const KILL_FEED_PITCH = 22; // px between entry TOPS: the 18 px box + a
//                                    4 px gap — entries must not stack touching
export const KILL_FEED_EDGE = 8; // px from the stage's edge: top/right for the
//                                  feed, bottom/left for the chat (drawChat)

// feedRowBudget(floor) → how many rows may be drawn: the largest n whose last
// box ends at or above the floor, capped by KILL_FEED_MAX. A null/undefined/
// non-finite floor is no floor (the cap alone). A floor too small for even one
// box gives 0 (nothing drawn). Floor is in stage CSS px.
export function feedRowBudget(floor) {
  if (floor == null || !Number.isFinite(floor)) return KILL_FEED_MAX;
  const room = floor - KILL_FEED_EDGE - KILL_FEED_LH;
  if (room < 0) return 0;
  return Math.min(KILL_FEED_MAX, Math.floor(room / KILL_FEED_PITCH) + 1);
}
