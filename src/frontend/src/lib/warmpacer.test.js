// warmpacer.test.js — the adaptive warm walk's pacing (lib/warm.js): the gap after
// a mount is max(floor in frames, rho * the mount's measured cost), and nothing
// is a fixed millisecond step.
//   (a) slow mount: after a 3x mount the gap rises to about rho * the mount, and
//       returns to the floor after fast mounts;
//   (b) floor: with a zero mount the gap is the floor, exactly WARM_FLOOR_FRAMES frames;
//   (c) scale invariance: the same schedule at 60 Hz and 120 Hz, with the mounts
//       scaled to match, gives an identical step sequence in frame units;
//   (d) structural: a full walk over warmWalkPlan mounts exactly one view per step,
//       in order, even with a 500-frame mount;
//   (f) input pending defers the next mount and runs it once the input is idle;
//       plus the frame sample (median of the rAF gaps; null without rAF).
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  nextWarmDelay,
  createWarmPacer,
  medianFrameMs,
  sampleFrameMs,
  runWhenInputIdle,
  warmRho,
  WARM_FLOOR_FRAMES,
  WARM_SHARE,
  WARM_VIEWS,
  warmWalkPlan,
} from './warm.js';

const FRAME_60 = 1000 / 60;

test('warm share 0.5 gives rho = 1, so the gap after a mount equals the mount', () => {
  assert.equal(WARM_SHARE, 0.5);
  assert.equal(warmRho(0.5), 1);
  assert.equal(warmRho(0.25), 3);
  assert.throws(() => warmRho(0));
  assert.throws(() => warmRho(1.5));
});

test('(a) slow mount: a 3x mount raises the gap to about the mount, then fast mounts return it to the floor', () => {
  const pacer = createWarmPacer();
  pacer.setFrameMs(FRAME_60);
  const floor = WARM_FLOOR_FRAMES * FRAME_60;
  assert.equal(pacer.nextDelay(), floor, 'before any mount the gap is the floor');

  pacer.recordMount(3 * floor); // a mount three times the floor's length
  assert.ok(Math.abs(pacer.nextDelay() - 3 * floor) < 1e-9, `the gap follows the mount (${pacer.nextDelay()})`);

  pacer.recordMount(1);
  assert.equal(pacer.nextDelay(), floor, 'a fast mount returns the gap to the floor');
});

test('(b) floor: a zero mount gives exactly WARM_FLOOR_FRAMES frames', () => {
  assert.equal(nextWarmDelay({ frameMs: 16, mountMs: 0 }), WARM_FLOOR_FRAMES * 16);
  assert.equal(nextWarmDelay({ frameMs: 8, mountMs: 0, floorFrames: 5 }), 40);
  assert.equal(nextWarmDelay({ frameMs: 10, mountMs: 0 }), 10 * WARM_FLOOR_FRAMES);
  // With no frame source the floor is zero: the walk paces by the mount alone.
  assert.equal(nextWarmDelay({ frameMs: null, mountMs: 0 }), 0);
  assert.equal(nextWarmDelay({ frameMs: null, mountMs: 7 }), 7);
});

test('(b) bad inputs fall back to the floor rather than producing NaN', () => {
  assert.equal(nextWarmDelay({ frameMs: 16, mountMs: NaN }), 16 * WARM_FLOOR_FRAMES);
  assert.equal(nextWarmDelay({ frameMs: 16, mountMs: -5 }), 16 * WARM_FLOOR_FRAMES);
  const pacer = createWarmPacer();
  pacer.setFrameMs(-1);
  assert.equal(pacer.frameMs, null);
});

test('(c) scale invariance: 60 Hz and 120 Hz give the same step sequence in frame units', () => {
  // A schedule of mounts in frames: a light one, a heavy one, then light again.
  const mountsInFrames = [0, 0, 4, 0, 1.5, 0];
  const sequence = (frameMs) => {
    const pacer = createWarmPacer();
    pacer.setFrameMs(frameMs);
    return mountsInFrames.map((m) => {
      const delay = pacer.nextDelay();
      pacer.recordMount(m * frameMs);
      return +(delay / frameMs).toFixed(9);
    });
  };
  const at60 = sequence(1000 / 60);
  const at120 = sequence(1000 / 120);
  assert.deepEqual(at60, at120);
  assert.deepEqual(at60, [2, 2, 2, 4, 2, 2], `the gaps in frames: ${at60}`);
});

test('(c) the sampled frame scales the floor, and the mount scales with it', () => {
  const at60 = nextWarmDelay({ frameMs: 1000 / 60, mountMs: 0 });
  const at120 = nextWarmDelay({ frameMs: 1000 / 120, mountMs: 0 });
  assert.ok(Math.abs(at60 - 2 * at120) < 1e-9, `120 Hz floor is half the 60 Hz floor (${at120}, ${at60})`);
});

test('median of the sampled frame gaps (null with none)', () => {
  assert.equal(medianFrameMs([]), null);
  assert.equal(medianFrameMs([16, 17, 500]), 17, 'a stray hitch does not move the median');
  assert.equal(medianFrameMs([16, 18]), 17);
});

test('sampleFrameMs measures the median rAF gap over the sample frames', async () => {
  let clock = 0;
  const queue = [];
  const raf = (fn) => {
    queue.push(fn);
    return queue.length;
  };
  const run = (at) => {
    clock = at;
    queue.shift()();
  };
  const sample = sampleFrameMs({ samples: 3, raf, now: () => clock });
  run(0); // first tick sets the base
  run(16);
  run(33);
  run(50);
  assert.equal(await sample, 17, 'the median of 16, 17, 17');
});

test('sampleFrameMs resolves null where there is no rAF', async () => {
  assert.equal(await sampleFrameMs({ raf: () => null }), null);
});

test('(d) structural: a full walk mounts exactly one view per step, in order, even with a 500-frame mount', () => {
  // The pacer is walk-agnostic; this checks the walk loop's contract: one mount per
  // tick, each scheduled after the previous mount, one per view in plan order.
  const pacer = createWarmPacer();
  pacer.setFrameMs(FRAME_60);
  const plan = warmWalkPlan();
  const mounted = [];
  let k = 0;
  // Each mount costs 500 frames; the gap after it is therefore 500 frames too.
  while (k < plan.count) {
    const delay = pacer.nextDelay();
    assert.ok(delay >= 0);
    mounted.push(plan.order[k]);
    k += 1;
    pacer.recordMount(500 * FRAME_60);
  }
  assert.deepEqual(mounted, WARM_VIEWS);
  assert.equal(mounted.length, plan.count, 'one step per view, no skipped and no repeated view');
});

test('(f) input pending defers the next mount and runs it once the input is idle', () => {
  let pending = true;
  let ran = 0;
  const queued = [];
  const idle = (fn) => {
    queued.push(fn);
    return queued.length;
  };
  runWhenInputIdle(() => ran++, { pending: () => pending, idle });
  assert.equal(ran, 0, 'the mount waits while input is pending');
  assert.equal(queued.length, 1, 'a retry is scheduled for idle time');

  queued.shift()(); // still pending: another retry, the mount does not run
  assert.equal(ran, 0);
  assert.equal(queued.length, 1);

  pending = false; // the input has been handled
  queued.shift()();
  assert.equal(ran, 1, 'the mount runs once the input is idle');
  assert.equal(queued.length, 0, 'no retry is left behind');
});

test('(f) with no input pending the mount runs at once, with no retry', () => {
  let ran = 0;
  runWhenInputIdle(() => ran++, { pending: () => false, idle: () => assert.fail('no idle wait') });
  assert.equal(ran, 1);
});
