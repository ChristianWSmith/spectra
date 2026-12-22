// exportClock — a virtual clock for "Export video".
//
// The export renders one frame per entry of an export plan (exportPlan.js).
// The renderer's time-dependent effects (smart-camera easing) must read time
// from the schedule, not from the wall clock. This clock is that source:
//   - now() is frameIndex * 1000 / fps, derived only from the plan's fps
//     and the current frame index. It never reads performance.now, Date.now,
//     or any other ambient time source.
//   - It starts at frame 0 and only moves forward, one frame per advance(),
//     so now() is monotonic by construction.
//   - tick() is the game tick the current frame renders.
//
// Pure: no DOM, no globals, no timers. Nothing here schedules work; the
// driver calls advance() when it has finished a frame.

import { frameTick, frameTimeMs } from './exportPlan.js';

// createExportClock(plan) — `plan` is the object returned by buildExportPlan.
// Throws RangeError when the plan has no frames or is malformed.
export function createExportClock(plan) {
  if (!plan || typeof plan !== 'object' || !(plan.frameCount > 0) || !plan.ticks) {
    throw new RangeError('createExportClock needs a plan with at least one frame');
  }
  const { fps, frameCount } = plan;
  let index = 0;

  return {
    // Virtual time of the current frame, in milliseconds. Monotonic.
    now() {
      return frameTimeMs(index, fps);
    },
    // Index of the current frame, 0-based.
    frameIndex() {
      return index;
    },
    // Game tick the current frame renders.
    tick() {
      return frameTick(plan, index);
    },
    // True while advance() can move to a later frame.
    hasNext() {
      return index + 1 < frameCount;
    },
    // Move to the next frame and return its game tick. Throws RangeError
    // when the current frame is the last one (check hasNext() first).
    advance() {
      if (index + 1 >= frameCount) {
        throw new RangeError(`clock is at the last frame (${index}); nothing to advance to`);
      }
      index += 1;
      return frameTick(plan, index);
    },
  };
}
