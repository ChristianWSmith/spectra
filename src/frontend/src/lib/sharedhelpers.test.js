// Tests for the shared helpers the built-ins import (helperdefs.js and builtins/match/panelhelpers.js):
// the reads, sorts, toggles and cell presentations that several panels now share.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';
import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';

// helperdefs.js reaches services.js, which loads the generated bindings: the stub stands in for it.
installEsmDirHook();
installRuneModuleHook();
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});
const {
  S, tickRateOf, dimKey, readAsReady, settledValue, sortedRoster, toList, parseJsonArray,
  toggleIn, filterSummary, replayAround, NODATA_READ, markBestFn, bestDimMarks, isBestDim,
} = await import('./helperdefs.js');
const {
  PENDING_READ, valueRead, unitRead, metricTitle, dimNumber, scalarOf, unitMax, valueOrNull,
} = await import('./builtins/match/panelhelpers.js');

test('tickRateOf keeps a positive stored rate and reads null (no data) otherwise, never 64', () => {
  assert.equal(tickRateOf(0), null);
  assert.equal(tickRateOf(-1), null);
  assert.equal(tickRateOf(128), 128);
});

test('toList and parseJsonArray shape a value into a list', () => {
  assert.deepEqual(toList(null), []);
  assert.deepEqual(toList('a'), ['a']);
  assert.deepEqual(toList(['a', 'b']), ['a', 'b']);
  assert.deepEqual(parseJsonArray('[1,2]'), [1, 2]);
  assert.deepEqual(parseJsonArray('not json'), []);
  assert.deepEqual(parseJsonArray('{"a":1}'), []);
  assert.deepEqual(parseJsonArray(null), []);
});

test('toggleIn adds an absent item and removes a present one', () => {
  assert.deepEqual(toggleIn([1, 2], 2), [1]);
  assert.deepEqual(toggleIn([1], 3), [1, 3]);
});

test('filterSummary is all when every option is checked, none when none is, else the checked names', () => {
  assert.equal(filterSummary(['a', 'b'], ['a', 'b'], 'ALL', 'NONE'), 'ALL');
  assert.equal(filterSummary(['a', 'b'], [], 'ALL', 'NONE'), 'NONE');
  assert.equal(filterSummary(['a', 'b'], [], 'ALL'), 'ALL');
  assert.equal(filterSummary(['a', 'b'], ['b'], 'ALL'), 'b');
});

test('sortedRoster lists CT, then T, then no side, by name within a side', () => {
  const rows = [
    ['s1', 'bob', 't'],
    ['s2', 'amy', 'ct'],
    ['s3', 'zed', ''],
    ['s4', 'al', 'ct'],
  ];
  assert.deepEqual(
    sortedRoster(rows).map((p) => p.name),
    ['al', 'amy', 'bob', 'zed'],
  );
  assert.deepEqual(sortedRoster(rows)[0], { steam: 's4', name: 'al', side: 'ct' });
});

test('dimKey joins subject and dim', () => {
  assert.equal(dimKey('s', 'd'), 's\u0001d');
});

test('readAsReady resolves a unit keyed by subject, or by the given key', async () => {
  const spectra = { readMetricsAsReady: (names, cb) => cb(null, { state: 'fresh', rows: [{ subject: 's', dim: 'd', value: 1 }] }) };
  const unit = await readAsReady(spectra, 'm');
  assert.equal(unit.map.get('s'), 1);
  const byDim = await readAsReady(spectra, 'm', (r) => dimKey(r.subject, r.dim));
  assert.equal(byDim.map.get(dimKey('s', 'd')), 1);
});

test('settledValue resolves a fresh slot and rejects a failed one with its cause', async () => {
  assert.equal(await settledValue({ done: Promise.resolve({ state: 'fresh', value: 7 }) }), 7);
  const cause = new Error('boom');
  await assert.rejects(settledValue({ done: Promise.resolve({ state: 'failed', cause }) }), (e) => e === cause);
});

test('replayAround navigates to the replay at the tick, looped around it', () => {
  const calls = [];
  replayAround({ navigate: (h) => calls.push(h) }, 5, 1000, 64, { follow: 'x' });
  assert.equal(calls.length, 1);
  assert.match(calls[0], /replay\/5/);
  assert.match(calls[0], /tick=1000/);
});

