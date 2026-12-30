// exportPlan — the pure, DOM-free tick schedule for "Export video".
//
// Given a tick span [startTick, endTick), an output fps, a playback speed,
// the match tick rate and a skip-freeze policy, buildExportPlan() returns the
// ordered list of game ticks to render: one entry per output frame. Output
// frame i is presented at i / fps seconds and shows the game tick ticks[i].
//
// Rules (all deterministic, no clock, no globals):
//   - step  = tickRate * speed / fps   game ticks of advance per output frame.
//   - Without skip-freeze, ticks[i] = startTick + i * step.
//   - With skip-freeze, the schedule advances like live playback: after each
//     step, a tick inside a freeze window [start, freezeEnd) snaps to
//     freezeEnd (the same rule engine.js applies to its playhead via
//     freezeWindowAt). Freeze time therefore consumes no output frames, and
//     the frame count is smaller than the no-skip count. A post-hoc transform
//     over a uniform tick list would be wrong: it would leave a gap in output
//     time where the freeze was.
//   - The first tick is snapped too when the span starts inside a freeze,
//     matching the first playback frame.
//   - Frames are emitted while tick < endTick (endTick is exclusive).
//   - Freeze windows come from rounds.js freezeWindows(), the same source
//     the live engine uses, so the export cannot disagree with playback.
//
// Callouts (notes). opts.notes is a list of { tick } (any order; the plan keeps
// the chronological order, ties in input order). A note with startTick <= tick <
// endTick holds the replay on its moment: the first frame at or after the note's
// tick (the frame the live replay rests on) becomes noteFrames frames that repeat
// that tick, so game time stops for the hold and the moment is shown for exactly
// that long. Notes on one frame are held one after the other, in order. A note
// after the last frame holds on the last frame.
// holdOf[i] is the index into plan.notes of the note whose hold frame i is, or -1.
//
// Errors: every bad input throws RangeError. There is no silent default
// for tickRate, fps, speed or the span.

import { freezeWindows } from '../rounds.js';

// Upper bound on frames in one plan. Keeps memory bounded for absurd inputs
// (a tiny speed or a huge span). 10 hours at 60 fps is 2,160,000 frames.
export const MAX_EXPORT_FRAMES = 10_000_000;

function requireFinitePositive(name, v) {
  if (typeof v !== 'number' || !Number.isFinite(v) || v <= 0) {
    throw new RangeError(`${name} must be a finite number > 0 (got ${v})`);
  }
}

function requireFiniteTick(name, v) {
  if (typeof v !== 'number' || !Number.isFinite(v)) {
    throw new RangeError(`${name} must be a finite tick (got ${v})`);
  }
}

// validateExportRate — throws RangeError unless fps is a finite positive
// number. Exported so the clock and the driver reject the same inputs.
export function validateFps(fps) {
  requireFinitePositive('fps', fps);
  return fps;
}

// validateSpeed — throws RangeError unless speed is a finite positive number.
export function validateSpeed(speed) {
  requireFinitePositive('speed', speed);
  return speed;
}

// snapFreeze(tick, windows) — the freeze transform for a single tick: a tick
// inside a window [start, end) returns end, repeated until it is outside
// every window. `windows` must be the disjoint, sorted list from
// freezeWindows(); the loop handles a window that begins exactly at another
// window's end.
export function snapFreeze(tick, windows) {
  let t = tick;
  for (let guard = 0; guard <= windows.length; guard++) {
    let hit = null;
    for (const w of windows) {
      if (t >= w.start && t < w.end) {
        hit = w;
        break;
      }
    }
    if (!hit) return t;
    t = hit.end;
  }
  return t;
}

// buildExportPlan(opts) — the ordered frame ticks for one export.
//
// opts: {
//   startTick, endTick   finite ticks, endTick > startTick (endTick exclusive)
//   fps                  output frames per second, finite > 0
//   speed                playback speed multiplier, finite > 0 (default 1)
//   tickRate             match tick rate, finite > 0 (required, no default)
//   skipFreeze           boolean, default false
//   rounds               round rows (startTick, freezeEndTick), used only
//                        when skipFreeze is true (default [])
// }
//
// Returns {
//   startTick, endTick, fps, speed, tickRate, skipFreeze,
//   step,        game ticks per output frame (tickRate * speed / fps)
//   ticks,       Float64 values, ascending (a hold repeats its tick), length frameCount
//   holdOf,      Int32 per frame: the index into notes of its hold, or -1
//   notes,       the notes held in this span, chronological
//   noteFrames,  frames per hold (0 without notes)
//   frameCount,  ticks.length (hold frames included)
//   durationSec, frameCount / fps
// }
// noteHoldFrames(seconds, fps) — the frames one note's hold lasts: the display
// duration rounded to whole frames, never less than one.
export function noteHoldFrames(seconds, fps) {
  requireFinitePositive('note seconds', seconds);
  validateFps(fps);
  return Math.max(1, Math.round(seconds * fps));
}

