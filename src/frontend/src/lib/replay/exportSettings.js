// exportSettings — the pure, DOM-free settings model for "Export video".
//
// One field per replay option. The export dialog edits this object and hands
// it to the export driver on Start. Export settings are NEVER read from the
// live replay view: every value starts from defaultExportSettings(), and the
// only context it takes is the match's rounds (the dialog offers them as the
// interval choices and the default is the whole match) and the match's roster
// (one voice row per player).
//
// The export always renders the smart camera (there is no camera setting).
//
// Shape (every field is plain JSON):
//   container    'mp4' (the file format: H.264 + AAC, the only container)
//   resolution   'sd' | 'hd' | 'fhd' | 'qhd' | 'uhd4k' (EXPORT_RESOLUTIONS)
//   fps          30 | 60 | 90 (EXPORT_FPS)
//   bitrate      'low' | 'standard' | 'high' (the target size of the video
//                stream: bitrateFor)
//   encoderQuality 'best' | 'faster' (the encoder's latency mode, mapped to the
//                WebCodecs latencyMode by encoderLatencyMode; it does not
//                change the bitrate)
//   interval     { startRound, endRound } round numbers, inclusive. The
//                export host converts them to game ticks (roundIntervalTicks).
//   speed        one of EXPORT_SPEEDS (the replay's SPEEDS ladder)
//   skipFreeze   boolean (default off; the export's own setting)
//   overlays     { score, feed, chat, trails, drops }: the first four are
//                booleans (EXPORT_OVERLAY_TOKENS); drops is a sub-object of
//                per-kind booleans (EXPORT_DROP_KINDS), the live drop layers
//   playerCards  boolean (theater-mode style card columns)
//   visibility   { teams: { ct, t } } booleans: a hidden team's players are not
//                drawn on the map (the live view's per-team radar hide). At most
//                one team is hidden: both false is not a valid state (the parser
//                reads it as none hidden). Change it with setHiddenTeam only.
//   volume       { voice, guns, utility, c4, announcer, footsteps, drops }
//                numbers 0..1 (the replay's fader scale)
//   muted        { voice, guns, utility, c4, announcer, footsteps, drops }
//                booleans (the replay's bottom-bar mutes)
//   voice        { teams: { ct: { level, muted }, t: { level, muted } },
//                  players: { [steamId]: { level, muted } } }
//                per-team and per-player voice, levels 0..1, default 0.8 and
//                unmuted. They scale the voice bucket (see exportHost.js).
//   spatialAudio 'off' | 'attenuated' (the replay's spatial mode)
//   notes        { include, seconds }: include is whether each note is shown as a paused
//                callout (its text, marks and images) at its moment; seconds is the one
//                display duration every note gets (EXPORT_NOTE_SECONDS).
//   (no quality field: the radar backdrop and the map edge trim are fixed in the
//   export, like the smart camera. A saved settings object that still carries a
//   quality key loads and ignores it.)
//
// Errors: validateExportSettings returns a list of { field, code } objects
// (empty when valid). It never throws and never returns display text; the
// dialog maps codes to catalog strings.

import { parseUiLayers } from './uilayers.js';
import { roundPlayRange } from '../rounds.js';
import { defaultVideoBitrate, VIDEO_BITRATE_FLOOR } from './exportSink.mp4.js';
import { buildExportPlan, noteHoldFrames } from './exportPlan.js';

