// exportprobe — the dev-only unattended export: probe parsing, the knob
// mapping (every knob off = the production renderer options; each knob on =
// its one intended change) and the probe's tick span.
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
  parseExportKnobs,
  probeExportSettings,
  probeExportSpan,
  exportRendererKnobOptions,
  EXPORT_PROBE_KNOB_DEFAULTS,
  EXPORT_BACKDROP_COLOR,
} = await import('./exportprobe.js');
const { exportRendererOptions, exportSceneInputs, EXPORT_RADAR_EDGE_INSET } = await import('./exportHost.js');
const { radarDeviceRect } = await import('./renderer.js');
const { defaultExportSettings } = await import('./exportSettings.js');

const OK = { matchId: '123', dest: '/home/u/out.webm' };
const clock = { now: () => 0 };
// The non-function part of the renderer options (the closures differ per call).
const data = (o) => Object.fromEntries(Object.entries(o).filter(([, v]) => typeof v !== 'function'));

test('probe text: bad JSON, a missing dest and a relative dest are refused', () => {
  assert.equal(parseExportProbeText('{nope').ok, false);
  assert.match(parseExportProbeText('{nope').error, /not JSON/);
  assert.equal(parseExportProbeText(JSON.stringify({ matchId: '1' })).ok, false);
  assert.match(parseExportProbeText(JSON.stringify({ matchId: '1' })).error, /dest is missing/);
  const rel = parseExportProbe({ matchId: '1', dest: 'out.webm' });
  assert.equal(rel.ok, false);
  assert.match(rel.error, /absolute/);
  assert.equal(parseExportProbe({ matchId: '1', dest: '/x/out.mp4' }).ok, false);
  assert.equal(parseExportProbe(null).ok, false);
  assert.equal(parseExportProbe([]).ok, false);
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

test('probe: a valid input carries the defaults for every knob (all off)', () => {
  const r = parseExportProbe({ matchId: 42, dest: 'C:\\out\\a.webm' });
  assert.equal(r.ok, true);
  assert.equal(r.probe.matchId, '42');
  assert.deepEqual(r.probe.knobs, EXPORT_PROBE_KNOB_DEFAULTS);
});

test('knobs: unknown knobs and bad values are refused; absent knobs stay off', () => {
  assert.equal(parseExportKnobs({ backdrp: true }).ok, false);
  assert.equal(parseExportKnobs({ backdrop: 'yes' }).ok, false);
  assert.equal(parseExportKnobs({ edgeInset: 0.6 }).ok, false);
  assert.equal(parseExportKnobs({ resample: 'low' }).ok, false);
  assert.equal(parseExportKnobs({ roundRect: 0 }).ok, false);
  assert.deepEqual(parseExportKnobs(undefined).knobs, EXPORT_PROBE_KNOB_DEFAULTS);
  assert.deepEqual(parseExportKnobs({}).knobs, EXPORT_PROBE_KNOB_DEFAULTS);
});

test('knobs off: the export renderer options are the production options, unchanged', () => {
  const base = { width: 1280, height: 720, clock, theme: null };
  const prod = exportRendererOptions(base);
  assert.deepEqual(Object.keys(exportRendererOptions({ ...base, knobs: null })), Object.keys(prod));
  assert.deepEqual(data(exportRendererOptions({ ...base, knobs: null })), data(prod));
  assert.deepEqual(data(exportRendererOptions({ ...base, knobs: { ...EXPORT_PROBE_KNOB_DEFAULTS } })), data(prod));
  assert.equal(prod.radarEdgeInset, EXPORT_RADAR_EDGE_INSET);
  assert.deepEqual(exportRendererKnobOptions(null), {});
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS }), {});
});

test('knob backdrop on: an opaque stage colour under the radar, nothing else', () => {
  const o = exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, backdrop: true });
  assert.deepEqual(o, { radarBackdrop: EXPORT_BACKDROP_COLOR });
  assert.equal(EXPORT_BACKDROP_COLOR, '#0a0d12');
});

test('knob edgeInset on: the radar edge trim is the probe value (0 = no trim)', () => {
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, edgeInset: 0.01 }), { radarEdgeInset: 0.01 });
  assert.equal(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, edgeInset: 0 }).radarEdgeInset, 0);
  const o = exportRendererOptions({ width: 1, height: 1, clock, knobs: { ...EXPORT_PROBE_KNOB_DEFAULTS, edgeInset: 0.01 } });
  assert.equal(o.radarEdgeInset, 0.01);
});

test('knob roundRect off: the unrounded device edges; on (default) adds nothing', () => {
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, roundRect: false }), { radarRound: false });
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, roundRect: true }), {});
});

test('knob resample high: forced high-quality radar resampling', () => {
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, resample: 'high' }), { radarResample: 'high' });
  assert.deepEqual(exportRendererKnobOptions({ ...EXPORT_PROBE_KNOB_DEFAULTS, resample: null }), {});
});

test('the rounding knob: default rounds each edge once; roundRect false keeps the exact edges', () => {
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

test('exportSceneInputs takes no knob: the scene inputs are the same with or without a probe', () => {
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
  const s = probeExportSettings({ settings: { resolution: '720p', fps: 60 } }, { rounds, players: [] });
  assert.equal(s.resolution, '720p');
  assert.equal(s.fps, 60);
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
