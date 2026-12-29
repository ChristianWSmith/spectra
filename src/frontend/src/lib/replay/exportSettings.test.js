// exportSettings.test.js — pins for the pure export settings model.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  defaultExportSettings,
  validateExportSettings,
  serializeExportSettings,
  parseExportSettings,
  rememberedExportSettings,
  decodeRememberedExportSettings,
  applyRememberedExportSettings,
  EXPORT_REMEMBERED_FIELDS,
  hiddenTeamOf,
  setHiddenTeam,
  exportPixelSize,
  playerVoiceMuted,
  REPLAY_OPTION_FIELDS,
  EXPORT_SPEEDS,
  EXPORT_AUDIO_BUCKETS,
  EXPORT_VOLUME_DEFAULT,
  EXPORT_OVERLAY_TOKENS,
  exportRoundNumbers,
  roundIntervalTicks,
  bitrateFor,
  EXPORT_BITRATES,
  EXPORT_RESOLUTIONS,
  EXPORT_RESOLUTION_DEFAULT,
  EXPORT_FPS,
  EXPORT_FPS_DEFAULT,
  encoderLatencyMode,
  EXPORT_ENCODER_QUALITIES,
  EXPORT_CONTAINERS,
  exportExtension,
  isExportDestination,
  bitrateMbps,
  MAP_DETAIL_KEYS,
  MAP_DETAIL_DEFAULT,
  mapDetailKey,
  mapDetailUpp,
  mapDetailAllowed,
  EXPORT_RESOLUTION_LABEL_KEYS,
} from './exportSettings.js';
import { defaultVideoBitrate } from './exportSink.mp4.js';
import { installBindingStubs } from '../../../test/install-binding-stubs.mjs';

// engine.js and sfx.js pull in the service layer, whose generated bindings a fresh checkout does not have.
installBindingStubs();
const { SPEEDS } = await import('./engine.js');
const { AUDIO_VOL_DEFAULT, FOOTSTEPS_VOL_DEFAULT, MUTE_DEFAULTS } = await import('./sfx.js');

const pathGet = (obj, path) => path.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj);

// A three-round match with a warmup row (number -1, not counted play). Round 1
// plays to the tick before round 2 starts, and so on; round 3 is the last round.
const ROUNDS = [
  { number: -1, startTick: -300, freezeEndTick: -200, endTick: -250 },
  { number: 1, startTick: 0, freezeEndTick: 100, endTick: 900 },
  { number: 2, startTick: 1000, freezeEndTick: 1100, endTick: 1900 },
  { number: 3, startTick: 2000, freezeEndTick: 2100, endTick: 2900 },
];
const LAST_DEMO_TICK = 2999;

test('defaults: FHD (fhd) at 60 fps, skip freeze off, cards on, speed 1x', () => {
  const s = defaultExportSettings();
  assert.equal(s.fps, 60);
  assert.equal(s.resolution, 'fhd');
  assert.equal(s.skipFreeze, false, 'skip freeze defaults off');
  assert.equal(s.speed, 1);
  assert.equal(s.playerCards, true);
  assert.equal(s.spatialAudio, 'attenuated');
});

test('defaults: overlays follow the fresh replay layers (score and feed on, others off)', () => {
  const o = defaultExportSettings().overlays;
  assert.deepEqual(o, { score: true, feed: true, chat: false, trails: false, drops: { guns: false, util: false, kits: false } });
});

test('defaults: drop layers start off (the live drop layers default off), every team shown', () => {
  const s = defaultExportSettings();
  assert.deepEqual(s.overlays.drops, { guns: false, util: false, kits: false });
  assert.deepEqual(s.visibility, { teams: { ct: true, t: true } });
});

test('defaults: per-team and per-player voice are 0.8 and unmuted (the roster sets the players)', () => {
  const s = defaultExportSettings({ players: [{ steamId: '7656' }, '7657'] });
  assert.deepEqual(s.voice.teams, { ct: { level: 0.8, muted: false }, t: { level: 0.8, muted: false } });
  assert.deepEqual(s.voice.players, { 7656: { level: 0.8, muted: false }, 7657: { level: 0.8, muted: false } });
  assert.deepEqual(defaultExportSettings().voice.players, {});
});

test('defaults: audio volume and mutes mirror the replay defaults', () => {
  const s = defaultExportSettings();
  assert.equal(EXPORT_VOLUME_DEFAULT, AUDIO_VOL_DEFAULT);
  for (const b of EXPORT_AUDIO_BUCKETS) {
    const want = b === 'footsteps' ? FOOTSTEPS_VOL_DEFAULT : AUDIO_VOL_DEFAULT;
    assert.equal(s.volume[b], want, `volume.${b}`);
    assert.equal(s.muted[b], MUTE_DEFAULTS[b], `muted.${b}`);
  }
});