// The resolution choices, in the order the selector shows them. The key is the
// stored value; the label (strings/export.js) is what the user reads. An unknown
// stored value fails validation and loads as the default (fhd).
export const EXPORT_RESOLUTIONS = Object.freeze({
  sd: Object.freeze({ width: 720, height: 480 }),
  hd: Object.freeze({ width: 1280, height: 720 }),
  fhd: Object.freeze({ width: 1920, height: 1080 }),
  qhd: Object.freeze({ width: 2560, height: 1440 }),
  uhd4k: Object.freeze({ width: 3840, height: 2160 }),
});
export const EXPORT_RESOLUTION_DEFAULT = 'fhd';
// The string key of each resolution's label in strings/export.js (exportVideo.<key>): the one list of
// names the export selector and the map detail selector both read.
export const EXPORT_RESOLUTION_LABEL_KEYS = Object.freeze({
  sd: 'resolutionSd',
  hd: 'resolutionHd',
  fhd: 'resolutionFhd',
  qhd: 'resolutionQhd',
  uhd4k: 'resolutionUhd4k',
});
// The resolutions the high-res render can be drawn in (the map detail): every export size, in
// EXPORT_RESOLUTIONS order. A size is offered per map only while it is finer than the map's game radar
// (mapDetailAllowed), so SD and HD are never drawn where they would add nothing.
export const MAP_DETAIL_KEYS = Object.freeze(Object.keys(EXPORT_RESOLUTIONS));
// The high-res render resolution (the CS2 data dialog's choice, the next render): one of MAP_DETAIL_KEYS.
// Unset and unknown values read as the default.
export const MAP_DETAIL_DEFAULT = 'fhd';
// mapDetailKey(key) → the key when it is a render resolution, else the default.
export function mapDetailKey(key) {
  return MAP_DETAIL_KEYS.includes(key) ? key : MAP_DETAIL_DEFAULT;
}
// mapDetailUpp(key) → the game units per px a render at key is drawn at: the same numbers as the Go side
// (mappack.TileDetailUpp), fhd's 1.40 scaled by the export width.
export function mapDetailUpp(key) {
  return (1.4 * 1920) / EXPORT_RESOLUTIONS[mapDetailKey(key)].width;
}
// mapDetailAllowed(key, sourceUpp) → true when a render at key is finer than the map's game radar image,
// whose own detail is sourceUpp (ExtractedMaps). A missing or zero sourceUpp (a map with no radar
// image to measure) is allowed. The same rule as the Go side (mappack.RenderAllowed).
export function mapDetailAllowed(key, sourceUpp) {
  return !(sourceUpp > 0) || mapDetailUpp(key) < sourceUpp - 1e-9;
}
export const EXPORT_FPS = Object.freeze([30, 60, 90]);
export const EXPORT_FPS_DEFAULT = 60;
// The output container. 'mp4' (H.264 + AAC, written by exportMuxerMp4.js) is the
// only one. A stored setting with any other container, or none at all, loads as 'mp4'.
export const EXPORT_CONTAINERS = Object.freeze(['mp4']);
export const EXPORT_CONTAINER_DEFAULT = 'mp4';
// exportExtension(settings) → 'mp4', the file extension the save dialog and the
// output name use.
export function exportExtension(settings) {
  return EXPORT_CONTAINERS.includes(settings && settings.container) ? settings.container : EXPORT_CONTAINER_DEFAULT;
}
// isExportDestination(path) → true when the path ends in .mp4 (any case). The
// export refuses every other destination before it renders a frame or opens a
// session; the Go side applies the same rule when it starts the session.
export function isExportDestination(path) {
  return typeof path === 'string' && /\.mp4$/i.test(path);
}
// The bitrate choices and their multiplier on defaultVideoBitrate. Standard
// is the export's long-standing bitrate, so it is exactly the sink's default.
export const EXPORT_BITRATES = Object.freeze(['low', 'standard', 'high']);
export const EXPORT_BITRATE_DEFAULT = 'standard';
export const EXPORT_BITRATE_MULTIPLIER = Object.freeze({ low: 0.5, standard: 1, high: 2 });
// The encoder quality choices: 'best' is the encoder's quality mode (the
// export's long-standing behaviour), 'faster' its realtime mode.
export const EXPORT_ENCODER_QUALITIES = Object.freeze(['best', 'faster']);
export const EXPORT_ENCODER_QUALITY_DEFAULT = 'best';
const ENCODER_LATENCY_MODE = Object.freeze({ best: 'quality', faster: 'realtime' });

