// Tests for lib/replay/exportClock.js: the virtual clock for export.
// Run: node --test src/lib/replay/exportClock.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { buildExportPlan, frameTimeMs } from './exportPlan.js';
import { createExportClock } from './exportClock.js';

const TR = 64;

function plan30() {
  return buildExportPlan({ startTick: 0, endTick: 640, fps: 30, tickRate: TR });
}

test('clock starts at frame 0 with now() = 0 and the first tick', () => {
  const plan = plan30();
  const clock = createExportClock(plan);
  assert.equal(clock.frameIndex(), 0);
  assert.equal(clock.now(), 0);
  assert.equal(clock.tick(), plan.ticks[0]);
});

test('advance() moves one frame and now() follows the schedule at the output fps', () => {
  const plan = plan30();
  const clock = createExportClock(plan);
  const t1 = clock.advance();
  assert.equal(clock.frameIndex(), 1);
  assert.equal(t1, plan.ticks[1]);
  assert.equal(clock.now(), frameTimeMs(1, 30));
  assert.ok(Math.abs(clock.now() - 1000 / 30) < 1e-12);
});

test('now() is monotonic across the whole schedule and ends at the last frame time', () => {
  const plan = plan30();
  const clock = createExportClock(plan);
  let prev = clock.now();
  let steps = 0;
  while (clock.hasNext()) {
    clock.advance();
    steps++;
    const now = clock.now();
    assert.ok(now > prev, 'now() must strictly increase per frame');
    prev = now;
  }
  assert.equal(steps, plan.frameCount - 1);
  assert.equal(clock.frameIndex(), plan.frameCount - 1);
  assert.equal(clock.now(), frameTimeMs(plan.frameCount - 1, 30));
});

test('tick() tracks the plan tick for every frame', () => {
  const plan = plan30();
  const clock = createExportClock(plan);
  for (let i = 0; i < plan.frameCount; i++) {
    assert.equal(clock.tick(), plan.ticks[i]);
    if (clock.hasNext()) clock.advance();
  }
});

test('hasNext() is false on the last frame and advance() then throws RangeError', () => {
  const plan = buildExportPlan({ startTick: 0, endTick: 64, fps: 30, tickRate: TR });
  const clock = createExportClock(plan);
  assert.equal(plan.frameCount, 30);
  for (let i = 1; i < plan.frameCount; i++) clock.advance();
  assert.equal(clock.hasNext(), false);
  assert.throws(() => clock.advance(), RangeError);
  // A failed advance must not move the clock.
  assert.equal(clock.frameIndex(), plan.frameCount - 1);
});

test('a clock over a plan with no frames is rejected', () => {
  assert.throws(() => createExportClock(null), RangeError);
  assert.throws(() => createExportClock({ frameCount: 0, ticks: [], fps: 30 }), RangeError);
});

test('the clock never reads wall-clock time', () => {
  // Build the plan and drive the whole clock with performance.now and
  // Date.now replaced by throwing stubs. Any read fails the test. Restored in
  // finally; the body is synchronous, so node:test is never mid-timer.
  const realPerfNow = globalThis.performance.now;
  const realDateNow = Date.now;
  let reads = 0;
  const trap = () => {
    reads++;
    throw new Error('wall-clock read in export clock path');
  };
  try {
    globalThis.performance.now = trap;
    Date.now = trap;
    const plan = buildExportPlan({
      startTick: 0, endTick: 1000, fps: 30, speed: 1.5, tickRate: TR,
    });
    const clock = createExportClock(plan);
    const seen = [clock.now()];
    while (clock.hasNext()) {
      clock.advance();
      seen.push(clock.now());
      clock.tick();
    }
    assert.equal(seen.length, plan.frameCount);
    assert.equal(reads, 0);
  } finally {
    globalThis.performance.now = realPerfNow;
    Date.now = realDateNow;
  }
});