test('defaults: interval is the whole match (first to last counted round), else unset', () => {
  assert.deepEqual(defaultExportSettings({ rounds: ROUNDS }).interval, { startRound: 1, endRound: 3 });
  assert.deepEqual(defaultExportSettings().interval, { startRound: null, endRound: null });
  assert.deepEqual(defaultExportSettings({ rounds: [] }).interval, { startRound: null, endRound: null });
});

test('exportRoundNumbers lists the counted rounds ascending (warmup and knife rows left out)', () => {
  assert.deepEqual(exportRoundNumbers(ROUNDS), [1, 2, 3]);
  assert.deepEqual(exportRoundNumbers([{ number: 3 }, { number: 1 }, { number: 0 }, null]), [1, 3]);
  assert.deepEqual(exportRoundNumbers(null), []);
});

test('roundIntervalTicks maps a round range to ticks through the play-this-round bounds', () => {
  // Round 1 ends where round 2 starts (exclusive end); the last round runs to the demo's last tick.
  assert.deepEqual(roundIntervalTicks(ROUNDS, { startRound: 1, endRound: 1 }, LAST_DEMO_TICK), { startTick: 0, endTick: 1000 });
  assert.deepEqual(roundIntervalTicks(ROUNDS, { startRound: 2, endRound: 3 }, LAST_DEMO_TICK), { startTick: 1000, endTick: 3000 });
  assert.deepEqual(roundIntervalTicks(ROUNDS, { startRound: 3, endRound: 3 }, LAST_DEMO_TICK), { startTick: 2000, endTick: 3000 });
  assert.equal(roundIntervalTicks(ROUNDS, { startRound: 2, endRound: 1 }, LAST_DEMO_TICK), null, 'backwards');
  assert.equal(roundIntervalTicks(ROUNDS, { startRound: 1, endRound: 9 }, LAST_DEMO_TICK), null, 'unknown round');
  assert.equal(roundIntervalTicks(ROUNDS, { startRound: 3, endRound: 3 }, NaN), null, 'no demo tick for the last round');
});

test('defaults: each call returns a fresh object (no shared state with the caller)', () => {
  const a = defaultExportSettings();
  a.volume.voice = 0.1;
  a.overlays.chat = true;
  assert.equal(defaultExportSettings().volume.voice, AUDIO_VOL_DEFAULT);
  assert.equal(defaultExportSettings().overlays.chat, false);
});

test('speed ladder equals the replay SPEEDS ladder', () => {
  assert.deepEqual([...EXPORT_SPEEDS], [...SPEEDS]);
});

test('every replay option has a matching export field present in the defaults', () => {
  const s = defaultExportSettings();
  for (const { option, path } of REPLAY_OPTION_FIELDS) {
    assert.notEqual(pathGet(s, path), undefined, `${option} -> ${path}`);
  }
  // Overlays: one field per export layer (the control status rows are not exported).
  for (const t of EXPORT_OVERLAY_TOKENS) {
    assert.ok(REPLAY_OPTION_FIELDS.some((f) => f.path === `overlays.${t}`), `overlay ${t}`);
  }
  // Audio: one volume and one mute per bucket.
  for (const b of EXPORT_AUDIO_BUCKETS) {
    assert.ok(REPLAY_OPTION_FIELDS.some((f) => f.path === `volume.${b}`), `volume ${b}`);
    assert.ok(REPLAY_OPTION_FIELDS.some((f) => f.path === `muted.${b}`), `mute ${b}`);
  }
});

test('the replay option table names the view controls it mirrors (camera, speed, loop, freeze, cards)', () => {
  const view = readFileSync(new URL('../views/Replay.svelte', import.meta.url), 'utf8');
  assert.ok(view.includes("{ value: 'follow', label: 'Follow' }"), 'camera modes');
  assert.ok(view.includes('uiSkipFreeze'), 'skip freeze');
  assert.ok(view.includes('uiLoopFrom'), 'loop range');
  assert.ok(view.includes('uiLayersInit'), 'ui layers');
});

test('a valid default with rounds is valid; a bare default reports the interval as missing', () => {
  assert.deepEqual(validateExportSettings(defaultExportSettings({ rounds: ROUNDS }), { rounds: ROUNDS }), []);
  assert.deepEqual(validateExportSettings(defaultExportSettings()), [{ field: 'interval', code: 'missing' }]);
});