// encoderLatencyMode(settings) → 'quality' | 'realtime', the VideoEncoder
// latencyMode the sink is given. An unknown or missing value is 'best' (quality).
export function encoderLatencyMode(settings) {
  const key = EXPORT_ENCODER_QUALITIES.includes(settings && settings.encoderQuality)
    ? settings.encoderQuality
    : EXPORT_ENCODER_QUALITY_DEFAULT;
  return ENCODER_LATENCY_MODE[key];
}
// The replay's transport ladder (engine.js SPEEDS). Pinned equal in the test.
export const EXPORT_SPEEDS = Object.freeze([0.25, 0.5, 1, 2, 4, 8]);
// The overlay layers the export draws. The replay's control status rows (the
// 'ctrl' token) are not drawn by the export, so they have no export setting.
export const EXPORT_OVERLAY_TOKENS = Object.freeze(['score', 'feed', 'chat', 'trails']);
// The live drop layers (views/Replay.svelte: guns, util, kits).
export const EXPORT_DROP_KINDS = Object.freeze(['guns', 'util', 'kits']);
export const EXPORT_TEAMS = Object.freeze(['ct', 't']);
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
// The note callout display durations, in seconds: one choice applies to every note of the export.
export const EXPORT_NOTE_SECONDS = Object.freeze([3, 5, 8, 12]);
export const EXPORT_NOTE_SECONDS_DEFAULT = 5;

// playerVoiceMuted(settings, steamId, team) → boolean. A player is muted when
// their own flag is set or their team's is (the live card formula: muteAll ||
// team || per-player, Replay.svelte). The team mute is applied on top of the
// player's own flag and never rewrites it, so unmuting the team restores each
// member's own mute. team is 'ct' | 't' | null (no team: the player flag alone).
export function playerVoiceMuted(settings, steamId, team) {
  const pl = settings.voice.players[steamId];
  const tl = team ? settings.voice.teams[team] : null;
  return (!!pl && pl.muted === true) || (!!tl && tl.muted === true);
}
const MUTE_DEFAULT_BY_BUCKET = Object.freeze({
  voice: false,
  guns: false,
  utility: false,
  c4: false,
  announcer: false,
  footsteps: true,
  drops: true,
});
// The live drop layers start OFF (views/Replay.svelte: an unset pref = off).
const DROP_DEFAULT = false;

// defaultOverlays: the replay's fresh-profile layers (score and feed on, chat
// and trails off), read through the same decoder the view uses.
function defaultOverlays() {
  const hud = parseUiLayers(null);
  const drops = {};
  for (const k of EXPORT_DROP_KINDS) drops[k] = DROP_DEFAULT;
  return {
    score: hud.hud.score,
    feed: hud.hud.feed,
    chat: hud.hud.chat,
    trails: hud.trails,
    drops,
  };
}

// exportRoundNumbers(rounds) → the round numbers, ascending. The
// interval can only name these.
export function exportRoundNumbers(rounds) {
  const nums = new Set();
  for (const r of rounds || []) {
    if (r && Number.isInteger(r.number) && r.number >= 1) nums.add(r.number);
  }
  return [...nums].sort((a, b) => a - b);
}

// rosterSteamIds(players) → the match's player steam ids as strings. Accepts
// roster rows ({ steamId }) or the ids themselves; empty ids are dropped.
export function rosterSteamIds(players) {
  const ids = [];
  for (const p of players || []) {
    const sid = String(p && typeof p === 'object' ? (p.steamId ?? '') : (p ?? ''));
    if (sid && !ids.includes(sid)) ids.push(sid);
  }
  return ids;
}

