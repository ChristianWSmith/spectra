// switchprobe — DEV-ONLY top-level switch driver for the frame probe (make
// probe-run SWITCH=1 MATCH=<id>, env SPECTRA_PROBE_SWITCH=<match id>, read by
// the backend's GET /api/probe/switch).
//
// The replay probe only measures a replay engine's frames, so a match-only
// session wrote no report. This driver runs a fixed sequence on a library
// start (#/?probe=1), with its own rAF frame sampler (it does not depend on an
// engine):
//   open      — hash → #/match/<id> at SWITCH_OPEN_AFTER_MS (the match-route
//               handshake: GET /api/probe/config arms the report sink here);
//   toLibrary — hash → #/ (leave the match view for a top-level tab);
//   toMatch   — hash → #/match/<id> (return to the match view).
// Each step runs SWITCH_SETTLE_MS (>= SWITCH_WINDOW_MS, so the window ends
// before the next switch starts). A step's window runs from its hash change
// to SWITCH_WINDOW_MS later: marks `switch.<name>.start` and `.end` are
// recorded (count-only, so they also reach summary.marks), and the frames
// whose tick falls inside the window are summarized per direction.
//
// After the last window the driver sends ONE report, reason 'exit', carrying
// the `switches` section (probereport.js). The backend quits on 'exit' when
// SPECTRA_PROBE_EXIT_AFTER is set (make's SECS), so a switch run needs no
// replay. Raw frame samples are not kept in the report, only the summaries.
//
// Disabled (no arm: the env unset, or not a probe session) = every entry point
// is a no-op.

import { frameProbe, JANK_MS } from './frameprobe.js';
import { buildProbeReport, sendProbeReport, PROBE_CONFIG_PATH } from './probereport.js';

export const SWITCH_CFG_PATH = '/api/probe/switch';
// Library start → the match view opens this long after boot.
export const SWITCH_OPEN_AFTER_MS = 2000;
// Each step holds this long before the next hash change.
export const SWITCH_SETTLE_MS = 3000;
// The measured window after each hash change (<= SWITCH_SETTLE_MS).
export const SWITCH_WINDOW_MS = 2000;
// Frame samples kept per run (a run is ~12 s at 60 Hz, ~720 samples).
export const SWITCH_SAMPLE_CAP = 4000;

// r2 — round to 0.01; non-finite stays null (the JSON stays small).
const r2 = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 100) / 100 : null);

// parseSwitchCfg — { matchId } from the backend's JSON, or null when the
// sequence is off (empty or not decimal digits).
export function parseSwitchCfg(c) {
  if (!c || typeof c !== 'object') return null;
  const id = typeof c.matchId === 'string' ? c.matchId : '';
  return /^\d+$/.test(id) ? { matchId: id } : null;
}

// switchSteps — the three hash changes, in order, for one match id.
export function switchSteps(matchId) {
  const matchHash = `#/match/${matchId}`;
  return [
    { name: 'open', hash: matchHash },
    { name: 'toLibrary', hash: '#/' },
    { name: 'toMatch', hash: matchHash },
  ];
}

// nearestRank — percentile over an ASCENDING array (the frameprobe rule).
function nearestRank(sorted, p) {
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1));
  return sorted[idx];
}

// summarizeWindow — the frame summary for the samples whose tick time t lies in
// [startMs, endMs]. Each sample is { t, ms } (t and ms in ms). jank counts
// ticks >= thresholdMs. No samples in the window → n 0 and null values.
export function summarizeWindow(samples, startMs, endMs, thresholdMs = JANK_MS) {
  const ms = [];
  let jank = 0;
  for (const s of samples) {
    if (!(s.t >= startMs && s.t <= endMs)) continue;
    ms.push(s.ms);
    if (s.ms >= thresholdMs) jank++;
  }
  if (ms.length === 0) return { n: 0, medianMs: null, p95Ms: null, maxMs: null, jank: 0 };
  ms.sort((a, b) => a - b);
  return {
    n: ms.length,
    medianMs: r2(nearestRank(ms, 50)),
    p95Ms: r2(nearestRank(ms, 95)),
    maxMs: r2(ms[ms.length - 1]),
    jank,
  };
}

