// Tests for lib/replay/frameprobe.js — the per-open reset contract the report
// sink relies on: reset() clears the samples and the play stamp, the
// probe's wiring (enabled / armed / rasterEvery) survives it.
// Run: node --test src/lib/replay/frameprobe.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { createFrameProbe } from './frameprobe.js';

test('reset(): samples and the play stamp are cleared, wiring survives', () => {
  let t = 0;
  const probe = createFrameProbe({ now: () => t });
  probe.armed = true;
  probe.notePlayStart();
  probe.recordDraw(4);
  probe.recordFrame(16);
  assert.equal(probe.summarize().draws.count, 1);
  probe.reset();
  const s = probe.summarize();
  assert.equal(s.draws.count, 0);
  assert.equal(probe.timelineSnapshot().frames.length, 0);
  assert.equal(probe.armed, true, 'armed survives reset');
  assert.equal(probe.enabled, true, 'enabled survives reset');
});

test('reset(): a play after reset starts a new clock (the timeline is relative to it)', () => {
  let t = 1000;
  const probe = createFrameProbe({ now: () => t });
  probe.notePlayStart();
  t = 1500;
  probe.reset();
  t = 2000;
  probe.notePlayStart();
  t = 2016;
  probe.recordFrame(16);
  const frames = probe.timelineSnapshot().frames;
  assert.equal(frames.length, 1);
  assert.equal(frames[0].t, 16, 'timeline relative to the post-reset play stamp');
});