// roundIntervalTicks(rounds, { startRound, endRound }) → { startTick,
// endTick } | null. The export's tick span for a round range, reusing the
// "play this round" bounds (rounds.js roundPlayRange): the start round's first
// tick up to the stored round end of the end round (exclusive, so endTick is
// that tick + 1). Null when a round is unknown or the range is backwards: the
// caller never guesses a span.
export function roundIntervalTicks(rounds, { startRound, endRound }) {
  if (!Number.isInteger(startRound) || !Number.isInteger(endRound) || endRound < startRound) return null;
  const from = roundPlayRange(rounds, startRound);
  const to = roundPlayRange(rounds, endRound);
  if (!from || !to) return null;
  const endTick = to.to + 1;
  if (!Number.isFinite(endTick) || endTick <= from.from) return null;
  return { startTick: from.from, endTick };
}

// clampSpanToLastTick(span, lastTick) → the span with its exclusive end held to
// the demo's last tick + 1 (the replay data's last tick, inclusive), or null when
// the clamp leaves no tick. The last round's stored end can run past the last
// tick the replay data holds; the export never asks for ticks beyond it.
export function clampSpanToLastTick(span, lastTick) {
  if (!span || !Number.isFinite(lastTick)) return span;
  const endTick = Math.min(span.endTick, lastTick + 1);
  return endTick > span.startTick ? { startTick: span.startTick, endTick } : null;
}

const voiceEntry = () => ({ level: EXPORT_VOLUME_DEFAULT, muted: false });

// defaultExportSettings({ rounds, players }) — a fresh settings object. The
// interval is the whole match: the first to the last counted round. With no
// counted rounds it is unset (the dialog asks for both, and validation rejects
// the export). players is the roster (steam ids or { steamId } rows): one voice
// entry per player, default level 0.8 and unmuted.
export function defaultExportSettings({ rounds = null, players = [] } = {}) {
  const nums = exportRoundNumbers(rounds);
  const volume = {};
  const muted = {};
  for (const b of EXPORT_AUDIO_BUCKETS) {
    volume[b] = EXPORT_VOLUME_DEFAULT;
    muted[b] = MUTE_DEFAULT_BY_BUCKET[b];
  }
  const voice = { teams: {}, players: {} };
  for (const t of EXPORT_TEAMS) voice.teams[t] = voiceEntry();
  for (const sid of rosterSteamIds(players)) voice.players[sid] = voiceEntry();
  const visibility = { teams: {} };
  for (const t of EXPORT_TEAMS) visibility.teams[t] = true;
  return {
    container: EXPORT_CONTAINER_DEFAULT,
    resolution: EXPORT_RESOLUTION_DEFAULT,
    fps: EXPORT_FPS_DEFAULT,
    bitrate: EXPORT_BITRATE_DEFAULT,
    encoderQuality: EXPORT_ENCODER_QUALITY_DEFAULT,
    interval: nums.length
      ? { startRound: nums[0], endRound: nums[nums.length - 1] }
      : { startRound: null, endRound: null },
    speed: 1,
    skipFreeze: false,
    overlays: defaultOverlays(),
    playerCards: true,
    visibility,
    volume,
    muted,
    voice,
    spatialAudio: 'attenuated',
    notes: { include: false, seconds: EXPORT_NOTE_SECONDS_DEFAULT },
  };
}

// The replay option each export field mirrors. The test walks this table:
// every path must exist in defaultExportSettings(), so a replay option cannot
// lose its export setting silently.
// hiddenTeamOf(settings) → 'ct' | 't' | null: the one hidden team, or null when
// none is hidden (the default) or the state is invalid (both hidden).
export function hiddenTeamOf(settings) {
  const teams = (settings && settings.visibility && settings.visibility.teams) || {};
  const hidden = EXPORT_TEAMS.filter((t) => teams[t] === false);
  return hidden.length === 1 ? hidden[0] : null;
}

// setHiddenTeam(visibility, team) → a new visibility object with exactly `team`
// hidden (team 'ct' | 't'), or none hidden (team null). The one place the
// at-most-one-hidden rule is written.
export function setHiddenTeam(visibility, team) {
  const teams = {};
  for (const t of EXPORT_TEAMS) teams[t] = t !== team;
  return { ...(visibility || {}), teams };
}

