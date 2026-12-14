// readstate-shape.test.js — the one state-carrying shape of the drainer-backed reads (readstate.js):
// the MetricRead word mapping, the raw-value nodata rule, rejections (failed, owner-gone quiet),
// the notapplicable scope check, and the stateful metric and query slots through createReadApi.
//
// Run: node --test src/lib/componentruntime/readstate-shape.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  stateOf, wordOfMetricRead, notApplicableFor, SLOT_STATES, hasNoRecord, noRows,
} from './readstate.js';
import { createReadApi } from './readapi.js';
import { OwnerGoneError, OWNER_GONE_MESSAGE, createOwner } from './owner.js';

// A MetricRead as metric() returns it, with the fields the mapping reads.
const metricRead = (state, extra = {}) => ({
  name: 'kd', doc: '', state, error: '', value: null, n: null, valueKey: '', rows: [], ...extra,
});

// Let a settled promise's callbacks run.
const flush = () => new Promise((r) => setTimeout(r, 0));

test('the slot vocabulary is the five states, in order', () => {
  assert.deepEqual([...SLOT_STATES], ['pending', 'value', 'nodata', 'failed', 'not-applicable']);
});

// ---- MetricRead -> slot word -----------------------------------------------------------------

test('fresh with a bound value maps to value', () => {
  const w = wordOfMetricRead(metricRead('fresh', { value: 4.5, rows: [{ subject: 'a', value: 4.5 }] }));
  assert.equal(w.state, 'value');
  assert.equal(w.value, 4.5);
  assert.equal(w.error, '');
});

test('fresh without a bound value maps to value carrying the rows', () => {
  const rows = [{ subject: 'a', dim: '', value: 1, valueKey: '' }];
  const w = wordOfMetricRead(metricRead('fresh', { rows }));
  assert.equal(w.state, 'value');
  assert.deepEqual(w.value, rows);
});

test('fresh with a zero value is still a value (zero is data, not nodata)', () => {
  assert.equal(wordOfMetricRead(metricRead('fresh', { value: 0 })).state, 'value');
});

test('no-data maps to nodata', () => {
  const w = wordOfMetricRead(metricRead('no-data'));
  assert.equal(w.state, 'nodata');
  assert.equal(w.value, null);
});

test('behind maps to pending (owner ruling: a behind metric with no stored row shows the grey pending dot)', () => {
  const w = wordOfMetricRead(metricRead('behind'));
  assert.equal(w.state, 'pending');
  assert.equal(w.value, null);
});

test('processing maps to pending', () => {
  assert.equal(wordOfMetricRead(metricRead('processing')).state, 'pending');
});

test('failed maps to failed, with the read error', () => {
  const w = wordOfMetricRead(metricRead('failed', { error: 'engine says no' }));
  assert.equal(w.state, 'failed');
  assert.equal(w.error, 'engine says no');
});

test('an unknown state word is a failure, never data', () => {
  const w = wordOfMetricRead(metricRead('weird'));
  assert.equal(w.state, 'failed');
  assert.match(w.error, /weird/);
});

// ---- stateOf: a promise or a resolved value --------------------------------------------------

test('a metric read through stateOf settles to value, and done resolves with the slot', async () => {
  const slot = stateOf(Promise.resolve(metricRead('fresh', { value: 2 })), { name: 'metric', word: wordOfMetricRead });
  assert.equal(slot.name, 'metric');
  assert.equal(slot.state, 'pending');
  assert.equal(await slot.done, slot);
  assert.equal(slot.state, 'value');
  assert.equal(slot.value, 2);
});

test('a processing metric read stays pending, and done does not settle', async () => {
  const slot = stateOf(Promise.resolve(metricRead('processing')), { word: wordOfMetricRead });
  await flush();
  assert.equal(slot.state, 'pending');
  let settled = false;
  slot.done.then(() => (settled = true));
  await flush();
  assert.equal(settled, false);
});

test('a failed metric read settles to failed with its error', async () => {
  const slot = stateOf(Promise.resolve(metricRead('failed', { error: 'bad sql' })), { word: wordOfMetricRead });
  await slot.done;
  assert.equal(slot.state, 'failed');
  assert.equal(slot.error, 'bad sql');
});

