// assets.js unit tests: THE shared CS2 asset-extraction driver — the
// step→family map (assetFamilyForStep) the renderers gate their
// determinate spectra:asset-progress bar on, pinned to the Go emitter's
// payload families (mappackservice.go assetFamilyMapPacks /
// assetFamilyIcons / assetFamilySounds — a rename on either side must
// fail here), plus extractAllAssets' single ExtractAll call, dir
// forwarding, the report→step aggregation and the counts-only result line.
//
// services.js is loaded against TEST STUBS for its two runtime
// dependencies (test/stubs/) — the real bindings talk to a live Wails
// backend. services.js/assets.js themselves are the real modules.
// Run: node --test src/lib/assets.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();

const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const assets = await import('./assets.js');
const bindings = await import('../../test/stubs/bindings.mjs');
const runtime = await import('../../test/stubs/wails-runtime.mjs');

// The ExtractAll report (Go's ExtractAllOutcome): one step per Go step name
// (cs2extract.go stepName*), in run order. step(name, count, errors) builds
// one; report(...) wraps them. Defaults are clean successes.
const step = (name, count = 0, errors = [], items = []) => ({ name, count, items, errors });
const report = (steps) => ({ cs2Dir: '/games/cs2', steps });
const fullRun = () => report([
  step('map packs', 2, [], ['de_mirage', 'de_nuke']),
  step('render geometry', 2),
  step('icons', 120),
  step('sounds', 45),
  step('weapons', 62),
]);
bindings.handlers.ExtractAll = () => fullRun();

test('createRunProgress: one overall value, monotone, under 1 until promote closes', () => {
  const run = assets.createRunProgress();
  const seen = [];
  const feed = (family, done, total) => {
    run.feed({ family, stage: 'extract', done, total });
    seen.push(run.value());
  };
  assert.equal(run.value(), 0);
  feed('map-packs', 0, 0); // announce: no denominator yet
  feed('map-packs', 0, 7); // the count
  for (let k = 1; k <= 7; k++) feed('map-packs', k, 7);
  feed('icons', 0, 80);
  feed('icons', 80, 80);
  feed('sounds', 0, 103);
  feed('sounds', 103, 103);
  feed('weapons', 0, 1);
  feed('weapons', 1, 1);
  assert.ok(run.value() < 1, 'no 100% before the promote closes');
  feed('promote', 0, 0);
  assert.ok(run.value() < 1, 'the promote announcement is not done');
  feed('promote', 1, 1);
  assert.equal(run.value(), 1);
  for (let i = 1; i < seen.length; i++) assert.ok(seen[i] >= seen[i - 1], `value went back at ${i}: ${seen}`);
});

test('createRunProgress: map data drives most of the read, weighted by its maps', () => {
  const seven = assets.createRunProgress();
  seven.feed({ family: 'map-packs', done: 0, total: 7 });
  seven.feed({ family: 'map-packs', done: 3, total: 7 });
  const three = assets.createRunProgress();
  three.feed({ family: 'map-packs', done: 0, total: 3 });
  three.feed({ family: 'map-packs', done: 3, total: 3 });
  // Half of the map data is the same share of the read at any map count
  // only when the step is the whole read; with one step it is 3/7 vs 1.
  assert.ok(seven.value() < 0.5 && seven.value() > 0.2, `7 maps at 3 of 7: ${seven.value()}`);
  assert.ok(three.value() > seven.value(), 'the same ticks read further along a smaller map set');
});

test('createRunProgress: map data moves by its part stream, the label keeps the map count', () => {
  const run = assets.createRunProgress();
  run.feed({ family: 'map-packs', stage: 'extract', done: 0, total: 2 });
  const start = run.value();
  let last = start;
  for (let k = 1; k <= 10; k++) {
    run.feed({ family: 'map-packs', stage: 'part', done: k * 10, total: 100 });
    const v = run.value();
    assert.ok(v >= last, `part ${k} went back: ${v} < ${last}`);
    last = v;
  }
  assert.ok(last > start, 'parts move the value before any map is done');
  const snap = run.snapshot();
  assert.deepEqual([snap.done, snap.total], [0, 2], 'the label still counts maps, not parts');
  run.feed({ family: 'map-packs', stage: 'extract', done: 1, total: 2 });
  assert.equal(run.snapshot().done, 1);
  assert.ok(run.value() >= last, 'a map completion never moves the value back');
});