export const REPLAY_OPTION_FIELDS = Object.freeze([
  { option: 'playback speed', path: 'speed' },
  { option: 'loop range / interval', path: 'interval' },
  { option: 'skip freeze', path: 'skipFreeze' },
  { option: 'player cards (theater style)', path: 'playerCards' },
  { option: 'spatial audio', path: 'spatialAudio' },
  ...EXPORT_OVERLAY_TOKENS.map((t) => ({ option: `overlay: ${t}`, path: `overlays.${t}` })),
  ...EXPORT_DROP_KINDS.map((k) => ({ option: `drops: ${k}`, path: `overlays.drops.${k}` })),
  ...EXPORT_TEAMS.map((t) => ({ option: `team visibility: ${t}`, path: `visibility.teams.${t}` })),
  ...EXPORT_TEAMS.map((t) => ({ option: `team voice level: ${t}`, path: `voice.teams.${t}.level` })),
  ...EXPORT_TEAMS.map((t) => ({ option: `team voice mute: ${t}`, path: `voice.teams.${t}.muted` })),
  ...EXPORT_AUDIO_BUCKETS.map((b) => ({ option: `volume: ${b}`, path: `volume.${b}` })),
  ...EXPORT_AUDIO_BUCKETS.map((b) => ({ option: `mute: ${b}`, path: `muted.${b}` })),
]);

const isBool = (v) => typeof v === 'boolean';
const isUnit = (v) => typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 1;
const isInt = (v) => typeof v === 'number' && Number.isInteger(v);

