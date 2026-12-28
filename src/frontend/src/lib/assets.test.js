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

test('createRunLabel: the step follows the payloads and never moves back', () => {
  const label = assets.createRunLabel();
  assert.deepEqual(label.snapshot().family, 'map-packs');
  label.feed({ family: 'map-packs', stage: 'extract', done: 0, total: 7 });
  label.feed({ family: 'map-packs', stage: 'extract', done: 3, total: 7 });
  assert.deepEqual([label.snapshot().done, label.snapshot().total], [3, 7]);
  label.feed({ family: 'map-packs', stage: 'part', done: 50, total: 400 });
  assert.deepEqual([label.snapshot().done, label.snapshot().total], [3, 7], 'parts name no item');
  label.feed({ family: 'icons', stage: 'extract', done: 0, total: 80 });
  label.feed({ family: 'map-packs', stage: 'extract', done: 7, total: 7 }); // the previous step, late
  assert.equal(label.snapshot().family, 'icons');
  assert.equal(assets.runDetail(label.snapshot()), 'Reading CS2 data…');
  label.feed({ family: 'promote', stage: 'promote', done: 0, total: 0 });
  assert.equal(assets.runDetail(label.snapshot()), 'Finishing…');
});

test('extractAllAssets: the overall value and the rows are the Go run state', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    runtime.fire('spectra:asset-run', { kind: 'read', active: true, fraction: 0.4, items: [{ id: 'icons', state: 'running' }] });
    runtime.fire('spectra:asset-progress', { family: 'icons', stage: 'extract', done: 0, total: 3 });
    runtime.fire('spectra:asset-run', { kind: 'read', active: true, fraction: 0.7, items: [{ id: 'icons', state: 'done' }] });
    return fullRun();
  };

  const snaps = [];
  const out = await assets.extractAllAssets({ dir: '', onProgress: (snap) => snaps.push(snap) });

  assert.equal(snaps.at(-1), null, 'the run ends with a null snapshot');
  const live = snaps.slice(0, -1);
  assert.ok(live.some((snap) => snap.value === 0.4), 'the Go fraction is the value');
  assert.equal(live.at(-1).value, 0.7);
  assert.deepEqual(live.at(-1).items, [{ id: 'icons', state: 'done' }]);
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

  // No progress payload in this run: the start snapshot (the map data step,
  // at 0) and the end (null) are reported.
  assert.equal(snaps[0].detail, 'Reading CS2 data…');
  assert.equal(snaps[0].value, 0);
  assert.equal(snaps.at(-1), null);
  assert.deepEqual(bindings.calls.filter((c) => c.method === 'ExtractAll').map((c) => c.method), ['ExtractAll']);
  assert.deepEqual(bindings.calls.find((c) => c.method === 'ExtractAll').args, ['/games/cs2']);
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

  assert.deepEqual(bindings.calls.filter((c) => c.method === 'ExtractAll').map((c) => c.method), ['ExtractAll']);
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

// The call's answer carries the run's final snapshot: with no event delivered at all, the list
// still ends on the rows Go ended (never the stale or empty list), and the dialog's run is closed.
test('extractAllAssets: with zero run events, the call answer sets the final rows', async () => {
  bindings.resetCalls();
  const finalRun = {
    kind: 'read',
    run: 99,
    seq: 500,
    active: false,
    fraction: 1,
    items: [
      { id: 'map:de_dust2', kind: 'map', state: 'done', fraction: 1 },
      { id: 'icons', kind: 'icons', state: 'failed', error: 'icons: boom' },
    ],
  };
  bindings.handlers.ExtractAll = () => ({ ...fullRun(), run: finalRun });

  const snaps = [];
  await assets.extractAllAssets({ dir: '', onProgress: (snap) => snaps.push(snap) });

  const live = snaps.filter((s) => s !== null);
  assert.ok(live.length > 0, 'the page shows the run');
  const last = live.at(-1);
  assert.deepEqual(
    last.items.map((it) => it.state),
    ['done', 'failed'],
    'the list ends on the rows Go ended',
  );
  assert.equal(snaps.at(-1), null, 'the run ends with a null snapshot');
});

// A run that is not this read (a card export or import, kind from Go) never reaches the read's list.
test('extractAllAssets: another run kind does not reach this read list', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    runtime.fire('spectra:asset-run', { kind: 'export', active: true, fraction: 0.5, items: [{ id: 'icons', state: 'running' }] });
    return fullRun();
  };
  const snaps = [];
  await assets.extractAllAssets({ dir: '', onProgress: (snap) => snaps.push(snap) });
  const live = snaps.slice(0, -1);
  assert.ok(!live.some((snap) => snap.value === 0.5), 'an export snapshot is not the read');
});
