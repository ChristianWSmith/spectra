// warmwalkprobe — the probe's MEASUREMENT of the staggered warm walk (lib/warm.js
// WARM_VIEWS, one pane mounted per adaptive gap (nextWarmDelay), App.svelte). Armed only with the
// probe (?probe=1): with it off, step() returns before any clock read or frame
// callback, so a normal session runs byte-identically.
//
// Why a separate probe: the replay probe (replay/frameprobe.js) collects only
// after the replay's play stamp and resets on every replay open, while the walk
// runs at boot on the library route, before any replay exists. This module keeps
// its own page-scoped record (never reset by a replay open), and every probe
// report carries it under summary.warmWalk (probereport.js).
//
// The walk record:
//   startMs / endMs — the walk window (startMs is 0 once the walk has begun;
//     endMs, ms relative to the first step, is null while the walk runs);
//   steps — one per warmed view: { view, startMs, endMs, durMs, delayMs, mountMs,
//     frameMs }. A step opens when the previous pane has mounted and closes when
//     this view has mounted, so durMs = the wait plus the mount; delayMs is the gap
//     the walk scheduled before the mount, mountMs the App's own timing of the
//     warm write, frameMs the frame the gap was paced against (null without rAF);
//   frames / walkJank / walkJankShare — rAF gaps inside the walk window, the
//     frames at or above WALK_JANK_MS (25 ms, the same threshold as the replay's
//     jank metric). A gap above WALK_GAP_MAX_MS is a background resume, not a
//     frame, and is counted in `skipped`.
//   p95 — nearest-rank p95 of the walk's frame gaps (null with no frames).
//
// Machine-independent figures (for a target that must generalize across machines):
//   structural — true when the walk visited every WARM_VIEWS entry, in order, one
//     step each, with ascending step ends (warm.js warmWalkPlan);
//   calibrationMs / calibrationN — a fixed integer loop, timed once per page before
//     the walk window opens; the unit that mount costs are divided by;
//   mountMs (per step) — the measured cost of the mount (not a residual of durMs);
//     maxMountCalibrated = max(mountMs) / calibrationMs;
//   missedFrames — sum over the walk's frame gaps of max(0, round(gap / medianGap) - 1),
//     medianGap being this run's median gap. walkJank stays as the raw count.

import { frameProbe } from './replay/frameprobe.js';
import { warmWalkPlan } from './warm.js';

export const WALK_JANK_MS = 25;
export const WALK_GAP_MAX_MS = 250;

// The calibration unit: a fixed integer loop, timed once per page. Its duration
// on the running machine divides each mount cost, so the per-mount figure is
// comparable across machines (summary.warmWalk.maxMountCalibrated).
export const CALIBRATION_N = 6000000; // about 6 to 11 ms on the dev box (node, V8)
let calibrationSink = 0; // keeps the loop's result live
export function calibrationUnit(now = () => performance.now()) {
  const t = now();
  let x = 0;
  for (let i = 0; i < CALIBRATION_N; i++) x = (Math.imul(x, 31) + i) | 0;
  calibrationSink = x;
  return { n: CALIBRATION_N, ms: now() - t };
}

const r1 = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 10) / 10 : null);