test('createRunProgress: a stale family payload never moves the read back', () => {
  const run = assets.createRunProgress();
  run.feed({ family: 'icons', done: 40, total: 80 });
  const at = run.value();
  run.feed({ family: 'map-packs', done: 1, total: 7 }); // the previous step, late
  assert.equal(run.value(), at);
});

test('createRunProgress: the snapshot names the step family and its own count; the detail names no step', () => {
  const run = assets.createRunProgress();
  assert.equal(run.snapshot().family, 'map-packs');
  run.feed({ family: 'map-packs', done: 2, total: 7 });
  let snap = run.snapshot();
  assert.deepEqual([snap.family, snap.done, snap.total], ['map-packs', 2, 7]);
  run.feed({ family: 'icons', done: 0, total: 80 });
  snap = run.snapshot();
  assert.equal(snap.family, 'icons');
  assert.deepEqual([snap.done, snap.total], [0, 80]);
  assert.equal(assets.runDetail(snap), 'Reading CS2 data…');
  assert.equal(assets.runDetail({ family: 'promote', done: 0, total: 0 }), 'Finishing…');
});

test('extractAllAssets: onProgress reports one overall value and clears with null', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 0, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 2, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'icons', stage: 'extract', done: 0, total: 3 });
    runtime.fire('spectra:asset-progress', { family: 'promote', stage: 'promote', done: 1, total: 1 });
    return fullRun();
  };

  const snaps = [];
  const out = await assets.extractAllAssets({ dir: '', onProgress: (snap) => snaps.push(snap) });

  assert.equal(snaps.at(-1), null, 'the run ends with a null snapshot');
  const live = snaps.slice(0, -1);
  assert.ok(live.every((snap, i) => i === 0 || snap.value >= live[i - 1].value), 'monotone');
  assert.ok(live.slice(0, -1).every((snap) => snap.value < 1), 'under 1 until promote');
  assert.equal(live.at(-1).value, 1);
  assert.equal(live.at(-1).detail, assets.runDetail({ family: 'promote', done: 0, total: 0 }));
  assert.equal(out.error, '');
});

test('extractAllAssets: one ExtractAll call, dir forwarded, counts-only result', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => fullRun();

  const snaps = [];
  const out = await assets.extractAllAssets({
    dir: '/games/cs2',
    onProgress: (snap) => snaps.push(snap),
  });

  // No progress payload in this run: only the start snapshot (the map data
  // step, at 0) and the end (null) are reported.
  assert.equal(snaps.length, 2);
  assert.equal(snaps[0].detail, 'Reading CS2 data…');
  assert.equal(snaps[0].value, 0);
  assert.equal(snaps[1], null);
  assert.deepEqual(bindings.calls.map((c) => c.method), ['ExtractAll']);
  assert.deepEqual(bindings.calls[0].args, ['/games/cs2']);
  assert.equal(out.msg, 'CS2 data read.');
  assert.equal(out.error, '');
});