test('validation: fps, resolution and speed must be on the offered lists', () => {
  const base = () => defaultExportSettings({ rounds: ROUNDS });
  const with30 = (f) => validateExportSettings({ ...base(), ...f });
  assert.deepEqual(with30({ fps: 25 }), [{ field: 'fps', code: 'invalid' }]);
  assert.deepEqual(with30({ fps: 30 }), []);
  assert.deepEqual(with30({ fps: 60 }), []);
  assert.deepEqual(with30({ fps: 90 }), []);
  assert.deepEqual(with30({ fps: 120 }), [{ field: 'fps', code: 'invalid' }]);
  assert.deepEqual(with30({ resolution: '4k' }), [{ field: 'resolution', code: 'invalid' }]);
  assert.deepEqual(with30({ resolution: 'hd' }), []);
  assert.deepEqual(with30({ resolution: '720p' }), [{ field: 'resolution', code: 'invalid' }], 'the old 720p key is not offered');
  for (const r of Object.keys(EXPORT_RESOLUTIONS)) assert.deepEqual(with30({ resolution: r }), [], r);
  assert.deepEqual(with30({ speed: 3 }), [{ field: 'speed', code: 'invalid' }]);
});

test('validation: interval is a round range, start round first, both in the match', () => {
  const s = (iv, opts = { rounds: ROUNDS }) => validateExportSettings({ ...defaultExportSettings({ rounds: ROUNDS }), interval: iv }, opts);
  assert.deepEqual(s({ startRound: 2, endRound: 2 }), []);
  assert.deepEqual(s({ startRound: 1, endRound: 3 }), []);
  assert.deepEqual(s({ startRound: 3, endRound: 2 }), [{ field: 'interval', code: 'order' }]);
  assert.deepEqual(s({ startRound: 1.5, endRound: 2 }), [{ field: 'interval', code: 'invalid' }]);
  assert.deepEqual(s({ startRound: 1, endRound: 9 }), [{ field: 'interval', code: 'range' }]);
  assert.deepEqual(s({ startRound: -1, endRound: 1 }), [{ field: 'interval', code: 'range' }], 'warmup is not in the match');
  assert.deepEqual(s({ startRound: 1, endRound: 9 }, {}), [], 'without the rounds only the shape is checked');
  assert.deepEqual(s({ startRound: null, endRound: 2 }), [{ field: 'interval', code: 'missing' }]);
});

test('validation: per-team and per-player voice and team visibility are checked', () => {
  const roster = [{ steamId: '7656' }];
  const base = () => defaultExportSettings({ rounds: ROUNDS, players: roster });
  const v = (f) => validateExportSettings({ ...base(), ...f }, { rounds: ROUNDS, players: roster });
  const copy = base();
  assert.deepEqual(v({ voice: { ...copy.voice, teams: { ...copy.voice.teams, t: { level: 1.2, muted: false } } } }), [{ field: 'voice.teams.t.level', code: 'range' }]);
  assert.deepEqual(v({ voice: { ...copy.voice, players: { 7656: { level: 0.5, muted: 1 } } } }), [{ field: 'voice.players.7656.muted', code: 'invalid' }]);
  assert.deepEqual(v({ voice: { ...copy.voice, players: {} } }), [{ field: 'voice.players.7656', code: 'missing' }]);
  assert.deepEqual(v({ visibility: { teams: { ct: false, t: 'no' } } }), [{ field: 'visibility.teams.t', code: 'invalid' }]);
  assert.deepEqual(v({ overlays: { ...copy.overlays, drops: { guns: true, util: true, kits: 0 } } }), [{ field: 'overlays.drops.kits', code: 'invalid' }]);
});

test('validation: volume is 0..1 and every flag is a boolean', () => {
  const v = (patch) => validateExportSettings({ ...defaultExportSettings({ rounds: ROUNDS }), ...patch });
  assert.deepEqual(v({ volume: { ...defaultExportSettings().volume, guns: 1.5 } }), [{ field: 'volume.guns', code: 'range' }]);
  assert.deepEqual(v({ volume: { ...defaultExportSettings().volume, c4: -0.1 } }), [{ field: 'volume.c4', code: 'range' }]);
  assert.deepEqual(v({ skipFreeze: 'yes' }), [{ field: 'skipFreeze', code: 'invalid' }]);
  assert.deepEqual(v({ overlays: { ...defaultExportSettings().overlays, chat: 1 } }), [{ field: 'overlays.chat', code: 'invalid' }]);
  assert.deepEqual(v({ spatialAudio: 'loud' }), [{ field: 'spatialAudio', code: 'invalid' }]);
  assert.deepEqual(validateExportSettings(null), [{ field: 'settings', code: 'invalid' }]);
});

test('serialize then parse round-trips a valid object exactly', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.interval = { startRound: 2, endRound: 3 };
  s.fps = 90;
  s.resolution = 'hd';
  s.speed = 0.5;
  s.overlays.chat = true;
  s.overlays.drops.kits = true;
  s.visibility.teams.t = false;
  s.voice.teams.ct = { level: 0.4, muted: true };
  s.volume.voice = 0.35;
  s.muted.footsteps = false;
  s.playerCards = false;
  s.spatialAudio = 'off';
  const wire = JSON.parse(JSON.stringify(serializeExportSettings(s)));
  assert.deepEqual(parseExportSettings(wire), s);
  assert.deepEqual(validateExportSettings(parseExportSettings(wire)), []);
});