// buildSwitchSection — the report's `switches` value from the finished steps
// (each { name, startMs, endMs }) and the frame samples.
export function buildSwitchSection(steps, samples) {
  return steps.map((s) => ({
    name: s.name,
    startMs: r2(s.startMs),
    endMs: r2(s.endMs),
    durationMs: r2(s.endMs - s.startMs),
    frames: summarizeWindow(samples, s.startMs, s.endMs),
  }));
}

// createSwitchProbe — the driver. Every collaborator is injectable so the
// sequence is testable without a DOM, a real router or a real frame clock.
export function createSwitchProbe({
  mark = (name) => frameProbe.mark(name),
  setHash = (h) => {
    if (typeof location !== 'undefined') location.hash = h;
  },
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (h) => clearTimeout(h),
  raf = (fn) => requestAnimationFrame(fn),
  caf = (h) => cancelAnimationFrame(h),
  now = () => performance.now(),
  fetchImpl = globalThis.fetch,
  send = (report) => sendProbeReport(report, fetchImpl),
  environment = () => ({
    userAgent: typeof navigator !== 'undefined' ? navigator.userAgent : '',
    dpr: typeof devicePixelRatio === 'number' ? devicePixelRatio : null,
  }),
  build = buildProbeReport,
} = {}) {
  let started = false;
  let matchId = '';
  let origin = 0; // now() at arm; every t below is ms since then
  let samples = [];
  let steps = []; // finished { name, startMs, endMs }
  const marks = []; // { name, t }
  const timers = [];
  let rafId = null;
  let lastTick = null;
  let running = false;

  const at = (fn, ms) => timers.push(setTimer(fn, ms));

  // The frame sampler: one sample per rAF tick, ms = gap to the previous tick.
  const onTick = (ts) => {
    if (!running) return;
    const t = ts - origin;
    if (lastTick != null && samples.length < SWITCH_SAMPLE_CAP) {
      samples.push({ t, ms: t - lastTick });
    }
    lastTick = t;
    rafId = raf(onTick);
  };

  const markAt = (name, t) => {
    marks.push({ name, t: r2(t) });
    mark(name);
  };

  // handshake — the match-route announcement: GET /api/probe/config arms the
  // backend sink (reports are refused until then). Failure is ignored.
  const handshake = () => {
    if (typeof fetchImpl !== 'function') return;
    try {
      Promise.resolve(fetchImpl(PROBE_CONFIG_PATH)).catch(() => {});
    } catch {
      // never throw from instrumentation
    }
  };

  const runStep = (i) => {
    const list = switchSteps(matchId);
    const step = list[i];
    const startMs = now() - origin;
    if (step.name === 'open') handshake();
    markAt(`switch.${step.name}.start`, startMs);
    setHash(step.hash);
    at(() => {
      const endMs = now() - origin;
      markAt(`switch.${step.name}.end`, endMs);
      steps.push({ name: step.name, startMs, endMs });
      if (i + 1 < list.length) {
        at(() => runStep(i + 1), SWITCH_SETTLE_MS - SWITCH_WINDOW_MS);
      } else {
        finish();
      }
    }, SWITCH_WINDOW_MS);
  };

  // finish — stop the sampler and send the one report ('exit': the backend quits
  // on it when a scripted exit was requested).
  const finish = () => {
    stopSampler();
    const report = build({
      reason: 'exit',
      matchId,
      sinceMs: null,
      playStarted: false,
      environment: environment(),
      switches: { steps: buildSwitchSection(steps, samples), marks: marks.slice() },
    });
    send(report);
  };

  const stopSampler = () => {
    running = false;
    if (rafId != null) caf(rafId);
    rafId = null;
  };

  return {
    // arm(c) — the backend's switch config (parseSwitchCfg input). Starts the
    // sampler and the sequence once; a null or invalid config does nothing.
    arm(c) {
      if (started) return;
      const cfg = parseSwitchCfg(c);
      if (!cfg) return;
      started = true;
      matchId = cfg.matchId;
      origin = now();
      running = true;
      rafId = raf(onTick);
      at(() => runStep(0), SWITCH_OPEN_AFTER_MS);
    },
    // stop() — cancel the timers and the sampler (no report).
    stop() {
      for (const h of timers.splice(0)) clearTimer(h);
      stopSampler();
    },
    get started() {
      return started;
    },
  };
}

// The page's one driver (App.svelte arms it from a probe session). Inert unless
// the backend's switch sequence is set.
export const switchProbe = createSwitchProbe();
