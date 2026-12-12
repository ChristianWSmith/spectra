// rafcoalesce.js — burst coalescing for canvas repaints (at most one paint
// per animation frame, never one per input event).
//
// A pan/zoom gesture fires one pointermove/wheel event per input sample, and
// drawing synchronously on every event repaints faster than the display can
// show (a trackpad burst queues a full repaint per tick). rafCoalesce splits
// the difference:
//
//   - the FIRST mark of a frame runs `paint` SYNCHRONOUSLY, so a single-event
//     change (a pin's one dispatched event, a slider step) paints exactly as an
//     unconditional draw did;
//   - marks that land before that frame's requestAnimationFrame fires only
//     record "dirty" — the frame callback then runs `paint` ONCE for the whole
//     burst. N marks in one frame cost two paints (the sync one + the coalesced
//     one), not N.
//
// cancel() drops the pending frame and resets the state (component unmount: a
// coalesced repaint must never paint a dead canvas); a later mark then paints
// synchronously again.
//
// Svelte note for callers: an $effect that defers must still READ every input
// its paint reads before calling mark() — Svelte re-collects an effect's
// dependencies on each run, and a run whose paint was deferred (returning
// before any reactive read) would subscribe to nothing, so the next change
// would never schedule a repaint.
export function rafCoalesce(paint) {
  let frame = 0; // pending requestAnimationFrame id (0 = no frame armed)
  let dirty = false; // marks landed after the frame's synchronous paint
  const onFrame = () => {
    frame = 0;
    if (!dirty) return;
    dirty = false;
    paint();
  };
  return {
    mark() {
      if (frame) {
        dirty = true;
        return;
      }
      paint();
      frame = requestAnimationFrame(onFrame);
    },
    cancel() {
      if (frame) cancelAnimationFrame(frame);
      frame = 0;
      dirty = false;
    },
  };
}
