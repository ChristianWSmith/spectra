// exportSettings — the pure, DOM-free settings model for "Export video".
//
// One field per replay option. The export dialog edits this object and hands
// it to the export driver on Start. Export settings are NEVER read from the
// live replay view: every value starts from defaultExportSettings(), and the
// only context it takes is the match's rounds (the dialog offers them as the
// interval choices and the default is the whole match).
//
// Shape (every field is plain JSON):
//   resolution   '720p' | '1080p'
//   fps          30 | 60
//   interval     { startRound, endRound } round numbers, inclusive. The
//                export host converts them to game ticks (roundIntervalTicks).
//   speed        one of EXPORT_SPEEDS (the replay's SPEEDS ladder)
//   skipFreeze   boolean (default on; the export's own setting)
//   camera       { mode: 'smart' | 'free' | 'follow', followSlot: int | null }
//   overlays     { score, feed, chat, trails }  booleans (EXPORT_OVERLAY_TOKENS)
//   playerCards  boolean (theater-mode style card columns)
//   volume       { voice, guns, utility, c4, announcer, footsteps, drops }
//                numbers 0..1 (the replay's fader scale)
//   muted        { voice, guns, utility, c4, announcer, footsteps, drops }
//                booleans (the replay's bottom-bar mutes)
//   spatialAudio 'off' | 'attenuated' (the replay's spatial mode)
//
// Errors: validateExportSettings returns a list of { field, code } objects
// (empty when valid). It never throws and never returns display text; the
// dialog maps codes to catalog strings.

import { parseUiLayers } from './uilayers.js';
import { isCounted, roundPlayRange } from '../rounds.js';
import { LAST_TICK } from '../nav.js';

export const EXPORT_RESOLUTIONS = Object.freeze({
  '720p': Object.freeze({ width: 1280, height: 720 }),
  '1080p': Object.freeze({ width: 1920, height: 1080 }),
});
export const EXPORT_FPS = Object.freeze([30, 60]);
// The replay's transport ladder (engine.js SPEEDS). Pinned equal in the test.
export const EXPORT_SPEEDS = Object.freeze([0.25, 0.5, 1, 2, 4, 8]);
// The overlay layers the export draws. The replay's control status rows (the
// 'ctrl' token) are not drawn by the export, so they have no export setting.
export const EXPORT_OVERLAY_TOKENS = Object.freeze(['score', 'feed', 'chat', 'trails']);
export const EXPORT_CAMERA_MODES = Object.freeze(['smart', 'free', 'follow']);
export const EXPORT_SPATIAL_MODES = Object.freeze(['off', 'attenuated']);
// The replay's audio buckets, in the volume popover's order. Defaults mirror
// sfx.js AUDIO_VOL_DEFAULT (0.8), FOOTSTEPS_VOL_DEFAULT (0.8) and MUTE_DEFAULTS
// (footsteps and drops start muted); the test pins them against sfx.js.
export const EXPORT_AUDIO_BUCKETS = Object.freeze([
  'voice',
  'guns',
  'utility',
  'c4',
  'announcer',
  'footsteps',
  'drops',
]);
export const EXPORT_VOLUME_DEFAULT = 0.8;
const MUTE_DEFAULT_BY_BUCKET = Object.freeze({
  voice: false,
  guns: false,
  utility: false,
  c4: false,
  announcer: false,
  footsteps: true,
  drops: true,
});

// Player slots are 0..9 (ten players in a match).
const MAX_FOLLOW_SLOT = 9;

// Overlay defaults: the replay's fresh-profile layers (score and feed on,
// chat and trails off), read through the same decoder the view uses.
function defaultOverlays() {
  const hud = parseUiLayers(null);
  return {
    score: hud.hud.score,
    feed: hud.hud.feed,
    chat: hud.hud.chat,
    trails: hud.trails,
  };
}

// exportRoundNumbers(rounds) → the counted round numbers, ascending. The
// interval can only name these (knife and warmup rows are not counted play).
export function exportRoundNumbers(rounds) {
  const nums = new Set();
  for (const r of rounds || []) {
    if (isCounted(r) && Number.isInteger(r.number)) nums.add(r.number);
  }
  return [...nums].sort((a, b) => a - b);
}