test('serialize writes canonical fields only (drops extras, keeps the overlay token set)', () => {
  const s = { ...defaultExportSettings({ rounds: ROUNDS }), extra: 'x' };
  const out = serializeExportSettings(s);
  assert.equal('extra' in out, false);
  assert.deepEqual(Object.keys(out.overlays), [...EXPORT_OVERLAY_TOKENS, 'drops']);
});

test('parse falls back per field and never throws on junk', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  assert.deepEqual(parseExportSettings(undefined, fallback), fallback);
  assert.deepEqual(parseExportSettings('nope', fallback), fallback);
  const p = parseExportSettings({ fps: 45, speed: 2, volume: { voice: 9, guns: 0.2 } }, fallback);
  assert.equal(p.fps, 60, 'an unlisted fps (45) falls back to the default 60');
  assert.equal(p.speed, 2);
  assert.equal(p.volume.voice, fallback.volume.voice);
  assert.equal(p.volume.guns, 0.2);
  const q = parseExportSettings({ voice: { teams: { t: { level: 7 } }, players: { 999: { level: 0.1 } } }, overlays: { drops: { util: true } } }, fallback);
  assert.deepEqual(q.voice.teams.t, fallback.voice.teams.t, 'out-of-range team level falls back');
  assert.deepEqual(q.voice.players, {}, 'a steam id outside the roster is dropped');
  assert.equal(q.overlays.drops.util, true);
});

test('exportPixelSize maps the six resolutions in selector order, with the owner labels', () => {
  assert.deepEqual(Object.keys(EXPORT_RESOLUTIONS), ['sd', 'hd', 'fhd', 'qhd', 'uhd4k']);
  assert.deepEqual(exportPixelSize({ resolution: 'sd' }), { width: 720, height: 480 });
  assert.deepEqual(exportPixelSize({ resolution: 'hd' }), { width: 1280, height: 720 });
  assert.deepEqual(exportPixelSize({ resolution: 'fhd' }), { width: 1920, height: 1080 });
  assert.deepEqual(exportPixelSize({ resolution: 'qhd' }), { width: 2560, height: 1440 });
  assert.deepEqual(exportPixelSize({ resolution: 'uhd4k' }), { width: 3840, height: 2160 });
  assert.equal(exportPixelSize({ resolution: '480p' }), undefined, '480p is gone');
  assert.equal(exportPixelSize({ resolution: '1080p' }), undefined, '1080p is gone (saved as the old key, it loads as fhd)');
});

test('the resolution and fps choices: EXPORT_FPS is 30, 60, 90 and the defaults are fhd and 60', () => {
  assert.deepEqual(EXPORT_FPS, [30, 60, 90]);
  assert.equal(EXPORT_RESOLUTION_DEFAULT, 'fhd');
  assert.equal(EXPORT_FPS_DEFAULT, 60);
});

test('a saved settings object with an old resolution key (480p, 720p, 1080p) loads as the default fhd', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  for (const old of ['480p', '720p', '1080p']) {
    const parsed = parseExportSettings({ resolution: old }, fallback);
    assert.equal(parsed.resolution, 'fhd', old);
    assert.deepEqual(validateExportSettings(parsed, { rounds: ROUNDS }), [], old);
  }
  assert.equal(parseExportSettings({ fps: 30 }, fallback).fps, 30);
  assert.equal(parseExportSettings({ fps: 90 }, fallback).fps, 90);
  assert.equal(parseExportSettings({ fps: 45 }, fallback).fps, 60, 'an unlisted fps loads as the default 60');
});

test('bitrate at 60 fps per size: the default formula w*h*60*0.1 (standard), with no caps', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  const expected = {
    sd: 2073600,
    hd: 5529600,
    fhd: 12441600,
    qhd: 22118400,
    uhd4k: 49766400,
  };
  for (const [key, bps] of Object.entries(expected)) {
    const { width, height } = EXPORT_RESOLUTIONS[key];
    assert.equal(bitrateFor({ ...s, bitrate: 'standard' }, width, height, 60), bps, key);
  }
});

test('playerVoiceMuted: a team mute mutes its members, an unmuted team keeps each member own mute', () => {
  const s = defaultExportSettings({ players: [{ steamId: '765' }, { steamId: '7' }] });
  assert.equal(playerVoiceMuted(s, '765', 'ct'), false);
  s.voice.teams.ct.muted = true;
  assert.equal(playerVoiceMuted(s, '765', 'ct'), true, 'team mute mutes the member');
  assert.equal(playerVoiceMuted(s, '7', 't'), false, 'the other team is unaffected');
  assert.equal(s.voice.players['765'].muted, false, 'the team mute does not rewrite the member flag');
  s.voice.teams.ct.muted = false;
  s.voice.players['765'].muted = true;
  assert.equal(playerVoiceMuted(s, '765', 'ct'), true, 'an unmuted team keeps the own mute');
  assert.equal(playerVoiceMuted(s, '7', 'ct'), false, 'only that member is muted');
  assert.equal(playerVoiceMuted(s, '7', null), false, 'no team: the player flag alone');
});

