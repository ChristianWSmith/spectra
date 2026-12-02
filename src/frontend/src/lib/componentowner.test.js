// The owner lifetime of a component read (componentruntime/owner.js): a read
// with a live owner works as before, a read with a dead owner refuses with the
// typed OwnerGoneError before any backend call, an unbound read is refused
// before the library-wide compute state is asked for, and isOwnerGone names
// the typed error.
//
// Run: node --test src/lib/componentowner.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createOwner, isOwnerGone, OwnerGoneError, OWNER_GONE_MESSAGE } from './componentruntime/owner.js';
import { createReadApi } from './componentruntime/readapi.js';
import * as S from './strings/index.js';

const DEFS = [{ id: 1, name: 'match_adr', scope: 'match' }];

// Recording services: every backend call is counted by name.
function harness(owner) {
  const calls = [];
  const reported = [];
  const record = (name, value) => async (...args) => {
    calls.push([name, ...args]);
    return value;
  };
  const reads = {
    listMetrics: record('listMetrics', DEFS),
    getMetricValuesForMatch: record('match', [{ metricId: 1, subjectKey: 'a', dim: '', value: 81.5, valueKey: '' }]),
    getMetricValuesForRound: record('round', []),
    getMetricValuesForPlayer: record('player', []),
    getMetricComputeState: record('library-state', [{ metricId: 1, state: 'fresh' }]),
    getMetricStates: record('states', [{ metricId: 1, state: 'fresh' }]),
    getMetricSeries: record('series', []),
    componentQuery: record('query', { columns: ['x'], rows: [[1]] }),
  };
  const api = createReadApi({ reads, report: (e) => reported.push(e.message), nav: () => {}, owner });
  return { api, calls, reported };
}

test('a read with a live owner works as before', async () => {
  const owner = createOwner();
  const { api, calls, reported } = harness(owner);
  const r = await api.metric('match_adr', { match_id: 5 });
  assert.equal(r.state, 'fresh');
  assert.equal(r.value, null, 'no steam bind: the unit rows carry the value');
  assert.equal(r.rows[0].value, 81.5);
  const q = await api.query('SELECT 1', {});
  assert.deepEqual(q, { columns: ['x'], rows: [[1]] });
  assert.deepEqual(reported, []);
  assert.ok(calls.some((c) => c[0] === 'match'));
});

test('a read with a dead owner rejects with the typed error and starts no backend call', async () => {
  const owner = createOwner();
  const { api, calls, reported } = harness(owner);
  owner.end();
  await assert.rejects(api.metric('match_adr', { match_id: 5 }), (e) => {
    assert.ok(e instanceof OwnerGoneError);
    assert.equal(e.message, OWNER_GONE_MESSAGE);
    return true;
  });
  await assert.rejects(api.query('SELECT 1', {}), OwnerGoneError);
  await assert.rejects(api.metricsByMatch('7656', ['match_adr'], [5]), OwnerGoneError);
  assert.deepEqual(calls, [], 'no backend call was made');
  assert.deepEqual(reported, [], 'a dead owner is a quiet cancel: no banner report');
});

test('a dead owner refuses before the unbound refusal and the library read', async () => {
  const owner = createOwner();
  const { api, calls } = harness(owner);
  owner.end();
  await assert.rejects(api.metric('match_adr'), OwnerGoneError);
  assert.equal(calls.length, 0);
});

test('an unbound read is refused before getMetricComputeState (zero library calls)', async () => {
  const { api, calls, reported } = harness(createOwner());
  await assert.rejects(api.metric('match_adr'), { message: S.components.metricLibraryUnavailable });
  await assert.rejects(api.metric('match_adr', {}), { message: S.components.metricLibraryUnavailable });
  assert.equal(calls.filter((c) => c[0] === 'library-state').length, 0, 'getMetricComputeState never called');
  // listMetrics (the metric definitions) is a catalogue read, not the scan; no stored read may run.
  assert.deepEqual(calls.filter((c) => c[0] !== 'listMetrics'), [], 'no stored or scan read starts');
  assert.equal(reported.length, 2, 'an unbound refusal is still a reported failure');
});

test('isOwnerGone identifies the typed error only', () => {
  assert.equal(isOwnerGone(new OwnerGoneError()), true);
  assert.equal(isOwnerGone(new Error(OWNER_GONE_MESSAGE)), false);
  assert.equal(isOwnerGone(new Error('boom')), false);
  assert.equal(isOwnerGone('The component that made this read has gone'), false);
  assert.equal(isOwnerGone(null), false);
  assert.equal(isOwnerGone(undefined), false);
});

test('createOwner is alive until ended, and ending is permanent', () => {
  const owner = createOwner();
  assert.equal(owner.alive(), true);
  owner.end();
  assert.equal(owner.alive(), false);
  owner.end();
  assert.equal(owner.alive(), false);
  assert.ok(Object.isFrozen(owner));
});