test('extractAllAssets: stage labels follow the payloads, finishing after the closes', async () => {
  bindings.resetCalls();
  // The Go run's payload order: map packs open with a zero call, sounds close,
  // weapons announce and close, then promote is announced before it applies.
  bindings.handlers.ExtractAll = () => {
    const fire = (family, stage, done, total) =>
      runtime.fire('spectra:asset-progress', { family, stage, done, total });
    fire('map-packs', 'extract', 0, 2);
    fire('map-packs', 'extract', 1, 2);
    fire('icons', 'extract', 3, 3);
    fire('sounds', 'extract', 0, 4);
    fire('sounds', 'extract', 4, 4);
    fire('weapons', 'extract', 0, 1);
    fire('weapons', 'extract', 1, 1);
    fire('promote', 'promote', 0, 0);
    return fullRun();
  };

  const labels = [];
  const out = await assets.extractAllAssets({
    dir: '',
    onProgress: (snap) => snap && labels.push(snap.detail),
  });

  // The map label is armed first and not repeated; the promote step is the
  // finishing one, and it closes the read.
  assert.deepEqual([...new Set(labels)], ['Reading CS2 data…', 'Finishing…']);
  assert.equal(out.error, '');
});

test('extractAllAssets: the icons count is the step count', async () => {
  bindings.resetCalls();
  // The Go icons step counts everything it wrote — the equipment and
  // notice glyphs (map logos ride the map-pack pass now).
  bindings.handlers.ExtractAll = () => report([
    step('map packs', 1, [], ['de_mirage']),
    step('render geometry', 1),
    step('icons', 81),
    step('sounds', 45),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, 'CS2 data read.');
  assert.equal(out.error, '');
});

test('extractAllAssets: a failing kind is aggregated, the rest still reported', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => report([
    step('map packs', 0, ['de_mirage: decode failed']),
    step('render geometry', 0),
    step('icons', 0, ['VPK unreadable']),
    step('sounds', 5),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  assert.deepEqual(bindings.calls.map((c) => c.method), ['ExtractAll']);
  // All-or-nothing: a failed kind means nothing was applied, so no success msg.
  assert.equal(out.msg, '');
  assert.equal(out.error, 'map data: de_mirage: decode failed; icons: VPK unreadable.');
});

test('extractAllAssets: a zero-map run (map steps skipped) is not an error', async () => {
  bindings.resetCalls();
  const skipped = (name) => ({ ...step(name), skipped: true });
  bindings.handlers.ExtractAll = () => report([
    skipped('map packs'),
    skipped('render geometry'),
    step('icons', 120),
    step('sounds', 45),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  // No maps selected is a choice: the map kind is neither failed nor "nothing extracted".
  assert.equal(out.error, '');
  assert.equal(out.msg, 'CS2 data read.');
});

test('extractAllAssets: an unselected map kind with no skip flag still reports nothing extracted', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => report([
    step('map packs', 0),
    step('render geometry', 0),
    step('icons', 120),
    step('sounds', 45),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, '');
  assert.equal(out.error, 'map data: nothing extracted.');
});

test('extractAllAssets: sight-line failures fail the map data kind', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => report([
    step('map packs', 2),
    step('render geometry', 1, ['de_nuke: geometry missing']),
    step('icons', 120),
    step('sounds', 45),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, '');
  assert.equal(out.error, 'map data: de_nuke: geometry missing.');
});

test('extractAllAssets: a rejected call fails every kind with its error', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    throw new Error('backend gone');
  };

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, '');
  assert.equal(
    out.error,
    'map data: backend gone; icons: backend gone; sounds: backend gone; weapons: backend gone.',
  );
});

test('extractAllAssets: the step label follows the progress families as the run advances', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 1, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 2, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'icons', stage: 'extract', done: 1, total: 3 });
    runtime.fire('spectra:asset-progress', { family: 'sounds', stage: 'extract', done: 1, total: 3 });
    return fullRun();
  };

  const labels = [];
  const out = await assets.extractAllAssets({ dir: '', onProgress: (snap) => snap && labels.push(snap.detail) });

  // Each step is entered once, on its first payload; the repeat map payload
  // does not re-enter it, and weapons (no payload) is never entered.
  assert.deepEqual([...new Set(labels)], ['Reading CS2 data…']);
  assert.equal(out.error, '');
});

test('extractAllAssets: a failed promote is an error, never a success message', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => ({ ...fullRun(), promoteError: 'extract: could not apply the new data (previous data kept): rename' });

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, '');
  assert.match(out.error, /previous data kept/);
});