test('the export has no quality setting: the settings object carries no quality key', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  assert.equal('quality' in s, false);
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), []);
});

test('a saved settings object with the retired quality keys loads and ignores them', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  const saved = JSON.parse(JSON.stringify(fallback));
  saved.quality = { backdrop: false, edgeTrim: 'wide', roundEdges: false, highQualityScaling: true };
  const parsed = parseExportSettings(saved, fallback);
  assert.equal('quality' in parsed, false);
  assert.deepEqual(parsed, fallback);
  assert.deepEqual(validateExportSettings(parsed, { rounds: ROUNDS }), []);
  assert.equal('quality' in parseExportSettings({ quality: 'nope' }, fallback), false);
});

test('serialize writes no quality key', () => {
  const out = serializeExportSettings(defaultExportSettings({ rounds: ROUNDS }));
  assert.equal('quality' in out, false);
  assert.equal(out.resolution, 'fhd');
});

test('bitrate: defaults to standard, and the offered values are low, standard and high', () => {
  assert.equal(defaultExportSettings().bitrate, 'standard');
  assert.deepEqual(EXPORT_BITRATES, ['low', 'standard', 'high']);
});

test('bitrate: validation rejects a value outside the list', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.bitrate = 'ultra';
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), [{ field: 'bitrate', code: 'invalid' }]);
});

test('bitrate: parse falls back to standard on an unknown or missing value', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  assert.equal(parseExportSettings({ bitrate: 'ultra' }, fallback).bitrate, 'standard');
  assert.equal(parseExportSettings({ bitrate: 2 }, fallback).bitrate, 'standard');
  assert.equal(parseExportSettings({}, fallback).bitrate, 'standard');
  assert.equal(parseExportSettings({ bitrate: 'high' }, fallback).bitrate, 'high');
});

test('bitrate: serialize writes it right after fps, in canonical order', () => {
  const out = serializeExportSettings(defaultExportSettings({ rounds: ROUNDS }));
  const keys = Object.keys(out);
  assert.equal(out.bitrate, 'standard');
  assert.equal(keys.indexOf('bitrate'), keys.indexOf('fps') + 1);
  assert.equal(keys.indexOf('encoderQuality'), keys.indexOf('bitrate') + 1);
  assert.equal(keys.indexOf('interval'), keys.indexOf('encoderQuality') + 1);
});

test('encoderQuality: defaults to best, and the offered values are best and faster', () => {
  assert.equal(defaultExportSettings().encoderQuality, 'best');
  assert.deepEqual(EXPORT_ENCODER_QUALITIES, ['best', 'faster']);
});

test('encoderQuality: validation rejects a value outside the list', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.encoderQuality = 'ultra';
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), [{ field: 'encoderQuality', code: 'invalid' }]);
});

test('encoderQuality: parse falls back to best on an unknown or missing value', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  assert.equal(parseExportSettings({ encoderQuality: 'realtime' }, fallback).encoderQuality, 'best');
  assert.equal(parseExportSettings({ encoderQuality: 1 }, fallback).encoderQuality, 'best');
  assert.equal(parseExportSettings({}, fallback).encoderQuality, 'best');
  assert.equal(parseExportSettings({ encoderQuality: 'faster' }, fallback).encoderQuality, 'faster');
});

test('encoderLatencyMode: best is quality, faster is realtime, and an unknown value is quality', () => {
  assert.equal(encoderLatencyMode({ encoderQuality: 'best' }), 'quality');
  assert.equal(encoderLatencyMode({ encoderQuality: 'faster' }), 'realtime');
  assert.equal(encoderLatencyMode(defaultExportSettings({ rounds: ROUNDS })), 'quality');
  assert.equal(encoderLatencyMode({ encoderQuality: 'ultra' }), 'quality');
  assert.equal(encoderLatencyMode({}), 'quality');
});

test('bitrateFor: standard equals defaultVideoBitrate exactly, at every size and rate', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  for (const [w, h, fps] of [[1920, 1080, 30], [1920, 1080, 60], [1280, 720, 30], [854, 480, 30], [320, 240, 10]]) {
    assert.equal(bitrateFor(s, w, h, fps), defaultVideoBitrate(w, h, fps), `${w}x${h}@${fps}`);
  }
});

test('bitrateFor: 1080p30 is 3110400 low, 6220800 standard, 12441600 high', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  const at = (b) => bitrateFor({ ...s, bitrate: b }, 1920, 1080, 30);
  assert.equal(at('low'), 3110400);
  assert.equal(at('standard'), 6220800);
  assert.equal(at('high'), 12441600);
});

