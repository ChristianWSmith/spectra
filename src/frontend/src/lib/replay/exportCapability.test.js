// exportCapability — the export window's question to the web view: which sizes
// and frame rates this machine can encode, and the nearest working choice.
// VideoEncoder is a fake here (Node has no WebCodecs). The fake answers
// isConfigSupported from a rule over the config it is given, so the probe and
// the sink are checked against the same answers.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { probeExportCapability, effectiveExportChoice, SIZE_KEYS } from './exportCapability.js';
import { createMp4Sink, h264Candidates } from './exportSink.mp4.js';
import {
  bitrateFor,
  defaultExportSettings,
  EXPORT_FPS,
  EXPORT_RESOLUTIONS,
} from './exportSettings.js';

// A fake encoder set. `supports(cfg)` decides each isConfigSupported answer;
// `throws` makes the check itself throw. The log keeps every question asked.
function fakeEncoders({ supports = () => true, throws = false, noVideo = false } = {}) {
  const log = { checks: [], configured: [] };
  class VideoEncoder {
    static async isConfigSupported(cfg) {
      log.checks.push(cfg);
      if (throws) throw new TypeError('isConfigSupported failed');
      return { supported: supports(cfg), config: cfg };
    }
    constructor(init) {
      this.init = init;
    }
    configure(cfg) {
      log.configured.push(cfg);
    }
    encode() {}
    flush() {
      return Promise.resolve();
    }
    close() {}
  }
  class VideoFrame {}
  const encoders = noVideo ? {} : { VideoEncoder, VideoFrame };
  return { encoders, log };
}

const SIZES = Object.keys(EXPORT_RESOLUTIONS);
// A table where every size and rate answers the given value.
const allTable = (v) => Object.fromEntries(SIZES.map((r) => [r, Object.fromEntries(EXPORT_FPS.map((f) => [f, v]))]));
// A rule that is true up to a width (the Linux WebKitGTK answer: up to 4096).
const upToWidth = (max) => (cfg) => cfg.width <= max;

test('all supported: every size and rate is on, and a supported choice is left as it is', async () => {
  const { encoders } = fakeEncoders({ supports: () => true });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.equal(probe.known, true);
  assert.deepEqual(probe.table, allTable(true));
  assert.deepEqual(effectiveExportChoice(probe.table, 'uhd4k', 90), { resolution: 'uhd4k', fps: 90 });
  assert.deepEqual(effectiveExportChoice(probe.table, 'hd', 30), { resolution: 'hd', fps: 30 });
});

test('only up to 1920 wide (an invented limit): the sizes above it are off at every rate, the choice falls to the largest size below', async () => {
  const { encoders } = fakeEncoders({ supports: upToWidth(1920) });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.equal(probe.known, true);
  for (const r of ['sd', 'hd', 'fhd']) assert.deepEqual(probe.table[r], { 30: true, 60: true, 90: true }, r);
  for (const r of ['qhd', 'uhd4k']) assert.deepEqual(probe.table[r], { 30: false, 60: false, 90: false }, r);
  assert.deepEqual(effectiveExportChoice(probe.table, 'uhd4k', 60), { resolution: 'fhd', fps: 60 }, 'the largest supported size not above 4K');
  assert.deepEqual(effectiveExportChoice(probe.table, 'fhd', 60), { resolution: 'fhd', fps: 60 }, 'a supported choice is kept');
});

test('nothing supported: every row is off and there is no effective choice', async () => {
  const { encoders } = fakeEncoders({ supports: () => false });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.equal(probe.known, true);
  assert.deepEqual(probe.table, allTable(false));
  assert.equal(effectiveExportChoice(probe.table, 'fhd', 60), null);
});

test('no VideoEncoder in the web view: the answer is unknown, so nothing is disabled', async () => {
  const { encoders } = fakeEncoders({ noVideo: true });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.deepEqual(probe, { known: false });
});

test('a check that throws: the answer is unknown, so nothing is disabled', async () => {
  const { encoders } = fakeEncoders({ throws: true });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.deepEqual(probe, { known: false });
});

