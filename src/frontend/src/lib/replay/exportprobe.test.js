// exportprobe — the dev-only unattended export: probe parsing, the probe's tick
// span, and the production renderer options (fixed radar options, no knobs).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const {
  parseExportProbe,
  parseExportProbeText,
  probeExportSettings,
  probeExportSpan,
} = await import('./exportprobe.js');


const { exportRendererOptions, exportSceneInputs, EXPORT_RADAR_EDGE_INSET, EXPORT_BACKDROP_COLOR } = await import('./exportHost.js');
const { radarDeviceRect } = await import('./renderer.js');
const { defaultExportSettings } = await import('./exportSettings.js');

const OK = { matchId: '123', dest: '/home/u/out.mp4' };
const clock = { now: () => 0 };
// The non-function part of the renderer options (the closures differ per call).
const data = (o) => Object.fromEntries(Object.entries(o).filter(([, v]) => typeof v !== 'function'));

test('probe text: bad JSON, a missing dest and a relative dest are refused', () => {
  assert.equal(parseExportProbeText('{nope').ok, false);
  assert.match(parseExportProbeText('{nope').error, /not JSON/);
  assert.equal(parseExportProbeText(JSON.stringify({ matchId: '1' })).ok, false);
  assert.match(parseExportProbeText(JSON.stringify({ matchId: '1' })).error, /dest is missing/);
  const rel = parseExportProbe({ matchId: '1', dest: 'out.mp4' });
  assert.equal(rel.ok, false);
  assert.match(rel.error, /absolute/);
  assert.equal(parseExportProbe({ matchId: '1', dest: '/x/out.mp4' }).ok, true);
  assert.equal(parseExportProbe({ matchId: '1', dest: '/x/out.mkv' }).ok, false);
  assert.match(parseExportProbe({ matchId: '1', dest: '/x/out.mkv' }).error, /must end in \.mp4/);
  assert.equal(parseExportProbe(null).ok, false);
  assert.equal(parseExportProbe([]).ok, false);
});

test('probe: a .webm dest is refused (WebM is retired; only .mp4 exports)', () => {
  const r = parseExportProbe({ matchId: '1', dest: '/x/out.webm' });
  assert.equal(r.ok, false);
  assert.match(r.error, /must end in \.mp4/);
  assert.equal(parseExportProbe({ matchId: '1', dest: '/x/out.WEBM' }).ok, false);
  assert.equal(parseExportProbe({ matchId: '1', dest: '/x/out.mp4' }).ok, true);
});

test('probe: matchId must be digits; unknown keys and bad ticks are refused', () => {
  assert.equal(parseExportProbe({ ...OK, matchId: 'abc' }).ok, false);
  assert.equal(parseExportProbe({ ...OK, matchId: '' }).ok, false);
  assert.equal(parseExportProbe({ ...OK, extra: 1 }).ok, false);
  assert.equal(parseExportProbe({ ...OK, startTick: -1 }).ok, false);
  assert.equal(parseExportProbe({ ...OK, startTick: 10, endTick: 10 }).ok, false);
  assert.equal(parseExportProbe({ ...OK, secs: 0 }).ok, false);
  assert.equal(parseExportProbe({ ...OK, settings: [] }).ok, false);
});

test('probe: a valid input has no knobs; the retired knobs key is refused as an unknown key', () => {
  const r = parseExportProbe({ matchId: 42, dest: 'C:\\out\\a.mp4' });
  assert.equal(r.ok, true);
  assert.equal(r.probe.matchId, '42');
  assert.equal('knobs' in r.probe, false);
  assert.equal(parseExportProbe({ ...OK, knobs: {} }).ok, false);
  assert.match(parseExportProbe({ ...OK, knobs: { backdrop: true } }).error, /unknown key knobs/);
});

test('probe: pauseReplay is an optional boolean that defaults to false and is refused otherwise', () => {
  assert.equal(parseExportProbe(OK).probe.pauseReplay, false);
  assert.equal(parseExportProbe({ ...OK, pauseReplay: true }).probe.pauseReplay, true);
  assert.equal(parseExportProbe({ ...OK, pauseReplay: false }).probe.pauseReplay, false);
  const bad = parseExportProbe({ ...OK, pauseReplay: 'yes' });
  assert.equal(bad.ok, false);
  assert.match(bad.error, /pauseReplay must be true or false/);
  assert.equal(parseExportProbe({ ...OK, pauseReplay: 1 }).ok, false);
  assert.equal(parseExportProbeText(JSON.stringify({ ...OK, pauseReplay: true })).probe.pauseReplay, true);
});

test('production export renderer options: the fixed radar options only (edge trim 0.003, backdrop on)', () => {
  const base = { width: 1280, height: 720, clock, theme: null };
  const prod = exportRendererOptions(base);
  assert.deepEqual(data(prod), { theme: null, radarEdgeInset: EXPORT_RADAR_EDGE_INSET, radarBackdrop: EXPORT_BACKDROP_COLOR, radarTilesExact: true });
  assert.deepEqual(Object.keys(prod).sort(), ['clock', 'radarBackdrop', 'radarEdgeInset', 'radarTilesExact', 'theme', 'viewport']);
  assert.equal(prod.radarEdgeInset, 0.003);
  assert.equal(prod.radarBackdrop, '#0a0d12');
  assert.equal(prod.radarRound, undefined);
  assert.equal(prod.radarResample, undefined);
});