test('bitrateFor: low and high scale the default by 0.5 and 2, and low never drops below the 500000 floor', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  const base = defaultVideoBitrate(1280, 720, 60);
  assert.equal(bitrateFor({ ...s, bitrate: 'low' }, 1280, 720, 60), Math.round(base * 0.5));
  assert.equal(bitrateFor({ ...s, bitrate: 'high' }, 1280, 720, 60), Math.round(base * 2));
  // A tiny frame: the default is already at the floor, so low would be 250000 without it.
  const tiny = { ...s, bitrate: 'low' };
  assert.equal(bitrateFor(tiny, 320, 240, 10), 500000);
  assert.equal(bitrateFor({ ...s, bitrate: 'high' }, 320, 240, 10), 1000000);
});

test('bitrateFor: an unknown bitrate value resolves as standard', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  assert.equal(bitrateFor({ ...s, bitrate: 'ultra' }, 1920, 1080, 30), 6220800);
  assert.equal(bitrateFor({}, 1920, 1080, 30), 6220800);
});

// Container, migration and the popup's bitrate labels.

// A settings object as the retired VP9/WebM era wrote it: no container key, the
// same bitrate and encoderQuality values, and the retired quality key.
function retiredEraSettings(rounds) {
  const s = defaultExportSettings({ rounds });
  const old = JSON.parse(JSON.stringify(serializeExportSettings(s)));
  delete old.container;
  old.bitrate = 'high';
  old.encoderQuality = 'faster';
  old.quality = { backdrop: false, edgeTrim: 'wide', roundEdges: false, highQualityScaling: true };
  return { old, s };
}

test('container: mp4 (H.264 + AAC) is the only container', () => {
  assert.deepEqual(EXPORT_CONTAINERS, ['mp4']);
  assert.equal(defaultExportSettings({ rounds: ROUNDS }).container, 'mp4');
  assert.equal(exportExtension(defaultExportSettings({ rounds: ROUNDS })), 'mp4');
  assert.equal(exportExtension({ container: 'webm' }), 'mp4', 'a retired webm container names mp4');
  assert.equal(exportExtension({ container: 'avi' }), 'mp4', 'an unknown container names the default');
  assert.equal(exportExtension({}), 'mp4');
});

test('destination: only a path ending in .mp4 (any case) is accepted', () => {
  assert.equal(isExportDestination('/x/out.mp4'), true);
  assert.equal(isExportDestination('C:\\out\\a.MP4'), true);
  assert.equal(isExportDestination('/x/out.webm'), false);
  assert.equal(isExportDestination('/x/out'), false);
  assert.equal(isExportDestination('/x/out.mp4.webm'), false);
  assert.equal(isExportDestination(''), false);
  assert.equal(isExportDestination(null), false);
});

test('container: validation rejects an unknown container; serialize writes it first', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.container = 'avi';
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), [{ field: 'container', code: 'invalid' }]);
  const out = serializeExportSettings(defaultExportSettings({ rounds: ROUNDS }));
  assert.equal(Object.keys(out)[0], 'container');
});

test('migration: a pre-container saved settings object (no container) loads as mp4 with its values unchanged', () => {
  const { old, s } = retiredEraSettings(ROUNDS);
  const parsed = parseExportSettings(old, s);
  assert.equal(parsed.container, 'mp4', 'saved objects carry no container: they export as the new default');
  assert.equal(parsed.bitrate, 'high', 'bitrate values are kept as they were');
  assert.equal(parsed.encoderQuality, 'faster', 'encoder quality values are kept as they were');
  assert.equal('quality' in parsed, false, 'the retired quality key is dropped');
  assert.deepEqual(validateExportSettings(parsed, { rounds: ROUNDS }), []);
});

test('migration: a saved webm container loads as mp4 (webm is retired) without throwing', () => {
  const { old, s } = retiredEraSettings(ROUNDS);
  const parsed = parseExportSettings({ ...old, container: 'webm' }, s);
  assert.equal(parsed.container, 'mp4');
  assert.deepEqual(validateExportSettings(parsed, { rounds: ROUNDS }), []);
  assert.equal(parseExportSettings({ ...old, container: 'mov' }, s).container, 'mp4', 'an unknown saved container falls back to mp4');
});

test('migration: the old bitrate and encoder quality values keep their exact mapping', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  for (const b of ['low', 'standard', 'high']) {
    assert.equal(bitrateFor({ ...s, bitrate: b }, 1920, 1080, 30), bitrateFor(parseExportSettings({ bitrate: b }, s), 1920, 1080, 30));
  }
  assert.equal(encoderLatencyMode(parseExportSettings({ encoderQuality: 'best' }, s)), 'quality');
  assert.equal(encoderLatencyMode(parseExportSettings({ encoderQuality: 'faster' }, s)), 'realtime');
});

