// Tests for lib/replay/exportPlan.js: the pure tick schedule for export.
// Run: node --test src/lib/replay/exportPlan.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  MAX_EXPORT_FRAMES,
  buildExportPlan,
  frameTick,
  frameTimeMs,
  snapFreeze,
  tickToFrameIndex,
} from './exportPlan.js';

const TR = 64;

test('known span: 10 s at 30 fps is 300 frames with exact tick values', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: TR });
  assert.equal(plan.frameCount, 300);
  assert.equal(plan.ticks.length, 300);
  assert.equal(plan.step, TR / 30);
  assert.equal(plan.ticks[0], 0);
  assert.ok(Math.abs(plan.ticks[1] - TR / 30) < 1e-12);
  assert.ok(Math.abs(plan.ticks[299] - (299 * TR) / 30) < 1e-9);
  assert.equal(plan.durationSec, 10);
});

test('ticks are ascending and strictly below endTick', () => {
  const plan = buildExportPlan({ startTick: 100, endTick: 900, fps: 30, speed: 2, tickRate: TR });
  for (let i = 1; i < plan.ticks.length; i++) {
    assert.ok(plan.ticks[i] > plan.ticks[i - 1]);
  }
  assert.ok(plan.ticks[plan.ticks.length - 1] < 900);
});

test('start offset is applied to every frame', () => {
  const plan = buildExportPlan({ startTick: 5000, endTick: 5640, fps: 30, tickRate: TR });
  assert.equal(plan.frameCount, 300);
  assert.equal(plan.ticks[0], 5000);
  assert.ok(plan.ticks[299] < 5640);
});

test('partial last frame is included when the span is not a whole number of steps', () => {
  // 10 ticks at step 64/30 = 2.1333...: ceil(10 / 2.1333) = 5 frames.
  const plan = buildExportPlan({ startTick: 100, endTick: 110, fps: 30, tickRate: TR });
  assert.equal(plan.frameCount, 5);
  assert.equal(plan.ticks[4], 100 + (4 * TR) / 30);
});

test('fps 60 doubles the frame count for the same span', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 640, fps: 60, tickRate: TR });
  assert.equal(plan.frameCount, 600);
  assert.equal(plan.durationSec, 10);
});

test('speed 2 halves the frame count, speed 0.5 doubles it', () => {
  const fast = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, speed: 2, tickRate: TR });
  const slow = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, speed: 0.5, tickRate: TR });
  assert.equal(fast.frameCount, 150);
  assert.equal(slow.frameCount, 600);
  assert.equal(fast.step, (TR * 2) / 30);
});

test('speed defaults to 1 when omitted', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: TR });
  assert.equal(plan.speed, 1);
});

test('frame times map index to ms at the output fps', () => {
  assert.equal(frameTimeMs(0, 30), 0);
  assert.equal(frameTimeMs(30, 30), 1000);
  assert.ok(Math.abs(frameTimeMs(1, 30) - 1000 / 30) < 1e-12);
  assert.equal(frameTimeMs(60, 60), 1000);
});

test('frameTick returns the rendered tick and rejects out-of-range indexes', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: TR });
  assert.equal(frameTick(plan, 0), 0);
  assert.equal(frameTick(plan, 299), plan.ticks[299]);
  assert.throws(() => frameTick(plan, 300), RangeError);
  assert.throws(() => frameTick(plan, -1), RangeError);
  assert.throws(() => frameTick(plan, 1.5), RangeError);
});

test('tickToFrameIndex finds the first frame at or after a tick, clamped', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: TR });
  assert.equal(tickToFrameIndex(plan, 0), 0);
  assert.equal(tickToFrameIndex(plan, -50), 0);
  assert.equal(tickToFrameIndex(plan, 1), 1); // frame 1 is at 2.13, first >= 1
  assert.equal(tickToFrameIndex(plan, 1e9), 299);
});

// Two freeze windows: [0,128) (the warmup/pre-round freeze at span start) and
// [1000,1128) (a round freeze inside the span).
const ROUNDS = [
  { startTick: 0, freezeEndTick: 128 },
  { startTick: 1000, freezeEndTick: 1128 },
];

test('skip-freeze off: freeze time is rendered (no snapping)', () => {
  const plan = buildExportPlan({
    startTick: 0, endTick: 1000, fps: 30, tickRate: TR, skipFreeze: false, rounds: ROUNDS,
  });
  assert.equal(plan.frameCount, Math.ceil(1000 / (TR / 30)));
  assert.equal(plan.ticks[0], 0);
});

test('skip-freeze on: no frame lands inside a freeze window', () => {
  const plan = buildExportPlan({
    startTick: 0, endTick: 1000, fps: 30, tickRate: TR, skipFreeze: true, rounds: ROUNDS,
  });
  for (const t of plan.ticks) {
    assert.ok(!(t >= 0 && t < 128), `tick ${t} inside first freeze`);
    assert.ok(!(t >= 1000 && t < 1128), `tick ${t} inside second freeze`);
  }
});