// validateExportSettings(s, { rounds, players }) → [{ field, code }]. Codes:
// 'invalid' (wrong value), 'missing' (a required value is unset or a roster
// player has no voice entry), 'order' (end round before start round), 'range'
// (a round that is not in the match, checked when rounds is given; a level
// outside 0..1). Empty array means valid.
export function validateExportSettings(s, { rounds = null, players = null } = {}) {
  const errors = [];
  const bad = (field, code = 'invalid') => errors.push({ field, code });
  if (!s || typeof s !== 'object') return [{ field: 'settings', code: 'invalid' }];

  if (!EXPORT_CONTAINERS.includes(s.container)) bad('container');
  if (!Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, s.resolution)) bad('resolution');
  if (!EXPORT_FPS.includes(s.fps)) bad('fps');
  if (!EXPORT_BITRATES.includes(s.bitrate)) bad('bitrate');
  if (!EXPORT_ENCODER_QUALITIES.includes(s.encoderQuality)) bad('encoderQuality');
  if (!EXPORT_SPEEDS.includes(s.speed)) bad('speed');
  if (!isBool(s.skipFreeze)) bad('skipFreeze');
  if (!isBool(s.playerCards)) bad('playerCards');
  if (!EXPORT_SPATIAL_MODES.includes(s.spatialAudio)) bad('spatialAudio');
  if (!s.notes || !isBool(s.notes.include)) bad('notes.include');
  if (!s.notes || !EXPORT_NOTE_SECONDS.includes(s.notes.seconds)) bad('notes.seconds');

  const iv = s.interval;
  if (!iv || typeof iv !== 'object') bad('interval', 'missing');
  else if (iv.startRound == null || iv.endRound == null) bad('interval', 'missing');
  else if (!isInt(iv.startRound) || !isInt(iv.endRound)) bad('interval');
  else if (iv.endRound < iv.startRound) bad('interval', 'order');
  else if (rounds) {
    const inMatch = exportRoundNumbers(rounds);
    if (!inMatch.includes(iv.startRound) || !inMatch.includes(iv.endRound)) bad('interval', 'range');
  }

  for (const t of EXPORT_OVERLAY_TOKENS) {
    if (!s.overlays || !isBool(s.overlays[t])) bad(`overlays.${t}`);
  }
  for (const k of EXPORT_DROP_KINDS) {
    if (!s.overlays || !s.overlays.drops || !isBool(s.overlays.drops[k])) bad(`overlays.drops.${k}`);
  }
  for (const t of EXPORT_TEAMS) {
    if (!s.visibility || !s.visibility.teams || !isBool(s.visibility.teams[t])) bad(`visibility.teams.${t}`);
    const tv = s.voice && s.voice.teams && s.voice.teams[t];
    if (!tv || !isUnit(tv.level)) bad(`voice.teams.${t}.level`, 'range');
    if (!tv || !isBool(tv.muted)) bad(`voice.teams.${t}.muted`);
  }
  const pv = (s.voice && s.voice.players) || {};
  const roster = players ? rosterSteamIds(players) : null;
  if (roster) {
    for (const sid of roster) if (!pv[sid]) bad(`voice.players.${sid}`, 'missing');
  }
  for (const sid of Object.keys(pv)) {
    if (roster && !roster.includes(sid)) continue;
    if (!isUnit(pv[sid].level)) bad(`voice.players.${sid}.level`, 'range');
    if (!isBool(pv[sid].muted)) bad(`voice.players.${sid}.muted`);
  }
  if (s.visibility && s.visibility.teams && EXPORT_TEAMS.every((t) => s.visibility.teams[t] === false)) {
    bad('visibility.teams', 'invalid');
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
  const playersOut = Object.fromEntries(
    Object.keys(s.voice.players)
      .sort()
      .map((sid) => [sid, { level: s.voice.players[sid].level, muted: s.voice.players[sid].muted }]),
  );
  return JSON.parse(
    JSON.stringify({
      container: s.container,
      resolution: s.resolution,
      fps: s.fps,
      bitrate: s.bitrate,
      encoderQuality: s.encoderQuality,
      interval: { startRound: s.interval.startRound, endRound: s.interval.endRound },
      speed: s.speed,
      skipFreeze: s.skipFreeze,
      overlays: {
        ...Object.fromEntries(EXPORT_OVERLAY_TOKENS.map((t) => [t, s.overlays[t]])),
        drops: Object.fromEntries(EXPORT_DROP_KINDS.map((k) => [k, s.overlays.drops[k]])),
      },
      playerCards: s.playerCards,
      visibility: { teams: Object.fromEntries(EXPORT_TEAMS.map((t) => [t, s.visibility.teams[t]])) },
      volume: Object.fromEntries(EXPORT_AUDIO_BUCKETS.map((b) => [b, s.volume[b]])),
      muted: Object.fromEntries(EXPORT_AUDIO_BUCKETS.map((b) => [b, s.muted[b]])),
      voice: {
        teams: Object.fromEntries(EXPORT_TEAMS.map((t) => [t, { level: s.voice.teams[t].level, muted: s.voice.teams[t].muted }])),
        players: playersOut,
      },
      spatialAudio: s.spatialAudio,
      notes: { include: s.notes.include, seconds: s.notes.seconds },
    }),
  );
}

