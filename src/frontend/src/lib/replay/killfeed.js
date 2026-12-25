// killfeed.js — the kill feed's row geometry and its row budget. The renderer
// (renderer.js killFeedLayout) is the only painter; the rule that decides how
// many rows fit below a floor lives here so it can be tested without a canvas.
//
// Entries stack from the top-right edge: row i's box spans
// [EDGE + i * PITCH, EDGE + i * PITCH + LH). The feed never draws a row whose
// box would reach below the floor (the stage y where the right-hand team's
// player cards start in theater or in the export).

export const KILL_FEED_LH = 18; // px per entry line (the box's HEIGHT)
export const KILL_FEED_PITCH = 22; // px between entry TOPS: the 18 px box + a
//                                    4 px gap — entries must not stack touching
export const KILL_FEED_EDGE = 8; // px from the stage's edge: top/right for the
//                                  feed, bottom/left for the chat (drawChat)

// feedRowBudget(floor, stageH) → how many rows may be drawn: the largest n
// whose last box ends at or above the floor. There is no row cap: the room
// alone sets the count. A null/undefined/non-finite floor is no floor, and the
// stage height (stageH) stands in for it, so the feed fills the stage from the
// top down. A floor too small for even one box gives 0 (nothing drawn). Floor
// and stageH are in stage CSS px.
export function feedRowBudget(floor, stageH) {
  const f = floor != null && Number.isFinite(floor) ? floor : stageH;
  if (f == null || !Number.isFinite(f)) return 0;
  const room = f - KILL_FEED_EDGE - KILL_FEED_LH;
  if (room < 0) return 0;
  return Math.floor(room / KILL_FEED_PITCH) + 1;
}

// chatRowBudget(ceil, stageH) → how many chat rows may be drawn: the largest n
// whose TOP row's box starts at or below the ceiling. The chat stacks upward
// from the stage's bottom-left corner (row i's box top is
// stageH − EDGE − LH − (n−1−i)·PITCH for the n shown), so the top row is the
// one that reaches highest; it must stay at or below ceil (in theater, the left
// card column's bottom edge). There is no row cap: the room alone sets the
// count. A null/undefined/non-finite ceiling is no ceiling, and the stage top
// (0) stands in for it, so the chat fills the stage upward. A ceiling too low
// for even one box gives 0 (nothing drawn). ceil and stageH are in stage CSS px.
export function chatRowBudget(ceil, stageH) {
  if (stageH == null || !Number.isFinite(stageH)) return 0;
  const c = ceil != null && Number.isFinite(ceil) ? ceil : 0;
  const room = stageH - KILL_FEED_EDGE - KILL_FEED_LH - c;
  if (room < 0) return 0;
  return Math.floor(room / KILL_FEED_PITCH) + 1;
}