test('skip-freeze on: span starting in a freeze snaps to the freeze end', () => {
  const plan = buildExportPlan({
    startTick: 0, endTick: 1000, fps: 30, tickRate: TR, skipFreeze: true, rounds: ROUNDS,
  });
  assert.equal(plan.ticks[0], 128);
});

test('skip-freeze on: frame count matches live time (freeze time consumes no frames)', () => {
  // Live ticks from 128 up to (not including) 1000 are 872; step 64/30.
  // Tick 1000 is inside the second freeze, so playback would jump to 1128,
  // past endTick: the schedule ends at the last live tick below 1000.
  const plan = buildExportPlan({
    startTick: 0, endTick: 1000, fps: 30, tickRate: TR, skipFreeze: true, rounds: ROUNDS,
  });
  assert.equal(plan.frameCount, Math.ceil(872 / (TR / 30)));
  assert.equal(plan.frameCount, 409);
});

test('skip-freeze on: a mid-span freeze advances the playhead by one step across it', () => {
  const rounds = [{ startTick: 500, freezeEndTick: 600 }];
  const plan = buildExportPlan({
    startTick: 400, endTick: 700, fps: 30, tickRate: TR, skipFreeze: true, rounds,
  });
  const step = TR / 30;
  let crossed = false;
  for (let i = 1; i < plan.ticks.length; i++) {
    const gap = plan.ticks[i] - plan.ticks[i - 1];
    if (gap > step + 1e-9) {
      crossed = true;
      // The step that enters [500, 600) snaps to the freeze end exactly.
      assert.equal(plan.ticks[i], 600);
      assert.ok(plan.ticks[i - 1] < 500);
    }
  }
  assert.ok(crossed, 'expected a jump across the freeze');
});

test('snapFreeze: a tick on a window boundary is handled by half-open rules', () => {
  const windows = [{ start: 10, end: 20 }];
  assert.equal(snapFreeze(9.9, windows), 9.9);
  assert.equal(snapFreeze(10, windows), 20);
  assert.equal(snapFreeze(19.9, windows), 20);
  assert.equal(snapFreeze(20, windows), 20);
});

test('snapFreeze: adjacent windows chain to the final end', () => {
  const windows = [{ start: 10, end: 20 }, { start: 20, end: 30 }];
  assert.equal(snapFreeze(12, windows), 30);
});

test('rejects non-positive and non-finite fps', () => {
  for (const fps of [0, -30, NaN, Infinity, '30', null, undefined]) {
    assert.throws(
      () => buildExportPlan({ startTick: 0, endTick: 640, fps, tickRate: TR }),
      RangeError,
      `fps=${String(fps)}`,
    );
  }
  assert.throws(() => frameTimeMs(0, 0), RangeError);
});

test('rejects non-positive and non-finite speed', () => {
  for (const speed of [0, -1, NaN, Infinity, '2']) {
    assert.throws(
      () => buildExportPlan({ startTick: 0, endTick: 640, fps: 30, speed, tickRate: TR }),
      RangeError,
      `speed=${String(speed)}`,
    );
  }
});

test('rejects bad spans', () => {
  assert.throws(() => buildExportPlan({ startTick: 640, endTick: 0, fps: 30, tickRate: TR }), RangeError);
  assert.throws(() => buildExportPlan({ startTick: 100, endTick: 100, fps: 30, tickRate: TR }), RangeError);
  assert.throws(() => buildExportPlan({ startTick: NaN, endTick: 100, fps: 30, tickRate: TR }), RangeError);
  assert.throws(() => buildExportPlan({ startTick: 0, endTick: Infinity, fps: 30, tickRate: TR }), RangeError);
  assert.throws(() => buildExportPlan({ startTick: '0', endTick: 100, fps: 30, tickRate: TR }), RangeError);
});

test('rejects a missing or bad tickRate (no silent default)', () => {
  assert.throws(() => buildExportPlan({ startTick: 0, endTick: 640, fps: 30 }), RangeError);
  assert.throws(() => buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: 0 }), RangeError);
});

test('rejects a missing options object', () => {
  assert.throws(() => buildExportPlan(), RangeError);
  assert.throws(() => buildExportPlan(null), RangeError);
});

test('rejects a plan that would exceed the frame limit', () => {
  // A tiny speed makes the step tiny, so the frame count explodes.
  assert.throws(
    () => buildExportPlan({ startTick: 0, endTick: 640, fps: 30, speed: 1e-9, tickRate: TR }),
    RangeError,
  );
  assert.ok(MAX_EXPORT_FRAMES >= 1_000_000);
});

test('the plan is deterministic: identical inputs give identical ticks', () => {
  const opts = { startTick: 0, endTick: 1000, fps: 30, speed: 1.5, tickRate: TR, skipFreeze: true, rounds: ROUNDS };
  const a = buildExportPlan(opts);
  const b = buildExportPlan(opts);
  assert.deepEqual(Array.from(a.ticks), Array.from(b.ticks));
});