// parseExportSettings(raw, fallback) → a settings object. Each field is taken
// from raw when it has a valid value, else from fallback (default:
// defaultExportSettings()). Per-player voice entries are kept only for the
// players the fallback names (the roster). Unknown keys are dropped. Never throws.
export function parseExportSettings(raw, fallback = defaultExportSettings()) {
  const r = raw && typeof raw === 'object' ? raw : {};
  const f = fallback;
  const pickOf = (v, ok, d) => (ok(v) ? v : d);
  const obj = (v) => (v && typeof v === 'object' ? v : {});
  const iv = obj(r.interval);
  const ov = obj(r.overlays);
  const dr = obj(ov.drops);
  const vol = obj(r.volume);
  const mut = obj(r.muted);
  const vc = obj(r.voice);
  const vt = obj(vc.teams);
  const vp = obj(vc.players);
  const vis = obj(obj(r.visibility).teams);
  const out = {
    resolution: pickOf(r.resolution, (v) => Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, v), f.resolution),
    fps: pickOf(r.fps, (v) => EXPORT_FPS.includes(v), f.fps),
    bitrate: pickOf(r.bitrate, (v) => EXPORT_BITRATES.includes(v), f.bitrate),
    encoderQuality: pickOf(r.encoderQuality, (v) => EXPORT_ENCODER_QUALITIES.includes(v), f.encoderQuality),
    interval: {
      startRound: pickOf(iv.startRound, (v) => v === null || isInt(v), f.interval.startRound),
      endRound: pickOf(iv.endRound, (v) => v === null || isInt(v), f.interval.endRound),
    },
    speed: pickOf(r.speed, (v) => EXPORT_SPEEDS.includes(v), f.speed),
    skipFreeze: pickOf(r.skipFreeze, isBool, f.skipFreeze),
    overlays: { drops: {} },
    playerCards: pickOf(r.playerCards, isBool, f.playerCards),
    visibility: { teams: {} },
    volume: {},
    muted: {},
    voice: { teams: {}, players: {} },
    spatialAudio: pickOf(r.spatialAudio, (v) => EXPORT_SPATIAL_MODES.includes(v), f.spatialAudio),
    notes: {
      include: pickOf(obj(r.notes).include, isBool, f.notes.include),
      seconds: pickOf(obj(r.notes).seconds, (v) => EXPORT_NOTE_SECONDS.includes(v), f.notes.seconds),
    },
  };
  out.container = pickOf(r.container, (v) => EXPORT_CONTAINERS.includes(v), f.container);
  for (const t of EXPORT_OVERLAY_TOKENS) out.overlays[t] = pickOf(ov[t], isBool, f.overlays[t]);
  for (const k of EXPORT_DROP_KINDS) out.overlays.drops[k] = pickOf(dr[k], isBool, f.overlays.drops[k]);
  for (const t of EXPORT_TEAMS) {
    out.visibility.teams[t] = pickOf(vis[t], isBool, f.visibility.teams[t]);
  }
  for (const t of EXPORT_TEAMS) {
    const tv = obj(vt[t]);
    out.voice.teams[t] = {
      level: pickOf(tv.level, isUnit, f.voice.teams[t].level),
      muted: pickOf(tv.muted, isBool, f.voice.teams[t].muted),
    };
  }
  for (const sid of Object.keys(f.voice.players)) {
    const pv = obj(vp[sid]);
    out.voice.players[sid] = {
      level: pickOf(pv.level, isUnit, f.voice.players[sid].level),
      muted: pickOf(pv.muted, isBool, f.voice.players[sid].muted),
    };
  }
  for (const b of EXPORT_AUDIO_BUCKETS) {
    out.volume[b] = pickOf(vol[b], isUnit, f.volume[b]);
    out.muted[b] = pickOf(mut[b], isBool, f.muted[b]);
  }
  return out;
}

// The export preference (replay.export_settings, one JSON value). Only the
// export-only choices are remembered: the file format, the size and rate, the
// encoder choices, the playback speed, skip freeze, spatial audio, the cards, the
// on-screen layers, the note callouts (whether they are included and their duration), and the
// volume and mute of every sound bucket (the general voice bucket included). Not remembered, because each is tied to one match, team or player:
// the round range, the hidden team, the team and player voice levels and mutes, and
// the destination path (which the driver asks for).
export const EXPORT_REMEMBERED_FIELDS = Object.freeze([
  'container',
  'resolution',
  'fps',
  'bitrate',
  'encoderQuality',
  'speed',
  'skipFreeze',
  'spatialAudio',
  'playerCards',
  'overlays',
  'notes',
  'volume',
  'muted',
]);

// rememberedExportSettings(s) → the remembered part of a settings object, as the
// user chose it (not the size the encoder probe may force for this window).
export function rememberedExportSettings(s) {
  const full = serializeExportSettings(s);
  return Object.fromEntries(EXPORT_REMEMBERED_FIELDS.map((k) => [k, full[k]]));
}

