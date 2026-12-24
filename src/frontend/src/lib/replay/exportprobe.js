// exportprobe — DEV-ONLY unattended export (make probe-export MATCH=<id> PROBE=<json>).
// The probe input is a JSON object (a file, or inline text starting with "{")
// read by the Go sink (probesink.go, GET /api/probe/export). The replay view
// starts ONE export of that match with no save dialog (chooseDest returns the
// probe's dest) and posts the outcome back (POST /api/probe/export-result).
//
// Shape (every key optional except matchId and dest):
//   {
//     "matchId": "123",               digits; the export starts only on this replay
//     "dest": "/abs/out.mp4",         absolute path ending .mp4 (relative is refused)
//     "startTick": 40000,             game tick; default: the first tick of settings.interval's start round
//     "endTick": 40640,               game tick, exclusive; default: startTick + secs
//     "secs": 10,                     span length in game seconds (tickRate ticks/s)
//     "settings": { ... }             partial export settings (exportSettings.js shape); unset fields take the defaults
//     "pauseReplay": true             optional, default false: the on-screen replay is paused (as pressing
//                                     pause) before the export starts and held paused until it finishes,
//                                     so the replay's playback does not compete with the export
//     "window": true                  optional, default false: the export runs in the export window
//                                     (the production two-window path, exportwindow.js) instead of
//                                     this window. The explicit switch the probe uses; the user path
//                                     chooses the window with its Export action.
//     "cancelAfterFrames": 300        optional: cancel the export once it has rendered this many
//                                     frames (the probe's cancel check). Requires a dest that is
//                                     never written past the cancel: the temp file is removed.
//   }
//
// There are no lever knobs: the export's radar options are fixed (exportHost.js
// exportRadarOptions), so the probe only chooses the match, span and settings.
// Without a probe (the production path) nothing here runs.
import { parseExportSettings, defaultExportSettings, roundIntervalTicks } from './exportSettings.js';

const TOP_KEYS = ['matchId', 'dest', 'startTick', 'endTick', 'secs', 'settings', 'pauseReplay', 'window', 'cancelAfterFrames'];
const MAX_SECS = 600;

// parseExportProbe(raw) → { ok, probe, error }. raw is the decoded JSON value.
// Refuses: a non-object, a missing or non-digit matchId, a missing dest, a
// relative dest or one not ending .mp4, unknown keys (including the retired
// knobs key), a bad tick/secs value. Never throws.
export function parseExportProbe(raw) {
  const fail = (error) => ({ ok: false, probe: null, error });
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return fail('probe: not a JSON object');
  for (const k of Object.keys(raw)) if (!TOP_KEYS.includes(k)) return fail(`probe: unknown key ${k}`);
  const matchId = raw.matchId == null ? '' : String(raw.matchId);
  if (!/^[0-9]{1,20}$/.test(matchId)) return fail('probe: matchId must be a match id (digits)');
  if (typeof raw.dest !== 'string' || raw.dest === '') return fail('probe: dest is missing');
  if (raw.dest.includes('\0')) return fail('probe: dest has a NUL byte');
  if (!(raw.dest.startsWith('/') || /^[A-Za-z]:[\\/]/.test(raw.dest))) return fail('probe: dest must be an absolute path');
  if (!/\.mp4$/i.test(raw.dest)) return fail('probe: dest must end in .mp4');
  const probe = {
    matchId,
    dest: raw.dest,
    startTick: null,
    endTick: null,
    secs: null,
    settings: {},
    pauseReplay: false,
    window: false,
    cancelAfterFrames: null,
  };
  for (const key of ['startTick', 'endTick']) {
    if (raw[key] !== undefined) {
      if (!Number.isInteger(raw[key]) || raw[key] < 0) return fail(`probe: ${key} must be a non-negative integer`);
      probe[key] = raw[key];
    }
  }
  if (probe.startTick !== null && probe.endTick !== null && probe.endTick <= probe.startTick) {
    return fail('probe: endTick must be after startTick');
  }
  if (raw.secs !== undefined) {
    if (typeof raw.secs !== 'number' || !Number.isFinite(raw.secs) || raw.secs <= 0 || raw.secs > MAX_SECS) {
      return fail(`probe: secs must be a number in (0, ${MAX_SECS}]`);
    }
    probe.secs = raw.secs;
  }
  if (raw.settings !== undefined) {
    if (!raw.settings || typeof raw.settings !== 'object' || Array.isArray(raw.settings)) return fail('probe: settings is not an object');
    probe.settings = raw.settings;
  }
  if (raw.pauseReplay !== undefined) {
    if (typeof raw.pauseReplay !== 'boolean') return fail('probe: pauseReplay must be true or false');
    probe.pauseReplay = raw.pauseReplay;
  }
  if (raw.window !== undefined) {
    if (typeof raw.window !== 'boolean') return fail('probe: window must be true or false');
    probe.window = raw.window;
  }
  if (raw.cancelAfterFrames !== undefined) {
    if (!Number.isInteger(raw.cancelAfterFrames) || raw.cancelAfterFrames <= 0) {
      return fail('probe: cancelAfterFrames must be a positive integer');
    }
    probe.cancelAfterFrames = raw.cancelAfterFrames;
  }
  return { ok: true, probe, error: '' };
}

// parseExportProbeText(text) → parseExportProbe of the JSON text. Bad JSON is an error.
export function parseExportProbeText(text) {
  let raw;
  try {
    raw = JSON.parse(String(text));
  } catch {
    return { ok: false, probe: null, error: 'probe: not JSON' };
  }
  return parseExportProbe(raw);
}

// probeExportSettings(probe, { rounds, players }) → the export settings: the
// probe's partial settings over the defaults (the dialog's defaults).
export function probeExportSettings(probe, { rounds = null, players = [] } = {}) {
  return parseExportSettings(probe.settings || {}, defaultExportSettings({ rounds, players }));
}

// probeExportSpan(probe, settings, { rounds, tickRate, lastTick }) → { startTick, endTick } | null.
// The export's tick span: the probe's startTick/endTick, or startTick + secs,
// else the round interval (roundIntervalTicks). endTick is clamped to the demo's end.
export function probeExportSpan(probe, settings, { rounds, tickRate, lastTick }) {
  const base = roundIntervalTicks(rounds, settings.interval, lastTick);
  let startTick = probe.startTick ?? (base ? base.startTick : null);
  if (startTick == null) return null;
  let endTick = probe.endTick;
  if (endTick == null && probe.secs != null) {
    if (!(tickRate > 0)) return null;
    endTick = startTick + Math.round(probe.secs * tickRate);
  }
  if (endTick == null) endTick = base ? base.endTick : null;
  if (endTick == null || !Number.isFinite(lastTick)) return null;
  endTick = Math.min(endTick, lastTick + 1);
  if (endTick <= startTick) return null;
  return { startTick, endTick };
}
