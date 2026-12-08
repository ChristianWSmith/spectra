// lifetime.js — the remaining-lifetime fraction of one lingering smoke or
// fire area, drawn as a ticking white timer inside its shape (renderer.js
// drawGrenades). Pure and tick-domain: the caller passes the area's start
// tick, its END tick (the same areaEnd the draw loop gates on, so the
// round cut is included and the timer reaches zero exactly when the area
// disappears) and the playhead tick. Because the playhead tick is the only
// input, a scrub or seek re-derives the fraction with nothing sticky.

// Opacity of the white remaining-time timer drawn inside a smoke/fire shape.
export const LIFETIME_OVERLAY_ALPHA = 0.18;

// remainingLifetimeFraction — the share of the effect's lifetime still
// ahead of the playhead: (endTick - currentTick) / (endTick - startTick),
// clamped to [0, 1]. Start → 1, end → 0, midpoint → 0.5; a playhead before
// the start clamps to 1 and one after the end clamps to 0. A zero-length
// (or inverted, or non-finite) span has no lifetime to show and returns 0,
// so the overlay is never drawn for it.
export function remainingLifetimeFraction(startTick, endTick, currentTick) {
  const span = endTick - startTick;
  if (!(span > 0) || !Number.isFinite(currentTick)) return 0;
  const f = (endTick - currentTick) / span;
  return Math.min(1, Math.max(0, f));
}