// roundIntervalTicks(rounds, { startRound, endRound }, lastTick) → { startTick,
// endTick } | null. The export's tick span for a round range, reusing the
// "play this round" bounds (rounds.js roundPlayRange): the start round's first
// tick up to the tick before the next round starts, so the end is exclusive
// and equals the next round's start. The last round runs to the demo's last
// tick (lastTick, inclusive). Null when a round is unknown or the range is
// backwards: the caller never guesses a span.
export function roundIntervalTicks(rounds, { startRound, endRound }, lastTick) {
  if (!Number.isInteger(startRound) || !Number.isInteger(endRound) || endRound < startRound) return null;
  const from = roundPlayRange(rounds, startRound);
  const to = roundPlayRange(rounds, endRound);
  if (!from || !to) return null;
  const endTick = to.to === LAST_TICK ? lastTick + 1 : to.to + 1;
  if (!Number.isFinite(endTick) || endTick <= from.from) return null;
  return { startTick: from.from, endTick };
}

// defaultExportSettings({ rounds }) — a fresh settings object. The interval is
// the whole match: the first to the last counted round. With no counted rounds
// it is unset (the dialog asks for both, and validation rejects the export).
export function defaultExportSettings({ rounds = null } = {}) {
  const nums = exportRoundNumbers(rounds);
  const volume = {};
  const muted = {};
  for (const b of EXPORT_AUDIO_BUCKETS) {
    volume[b] = EXPORT_VOLUME_DEFAULT;
    muted[b] = MUTE_DEFAULT_BY_BUCKET[b];
  }
  return {
    resolution: '1080p',
    fps: 30,
    interval: nums.length
      ? { startRound: nums[0], endRound: nums[nums.length - 1] }
      : { startRound: null, endRound: null },
    speed: 1,
    skipFreeze: true,
    camera: { mode: 'smart', followSlot: null },
    overlays: defaultOverlays(),
    playerCards: true,
    volume,
    muted,
    spatialAudio: 'attenuated',
  };
}

// The replay option each export field mirrors. The test walks this table:
// every path must exist in defaultExportSettings(), so a replay option cannot
// lose its export setting silently.
export const REPLAY_OPTION_FIELDS = Object.freeze([
  { option: 'camera mode', path: 'camera.mode' },
  { option: 'follow player', path: 'camera.followSlot' },
  { option: 'playback speed', path: 'speed' },
  { option: 'loop range / interval', path: 'interval' },
  { option: 'skip freeze', path: 'skipFreeze' },
  { option: 'player cards (theater style)', path: 'playerCards' },
  { option: 'spatial audio', path: 'spatialAudio' },
  ...EXPORT_OVERLAY_TOKENS.map((t) => ({ option: `overlay: ${t}`, path: `overlays.${t}` })),
  ...EXPORT_AUDIO_BUCKETS.map((b) => ({ option: `volume: ${b}`, path: `volume.${b}` })),
  ...EXPORT_AUDIO_BUCKETS.map((b) => ({ option: `mute: ${b}`, path: `muted.${b}` })),
]);

const isInt = (v) => typeof v === 'number' && Number.isInteger(v);
const isBool = (v) => typeof v === 'boolean';
const isUnit = (v) => typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 1;

// validateExportSettings(s, { rounds }) → [{ field, code }]. Codes: 'invalid'
// (wrong value), 'missing' (a required value is unset), 'order' (end round
// before start round), 'range' (a round that is not in the match, checked when
// rounds is given). Empty array means valid.
export function validateExportSettings(s, { rounds = null } = {}) {
  const errors = [];
  const bad = (field, code = 'invalid') => errors.push({ field, code });
  if (!s || typeof s !== 'object') return [{ field: 'settings', code: 'invalid' }];

  if (!Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, s.resolution)) bad('resolution');
  if (!EXPORT_FPS.includes(s.fps)) bad('fps');
  if (!EXPORT_SPEEDS.includes(s.speed)) bad('speed');
  if (!isBool(s.skipFreeze)) bad('skipFreeze');
  if (!isBool(s.playerCards)) bad('playerCards');
  if (!EXPORT_SPATIAL_MODES.includes(s.spatialAudio)) bad('spatialAudio');

  const iv = s.interval;
  if (!iv || typeof iv !== 'object') bad('interval', 'missing');
  else if (iv.startRound == null || iv.endRound == null) bad('interval', 'missing');
  else if (!isInt(iv.startRound) || !isInt(iv.endRound)) bad('interval');
  else if (iv.endRound < iv.startRound) bad('interval', 'order');
  else if (rounds) {
    const inMatch = exportRoundNumbers(rounds);
    if (!inMatch.includes(iv.startRound) || !inMatch.includes(iv.endRound)) bad('interval', 'range');
  }

  const cam = s.camera;
  if (!cam || !EXPORT_CAMERA_MODES.includes(cam.mode)) bad('camera.mode');
  else if (cam.mode === 'follow') {
    if (cam.followSlot == null) bad('camera.followSlot', 'missing');
    else if (!isInt(cam.followSlot) || cam.followSlot < 0 || cam.followSlot > MAX_FOLLOW_SLOT)
      bad('camera.followSlot', 'range');
  } else if (cam.followSlot != null && (!isInt(cam.followSlot) || cam.followSlot < 0 || cam.followSlot > MAX_FOLLOW_SLOT)) {
    bad('camera.followSlot', 'range');
  }

  for (const t of EXPORT_OVERLAY_TOKENS) {
    if (!s.overlays || !isBool(s.overlays[t])) bad(`overlays.${t}`);
  }
  for (const b of EXPORT_AUDIO_BUCKETS) {
    if (!s.volume || !isUnit(s.volume[b])) bad(`volume.${b}`, 'range');
    if (!s.muted || !isBool(s.muted[b])) bad(`muted.${b}`);
  }
  return errors;
}