export function buildExportPlan(opts) {
  if (!opts || typeof opts !== 'object') {
    throw new RangeError('buildExportPlan needs an options object');
  }
  const { startTick, endTick } = opts;
  requireFiniteTick('startTick', startTick);
  requireFiniteTick('endTick', endTick);
  if (!(endTick > startTick)) {
    throw new RangeError(`endTick (${endTick}) must be greater than startTick (${startTick})`);
  }
  const fps = validateFps(opts.fps);
  const speed = opts.speed === undefined ? 1 : validateSpeed(opts.speed);
  requireFinitePositive('tickRate', opts.tickRate);
  const tickRate = opts.tickRate;
  const skipFreeze = opts.skipFreeze === true;

  const step = (tickRate * speed) / fps;
  if (!(step > 0) || !Number.isFinite(step)) {
    throw new RangeError(`tick step (${step}) must be a finite number > 0`);
  }

  const noteList = [];
  for (const n of opts.notes || []) {
    requireFiniteTick('note tick', n.tick);
    if (n.tick >= startTick && n.tick < endTick) noteList.push(n);
  }
  noteList.sort((a, b) => a.tick - b.tick);
  const noteFrames = noteList.length ? validateNoteFrames(opts.noteFrames) : 0;

  const windows = skipFreeze ? freezeWindows(opts.rounds || []) : [];
  const span = endTick - startTick;
  const estimate = Math.ceil(span / step);
  if (!Number.isFinite(estimate) || estimate > MAX_EXPORT_FRAMES) {
    throw new RangeError(`export would need about ${estimate} frames (limit ${MAX_EXPORT_FRAMES})`);
  }

  const walk = [];
  if (windows.length === 0) {
    // Index multiplication, not repeated addition: no float drift.
    for (let i = 0; ; i++) {
      const t = startTick + i * step;
      if (!(t < endTick)) break;
      walk.push(t);
      if (walk.length > MAX_EXPORT_FRAMES) {
        throw new RangeError(`export exceeds ${MAX_EXPORT_FRAMES} frames`);
      }
    }
  } else {
    // Playback-shaped walk: each step advances the playhead, then freeze
    // snapping applies, exactly as engine.js does once per playback frame.
    let t = snapFreeze(startTick, windows);
    while (t < endTick) {
      walk.push(t);
      if (walk.length > MAX_EXPORT_FRAMES) {
        throw new RangeError(`export exceeds ${MAX_EXPORT_FRAMES} frames`);
      }
      t = snapFreeze(t + step, windows);
    }
  }

  // Merge the holds: a walk frame that a note's moment reaches is replaced by that note's hold.
  const ticks = [];
  const holdOf = [];
  let k = 0;
  if (walk.length > 0) {
    for (const t of walk) {
      if (k < noteList.length && noteList[k].tick <= t) {
        while (k < noteList.length && noteList[k].tick <= t) {
          k = pushHold(ticks, holdOf, t, k, noteFrames);
        }
      } else {
        ticks.push(t);
        holdOf.push(-1);
      }
    }
    // Notes between the last frame and endTick hold on the last frame.
    const last = walk[walk.length - 1];
    while (k < noteList.length) k = pushHold(ticks, holdOf, last, k, noteFrames);
  }
  if (ticks.length > MAX_EXPORT_FRAMES) {
    throw new RangeError(`export exceeds ${MAX_EXPORT_FRAMES} frames`);
  }

  return {
    startTick,
    endTick,
    fps,
    speed,
    tickRate,
    skipFreeze,
    step,
    ticks: Float64Array.from(ticks),
    holdOf: Int32Array.from(holdOf),
    notes: noteList,
    noteFrames,
    frameCount: ticks.length,
    durationSec: ticks.length / fps,
  };
}

function validateNoteFrames(n) {
  if (!Number.isInteger(n) || n < 1) {
    throw new RangeError(`noteFrames must be an integer >= 1 when notes are given (got ${n})`);
  }
  return n;
}

// pushHold — appends the hold frames of note k at tick t; returns k + 1.
function pushHold(ticks, holdOf, t, k, noteFrames) {
  for (let j = 0; j < noteFrames; j++) {
    ticks.push(t);
    holdOf.push(k);
  }
  return k + 1;
}

// frameTimeMs(index, fps) — output presentation time of frame `index`, in
// milliseconds: index * 1000 / fps. This is the time the virtual clock reports
// (see exportClock.js). Throws RangeError for a bad index or fps.
export function frameTimeMs(index, fps) {
  validateFps(fps);
  if (!Number.isInteger(index) || index < 0) {
    throw new RangeError(`frame index must be a non-negative integer (got ${index})`);
  }
  return (index * 1000) / fps;
}

// frameTick(plan, index) — the game tick rendered by frame `index`.
export function frameTick(plan, index) {
  if (!Number.isInteger(index) || index < 0 || index >= plan.frameCount) {
    throw new RangeError(`frame index ${index} out of range [0, ${plan.frameCount})`);
  }
  return plan.ticks[index];
}

// tickToFrameIndex(plan, tick) — the first frame whose tick is >= `tick`,
// clamped to the last frame. Same rule as engine.js frameForTick, so a seek
// target maps to the frame the live view would show.
export function tickToFrameIndex(plan, tick) {
  requireFiniteTick('tick', tick);
  if (plan.frameCount === 0) {
    throw new RangeError('plan has no frames');
  }
  let lo = 0;
  let hi = plan.frameCount - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (plan.ticks[mid] < tick) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}
