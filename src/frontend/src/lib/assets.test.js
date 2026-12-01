// assets.js unit tests: THE shared CS2 asset-extraction driver — the
// step→family map (assetFamilyForStep) the renderers gate their
// determinate spectra:asset-progress bar on, pinned to the Go emitter's
// payload families (mappackservice.go assetFamilyMapPacks /
// assetFamilyIcons / assetFamilySounds — a rename on either side must
// fail here), plus extractAllAssets' single ExtractAll call, dir
// forwarding, the report→kind aggregation and the counts-only result line.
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

test('assetFamilyForStep: every step label maps to its Go-emitted payload family', () => {
  // The wire values are the Go consts in mappackservice.go — all three
  // families emit spectra:asset-progress through the one shared emitter.
  assert.equal(assets.assetFamilyForStep('map data'), 'map-packs');
  assert.equal(assets.assetFamilyForStep('icons'), 'icons');
  assert.equal(assets.assetFamilyForStep('sounds'), 'sounds');
  assert.equal(assets.assetFamilyForStep('weapon data'), 'weapons');
  // The finishing label is no family: the renderers show no bar or count for it.
  assert.equal(assets.assetFamilyForStep(assets.FINISHING_LABEL), '');
  // Unknown/empty step (before onStep fires, after the run ends) matches
  // no payload family → the renderers fall back to the indeterminate bar
  // (total 0 → StatusChip's animated bar, never a fabricated percentage).
  assert.equal(assets.assetFamilyForStep(''), '');
  assert.equal(assets.assetFamilyForStep('something else'), '');
});

test('extractAllAssets: one ExtractAll call, dir forwarded, counts-only result', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => fullRun();

  const steps = [];
  const out = await assets.extractAllAssets({
    dir: '/games/cs2',
    onStep: (label) => steps.push(label),
  });

  // No progress payload in this run: only the armed first kind is reported.
  assert.deepEqual(steps, ['map data']);
  assert.deepEqual(bindings.calls.map((c) => c.method), ['ExtractAll']);
  assert.deepEqual(bindings.calls[0].args, ['/games/cs2']);
  assert.equal(out.msg, 'Extracted 2 maps, 120 icons, 45 sounds, 62 weapons.');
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

  const steps = [];
  const out = await assets.extractAllAssets({ dir: '', onStep: (label) => steps.push(label) });

  // The map label is armed first and not repeated; the closes that are
  // followed by silence show Finishing rather than a stale family.
  assert.deepEqual(steps, ['map data', 'icons', 'sounds', assets.FINISHING_LABEL, 'weapon data', assets.FINISHING_LABEL]);
  assert.equal(out.error, '');
});

test('extractAllAssets: the icons count is the step count (map logos included)', async () => {
  bindings.resetCalls();
  // The Go icons step counts everything it wrote, map logos among them.
  bindings.handlers.ExtractAll = () => report([
    step('map packs', 1, [], ['de_mirage']),
    step('render geometry', 1),
    step('icons', 81),
    step('sounds', 45),
    step('weapons', 62),
  ]);

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, 'Extracted 1 map, 81 icons, 45 sounds, 62 weapons.');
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

test('extractAllAssets: onStep follows the progress families as the run advances', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => {
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 1, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'map-packs', stage: 'extract', done: 2, total: 2 });
    runtime.fire('spectra:asset-progress', { family: 'icons', stage: 'extract', done: 1, total: 3 });
    runtime.fire('spectra:asset-progress', { family: 'sounds', stage: 'extract', done: 1, total: 3 });
    return fullRun();
  };

  const steps = [];
  const out = await assets.extractAllAssets({ dir: '', onStep: (label) => steps.push(label) });

  // Each kind is armed once, on its first payload; the repeat map payload
  // does not re-arm it, and weapons (no payload) is never armed.
  assert.deepEqual(steps, ['map data', 'icons', 'sounds']);
  assert.equal(out.error, '');
});

test('extractAllAssets: a failed promote is an error, never a success message', async () => {
  bindings.resetCalls();
  bindings.handlers.ExtractAll = () => ({ ...fullRun(), promoteError: 'extract: could not apply the new data (previous data kept): rename' });

  const out = await assets.extractAllAssets({ dir: '' });

  assert.equal(out.msg, '');
  assert.match(out.error, /previous data kept/);
});
