// probereport — the probe's FILE sink. The on-screen HUD is for a human;
// this module ships the same measurements as one JSON report to the backend
// (POST /api/probe/report, handled by probesink.go), which writes
// <data>/probe/latest.json and a timestamped copy, so a scripted run can be
// read from disk (`make probe-run`, see AGENTS.md "Commands").
//
// WHEN a report is sent, for an ARMED probe (frameProbe.armed, set by
// App.svelte when ?probe=1 latches) and only from a replay that is open:
//   '10s' / '30s' — 10 s and 30 s after play start;
//   'exit'        — at SPECTRA_PROBE_EXIT_AFTER seconds after play start,
//                   when the backend asked for it (GET /api/probe/config);
//                   the backend quits on this one;
//   'close'       — replay teardown / unmount;
//   'unload'      — beforeunload (best effort: keepalive fetch).
// Disabled or not armed: every function here is a no-op (no fetch, no
// timer, no listener).
//
// REPORT SHAPE (top-level keys):
//   schema (1), reason, matchId (string), sinceMs (ms since play start at
//   send, null before play), playStarted (bool), environment
//   { userAgent, dpr, canvas {w,h}, soundBankWarmAtOpen, soundBankAtOpen,
//     soundBank (progress() at send) },
//   summary   — frameProbe.summarize(): draws, frames, gaps, longtasks,
//               raster, phases (per-bucket), marks (suspect marks),
//   timeline  — { cap, dropped, markOverflow, frames: [{t, ms, draw, marks,
//               skip?}] }  (frameprobe.js TIMELINE),
//   markEvents — { cap, dropped, events: [{t, name, ms}] }.

import { frameProbe } from './frameprobe.js';

export const PROBE_REPORT_PATH = '/api/probe/report';
export const PROBE_CONFIG_PATH = '/api/probe/config';
// Scheduled report times after play start, in seconds.
export const PROBE_REPORT_TIMES_S = [10, 30];
// A play that has not started this long after the engine is ready (autoplay
// held, sound gate, window inactive) starts the clock anyway: the report is
// still written, with playStarted false.
export const PROBE_CLOCK_FALLBACK_MS = 5000;
// fetch(keepalive) refuses bodies over 64 KiB (the engine rejects the promise,
// silently, so the report never arrives). Larger reports go without keepalive.
export const PROBE_KEEPALIVE_MAX_BYTES = 60000;

const NOOP = Object.freeze({ stop() {} });

// r2 — round a number to 0.01 (keeps the JSON small); null/undefined stay null.
const r2 = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 100) / 100 : null);

// buildProbeReport — the pure report object (no clock reads except through
// the injected probe). Exported for tests.
export function buildProbeReport({
  reason,
  matchId,
  sinceMs,
  playStarted,
  environment,
  probe = frameProbe,
}) {
  const snap = probe.timelineSnapshot();
  return {
    schema: 1,
    reason: String(reason),
    matchId: matchId == null ? '' : String(matchId),
    sinceMs: r2(sinceMs),
    playStarted: playStarted === true,
    environment: environment ?? {},
    summary: probe.summarize(),
    timeline: {
      cap: snap.cap,
      dropped: snap.dropped,
      markOverflow: snap.markOverflow,
      frames: snap.frames.map((e) => {
        const out = { t: r2(e.t), ms: r2(e.ms), draw: r2(e.draw), marks: e.marks.map((m) => ({ name: m.name, ms: r2(m.ms) })) };
        if (e.skip) out.skip = e.skip;
        return out;
      }),
    },
    markEvents: {
      cap: snap.markEvents.cap,
      dropped: snap.markEvents.dropped,
      events: snap.markEvents.events.map((ev) => ({ t: r2(ev.t), name: ev.name, ms: r2(ev.ms) })),
    },
  };
}

// sendProbeReport — POST the report. keepalive lets a beforeunload send
// outlive the page where the engine allows it. Never throws: a failed
// send (no fetch, no backend route, the harness) is silently dropped.
export function sendProbeReport(report, fetchImpl = globalThis.fetch) {
  if (typeof fetchImpl !== 'function') return Promise.resolve(null);
  let body;
  try {
    body = JSON.stringify(report);
  } catch {
    return Promise.resolve(null);
  }
  try {
    return Promise.resolve(
      fetchImpl(PROBE_REPORT_PATH, {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body,
        keepalive: body.length <= PROBE_KEEPALIVE_MAX_BYTES,
      }),
    ).catch(() => null);
  } catch {
    return Promise.resolve(null);
  }
}

// startProbeReport — arm the reporter for one replay engine. Returns
// { stop(reason = 'close') }: stop sends the final report and removes the
// timers and the beforeunload listener. Returns the no-op object when the
// probe is off or not armed.
export function startProbeReport({
  engine,
  matchId,
  environment = () => ({}),
  probe = frameProbe,
  fetchImpl = globalThis.fetch,
  win = globalThis,
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (h) => clearTimeout(h),
  now = () => performance.now(),
} = {}) {
  if (!probe || !probe.armed || !probe.enabled || !engine) return NOOP;

  let playAt = null; // clock origin: the first play, or the fallback (engine ready)
  let playStarted = false; // true once the engine was seen playing
  let exitSec = 0; // from the backend's config; 0 = no exit requested
  let stopped = false;
  const timers = [];
  let offChange = null;

  const emit = (reason) => {
    const report = buildProbeReport({
      reason,
      matchId,
      sinceMs: playAt == null ? null : now() - playAt,
      playStarted,
      environment: environment(),
      probe,
    });
    sendProbeReport(report, fetchImpl);
  };

  const schedule = (sec, reason) => {
    timers.push(setTimer(() => emit(reason), sec * 1000));
  };
  const scheduleExit = () => {
    if (playAt != null && exitSec > 0) schedule(exitSec, 'exit');
  };
  let fallbackTimer = null;
  const startClock = () => {
    if (playAt != null) return;
    playAt = now();
    if (fallbackTimer) clearTimer(fallbackTimer);
    for (const s of PROBE_REPORT_TIMES_S) schedule(s, `${s}s`);
    scheduleExit();
  };

  const onUnload = () => emit('unload');

  // Config first (the backend arms its exit backstop on this GET, and
  // accepts reports only after it). Failure = no exit, reports still go.
  if (typeof fetchImpl === 'function') {
    Promise.resolve(fetchImpl(PROBE_CONFIG_PATH))
      .then((r) => (r && r.ok ? r.json() : null))
      .then((c) => {
        if (stopped || !c) return;
        const n = Number(c.exitAfterSec);
        if (Number.isFinite(n) && n > 0) {
          exitSec = n;
          scheduleExit();
        }
      })
      .catch(() => {});
  }

  offChange = engine.onChange((st) => {
    if (stopped || !st || !st.playing || playStarted) return;
    playStarted = true;
    startClock();
  });
  // Fallback: play never observed → the clock starts from engine-ready.
  fallbackTimer = setTimer(() => {
    if (!stopped) startClock();
  }, PROBE_CLOCK_FALLBACK_MS);
  timers.push(fallbackTimer);
  if (win && typeof win.addEventListener === 'function') {
    win.addEventListener('beforeunload', onUnload);
  }

  return {
    stop(reason = 'close') {
      if (stopped) return;
      stopped = true;
      for (const h of timers) clearTimer(h);
      timers.length = 0;
      if (offChange) offChange();
      if (win && typeof win.removeEventListener === 'function') {
        win.removeEventListener('beforeunload', onUnload);
      }
      emit(reason);
    },
  };
}
