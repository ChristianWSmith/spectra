// assetrunrows — the pure presentation of a CS2 data read's progress list
// (AssetRunList.svelte): the step text of a row, its state word, the overall
// count line and the time-left estimate. Plain JS and no imports but the
// strings object the caller passes in, so node --test drives it.
import { fill } from './replay/exportprogress.js';

// The estimate is shown only once the read is far enough along that its rate
// is stable: below this fraction, or before this much elapsed time, the list
// says it is estimating instead of giving a number that would jump.
export const ESTIMATE_MIN_FRACTION = 0.05;
export const ESTIMATE_MIN_ELAPSED_MS = 3000;

// estimateLeftMs({ startedAt, now, fraction }) — the time left in ms from the
// elapsed time and the overall fraction (elapsed / fraction * (1 - fraction)),
// or null while the read is not far enough along to say.
export function estimateLeftMs({ startedAt = 0, now = Date.now(), fraction = 0 } = {}) {
  if (!(startedAt > 0) || !(fraction >= ESTIMATE_MIN_FRACTION) || fraction >= 1) return null;
  const elapsed = now - startedAt;
  if (!(elapsed >= ESTIMATE_MIN_ELAPSED_MS)) return null;
  return Math.round((elapsed / fraction) * (1 - fraction));
}

// leftText(ms, t) — "2 min left", "45 s left", or the estimating placeholder when ms is null.
export function leftText(ms, t) {
  if (ms == null) return t.runEstimating;
  const total = Math.max(1, Math.ceil(Math.max(0, ms) / 1000));
  let span;
  if (total < 60) span = fill(t.runSecondsLeft, { n: total });
  else if (total < 3600) span = fill(t.runMinutesLeft, { n: Math.ceil(total / 60) });
  else span = fill(t.runHoursLeft, { h: Math.floor(total / 3600), m: Math.ceil((total % 3600) / 60) });
  return fill(t.runLeftLine, { time: span });
}

// countLine(items, t) — "3 of 17 done", counting every row.
export function countLine(items, t) {
  const list = items || [];
  const done = list.filter((it) => it.state === 'done').length;
  return fill(t.runCountLine, { done, total: list.length });
}

// stepText(item, t) — what a row is doing now, in words. Maps name their
// step (drawing carries its block count); the install rows name their step.
export function stepText(item, t) {
  switch (item.step) {
    case 'pack':
      return t.runStepPack;
    case 'geometry':
      return t.runStepGeometry;
    case 'floors':
      return t.runStepFloors;
    case 'planning':
      return t.runStepPlanning;
    case 'drawing':
      // A later section's planning reports the drawing with no total (0 of 0): say only the step.
      if (!item.total) return t.runStepDrawingOnly;
      return fill(t.runStepDrawing, { done: item.done || 0, total: item.total });
    case 'icons':
      return t.runStepIcons;
    case 'sounds':
      return t.runStepSounds;
    case 'weapons':
      return t.runStepWeapons;
    case 'promote':
      return t.runStepPromote;
    case 'verify':
      return t.runStepVerify;
    case 'unpack':
      return t.runStepUnpack;
    case 'hash':
      return t.runStepHash;
    case 'write':
      return t.runStepWrite;
    default:
      return '';
  }
}

// stateText(state, t) — the row's state word.
export function stateText(state, t) {
  switch (state) {
    case 'running':
      return t.runStateRunning;
    case 'done':
      return t.runStateDone;
    case 'failed':
      return t.runStateFailed;
    case 'skipped':
      return t.runStateSkipped;
    default:
      return t.runStateQueued;
  }
}