test('bitrateMbps: the popup labels show the H.264 target rate of each choice at the settings size', () => {
  const s = { ...defaultExportSettings({ rounds: ROUNDS }), resolution: 'fhd', fps: 30 };
  assert.equal(bitrateMbps(s, 'low'), 3.1);
  assert.equal(bitrateMbps(s, 'standard'), 6.2);
  assert.equal(bitrateMbps(s, 'high'), 12.4);
  const s720 = { ...s, resolution: 'hd', fps: 60 };
  assert.equal(bitrateMbps(s720, 'standard'), Math.round(bitrateFor({ bitrate: 'standard' }, 1280, 720, 60) / 100000) / 10);
});

test('bitrate tiers at 90 fps: every size takes half, standard and double of the default formula', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  for (const key of Object.keys(EXPORT_RESOLUTIONS)) {
    const { width, height } = EXPORT_RESOLUTIONS[key];
    const base = defaultVideoBitrate(width, height, 90);
    assert.equal(bitrateFor({ ...s, bitrate: 'standard' }, width, height, 90), base, `${key} standard`);
    assert.equal(bitrateFor({ ...s, bitrate: 'low' }, width, height, 90), Math.round(base * 0.5), `${key} low`);
    assert.equal(bitrateFor({ ...s, bitrate: 'high' }, width, height, 90), Math.round(base * 2), `${key} high`);
  }
  // 4K at 90 fps is the largest default: 3840 * 2160 * 90 * 0.1 = 74649600.
  assert.equal(bitrateFor({ ...s, bitrate: 'standard' }, 3840, 2160, 90), 74649600);
});

test('bitrateMbps: 4K at 90 fps shows the three tiers as 37.3, 74.6 and 149.3 Mbps', () => {
  const s = { ...defaultExportSettings({ rounds: ROUNDS }), resolution: 'uhd4k', fps: 90 };
  assert.equal(bitrateMbps(s, 'low'), 37.3);
  assert.equal(bitrateMbps(s, 'standard'), 74.6);
  assert.equal(bitrateMbps(s, 'high'), 149.3);
});

test('team hiding is exclusive: setHiddenTeam hides one team or none, never both', () => {
  const base = defaultExportSettings().visibility;
  assert.deepEqual(base, { teams: { ct: true, t: true } }, 'default shows both');
  assert.equal(hiddenTeamOf({ visibility: base }), null);
  const hideCt = setHiddenTeam(base, 'ct');
  assert.deepEqual(hideCt.teams, { ct: false, t: true });
  assert.equal(hiddenTeamOf({ visibility: hideCt }), 'ct');
  // hiding the other team swaps the hidden one; it does not hide both
  const hideT = setHiddenTeam(hideCt, 't');
  assert.deepEqual(hideT.teams, { ct: true, t: false });
  assert.equal(hiddenTeamOf({ visibility: hideT }), 't');
  assert.deepEqual(setHiddenTeam(hideT, null).teams, { ct: true, t: true }, 'Show Both Teams');
  for (const v of [base, hideCt, hideT, setHiddenTeam(hideT, null)]) {
    assert.ok(Object.values(v.teams).some((x) => x === true), 'at least one team is shown');
  }
});

test('a saved setting with both teams hidden (older shape) loads as none hidden, and validates', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  const raw = JSON.parse(JSON.stringify(serializeExportSettings({ ...s, visibility: { teams: { ct: false, t: false } } })));
  const loaded = parseExportSettings(raw, s);
  assert.deepEqual(loaded.visibility, { teams: { ct: true, t: true } });
  assert.equal(hiddenTeamOf(loaded), null);
  assert.deepEqual(validateExportSettings(loaded, { rounds: ROUNDS }), []);
  // one hidden team in an older save loads as that one team
  const one = parseExportSettings({ visibility: { teams: { ct: false, t: true } } }, s);
  assert.deepEqual(one.visibility.teams, { ct: false, t: true });
});

test('validation rejects both teams hidden (not a reachable state)', () => {
  const s = { ...defaultExportSettings({ rounds: ROUNDS }), visibility: { teams: { ct: false, t: false } } };
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), [{ field: 'visibility.teams', code: 'invalid' }]);
});

test('the map detail keys are the export steps at least Full HD wide, with the export labels', () => {
  assert.deepEqual(MAP_DETAIL_KEYS, ['sd', 'hd', 'fhd', 'qhd', 'uhd4k']);
  for (const key of MAP_DETAIL_KEYS) assert.ok(EXPORT_RESOLUTION_LABEL_KEYS[key], `label of ${key}`);
});