// createWarmWalkProbe — the injectable factory (tests pass a fake clock and
// frame source). The app uses the warmWalkProbe singleton below.
export function createWarmWalkProbe({
  probe = frameProbe,
  raf = (fn) => (typeof requestAnimationFrame === 'function' ? requestAnimationFrame(fn) : 0),
  caf = (h) => (typeof cancelAnimationFrame === 'function' ? cancelAnimationFrame(h) : undefined),
  now = () => performance.now(),
  calibrate = () => calibrationUnit(now),
} = {}) {
  let calibration = null; // { n, ms }, captured once, before the walk's window opens
  let t0 = null; // the walk's start (the first step call)
  let t1 = null; // the walk's end (the step past the last view)
  let open = null; // the step in progress
  const steps = [];
  const gaps = [];
  let skipped = 0;
  let last = null; // previous rAF tick
  let rafId = 0;
  let running = false;

  const armed = () => probe.enabled === true && probe.armed === true;

  const tick = () => {
    if (!running) return;
    const t = now();
    if (last != null) {
      const ms = t - last;
      if (ms >= 0 && ms <= WALK_GAP_MAX_MS) gaps.push(ms);
      else skipped++;
    }
    last = t;
    rafId = raf(tick);
  };

  const stopLoop = () => {
    running = false;
    if (rafId) caf(rafId);
    rafId = 0;
  };

  // step(k, views) — the App effect calls this with the current warmStep (how
  // many views have mounted). k = 0 starts the walk; k = views.length ends it.
  // Idempotent past the end; a disarmed probe does nothing.
  return {
    step(k, views, meta = {}) {
      if (!armed() || t1 !== null) return;
      if (calibration === null) calibration = calibrate(); // before t0: outside the walk window
      const t = now();
      if (t0 === null) {
        t0 = t;
        running = true;
        last = null;
        rafId = raf(tick); // the first tick sets `last`; gaps start after it
      }
      const at = t - t0;
      if (open) {
        open.endMs = at;
        open.durMs = at - open.startMs;
        open.delayMs = meta.delayMs ?? null;
        open.mountMs = meta.mountMs ?? null;
        open.frameMs = meta.frameMs ?? null;
        steps.push(open);
        open = null;
      }
      if (k < views.length) {
        open = { view: views[k], startMs: at, endMs: null, durMs: null };
      } else {
        t1 = at;
        stopLoop();
      }
    },

    // summary() — the walk record as plain data (see the header). Safe to call at
    // any time: before the walk starts every field is empty.
    summary() {
      const ms = gaps.slice().sort((a, b) => a - b);
      const frames = ms.length;
      let walkJank = 0;
      for (const g of ms) if (g >= WALK_JANK_MS) walkJank++;
      const p95 = frames === 0 ? null : ms[Math.min(frames - 1, Math.ceil((95 / 100) * frames) - 1)];

      // Missed frames: a gap of k median frames holds k - 1 missed vsyncs. The
      // median is this run's own, so the count does not depend on the machine's rate.
      let missedFrames = null;
      if (frames > 0) {
        const median = frames % 2 ? ms[(frames - 1) / 2] : (ms[frames / 2 - 1] + ms[frames / 2]) / 2;
        if (median > 0) {
          missedFrames = 0;
          for (const g of gaps) missedFrames += Math.max(0, Math.round(g / median) - 1);
        }
      }

      // Structural gate: a complete walk visited every WARM_VIEWS entry, in order,
      // with exactly one step each, and the step ends ascend.
      const plan = warmWalkPlan();
      const structural =
        t0 === null
          ? null
          : t1 !== null &&
            steps.length === plan.count &&
            steps.every((s, i) => s.view === plan.order[i] && (i === 0 || s.endMs >= steps[i - 1].endMs));

      // Mount cost per step as the App measured it, then the worst one divided by
      // the calibration unit (machine-relative).
      const calibrationMs = calibration ? calibration.ms : null;
      const mounts = steps.map((s) => s.mountMs);
      const measured = mounts.filter((m) => typeof m === 'number');
      const maxMount = measured.length ? Math.max(...measured) : null;
      const maxMountCalibrated =
        maxMount === null || !calibrationMs ? null : maxMount / calibrationMs;

      return {
        thresholdMs: WALK_JANK_MS,
        startMs: t0 === null ? null : 0,
        endMs: t1 === null ? null : r1(t1),
        structural,
        calibrationN: calibration ? calibration.n : null,
        calibrationMs: r1(calibrationMs),
        maxMountCalibrated,
        steps: steps.map((s, i) => ({
          view: s.view,
          startMs: r1(s.startMs),
          endMs: r1(s.endMs),
          durMs: r1(s.durMs),
          delayMs: r1(s.delayMs),
          mountMs: r1(s.mountMs),
          frameMs: r1(s.frameMs),
        })),
        frames,
        skipped,
        walkJank,
        walkJankShare: frames === 0 ? null : walkJank / frames,
        missedFrames,
        p95: r1(p95),
      };
    },
  };
}

// The app's one walk record (page-scoped; App.svelte drives it).
export const warmWalkProbe = createWarmWalkProbe();
