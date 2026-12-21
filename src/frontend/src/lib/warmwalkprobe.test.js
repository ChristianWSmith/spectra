// warmwalkprobe.test.js — the warm-walk measurement: step marks open and close
// the per-view spans, the rAF gaps inside the walk window become walkJank (>= 25 ms),
// a background resume is skipped, and a disarmed probe records nothing.
import test from 'node:test';
import assert from 'node:assert/strict';
import { createWarmWalkProbe, WALK_JANK_MS } from './warmwalkprobe.js';
import { WARM_VIEWS, warmWalkPlan } from './warm.js';

// A fake clock and frame source: frames are run by hand, so the gaps are exact.
function rig({ enabled = true, armed = true, calibrate } = {}) {
  const probe = { enabled, armed };
  let clock = 1000;
  let nextId = 1;
  const pending = new Map();
  let cancelled = 0;
  const walk = createWarmWalkProbe({
    probe,
    now: () => clock,
    raf: (fn) => {
      const id = nextId++;
      pending.set(id, fn);
      return id;
    },
    caf: (id) => {
      cancelled++;
      pending.delete(id);
    },
    calibrate,
  });
  // Run one frame at time `at`.
  const frame = (at) => {
    clock = at;
    const [id, fn] = [...pending.entries()][0] ?? [];
    if (id === undefined) return;
    pending.delete(id);
    fn();
  };
  return { walk, frame, setClock: (t) => (clock = t), pending, cancelled: () => cancelled };
}

const VIEWS = ['library', 'profiles', 'maps'];

test('disarmed probe records nothing and schedules no frames', () => {
  const r = rig({ armed: false });
  r.walk.step(0, VIEWS);
  r.walk.step(3, VIEWS);
  assert.equal(r.pending.size, 0);
  const s = r.walk.summary();
  assert.equal(s.startMs, null);
  assert.equal(s.endMs, null);
  assert.equal(s.steps.length, 0);
  assert.equal(s.walkJank, 0);
});

test('step spans open and close per view, and the end mark stops the walk', () => {
  const r = rig();
  r.walk.step(0, VIEWS); // t0 = 1000
  r.setClock(1150);
  r.walk.step(1, VIEWS); // library closes at 150
  r.setClock(1300);
  r.walk.step(2, VIEWS); // profiles closes at 300
  r.setClock(1450);
  r.walk.step(3, VIEWS); // maps closes at 450: the walk ends
  const s = r.walk.summary();
  assert.equal(s.startMs, 0);
  assert.equal(s.endMs, 450);
  assert.deepEqual(
    s.steps.map((x) => [x.view, x.startMs, x.endMs, x.durMs]),
    [
      ['library', 0, 150, 150],
      ['profiles', 150, 300, 150],
      ['maps', 300, 450, 150],
    ],
  );
  assert.equal(r.pending.size, 0, 'no frame is pending after the walk ends');
  r.walk.step(3, VIEWS); // idempotent past the end
  assert.equal(r.walk.summary().steps.length, 3);
});

test('walkJank counts frame gaps at or above the 25 ms threshold inside the walk', () => {
  const r = rig();
  r.walk.step(0, VIEWS); // first tick at 1000 sets the baseline
  r.frame(1000);
  r.frame(1016); // 16 ms
  r.frame(1032); // 16 ms
  r.frame(1072); // 40 ms: jank
  r.frame(1088); // 16 ms
  r.frame(1113); // 25 ms: at the threshold, counts
  r.setClock(1113);
  r.walk.step(3, VIEWS); // walk ends
  const s = r.walk.summary();
  assert.equal(WALK_JANK_MS, 25);
  assert.equal(s.frames, 5);
  assert.equal(s.walkJank, 2);
  assert.equal(s.walkJankShare, 0.4);
  assert.equal(s.p95, 40);
  assert.equal(s.skipped, 0);
});

test('a background resume gap is skipped, not counted as a frame', () => {
  const r = rig();
  r.walk.step(0, VIEWS);
  r.frame(1000);
  r.frame(1016);
  r.frame(1016 + 900); // a resume: over WALK_GAP_MAX_MS, not a frame
  r.setClock(2000);
  r.walk.step(3, VIEWS);
  const s = r.walk.summary();
  assert.equal(s.frames, 1);
  assert.equal(s.skipped, 1);
  assert.equal(s.walkJank, 0);
});

test('an empty walk summarizes without dividing by zero', () => {
  const s = createWarmWalkProbe({ probe: { enabled: true, armed: true } }).summary();
  assert.equal(s.frames, 0);
  assert.equal(s.walkJankShare, null);
  assert.equal(s.p95, null);
});

