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
  REPLAY_OPTION_FIELDS,
  EXPORT_SPEEDS,
  EXPORT_AUDIO_BUCKETS,
  EXPORT_VOLUME_DEFAULT,
} from './exportSettings.js';
import { UI_LAYER_TOKENS } from './uilayers.js';
import { installEsmDirHook } from '../../../test/esm-dir-hook.mjs';

// engine.js and sfx.js pull in the service layer (bindings), so the pins read them through the dir-import hook.
installEsmDirHook();
const { SPEEDS } = await import('./engine.js');
const { AUDIO_VOL_DEFAULT, FOOTSTEPS_VOL_DEFAULT, MUTE_DEFAULTS } = await import('./sfx.js');

const pathGet = (obj, path) => path.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj);

test('defaults: fps 30, 1080p, skip freeze on, smart camera, cards on, speed 1x', () => {
  const s = defaultExportSettings();
  assert.equal(s.fps, 30);
  assert.equal(s.resolution, '1080p');
  assert.equal(s.skipFreeze, true);
  assert.equal(s.speed, 1);
  assert.deepEqual(s.camera, { mode: 'smart', followSlot: null });
  assert.equal(s.playerCards, true);
  assert.equal(s.spatialAudio, 'attenuated');
});

test('defaults: overlays follow the fresh replay layers (score and feed on, others off)', () => {
  const o = defaultExportSettings().overlays;
  assert.deepEqual(o, { score: true, feed: true, chat: false, ctrl: false, trails: false });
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

test('defaults: interval is the loop range when set, else the round span, else unset', () => {
  const loop = { startTick: 100, endTick: 900 };
  const span = { startTick: 10, endTick: 5000 };
  assert.deepEqual(defaultExportSettings({ loop, span }).interval, loop);
  assert.deepEqual(defaultExportSettings({ span }).interval, span);
  assert.deepEqual(defaultExportSettings().interval, { startTick: null, endTick: null });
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
  // Overlays: one field per UI row the replay's popover owns.
  for (const t of UI_LAYER_TOKENS) {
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

test('a valid default with a span is valid; a bare default reports the interval as missing', () => {
  assert.deepEqual(validateExportSettings(defaultExportSettings({ span: { startTick: 0, endTick: 100 } })), []);
  assert.deepEqual(validateExportSettings(defaultExportSettings()), [{ field: 'interval', code: 'missing' }]);
});

test('validation: fps, resolution and speed must be on the offered lists', () => {
  const base = () => defaultExportSettings({ span: { startTick: 0, endTick: 100 } });
  const with30 = (f) => validateExportSettings({ ...base(), ...f });
  assert.deepEqual(with30({ fps: 25 }), [{ field: 'fps', code: 'invalid' }]);
  assert.deepEqual(with30({ fps: 60 }), []);
  assert.deepEqual(with30({ resolution: '4k' }), [{ field: 'resolution', code: 'invalid' }]);
  assert.deepEqual(with30({ resolution: '720p' }), []);
  assert.deepEqual(with30({ speed: 3 }), [{ field: 'speed', code: 'invalid' }]);
});

test('validation: interval order and integers', () => {
  const s = (iv) => validateExportSettings({ ...defaultExportSettings(), interval: iv });
  assert.deepEqual(s({ startTick: 50, endTick: 50 }), [{ field: 'interval', code: 'order' }]);
  assert.deepEqual(s({ startTick: 50, endTick: 10 }), [{ field: 'interval', code: 'order' }]);
  assert.deepEqual(s({ startTick: 1.5, endTick: 10 }), [{ field: 'interval', code: 'invalid' }]);
  assert.deepEqual(s({ startTick: -1, endTick: 10 }), [{ field: 'interval', code: 'invalid' }]);
  assert.deepEqual(s({ startTick: 0, endTick: 10 }), []);
});

test('validation: follow needs a player slot; other modes accept none', () => {
  const s = (camera) => validateExportSettings({ ...defaultExportSettings({ span: { startTick: 0, endTick: 9 } }), camera });
  assert.deepEqual(s({ mode: 'follow', followSlot: null }), [{ field: 'camera.followSlot', code: 'missing' }]);
  assert.deepEqual(s({ mode: 'follow', followSlot: 10 }), [{ field: 'camera.followSlot', code: 'range' }]);
  assert.deepEqual(s({ mode: 'follow', followSlot: 3 }), []);
  assert.deepEqual(s({ mode: 'smart', followSlot: null }), []);
  assert.deepEqual(s({ mode: 'orbit', followSlot: null }), [{ field: 'camera.mode', code: 'invalid' }]);
});

test('validation: volume is 0..1 and every flag is a boolean', () => {
  const span = { startTick: 0, endTick: 9 };
  const v = (patch) => validateExportSettings({ ...defaultExportSettings({ span }), ...patch });
  assert.deepEqual(v({ volume: { ...defaultExportSettings().volume, guns: 1.5 } }), [{ field: 'volume.guns', code: 'range' }]);
  assert.deepEqual(v({ volume: { ...defaultExportSettings().volume, c4: -0.1 } }), [{ field: 'volume.c4', code: 'range' }]);
  assert.deepEqual(v({ skipFreeze: 'yes' }), [{ field: 'skipFreeze', code: 'invalid' }]);
  assert.deepEqual(v({ overlays: { ...defaultExportSettings().overlays, chat: 1 } }), [{ field: 'overlays.chat', code: 'invalid' }]);
  assert.deepEqual(v({ spatialAudio: 'loud' }), [{ field: 'spatialAudio', code: 'invalid' }]);
  assert.deepEqual(validateExportSettings(null), [{ field: 'settings', code: 'invalid' }]);
});

test('serialize then parse round-trips a valid object exactly', () => {
  const s = defaultExportSettings({ span: { startTick: 12, endTick: 3400 } });
  s.fps = 60;
  s.resolution = '720p';
  s.speed = 0.5;
  s.camera = { mode: 'follow', followSlot: 4 };
  s.overlays.chat = true;
  s.volume.voice = 0.35;
  s.muted.footsteps = false;
  s.playerCards = false;
  s.spatialAudio = 'off';
  const wire = JSON.parse(JSON.stringify(serializeExportSettings(s)));
  assert.deepEqual(parseExportSettings(wire), s);
  assert.deepEqual(validateExportSettings(parseExportSettings(wire)), []);
});

test('serialize writes canonical fields only (drops extras, keeps the overlay token set)', () => {
  const s = { ...defaultExportSettings({ span: { startTick: 0, endTick: 5 } }), extra: 'x' };
  const out = serializeExportSettings(s);
  assert.equal('extra' in out, false);
  assert.deepEqual(Object.keys(out.overlays), UI_LAYER_TOKENS);
});

test('parse falls back per field and never throws on junk', () => {
  const fallback = defaultExportSettings({ span: { startTick: 0, endTick: 50 } });
  assert.deepEqual(parseExportSettings(undefined, fallback), fallback);
  assert.deepEqual(parseExportSettings('nope', fallback), fallback);
  const p = parseExportSettings({ fps: 45, speed: 2, volume: { voice: 9, guns: 0.2 }, camera: { mode: 'follow', followSlot: 99 } }, fallback);
  assert.equal(p.fps, 30);
  assert.equal(p.speed, 2);
  assert.equal(p.volume.voice, fallback.volume.voice);
  assert.equal(p.volume.guns, 0.2);
  assert.deepEqual(p.camera, { mode: 'follow', followSlot: fallback.camera.followSlot });
});

test('exportPixelSize maps the two resolutions', () => {
  assert.deepEqual(exportPixelSize({ resolution: '720p' }), { width: 1280, height: 720 });
  assert.deepEqual(exportPixelSize({ resolution: '1080p' }), { width: 1920, height: 1080 });
});