test('raw non-empty value maps to value', async () => {
  const slot = stateOf(Promise.resolve([{ id: 1 }]));
  await slot.done;
  assert.equal(slot.state, 'value');
  assert.deepEqual(slot.value, [{ id: 1 }]);
});

test('raw null, undefined and an empty list map to nodata', async () => {
  for (const v of [null, undefined, []]) {
    const slot = stateOf(Promise.resolve(v));
    await slot.done;
    assert.equal(slot.state, 'nodata', String(v));
  }
  assert.equal(stateOf(null).state, 'nodata', 'a resolved value settles at once');
  assert.equal(stateOf([]).state, 'nodata');
});

test('a raw value settles at once, with no pending state', () => {
  const slot = stateOf({ map: 'de_dust2' });
  assert.equal(slot.state, 'value');
  assert.equal(slot.error, '');
});

test('a query nodata rule: a read with no rows is nodata, a read with rows is value', async () => {
  assert.equal(noRows({ columns: ['a'], rows: [] }), true);
  assert.equal(noRows({ columns: [], rows: null }), true);
  assert.equal(noRows(null), true);
  assert.equal(noRows({ columns: ['a'], rows: [[1]] }), false);
  const slot = stateOf(Promise.resolve({ columns: ['a'], rows: [] }), { nodata: noRows });
  await slot.done;
  assert.equal(slot.state, 'nodata');
});

test('hasNoRecord: null, undefined and an empty list are no record; anything else is', () => {
  assert.equal(hasNoRecord(null), true);
  assert.equal(hasNoRecord(undefined), true);
  assert.equal(hasNoRecord([]), true);
  assert.equal(hasNoRecord([0]), false);
  assert.equal(hasNoRecord(0), false);
  assert.equal(hasNoRecord({}), false);
});

test('a rejection settles to failed with the message and the cause', async () => {
  const cause = new Error('backend down');
  const slot = stateOf(Promise.reject(cause));
  await slot.done;
  assert.equal(slot.state, 'failed');
  assert.equal(slot.error, 'backend down');
  assert.equal(slot.cause, cause);
  assert.equal(slot.value, null);
});

test('an owner-gone rejection leaves the slot pending and never settles done (quiet)', async () => {
  const slot = stateOf(Promise.reject(new OwnerGoneError()));
  await flush();
  assert.equal(slot.state, 'pending');
  assert.equal(slot.error, '');
  assert.equal(slot.cause, null);
  let settled = false;
  slot.done.then(() => (settled = true));
  await flush();
  assert.equal(settled, false);
});

test('an owner-gone message from a foreign rejection is quiet too', async () => {
  const e = new Error(OWNER_GONE_MESSAGE);
  e.name = 'OwnerGoneError';
  const slot = stateOf(Promise.reject(e));
  await flush();
  assert.equal(slot.state, 'pending');
});

// ---- notApplicableFor -------------------------------------------------------------------------

test('a player read of a match-keyed metric is notapplicable', async () => {
  const slot = notApplicableFor('player', 'match', 'kd');
  assert.ok(slot);
  assert.equal(slot.state, 'not-applicable');
  assert.equal(slot.name, 'kd');
  assert.equal(slot.value, null);
  assert.equal(slot.error, '');
  assert.equal(await slot.done, slot);
});

test('a match read of a player-keyed metric is notapplicable', () => {
  const slot = notApplicableFor('match', 'player');
  assert.ok(slot);
  assert.equal(slot.state, 'not-applicable');
});

test('a read whose scope matches the metric is not notapplicable', () => {
  assert.equal(notApplicableFor('match', 'match'), null);
  assert.equal(notApplicableFor('player', 'player'), null);
});

test('an unknown scope on either side is not decided here (null)', () => {
  assert.equal(notApplicableFor('library', 'match'), null);
  assert.equal(notApplicableFor('match', undefined), null);
});

// ---- the stateful metric and query slots (readapi edge) -------------------------------------

