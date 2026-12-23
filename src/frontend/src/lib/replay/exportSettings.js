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
//   resolution   '480p' | '720p' | '1080p'
//   fps          30 | 60
//   interval     { startRound, endRound } round numbers, inclusive. The
//                export host converts them to game ticks (roundIntervalTicks).
//   speed        one of EXPORT_SPEEDS (the replay's SPEEDS ladder)
//   skipFreeze   boolean (default on; the export's own setting)
//   overlays     { score, feed, chat, trails, drops }: the first four are
//                booleans (EXPORT_OVERLAY_TOKENS); drops is a sub-object of
//                per-kind booleans (EXPORT_DROP_KINDS), the live drop layers
//   playerCards  boolean (theater-mode style card columns)
//   visibility   { teams: { ct, t } } booleans: a hidden team's players are not
//                drawn on the map (the live view's per-team radar hide)
//   volume       { voice, guns, utility, c4, announcer, footsteps, drops }
//                numbers 0..1 (the replay's fader scale)
//   muted        { voice, guns, utility, c4, announcer, footsteps, drops }
//                booleans (the replay's bottom-bar mutes)
//   voice        { teams: { ct: { level, muted }, t: { level, muted } },
//                  players: { [steamId]: { level, muted } } }
//                per-team and per-player voice, levels 0..1, default 0.8 and
//                unmuted. They scale the voice bucket (see exportHost.js).
//   spatialAudio 'off' | 'attenuated' (the replay's spatial mode)
//   quality      { backdrop, edgeTrim, roundEdges, highQualityScaling }: the
//                map-quality levers the General tab exposes (see
//                EXPORT_EDGE_TRIMS). backdrop boolean (default off),
//                edgeTrim 'off' | 'standard' | 'wide' (default 'standard'),
//                roundEdges boolean (default on), highQualityScaling boolean
//                (default off). The defaults are today's export output.
//
// Errors: validateExportSettings returns a list of { field, code } objects
// (empty when valid). It never throws and never returns display text; the
// dialog maps codes to catalog strings.

import { parseUiLayers } from './uilayers.js';
import { isCounted, roundPlayRange } from '../rounds.js';
import { LAST_TICK } from '../nav.js';

// 480p is 16:9 at 480 lines: 854 x 480 (480 x 16 / 9 = 853.33, rounded to the
// nearest even width, so the 4:2:0 chroma planes and the VP8/VP9 encoder take it).
export const EXPORT_RESOLUTIONS = Object.freeze({
  '480p': Object.freeze({ width: 854, height: 480 }),
  '720p': Object.freeze({ width: 1280, height: 720 }),
  '1080p': Object.freeze({ width: 1920, height: 1080 }),
});
export const EXPORT_FPS = Object.freeze([30, 60]);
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
// The map edge trim: the share of each radar image's width and height cut from
// every edge (drawRadarImage, renderer.js radarEdgeInset). 'standard' is the
// trim the export has always used (0.3%, the extractor's edge band rounded up
// to whole source pixels at every zoom); 'wide' doubles it; 'off' keeps the
// whole image.
export const EXPORT_EDGE_TRIMS = Object.freeze({ off: 0, standard: 0.003, wide: 0.006 });
export const EXPORT_EDGE_TRIM_DEFAULT = 'standard';
// The quality defaults equal today's export output (no backdrop, the standard
// trim, rounded device edges, default resampling).
export const EXPORT_QUALITY_DEFAULTS = Object.freeze({
  backdrop: false,
  edgeTrim: EXPORT_EDGE_TRIM_DEFAULT,
  roundEdges: true,
  highQualityScaling: false,
});
const QUALITY_FLAGS = Object.freeze(['backdrop', 'roundEdges', 'highQualityScaling']);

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

// exportRoundNumbers(rounds) → the counted round numbers, ascending. The
// interval can only name these (knife and warmup rows are not counted play).
export function exportRoundNumbers(rounds) {
  const nums = new Set();
  for (const r of rounds || []) {
    if (isCounted(r) && Number.isInteger(r.number)) nums.add(r.number);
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
    resolution: '1080p',
    fps: 30,
    interval: nums.length
      ? { startRound: nums[0], endRound: nums[nums.length - 1] }
      : { startRound: null, endRound: null },
    speed: 1,
    skipFreeze: true,
    overlays: defaultOverlays(),
    playerCards: true,
    visibility,
    volume,
    muted,
    voice,
    spatialAudio: 'attenuated',
    quality: { ...EXPORT_QUALITY_DEFAULTS },
  };
}

// The replay option each export field mirrors. The test walks this table:
// every path must exist in defaultExportSettings(), so a replay option cannot
// lose its export setting silently.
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
// The map-quality levers are export-only (no live-view option), so they are not in
// REPLAY_OPTION_FIELDS: the General tab's Quality group is their home.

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

  if (!Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, s.resolution)) bad('resolution');
  if (!EXPORT_FPS.includes(s.fps)) bad('fps');
  if (!EXPORT_SPEEDS.includes(s.speed)) bad('speed');
  if (!isBool(s.skipFreeze)) bad('skipFreeze');
  if (!isBool(s.playerCards)) bad('playerCards');
  if (!EXPORT_SPATIAL_MODES.includes(s.spatialAudio)) bad('spatialAudio');
  if (!s.quality || typeof s.quality !== 'object') bad('quality');
  else {
    for (const f of QUALITY_FLAGS) if (!isBool(s.quality[f])) bad(`quality.${f}`);
    if (!Object.prototype.hasOwnProperty.call(EXPORT_EDGE_TRIMS, s.quality.edgeTrim)) bad('quality.edgeTrim');
  }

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
      resolution: s.resolution,
      fps: s.fps,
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
      quality: Object.fromEntries([...QUALITY_FLAGS, 'edgeTrim'].map((f) => [f, s.quality[f]])),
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
  const qual = obj(r.quality);
  const out = {
    resolution: pickOf(r.resolution, (v) => Object.prototype.hasOwnProperty.call(EXPORT_RESOLUTIONS, v), f.resolution),
    fps: pickOf(r.fps, (v) => EXPORT_FPS.includes(v), f.fps),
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
    quality: {},
  };
  for (const k of QUALITY_FLAGS) out.quality[k] = pickOf(qual[k], isBool, f.quality[k]);
  out.quality.edgeTrim = pickOf(qual.edgeTrim, (v) => Object.prototype.hasOwnProperty.call(EXPORT_EDGE_TRIMS, v), f.quality.edgeTrim);
  for (const t of EXPORT_OVERLAY_TOKENS) out.overlays[t] = pickOf(ov[t], isBool, f.overlays[t]);
  for (const k of EXPORT_DROP_KINDS) out.overlays.drops[k] = pickOf(dr[k], isBool, f.overlays.drops[k]);
  for (const t of EXPORT_TEAMS) {
    out.visibility.teams[t] = pickOf(vis[t], isBool, f.visibility.teams[t]);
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

// exportPixelSize(s) — the output frame size for a settings object.
export function exportPixelSize(s) {
  return EXPORT_RESOLUTIONS[s.resolution];
}
