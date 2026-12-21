// closereopenprobe — DEV-ONLY close-and-reopen driver for the frame probe
// (make probe-run CLOSE_REOPEN=<closeSec>,<reopenSec>, env
// SPECTRA_PROBE_CLOSE_REOPEN, read by the backend's GET /api/probe/cycle).
//
// It reproduces "close a demo while it plays, then open it again": C seconds
// after the FIRST play start it CLOSES the replay (the app's closeReplay
// teardown, passed in by App.svelte as arm's hooks.close: the same path as the
// topbar Close and the dock X; a plain navigation would only minimize it into
// the keep-alive dock), and R seconds after play start it navigates back to
// the replay hash, which mounts a fresh engine. Only the first play arms the
// schedule; the reopened replay plays on its own.
//
// Marks (frameProbe.mark, count-only, so they reach summary.marks):
//   before close: cycle.close, cycle.pre.<voice|sfx>.<on|off>,
//                 cycle.pre.ctx-<voice|sfx>.<AudioContext state|none>
//   after close (sampled 500 ms later, on the library page): the same names
//                 with cycle.post. — the probe is reset by the reopened
//                 replay's open, so these marks are queued and flushed by
//                 onReplayOpen() right after that reset.
//   at reopen:    cycle.reopen (queued, flushed the same way).
//
// The audio source is registered by the replay view (setAudioSource) and
// returns the live engines; the AudioContext objects are held here so their
// state can still be read after the engines' destroy() closed them.
//
// Disabled (no arm, not a probe) = every entry point is a no-op.

import { frameProbe } from './frameprobe.js';

export const CLOSE_REOPEN_CFG_PATH = '/api/probe/cycle';
export const CLOSE_REOPEN_RETURN_HASH = '#/';
// How long after the close navigation the post-close audio state is read.
export const CLOSE_REOPEN_SETTLE_MS = 500;

// parseCloseReopen — { closeAfterSec, reopenAfterSec } from the backend's
// JSON, or null when the schedule is off or invalid (0 < close < reopen).
export function parseCloseReopen(c) {
  if (!c || typeof c !== 'object') return null;
  const close = Number(c.closeAfterSec);
  const reopen = Number(c.reopenAfterSec);
  if (!Number.isFinite(close) || !Number.isFinite(reopen)) return null;
  if (close <= 0 || reopen <= close) return null;
  return { closeAfterSec: close, reopenAfterSec: reopen };
}

// stateOf — the AudioContext state, or 'none' when the engine never made one.
const stateOf = (ctx) => (ctx && typeof ctx.state === 'string' ? ctx.state : 'none');

// createCloseReopenProbe — the driver. Every collaborator is injectable so the
// schedule is testable without a DOM or a real router.
export function createCloseReopenProbe({
  mark = (name) => frameProbe.mark(name),
  setHash = (h) => {
    if (typeof location !== 'undefined') location.hash = h;
  },
  getHash = () => (typeof location !== 'undefined' ? location.hash : ''),
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (h) => clearTimeout(h),
} = {}) {
  let cfg = null;
  let closeFn = null;
  let started = false;
  let phase = 'idle'; // idle → closed → reopened
  let replayHash = '';
  let audioSource = null;
  let held = null; // { voice: AudioContext|null, sfx: AudioContext|null }
  let queued = []; // mark names flushed at the next replay open
  const timers = [];

  const at = (fn, ms) => timers.push(setTimer(fn, ms));

  // audioMarks — the presence and AudioContext state of each engine, as mark
  // names under the given phase ('pre' or 'post').
  const audioNames = (phaseTag, voice, sfx, voiceCtx, sfxCtx) => [
    `cycle.${phaseTag}.voice.${voice ? 'on' : 'off'}`,
    `cycle.${phaseTag}.sfx.${sfx ? 'on' : 'off'}`,
    `cycle.${phaseTag}.ctx-voice.${stateOf(voiceCtx)}`,
    `cycle.${phaseTag}.ctx-sfx.${stateOf(sfxCtx)}`,
  ];

  const onClose = () => {
    const src = audioSource ? audioSource() : null;
    const voice = src && src.voice ? src.voice : null;
    const sfx = src && src.sfx ? src.sfx : null;
    const voiceCtx = voice && typeof voice.getCtx === 'function' ? voice.getCtx() : null;
    const sfxCtx = sfx && typeof sfx.getCtx === 'function' ? sfx.getCtx() : null;
    held = { voice: voiceCtx, sfx: sfxCtx };
    mark('cycle.close');
    for (const n of audioNames('pre', !!voice, !!sfx, voiceCtx, sfxCtx)) mark(n);
    phase = 'closed';
    try {
      if (closeFn) closeFn();
      else setHash(CLOSE_REOPEN_RETURN_HASH);
    } catch (err) {
      mark('cycle.closeError');
      mark(`cycle.closeError.${String(err && err.name)}`);
    }
    at(() => {
      // Read after the teardown: the held contexts are closed by now.
      queued.push(...audioNames('post', false, false, held.voice, held.sfx));
    }, CLOSE_REOPEN_SETTLE_MS);
  };

  const onReopen = () => {
    queued.push('cycle.reopen');
    setHash(replayHash);
  };

  return {
    // arm(c, hooks) — the backend's schedule (parseCloseReopen input) and
    // hooks.close(), the app's close path (App.svelte closeReplay after the
    // route moved off the replay). Without it the close only navigates back
    // to the library. Ignored once a play has started.
    arm(c, hooks = {}) {
      const parsed = parseCloseReopen(c);
      if (!parsed || started) return;
      cfg = parsed;
      closeFn = typeof hooks.close === 'function' ? hooks.close : null;
    },
    // setAudioSource(fn) — fn() → { voice, sfx } (the live engines or null).
    setAudioSource(fn) {
      audioSource = typeof fn === 'function' ? fn : null;
    },
    // onPlayStart() — called by the replay reporter when the clock starts.
    onPlayStart() {
      if (!cfg || started) return;
      started = true;
      replayHash = getHash();
      at(onClose, cfg.closeAfterSec * 1000);
      at(onReopen, cfg.reopenAfterSec * 1000);
    },
    // onReplayOpen() — called by the reporter right after a replay open's
    // probe reset: flushes the queued marks into the new session.
    onReplayOpen() {
      if (phase !== 'closed') return;
      phase = 'reopened';
      const names = queued;
      queued = [];
      for (const n of names) mark(n);
    },
    stop() {
      for (const h of timers.splice(0)) clearTimer(h);
    },
    get phase() {
      return phase;
    },
  };
}

// The page's one driver (App.svelte arms it, probereport.js and Replay.svelte
// feed it). Inert unless the schedule was armed by a probe session.
export const closeReopenProbe = createCloseReopenProbe();
