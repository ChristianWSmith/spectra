// warmwalkprobe — the probe's MEASUREMENT of the staggered warm walk (lib/warm.js
// WARM_VIEWS, one pane mounted per WARM_STEP_MS, App.svelte). Armed only with the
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
//   steps — one per warmed view: { view, startMs, endMs, durMs }. A step opens
//     when the previous pane has mounted (the App effect that sees the new
//     warmStep) and closes at the next one, so durMs = the wait plus the mount;
//   frames / walkJank / walkJankShare — rAF gaps inside the walk window, the
//     frames at or above WALK_JANK_MS (25 ms, the same threshold as the replay's
//     jank metric). A gap above WALK_GAP_MAX_MS is a background resume, not a
//     frame, and is counted in `skipped`.
//   p95 — nearest-rank p95 of the walk's frame gaps (null with no frames).

import { frameProbe } from './replay/frameprobe.js';

export const WALK_JANK_MS = 25;
export const WALK_GAP_MAX_MS = 250;

const r1 = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 10) / 10 : null);

// createWarmWalkProbe — the injectable factory (tests pass a fake clock and
// frame source). The app uses the warmWalkProbe singleton below.
export function createWarmWalkProbe({
  probe = frameProbe,
  raf = (fn) => (typeof requestAnimationFrame === 'function' ? requestAnimationFrame(fn) : 0),
  caf = (h) => (typeof cancelAnimationFrame === 'function' ? cancelAnimationFrame(h) : undefined),
  now = () => performance.now(),
} = {}) {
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
    step(k, views) {
      if (!armed() || t1 !== null) return;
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
      return {
        thresholdMs: WALK_JANK_MS,
        startMs: t0 === null ? null : 0,
        endMs: t1 === null ? null : r1(t1),
        steps: steps.map((s) => ({ view: s.view, startMs: r1(s.startMs), endMs: r1(s.endMs), durMs: r1(s.durMs) })),
        frames,
        skipped,
        walkJank,
        walkJankShare: frames === 0 ? null : walkJank / frames,
        p95: r1(p95),
      };
    },
  };
}

// The app's one walk record (page-scoped; App.svelte drives it).
export const warmWalkProbe = createWarmWalkProbe();