test('a size that works at 30 fps but not at 90: 90 is off at that size, and a 90 choice falls to 60', async () => {
  const { encoders } = fakeEncoders({ supports: (cfg) => cfg.width <= 3840 && cfg.framerate <= 60 });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.deepEqual(probe.table.uhd4k, { 30: true, 60: true, 90: false });
  assert.deepEqual(probe.table.fhd, { 30: true, 60: true, 90: false }, 'the rule caps the rate at 60 at every size');
  assert.deepEqual(effectiveExportChoice(probe.table, 'uhd4k', 90), { resolution: 'uhd4k', fps: 60 });
});

test('a size that fails at 90 but works at 60 keeps the size: the frame rate alone falls back', async () => {
  const { encoders } = fakeEncoders({ supports: (cfg) => !(cfg.height >= 1440 && cfg.framerate === 90) });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  assert.equal(probe.table.qhd[90], false);
  assert.deepEqual(effectiveExportChoice(probe.table, 'qhd', 90), { resolution: 'qhd', fps: 60 });
});

test('a fallback is shown and used but the saved choice is not overwritten', async () => {
  const { encoders } = fakeEncoders({ supports: upToWidth(1920) });
  const probe = await probeExportCapability(defaultExportSettings(), { encoders });
  const settings = defaultExportSettings();
  settings.resolution = 'uhd4k';
  const before = JSON.stringify(settings);
  const eff = effectiveExportChoice(probe.table, settings.resolution, settings.fps);
  assert.equal(eff.resolution, 'fhd');
  assert.equal(JSON.stringify(settings), before, 'the settings object is unchanged by the lookup');
  assert.equal(settings.resolution, 'uhd4k', 'the stored choice comes back on a machine that supports it');
});

test('the probe asks with the bitrate the export would use, at every size and rate', async () => {
  const { encoders, log } = fakeEncoders({ supports: () => true });
  const settings = { ...defaultExportSettings(), bitrate: 'high', encoderQuality: 'faster' };
  await probeExportCapability(settings, { encoders });
  for (const r of SIZES) {
    for (const f of EXPORT_FPS) {
      const { width, height } = EXPORT_RESOLUTIONS[r];
      const asked = log.checks.filter((c) => c.width === width && c.height === height && c.framerate === f);
      // A size and rate no H.264 level carries is refused without a question.
      if (h264Candidates(width, height, f).length === 0) continue;
      assert.ok(asked.length > 0, `${r}@${f} was asked`);
      for (const c of asked) {
        assert.equal(c.bitrate, bitrateFor(settings, width, height, f), `${r}@${f} bitrate`);
        assert.equal(c.latencyMode, 'realtime', `${r}@${f} latency`);
      }
    }
  }
});

test('the probe and the sink never disagree: each size and rate is supported exactly when the sink would start', async () => {
  const supports = (cfg) => cfg.width <= 4096 && cfg.framerate <= 60;
  const { encoders } = fakeEncoders({ supports });
  const settings = defaultExportSettings();
  const probe = await probeExportCapability(settings, { encoders });
  for (const r of SIZE_KEYS) {
    for (const f of EXPORT_FPS) {
      const { width, height } = EXPORT_RESOLUTIONS[r];
      const { encoders: sinkEncoders } = fakeEncoders({ supports });
      let started = true;
      try {
        await createMp4Sink({
          width,
          height,
          fps: f,
          videoBitrate: bitrateFor(settings, width, height, f),
          latencyMode: 'quality',
          onData() {},
          encoders: sinkEncoders,
        });
      } catch {
        started = false;
      }
      assert.equal(probe.table[r][f], started, `${r}@${f}`);
    }
  }
});

test('effectiveExportChoice: a size that works only at 30 fps is still the choice, at 30 fps', () => {
  const table = allTable(false);
  table.hd = { 30: true, 60: false, 90: false };
  assert.deepEqual(effectiveExportChoice(table, 'fhd', 60), { resolution: 'hd', fps: 30 });
  assert.deepEqual(effectiveExportChoice(table, 'hd', 90), { resolution: 'hd', fps: 30 });
});