// A services stub for the drainer-backed reads: one metric (id 1, match-keyed) and a query.
function metricHarness({ states, values, query }) {
  const reads = {
    listMetrics: async () => [{ id: 1, name: 'kd', scope: 'match', doc: '' }],
    getMetricValuesForMatch: async () => values,
    getMetricValuesForPlayer: async () => values,
    getMetricValuesForRound: async () => values,
    getMetricStates: async () => states,
    componentQuery: async () => query,
  };
  return createReadApi({ reads, report: () => {}, context: () => ({ matchId: 5 }), owner: createOwner() });
}

test('stateful.metric settles a fresh bound metric to value', async () => {
  const api = metricHarness({
    states: [{ metricId: 1, state: 'fresh' }],
    values: [{ metricId: 1, subjectKey: '', dim: '', value: 7, valueKey: '' }],
  });
  const slot = api.stateful.metric('kd', { match_id: 5 });
  assert.equal(slot.name, 'metric');
  await slot.done;
  assert.equal(slot.state, 'value');
  assert.ok(slot.value);
});

test('stateful.metric settles a no-data metric to nodata', async () => {
  const api = metricHarness({ states: [{ metricId: 1, state: 'no-data' }], values: [] });
  const slot = api.stateful.metric('kd', { match_id: 5 });
  await slot.done;
  assert.equal(slot.state, 'nodata');
});

// A match-bound unit of a FAILED match arrives as a failed MetricRead carrying the analysis-failed
// reason (metriccompute.go AnalysisFailedReason — the read gate refuses the unit for good, so the
// Go state read says what to do instead of pending). The slot keeps the text verbatim for the cell's
// tooltip, and the refusals that are NOT a failed match keep their words: behind still maps to
// pending, no-data to nodata (only the failed-match case flips).
test('a failed-analysis metric read settles to failed carrying the reprocess reason', async () => {
  const REASON = 'analysis failed — reprocess this match';
  const w = wordOfMetricRead(metricRead('failed', { error: REASON }));
  assert.equal(w.state, 'failed');
  assert.equal(w.error, REASON);

  const api = metricHarness({ states: [{ metricId: 1, state: 'failed', error: REASON }], values: [] });
  const slot = api.stateful.metric('kd', { match_id: 5 });
  await slot.done;
  assert.equal(slot.state, 'failed');
  assert.equal(slot.error, REASON);

  assert.equal(wordOfMetricRead(metricRead('behind')).state, 'pending', 'a pending-stamp refusal keeps its word');
  assert.equal(wordOfMetricRead(metricRead('no-data')).state, 'nodata', 'a fact-only unit keeps its word');
});

test('stateful.query settles a read with rows to value, and one with no rows to nodata', async () => {
  const withRows = metricHarness({ states: [], values: [], query: { columns: ['n'], rows: [[1]] } });
  const a = withRows.stateful.query('SELECT 1');
  await a.done;
  assert.equal(a.state, 'value');
  assert.deepEqual(a.value, { columns: ['n'], rows: [[1]] });

  const noRowsApi = metricHarness({ states: [], values: [], query: { columns: ['n'], rows: [] } });
  const b = noRowsApi.stateful.query('SELECT 1 WHERE 0');
  await b.done;
  assert.equal(b.state, 'nodata');
});

test('stateful.query: a null or malformed reply is a FAILED read, never nodata', async () => {
  for (const reply of [null, undefined, 'rows', { columns: 'n', rows: [] }, { columns: ['n'], rows: 5 }]) {
    const api = metricHarness({ states: [], values: [], query: reply });
    const slot = api.stateful.query('SELECT 1');
    await slot.done;
    assert.equal(slot.state, 'failed', JSON.stringify(reply));
    assert.notEqual(slot.error, '', JSON.stringify(reply));
  }
  // A Go nil slice (null rows, null columns) on an otherwise valid reply is an empty result: nodata.
  const nilSlices = metricHarness({ states: [], values: [], query: { columns: null, rows: null } });
  const c = nilSlices.stateful.query('SELECT 1 WHERE 0');
  await c.done;
  assert.equal(c.state, 'nodata');
});