test('the backdrop colour is the stage colour (#0a0d12)', () => {
  assert.equal(EXPORT_BACKDROP_COLOR, '#0a0d12');
});

test('radar device rect: edges round once by default; round:false keeps the exact edges (renderer)', () => {
  const p = { offsetX: 10, offsetY: 0, width: 20, height: 10 };
  const geo = { cssW: 100, cssH: 50, cx: 0, cy: 0, s: 4 / 3, dpr: 1 };
  // The top edge is cssH/2 = 25; the far edges round once each.
  assert.deepEqual(radarDeviceRect(p, geo), [63, 25, 90, 38]);
  const exact = radarDeviceRect(p, { ...geo, round: false });
  assert.ok(Math.abs(exact[0] - (50 + 10 * (4 / 3))) < 1e-9);
  assert.ok(Math.abs(exact[2] - (50 + 30 * (4 / 3))) < 1e-9);
  assert.ok(Math.abs(exact[3] - (25 + 10 * (4 / 3))) < 1e-9);
  assert.ok(!Number.isInteger(exact[0]));
});

test('exportSceneInputs: the scene inputs are the same with or without a probe', () => {
  const settings = defaultExportSettings({ rounds: [{ number: 1 }], players: [] });
  const vi = { world: null };
  const a = exportSceneInputs(settings, vi);
  const b = exportSceneInputs(settings, { ...vi });
  assert.deepEqual(Object.keys(a).sort(), Object.keys(b).sort());
  assert.equal(a.cameraMode, 'smart');
  assert.equal(a.radarBackdrop, undefined);
  assert.equal(a.radarRound, undefined);
});

test('probe settings: unset fields take the dialog defaults; the probe overrides only what it names', () => {
  const rounds = [{ number: 1 }, { number: 2 }];
  const def = defaultExportSettings({ rounds, players: [] });
  const s = probeExportSettings({ settings: { resolution: 'hd', fps: 90 } }, { rounds, players: [] });
  assert.equal(s.resolution, 'hd');
  assert.equal(s.fps, 90);
  assert.equal(def.fps, 60, 'the dialog default fps is 60');
  assert.deepEqual(s.overlays, def.overlays);
  assert.deepEqual(s.interval, def.interval);
});

test('span: the start tick and secs give a span of that length; no probe span falls back to the round interval', () => {
  const rounds = [
    { number: 1, startTick: 0, endTick: 1000 },
    { number: 2, startTick: 1000, endTick: 2000 },
  ];
  const settings = defaultExportSettings({ rounds, players: [] });
  const lastTick = 1999;
  const span = probeExportSpan({ startTick: 500, secs: 10 }, settings, { rounds, tickRate: 64, lastTick });
  assert.deepEqual(span, { startTick: 500, endTick: 500 + 640 });
  // Clamped to the demo's end.
  assert.equal(probeExportSpan({ startTick: 1990, secs: 10 }, settings, { rounds, tickRate: 64, lastTick }).endTick, 2000);
  // A backwards span is refused, not guessed.
  assert.equal(probeExportSpan({ startTick: 1990, endTick: 1500 }, settings, { rounds, tickRate: 64, lastTick }), null);
  // No secs, no ticks: the round interval's span (the dialog's own).
  const whole = probeExportSpan({}, settings, { rounds, tickRate: 64, lastTick });
  assert.deepEqual(whole, { startTick: 0, endTick: 2000 });
});

test('the probe window switch and cancel check parse, and bad values are refused', () => {
  const ok = parseExportProbe({ matchId: '4', dest: '/x/out.mp4', window: true, cancelAfterFrames: 30 });
  assert.equal(ok.ok, true);
  assert.equal(ok.probe.window, true);
  assert.equal(ok.probe.cancelAfterFrames, 30);
  const defaults = parseExportProbe({ matchId: '4', dest: '/x/out.mp4' });
  assert.equal(defaults.probe.window, false, 'the single-window path is the default');
  assert.equal(defaults.probe.cancelAfterFrames, null);
  assert.equal(parseExportProbe({ matchId: '4', dest: '/x/out.mp4', window: 'yes' }).ok, false);
  assert.equal(parseExportProbe({ matchId: '4', dest: '/x/out.mp4', cancelAfterFrames: 0 }).ok, false);
  assert.equal(parseExportProbe({ matchId: '4', dest: '/x/out.mp4', cancelAfterFrames: 1.5 }).ok, false);
});

test('probe settings: every resolution key and fps 30, 60, 90 is kept; old keys and unlisted fps load as the defaults', () => {
  const rounds = [{ number: 1 }, { number: 2 }];
  const opts = { rounds, players: [] };
  for (const r of ['sd', 'hd', 'fhd', 'qhd', 'uhd4k', 'uhd8k']) {
    assert.equal(probeExportSettings({ settings: { resolution: r } }, opts).resolution, r, r);
  }
  for (const f of [30, 60, 90]) assert.equal(probeExportSettings({ settings: { fps: f } }, opts).fps, f, `fps ${f}`);
  for (const old of ['480p', '720p', '1080p']) {
    assert.equal(probeExportSettings({ settings: { resolution: old } }, opts).resolution, 'fhd', old);
  }
  assert.equal(probeExportSettings({ settings: { fps: 45 } }, opts).fps, 60, 'an unlisted fps loads as 60');
  assert.equal(probeExportSettings({}, opts).resolution, 'fhd', 'no settings: the dialog default fhd');
});