// Structural gate and machine-independent figures. calibrate is fixed so the
// calibration unit is exact here; the real loop is timed only in the app.
const CAL = () => ({ n: 1, ms: 10 });

// Walks WARM_VIEWS with a vsync tick every 16 ms, a gap of `gap` ms before each
// mount and a measured mount cost of `mount` ms (passed in as the App passes it):
// each step takes gap + mount, so the frame gaps stay identical.
const GAP_MS = 100; // a test-only spacing; the walk's real gap is adaptive
function fullWalk(mount, gap = GAP_MS) {
  const r = rig({ calibrate: CAL });
  const start = 1000;
  const events = [];
  for (let k = 0; k <= WARM_VIEWS.length; k++) events.push([start + k * (gap + mount), 1, k]);
  const end = events[events.length - 1][0];
  for (let at = start; at <= end + 16; at += 16) events.push([at, 0, null]);
  // frames before steps at a tie, so each step's frame gap is the same in both runs
  events.sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  for (const [at, kind, k] of events) {
    if (kind === 1) {
      r.setClock(at);
      r.walk.step(k, WARM_VIEWS, k === 0 ? {} : { delayMs: gap, mountMs: mount, frameMs: 16 });
    } else {
      r.frame(at);
    }
  }
  return r.walk.summary();
}

test('a full walk over WARM_VIEWS is structural: one step per view, in order, ends ascending', () => {
  const s = fullWalk(0);
  assert.equal(s.steps.length, WARM_VIEWS.length);
  assert.deepEqual(
    s.steps.map((x) => x.view),
    warmWalkPlan().order,
  );
  for (let i = 1; i < s.steps.length; i++) assert.ok(s.steps[i].endMs >= s.steps[i - 1].endMs);
  assert.equal(s.structural, true);
});

test('an incomplete walk is not structural', () => {
  const r = rig({ calibrate: CAL });
  r.walk.step(0, WARM_VIEWS);
  r.setClock(1150);
  r.walk.step(1, WARM_VIEWS);
  assert.equal(r.walk.summary().structural, false);
});

test('mount cost at 3x with identical vsync gaps: structural holds, maxMountCalibrated is 3x', () => {
  const one = fullWalk(10);
  const three = fullWalk(30);
  assert.equal(one.structural, true);
  assert.equal(three.structural, true);
  assert.deepEqual(one.steps.map((x) => x.mountMs), WARM_VIEWS.map(() => 10));
  assert.equal(one.p95, 16);
  assert.equal(three.p95, 16);
  assert.equal(one.walkJank, three.walkJank);
  assert.equal(one.missedFrames, three.missedFrames);
  assert.equal(one.maxMountCalibrated, 1);
  assert.equal(three.maxMountCalibrated, 3);
  assert.equal(one.calibrationMs, 10);
});

test('missedFrames counts the vsyncs a gap skips, against this run\'s median gap', () => {
  const r = rig({ calibrate: CAL });
  r.walk.step(0, VIEWS);
  r.frame(1000);
  r.frame(1016);
  r.frame(1032);
  r.frame(1080); // 48 ms = three frames: two missed
  r.frame(1096);
  r.setClock(1096);
  r.walk.step(3, VIEWS);
  const s = r.walk.summary();
  assert.equal(s.missedFrames, 2);
  assert.equal(s.walkJank, 1);
});

test('(e) the probe reports the measured mount cost, not a residual of the step span', () => {
  // A 500 ms mount with a 33 ms gap: the step span is 533 ms, but mountMs is the
  // injected cost (500), and the per-step delay and frame are carried through.
  const r = rig({ calibrate: CAL });
  r.walk.step(0, VIEWS);
  r.setClock(1533);
  r.walk.step(1, VIEWS, { delayMs: 33, mountMs: 500, frameMs: 16.7 });
  r.setClock(2066);
  r.walk.step(2, VIEWS, { delayMs: 33, mountMs: 500, frameMs: 16.7 });
  r.setClock(2599);
  r.walk.step(3, VIEWS, { delayMs: 33, mountMs: 500, frameMs: 16.7 });
  const s = r.walk.summary();
  assert.deepEqual(
    s.steps.map((x) => [x.durMs, x.delayMs, x.mountMs, x.frameMs]),
    [
      [533, 33, 500, 16.7],
      [533, 33, 500, 16.7],
      [533, 33, 500, 16.7],
    ],
  );
  assert.equal(s.maxMountCalibrated, 50); // 500 ms over the 10 ms calibration unit
});

test('(d) structural holds with a 500-frame mount: one step per view, in plan order', () => {
  const s = fullWalk(500 * 16);
  assert.equal(s.structural, true);
  assert.deepEqual(s.steps.map((x) => x.view), warmWalkPlan().order);
});