// decodeRememberedExportSettings(text) → the stored object, or null when the value
// is absent or not a JSON object. Never throws.
export function decodeRememberedExportSettings(text) {
  if (typeof text !== 'string' || text === '') return null;
  try {
    const v = JSON.parse(text);
    return v && typeof v === 'object' && !Array.isArray(v) ? v : null;
  } catch {
    return null;
  }
}

// applyRememberedExportSettings(raw, defaults) → the settings an open starts from:
// each remembered field from raw when it is valid (parseExportSettings: an invalid
// or absent value takes the default), every other field from defaults. A remembered
// resolution the encoder does not offer is NOT changed here: the popup shows the
// nearest legal choice and the stored value stays the user's.
export function applyRememberedExportSettings(raw, defaults) {
  const parsed = parseExportSettings(raw, defaults);
  const out = { ...defaults };
  for (const k of EXPORT_REMEMBERED_FIELDS) out[k] = parsed[k];
  return out;
}

// exportPixelSize(s) — the output frame size for a settings object.
export function exportPixelSize(s) {
  return EXPORT_RESOLUTIONS[s.resolution];
}

// bitrateFor(settings, width, height, fps) — the video bits per second the sink
// encodes at: the default formula (defaultVideoBitrate) times the quality
// multiplier, rounded, never below the floor. Standard returns the default
// exactly. An unknown bitrate value falls back to standard.
export function bitrateFor(settings, width, height, fps) {
  const key = EXPORT_BITRATES.includes(settings && settings.bitrate) ? settings.bitrate : EXPORT_BITRATE_DEFAULT;
  const base = defaultVideoBitrate(width, height, fps);
  return Math.max(VIDEO_BITRATE_FLOOR, Math.round(base * EXPORT_BITRATE_MULTIPLIER[key]));
}

// bitrateMbps(settings, key) → the target video bitrate of one bitrate choice
// at the settings' resolution and fps, in Mbps to one decimal. The popup shows
// it next to each choice, so the choice reads as a size, not only a multiplier.
export function bitrateMbps(settings, key) {
  const size = EXPORT_RESOLUTIONS[settings.resolution] || EXPORT_RESOLUTIONS[EXPORT_RESOLUTION_DEFAULT];
  const fps = EXPORT_FPS.includes(settings.fps) ? settings.fps : EXPORT_FPS_DEFAULT;
  const bps = bitrateFor({ bitrate: key }, size.width, size.height, fps);
  return Math.round(bps / 100_000) / 10;
}

// exportLengthEstimate(settings, { rounds, notes, tickRate, lastTick }) → { videoSec, heldSec,
// noteCount } | null: the length of the video the settings make, and how much of it is held on
// notes (each note holds noteHoldFrames of the chosen duration). It is the export's own plan, so
// the dialog's figure and the export agree. Null when the interval or the tick rate is unknown.
export function exportLengthEstimate(settings, { rounds = null, notes = [], tickRate, lastTick }) {
  const span = clampSpanToLastTick(roundIntervalTicks(rounds, settings.interval), lastTick);
  if (!span || !(tickRate > 0)) return null;
  const withNotes = settings.notes.include === true;
  const holdFrames = noteHoldFrames(settings.notes.seconds, settings.fps);
  try {
    const plan = buildExportPlan({
      startTick: span.startTick,
      endTick: span.endTick,
      fps: settings.fps,
      speed: settings.speed,
      tickRate,
      skipFreeze: settings.skipFreeze === true,
      rounds: rounds || [],
      notes: withNotes ? notes : [],
      noteFrames: holdFrames,
    });
    return {
      videoSec: plan.durationSec,
      heldSec: (plan.notes.length * holdFrames) / settings.fps,
      noteCount: plan.notes.length,
    };
  } catch {
    return null;
  }
}