// serializeExportSettings(s) → a JSON-safe deep copy in canonical field order.
// Does not validate: the caller validates before exporting.
export function serializeExportSettings(s) {
  return JSON.parse(
    JSON.stringify({
      resolution: s.resolution,
      fps: s.fps,
      interval: { startRound: s.interval.startRound, endRound: s.interval.endRound },
      speed: s.speed,
      skipFreeze: s.skipFreeze,
      camera: { mode: s.camera.mode, followSlot: s.camera.followSlot },
      overlays: Object.fromEntries(EXPORT_OVERLAY_TOKENS.map((t) => [t, s.overlays[t]])),
      playerCards: s.playerCards,
      volume: Object.fromEntries(EXPORT_AUDIO_BUCKETS.map((b) => [b, s.volume[b]])),
      muted: Object.fromEntries(EXPORT_AUDIO_BUCKETS.map((b) => [b, s.muted[b]])),
      spatialAudio: s.spatialAudio,
    }),
  );
}

// parseExportSettings(raw, fallback) → a settings object. Each field is taken
// from raw when it has a valid value, else from fallback (default:
// defaultExportSettings()). Unknown keys are dropped. Never throws.
export function parseExportSettings(raw, fallback = defaultExportSettings()) {
  const r = raw && typeof raw === 'object' ? raw : {};
  const f = fallback;
  const pickOf = (v, ok, d) => (ok(v) ? v : d);
  const obj = (v) => (v && typeof v === 'object' ? v : {});
  const iv = obj(r.interval);
  const cam = obj(r.camera);
  const ov = obj(r.overlays);
  const vol = obj(r.volume);
  const mut = obj(r.muted);
  const slotOk = (v) => v === null || (isInt(v) && v >= 0 && v <= MAX_FOLLOW_SLOT);
  const out = {
    resolution: pickOf(r.resolution, (v) => Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, v), f.resolution),
    fps: pickOf(r.fps, (v) => EXPORT_FPS.includes(v), f.fps),
    interval: {
      startRound: pickOf(iv.startRound, (v) => v === null || isInt(v), f.interval.startRound),
      endRound: pickOf(iv.endRound, (v) => v === null || isInt(v), f.interval.endRound),
    },
    speed: pickOf(r.speed, (v) => EXPORT_SPEEDS.includes(v), f.speed),
    skipFreeze: pickOf(r.skipFreeze, isBool, f.skipFreeze),
    camera: {
      mode: pickOf(cam.mode, (v) => EXPORT_CAMERA_MODES.includes(v), f.camera.mode),
      followSlot: pickOf(cam.followSlot, slotOk, f.camera.followSlot),
    },
    overlays: {},
    playerCards: pickOf(r.playerCards, isBool, f.playerCards),
    volume: {},
    muted: {},
    spatialAudio: pickOf(r.spatialAudio, (v) => EXPORT_SPATIAL_MODES.includes(v), f.spatialAudio),
  };
  for (const t of EXPORT_OVERLAY_TOKENS) out.overlays[t] = pickOf(ov[t], isBool, f.overlays[t]);
  for (const b of EXPORT_AUDIO_BUCKETS) {
    out.volume[b] = pickOf(vol[b], isUnit, f.volume[b]);
    out.muted[b] = pickOf(mut[b], isBool, f.muted[b]);
  }
  return out;
}

// exportPixelSize(s) — the output frame size for a settings object.
export function exportPixelSize(s) {
  return EXPORT_RESOLUTIONS[s.resolution];
}
