// exportSettings.test.js — pins for the pure export settings model.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  defaultExportSettings,
  validateExportSettings,
  serializeExportSettings,
  parseExportSettings,
  exportPixelSize,
  playerVoiceMuted,
  REPLAY_OPTION_FIELDS,
  EXPORT_SPEEDS,
  EXPORT_AUDIO_BUCKETS,
  EXPORT_VOLUME_DEFAULT,
  EXPORT_OVERLAY_TOKENS,
  exportRoundNumbers,
  roundIntervalTicks,
  EXPORT_EDGE_TRIMS,
  EXPORT_QUALITY_DEFAULTS,
} from './exportSettings.js';
import { installEsmDirHook } from '../../../test/esm-dir-hook.mjs';

// engine.js and sfx.js pull in the service layer (bindings), so the pins read them through the dir-import hook.
installEsmDirHook();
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

test('defaults: fps 30, 1080p, skip freeze on, cards on, speed 1x', () => {
  const s = defaultExportSettings();
  assert.equal(s.fps, 30);
  assert.equal(s.resolution, '1080p');
  assert.equal(s.skipFreeze, true);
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
  assert.deepEqual(with30({ fps: 60 }), []);
  assert.deepEqual(with30({ resolution: '4k' }), [{ field: 'resolution', code: 'invalid' }]);
  assert.deepEqual(with30({ resolution: '720p' }), []);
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
  s.fps = 60;
  s.resolution = '720p';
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
  assert.equal(p.fps, 30);
  assert.equal(p.speed, 2);
  assert.equal(p.volume.voice, fallback.volume.voice);
  assert.equal(p.volume.guns, 0.2);
  const q = parseExportSettings({ voice: { teams: { t: { level: 7 } }, players: { 999: { level: 0.1 } } }, overlays: { drops: { util: true } } }, fallback);
  assert.deepEqual(q.voice.teams.t, fallback.voice.teams.t, 'out-of-range team level falls back');
  assert.deepEqual(q.voice.players, {}, 'a steam id outside the roster is dropped');
  assert.equal(q.overlays.drops.util, true);
});

test('exportPixelSize maps the three resolutions', () => {
  assert.deepEqual(exportPixelSize({ resolution: '720p' }), { width: 1280, height: 720 });
  assert.deepEqual(exportPixelSize({ resolution: '1080p' }), { width: 1920, height: 1080 });
  assert.deepEqual(exportPixelSize({ resolution: '480p' }), { width: 854, height: 480 });
  assert.equal(exportPixelSize({ resolution: '420p' }), undefined, '420p is gone');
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

test('quality defaults equal today\'s export: no backdrop, the standard trim, rounded edges, default scaling', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  assert.deepEqual(s.quality, { backdrop: false, edgeTrim: 'standard', roundEdges: true, highQualityScaling: false });
  assert.deepEqual(s.quality, EXPORT_QUALITY_DEFAULTS);
  assert.deepEqual(validateExportSettings(s, { rounds: ROUNDS }), []);
});

test('edge trim values are 0, 0.003 and 0.006 for off, standard and wide', () => {
  assert.deepEqual({ ...EXPORT_EDGE_TRIMS }, { off: 0, standard: 0.003, wide: 0.006 });
});

test('validation: quality flags are booleans and the edge trim is off, standard or wide', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.quality.backdrop = 'yes';
  s.quality.roundEdges = 1;
  s.quality.highQualityScaling = null;
  s.quality.edgeTrim = 'narrow';
  const fields = validateExportSettings(s, { rounds: ROUNDS }).map((e) => e.field);
  assert.deepEqual(fields.sort(), ['quality.backdrop', 'quality.edgeTrim', 'quality.highQualityScaling', 'quality.roundEdges']);
  const none = defaultExportSettings({ rounds: ROUNDS });
  none.quality = null;
  assert.deepEqual(validateExportSettings(none, { rounds: ROUNDS }).map((e) => e.field), ['quality']);
});

test('parse keeps valid quality values and falls back per field on bad ones', () => {
  const fallback = defaultExportSettings({ rounds: ROUNDS });
  const kept = parseExportSettings({ quality: { backdrop: true, edgeTrim: 'wide', roundEdges: false, highQualityScaling: true } }, fallback);
  assert.deepEqual(kept.quality, { backdrop: true, edgeTrim: 'wide', roundEdges: false, highQualityScaling: true });
  const bad = parseExportSettings({ quality: { backdrop: 'on', edgeTrim: 'huge', roundEdges: 0, highQualityScaling: 'yes' } }, fallback);
  assert.deepEqual(bad.quality, EXPORT_QUALITY_DEFAULTS);
  assert.deepEqual(parseExportSettings({ quality: 'nope' }, fallback).quality, EXPORT_QUALITY_DEFAULTS);
  assert.deepEqual(parseExportSettings({ quality: { edgeTrim: 'off' } }, fallback).quality, { ...EXPORT_QUALITY_DEFAULTS, edgeTrim: 'off' });
});

test('serialize writes the quality fields in canonical order', () => {
  const s = defaultExportSettings({ rounds: ROUNDS });
  s.quality.edgeTrim = 'off';
  const out = serializeExportSettings(s);
  assert.deepEqual(Object.keys(out.quality), ['backdrop', 'roundEdges', 'highQualityScaling', 'edgeTrim']);
  assert.equal(out.quality.edgeTrim, 'off');
});