test('valueRead is no data for a missing value and the value otherwise', () => {
  assert.equal(valueRead(null), NODATA_READ);
  assert.deepEqual(valueRead(3), { state: 'value', value: 3, error: '' });
});

test('unitRead is pending, failed, the stored value, or no data', () => {
  assert.equal(unitRead(undefined, 'a'), PENDING_READ);
  assert.deepEqual(unitRead({ state: 'failed', error: 'x', map: new Map() }, 'a'), { state: 'failed', value: null, error: 'x' });
  assert.deepEqual(unitRead({ state: 'fresh', map: new Map([['a', 2]]) }, 'a'), { state: 'value', value: 2, error: '' });
  assert.equal(unitRead({ state: 'fresh', map: new Map() }, 'a'), NODATA_READ);
  // The canonical ladder (metricstate.js metricPresentation): a unit owed a
  // compute with no stored row is the grey pending dot, never the yellow
  // no-data dot — the state the hand-rolled ladder got wrong. A row present
  // shows its value in any state (processing carries no rows in practice).
  assert.equal(unitRead({ state: 'behind', map: new Map() }, 'a'), PENDING_READ);
  assert.equal(unitRead({ state: 'processing', map: new Map() }, 'a'), PENDING_READ);
  assert.deepEqual(unitRead({ state: 'processing', map: new Map([['a', 2]]) }, 'a'), { state: 'value', value: 2, error: '' });
  assert.deepEqual(unitRead({ state: 'behind', map: new Map([['a', 2]]) }, 'a'), { state: 'value', value: 2, error: '' });
  assert.equal(unitRead({ state: 'no-data', map: new Map() }, 'a'), NODATA_READ);
});

test('metricTitle is the formula or the metric name, then the error, after an optional label', () => {
  assert.equal(metricTitle(undefined, 'm'), 'm');
  assert.equal(metricTitle({ doc: 'd' }, 'm', 'L'), 'L: d');
  assert.equal(metricTitle({ error: 'E' }, 'm'), 'm' + S.builtins.couldntCalculate + 'E');
});

test('markBestFn marks the best player of a metric, a tie marking every tied cell', () => {
  const players = [{ steam: 'a' }, { steam: 'b' }];
  const unit = { state: 'fresh', map: new Map([['a', 3], ['b', 5]]) };
  const isBest = markBestFn(['m'], players, () => unit, new Set());
  assert.equal(isBest('m', 'b'), true);
  assert.equal(isBest('m', 'a'), false);
});

test('bestDimMarks takes the lowest or the highest per (metric, dim), and isBestDim tests it', () => {
  const unit = { state: 'fresh', rows: [{ dim: 'x', value: 2 }, { dim: 'x', value: 1 }] };
  const low = bestDimMarks(['m'], () => unit, new Set(['m']));
  assert.equal(isBestDim(low, 'm', 'x', 1), true);
  assert.equal(isBestDim(low, 'm', 'x', 2), false);
  const high = bestDimMarks(['m'], () => unit, new Set());
  assert.equal(isBestDim(high, 'm', 'x', 2), true);
});

test('dimNumber, scalarOf and unitMax read stored numbers, null when absent or not fresh', () => {
  assert.equal(dimNumber({ map: new Map([[dimKey('s', 'd'), 4]]) }, 's', 'd'), 4);
  assert.equal(dimNumber({ map: new Map() }, 's', 'd'), null);
  assert.equal(scalarOf({ state: 'fresh', rows: [{ value: '3' }] }), 3);
  assert.equal(scalarOf({ state: 'stale', rows: [{ value: 3 }] }), null);
  assert.equal(unitMax({ state: 'fresh', map: new Map([['a', 2], ['b', '9'], ['c', NaN]]) }), 9);
  assert.equal(unitMax({ state: 'stale', map: new Map([['a', 2]]) }), null);
});

test('valueOrNull is a presentation’s value, else null', () => {
  assert.equal(valueOrNull({ kind: 'value', value: 3 }), 3);
  assert.equal(valueOrNull({ kind: 'nodata' }), null);
});