test('the render resolution: fhd is the default, the three steps from fhd up; unknown reads as the default', () => {
  assert.deepEqual(MAP_DETAIL_KEYS, ['sd', 'hd', 'fhd', 'qhd', 'uhd4k']);
  assert.equal(MAP_DETAIL_DEFAULT, 'fhd');
  for (const key of MAP_DETAIL_KEYS) assert.equal(mapDetailKey(key), key);
  assert.equal(mapDetailKey('radar'), 'fhd', 'radar is no longer a render resolution');
  for (const bad of [undefined, null, '', 'FHD', 7]) assert.equal(mapDetailKey(bad), 'fhd', String(bad));
  // the render's units per px: the Go numbers (1.40 at fhd, 2.10 at hd, 3.7333 at sd, 0.70 at uhd4k)
  assert.ok(Math.abs(mapDetailUpp('fhd') - 1.4) < 1e-12);
  assert.ok(Math.abs(mapDetailUpp('hd') - 2.1) < 1e-12);
  assert.ok(Math.abs(mapDetailUpp('sd') - (1.4 * 1920) / 720) < 1e-12);
  assert.ok(Math.abs(mapDetailUpp('uhd4k') - 0.7) < 1e-12);
  // the condition: finer than the game radar only; equal and coarser refused; unknown radar allowed
  assert.equal(mapDetailAllowed('sd', 4.0), true, 'sd on a 4.00 radar');
  assert.equal(mapDetailAllowed('sd', 3.7333333333333334), false, 'sd on an sd-sized radar is equal');
  assert.equal(mapDetailAllowed('hd', 2.0), false, 'hd on a coarser radar');
  assert.equal(mapDetailAllowed('hd', 4.4), true, 'hd on a dust2 radar');
  assert.equal(mapDetailAllowed('fhd', 1.4), false, 'fhd on a 1.40 radar is equal');
  assert.equal(mapDetailAllowed('sd', undefined), true, 'a read without the radar detail is allowed');
  assert.equal(mapDetailAllowed('sd', 0), true, 'a zero radar detail is unknown and allowed');
});

// --- The remembered export choices (replay.export_settings) ------------------------

test('the remembered part is the export-only choices and nothing tied to a match, team or player', () => {
  const s = defaultExportSettings({ rounds: ROUNDS, players: [{ steamId: '7656' }] });
  const r = rememberedExportSettings(s);
  assert.deepEqual(Object.keys(r).sort(), [...EXPORT_REMEMBERED_FIELDS].sort());
  for (const k of ['interval', 'visibility', 'voice']) assert.ok(!(k in r), k);
  for (const k of ['volume', 'muted', 'skipFreeze', 'spatialAudio']) assert.ok(k in r, k);
});

test('a remembered choice survives the round trip through the stored text', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.resolution = 'qhd';
  s.fps = 90;
  s.bitrate = 'high';
  s.overlays.trails = false;
  s.speed = 2;
  s.skipFreeze = true;
  s.spatialAudio = 'off';
  s.volume.voice = 0.3;
  s.muted.guns = true;
  const text = JSON.stringify(rememberedExportSettings(s));
  const next = applyRememberedExportSettings(decodeRememberedExportSettings(text), defaultExportSettings({ rounds: ROUNDS }));
  assert.equal(next.resolution, 'qhd');
  assert.equal(next.fps, 90);
  assert.equal(next.bitrate, 'high');
  assert.equal(next.overlays.trails, false);
  assert.equal(next.speed, 2);
  assert.equal(next.skipFreeze, true);
  assert.equal(next.spatialAudio, 'off');
  assert.equal(next.volume.voice, 0.3);
  assert.equal(next.muted.guns, true);
});

test('an open applies the remembered choices but keeps this match’s range, team and voice from the defaults', () => {
  const defaults = defaultExportSettings({ rounds: ROUNDS, players: [{ steamId: '7656' }] });
  const raw = { resolution: 'qhd', interval: { startRound: 1, endRound: 1 }, visibility: { teams: { ct: false, t: true } }, voice: { teams: { ct: { level: 0, muted: true } } } };
  const next = applyRememberedExportSettings(raw, defaults);
  assert.equal(next.resolution, 'qhd');
  assert.deepEqual(next.interval, defaults.interval);
  assert.deepEqual(next.visibility, defaults.visibility);
  assert.deepEqual(next.voice, defaults.voice);
});

test('an absent, broken or invalid stored value gives the defaults, and a bad field does not spoil the others', () => {
  const defaults = defaultExportSettings({ rounds: ROUNDS });
  assert.equal(decodeRememberedExportSettings(null), null);
  assert.equal(decodeRememberedExportSettings('{not json'), null);
  assert.equal(decodeRememberedExportSettings('[1]'), null);
  assert.deepEqual(applyRememberedExportSettings(null, defaults).resolution, defaults.resolution);
  const next = applyRememberedExportSettings({ resolution: 'nope', fps: 90 }, defaults);
  assert.equal(next.resolution, defaults.resolution);
  assert.equal(next.fps, 90);
});
