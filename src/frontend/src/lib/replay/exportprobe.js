// exportprobe — DEV-ONLY unattended export (make probe-export MATCH=<id> PROBE=<json>).
// The probe input is a JSON object (a file, or inline text starting with "{")
// read by the Go sink (probesink.go, GET /api/probe/export). The replay view
// starts ONE export of that match with no save dialog (chooseDest returns the
// probe's dest) and posts the outcome back (POST /api/probe/export-result).
//
// Shape (every key optional except matchId and dest):
//   {
//     "matchId": "123",               digits; the export starts only on this replay
//     "dest": "/abs/out.webm",        absolute path ending .webm (relative is refused)
//     "startTick": 40000,             game tick; default: the first tick of settings.interval's start round
//     "endTick": 40640,               game tick, exclusive; default: startTick + secs
//     "secs": 10,                     span length in game seconds (tickRate ticks/s)
//     "settings": { ... },            partial export settings (exportSettings.js shape); unset fields take the defaults
//     "knobs": {                      export-only lever knobs; each defaults OFF
//       "backdrop": false,            opaque #0a0d12 under the radar (the stage colour)
//       "edgeInset": 0.003,           the radar edge trim (EXPORT_RADAR_EDGE_INSET); 0 = no trim
//       "roundRect": true,            false: unrounded device edges for each radar panel
//       "resample": null              "high": force high-quality resampling in drawRadar
//     }
//   }
//
// Without a probe (the production path) nothing here runs: every knob maps to
// no renderer option, and the export's span and settings are the round interval.
import { parseExportSettings, defaultExportSettings, roundIntervalTicks } from './exportSettings.js';

export const EXPORT_PROBE_CFG_PATH = '/api/probe/export';
export const EXPORT_PROBE_RESULT_PATH = '/api/probe/export-result';
// The stage background drawGrid paints (renderer.js), the colour the backdrop knob uses.
export const EXPORT_BACKDROP_COLOR = '#0a0d12';
export const EXPORT_PROBE_KNOB_DEFAULTS = Object.freeze({ backdrop: false, edgeInset: null, roundRect: true, resample: null });

const TOP_KEYS = ['matchId', 'dest', 'startTick', 'endTick', 'secs', 'settings', 'knobs'];
const KNOB_KEYS = Object.keys(EXPORT_PROBE_KNOB_DEFAULTS);
const MAX_SECS = 600;

// parseExportKnobs(raw) → { ok, knobs, error }. Absent knobs keep their
// defaults (all off); an unknown key or a bad value is an error, never ignored.
export function parseExportKnobs(raw) {
  if (raw === undefined || raw === null) return { ok: true, knobs: { ...EXPORT_PROBE_KNOB_DEFAULTS } };
  if (typeof raw !== 'object' || Array.isArray(raw)) return { ok: false, error: 'knobs: not an object' };
  for (const k of Object.keys(raw)) {
    if (!KNOB_KEYS.includes(k)) return { ok: false, error: `knobs.${k}: unknown knob` };
  }
  const knobs = { ...EXPORT_PROBE_KNOB_DEFAULTS };
  if (raw.backdrop !== undefined) {
    if (typeof raw.backdrop !== 'boolean') return { ok: false, error: 'knobs.backdrop: not a boolean' };
    knobs.backdrop = raw.backdrop;
  }
  if (raw.edgeInset !== undefined && raw.edgeInset !== null) {
    const v = raw.edgeInset;
    if (typeof v !== 'number' || !Number.isFinite(v) || v < 0 || v > 0.45) {
      return { ok: false, error: 'knobs.edgeInset: not a number in 0..0.45' };
    }
    knobs.edgeInset = v;
  }
  if (raw.roundRect !== undefined) {
    if (typeof raw.roundRect !== 'boolean') return { ok: false, error: 'knobs.roundRect: not a boolean' };
    knobs.roundRect = raw.roundRect;
  }
  if (raw.resample !== undefined && raw.resample !== null) {
    if (raw.resample !== 'high') return { ok: false, error: 'knobs.resample: only "high"' };
    knobs.resample = 'high';
  }
  return { ok: true, knobs };
}

// parseExportProbe(raw) → { ok, probe, error }. raw is the decoded JSON value.
// Refuses: a non-object, a missing or non-digit matchId, a missing dest, a
// relative dest or one not ending .webm, unknown keys, a bad tick/secs value,
// and bad knobs. Never throws.
export function parseExportProbe(raw) {
  const fail = (error) => ({ ok: false, probe: null, error });
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return fail('probe: not a JSON object');
  for (const k of Object.keys(raw)) if (!TOP_KEYS.includes(k)) return fail(`probe: unknown key ${k}`);
  const matchId = raw.matchId == null ? '' : String(raw.matchId);
  if (!/^[0-9]{1,20}$/.test(matchId)) return fail('probe: matchId must be a match id (digits)');
  if (typeof raw.dest !== 'string' || raw.dest === '') return fail('probe: dest is missing');
  if (raw.dest.includes('\0')) return fail('probe: dest has a NUL byte');
  if (!(raw.dest.startsWith('/') || /^[A-Za-z]:[\\/]/.test(raw.dest))) return fail('probe: dest must be an absolute path');
  if (!raw.dest.toLowerCase().endsWith('.webm')) return fail('probe: dest must end in .webm');
  const probe = { matchId, dest: raw.dest, startTick: null, endTick: null, secs: null, settings: {}, knobs: null };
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
  const k = parseExportKnobs(raw.knobs);
  if (!k.ok) return fail(`probe: ${k.error}`);
  probe.knobs = k.knobs;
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

// exportRendererKnobOptions(knobs) → the renderer options the knobs turn on.
// Knobs at their defaults add NOTHING, so the export renderer options are the
// same object as without a probe.
export function exportRendererKnobOptions(knobs) {
  const out = {};
  if (!knobs) return out;
  if (knobs.backdrop === true) out.radarBackdrop = EXPORT_BACKDROP_COLOR;
  if (typeof knobs.edgeInset === 'number') out.radarEdgeInset = knobs.edgeInset;
  if (knobs.roundRect === false) out.radarRound = false;
  if (knobs.resample === 'high') out.radarResample = 'high';
  return out;
}
